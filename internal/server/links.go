package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/share"
	"github.com/iamadhee/koppu/internal/store"
)

// ---------- links of a user ----------

type linkInfo struct {
	share.Link
	Hash     string `json:"hash,omitempty"` // This field hides the hash of the link. It is always empty.
	Password bool   `json:"password"`
	Gone     bool   `json:"gone"` // The item does not exist now, or its user lost the access.
}

func (s *Server) info(l share.Link) linkInfo {
	_, err := s.shared(l)
	return linkInfo{l, "", l.Hash != "", err != nil}
}

// linkList shows the links of the user. An owner sees the links of all users.
func (s *Server) linkList(w http.ResponseWriter, _ *http.Request, u *auth.User) error {
	out := []linkInfo{}
	for _, l := range s.links.List() {
		if u.Owner || l.By == u.Name {
			out = append(out, s.info(l))
		}
	}
	slices.SortFunc(out, func(a, b linkInfo) int { return int(b.Made - a.Made) })
	reply(w, 200, out)
	return nil
}

func (s *Server) linkMake(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct {
		Path, Access, Password string
		Days                   int // 0 for a link without an end
	}
	if err := body(w, r, &q); err != nil {
		return err
	}
	if !slices.Contains([]string{share.Read, share.Add, share.Both}, q.Access) || q.Days < 0 || q.Days > 3650 {
		return errBody
	}
	l, err := s.loc(u, q.Path, q.Access != share.Read)
	if err != nil {
		return err
	}
	st, err := l.Root.Stat(l.Rel)
	if err != nil {
		return store.Clean(err)
	}
	if !st.IsDir() && (q.Access != share.Read || !st.Mode().IsRegular()) {
		return store.ErrNotFile
	}
	n := share.Link{Path: l.Virtual(), Dir: st.IsDir(), By: u.Name, Access: q.Access}
	if q.Days > 0 {
		n.Ends = time.Now().AddDate(0, 0, q.Days).Unix()
	}
	if q.Password != "" {
		if n.Hash, err = s.db.Hash(q.Password); err != nil {
			return err
		}
	}
	if n, err = s.links.Add(n); err != nil {
		return err
	}
	reply(w, 200, s.info(n))
	return nil
}

func (s *Server) linkStop(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	l, err := s.links.Get(r.PathValue("link"))
	if err != nil {
		return err
	}
	if !u.Owner && l.By != u.Name {
		return share.ErrLink
	}
	if err := s.links.Remove(l.ID); err != nil {
		return err
	}
	w.WriteHeader(204)
	return nil
}

// moved lets the links of an item, and the places in its films, follow it.
func (s *Server) moved(from, to store.Loc) {
	if err := s.links.Moved(from.Virtual(), to.Virtual()); err != nil {
		slog.Error("cannot save the share links", "error", err)
	}
	s.places.Moved(from.Virtual(), to.Virtual())
}

// shared finds the item of a link. The link works only while the user who made it
// has the necessary access.
func (s *Server) shared(l share.Link) (store.Loc, error) {
	u := &auth.User{Owner: true}
	if s.cfg.Auth.Mode != "none" {
		if u = s.db.Find(l.By); u == nil {
			return store.Loc{}, share.ErrLink
		}
	}
	at, err := s.loc(u, l.Path, l.CanAdd())
	if err != nil {
		return at, share.ErrLink
	}
	if st, err := at.Root.Stat(at.Rel); err != nil || st.IsDir() != l.Dir {
		return at, share.ErrLink
	}
	return at, nil
}

// ---------- visitors ----------

// visitor is a request with a share link. The paths of a visitor start at the shared
// item: "/" is the shared directory.
type visitor struct {
	share.Link
	at   store.Loc    // the item in its folder
	only *store.Store // For a directory: a store that has only this directory. Links on the disk cannot leave it.
}

type visitHandler func(w http.ResponseWriter, r *http.Request, v *visitor) error

// loc gives two names of the same place: in is for the disk, and out is for the
// index, the thumbnails and the uploads.
func (v *visitor) loc(p string) (in, out store.Loc, err error) {
	if !strings.HasPrefix(p, "/") {
		return in, out, store.ErrBadPath
	}
	if !v.Dir {
		if p != "/"+v.at.Base() {
			return in, out, store.ErrNotFound
		}
		return v.at, v.at, nil
	}
	if in, err = v.only.Resolve("/" + v.at.Base() + p); err != nil {
		return in, out, err
	}
	return in, v.at.Join(in.Rel), nil
}

// target gives the directory of an upload, and makes it if necessary.
func (v *visitor) target(p string) (store.Loc, error) {
	if !v.CanAdd() || !v.Dir {
		return store.Loc{}, store.ErrReadOnly
	}
	in, out, err := v.loc(p)
	if err != nil {
		return in, err
	}
	if _, err := in.Root.Stat(in.Rel); err != nil {
		if err := in.MkdirAll(); err != nil {
			return in, err
		}
	}
	return out, nil
}

func (v *visitor) path(l store.Loc) string {
	return "/" + strings.TrimPrefix(strings.TrimPrefix(l.Virtual(), v.at.Virtual()), "/")
}

