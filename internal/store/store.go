// Package store gives safe access to the configured folders.
//
// All file access goes through os.Root. Thus a path cannot leave its folder,
// also not through a symbolic link.
package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
)

// Private is the prefix of the files that Koppu makes in a folder.
// Koppu never lists them, and a request cannot name them.
const Private = ".koppu-"

// IsPrivate reports if Koppu made this name. Some disks ignore case, so ".KOPPU-trash"
// can open the same directory as ".koppu-trash".
func IsPrivate(n string) bool {
	return strings.HasPrefix(n, ".") && strings.HasPrefix(strings.ToLower(n), Private)
}

var (
	ErrNotFound = errors.New("not found")
	ErrReadOnly = errors.New("this folder is read-only")
	ErrBadPath  = errors.New("this path is not valid")
	ErrExists   = errors.New("a file with this name exists")
	ErrNotFile  = errors.New("this is not a regular file")
	ErrDevice   = errors.New("the trash folder is on a different disk")
)

type Folder struct {
	Name  string
	Path  string
	Write bool
	Root  *os.Root
}

type Store struct{ Folders []*Folder }

// Loc is a place in a folder. Rel is "." for the folder itself.
type Loc struct {
	*Folder
	Rel string
}

func New(folders []Folder) (*Store, error) {
	s := &Store{}
	seen := map[string]bool{}
	for _, f := range folders {
		if f.Name == "" || strings.ContainsAny(f.Name, "/\x00") || f.Name == "." || f.Name == ".." {
			return nil, fmt.Errorf("folder name %q is not valid", f.Name)
		}
		if seen[f.Name] {
			return nil, fmt.Errorf("two folders have the name %q", f.Name)
		}
		seen[f.Name] = true
		r, err := os.OpenRoot(f.Path)
		if err != nil {
			return nil, fmt.Errorf("folder %q: %w", f.Name, err)
		}
		f.Root = r
		s.Folders = append(s.Folders, &f)
	}
	if len(s.Folders) == 0 {
		return nil, errors.New("no folder is configured")
	}
	return s, nil
}

// Resolve changes a virtual path, such as "/Files/a/b.txt", into a location.
func (s *Store) Resolve(v string) (Loc, error) {
	if strings.ContainsRune(v, 0) || !strings.HasPrefix(v, "/") {
		return Loc{}, ErrBadPath
	}
	for seg := range strings.SplitSeq(v, "/") {
		if seg == ".." || IsPrivate(seg) {
			return Loc{}, ErrBadPath
		}
	}
	name, rel, _ := strings.Cut(strings.TrimPrefix(path.Clean(v), "/"), "/")
	for _, f := range s.Folders {
		if f.Name == name {
			if rel == "" {
				rel = "."
			}
			return Loc{f, rel}, nil
		}
	}
	return Loc{}, ErrNotFound
}

// Virtual is the opposite of Resolve.
func (l Loc) Virtual() string { return path.Join("/", l.Name, l.Rel) }
func (l Loc) Base() string    { return path.Base(l.Virtual()) }
func (l Loc) Dir() Loc        { return Loc{l.Folder, path.Dir(l.Rel)} }
func (l Loc) IsRoot() bool    { return l.Rel == "." }
func (l Loc) Join(name string) Loc {
	return Loc{l.Folder, path.Join(l.Rel, name)}
}

// ValidName reports if a user can give this name to a file.
func ValidName(n string) bool {
	return n != "" && n != "." && n != ".." && len(n) <= 255 &&
		!strings.ContainsAny(n, "/\x00") && !IsPrivate(n)
}

// Open opens a regular file. It refuses pipes and devices, because they can block.
func (l Loc) Open() (*os.File, fs.FileInfo, error) {
	st, err := l.Root.Stat(l.Rel)
	if err != nil {
		return nil, nil, Clean(err)
	}
	if !st.Mode().IsRegular() {
		return nil, nil, ErrNotFile
	}
	f, err := l.Root.Open(l.Rel)
	if err != nil {
		return nil, nil, Clean(err)
	}
	return f, st, nil
}

type Entry struct {
	Name  string
	Dir   bool
	Link  bool
	Size  int64
	Mtime int64
	Nano  int64 // the same time in nanoseconds
}

// ReadDir lists a directory from the disk. The order is not specified.
func (l Loc) ReadDir() ([]Entry, error) {
	dir, err := l.Root.OpenRoot(l.Rel)
	if err != nil {
		return nil, Clean(err)
	}
	defer dir.Close()
	d, err := dir.Open(".")
	if err != nil {
		return nil, Clean(err)
	}
	defer d.Close()
	// Get only the names here: d.ReadDir also gets the details, but one after the other.
	list, err := d.Readdirnames(-1)
	if err != nil && len(list) == 0 {
		return nil, Clean(err)
	}
	// Each item needs a system call for its size and time. Many at the same time are faster.
	parts := min(runtime.NumCPU(), 1+len(list)/500)
	res := make([][]Entry, parts)
	var wg sync.WaitGroup
	for p := range parts {
		wg.Go(func() { res[p] = l.entries(dir, list[len(list)*p/parts:len(list)*(p+1)/parts]) })
	}
	wg.Wait()
	return slices.Concat(res...), nil
}

func (l Loc) entries(dir *os.Root, list []string) []Entry {
	out := make([]Entry, 0, len(list))
	for _, n := range list {
		if IsPrivate(n) {
			continue
		}
		st, err := dir.Lstat(n)
		if err != nil {
			continue // The file went away after the directory was read.
		}
		link := st.Mode()&fs.ModeSymlink != 0
		if link {
			// A link that leaves the folder gives an error here, so the user does not see it.
			if st, err = l.Root.Stat(path.Join(l.Rel, n)); err != nil {
				continue
			}
		}
		if !st.IsDir() && !st.Mode().IsRegular() {
			continue
		}
		en := Entry{Name: n, Dir: st.IsDir(), Link: link, Mtime: st.ModTime().Unix(), Nano: st.ModTime().UnixNano()}
		if !en.Dir {
			en.Size = st.Size()
		}
		out = append(out, en)
	}
	return out
}

// Clean changes a system error into an error that has no server path in it.
func Clean(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, fs.ErrExist):
		return ErrExists
	case strings.HasSuffix(err.Error(), "path escapes from parent"): // os does not export this error.
		return ErrNotFound
	case strings.HasSuffix(err.Error(), "not a directory"): // The same for a root.
		return syscall.ENOTDIR
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}
