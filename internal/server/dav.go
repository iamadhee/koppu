package server

import (
	"context"
	"crypto/rand"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/store"
	"golang.org/x/net/webdav"
)

const davRoot = "/dav"

// dav serves the folders to other programs, such as the file manager of a computer.
// The library knows the protocol and the locks. The rest of this file is the disk.
func (s *Server) dav(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	// A cookie is not sufficient here, so a web page cannot use the login of the browser.
	u := s.proxyUser(r)
	if name, pw, ok := r.BasicAuth(); u == nil && ok {
		var err error
		if u, err = s.db.Basic(name, pw, s.client(r)); errors.Is(err, auth.ErrSlow) {
			h.Set("Retry-After", "60")
			fail(w, r, err)
			return
		}
	}
	if u == nil {
		h.Set("WWW-Authenticate", `Basic realm="Koppu", charset="UTF-8"`)
		http.Error(w, "log in first", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == davRoot {
		r.URL.Path += "/"
	}
	d := &davRequest{s: s, u: u, r: r, path: strings.TrimPrefix(r.URL.Path, davRoot)}
	status := d.before()
	if status != 0 {
		http.Error(w, webdav.StatusText(status), status)
		return
	}
	if r.Method == "GET" || r.Method == "HEAD" {
		if l, err := s.loc(u, d.path, false); err != nil {
			fail(w, r, err)
		} else if err := sendFile(w, r, l); errors.Is(err, store.ErrNotFile) {
			http.Error(w, "this is a folder; open this address in a WebDAV program", http.StatusMethodNotAllowed)
		} else if err != nil {
			fail(w, r, err)
		}
		return
	}
	rc := http.NewResponseController(w)
	if r.Method != "PUT" {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	}
	r.Body = davBody{patient{r.Body, rc}, d}
	lib := webdav.Handler{Prefix: davRoot, FileSystem: d, LockSystem: s.locks}
	lib.ServeHTTP(davWriter{w, d}, r)
	rc.SetReadDeadline(time.Time{})
}

// davRequest is the disk for one request.
type davRequest struct {
	s     *Server
	u     *auth.User
	r     *http.Request
	path  string
	err   error                  // why a change was not possible
	bad   error                  // a read or a write stopped, so the new file is not complete
	known map[string]fs.FileInfo // the items of the last listing
}

// before refuses the requests that the library does not handle safely.
func (d *davRequest) before() int {
	h := d.r.Header
	switch d.r.Method {
	case "POST":
		return http.StatusMethodNotAllowed
	case "PROPFIND":
		if v := h.Get("Depth"); v != "0" && v != "1" { // The full tree can have a million files.
			return http.StatusForbidden
		}
	case "LOCK", "UNLOCK":
		// The library does not know who can change the files. A lock stops the other users.
		if _, err := d.s.loc(d.u, d.path, true); err != nil {
			return davStatus(http.StatusForbidden, err, true)
		}
		sec, err := strconv.Atoi(strings.TrimPrefix(h.Get("Timeout"), "Second-"))
		if err != nil || sec < 0 || sec > 3600 { // A lock must end if the program goes away.
			h.Set("Timeout", "Second-3600")
		}
	case "PUT":
		if h.Get("Content-Range") != "" { // The library would replace the file with one part of it.
			return http.StatusBadRequest
		}
		st, err := d.Stat(d.r.Context(), d.path)
		if none := h.Get("If-None-Match"); none == "*" && err == nil {
			return http.StatusPreconditionFailed
		}
		if want := h.Get("If-Match"); want != "" && (err != nil || want != "*" && !strings.Contains(want, etag(st.Size(), st.ModTime().UnixNano()))) {
			return http.StatusPreconditionFailed
		}
	case "MOVE", "COPY":
		// Some proxies change the host name of the request, but not this address.
		to, err := url.Parse(h.Get("Destination"))
		if err != nil || !strings.HasPrefix(to.Path, davRoot+"/") {
			return http.StatusBadGateway
		}
		h.Set("Destination", (&url.URL{Path: to.Path}).EscapedPath())
		if h.Get("Overwrite") == "" {
			h.Set("Overwrite", "T")
		}
		// The library removes the destination first, so find all other errors before that.
		src, err := d.s.loc(d.u, d.path, d.r.Method == "MOVE")
		if err != nil {
			return davStatus(http.StatusForbidden, err, false)
		}
		dst, err := d.s.loc(d.u, strings.TrimPrefix(to.Path, davRoot), true)
		if err != nil {
			return davStatus(http.StatusForbidden, err, true)
		}
		if src.IsRoot() || dst.IsRoot() || !store.ValidName(dst.Base()) || dst.Within(src) || src.Within(dst) {
			return http.StatusForbidden
		}
		if _, err := src.Root.Stat(src.Rel); err != nil {
			return davStatus(http.StatusForbidden, store.Clean(err), false)
		}
		if st, err := dst.Root.Stat(dst.Dir().Rel); err != nil || !st.IsDir() {
			return http.StatusConflict
		}
	}
	return 0
}

// davStatus gives the status of an error. change is true if the error is in the
// place that the request wants to change.
func davStatus(status int, err error, change bool) int {
	switch {
	case errors.Is(err, store.ErrReadOnly), errors.Is(err, store.ErrBadPath), errors.Is(err, store.ErrDevice), errors.Is(err, fs.ErrPermission):
		return http.StatusForbidden
	case errors.Is(err, syscall.ENOSPC):
		return http.StatusInsufficientStorage
	case errors.Is(err, store.ErrNotFile):
		return http.StatusMethodNotAllowed
	case errors.Is(err, store.ErrNotFound) && change:
		return http.StatusConflict
	case errors.Is(err, store.ErrNotFound):
		return http.StatusNotFound
	}
	return status
}

// davWriter replaces the status of the library, which is the same for most errors.
type davWriter struct {
	http.ResponseWriter
	d *davRequest
}

func (w davWriter) WriteHeader(status int) {
	if status >= 400 && w.d.err != nil {
		status = davStatus(status, w.d.err, true)
	}
	w.ResponseWriter.WriteHeader(status)
}

// davBody remembers if the client stopped before the end of the file.
type davBody struct {
	patient
	d *davRequest
}

func (b davBody) Read(p []byte) (int, error) {
	n, err := b.patient.Read(p)
	if err != nil && err != io.EOF {
		b.d.bad = err
	}
	return n, err
}
func (b davBody) Close() error { return nil } // The server closes the body.

// failed keeps the error for the status, and gives the library an error that it knows.
func (d *davRequest) failed(err error) error {
	if err == nil {
		return nil
	}
	if d.err == nil {
		d.err = err
	}
	return davError(err)
}

func davError(err error) error {
	switch {
	case errors.Is(err, store.ErrNotFound):
		return fs.ErrNotExist
	case errors.Is(err, store.ErrExists):
		return fs.ErrExist
	case errors.Is(err, store.ErrReadOnly), errors.Is(err, store.ErrBadPath):
		return fs.ErrPermission
	}
	return err
}

// litter reports if a file manager made this file for itself. It writes such files
// again and again, so they do not go to the trash.
func litter(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, "._") || strings.EqualFold(name, "Thumbs.db") || strings.EqualFold(name, "desktop.ini")
}

func (d *davRequest) Mkdir(_ context.Context, name string, _ fs.FileMode) error {
	l, err := d.s.loc(d.u, name, true)
	if err == nil && !store.ValidName(l.Base()) {
		err = store.ErrBadPath
	}
	if err == nil {
		err = l.Mkdir()
	}
	if err == nil {
		d.s.ix.Touch(l.Dir())
	}
	return d.failed(err)
}

func (d *davRequest) RemoveAll(_ context.Context, name string) error {
	l, err := d.s.loc(d.u, name, true)
	if err != nil {
		return d.failed(err)
	}
	if litter(l.Base()) {
		err = l.Delete()
	} else {
		_, err = l.Trash(d.u.Name, d.s.ix.Info(l).Size)
	}
	if err == nil {
		d.s.ix.Touch(l.Dir())
	}
	return d.failed(err)
}

func (d *davRequest) Rename(ctx context.Context, from, to string) error {
	a, err := d.s.loc(d.u, from, true)
	if err != nil {
		return d.failed(err)
	}
	b, err := d.s.loc(d.u, to, true)
	if err != nil {
		return d.failed(err)
	}
	if err := a.MoveTo(ctx, b); err != nil {
		return d.failed(err)
	}
	d.s.moved(a, b)
	d.s.ix.Touch(a.Dir())
	d.s.ix.Touch(b.Dir())
	return nil
}

func (d *davRequest) Stat(_ context.Context, name string) (fs.FileInfo, error) {
	if i := d.known[name]; i != nil {
		return i, nil
	}
	if name == "" || name == "/" {
		return davInfo{name: "/", mod: davStart, dir: true}, nil
	}
	l, err := d.s.loc(d.u, name, false)
	if err != nil {
		return nil, davError(err)
	}
	st, err := l.Root.Stat(l.Rel)
	if err != nil {
		return nil, davError(store.Clean(err))
	}
	if !st.IsDir() && !st.Mode().IsRegular() {
		return nil, fs.ErrNotExist
	}
	// On a disk that ignores case, "a" and "A" are the same file. Without this, the
	// library would remove the file before it changes the name from "a" to "A".
	if from := path.Clean(d.path); d.r.Method == "MOVE" && from != path.Clean(name) && strings.EqualFold(from, path.Clean(name)) {
		if src, err := d.s.loc(d.u, from, false); err == nil {
			if x, err := src.Root.Stat(src.Rel); err == nil && os.SameFile(x, st) {
				return nil, fs.ErrNotExist
			}
		}
	}
	return davInfo{l.Base(), st.Size(), st.ModTime(), st.IsDir()}, nil
}

func (d *davRequest) OpenFile(ctx context.Context, name string, flag int, _ fs.FileMode) (webdav.File, error) {
	if flag&os.O_CREATE != 0 {
		return d.create(name)
	}
	i, err := d.Stat(ctx, name)
	if err != nil {
		return nil, err
	}
	n := &davNode{d: d, info: i, name: name}
	if name != "" && name != "/" {
		if n.at, err = d.s.loc(d.u, name, flag&os.O_RDWR != 0); err != nil {
			return nil, d.failed(err)
		}
	}
	return n, nil
}

func (d *davRequest) create(name string) (webdav.File, error) {
	l, err := d.s.loc(d.u, name, true)
	if err != nil {
		return nil, d.failed(err)
	}
	if !store.ValidName(l.Base()) || l.IsRoot() {
		return nil, d.failed(store.ErrBadPath)
	}
	if st, err := l.Root.Stat(l.Rel); err == nil && st.IsDir() {
		return nil, d.failed(store.ErrNotFile)
	}
	id := rand.Text()
	tmp := l.Dir().Join(davTmp + id)
	note := filepath.Join(d.s.cfg.Data, "dav", id)
	if err := os.WriteFile(note, []byte(l.Dir().Virtual()), 0o600); err != nil {
		return nil, d.failed(err)
	}
	f, err := tmp.Root.OpenFile(tmp.Rel, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o666)
	if err != nil {
		os.Remove(note)
		return nil, d.failed(store.Clean(err))
	}
	return &davNew{davNode: davNode{d: d, at: l, name: name, f: f}, tmp: tmp, note: note}, nil
}

// davStart is the time of the top folder, which is not on the disk.
var davStart = time.Now()

const davTmp = store.Private + "dav-"

// davClean removes the files that were not complete when the server stopped. For each
// new file, a note in the data directory has its place.
func (s *Server) davClean() {
	dir := filepath.Join(s.cfg.Data, "dav")
	os.MkdirAll(dir, 0o700)
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		note := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(note)
		if err != nil {
			continue
		}
		if l, err := s.st.Resolve(string(b)); err == nil && l.Write {
			l.Root.Remove(l.Join(davTmp + e.Name()).Rel)
		}
		os.Remove(note)
	}
}

