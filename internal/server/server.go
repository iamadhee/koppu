// Package server is the HTTP interface of Koppu.
package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/index"
	"github.com/iamadhee/koppu/internal/share"
	"github.com/iamadhee/koppu/internal/store"
	"github.com/iamadhee/koppu/internal/thumb"
	"github.com/iamadhee/koppu/internal/upload"
	"github.com/iamadhee/koppu/internal/video"
	"golang.org/x/net/webdav"
)

type Server struct {
	cfg    *Config
	st     *store.Store
	ix     *index.Index
	up     *upload.Manager
	th     *thumb.Maker
	vid    *video.Maker
	places *video.Places
	db     *auth.DB
	links  *share.DB
	locks  webdav.LockSystem
	hub    hub
	jobs   jobs
	ctx    context.Context
	setup  string // the code for the first user; empty if a user exists
	static http.Handler
}

// New makes the server. The background work stops when ctx ends.
func New(ctx context.Context, cfg *Config, web fs.FS) (*Server, error) {
	var fl []store.Folder
	for _, f := range cfg.Folders {
		fl = append(fl, store.Folder{Name: f.Name, Path: f.Path, Write: !f.ReadOnly})
	}
	st, err := store.New(fl)
	if err != nil {
		return nil, err
	}
	s := &Server{cfg: cfg, st: st, ix: index.New(st), ctx: ctx, locks: webdav.NewMemLS()}
	if s.db, err = auth.Open(cfg.Data); err != nil {
		return nil, err
	}
	if s.links, err = share.Open(cfg.Data); err != nil {
		return nil, err
	}
	if s.up, err = upload.New(st, filepath.Join(cfg.Data, "uploads")); err != nil {
		return nil, err
	}
	if s.th, err = thumb.New(filepath.Join(cfg.Data, "thumbs")); err != nil {
		return nil, err
	}
	if s.vid, err = video.New(filepath.Join(cfg.Data, "video"), cfg.Convert); err != nil {
		return nil, err
	}
	if s.places, err = video.OpenPlaces(filepath.Join(cfg.Data, "places.json")); err != nil {
		return nil, err
	}
	s.davClean()
	s.static = static(web)
	if cfg.Auth.Mode == "none" {
		slog.Warn("the login is off: each person who can reach this server has full access to the folders")
	} else if s.db.Empty() {
		s.setup = strings.ToLower(rand.Text()[:8])
		slog.Info("no user exists. Open Koppu in a browser and use this setup code to make the first account", "code", s.setup)
	}
	go s.ix.Run(ctx, func(l store.Loc) { s.hub.dir(l) })
	go s.daily()
	go s.vid.Run(ctx)
	return s, nil
}

// Close saves the last changes before the program ends.
func (s *Server) Close() { s.places.Save() }

func (s *Server) daily() {
	for {
		s.st.PurgeOld(time.Duration(s.cfg.TrashDays) * 24 * time.Hour)
		s.up.Expire()
		s.links.Clean()
		s.th.Clean(90 * 24 * time.Hour)
		s.vid.Clean(90 * 24 * time.Hour)
		select {
		case <-s.ctx.Done():
			s.up.Close()
			return
		case <-time.After(6 * time.Hour):
		}
	}
}

type handler func(w http.ResponseWriter, r *http.Request, u *auth.User) error

