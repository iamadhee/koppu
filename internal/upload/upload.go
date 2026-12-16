// Package upload receives files in parts. The parts can arrive in parallel and in
// any order. After a connection drop or a restart of the server, the upload
// continues with the parts that are missing.
//
// Each part goes directly to its place in a temporary file in the target
// directory, so there is no step that joins the parts. The file gets its real
// name only after all parts are complete and checked.
package upload

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/iamadhee/koppu/internal/store"
)

// Part is the size of one part. A client sends 4 parts at the same time, so a
// connection drop loses 8 MB at most.
const Part = 2 << 20

const maxAge = 7 * 24 * time.Hour

// maxGuest is the limit for the open uploads of one share link.
const maxGuest = 200

// maxSize is the limit for one file: 16 TiB.
const maxSize = 16 << 40

var (
	ErrHash  = errors.New("the part was damaged in transit")
	ErrPart  = errors.New("this part is not valid")
	ErrBusy  = errors.New("this part arrives on a different connection")
	ErrOpen  = errors.New("some parts are missing")
	ErrSpace = errors.New("the disk does not have sufficient space")
	ErrMany  = errors.New("too many uploads are open; try again later")
)

// Meta describes an upload. The server writes it to the disk once.
type Meta struct {
	ID    string `json:"id"`
	User  string `json:"user"`
	Dir   string `json:"dir"`
	Name  string `json:"name"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"` // milliseconds
	Tmp   string `json:"tmp"`
}

type Upload struct {
	Meta
	mu    sync.Mutex
	dir   store.Loc
	f     *os.File
	log   *os.File
	have  []bool
	busy  []bool
	left  int
	inUse int
	used  time.Time
	done  bool
}

type Manager struct {
	mu    sync.Mutex
	st    *store.Store
	state string
	m     map[string]*Upload
	ended map[string]ended
}

// ended is an upload that is complete. The client asks again if it did not get the answer.
type ended struct {
	user string
	to   store.Loc
	at   time.Time
}

func New(st *store.Store, state string) (*Manager, error) {
	if err := os.MkdirAll(state, 0o700); err != nil {
		return nil, err
	}
	m := &Manager{st: st, state: state, m: map[string]*Upload{}, ended: map[string]ended{}}
	files, _ := filepath.Glob(filepath.Join(state, "*.json"))
	for _, p := range files {
		if err := m.load(p); err != nil {
			slog.Warn("removed an upload that cannot continue", "error", err)
		}
	}
	return m, nil
}

func parts(size int64) int { return int((size + Part - 1) / Part) }