// pass is the value of the cookie after a correct password. It changes with the password.
func pass(l share.Link) string {
	h := sha256.Sum256([]byte("koppu link " + l.ID + l.Hash))
	return hex.EncodeToString(h[:])
}

func knows(r *http.Request, l share.Link) bool {
	if l.Hash == "" {
		return true
	}
	c, err := r.Cookie("koppu_link")
	return err == nil && subtle.ConstantTimeCompare([]byte(c.Value), []byte(pass(l))) == 1
}

// visit finds the link of a request. With need, the visitor must know its password.
func (s *Server) visit(h visitHandler, need bool) http.Handler {
	return s.wrap(func(w http.ResponseWriter, r *http.Request, _ *auth.User) error {
		l, err := s.links.Get(r.PathValue("link"))
		if err != nil {
			return err
		}
		v := &visitor{Link: l}
		if v.at, err = s.shared(l); err != nil {
			return err
		}
		if need && !knows(r, l) {
			reply(w, 401, map[string]string{"error": "this link needs its password", "code": "login"})
			return nil
		}
		if l.Dir {
			root, err := v.at.Root.OpenRoot(v.at.Rel)
			if err != nil {
				return store.Clean(err)
			}
			defer root.Close()
			v.only = &store.Store{Folders: []*store.Folder{{Name: v.at.Base(), Write: l.CanAdd(), Root: root}}}
		}
		return h(w, r, v)
	}, false)
}

func (s *Server) visitMe(w http.ResponseWriter, r *http.Request, v *visitor) error {
	out := map[string]any{"mode": "link"}
	if knows(r, v.Link) { // The name of the item is also behind the password.
		out["user"], out["videoThumbs"], out["video"], out["folders"] = "visitor", s.th.Video(), s.vid.Ready(), []folderInfo{}
		out["link"] = map[string]any{"name": v.at.Base(), "dir": v.Dir, "access": v.Access, "ends": v.Ends}
	}
	reply(w, 200, out)
	return nil
}

func (s *Server) visitLogin(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var q struct{ Password string }
	if err := body(w, r, &q); err != nil {
		return err
	}
	if v.Hash != "" {
		if err := s.db.Guess(v.Hash, q.Password, "a:"+s.client(r), "l:"+v.ID); err != nil {
			return err
		}
		http.SetCookie(w, &http.Cookie{Name: "koppu_link", Value: pass(v.Link), Path: "/api/s/" + v.ID, MaxAge: 24 * 3600, HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: secure(r)})
	}
	w.WriteHeader(204)
	return nil
}

// open finds a file or a directory that the visitor can read.
func (v *visitor) open(p string) (in, out store.Loc, err error) {
	if !v.CanRead() {
		return in, out, store.ErrNotFound
	}
	if in, out, err = v.loc(p); err != nil {
		return in, out, err
	}
	_, err = in.Root.Stat(in.Rel)
	return in, out, store.Clean(err)
}

func (s *Server) visitList(w http.ResponseWriter, r *http.Request, v *visitor) error {
	p := r.URL.Query().Get("p")
	if !v.CanRead() && p == "/" { // The visitor can add files, but does not see the files of other persons.
		return s.sendList(w, r, nil, nil, true)
	}
	if !v.Dir && p == "/" {
		st, err := v.at.Root.Stat(v.at.Rel)
		if err != nil {
			return store.Clean(err)
		}
		return s.sendList(w, r, []store.Entry{entry(v.at.Base(), st)}, nil, false)
	}
	in, out, err := v.open(p)
	if err != nil {
		return err
	}
	list, err := in.ReadDir()
	if err != nil {
		return err
	}
	return s.sendList(w, r, list, s.ix.Dirs(out), v.CanAdd())
}

func entry(name string, st os.FileInfo) store.Entry {
	return store.Entry{Name: name, Size: st.Size(), Mtime: st.ModTime().Unix(), Nano: st.ModTime().UnixNano()}
}

func (s *Server) visitThumb(w http.ResponseWriter, r *http.Request, v *visitor) error {
	_, out, err := v.open(r.URL.Query().Get("p"))
	if err != nil {
		return err
	}
	return s.sendThumb(w, r, out)
}

func (s *Server) visitRaw(w http.ResponseWriter, r *http.Request, v *visitor) error {
	in, _, err := v.open("/" + r.PathValue("path"))
	if err != nil {
		return err
	}
	return sendFile(w, r, in)
}

func (s *Server) visitZip(w http.ResponseWriter, r *http.Request, v *visitor) error {
	var ls []store.Loc
	for _, p := range r.URL.Query()["p"] {
		in, _, err := v.open(p)
		if err != nil {
			return err
		}
		ls = append(ls, in)
	}
	if len(ls) == 0 {
		return errBody
	}
	return sendZip(w, r, ls)
}

// byVisitor lets a visitor call an upload handler.
func (s *Server) byVisitor(h sendHandler) visitHandler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		if !v.CanAdd() {
			return store.ErrReadOnly
		}
		// A user cannot have this name, because it has a colon.
		return h(w, r, sender{"link:" + v.ID, v.target, func(dir string) (store.Loc, error) {
			l, err := s.st.Resolve(dir)
			if err == nil && !l.Within(v.at) {
				err = store.ErrNotFound
			}
			return l, err
		}, v.path, true})
	}
}
