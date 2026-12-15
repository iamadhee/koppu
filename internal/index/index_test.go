package index

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/iamadhee/koppu/internal/store"
)

func setup(t testing.TB, files ...string) (*Index, *store.Store, string) {
	d := t.TempDir()
	for _, f := range files {
		write(t, d, f)
	}
	s, err := store.New([]store.Folder{{Name: "F", Path: d, Write: true}})
	if err != nil {
		t.Fatal(err)
	}
	ix := New(s)
	ix.Scan(t.Context())
	return ix, s, d
}
func write(t testing.TB, d, f string) {
	p := filepath.Join(d, f)
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(f), 0o644); err != nil {
		t.Fatal(err)
	}
}
func all(*store.Folder) bool { return true }
func find(ix *Index, q string) (out []string) {
	for _, h := range ix.Search(q, 50, all) {
		out = append(out, h.Path)
	}
	return
}
func want(t *testing.T, got []string, w ...string) {
	t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(w) {
		t.Errorf("got %v, want %v", got, w)
	}
}

func TestSearch(t *testing.T) {
	ix, _, _ := setup(t, "Movies/Sintel (2010) 4K.mkv", "Movies/Sintel.srt", "using.txt", "கோப்பு.txt", "a/b/Cousin.JPG")
	want(t, find(ix, "SINTEL"), "/F/Movies/Sintel.srt", "/F/Movies/Sintel (2010) 4K.mkv")
	want(t, find(ix, "4k sint"), "/F/Movies/Sintel (2010) 4K.mkv")
	want(t, find(ix, "cousin"), "/F/a/b/Cousin.JPG")
	want(t, find(ix, "கோப்பு"), "/F/கோப்பு.txt")
	want(t, find(ix, "F"))
	want(t, find(ix, "  "))
	if h := ix.Search("sintel", 50, func(*store.Folder) bool { return false }); h != nil {
		t.Error("the search shows a folder that the user cannot open")
	}
}

func TestSearchOrder(t *testing.T) {
	ix, _, _ := setup(t, "File 1099.txt", "File 99.txt", "File 990.txt")
	want(t, find(ix, "file 99"), "/F/File 99.txt", "/F/File 990.txt", "/F/File 1099.txt")
}

func TestRefresh(t *testing.T) {
	ix, s, d := setup(t, "a/1.txt", "a/b/2.txt", "c.txt")
	root, _ := s.Resolve("/F")
	size := func() int64 { return ix.Info(root).Size }
	if size() != int64(len("a/1.txt"+"a/b/2.txt"+"c.txt")) {
		t.Fatal("size", size())
	}
	os.RemoveAll(d + "/a/b")
	write(t, d, "a/new/deep/3.jpg")
	a, _ := s.Resolve("/F/a")
	ix.Refresh(t.Context(), a)
	want(t, find(ix, "2.txt"))
	want(t, find(ix, "3.jpg"), "/F/a/new/deep/3.jpg")
	if size() != int64(len("a/1.txt"+"a/new/deep/3.jpg"+"c.txt")) {
		t.Error("size after the change", size())
	}
	// A refresh of a directory that the index does not know yet.
	write(t, d, "x/y/z.txt")
	y, _ := s.Resolve("/F/x/y")
	ix.Refresh(t.Context(), y)
	want(t, find(ix, "z.txt"), "/F/x/y/z.txt")
	// The result must be the same as the result of a new scan.
	before, n := size(), ix.Len()
	ix.Scan(t.Context())
	if size() != before || ix.Len() != n {
		t.Errorf("the refresh and the scan are different: %d %d, %d %d", before, size(), n, ix.Len())
	}
	if c := ix.Dirs(mustLoc(s, "/F/a/new"))["deep"]; c.Cover != "3.jpg" || c.Count != 1 {
		t.Error(c)
	}
}
func mustLoc(s *store.Store, p string) store.Loc { l, _ := s.Resolve(p); return l }

func TestLinkCircle(t *testing.T) {
	ix, _, d := setup(t, "a/1.txt")
	os.Symlink("..", d+"/a/loop")
	ix.Scan(t.Context())
	if ix.Len() != 4 {
		t.Error("items", ix.Len())
	}
}

func TestWatch(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the watch works only on Linux")
	}
	ix, _, d := setup(t, "a/1.txt")
	ch := make(chan string, 100)
	go ix.Run(t.Context(), func(l store.Loc) { ch <- l.Virtual() })
	time.Sleep(300 * time.Millisecond)
	write(t, d, "a/new/2.txt")
	for end := time.After(5 * time.Second); len(find(ix, "2.txt")) == 0; {
		select {
		case <-end:
			t.Fatal("the change did not arrive")
		case <-time.After(20 * time.Millisecond):
		}
	}
	write(t, d, "a/new/3.txt") // The new directory must also be watched.
	for end := time.After(5 * time.Second); len(find(ix, "3.txt")) == 0; {
		select {
		case <-end:
			t.Fatal("the change in the new directory did not arrive")
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func TestTouch(t *testing.T) {
	ix, s, d := setup(t, "a/1.txt")
	ch := make(chan string, 10)
	go ix.Run(t.Context(), func(l store.Loc) { ch <- l.Virtual() })
	write(t, d, "a/2.txt")
	for range 20 {
		ix.Touch(mustLoc(s, "/F/a"))
	}
	select {
	case p := <-ch:
		if p != "/F/a" || len(find(ix, "2.txt")) != 1 {
			t.Error(p)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no refresh")
	}
}

// big makes an index of n files without a disk.
func big(n int) *Index {
	ix := &Index{n: make([]node, 1), roots: map[*store.Folder]uint32{}}
	f := &store.Folder{Name: "F"}
	root := ix.add(0, store.Entry{Name: "F", Dir: true})
	ix.roots[f] = root
	words := []string{"Holiday", "invoice", "IMG", "report", "Screenshot", "budget", "notes", "Project"}
	dir := root
	for i := range n {
		if i%200 == 0 {
			dir = ix.add(root, store.Entry{Name: fmt.Sprintf("Folder %d", i/200), Dir: true})
		}
		ix.add(dir, store.Entry{Name: fmt.Sprintf("%s_%07d_final.jpg", words[i%8], i), Size: 1000})
	}
	return ix
}

func BenchmarkSearch1M(b *testing.B) {
	ix := big(1_000_000)
	b.ReportMetric(float64(len(ix.n)*32+len(ix.names)+len(ix.upper)*8)/1e6, "MB")
	for _, q := range []string{"0777777", "holiday", "a", "budget 99", "nothing-has-this"} {
		b.Run(q, func(b *testing.B) {
			for b.Loop() {
				ix.Search(q, 50, all)
			}
		})
	}
}
