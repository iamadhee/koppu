package server

import (
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/index"
	"github.com/iamadhee/koppu/internal/store"
	"github.com/iamadhee/koppu/internal/thumb"
	"golang.org/x/sys/unix"
)

func disk(p string) (total, free uint64) {
	var st unix.Statfs_t
	if unix.Statfs(p, &st) != nil {
		return 0, 0
	}
	return st.Blocks * uint64(st.Bsize), st.Bavail * uint64(st.Bsize)
}

// list answers with one short array for each item, because a directory can have
// 100,000 items: [name, directory, size, time] and for a directory also
// [number of items, cover photo].
func (s *Server) list(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	l, err := s.loc(u, r.URL.Query().Get("p"), false)
	if err != nil {
		return err
	}
	list, err := l.ReadDir()
	if err != nil {
		return err
	}
	return s.sendList(w, r, list, s.ix.Dirs(l), l.Write && u.CanWrite(l.Name))
}

func (s *Server) sendList(w http.ResponseWriter, r *http.Request, list []store.Entry, dirs map[string]index.DirInfo, write bool) error {
	sortEntries(list)
	b := make([]byte, 0, 64+len(list)*64)
	b = append(b, `{"write":`...)
	b = strconv.AppendBool(b, write)
	b = append(b, `,"ready":`...)
	b = strconv.AppendBool(b, s.ix.Ready())
	b = append(b, `,"items":[`...)
	for i, e := range list {
		if i > 0 {
			b = append(b, ',')
		}
		b = append(b, '[')
		b = appendString(b, e.Name)
		d := dirs[e.Name]
		if e.Dir {
			b = append(b, ",1,"...)
			b = strconv.AppendInt(b, d.Size, 10)
		} else {
			b = append(b, ",0,"...)
			b = strconv.AppendInt(b, e.Size, 10)
		}
		b = append(b, ',')
		b = strconv.AppendInt(b, e.Mtime, 10)
		if e.Dir {
			b = append(b, ',')
			b = strconv.AppendInt(b, int64(d.Count), 10)
			b = append(b, ',')
			b = appendString(b, d.Cover)
		}
		b = append(b, ']')
	}
	b = append(b, "]}"...)
	return send(w, r, "application/json", b)
}

var gz = sync.Pool{New: func() any { g, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed); return g }}

func send(w http.ResponseWriter, r *http.Request, kind string, b []byte) error {
	w.Header().Set("Content-Type", kind)
	if len(b) < 2000 || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		_, err := w.Write(b)
		return err
	}
	w.Header().Set("Content-Encoding", "gzip")
	g := gz.Get().(*gzip.Writer)
	defer gz.Put(g)
	g.Reset(w)
	g.Write(b)
	return g.Close()
}

func appendString(b []byte, s string) []byte {
	for i := range len(s) {
		if c := s[i]; c < 0x20 || c == '"' || c == '\\' || c >= utf8.RuneSelf {
			q, _ := json.Marshal(s)
			return append(b, q...)
		}
	}
	b = append(b, '"')
	b = append(b, s...)
	return append(b, '"')
}

// sortEntries puts directories first and compares numbers by value: "2" before "10".
func sortEntries(l []store.Entry) {
	slices.SortFunc(l, func(a, b store.Entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return natural(a.Name, b.Name)
	})
}

func natural(a, b string) int {
	i, j := 0, 0
	digit := func(c byte) bool { return '0' <= c && c <= '9' }
	low := func(c byte) byte {
		if 'A' <= c && c <= 'Z' {
			return c + 32
		}
		return c
	}
	for i < len(a) && j < len(b) {
		if digit(a[i]) && digit(b[j]) {
			for i < len(a) && a[i] == '0' {
				i++
			}
			for j < len(b) && b[j] == '0' {
				j++
			}
			x, y := i, j
			for i < len(a) && digit(a[i]) {
				i++
			}
			for j < len(b) && digit(b[j]) {
				j++
			}
			if d := (i - x) - (j - y); d != 0 {
				return d
			}
			if d := strings.Compare(a[x:i], b[y:j]); d != 0 {
				return d
			}
			continue
		}
		if d := int(low(a[i])) - int(low(b[j])); d != 0 {
			return d
		}
		i++
		j++
	}
	if d := (len(a) - i) - (len(b) - j); d != 0 {
		return d
	}
	return strings.Compare(a, b)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	hits := s.ix.Search(r.URL.Query().Get("q"), 60, func(f *store.Folder) bool { return u.CanRead(f.Name) })
	out := make([][4]any, len(hits))
	for i, h := range hits {
		d := 0
		if h.Dir {
			d = 1
		}
		out[i] = [4]any{h.Path, d, h.Size, h.Mtime}
	}
	b, err := json.Marshal(map[string]any{"ready": s.ix.Ready(), "items": out})
	if err != nil {
		return err
	}
	return send(w, r, "application/json", b)
}

