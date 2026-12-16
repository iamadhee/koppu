package store

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Claim makes an empty file or directory with a free name and returns its location.
// "a.txt" becomes "a (2).txt" if "a.txt" exists. The system makes the name in one
// step, so two requests cannot get the same name and no file is overwritten.
func Claim(dir Loc, name string, isDir bool) (Loc, error) {
	ext := ""
	if !isDir {
		if ext = path.Ext(name); ext == name {
			ext = ""
		}
	}
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 10000; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)%s", stem, i, ext)
		}
		l := dir.Join(n)
		err := l.claim(isDir)
		if err == nil {
			return l, nil
		}
		if !errors.Is(err, ErrExists) {
			return Loc{}, err
		}
	}
	return Loc{}, ErrExists
}

// claim makes an empty file or directory with this exact name.
func (l Loc) claim(isDir bool) error {
	if isDir {
		return Clean(l.Root.Mkdir(l.Rel, 0o777))
	}
	f, err := l.Root.OpenFile(l.Rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return Clean(err)
	}
	return Clean(f.Close())
}

func (l Loc) Mkdir() error {
	if !l.Write {
		return ErrReadOnly
	}
	return Clean(l.Root.Mkdir(l.Rel, 0o777))
}

// MkdirAll makes a directory and its parents. It is not an error if it exists.
func (l Loc) MkdirAll() error {
	if !l.Write {
		return ErrReadOnly
	}
	return Clean(l.Root.MkdirAll(l.Rel, 0o777))
}

// Rename gives an item a new name in the same directory. It does not overwrite.
func (l Loc) Rename(name string) (Loc, error) {
	if !l.Write {
		return Loc{}, ErrReadOnly
	}
	if !ValidName(name) || l.IsRoot() {
		return Loc{}, ErrBadPath
	}
	to := l.Dir().Join(name)
	a, err := l.Root.Lstat(l.Rel)
	if err != nil {
		return Loc{}, Clean(err)
	}
	if b, err := to.Root.Lstat(to.Rel); err == nil {
		// On a disk that ignores case, "a" and "A" are the same file.
		if !os.SameFile(a, b) {
			return Loc{}, ErrExists
		}
		return to, Clean(l.Root.Rename(l.Rel, to.Rel))
	}
	got, err := Claim(l.Dir(), name, a.IsDir())
	if err != nil {
		return Loc{}, err
	}
	if got.Rel != to.Rel { // Another request took the name first.
		got.Root.Remove(got.Rel)
		return Loc{}, ErrExists
	}
	return to, l.replace(to)
}

// replace moves l on top of the empty item that Claim made.
func (l Loc) replace(to Loc) error {
	err := l.Root.Rename(l.Rel, to.Rel)
	if errors.Is(err, fs.ErrExist) {
		// Go does not rename a directory over an empty one. Remove it first. This cannot
		// lose data: Remove fails for a directory with files in it.
		if err = to.Root.Remove(to.Rel); err == nil {
			err = l.Root.Rename(l.Rel, to.Rel)
		}
	}
	if err != nil {
		to.Root.Remove(to.Rel)
		return Clean(err)
	}
	return nil
}

// Within reports if l is the same as dir, or is inside dir.
func (l Loc) Within(dir Loc) bool {
	return l.Folder == dir.Folder && (dir.IsRoot() || l.Rel == dir.Rel || strings.HasPrefix(l.Rel, dir.Rel+"/"))
}

// Move moves an item into a directory. If a rename is not possible, because the
// directory is on a different disk, it copies first and then removes the source.
func (l Loc) Move(ctx context.Context, dir Loc, progress func(int64)) (Loc, error) {
	if !l.Write || !dir.Write {
		return Loc{}, ErrReadOnly
	}
	if l.IsRoot() || dir.Within(l) {
		return Loc{}, ErrBadPath
	}
	if l.Dir().Virtual() == dir.Virtual() {
		return l, nil
	}
	st, err := l.Root.Lstat(l.Rel)
	if err != nil {
		return Loc{}, Clean(err)
	}
	if l.Folder == dir.Folder {
		to, err := Claim(dir, l.Base(), st.IsDir())
		if err != nil {
			return Loc{}, err
		}
		if err = l.replace(to); err == nil || !errors.Is(err, syscall.EXDEV) {
			return to, err
		}
	}
	to, err := l.Copy(ctx, dir, progress)
	if err != nil {
		return Loc{}, err
	}
	return to, Clean(l.Root.RemoveAll(l.Rel))
}

