package store

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func setup(t *testing.T) (*Store, string) {
	t.Helper()
	d := t.TempDir()
	for _, p := range []string{"a/sub", "b", "ro"} {
		must(t, os.MkdirAll(filepath.Join(d, p), 0o755))
	}
	must(t, os.WriteFile(filepath.Join(d, "secret.txt"), []byte("secret"), 0o600))
	must(t, os.WriteFile(filepath.Join(d, "a/one.txt"), []byte("one"), 0o644))
	must(t, os.WriteFile(filepath.Join(d, "a/sub/two.txt"), []byte("two"), 0o644))
	must(t, os.WriteFile(filepath.Join(d, "ro/r.txt"), []byte("r"), 0o644))
	s, err := New([]Folder{{Name: "A", Path: d + "/a", Write: true}, {Name: "B", Path: d + "/b", Write: true}, {Name: "RO", Path: d + "/ro"}})
	must(t, err)
	return s, d
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func loc(t *testing.T, s *Store, p string) Loc {
	t.Helper()
	l, err := s.Resolve(p)
	must(t, err)
	return l
}
func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	must(t, err)
	return string(b)
}

func TestPathCannotLeaveFolder(t *testing.T) {
	s, d := setup(t)
	for _, p := range []string{"/A/../../secret.txt", "/A/..", "..", "/A/sub/../../../secret.txt", "A/one.txt", "/A/\x00", "/A/.koppu-trash/x", "/None/x", "/"} {
		if l, err := s.Resolve(p); err == nil {
			t.Errorf("%q resolved to %v", p, l.Rel)
		}
	}
	must(t, os.Symlink(d+"/secret.txt", d+"/a/link"))
	must(t, os.Symlink("../secret.txt", d+"/a/link2"))
	must(t, os.Symlink(d, d+"/a/up"))
	for _, p := range []string{"/A/link", "/A/link2", "/A/up/secret.txt"} {
		if f, _, err := loc(t, s, p).Open(); err == nil {
			f.Close()
			t.Errorf("%s opened a file outside the folder", p)
		}
	}
	list, err := loc(t, s, "/A").ReadDir()
	must(t, err)
	if len(list) != 2 {
		t.Errorf("the list shows links that leave the folder: %v", list)
	}
}

func TestReadOnlyFolder(t *testing.T) {
	s, d := setup(t)
	ro := loc(t, s, "/RO/r.txt")
	_, e1 := ro.Rename("x")
	_, e2 := ro.Trash("me", 0)
	_, e3 := ro.Move(t.Context(), loc(t, s, "/A"), nil)
	_, e4 := loc(t, s, "/A/one.txt").Copy(t.Context(), loc(t, s, "/RO"), nil)
	for i, err := range []error{e1, e2, e3, e4, ro.Delete(), loc(t, s, "/RO/n").Mkdir()} {
		if !errors.Is(err, ErrReadOnly) {
			t.Errorf("operation %d: %v", i, err)
		}
	}
	if read(t, d+"/ro/r.txt") != "r" {
		t.Error("the file changed")
	}
}