func (s *Server) thumb(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	l, err := s.loc(u, r.URL.Query().Get("p"), false)
	if err != nil {
		return err
	}
	return s.sendThumb(w, r, l)
}

func (s *Server) sendThumb(w http.ResponseWriter, r *http.Request, l store.Loc) error {
	q := r.URL.Query()
	n, _ := strconv.Atoi(q.Get("s"))
	p, err := s.th.Get(r.Context(), l, thumb.Size(n))
	if err != nil {
		return err
	}
	if q.Get("v") != "" { // The address has the time of the file, so the answer cannot become old.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	http.ServeFile(w, r, p)
	return nil
}

// The system table of file types is different on each computer.
var types = map[string]string{
	".mkv": "video/x-matroska", ".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".avi": "video/x-msvideo",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".flac": "audio/flac", ".ogg": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav",
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif", ".svg": "image/svg+xml", ".bmp": "image/bmp", ".ico": "image/x-icon",
	".pdf": "application/pdf", ".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8", ".txt": "text/plain; charset=utf-8", ".md": "text/plain; charset=utf-8",
	".vtt": "text/vtt; charset=utf-8", ".srt": "text/plain; charset=utf-8", ".json": "application/json", ".zip": "application/zip",
}

func fileType(name string) string {
	if t := types[strings.ToLower(path.Ext(name))]; t != "" {
		return t
	}
	return "application/octet-stream"
}

// etag changes with the content of a file.
func etag(size, nano int64) string {
	return `"` + strconv.FormatInt(size, 36) + "-" + strconv.FormatInt(nano, 36) + `"`
}

func (s *Server) raw(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	l, err := s.loc(u, "/"+r.PathValue("path"), false)
	if err != nil {
		return err
	}
	return sendFile(w, r, l)
}

// sendFile sends the content of a file. The kernel sends it directly from the disk.
func sendFile(w http.ResponseWriter, r *http.Request, l store.Loc) error {
	f, st, err := l.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", fileType(l.Base()))
	// A file can be a web page with harmful code. These rules stop its scripts and
	// do not let it use the session of the user.
	h.Set("Content-Security-Policy", "sandbox; default-src 'none'; style-src 'unsafe-inline'; img-src data:")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", etag(st.Size(), st.ModTime().UnixNano()))
	if r.URL.Query().Has("dl") {
		h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": l.Base()}))
	}
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

func (s *Server) zip(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	ls, err := s.locs(u, r.URL.Query()["p"], false)
	if err != nil {
		return err
	}
	return sendZip(w, r, ls)
}

// sendZip sends items as one ZIP file while it reads them. It does not compress,
// because most large files are already compressed. Thus it is as fast as the disk.
func sendZip(w http.ResponseWriter, r *http.Request, ls []store.Loc) error {
	name := ls[0].Base()
	if len(ls) > 1 {
		name = "Koppu " + time.Now().Format("2006-01-02 15.04")
	}
	for _, l := range ls { // Find an error before the answer starts.
		if _, err := l.Root.Stat(l.Rel); err != nil {
			return store.Clean(err)
		}
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + ".zip"}))
	z := zip.NewWriter(w)
	used := map[string]bool{}
	for _, l := range ls {
		n := l.Base()
		for i := 2; used[n]; i++ {
			n = strconv.Itoa(i) + " " + l.Base()
		}
		used[n] = true
		if err := addZip(r, z, l, n, 0); err != nil {
			// The answer has started, so a status is not possible. A broken connection
			// shows the browser that the download is not complete.
			panic(http.ErrAbortHandler)
		}
	}
	return z.Close()
}