func (s *Server) Handler() http.Handler {
	m := http.NewServeMux()
	open := func(p string, h handler) { m.Handle(p, s.wrap(h, false)) }
	user := func(p string, h handler) { m.Handle(p, s.wrap(h, true)) }
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	open("GET /api/me", s.me)
	open("POST /api/setup", s.first)
	open("POST /api/login", s.login)
	open("POST /api/logout", s.logout)
	user("POST /api/password", s.password)
	user("GET /api/list", s.list)
	user("GET /api/search", s.search)
	user("GET /api/thumb", s.thumb)
	user("GET /api/zip", s.zip)
	user("GET /raw/{path...}", s.raw)
	user("POST /api/mkdir", s.mkdir)
	user("POST /api/rename", s.rename)
	user("POST /api/move", s.transfer)
	user("POST /api/copy", s.transfer)
	user("GET /api/jobs/{id}", s.job)
	user("DELETE /api/jobs/{id}", s.stopJob)
	user("GET /api/trash", s.trashList)
	user("POST /api/trash", s.trash)
	user("POST /api/trash/restore", s.restore)
	user("POST /api/trash/purge", s.purge)
	user("PUT /api/file", s.byUser(s.small))
	user("POST /api/uploads", s.byUser(s.uploadStart))
	user("PUT /api/uploads/{id}/{part}", s.byUser(s.uploadPart))
	user("POST /api/uploads/{id}", s.byUser(s.uploadFinish))
	user("DELETE /api/uploads/{id}", s.byUser(s.uploadCancel))
	user("GET /api/events", s.events)
	user("POST /api/video/place", s.videoPlace)
	for p, h := range map[string]viewHandler{"GET %s/video": s.videoInfo, "GET %s/video/list": s.videoList, "GET %s/video/part": s.videoPart,
		"POST %s/video/stop": s.videoStop, "GET %s/video/subs": s.videoSubs, "GET %s/video/frame": s.videoFrame} {
		user(fmt.Sprintf(p, "/api"), s.byWatcher(h))
		if s.cfg.ShareLinks {
			m.Handle(fmt.Sprintf(p, "/api/s/{link}"), s.visit(s.byGuest(h), true))
		}
	}
	if s.cfg.ShareLinks {
		user("GET /api/links", s.linkList)
		user("POST /api/links", s.linkMake)
		user("DELETE /api/links/{link}", s.linkStop)
		// A visitor has no account. These are the only routes that a link opens.
		m.Handle("GET /api/s/{link}/me", s.visit(s.visitMe, false))
		m.Handle("POST /api/s/{link}/login", s.visit(s.visitLogin, false))
		m.Handle("GET /api/s/{link}/list", s.visit(s.visitList, true))
		m.Handle("GET /api/s/{link}/thumb", s.visit(s.visitThumb, true))
		m.Handle("GET /api/s/{link}/zip", s.visit(s.visitZip, true))
		m.Handle("GET /api/s/{link}/raw/{path...}", s.visit(s.visitRaw, true))
		m.Handle("PUT /api/s/{link}/file", s.visit(s.byVisitor(s.small), true))
		m.Handle("POST /api/s/{link}/uploads", s.visit(s.byVisitor(s.uploadStart), true))
		m.Handle("PUT /api/s/{link}/uploads/{id}/{part}", s.visit(s.byVisitor(s.uploadPart), true))
		m.Handle("POST /api/s/{link}/uploads/{id}", s.visit(s.byVisitor(s.uploadFinish), true))
		m.Handle("DELETE /api/s/{link}/uploads/{id}", s.visit(s.byVisitor(s.uploadCancel), true))
	}
	if s.cfg.WebDAV {
		m.HandleFunc("/dav", s.dav)
		m.HandleFunc("/dav/", s.dav)
	}
	m.Handle("/api/", http.NotFoundHandler())
	m.Handle("/", s.static)
	return http.NewCrossOriginProtection().Handler(m)
}

// wrap finds the user and changes an error into an answer. It does not replace the
// ResponseWriter, because then the kernel could not send files directly.
func (s *Server) wrap(h handler, need bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		u := s.user(r)
		if need && u == nil {
			reply(w, http.StatusUnauthorized, map[string]string{"error": "log in first", "code": "login"})
			return
		}
		if err := h(w, r, u); err != nil {
			fail(w, r, err)
		}
	})
}

// proxyUser finds the user of a request that needs no password.
func (s *Server) proxyUser(r *http.Request) *auth.User {
	if s.cfg.Auth.Mode == "none" {
		return &auth.User{Name: "owner", Owner: true}
	}
	if p := &s.cfg.Auth.Proxy; p.Header != "" && p.trusts(r.RemoteAddr) {
		if n := p.Users[r.Header.Get(p.Header)]; n != "" {
			return s.db.Find(n)
		}
	}
	return nil
}

func (s *Server) user(r *http.Request) *auth.User {
	if u := s.proxyUser(r); u != nil {
		return u
	}
	if c, err := r.Cookie("koppu"); err == nil {
		return s.db.Session(c.Value)
	}
	return nil
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

var codes = []struct {
	err    error
	status int
	code   string
}{
	{store.ErrNotFound, 404, "not_found"}, {store.ErrReadOnly, 403, "read_only"}, {store.ErrBadPath, 400, "bad_path"},
	{store.ErrExists, 409, "exists"}, {store.ErrNotFile, 400, "not_file"}, {store.ErrDevice, 409, "device"},
	{upload.ErrHash, 422, "hash"}, {upload.ErrPart, 400, "part"}, {upload.ErrBusy, 409, "busy"}, {upload.ErrOpen, 409, "open"}, {upload.ErrSpace, 507, "space"}, {upload.ErrMany, 429, "many"},
	{syscall.ENOSPC, 507, "space"}, {syscall.EACCES, 403, "permission"}, {syscall.EPERM, 403, "permission"}, {syscall.ENOTDIR, 400, "bad_path"},
	{auth.ErrLogin, 401, "bad_login"}, {auth.ErrSlow, 429, "slow"}, {auth.ErrName, 400, "name"}, {auth.ErrShort, 400, "short"}, {auth.ErrTaken, 409, "taken"},
	{thumb.ErrKind, 415, "kind"}, {share.ErrLink, 404, "link"},
	{video.ErrKind, 415, "kind"}, {video.ErrTool, 501, "tool"}, {video.ErrOff, 403, "off"}, {video.ErrBusy, 503, "busy"}, {video.ErrPart, 404, "part"}, {errBody, 400, "body"},
}

// bodyTime is the limit to receive the body of a small request.
var bodyTime = 30 * time.Second

var errBody = errors.New("the request is not valid")

func fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, c := range codes {
		if errors.Is(err, c.err) {
			msg := c.err.Error()
			if c.code == "permission" {
				msg = "the server has no permission to do this; check the owner of the folder"
			}
			reply(w, c.status, map[string]string{"error": msg, "code": c.code})
			return
		}
	}
	if r.Context().Err() != nil { // The client closed the connection.
		return
	}
	slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
	reply(w, 500, map[string]string{"error": "the server had a problem; see its log", "code": "server"})
}