// MoveTo moves an item to an exact place. It fails if an item has this name.
func (l Loc) MoveTo(ctx context.Context, to Loc) error {
	if !l.Write || !to.Write {
		return ErrReadOnly
	}
	if l.IsRoot() || to.IsRoot() || to.Within(l) && to.Rel != l.Rel || !ValidName(to.Base()) {
		return ErrBadPath
	}
	if l.Dir().Virtual() == to.Dir().Virtual() {
		_, err := l.Rename(to.Base())
		return err
	}
	st, err := l.Root.Lstat(l.Rel)
	if err != nil {
		return Clean(err)
	}
	if l.Folder == to.Folder {
		if err := to.claim(st.IsDir()); err != nil {
			return err
		}
		if err := l.replace(to); err == nil || !errors.Is(err, syscall.EXDEV) {
			return err
		}
	}
	tmp, isDir, err := l.copyTmp(ctx, to.Dir(), nil)
	if err != nil {
		return err
	}
	if err = to.claim(isDir); err == nil {
		err = tmp.replace(to)
	}
	if err != nil {
		tmp.Root.RemoveAll(tmp.Rel)
		return err
	}
	return Clean(l.Root.RemoveAll(l.Rel))
}

// Put gives the complete file tmp, from the same directory, the name of l. If a file
// has this name, it is replaced in one step. With keep, its old content goes to the trash.
func (l Loc) Put(tmp Loc, by string, keep bool) error {
	if !l.Write {
		return ErrReadOnly
	}
	if l.IsRoot() || !ValidName(l.Base()) {
		return ErrBadPath
	}
	old, err := l.Root.Lstat(l.Rel)
	if errors.Is(err, fs.ErrNotExist) {
		if err = l.claim(false); err == nil {
			return tmp.replace(l)
		}
		if !errors.Is(err, ErrExists) {
			return err
		}
		old, err = l.Root.Lstat(l.Rel) // Another request made the file at the same time.
	}
	if err != nil {
		return Clean(err)
	}
	if old.IsDir() {
		return ErrNotFile
	}
	if old.Mode().IsRegular() {
		tmp.Root.Chmod(tmp.Rel, old.Mode().Perm())
	}
	if keep && old.Size() > 0 {
		_, err = l.toTrash(by, 0, func(item string) error {
			// With a second link, the file keeps its name until the new content is there.
			if l.Root.Link(l.Rel, item) == nil {
				return nil
			}
			return l.Root.Rename(l.Rel, item)
		})
		if err != nil && !errors.Is(err, ErrDevice) {
			return err
		}
	}
	return Clean(tmp.Root.Rename(tmp.Rel, l.Rel))
}

// Copy copies an item into a directory. On Linux, the kernel copies the data.
// If the copy fails, it removes the partial copy.
func (l Loc) Copy(ctx context.Context, dir Loc, progress func(int64)) (Loc, error) {
	tmp, isDir, err := l.copyTmp(ctx, dir, progress)
	if err != nil {
		return Loc{}, err
	}
	to, err := Claim(dir, l.Base(), isDir)
	if err != nil {
		tmp.Root.RemoveAll(tmp.Rel)
		return Loc{}, err
	}
	if err := tmp.replace(to); err != nil {
		tmp.Root.RemoveAll(tmp.Rel)
		return Loc{}, err
	}
	return to, nil
}

// copyTmp copies an item into a directory. The copy has a private name until it is complete.
func (l Loc) copyTmp(ctx context.Context, dir Loc, progress func(int64)) (tmp Loc, isDir bool, err error) {
	if !dir.Write {
		return tmp, false, ErrReadOnly
	}
	if l.IsRoot() || dir.Within(l) {
		return tmp, false, ErrBadPath
	}
	st, err := l.Root.Stat(l.Rel)
	if err != nil {
		return tmp, false, Clean(err)
	}
	tmp = dir.Join(Private + "copy-" + rand.Text())
	if err := copyTree(ctx, l, tmp, st, progress); err != nil {
		tmp.Root.RemoveAll(tmp.Rel)
		return tmp, false, Clean(err)
	}
	return tmp, st.IsDir(), nil
}

func copyTree(ctx context.Context, from, to Loc, st fs.FileInfo, progress func(int64)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if st.IsDir() {
		if err := to.Root.Mkdir(to.Rel, 0o777); err != nil {
			return err
		}
		list, err := from.ReadDir()
		if err != nil {
			return err
		}
		for _, e := range list {
			st, err := from.Root.Stat(path.Join(from.Rel, e.Name))
			if err != nil {
				return err
			}
			if err := copyTree(ctx, from.Join(e.Name), to.Join(e.Name), st, progress); err != nil {
				return err
			}
		}
		return to.Root.Chtimes(to.Rel, time.Time{}, st.ModTime())
	}
	in, st, err := from.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := to.Root.OpenFile(to.Rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, st.Mode().Perm()|0o200)
	if err != nil {
		return err
	}
	defer out.Close()
	for { // Copy in steps, so that a stop request and the progress work.
		n, err := io.CopyN(out, in, 64<<20)
		if progress != nil {
			progress(n)
		}
		if err == io.EOF {
			break
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			return err
		}
	}
	if err := out.Sync(); err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return to.Root.Chtimes(to.Rel, time.Time{}, st.ModTime())
}

// ---------- trash ----------

const trashDir = Private + "trash"

