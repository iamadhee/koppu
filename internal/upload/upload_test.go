package upload

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/iamadhee/koppu/internal/store"
)

func setup(t *testing.T) (*Manager, store.Loc, string, string) {
	t.Helper()
	d, state := t.TempDir(), t.TempDir()
	s, err := store.New([]store.Folder{{Name: "F", Path: d, Write: true}})
	must(t, err)
	m, err := New(s, state)
	must(t, err)
	l, _ := s.Resolve("/F")
	return m, l, d, state
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func data(n int) []byte { b := make([]byte, n); rand.Read(b); return b }
func part(b []byte, n int) []byte {
	return b[n*Part : min(len(b), (n+1)*Part)]
}
func send(u *Upload, b []byte, n int) error {
	p := part(b, n)
	return u.Write(n, bytes.NewReader(p), xxhash.Sum64(p))
}
func clean(t *testing.T, d, state string, files int) {
	t.Helper()
	a, _ := os.ReadDir(d)
	b, _ := os.ReadDir(state)
	if len(a) != files || len(b) != 0 {
		t.Errorf("%d files and %d state files, want %d and 0", len(a), len(b), files)
	}
}

func TestParallelUpload(t *testing.T) {
	m, dir, d, state := setup(t)
	b := data(9*Part + 123)
	u, err := m.Start("me", dir, "x.bin", int64(len(b)), 1_600_000_000_000, false)
	must(t, err)
	var wg sync.WaitGroup
	for n := 9; n >= 0; n-- {
		wg.Go(func() {
			if err := send(u, b, n); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	to, err := m.Finish(u)
	must(t, err)
	got, _ := os.ReadFile(filepath.Join(d, "x.bin"))
	st, _ := os.Stat(filepath.Join(d, "x.bin"))
	if to.Rel != "x.bin" || !bytes.Equal(got, b) || st.ModTime().Unix() != 1_600_000_000 {
		t.Error("the file is different")
	}
	if _, err := m.Finish(u); err == nil {
		t.Error("an upload was completed two times")
	}
	clean(t, d, state, 1)
}

func TestDamagedPartIsRefused(t *testing.T) {
	m, dir, _, _ := setup(t)
	b := data(2 * Part)
	u, _ := m.Start("me", dir, "x", int64(len(b)), 0, false)
	bad := bytes.Clone(part(b, 0))
	bad[77] ^= 1
	if err := u.Write(0, bytes.NewReader(bad), xxhash.Sum64(part(b, 0))); !errors.Is(err, ErrHash) {
		t.Error(err)
	}
	for _, p := range [][]byte{part(b, 0)[:100], append(bytes.Clone(part(b, 0)), 1)} {
		if err := u.Write(0, bytes.NewReader(p), xxhash.Sum64(p)); err == nil {
			t.Error("a part with a wrong size was accepted")
		}
	}
	must(t, send(u, b, 1))
	if _, err := m.Finish(u); !errors.Is(err, ErrOpen) || u.Have() != "01" {
		t.Error(err, u.Have())
	}
	for _, n := range []int{-1, 2} {
		if err := u.Write(n, strings.NewReader(""), 0); !errors.Is(err, ErrPart) {
			t.Error(n, err)
		}
	}
}

func TestConnectionDropAndResume(t *testing.T) {
	m, dir, d, _ := setup(t)
	b := data(3 * Part)
	u, _ := m.Start("me", dir, "x", int64(len(b)), 5, false)
	must(t, send(u, b, 0))
	r := io.MultiReader(bytes.NewReader(part(b, 1)[:1000]), errReader{})
	if err := u.Write(1, r, 0); err == nil {
		t.Error("no error for a connection drop")
	}
	again, err := m.Start("me", dir, "x", int64(len(b)), 5, false)
	must(t, err)
	if again.ID != u.ID || again.Have() != "100" {
		t.Error("the upload did not continue:", again.Have())
	}
	if _, err := m.Get(u.ID, "other"); err == nil {
		t.Error("a different user can use the upload")
	}
	must(t, send(again, b, 1))
	must(t, send(again, b, 2))
	_, err = m.Finish(again)
	must(t, err)
	if got, _ := os.ReadFile(d + "/x"); !bytes.Equal(got, b) {
		t.Error("the file is different")
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestServerRestart(t *testing.T) {
	m, dir, d, state := setup(t)
	b := data(4 * Part)
	u, _ := m.Start("me", dir, "x", int64(len(b)), 5, false)
	for _, n := range []int{0, 1, 2} {
		must(t, send(u, b, n))
	}
	m.Close()
	// A power cut lost the data of part 1, but the log names it.
	f, _ := os.OpenFile(filepath.Join(d, u.Tmp), os.O_RDWR, 0)
	f.WriteAt(make([]byte, 4096), Part+500)
	f.Close()
	// The last record in the log is not complete.
	l, _ := os.OpenFile(filepath.Join(state, u.ID+".log"), os.O_APPEND|os.O_WRONLY, 0)
	l.Write([]byte{3, 0, 0})
	l.Close()

	m, err := New(m.st, state)
	must(t, err)
	v, err := m.Start("me", dir, "x", int64(len(b)), 5, false)
	must(t, err)
	if v.ID != u.ID || v.Have() != "1010" {
		t.Fatal("the state after the restart is wrong:", v.Have())
	}
	must(t, send(v, b, 1))
	must(t, send(v, b, 3))
	_, err = m.Finish(v)
	must(t, err)
	if got, _ := os.ReadFile(d + "/x"); !bytes.Equal(got, b) {
		t.Error("the file is different")
	}
	clean(t, d, state, 1)
}

func TestNameConflict(t *testing.T) {
	m, dir, d, _ := setup(t)
	must(t, os.WriteFile(d+"/a.txt", []byte("old"), 0o644))
	b := []byte("new")
	to, err := Small(dir, "a.txt", 3, 0, bytes.NewReader(b), xxhash.Sum64(b))
	must(t, err)
	u, _ := m.Start("me", dir, "a.txt", 3, 0, false)
	must(t, send(u, b, 0))
	to2, err := m.Finish(u)
	must(t, err)
	old, _ := os.ReadFile(d + "/a.txt")
	if to.Rel != "a (2).txt" || to2.Rel != "a (3).txt" || string(old) != "old" {
		t.Error(to.Rel, to2.Rel, string(old))
	}
}

func TestSmallAndEmpty(t *testing.T) {
	m, dir, d, state := setup(t)
	if _, err := Small(dir, "bad", 3, 0, strings.NewReader("abc"), 1); !errors.Is(err, ErrHash) {
		t.Error(err)
	}
	for _, n := range []string{"../x", "a/b", ".koppu-x", ""} {
		if _, err := Small(dir, n, 0, 0, strings.NewReader(""), xxhash.Sum64(nil)); err == nil {
			t.Errorf("the name %q was accepted", n)
		}
		if _, err := m.Start("me", dir, n, 1, 0, false); err == nil {
			t.Errorf("the name %q was accepted", n)
		}
	}
	_, err := Small(dir, "empty", 0, 0, strings.NewReader(""), xxhash.Sum64(nil))
	must(t, err)
	u, err := m.Start("me", dir, "empty2", 0, 0, false)
	must(t, err)
	_, err = m.Finish(u)
	must(t, err)
	clean(t, d, state, 2)
}

func TestCancelAndExpire(t *testing.T) {
	m, dir, d, state := setup(t)
	u, _ := m.Start("me", dir, "x", Part, 0, false)
	m.Cancel(u)
	clean(t, d, state, 0)
	v, _ := m.Start("me", dir, "y", Part, 0, false)
	m.Expire()
	if _, err := m.Get(v.ID, "me"); err != nil {
		t.Error("a new upload was removed")
	}
	v.used = time.Now().Add(-maxAge * 2)
	m.Expire()
	clean(t, d, state, 0)
}

func TestLostAnswer(t *testing.T) {
	m, dir, d, state := setup(t)
	b := []byte("abc")
	for range 2 {
		to, err := Small(dir, "s", 3, 1000, bytes.NewReader(b), xxhash.Sum64(b))
		must(t, err)
		if to.Rel != "s" {
			t.Error("a second copy:", to.Rel)
		}
	}
	c := []byte("abd") // Same size and time, but different content.
	to, err := Small(dir, "s", 3, 1000, bytes.NewReader(c), xxhash.Sum64(c))
	must(t, err)
	if to.Rel != "s (2)" {
		t.Error(to.Rel)
	}
	u, _ := m.Start("me", dir, "x", 3, 0, false)
	must(t, send(u, b, 0))
	_, err = m.Finish(u)
	must(t, err)
	if to, ok := m.Ended(u.ID, "me"); !ok || to.Rel != "x" {
		t.Error("the server forgot the upload")
	}
	if _, ok := m.Ended(u.ID, "other"); ok {
		t.Error("a different user sees the upload")
	}
	clean(t, d, state, 3)
}

func TestSizeLimit(t *testing.T) {
	m, l, d, state := setup(t)
	for _, n := range []int64{maxSize + 1, 1 << 62, 1<<63 - 1} {
		if _, err := m.Start("u", l, "a", n, 1, false); !errors.Is(err, ErrSpace) {
			t.Error(n, err)
		}
	}
	clean(t, d, state, 0)
}