// davInfo has the ETag and the type, so the library does not open each file.
type davInfo struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func (i davInfo) Name() string       { return i.name }
func (i davInfo) Size() int64        { return i.size }
func (i davInfo) ModTime() time.Time { return i.mod }
func (i davInfo) IsDir() bool        { return i.dir }
func (i davInfo) Sys() any           { return nil }
func (i davInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o777
	}
	return 0o666
}
func (i davInfo) ETag(context.Context) (string, error) {
	return etag(i.size, i.mod.UnixNano()), nil
}
func (i davInfo) ContentType(context.Context) (string, error) { return fileType(i.name), nil }

// davNode is an item that exists. It opens the file only if the library reads it.
type davNode struct {
	d    *davRequest
	at   store.Loc
	name string
	info fs.FileInfo
	f    *os.File
}

func (n *davNode) open() (err error) {
	if n.f == nil {
		if n.f, _, err = n.at.Open(); err != nil {
			n.d.bad = err
		}
	}
	return err
}

func (n *davNode) Read(p []byte) (int, error) {
	if err := n.open(); err != nil {
		return 0, err
	}
	k, err := n.f.Read(p)
	if err != nil && err != io.EOF {
		n.d.bad = err
	}
	return k, err
}

func (n *davNode) Seek(o int64, w int) (int64, error) {
	if err := n.open(); err != nil {
		return 0, err
	}
	return n.f.Seek(o, w)
}