// Start makes a new upload. If the same user started the same file before, it
// returns that upload, so that the client sends only the missing parts. A guest uses
// disk space only for the data that arrives.
func (m *Manager) Start(user string, dir store.Loc, name string, size, mtime int64, guest bool) (*Upload, error) {
	if !dir.Write {
		return nil, store.ErrReadOnly
	}
	if !store.ValidName(name) || size < 0 {
		return nil, store.ErrBadPath
	}
	if size > maxSize { // The list of the parts uses memory before the disk refuses the size.
		return nil, ErrSpace
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	open := 0
	for _, u := range m.m {
		if u.User == user {
			open++
		}
		if u.User == user && u.Dir == dir.Virtual() && u.Name == name && u.Size == size && u.Mtime == mtime {
			u.mu.Lock()
			done := u.done
			u.used = time.Now()
			u.mu.Unlock()
			if !done {
				return u, nil
			}
		}
	}
	if guest && open >= maxGuest {
		return nil, ErrMany
	}
	id := rand.Text()
	u := &Upload{Meta: Meta{id, user, dir.Virtual(), name, size, mtime, store.Private + "upload-" + id}, dir: dir, used: time.Now()}
	u.have, u.busy, u.left = make([]bool, parts(size)), make([]bool, parts(size)), parts(size)
	var err error
	if u.f, err = dir.Root.OpenFile(dir.Join(u.Tmp).Rel, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o666); err != nil {
		return nil, store.Clean(err)
	}
	if guest {
		err = u.f.Truncate(size)
	} else {
		err = reserve(u.f, size)
	}
	if err == nil {
		b, _ := json.Marshal(u.Meta)
		if err = os.WriteFile(m.file(id, "json"), b, 0o600); err == nil {
			u.log, err = os.OpenFile(m.file(id, "log"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600)
		}
	}
	if err != nil {
		m.drop(u)
		return nil, store.Clean(err)
	}
	m.m[id] = u
	return u, nil
}

func (m *Manager) file(id, ext string) string { return filepath.Join(m.state, id+"."+ext) }

// load continues an upload from before a restart. The log has the number and the
// hash of each part. A power cut can lose data that the log already names, so
// load reads each part again and compares it.
func (m *Manager) load(p string) (err error) {
	var u Upload
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	id := strings.TrimSuffix(filepath.Base(p), ".json")
	if err = json.Unmarshal(b, &u.Meta); err != nil || u.ID != id {
		os.Remove(p)
		os.Remove(m.file(id, "log"))
		return fmt.Errorf("%s: the state is not readable", id)
	}
	defer func() {
		if err != nil {
			m.drop(&u)
		}
	}()
	// Resolve refuses private names, so it gets only the directory.
	if u.dir, err = m.st.Resolve(u.Dir); err != nil {
		return err
	}
	st, err := os.Stat(p)
	if err != nil {
		return err
	}
	u.used = st.ModTime()
	if l, e := os.Stat(m.file(id, "log")); e == nil && l.ModTime().After(u.used) {
		u.used = l.ModTime()
	}
	if u.f, err = u.dir.Root.OpenFile(u.dir.Join(u.Tmp).Rel, os.O_RDWR, 0); err != nil {
		return store.Clean(err)
	}
	if u.log, err = os.OpenFile(m.file(id, "log"), os.O_CREATE|os.O_RDWR|os.O_APPEND, 0o600); err != nil {
		return err
	}
	u.have, u.busy, u.left = make([]bool, parts(u.Size)), make([]bool, parts(u.Size)), parts(u.Size)
	buf := make([]byte, Part)
	var rec [12]byte
	for {
		if _, e := io.ReadFull(u.log, rec[:]); e != nil {
			break
		}
		n, sum := int(binary.LittleEndian.Uint32(rec[:])), binary.LittleEndian.Uint64(rec[4:])
		if n >= len(u.have) || u.have[n] {
			continue
		}
		part := buf[:u.partSize(n)]
		if _, e := u.f.ReadAt(part, int64(n)*Part); e == nil && xxhash.Sum64(part) == sum {
			u.have[n] = true
			u.left--
		}
	}
	m.m[id] = &u
	return nil
}

func (m *Manager) Get(id, user string) (*Upload, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if u := m.m[id]; u != nil && u.User == user {
		return u, nil
	}
	return nil, store.ErrNotFound
}

// Have gives the state of the parts: "1" for a part that is complete.
func (u *Upload) Have() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	b := make([]byte, len(u.have))
	for i, h := range u.have {
		b[i] = '0'
		if h {
			b[i] = '1'
		}
	}
	return string(b)
}

func (u *Upload) partSize(n int) int64 { return min(Part, u.Size-int64(n)*Part) }

var bufs = sync.Pool{New: func() any { b := make([]byte, 256<<10); return &b }}

// Write stores one part. sum is the hash that the client made from the same data.
func (u *Upload) Write(n int, body io.Reader, sum uint64) error {
	u.mu.Lock()
	if n < 0 || n >= len(u.have) || u.done {
		u.mu.Unlock()
		return ErrPart
	}
	if u.have[n] {
		u.mu.Unlock()
		return nil
	}
	if u.busy[n] { // An old connection is not closed yet.
		u.mu.Unlock()
		return ErrBusy
	}
	u.busy[n] = true
	u.inUse++
	u.used = time.Now()
	u.mu.Unlock()

	size := u.partSize(n)
	h := xxhash.New()
	buf := bufs.Get().(*[]byte)
	w := io.NewOffsetWriter(u.f, int64(n)*Part)
	got, err := io.CopyBuffer(struct{ io.Writer }{io.MultiWriter(w, h)}, struct{ io.Reader }{io.LimitReader(body, size+1)}, *buf)
	bufs.Put(buf)
	switch {
	case err != nil:
	case got != size:
		err = ErrPart
	case h.Sum64() != sum:
		err = ErrHash
	}

	u.mu.Lock()
	defer u.mu.Unlock()
	u.busy[n] = false
	u.inUse--
	if err != nil {
		return store.Clean(err)
	}
	if got > size || u.done {
		return ErrPart
	}
	var rec [12]byte
	binary.LittleEndian.PutUint32(rec[:], uint32(n))
	binary.LittleEndian.PutUint64(rec[4:], sum)
	if _, err := u.log.Write(rec[:]); err != nil {
		return store.Clean(err)
	}
	u.have[n] = true
	u.left--
	return nil
}

// Finish gives the file its real name. It does not overwrite a file.
func (m *Manager) Finish(u *Upload) (store.Loc, error) {
	to, err := m.finish(u)
	if err == nil {
		// Start takes m.mu before u.mu. Do not take them here in the opposite order.
		m.mu.Lock()
		delete(m.m, u.ID)
		m.ended[u.ID] = ended{u.User, to, time.Now()}
		m.mu.Unlock()
	}
	return to, err
}

// Ended returns the file of an upload that completed a short time ago.
func (m *Manager) Ended(id, user string) (store.Loc, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.ended[id]
	return e.to, ok && e.user == user
}

func (m *Manager) finish(u *Upload) (store.Loc, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.done {
		return store.Loc{}, store.ErrNotFound
	}
	if u.left > 0 || u.inUse > 0 {
		return store.Loc{}, ErrOpen
	}
	if err := u.f.Sync(); err != nil {
		return store.Loc{}, store.Clean(err)
	}
	to, err := publish(u.dir, u.Tmp, u.Name, u.Mtime)
	if err != nil {
		return store.Loc{}, err
	}
	u.done = true
	m.drop(u)
	return to, nil
}

func publish(dir store.Loc, tmp, name string, mtime int64) (store.Loc, error) {
	t := dir.Join(tmp)
	if mtime > 0 {
		dir.Root.Chtimes(t.Rel, time.Time{}, time.UnixMilli(mtime))
	}
	to, err := store.Claim(dir, name, false)
	if err != nil {
		return store.Loc{}, err
	}
	if err := dir.Root.Rename(t.Rel, to.Rel); err != nil {
		dir.Root.Remove(to.Rel)
		return store.Loc{}, store.Clean(err)
	}
	return to, nil
}

func same(l store.Loc, b []byte, mtime int64) bool {
	f, st, err := l.Open()
	if err != nil {
		return false
	}
	defer f.Close()
	if st.Size() != int64(len(b)) || st.ModTime().UnixMilli() != mtime {
		return false
	}
	old, err := io.ReadAll(f)
	return err == nil && bytes.Equal(old, b)
}

// Small stores a small file from one request.
func Small(dir store.Loc, name string, size, mtime int64, body io.Reader, sum uint64) (store.Loc, error) {
	if !dir.Write {
		return store.Loc{}, store.ErrReadOnly
	}
	if !store.ValidName(name) || size > Part || size < 0 {
		return store.Loc{}, store.ErrBadPath
	}
	b, err := io.ReadAll(io.LimitReader(body, size+1))
	if err != nil {
		return store.Loc{}, err
	}
	if int64(len(b)) != size {
		return store.Loc{}, ErrPart
	}
	if xxhash.Sum64(b) != sum {
		return store.Loc{}, ErrHash
	}
	if l := dir.Join(name); mtime > 0 && same(l, b, mtime) {
		return l, nil // The client did not get the answer, and sends the file again.
	}
	tmp := store.Private + "upload-" + rand.Text()
	t := dir.Join(tmp)
	f, err := dir.Root.OpenFile(t.Rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		return store.Loc{}, store.Clean(err)
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	var to store.Loc
	if err == nil {
		to, err = publish(dir, tmp, name, mtime)
	}
	if err != nil {
		dir.Root.Remove(t.Rel)
	}
	return to, store.Clean(err)
}

// Cancel stops an upload and removes its data.
func (m *Manager) Cancel(u *Upload) {
	m.mu.Lock()
	delete(m.m, u.ID)
	m.mu.Unlock()
	u.mu.Lock()
	defer u.mu.Unlock()
	u.done = true
	m.drop(u)
}

// drop closes the files of an upload and removes its state and its temporary file.
func (m *Manager) drop(u *Upload) {
	if u.f != nil {
		u.f.Close()
	}
	if u.log != nil {
		u.log.Close()
	}
	if u.dir.Folder != nil {
		u.dir.Root.Remove(u.dir.Join(u.Tmp).Rel)
	}
	os.Remove(m.file(u.ID, "log"))
	os.Remove(m.file(u.ID, "json"))
}

// Expire removes the uploads that nobody continued for 7 days.
func (m *Manager) Expire() {
	m.mu.Lock()
	for id, e := range m.ended {
		if time.Since(e.at) > time.Hour {
			delete(m.ended, id)
		}
	}
	var old []*Upload
	for _, u := range m.m {
		u.mu.Lock()
		if u.inUse == 0 && time.Since(u.used) > maxAge {
			old = append(old, u)
		}
		u.mu.Unlock()
	}
	m.mu.Unlock()
	for _, u := range old {
		m.Cancel(u)
	}
}

// Close closes the files. The uploads continue after the next start.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, u := range m.m {
		u.mu.Lock()
		u.done = true
		u.f.Close()
		u.log.Close()
		u.mu.Unlock()
	}
}
