// Package index keeps all file names in memory, for search and for folder sizes.
//
// One item uses 32 bytes plus its name. The disk is the source of truth: each
// listing comes from the disk, and the index follows the changes.
package index

import (
	"bytes"
	"context"
	"log/slog"
	"math/bits"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/iamadhee/koppu/internal/store"
)

const (
	fDir uint8 = 1 << iota
	fDead
)

type node struct {
	size                     int64 // for a directory: the sum of all its files
	parent, first, next, off uint32
	mtime                    uint32
	nlen                     uint8
	flags                    uint8
}

type Index struct {
	mu    sync.RWMutex
	n     []node   // n[0] is not used; 0 means "none"
	names []byte   // all names in lower case, with a 0 byte after each one
	upper []uint64 // one bit for each byte of names: the letter was upper case
	dead  int
	roots map[*store.Folder]uint32
	st    *store.Store

	scans    atomic.Int64
	scanning atomic.Bool
	sem      chan struct{}
	touched  chan store.Loc
	onDir    func(store.Loc) // called for each directory that the scan finds
}

func New(st *store.Store) *Index {
	ix := &Index{st: st, sem: make(chan struct{}, max(4, runtime.NumCPU())), touched: make(chan store.Loc, 256)}
	ix.reset()
	return ix
}

func (ix *Index) reset() {
	ix.n, ix.names, ix.upper, ix.dead = make([]node, 1, 1024), nil, nil, 0
	ix.roots = map[*store.Folder]uint32{}
	for _, f := range ix.st.Folders {
		ix.roots[f] = ix.add(0, store.Entry{Name: f.Name, Dir: true})
	}
}

func (ix *Index) add(parent uint32, e store.Entry) uint32 {
	id, off := uint32(len(ix.n)), len(ix.names)
	for i := range len(e.Name) {
		c := e.Name[i]
		if 'A' <= c && c <= 'Z' {
			for len(ix.upper) <= (off+i)/64 {
				ix.upper = append(ix.upper, 0)
			}
			ix.upper[(off+i)/64] |= 1 << ((off + i) % 64)
			c += 'a' - 'A'
		}
		ix.names = append(ix.names, c)
	}
	ix.names = append(ix.names, 0)
	nd := node{parent: parent, off: uint32(off), nlen: uint8(len(e.Name)), size: e.Size, mtime: uint32(e.Mtime)}
	if e.Dir {
		nd.flags = fDir
	}
	if parent != 0 {
		nd.next, ix.n[parent].first = ix.n[parent].first, id
	}
	ix.n = append(ix.n, nd)
	return id
}

func (ix *Index) name(id uint32) string {
	nd := &ix.n[id]
	b := bytes.Clone(ix.names[nd.off : nd.off+uint32(nd.nlen)])
	for i := range b {
		if p := int(nd.off) + i; p/64 < len(ix.upper) && ix.upper[p/64]>>(p%64)&1 == 1 {
			b[i] -= 'a' - 'A'
		}
	}
	return string(b)
}

func (ix *Index) grow(id uint32, d int64) {
	for ; id != 0 && d != 0; id = ix.n[id].parent {
		ix.n[id].size += d
	}
}

func (ix *Index) find(l store.Loc) uint32 {
	id := ix.roots[l.Folder]
	if l.IsRoot() {
		return id
	}
	for seg := range strings.SplitSeq(l.Rel, "/") {
		c := ix.n[id].first
		for c != 0 && !(int(ix.n[c].nlen) == len(seg) && ix.name(c) == seg) {
			c = ix.n[c].next
		}
		if c == 0 {
			return 0
		}
		id = c
	}
	return id
}

func (ix *Index) kill(id uint32) {
	for c := ix.n[id].first; c != 0; c = ix.n[c].next {
		ix.kill(c)
	}
	ix.n[id].flags |= fDead
	ix.dead++
}

