package index

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/iamadhee/koppu/internal/store"
)

// Run makes the index and then follows the changes on the disk. It calls changed
// for each directory that other programs change.
func (ix *Index) Run(ctx context.Context, changed func(store.Loc)) {
	var w *fsnotify.Watcher
	// Only Linux can watch many directories at a low cost.
	if runtime.GOOS == "linux" {
		var err error
		if w, err = fsnotify.NewBufferedWatcher(4096); err != nil {
			slog.Warn("cannot watch for changes", "error", err)
		}
	}
	if w == nil {
		ix.Scan(ctx)
		ix.rescan(ctx, time.Hour)
		return
	}
	defer w.Close()
	var full sync.Once
	ix.onDir = func(l store.Loc) {
		if err := w.Add(filepath.Join(l.Path, l.Rel)); err != nil && !errors.Is(err, store.ErrNotFound) {
			full.Do(func() {
				slog.Warn("cannot watch all directories; a full scan runs each hour. Increase fs.inotify.max_user_watches to correct this", "error", err)
				go ix.rescan(ctx, time.Hour)
			})
		}
	}
	dirty := map[string]time.Time{}
	go ix.Scan(ctx)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var rest time.Time // Do not refresh before this time.
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-w.Events:
			if !ok {
				return
			}
			if e.Op == fsnotify.Chmod || strings.HasPrefix(filepath.Base(e.Name), store.Private) {
				continue
			}
			d := filepath.Dir(e.Name)
			if _, ok := dirty[d]; !ok {
				dirty[d] = time.Now().Add(200 * time.Millisecond)
			}
		case err := <-w.Errors:
			slog.Warn("some changes were lost; the index is made again", "error", err)
			go ix.Scan(ctx)
		case now := <-tick.C:
			// A change during a scan waits. If not, the new index could replace it.
			if !ix.Ready() || ix.scanning.Load() || now.Before(rest) {
				continue
			}
			for d, at := range dirty {
				if now.Before(at) {
					continue
				}
				delete(dirty, d)
				if l, ok := ix.locate(d); ok {
					ix.Refresh(ctx, l)
					changed(l)
				}
			}
			// A large directory that changes all the time must not use all of the processor.
			rest = time.Now().Add(min(5*time.Second, 10*time.Since(now)))
		}
	}
}

func (ix *Index) rescan(ctx context.Context, each time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(each):
			ix.Scan(ctx)
		}
	}
}

func (ix *Index) locate(p string) (store.Loc, bool) {
	for _, f := range ix.st.Folders {
		if rel, err := filepath.Rel(f.Path, p); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			return store.Loc{Folder: f, Rel: rel}, !strings.Contains(rel, store.Private)
		}
	}
	return store.Loc{}, false
}