func TestRenameDoesNotOverwrite(t *testing.T) {
	s, d := setup(t)
	must(t, os.WriteFile(d+"/a/three.txt", []byte("three"), 0o644))
	if _, err := loc(t, s, "/A/one.txt").Rename("three.txt"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if read(t, d+"/a/three.txt") != "three" || read(t, d+"/a/one.txt") != "one" {
		t.Error("a file was changed")
	}
	_, err := loc(t, s, "/A/one.txt").Rename("1.txt")
	must(t, err)
	_, err = loc(t, s, "/A/sub").Rename("dir")
	must(t, err)
	if read(t, d+"/a/1.txt") != "one" || read(t, d+"/a/dir/two.txt") != "two" {
		t.Error("the rename did not work")
	}
	for _, n := range []string{"", "..", "a/b", ".koppu-x"} {
		if _, err := loc(t, s, "/A/1.txt").Rename(n); !errors.Is(err, ErrBadPath) {
			t.Errorf("%q: %v", n, err)
		}
	}
}

func TestMoveAndCopy(t *testing.T) {
	s, d := setup(t)
	must(t, os.WriteFile(d+"/b/one.txt", []byte("other"), 0o644))
	old := time.Unix(1_600_000_000, 0)
	must(t, os.Chtimes(d+"/a/one.txt", old, old))
	var sum int64
	to, err := loc(t, s, "/A/one.txt").Copy(t.Context(), loc(t, s, "/B"), func(n int64) { sum += n })
	must(t, err)
	st, _ := os.Stat(d + "/b/one (2).txt")
	if to.Virtual() != "/B/one (2).txt" || read(t, d+"/b/one.txt") != "other" || sum != 3 || !st.ModTime().Equal(old) {
		t.Errorf("copy: %s %d", to.Virtual(), sum)
	}
	// "/A" and "/B" are different folders, so this is a copy and then a delete.
	_, err = loc(t, s, "/A/sub").Move(t.Context(), loc(t, s, "/B"), nil)
	must(t, err)
	if _, err := os.Stat(d + "/a/sub"); read(t, d+"/b/sub/two.txt") != "two" || err == nil {
		t.Error("the move between folders did not work")
	}
	if _, err := loc(t, s, "/B/sub").Move(t.Context(), loc(t, s, "/B/sub"), nil); !errors.Is(err, ErrBadPath) {
		t.Error("a directory moved into itself")
	}
	_, err = loc(t, s, "/B/one.txt").Move(t.Context(), loc(t, s, "/B/sub"), nil)
	must(t, err)
	if read(t, d+"/b/sub/one.txt") != "other" {
		t.Error("the move in one folder did not work")
	}
}

func TestTrashAndRestore(t *testing.T) {
	s, d := setup(t)
	x, err := loc(t, s, "/A/sub/two.txt").Trash("me", 0)
	must(t, err)
	if list, _ := loc(t, s, "/A").ReadDir(); len(list) != 2 {
		t.Error("the list shows the trash folder")
	}
	must(t, os.Remove(d+"/a/sub")) // Restore must make the directory again.
	_, err = s.Restore(x.ID)
	must(t, err)
	if read(t, d+"/a/sub/two.txt") != "two" || len(s.Folders[0].ListTrash()) != 0 {
		t.Error("the restore did not work")
	}
	y, err := loc(t, s, "/A/one.txt").Trash("me", 0)
	must(t, err)
	must(t, os.WriteFile(d+"/a/one.txt", []byte("new"), 0o644))
	to, err := s.Restore(y.ID)
	must(t, err)
	if to.Base() != "one (2).txt" || read(t, d+"/a/one.txt") != "new" {
		t.Error("the restore replaced a newer file")
	}
	for _, id := range []string{"A/..", "A/", "A/../../x", "X/1", ""} {
		if s.Purge(id) == nil {
			t.Errorf("purge accepted %q", id)
		}
	}
	z, _ := loc(t, s, "/A/one.txt").Trash("me", 0)
	if n := s.PurgeOld(time.Hour); n != 0 {
		t.Error("a new item was removed")
	}
	if n := s.PurgeOld(-time.Hour); n != 1 {
		t.Error("an old item was not removed")
	}
	if _, _, err := s.TrashItem(z.ID); err == nil {
		t.Error("the item is still there")
	}
}

func TestClaimGivesEachRequestItsOwnName(t *testing.T) {
	s, _ := setup(t)
	var mu sync.Mutex
	var wg sync.WaitGroup
	got := map[string]bool{}
	for range 50 {
		wg.Go(func() {
			l, err := Claim(loc(t, s, "/B"), "x.txt", false)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || got[l.Rel] {
				t.Errorf("%v %v", l.Rel, err)
			}
			got[l.Rel] = true
		})
	}
	wg.Wait()
}

func TestReadDirMany(t *testing.T) {
	d := t.TempDir()
	for i := range 2345 {
		os.WriteFile(filepath.Join(d, strconv.Itoa(i)), []byte("x"), 0o644)
	}
	s, err := New([]Folder{{Name: "M", Path: d}})
	if err != nil {
		t.Fatal(err)
	}
	list, err := loc(t, s, "/M").ReadDir()
	if err != nil || len(list) != 2345 {
		t.Fatal(len(list), err)
	}
	seen := map[string]bool{}
	for _, e := range list {
		seen[e.Name] = true
	}
	if len(seen) != 2345 {
		t.Error("some items appear two times")
	}
}

// Some disks ignore case.
func TestPrivateNamesInCapitalLetters(t *testing.T) {
	s, _ := setup(t)
	for _, n := range []string{".koppu-trash", ".KOPPU-trash", ".Koppu-x", ".\u212aoppu-trash"} {
		if _, err := s.Resolve("/" + s.Folders[0].Name + "/" + n + "/a"); !errors.Is(err, ErrBadPath) || ValidName(n) {
			t.Error(n, err)
		}
	}
	if !ValidName(".koppu") || !ValidName("koppu-a") {
		t.Error("a normal name is refused")
	}
}

// Another program can change the information file in the trash.
func TestTrashStaysInItsFolder(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	s, err := New([]Folder{{Name: "A", Path: a, Write: true}, {Name: "AB", Path: b, Write: true}})
	must(t, err)
	must(t, os.WriteFile(a+"/x.txt", []byte("x"), 0o644))
	tr, err := loc(t, s, "/A/x.txt").Trash("guest", 1)
	must(t, err)
	info := a + "/" + trashDir + "/" + strings.TrimPrefix(tr.ID, "A/") + "/info.json"
	for _, v := range []string{`{"name":"x","from":"/AB"}`, `{"name":"x","from":"/A/../AB"}`, `{"name":"../x","from":"/A"}`, `{"name":"x"}`} {
		must(t, os.WriteFile(info, []byte(v), 0o600))
		if _, err := s.Restore(tr.ID); !errors.Is(err, ErrBadPath) {
			t.Error(v, err)
		}
	}
	must(t, os.WriteFile(info, []byte(`{"id":"AB/other","name":"x.txt","from":"/A/new"}`), 0o600))
	if l := s.Folders[0].ListTrash(); len(l) != 1 || l[0].ID != tr.ID {
		t.Error("the ID comes from the file", l)
	}
	if to, err := s.Restore(tr.ID); err != nil || read(t, a+"/new/x.txt") != "x" {
		t.Error(to, err)
	}
}

func TestPutKeepsTheOldVersion(t *testing.T) {
	s, d := setup(t)
	put := func(p, text string, keep bool) error {
		t.Helper()
		l := loc(t, s, p)
		tmp := l.Dir().Join(Private + "new")
		must(t, tmp.Root.WriteFile(tmp.Rel, []byte(text), 0o600))
		return l.Put(tmp, "me", keep)
	}
	must(t, put("/A/new.txt", "first", true))
	must(t, os.Chmod(d+"/a/one.txt", 0o640))
	must(t, put("/A/one.txt", "1", true))
	if got := read(t, d+"/a/one.txt") + read(t, d+"/a/new.txt"); got != "1first" {
		t.Error(got)
	}
	if st, _ := os.Stat(d + "/a/one.txt"); st.Mode().Perm() != 0o640 {
		t.Error("the new file has different rights", st.Mode())
	}
	tr := s.Folders[0].ListTrash()
	if len(tr) != 1 || tr[0].Name != "one.txt" || tr[0].Size != 3 {
		t.Fatal(tr)
	}
	to, err := s.Restore(tr[0].ID)
	must(t, err)
	if to.Rel != "one (2).txt" || read(t, d+"/a/one (2).txt") != "one" {
		t.Error("the old version is not correct", to.Rel)
	}
	must(t, put("/A/one.txt", "2", false))
	if n := len(s.Folders[0].ListTrash()); n != 0 {
		t.Error("the trash has", n)
	}
	if err := put("/A/sub", "x", true); !errors.Is(err, ErrNotFile) {
		t.Error("a file replaced a directory", err)
	}
	if err := loc(t, s, "/RO/r.txt").Put(loc(t, s, "/RO/x"), "me", true); !errors.Is(err, ErrReadOnly) {
		t.Error(err)
	}
}

func TestMoveTo(t *testing.T) {
	s, d := setup(t)
	move := func(a, b string) error { return loc(t, s, a).MoveTo(t.Context(), loc(t, s, b)) }
	must(t, move("/A/one.txt", "/A/sub/1.txt"))
	must(t, move("/A/sub", "/B/other")) // a different folder
	must(t, move("/B/other/1.txt", "/B/other/2.txt"))
	if read(t, d+"/b/other/2.txt") != "one" || read(t, d+"/b/other/two.txt") != "two" {
		t.Error("the files are not correct")
	}
	if _, err := os.Stat(d + "/a/sub"); err == nil {
		t.Error("the source is still there")
	}
	for _, x := range [][2]string{{"/B/other/2.txt", "/B/other/two.txt"}, {"/B/other", "/B/other/in"}, {"/B/other", "/A"}, {"/B/other", "/RO/x"}, {"/RO/r.txt", "/B/r.txt"}, {"/B/other", "/A/none/x"}, {"/B/none", "/A/x"}} {
		if err := move(x[0], x[1]); err == nil {
			t.Error("no error for", x)
		}
	}
	if read(t, d+"/b/other/2.txt") != "one" || read(t, d+"/b/other/two.txt") != "two" {
		t.Error("a move with an error changed a file")
	}
	for _, p := range []string{"/a", "/b"} {
		l, _ := filepath.Glob(d + p + "/" + Private + "*")
		if len(l) > 0 {
			t.Error("temporary files stay", l)
		}
	}
}
