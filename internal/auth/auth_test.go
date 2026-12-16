package auth

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func open(t *testing.T) (*DB, string) {
	dir := t.TempDir()
	d, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.AddFirst("Owner", "correct horse"); err != nil {
		t.Fatal(err)
	}
	return d, dir
}

func TestLoginAndSession(t *testing.T) {
	d, dir := open(t)
	if d.AddFirst("second", "correct horse") == nil {
		t.Error("a second first owner")
	}
	if _, _, err := d.Login("owner", "wrong horse", "1"); !errors.Is(err, ErrLogin) {
		t.Error(err)
	}
	if _, _, err := d.Login("nobody", "correct horse", "1"); !errors.Is(err, ErrLogin) {
		t.Error(err)
	}
	tok, u, err := d.Login("owner", "correct horse", "1")
	if err != nil || u.Name != "Owner" {
		t.Fatal(err)
	}
	for _, f := range []string{"users.json", "sessions.json"} {
		b, _ := os.ReadFile(dir + "/" + f)
		st, _ := os.Stat(dir + "/" + f)
		if strings.Contains(string(b), tok) || strings.Contains(string(b), "correct horse") || st.Mode().Perm() != 0o600 {
			t.Error(f, "shows a secret")
		}
	}
	d2, _ := Open(dir) // after a restart
	if d2.Session(tok) == nil || d2.Session("x") != nil || d2.Session("") != nil {
		t.Error("the session is wrong after a restart")
	}
	d2.Logout(tok)
	if d2.Session(tok) != nil {
		t.Error("the session continues after the logout")
	}
}

func TestPasswordChangeEndsSessions(t *testing.T) {
	d, _ := open(t)
	tok, _, _ := d.Login("owner", "correct horse", "1")
	if err := d.SetPassword("owner", "short"); !errors.Is(err, ErrShort) {
		t.Error(err)
	}
	if err := d.SetPassword("owner", "new password"); err != nil {
		t.Fatal(err)
	}
	if d.Session(tok) != nil {
		t.Error("the old session continues")
	}
}

// The owner uses the command line while the server runs.
func TestPasswordChangeInAnotherProcess(t *testing.T) {
	d, dir := open(t)
	tok, _, err := d.Login("owner", "correct horse", "1")
	if err != nil || d.Session(tok) == nil {
		t.Fatal(err)
	}
	other, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPassword("owner", "new password"); err != nil {
		t.Fatal(err)
	}
	d.checked = time.Time{} // The server reads the file every 2 seconds.
	if d.Session(tok) != nil {
		t.Error("the old session continues")
	}
	if tok, _, err = d.Login("owner", "new password", "1"); err != nil || d.Session(tok) == nil {
		t.Error("the new password does not work", err)
	}
}

func TestAttemptLimit(t *testing.T) {
	d, _ := open(t)
	var slow atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, _, err := d.Login("owner", "bad password", "9"); errors.Is(err, ErrSlow) {
				slow.Add(1)
			}
		})
	}
	wg.Wait()
	if slow.Load() != 12 {
		t.Error("refused:", slow.Load())
	}
}

func TestGrants(t *testing.T) {
	d, dir := open(t)
	if err := d.Add("guest", "guest pass", false, map[string]string{"A": "r", "B": "rw"}); err != nil {
		t.Fatal(err)
	}
	g := d.Find("guest")
	if !g.CanRead("A") || g.CanWrite("A") || !g.CanWrite("B") || g.CanRead("C") || !d.Find("owner").CanWrite("C") {
		t.Error("the access is wrong")
	}
	// A command in a different process changes the file.
	time.Sleep(10 * time.Millisecond)
	d2, _ := Open(dir)
	if err := d2.Remove("guest"); err != nil {
		t.Fatal(err)
	}
	d.checked = time.Time{}
	if d.Find("guest") != nil {
		t.Error("the removed user still has access")
	}
	for _, n := range []string{"", "../x", "a b", strings.Repeat("a", 40)} {
		if err := d.Add(n, "long password", false, nil); !errors.Is(err, ErrName) {
			t.Errorf("%q: %v", n, err)
		}
	}
}

func TestManyAttemptsDoNotResetTheLimit(t *testing.T) {
	d, _ := open(t)
	now := time.Now()
	for i := range 8 {
		d.fails["n:owner"] = append(d.fails["n:owner"], now.Add(time.Duration(i)))
	}
	for i := range 10001 {
		d.fails["a:"+strconv.Itoa(i)] = []time.Time{now.Add(-2 * time.Minute)}
	}
	d.Login("nobody", "bad password", "x")
	if _, _, err := d.Login("owner", "correct horse", "y"); !errors.Is(err, ErrSlow) {
		t.Error("the limit is gone", err)
	}
	if len(d.fails) > 10 {
		t.Error("the old attempts stay:", len(d.fails))
	}
}

func TestBasic(t *testing.T) {
	d, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := d.Add("me", "long password", true, nil); err != nil {
		t.Fatal(err)
	}
	// A client opens many connections at the same time with the first login.
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if _, err := d.Basic("me", "long password", "1"); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	start := time.Now()
	for range 1000 {
		if _, err := d.Basic("ME", "long password", "1"); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d > time.Second {
		t.Error("1000 requests need", d)
	}
	if err := d.SetPassword("me", "new password"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Basic("me", "long password", "1"); err == nil {
		t.Error("the old password works")
	}
	if _, err := d.Basic("me", "new password", "1"); err != nil {
		t.Error(err)
	}
	for range 20 {
		_, err = d.Basic("other", "guess", "2")
	}
	if !errors.Is(err, ErrSlow) {
		t.Error("no limit for attempts", err)
	}
	if err := d.Remove("me"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Basic("me", "new password", "1"); err == nil {
		t.Error("a removed user can log in")
	}
}
