// Package share keeps the share links. A link gives access to one file or one
// directory without an account.
package share

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
)

var ErrLink = errors.New("this link does not exist, or it ended")

// The access of a visitor.
const (
	Read = "read" // see and download
	Add  = "add"  // only add files
	Both = "both"
)

// Link is one share link. The ID is the secret part of its address.
type Link struct {
	ID     string `json:"id"`
	Path   string `json:"path"` // virtual path of the item
	Dir    bool   `json:"dir"`
	By     string `json:"by"`
	Access string `json:"access"`
	Hash   string `json:"hash,omitempty"` // of the password
	Made   int64  `json:"made"`
	Ends   int64  `json:"ends"` // 0 for a link without an end
}

func (l Link) CanRead() bool { return l.Access != Add }
func (l Link) CanAdd() bool  { return l.Access != Read }
func (l Link) ended() bool   { return l.Ends != 0 && time.Now().Unix() >= l.Ends }

type DB struct {
	mu   sync.Mutex
	file string
	m    map[string]Link
}

func Open(dir string) (*DB, error) {
	d := &DB{file: filepath.Join(dir, "shares.json"), m: map[string]Link{}}
	b, err := os.ReadFile(d.file)
	if errors.Is(err, fs.ErrNotExist) {
		return d, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &d.m)
	}
	return d, err
}

// change replaces the links only if the disk has them.
func (d *DB) change(f func(m map[string]Link)) error {
	m := maps.Clone(d.m)
	f(m)
	if err := auth.Save(d.file, m); err != nil {
		return err
	}
	d.m = m
	return nil
}

// Add gives the link its ID.
func (d *DB) Add(l Link) (Link, error) {
	l.ID, l.Made = rand.Text(), time.Now().Unix()
	d.mu.Lock()
	defer d.mu.Unlock()
	return l, d.change(func(m map[string]Link) { m[l.ID] = l })
}

func (d *DB) Get(id string) (Link, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if l, ok := d.m[id]; ok && !l.ended() {
		return l, nil
	}
	return Link{}, ErrLink
}

func (d *DB) List() []Link {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []Link{}
	for _, l := range d.m {
		if !l.ended() {
			out = append(out, l)
		}
	}
	return out
}

func (d *DB) Remove(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.change(func(m map[string]Link) { delete(m, id) })
}

// Moved changes the links of an item that has a new place.
func (d *DB) Moved(from, to string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	in := func(p string) bool { return p == from || strings.HasPrefix(p, from+"/") }
	for _, l := range d.m {
		if in(l.Path) {
			return d.change(func(m map[string]Link) {
				for id, l := range m {
					if in(l.Path) {
						l.Path = to + strings.TrimPrefix(l.Path, from)
						m[id] = l
					}
				}
			})
		}
	}
	return nil
}

// Clean removes the links that ended.
func (d *DB) Clean() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, l := range d.m {
		if l.ended() {
			return d.change(func(m map[string]Link) { maps.DeleteFunc(m, func(_ string, l Link) bool { return l.ended() }) })
		}
	}
	return nil
}