func (n *davNode) Write([]byte) (int, error)  { return 0, fs.ErrPermission }
func (n *davNode) Stat() (fs.FileInfo, error) { return n.info, nil }
func (n *davNode) Close() error {
	if n.f != nil {
		return n.f.Close()
	}
	return nil
}

func (n *davNode) Readdir(int) ([]fs.FileInfo, error) {
	var out []fs.FileInfo
	if n.at.Folder == nil {
		for _, f := range n.d.s.st.Folders {
			if n.d.u.CanRead(f.Name) {
				if i, err := n.d.Stat(n.d.r.Context(), "/"+f.Name); err == nil {
					out = append(out, i)
				}
			}
		}
		return out, nil
	}
	list, err := n.at.ReadDir()
	if err != nil {
		return nil, davError(err)
	}
	n.d.known = make(map[string]fs.FileInfo, len(list))
	for _, e := range list {
		if e.Dir && e.Link && n.d.r.Method == "COPY" { // A link can make a circle.
			continue
		}
		i := davInfo{e.Name, e.Size, time.Unix(0, e.Nano), e.Dir}
		out = append(out, i)
		if n.d.r.Method == "PROPFIND" {
			n.d.known[path.Join(n.name, e.Name)] = i
		}
	}
	return out, nil
}

// The file manager shows the free space with these two properties.
var (
	quotaFree = xml.Name{Space: "DAV:", Local: "quota-available-bytes"}
	quotaUsed = xml.Name{Space: "DAV:", Local: "quota-used-bytes"}
)