// Trashed is one item in the trash. ID has the folder name in it.
type Trashed struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	From string `json:"from"` // virtual path of the directory
	By   string `json:"by"`
	At   int64  `json:"at"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// Trash moves an item to the trash of its folder. The information file is written
// first. If the server stops between the two steps, the user's file is still in place.
func (l Loc) Trash(by string, size int64) (Trashed, error) {
	return l.toTrash(by, size, func(item string) error { return l.Root.Rename(l.Rel, item) })
}

// toTrash makes a place in the trash. Then fill puts the item there.
func (l Loc) toTrash(by string, size int64, fill func(item string) error) (Trashed, error) {
	if !l.Write {
		return Trashed{}, ErrReadOnly
	}
	if l.IsRoot() {
		return Trashed{}, ErrBadPath
	}
	st, err := l.Root.Lstat(l.Rel)
	if err != nil {
		return Trashed{}, Clean(err)
	}
	if !st.IsDir() {
		size = st.Size()
	}
	id := rand.Text()
	t := Trashed{ID: l.Name + "/" + id, Name: l.Base(), From: l.Dir().Virtual(), By: by, At: time.Now().Unix(), Dir: st.IsDir(), Size: size}
	d := path.Join(trashDir, id)
	if err := l.Root.MkdirAll(d, 0o700); err != nil {
		return Trashed{}, Clean(err)
	}
	b, _ := json.Marshal(t)
	if err = l.Root.WriteFile(path.Join(d, "info.json"), b, 0o600); err == nil {
		err = fill(path.Join(d, "item"))
	}
	if err != nil {
		l.Root.RemoveAll(d)
		if errors.Is(err, syscall.EXDEV) {
			return Trashed{}, ErrDevice
		}
		return Trashed{}, Clean(err)
	}
	return t, nil
}

// Delete removes an item permanently.
func (l Loc) Delete() error {
	if !l.Write {
		return ErrReadOnly
	}
	if l.IsRoot() {
		return ErrBadPath
	}
	return Clean(l.Root.RemoveAll(l.Rel))
}

func (f *Folder) ListTrash() []Trashed {
	d, err := f.Root.Open(trashDir)
	if err != nil {
		return nil
	}
	defer d.Close()
	names, _ := d.Readdirnames(-1)
	var out []Trashed
	for _, id := range names {
		if t, err := f.trashed(id); err == nil {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b Trashed) int { return int(b.At - a.At) })
	return out
}

func (f *Folder) trashed(id string) (t Trashed, err error) {
	if id == "" || strings.ContainsAny(id, "/.") {
		return t, ErrNotFound
	}
	b, err := f.Root.ReadFile(path.Join(trashDir, id, "info.json"))
	if err != nil {
		return t, Clean(err)
	}
	if err = json.Unmarshal(b, &t); err != nil {
		return t, err
	}
	// Other programs can change this file, so do not trust the place that it names.
	t.ID = f.Name + "/" + id
	if from := path.Clean(t.From); !ValidName(t.Name) || from != "/"+f.Name && !strings.HasPrefix(from, "/"+f.Name+"/") {
		return t, ErrBadPath
	}
	if _, err = f.Root.Lstat(path.Join(trashDir, id, "item")); err != nil {
		return t, Clean(err)
	}
	return t, nil
}

// TrashItem finds the folder of a trash ID.
func (s *Store) TrashItem(id string) (*Folder, Trashed, error) {
	name, sub, _ := strings.Cut(id, "/")
	for _, f := range s.Folders {
		if f.Name == name {
			t, err := f.trashed(sub)
			return f, t, err
		}
	}
	return nil, Trashed{}, ErrNotFound
}

// Restore puts an item back. It makes the original directory again if necessary.
func (s *Store) Restore(id string) (Loc, error) {
	f, t, err := s.TrashItem(id)
	if err != nil {
		return Loc{}, err
	}
	if !f.Write {
		return Loc{}, ErrReadOnly
	}
	dir, err := s.Resolve(t.From)
	if err != nil {
		return Loc{}, err
	}
	if err := dir.MkdirAll(); err != nil {
		return Loc{}, err
	}
	to, err := Claim(dir, t.Name, t.Dir)
	if err != nil {
		return Loc{}, err
	}
	_, sub, _ := strings.Cut(id, "/")
	d := path.Join(trashDir, sub)
	if err := (Loc{f, path.Join(d, "item")}).replace(to); err != nil {
		return Loc{}, err
	}
	f.Root.RemoveAll(d)
	return to, nil
}

// Purge removes one item from the trash permanently.
func (s *Store) Purge(id string) error {
	f, _, err := s.TrashItem(id)
	if err != nil {
		return err
	}
	if !f.Write {
		return ErrReadOnly
	}
	_, sub, _ := strings.Cut(id, "/")
	return Clean(f.Root.RemoveAll(path.Join(trashDir, sub)))
}

// PurgeOld removes the items that are older than the limit.
func (s *Store) PurgeOld(limit time.Duration) (n int) {
	for _, f := range s.Folders {
		if !f.Write {
			continue
		}
		for _, t := range f.ListTrash() {
			if time.Since(time.Unix(t.At, 0)) > limit && s.Purge(t.ID) == nil {
				n++
			}
		}
	}
	return n
}