func addZip(r *http.Request, z *zip.Writer, l store.Loc, name string, depth int) error {
	if err := r.Context().Err(); err != nil {
		return err
	}
	st, err := l.Root.Stat(l.Rel)
	if err != nil || depth > 200 {
		return err
	}
	h := &zip.FileHeader{Name: name, Method: zip.Store, Modified: st.ModTime()}
	if !st.IsDir() {
		f, _, err := l.Open()
		if err != nil {
			return err
		}
		defer f.Close()
		out, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	}
	h.Name += "/"
	if _, err := z.CreateHeader(h); err != nil {
		return err
	}
	list, err := l.ReadDir()
	if err != nil {
		return err
	}
	sortEntries(list)
	for _, e := range list {
		if e.Dir && e.Link { // A link can make a circle.
			continue
		}
		if err := addZip(r, z, l.Join(e.Name), name+"/"+e.Name, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// ---------- changes ----------

func (s *Server) mkdir(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct{ Path string }
	if err := body(w, r, &q); err != nil {
		return err
	}
	l, err := s.loc(u, q.Path, true)
	if err != nil {
		return err
	}
	if !store.ValidName(l.Base()) {
		return store.ErrBadPath
	}
	if err := l.Mkdir(); err != nil {
		return err
	}
	s.refresh(l.Dir())
	reply(w, 200, map[string]string{"path": l.Virtual()})
	return nil
}

func (s *Server) rename(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct{ Path, Name string }
	if err := body(w, r, &q); err != nil {
		return err
	}
	l, err := s.loc(u, q.Path, true)
	if err != nil {
		return err
	}
	to, err := l.Rename(q.Name)
	if err != nil {
		return err
	}
	s.moved(l, to)
	s.refresh(l.Dir())
	reply(w, 200, map[string]string{"path": to.Virtual()})
	return nil
}

func (s *Server) trashList(w http.ResponseWriter, _ *http.Request, u *auth.User) error {
	out := []store.Trashed{}
	for _, f := range s.st.Folders {
		if u.CanRead(f.Name) {
			out = append(out, f.ListTrash()...)
		}
	}
	slices.SortStableFunc(out, func(a, b store.Trashed) int { return int(b.At - a.At) })
	reply(w, 200, out)
	return nil
}

func (s *Server) trash(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct {
		Paths     []string
		Permanent bool
	}
	if err := body(w, r, &q); err != nil {
		return err
	}
	ls, err := s.locs(u, q.Paths, true)
	if err != nil {
		return err
	}
	ids, dirs := []string{}, []store.Loc{}
	for _, l := range ls {
		if q.Permanent {
			err = l.Delete()
		} else {
			var t store.Trashed
			if t, err = l.Trash(u.Name, s.ix.Info(l).Size); err == nil {
				ids = append(ids, t.ID)
			}
		}
		if err != nil {
			break
		}
		dirs = append(dirs, l.Dir())
	}
	s.refresh(dirs...)
	if err != nil {
		return err
	}
	reply(w, 200, map[string]any{"ids": ids})
	return nil
}

func (s *Server) ids(w http.ResponseWriter, r *http.Request, u *auth.User) ([]string, error) {
	var q struct{ IDs []string }
	if err := body(w, r, &q); err != nil {
		return nil, err
	}
	for _, id := range q.IDs {
		f, _, _ := strings.Cut(id, "/")
		if _, err := s.loc(u, "/"+f, true); err != nil {
			return nil, err
		}
	}
	return q.IDs, nil
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	ids, err := s.ids(w, r, u)
	if err != nil {
		return err
	}
	var dirs []store.Loc
	paths := []string{}
	for _, id := range ids {
		var to store.Loc
		if to, err = s.st.Restore(id); err != nil {
			break
		}
		dirs, paths = append(dirs, to.Dir()), append(paths, to.Virtual())
	}
	s.refresh(dirs...)
	if err != nil {
		return err
	}
	reply(w, 200, map[string]any{"paths": paths})
	return nil
}

func (s *Server) purge(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	ids, err := s.ids(w, r, u)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.st.Purge(id); err != nil {
			return err
		}
	}
	reply(w, 200, struct{}{})
	return nil
}
