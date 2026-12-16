// Koppu is a fast file browser for your own server.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/server"
	"github.com/iamadhee/koppu/web"
	"golang.org/x/term"
)

var version = "dev"

const usage = `Koppu is a fast file browser for your own server.

  koppu serve                          start the server
  koppu user list                      show the users
  koppu user add NAME [FOLDER=rw ...]  add a user with access to some folders (r or rw)
  koppu user add -owner NAME           add a user with access to all folders
  koppu user access NAME FOLDER=r ...  replace the access of a user
  koppu user password NAME             set a new password and end all sessions
  koppu user remove NAME               remove a user (the files stay)
  koppu version                        show the version

Options before the command:
  -config FILE   the configuration file (default: koppu.yaml, if it exists)
`

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "koppu:", err)
		os.Exit(1)
	}
}

func run() error {
	file := flag.String("config", os.Getenv("KOPPU_CONFIG"), "")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if *file == "" {
		if _, err := os.Stat("koppu.yaml"); err == nil {
			*file = "koppu.yaml"
		}
	}
	switch flag.Arg(0) {
	case "", "serve":
		cfg, err := server.LoadConfig(*file)
		if err != nil {
			return err
		}
		return serve(cfg)
	case "user":
		cfg, err := server.LoadConfig(*file)
		if err != nil {
			return err
		}
		return user(cfg, flag.Args()[1:])
	case "health": // for the Docker health check
		cfg, err := server.LoadConfig(*file)
		if err != nil {
			return err
		}
		_, port, err := net.SplitHostPort(cfg.Listen)
		if err != nil {
			return err
		}
		c := http.Client{Timeout: 3 * time.Second}
		r, err := c.Get("http://127.0.0.1:" + port + "/healthz")
		if err != nil {
			return err
		}
		r.Body.Close()
		if r.StatusCode != 200 {
			return errors.New(r.Status)
		}
		return nil
	case "version":
		fmt.Println(version)
		return nil
	}
	flag.Usage()
	return fmt.Errorf("unknown command %q", flag.Arg(0))
}

func serve(cfg *server.Config) error {
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50) // Use less memory. The server makes little garbage.
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := server.New(ctx, cfg, web.Files())
	if err != nil {
		return err
	}
	defer s.Close()
	h := &http.Server{Addr: cfg.Listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute}
	l, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	slog.Info("Koppu is ready", "version", version, "address", l.Addr().String())
	end := make(chan error, 1)
	go func() { end <- h.Serve(l) }()
	select {
	case err := <-end:
		return err
	case <-ctx.Done():
	}
	c, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if h.Shutdown(c) != nil {
		h.Close() // A long download does not stop the shutdown.
	}
	return nil
}

func user(cfg *server.Config, args []string) error {
	db, err := auth.Open(cfg.Data)
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("user", flag.ContinueOnError)
	owner := fs.Bool("owner", false, "")
	if len(args) == 0 {
		return errors.New("use list, add, access, password or remove")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	name := fs.Arg(0)
	if args[0] != "list" && name == "" {
		return errors.New("give the name of the user")
	}
	switch args[0] {
	case "list":
		for _, u := range db.List() {
			access := "owner"
			if !u.Owner {
				access = strings.Trim(fmt.Sprint(u.Grants), "map[]")
			}
			fmt.Printf("%-20s %s\n", u.Name, access)
		}
		return nil
	case "add":
		g, err := grants(cfg, fs.Args()[1:])
		if err != nil {
			return err
		}
		if !*owner && len(g) == 0 {
			return errors.New("give access to a folder, for example Files=rw, or use -owner")
		}
		p, err := ask()
		if err != nil {
			return err
		}
		return db.Add(name, p, *owner, g)
	case "access":
		g, err := grants(cfg, fs.Args()[1:])
		if err != nil {
			return err
		}
		return db.SetGrants(name, g)
	case "password":
		p, err := ask()
		if err != nil {
			return err
		}
		return db.SetPassword(name, p)
	case "remove":
		return db.Remove(name)
	}
	return fmt.Errorf("unknown command %q", args[0])
}

func grants(cfg *server.Config, args []string) (map[string]string, error) {
	out := map[string]string{}
next:
	for _, a := range args {
		f, v, _ := strings.Cut(a, "=")
		if v != "r" && v != "rw" {
			return nil, fmt.Errorf("%q must have the form FOLDER=r or FOLDER=rw", a)
		}
		for _, c := range cfg.Folders {
			if c.Name == f {
				out[f] = v
				continue next
			}
		}
		return nil, fmt.Errorf("no folder has the name %q", f)
	}
	return out, nil
}

// ask reads a password. It does not show the password on a terminal.
func ask() (string, error) {
	if fd := int(os.Stdin.Fd()); term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Password: ")
		a, err := term.ReadPassword(fd)
		fmt.Fprint(os.Stderr, "\nAgain: ")
		if err != nil {
			return "", err
		}
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("the two passwords are different")
		}
		return string(a), nil
	}
	s, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && s == "" {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}