func body(w http.ResponseWriter, r *http.Request, v any) error {
	// A client that sends its request very slowly must not keep the connection.
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(bodyTime))
	defer rc.SetReadDeadline(time.Time{})
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(v) != nil {
		return errBody
	}
	return nil
}

// loc gives a location only if the user has access to its folder.
func (s *Server) loc(u *auth.User, p string, write bool) (store.Loc, error) {
	l, err := s.st.Resolve(p)
	if err != nil {
		return l, err
	}
	if !u.CanRead(l.Name) {
		return store.Loc{}, store.ErrNotFound
	}
	if write && !(l.Write && u.CanWrite(l.Name)) {
		return store.Loc{}, store.ErrReadOnly
	}
	return l, nil
}

func (s *Server) locs(u *auth.User, ps []string, write bool) ([]store.Loc, error) {
	if len(ps) == 0 {
		return nil, errBody
	}
	var out []store.Loc
	for _, p := range ps {
		l, err := s.loc(u, p, write)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// refresh puts a change in the index and tells the open pages.
func (s *Server) refresh(ls ...store.Loc) {
	seen := map[string]bool{}
	for _, l := range ls {
		if v := l.Virtual(); !seen[v] {
			seen[v] = true
			s.ix.Refresh(s.ctx, l)
			s.hub.dir(l)
		}
	}
}

// ---------- account ----------

type folderInfo struct {
	Name  string `json:"name"`
	Write bool   `json:"write"`
	Total uint64 `json:"total"`
	Free  uint64 `json:"free"`
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	out := map[string]any{"mode": s.cfg.Auth.Mode, "setup": s.setup != "" && s.db.Empty()}
	if u != nil {
		out["user"], out["owner"], out["trashDays"], out["videoThumbs"] = u.Name, u.Owner, s.cfg.TrashDays, s.th.Video()
		out["links"], out["webdav"], out["video"] = s.cfg.ShareLinks, s.cfg.WebDAV, s.vid.Ready()
		fl := []folderInfo{}
		for _, f := range s.st.Folders {
			if u.CanRead(f.Name) {
				total, free := disk(f.Path)
				fl = append(fl, folderInfo{f.Name, f.Write && u.CanWrite(f.Name), total, free})
			}
		}
		out["folders"] = fl
	}
	reply(w, 200, out)
	return nil
}

type credentials struct{ Name, Password, Code, Old string }

func (s *Server) client(r *http.Request) string {
	if s.cfg.Auth.Proxy.trusts(r.RemoteAddr) {
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			p := strings.Split(f, ",")
			return strings.TrimSpace(p[len(p)-1])
		}
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h
}

func (s *Server) first(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	var c credentials
	if err := body(w, r, &c); err != nil {
		return err
	}
	if s.setup == "" || !s.db.Empty() {
		return auth.ErrTaken
	}
	if strings.ToLower(strings.TrimSpace(c.Code)) != s.setup {
		time.Sleep(time.Second)
		reply(w, 401, map[string]string{"error": "the setup code is not correct; the server log shows it", "code": "setup_code"})
		return nil
	}
	if err := s.db.AddFirst(c.Name, c.Password); err != nil {
		return err
	}
	return s.enter(w, r, c)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	var c credentials
	if err := body(w, r, &c); err != nil {
		return err
	}
	return s.enter(w, r, c)
}

func (s *Server) enter(w http.ResponseWriter, r *http.Request, c credentials) error {
	t, u, err := s.db.Login(c.Name, c.Password, s.client(r))
	if err != nil {
		return err
	}
	setCookie(w, r, t, 90*24*3600)
	return s.me(w, r, u)
}

func secure(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

func setCookie(w http.ResponseWriter, r *http.Request, v string, age int) {
	http.SetCookie(w, &http.Cookie{Name: "koppu", Value: v, Path: "/", MaxAge: age, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
	if c, err := r.Cookie("koppu"); err == nil {
		s.db.Logout(c.Value)
	}
	setCookie(w, r, "", -1)
	reply(w, 200, struct{}{})
	return nil
}

func (s *Server) password(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var c credentials
	if err := body(w, r, &c); err != nil {
		return err
	}
	if s.cfg.Auth.Mode == "none" {
		return errBody
	}
	if _, _, err := s.db.Login(u.Name, c.Old, s.client(r)); err != nil {
		return err
	}
	if err := s.db.SetPassword(u.Name, c.Password); err != nil {
		return err
	}
	return s.enter(w, r, credentials{Name: u.Name, Password: c.Password})
}
