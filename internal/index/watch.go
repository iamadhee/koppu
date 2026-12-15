package index

import (
	"context"
	"errors"
	"io/fs"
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
	var events chan fsnotify.Event
	var errs chan error
	// Only Linux can watch many directories at a low cost.
	if runtime.GOOS == "linux" {
		w, err := fsnotify.NewBufferedWatcher(4096)
		if err != nil {
			slog.Warn("cannot watch for changes; a full scan runs each hour", "error", err)
			go ix.rescan(ctx, time.Hour)
		} else {
			defer w.Close()
			events, errs = w.Events, w.Errors
			var full sync.Once
			ix.onDir = func(l store.Loc) {
				if err := w.Add(filepath.Join(l.Path, l.Rel)); err != nil && !errors.Is(err, fs.ErrNotExist) {
					full.Do(func() {
						slog.Warn("cannot watch all directories; a full scan runs each hour. Increase fs.inotify.max_user_watches to correct this", "error", err)
						go ix.rescan(ctx, time.Hour)
					})
				}
			}
		}
	} else {
		go ix.rescan(ctx, time.Hour)
	}
	dirty := map[string]time.Time{}
	mark := func(d string) {
		if _, ok := dirty[d]; !ok {
			dirty[d] = time.Now().Add(200 * time.Millisecond)
		}
	}
	go ix.Scan(ctx)
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var rest time.Time // Do not refresh before this time.
	for {
		select {
		case <-ctx.Done():
			return
		case l := <-ix.touched:
			mark(filepath.Join(l.Path, l.Rel))
		case e := <-events:
			if e.Op != fsnotify.Chmod && !strings.HasPrefix(filepath.Base(e.Name), store.Private) {
				mark(filepath.Dir(e.Name))
			}
		case err := <-errs:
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

// Touch tells the index that a directory changed. Many changes in a short time
// cause only one refresh.
func (ix *Index) Touch(l store.Loc) {
	select {
	case ix.touched <- l:
	case <-time.After(time.Second):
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