// Scan reads all folders again and replaces the index.
func (ix *Index) Scan(ctx context.Context) {
	if !ix.scanning.CompareAndSwap(false, true) {
		return
	}
	defer ix.scanning.Store(false)
	t := time.Now()
	nw := &Index{st: ix.st, sem: ix.sem, onDir: ix.onDir}
	nw.reset()
	var wg sync.WaitGroup
	for _, f := range ix.st.Folders {
		nw.walk(ctx, &wg, store.Loc{Folder: f, Rel: "."}, nw.roots[f])
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	ix.mu.Lock()
	ix.n, ix.names, ix.upper, ix.dead, ix.roots = slices.Clip(nw.n), slices.Clip(nw.names), slices.Clip(nw.upper), 0, nw.roots
	n := len(ix.n) - 1
	ix.mu.Unlock()
	ix.scans.Add(1)
	slog.Info("index is ready", "items", n, "time", time.Since(t).Round(time.Millisecond))
}

// Ready reports if the first scan is complete.
func (ix *Index) Ready() bool { return ix.scans.Load() > 0 }

func (ix *Index) walk(ctx context.Context, wg *sync.WaitGroup, l store.Loc, id uint32) {
	wg.Go(func() {
		if ctx.Err() != nil {
			return
		}
		ix.sem <- struct{}{}
		if ix.onDir != nil {
			ix.onDir(l) // First watch, then read. Thus no change is lost between the two.
		}
		list, err := l.ReadDir()
		<-ix.sem
		if err != nil {
			return
		}
		type sub struct {
			l  store.Loc
			id uint32
		}
		var subs []sub
		ix.mu.Lock()
		var sum int64
		for _, e := range list {
			c := ix.add(id, e)
			sum += e.Size
			if e.Dir && !e.Link { // A link can make a circle.
				subs = append(subs, sub{l.Join(e.Name), c})
			}
		}
		ix.grow(id, sum)
		ix.mu.Unlock()
		for _, s := range subs {
			ix.walk(ctx, wg, s.l, s.id)
		}
	})
}

// Refresh reads one directory from the disk and puts the differences in the index.
func (ix *Index) Refresh(ctx context.Context, l store.Loc) {
	list, err := l.ReadDir()
	ix.mu.Lock()
	id := ix.find(l)
	if id == 0 {
		ix.mu.Unlock()
		if err == nil && !l.IsRoot() {
			ix.Refresh(ctx, l.Dir()) // The parent does not know this directory yet.
		}
		return
	}
	if err != nil {
		list = nil
	}
	now := make(map[string]store.Entry, len(list))
	for _, e := range list {
		now[e.Name] = e
	}
	var diff int64
	link := &ix.n[id].first
	for c := *link; c != 0; c = ix.n[c].next {
		nd := &ix.n[c]
		name := ix.name(c)
		e, ok := now[name]
		if !ok || e.Dir != (nd.flags&fDir != 0) {
			diff -= nd.size
			*link = nd.next
			ix.kill(c)
			continue
		}
		delete(now, name)
		nd.mtime = uint32(e.Mtime)
		if !e.Dir {
			diff += e.Size - nd.size
			nd.size = e.Size
		}
		link = &nd.next
	}
	type sub struct {
		l  store.Loc
		id uint32
	}
	var subs []sub
	for _, e := range now {
		c := ix.add(id, e)
		diff += e.Size
		if e.Dir && !e.Link {
			subs = append(subs, sub{l.Join(e.Name), c})
		}
	}
	ix.grow(id, diff)
	rebuild := ix.dead > 10000 && ix.dead > len(ix.n)/4
	ix.mu.Unlock()
	if rebuild {
		ix.Scan(ctx)
		return
	}
	var wg sync.WaitGroup
	for _, s := range subs {
		ix.walk(ctx, &wg, s.l, s.id)
	}
	wg.Wait()
}

type DirInfo struct {
	Size  int64
	Count int
	Cover string // the name of a photo in the directory
}

// Dirs gives the sizes of the directories in l.
func (ix *Index) Dirs(l store.Loc) map[string]DirInfo {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	out := map[string]DirInfo{}
	id := ix.find(l)
	if id == 0 {
		return out
	}
	for c := ix.n[id].first; c != 0; c = ix.n[c].next {
		if ix.n[c].flags&fDir != 0 {
			out[ix.name(c)] = ix.info(c)
		}
	}
	return out
}

// Info gives the size of one directory.
func (ix *Index) Info(l store.Loc) DirInfo {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	if id := ix.find(l); id != 0 {
		return ix.info(id)
	}
	return DirInfo{}
}

func (ix *Index) info(id uint32) DirInfo {
	d := DirInfo{Size: ix.n[id].size}
	for k := ix.n[id].first; k != 0; k = ix.n[k].next {
		if d.Cover == "" && d.Count < 300 && ix.n[k].flags&fDir == 0 {
			nd := &ix.n[k]
			switch path.Ext(string(ix.names[nd.off : nd.off+uint32(nd.nlen)])) {
			case ".jpg", ".jpeg", ".png", ".webp":
				d.Cover = ix.name(k)
			}
		}
		d.Count++
	}
	return d
}

func (ix *Index) Len() int {
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	return len(ix.n) - 1 - ix.dead
}

type Hit struct {
	Path  string
	Dir   bool
	Size  int64
	Mtime int64
}

type scored struct {
	id    uint32
	score int32
}

const maxCandidates = 20000

// Search finds the names that contain all the words. allow limits the folders.
func (ix *Index) Search(q string, limit int, allow func(*store.Folder) bool) []Hit {
	words := strings.Fields(lowerASCII(q))
	if len(words) == 0 {
		return nil
	}
	// Scan for the longest word. The other words are checked only for its matches.
	slices.SortFunc(words, func(a, b string) int { return len(b) - len(a) })
	ix.mu.RLock()
	defer ix.mu.RUnlock()
	ok := map[uint32]bool{}
	for f, id := range ix.roots {
		ok[id] = allow(f)
	}
	parts := min(runtime.NumCPU(), 1+len(ix.n)/50000)
	res := make([][]scored, parts)
	var wg sync.WaitGroup
	for p := range parts {
		wg.Go(func() {
			from, to := 1+(len(ix.n)-1)*p/parts, 1+(len(ix.n)-1)*(p+1)/parts
			res[p] = ix.scan(words, from, to, maxCandidates/parts)
		})
	}
	wg.Wait()
	all := slices.Concat(res...)
	slices.SortFunc(all, func(a, b scored) int {
		if a.score != b.score {
			return int(b.score - a.score)
		}
		x, y := &ix.n[a.id], &ix.n[b.id]
		return bytes.Compare(ix.names[x.off:x.off+uint32(x.nlen)], ix.names[y.off:y.off+uint32(y.nlen)])
	})
	var out []Hit
	for _, s := range all {
		if len(out) == limit {
			break
		}
		nd := &ix.n[s.id]
		p, root := "", s.id
		for id := s.id; id != 0; id = ix.n[id].parent {
			p, root = "/"+ix.name(id)+p, id
		}
		if ok[root] && root != s.id {
			out = append(out, Hit{p, nd.flags&fDir != 0, nd.size, int64(nd.mtime)})
		}
	}
	return out
}

func (ix *Index) scan(words []string, from, to, limit int) (out []scored) {
	if from >= to {
		return nil
	}
	end := len(ix.names)
	if to < len(ix.n) {
		end = int(ix.n[to].off)
	}
	w, pos, id := []byte(words[0]), int(ix.n[from].off), from
next:
	for pos < end && len(out) < limit {
		i := bytes.Index(ix.names[pos:end], w)
		if i < 0 {
			break
		}
		pos += i
		// The offsets are in order, so a binary search finds the item at this position.
		lo, hi := id, to
		for lo+1 < hi {
			if m := int(uint(lo+hi) >> 1); int(ix.n[m].off) <= pos {
				lo = m
			} else {
				hi = m
			}
		}
		id = lo
		nd := &ix.n[id]
		at := pos - int(nd.off)
		pos = int(nd.off) + int(nd.nlen) + 1
		if nd.flags&fDead != 0 {
			continue
		}
		name := ix.names[nd.off : nd.off+uint32(nd.nlen)]
		// Best: the name starts with the word. Then: a word in the name starts with it.
		s := int32(-bits.Len8(nd.nlen))
		if at == 0 {
			s += 40
		} else if starts(name, at) {
			s += 20
		}
		for _, x := range words[1:] {
			i := bytes.Index(name, []byte(x))
			if i < 0 {
				continue next
			}
			if starts(name, i) {
				s += 10
			}
		}
		if len(w) == int(nd.nlen) {
			s += 40
		}
		if nd.flags&fDir != 0 {
			s += 5
		}
		out = append(out, scored{uint32(id), s})
	}
	return out
}

// starts tells if a word of the name starts at this position.
func starts(name []byte, at int) bool {
	if at == 0 {
		return true
	}
	c := name[at-1]
	return c < 128 && !('a' <= c && c <= 'z') && !('0' <= c && c <= '9')
}

func lowerASCII(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 32
		}
		return r
	}, s)
}