func (n *davNode) DeadProps() (map[xml.Name]webdav.Property, error) {
	if !n.info.IsDir() || path.Clean(n.name) != path.Clean(n.d.path) {
		return nil, nil
	}
	var total, free uint64
	if n.at.Folder != nil {
		total, free = disk(n.at.Path)
	} else { // The folders can be on different disks. Show the one with the most space.
		for _, f := range n.d.s.st.Folders {
			if a, b := disk(f.Path); n.d.u.CanRead(f.Name) && b > free {
				total, free = a, b
			}
		}
	}
	if total == 0 {
		return nil, nil
	}
	num := func(x xml.Name, v uint64) webdav.Property {
		return webdav.Property{XMLName: x, InnerXML: []byte(strconv.FormatUint(v, 10))}
	}
	return map[xml.Name]webdav.Property{quotaFree: num(quotaFree, free), quotaUsed: num(quotaUsed, total-free)}, nil
}

const microsoft = "urn:schemas-microsoft-com:"

// Patch accepts the properties that Windows sends after each copy, and uses the time
// of the file. If it refuses them, Windows shows an error.
func (n *davNode) Patch(ps []webdav.Proppatch) ([]webdav.Propstat, error) {
	ok, no := webdav.Propstat{Status: http.StatusOK}, webdav.Propstat{Status: http.StatusForbidden}
	var mod time.Time
	for _, p := range ps {
		for _, x := range p.Props {
			if x.XMLName.Space != microsoft || p.Remove {
				no.Props = append(no.Props, webdav.Property{XMLName: x.XMLName})
				continue
			}
			ok.Props = append(ok.Props, webdav.Property{XMLName: x.XMLName})
			if x.XMLName.Local == "Win32LastModifiedTime" {
				mod, _ = http.ParseTime(string(x.InnerXML))
			}
		}
	}
	if len(no.Props) > 0 { // All changes succeed, or none.
		if len(ok.Props) == 0 {
			return []webdav.Propstat{no}, nil
		}
		ok.Status = webdav.StatusFailedDependency
		return []webdav.Propstat{no, ok}, nil
	}
	if !mod.IsZero() {
		if err := n.at.Root.Chtimes(n.at.Rel, time.Time{}, mod); err != nil {
			return nil, store.Clean(err)
		}
		n.d.s.ix.Touch(n.at.Dir())
	}
	return []webdav.Propstat{ok}, nil
}

