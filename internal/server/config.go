package server

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"
)

// Config is the content of koppu.yaml.
type Config struct {
	Listen    string         `yaml:"listen"`
	Data      string         `yaml:"data"`
	Folders   []FolderConfig `yaml:"folders"`
	TrashDays int            `yaml:"trash_days"`
	// The owner can turn off these two ways to the files.
	ShareLinks bool `yaml:"share_links"`
	WebDAV     bool `yaml:"webdav"`
	// Convert lets the server change the picture of a video that the browser cannot play.
	Convert bool       `yaml:"convert_video"`
	Auth    AuthConfig `yaml:"auth"`
}

type FolderConfig struct {
	Name     string `yaml:"name"`
	Path     string `yaml:"path"`
	ReadOnly bool   `yaml:"read_only"`
}

type AuthConfig struct {
	// Mode is "password" or "none". With "none", each visitor has full access.
	Mode  string      `yaml:"mode"`
	Proxy ProxyConfig `yaml:"proxy"`
}

// ProxyConfig lets a proxy, such as Tailscale Serve, tell who the user is.
type ProxyConfig struct {
	Header  string            `yaml:"header"`
	Trusted []string          `yaml:"trusted"`
	Users   map[string]string `yaml:"users"` // value of the header: user name
	nets    []netip.Prefix
}

// LoadConfig reads the file if it exists, then the environment, and checks the result.
func LoadConfig(file string) (*Config, error) {
	c := &Config{Listen: ":8080", Data: "./data", TrashDays: 30, ShareLinks: true, WebDAV: true, Convert: true, Auth: AuthConfig{Mode: "password"}}
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		if err := yaml.UnmarshalWithOptions(b, c, yaml.DisallowUnknownField()); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	for k, p := range map[string]*string{"KOPPU_LISTEN": &c.Listen, "KOPPU_DATA": &c.Data, "KOPPU_AUTH": &c.Auth.Mode} {
		if v := os.Getenv(k); v != "" {
			*p = v
		}
	}
	for k, p := range map[string]*bool{"KOPPU_SHARE_LINKS": &c.ShareLinks, "KOPPU_WEBDAV": &c.WebDAV, "KOPPU_CONVERT_VIDEO": &c.Convert} {
		switch v := os.Getenv(k); v {
		case "":
		case "on", "off":
			*p = v == "on"
		default:
			return nil, fmt.Errorf("%s: %q must be on or off", k, v)
		}
	}
	if v := os.Getenv("KOPPU_FOLDERS"); v != "" { // "Files=/files,Photos=/photos:ro"
		c.Folders = nil
		for f := range strings.SplitSeq(v, ",") {
			n, p, ok := strings.Cut(f, "=")
			if !ok {
				return nil, fmt.Errorf("KOPPU_FOLDERS: %q must have the form Name=/path", f)
			}
			p, ro := strings.CutSuffix(p, ":ro")
			c.Folders = append(c.Folders, FolderConfig{strings.TrimSpace(n), p, ro})
		}
	}
	return c, c.Check()
}

func (c *Config) Check() error {
	if c.Auth.Mode != "password" && c.Auth.Mode != "none" {
		return fmt.Errorf("auth.mode %q must be password or none", c.Auth.Mode)
	}
	if len(c.Folders) == 0 {
		return errors.New("no folder is configured; set folders in koppu.yaml or KOPPU_FOLDERS")
	}
	if c.TrashDays < 1 {
		return errors.New("trash_days must be 1 or more")
	}
	data, err := filepath.Abs(c.Data)
	if err != nil {
		return err
	}
	c.Data = data
	for i := range c.Folders {
		f := &c.Folders[i]
		// The web app shows a folder at the address /NAME.
		if slices.Contains([]string{"api", "assets", "dav", "healthz", "pdf", "raw", "s"}, f.Name) {
			return fmt.Errorf("the folder name %q is not possible, because Koppu uses the address /%s", f.Name, f.Name)
		}
		if f.Path, err = filepath.Abs(f.Path); err != nil {
			return err
		}
		// A user must not be able to open the file with the password hashes.
		if rel, err := filepath.Rel(f.Path, data); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return fmt.Errorf("the data directory %s is in the folder %q; move it to a different place", data, f.Name)
		}
	}
	p := &c.Auth.Proxy
	if p.Header != "" && len(p.Trusted) == 0 {
		return errors.New("auth.proxy.trusted must have the address of the proxy")
	}
	p.nets = nil
	for _, t := range p.Trusted {
		if n, err := netip.ParsePrefix(t); err == nil {
			p.nets = append(p.nets, n)
		} else if a, err := netip.ParseAddr(t); err == nil {
			p.nets = append(p.nets, netip.PrefixFrom(a, a.BitLen()))
		} else {
			return fmt.Errorf("auth.proxy.trusted: %q is not an address", t)
		}
	}
	return nil
}

func (p *ProxyConfig) trusts(remote string) bool {
	a, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	for _, n := range p.nets {
		if n.Contains(a.Addr().Unmap()) {
			return true
		}
	}
	return false
}
