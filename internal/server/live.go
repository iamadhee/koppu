package server

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/store"
	"github.com/iamadhee/koppu/internal/upload"
)

// ---------- events ----------

// hub tells the open pages which directories changed.
type hub struct {
	mu sync.Mutex
	m  map[chan store.Loc]struct{}
}

func (h *hub) dir(l store.Loc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.m {
		select {
		case c <- l:
		default: // A slow page loses an event. It reads the directory again when the user opens it.
		}
	}
}

func (s *Server) events(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	c := make(chan store.Loc, 64)
	s.hub.mu.Lock()
	if s.hub.m == nil {
		s.hub.m = map[chan store.Loc]struct{}{}
	}
	s.hub.m[c] = struct{}{}
	s.hub.mu.Unlock()
	defer func() {
		s.hub.mu.Lock()
		delete(s.hub.m, c)
		s.hub.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	io.WriteString(w, ": open\n\n")
	rc.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-s.ctx.Done():
			return nil
		case <-ping.C:
			if n := s.user(r); n == nil { // The session ended.
				return nil
			} else {
				u = n
			}
			io.WriteString(w, ": ping\n\n")
		case l := <-c:
			if u.CanRead(l.Name) {
				w.Write(append(appendString([]byte("data: "), l.Virtual()), "\n\n"...))
			}
		}
		if rc.Flush() != nil {
			return nil
		}
	}
}

// ---------- jobs ----------

// A job is a move or a copy. It continues if the page closes.
type job struct {
	mu    sync.Mutex
	User  string   `json:"-"`
	ID    string   `json:"id"`
	Done  int64    `json:"done"`
	Total int64    `json:"total"`
	State string   `json:"state"` // "run", "ok" or "error"
	Error string   `json:"error,omitempty"`
	Paths []string `json:"paths"`
	err   error
	stop  context.CancelFunc
	end   chan struct{}
}

type jobs struct {
	mu sync.Mutex
	m  map[string]*job
}

func (j *job) view() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{"id": j.ID, "done": j.Done, "total": j.Total, "state": j.State, "error": j.Error, "paths": append([]string{}, j.Paths...)}
}

func (s *Server) transfer(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct {
		Paths []string
		To    string
	}
	if err := body(w, r, &q); err != nil {
		return err
	}
	move := strings.HasSuffix(r.URL.Path, "/move")
	ls, err := s.locs(u, q.Paths, move)
	if err != nil {
		return err
	}
	to, err := s.loc(u, q.To, true)
	if err != nil {
		return err
	}
	var total int64
	for _, l := range ls {
		if l.IsRoot() || to.Within(l) {
			return store.ErrBadPath
		}
		st, err := l.Root.Stat(l.Rel)
		if err != nil {
			return store.Clean(err)
		}
		if st.IsDir() {
			total += s.ix.Info(l).Size
		} else {
			total += st.Size()
		}
	}
	ctx, stop := context.WithCancel(s.ctx)
	j := &job{User: u.Name, ID: rand.Text(), Total: total, State: "run", stop: stop, end: make(chan struct{})}
	s.jobs.mu.Lock()
	if s.jobs.m == nil {
		s.jobs.m = map[string]*job{}
	}
	s.jobs.m[j.ID] = j
	s.jobs.mu.Unlock()
	go func() {
		defer stop()
		progress := func(n int64) { j.mu.Lock(); j.Done += n; j.mu.Unlock() }
		dirs := []store.Loc{to}
		var err error
		for _, l := range ls {
			var n store.Loc
			if move {
				n, err = l.Move(ctx, to, progress)
				dirs = append(dirs, l.Dir())
			} else {
				n, err = l.Copy(ctx, to, progress)
			}
			if err != nil {
				break
			}
			if move {
				s.moved(l, n)
			}
			j.mu.Lock()
			j.Paths = append(j.Paths, n.Virtual())
			j.mu.Unlock()
		}
		s.refresh(dirs...)
		j.mu.Lock()
		if j.State, j.err = "ok", err; err != nil {
			j.State, j.Error = "error", err.Error()
		}
		j.mu.Unlock()
		close(j.end)
		time.AfterFunc(5*time.Minute, func() { s.jobs.mu.Lock(); delete(s.jobs.m, j.ID); s.jobs.mu.Unlock() })
	}()
	// Most jobs are complete immediately. Then one answer is sufficient.
	select {
	case <-j.end:
		if j.err != nil {
			return j.err
		}
	case <-time.After(700 * time.Millisecond):
	}
	reply(w, 200, j.view())
	return nil
}

func (s *Server) findJob(r *http.Request, u *auth.User) (*job, error) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	if j := s.jobs.m[r.PathValue("id")]; j != nil && j.User == u.Name {
		return j, nil
	}
	return nil, store.ErrNotFound
}

func (s *Server) job(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	j, err := s.findJob(r, u)
	if err == nil {
		reply(w, 200, j.view())
	}
	return err
}