// davNew is a new file. It has a private name until Close, and gets its real name
// only if it is complete.
type davNew struct {
	davNode
	tmp  store.Loc
	note string
}

func (n *davNew) Write(p []byte) (int, error) {
	k, err := n.f.Write(p)
	if err != nil {
		n.d.bad = err
	}
	return k, err
}

// ReadFrom lets the kernel copy the data of a file on the server.
func (n *davNew) ReadFrom(r io.Reader) (int64, error) {
	var k int64
	var err error
	if from, ok := r.(*davNode); ok {
		if err := from.open(); err != nil {
			return 0, err
		}
		k, err = io.Copy(n.f, from.f)
	} else {
		k, err = io.CopyBuffer(struct{ io.Writer }{n.f}, r, make([]byte, 256<<10))
	}
	if err != nil {
		n.d.bad = err
	}
	return k, err
}

// Stat runs after the last byte. The library uses its ETag after Close.
func (n *davNew) Stat() (fs.FileInfo, error) {
	if sec, err := strconv.ParseInt(n.d.r.Header.Get("X-OC-Mtime"), 10, 64); err == nil && sec > 0 && n.d.r.Method == "PUT" {
		n.tmp.Root.Chtimes(n.tmp.Rel, time.Time{}, time.Unix(sec, 0))
	}
	st, err := n.f.Stat()
	if err != nil {
		return nil, err
	}
	return davInfo{n.at.Base(), st.Size(), st.ModTime(), false}, nil
}

func (n *davNew) Close() error {
	defer os.Remove(n.note)
	err := n.d.bad
	if err == nil {
		err = n.f.Sync()
	}
	if e := n.f.Close(); err == nil {
		err = e
	}
	if err == nil {
		if n.d.r.Method == "LOCK" { // A lock on a free name makes an empty file. It must not replace a file.
			err = n.tmp.MoveTo(n.d.r.Context(), n.at)
		} else {
			err = n.at.Put(n.tmp, n.d.u.Name, !litter(n.at.Base()))
		}
	}
	if err != nil {
		n.tmp.Root.Remove(n.tmp.Rel)
		return n.d.failed(store.Clean(err))
	}
	n.d.s.ix.Touch(n.at.Dir())
	return nil
}