func (s *Server) stopJob(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	j, err := s.findJob(r, u)
	if err == nil {
		j.stop()
		reply(w, 200, struct{}{})
	}
	return err
}

// ---------- uploads ----------

// patient stops a connection that sends nothing for 20 seconds. If not, a phone
// that changes its network would keep its parts busy.
type patient struct {
	r  io.Reader
	rc *http.ResponseController
}

func (p patient) Read(b []byte) (int, error) {
	p.rc.SetReadDeadline(time.Now().Add(20 * time.Second))
	return p.r.Read(b)
}

func hash(r *http.Request) (uint64, error) {
	h, err := strconv.ParseUint(r.Header.Get("X-Koppu-Hash"), 16, 64)
	if err != nil {
		return 0, errBody
	}
	return h, nil
}

// sender is a person who uploads: a user, or a visitor with a link.
type sender struct {
	name   string
	target func(p string) (store.Loc, error) // the directory of an upload
	check  func(dir string) (store.Loc, error)
	path   func(store.Loc) string // the path that the sender knows
	guest  bool
}

type sendHandler func(w http.ResponseWriter, r *http.Request, b sender) error

// byUser lets a user call an upload handler.
func (s *Server) byUser(h sendHandler) handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h(w, r, sender{u.Name, func(p string) (store.Loc, error) { return s.target(u, p) },
			func(p string) (store.Loc, error) { return s.loc(u, p, true) }, store.Loc.Virtual, false})
	}
}

// target gives the directory of an upload. For a folder upload, it makes the directory.
func (s *Server) target(u *auth.User, dir string) (store.Loc, error) {
	l, err := s.loc(u, dir, true)
	if err != nil {
		return l, err
	}
	if _, err := l.Root.Stat(l.Rel); err != nil {
		if err := l.MkdirAll(); err != nil {
			return l, err
		}
		s.ix.Touch(l.Dir())
	}
	return l, nil
}

func (s *Server) small(w http.ResponseWriter, r *http.Request, b sender) error {
	q := r.URL.Query()
	h, err := hash(r)
	if err != nil {
		return err
	}
	if r.ContentLength < 0 {
		return errBody
	}
	dir, err := b.target(q.Get("dir"))
	if err != nil {
		return err
	}
	mtime, _ := strconv.ParseInt(q.Get("mtime"), 10, 64)
	rc := http.NewResponseController(w)
	to, err := upload.Small(dir, q.Get("name"), r.ContentLength, mtime, patient{r.Body, rc}, h)
	rc.SetReadDeadline(time.Time{})
	if err != nil {
		return err
	}
	s.ix.Touch(dir)
	reply(w, 200, map[string]string{"path": b.path(to)})
	return nil
}

func (s *Server) uploadStart(w http.ResponseWriter, r *http.Request, b sender) error {
	var q struct {
		Dir, Name   string
		Size, Mtime int64
	}
	if err := body(w, r, &q); err != nil {
		return err
	}
	dir, err := b.target(q.Dir)
	if err != nil {
		return err
	}
	if _, free := disk(dir.Path); b.guest && q.Size > 0 && uint64(q.Size) > free {
		return upload.ErrSpace
	}
	up, err := s.up.Start(b.name, dir, q.Name, q.Size, q.Mtime, b.guest)
	if err != nil {
		return err
	}
	reply(w, 200, map[string]any{"id": up.ID, "part": upload.Part, "have": up.Have()})
	return nil
}

func (s *Server) uploadPart(w http.ResponseWriter, r *http.Request, b sender) error {
	up, err := s.up.Get(r.PathValue("id"), b.name)
	if err != nil {
		return err
	}
	n, err := strconv.Atoi(r.PathValue("part"))
	if err != nil {
		return errBody
	}
	h, err := hash(r)
	if err != nil {
		return err
	}
	rc := http.NewResponseController(w)
	err = up.Write(n, patient{r.Body, rc}, h)
	rc.SetReadDeadline(time.Time{})
	if err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

func (s *Server) uploadFinish(w http.ResponseWriter, r *http.Request, b sender) error {
	if to, ok := s.up.Ended(r.PathValue("id"), b.name); ok {
		reply(w, 200, map[string]string{"path": b.path(to)})
		return nil
	}
	up, err := s.up.Get(r.PathValue("id"), b.name)
	if err != nil {
		return err
	}
	// The owner can change the access while the upload runs.
	dir, err := b.check(up.Dir)
	if err != nil {
		return err
	}
	to, err := s.up.Finish(up)
	if err != nil {
		return fmt.Errorf("finish: %w", err)
	}
	s.ix.Touch(dir)
	reply(w, 200, map[string]string{"path": b.path(to)})
	return nil
}

func (s *Server) uploadCancel(w http.ResponseWriter, r *http.Request, b sender) error {
	up, err := s.up.Get(r.PathValue("id"), b.name)
	if err != nil {
		return err
	}
	s.up.Cancel(up)
	w.WriteHeader(204)
	return nil
}
