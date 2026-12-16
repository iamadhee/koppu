package server

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iamadhee/koppu/internal/store"
)

func (e *env) dav(name, pw string) *client {
	return &client{e: e, header: map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(name+":"+pw))}}
}

// with sends one request with more headers.
func (c *client) with(method, p string, body any, h ...string) (int, string, http.Header) {
	c.e.t.Helper()
	old := c.header
	c.header = map[string]string{}
	for k, v := range old {
		c.header[k] = v
	}
	for i := 0; i < len(h); i += 2 {
		c.header[h[i]] = h[i+1]
	}
	defer func() { c.header = old }()
	return c.do(method, p, body)
}

func (e *env) file(p string) string {
	b, err := os.ReadFile(e.d + p)
	if err != nil {
		return "no file"
	}
	return string(b)
}

func (e *env) clean() {
	e.t.Helper()
	filepath.WalkDir(e.d, func(p string, _ os.DirEntry, _ error) error {
		if b := filepath.Base(p); strings.HasPrefix(b, store.Private) && b != ".koppu-trash" {
			e.t.Error("a temporary file stays:", p)
		}
		return nil
	})
}

func (e *env) trashed() (out []string) {
	for _, t := range e.s.st.Folders[0].ListTrash() {
		out = append(out, t.Name)
	}
	return out
}

func TestDavLogin(t *testing.T) {
	e := start(t, nil)
	o := e.owner()
	e.guest(map[string]string{"Files": "r"})
	s, _, h := (&client{e: e}).do("PROPFIND", "/dav/", nil)
	if s != 401 || !strings.HasPrefix(h.Get("WWW-Authenticate"), "Basic ") {
		t.Error(s, h)
	}
	o.status(401, "GET", "/dav/Files/a.txt", nil) // The cookie of the web app is not sufficient.
	e.dav("me", "wrong password").status(401, "GET", "/dav/Files/a.txt", nil)
	c := e.dav("me", "long password")
	if c.ok("GET", "/dav/Files/a.txt", nil) != "hello world" {
		t.Error("the file is not correct")
	}
	g := e.dav("guest", "guest password")
	if _, b, _ := g.with("PROPFIND", "/dav/", nil, "Depth", "1"); !strings.Contains(b, "/dav/Files/") || !strings.Contains(b, "quota-available-bytes>") || strings.Contains(b, "Photos") {
		t.Error("the guest sees the wrong folders", b)
	}
	g.status(404, "GET", "/dav/Photos/p.txt", nil)
	g.status(403, "PUT", "/dav/Files/a.txt", []byte("x"))
	g.status(403, "DELETE", "/dav/Files/a.txt", nil)
	g.status(403, "MKCOL", "/dav/Files/x", nil)
	for _, m := range []string{"MOVE", "COPY"} {
		if s, b, _ := g.with(m, "/dav/Files/a.txt", nil, "Destination", "/dav/Files/x.txt"); s != 403 {
			t.Error(m, s, b)
		}
	}
	if s, _, _ := g.with("COPY", "/dav/Files/a.txt", nil, "Destination", "/dav/Photos/x.txt"); s != 409 {
		t.Error("copy to a folder without access", s)
	}
	if s, _, _ := g.with("PROPPATCH", "/dav/Files/a.txt", []byte(patchTime)); s != 403 {
		t.Error("the guest changed the time", s)
	}
	if e.file("/files/a.txt") != "hello world" {
		t.Error("the guest changed a file")
	}
	// The other site cannot use WebDAV when the login is off.
	n := start(t, func(c *Config) { c.Auth.Mode = "none" })
	x := &client{e: n, header: map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://bad.example"}}
	x.status(403, "DELETE", "/dav/Files/a.txt", nil)
	x.status(403, "PUT", "/dav/Files/a.txt", []byte("x"))
}

const patchTime = `<?xml version="1.0"?><D:propertyupdate xmlns:D="DAV:" xmlns:Z="urn:schemas-microsoft-com:"><D:set><D:prop><Z:Win32LastModifiedTime>Tue, 14 Nov 2023 22:13:20 GMT</Z:Win32LastModifiedTime><Z:Win32FileAttributes>00000020</Z:Win32FileAttributes></D:prop></D:set></D:propertyupdate>`

func TestDavFiles(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	_, b, h := c.with("PROPFIND", "/dav/Files", nil, "Depth", "1")
	for _, x := range []string{"<D:href>/dav/Files/a.txt</D:href>", "<D:href>/dav/Files/sub/</D:href>", "<D:getcontentlength>11</D:getcontentlength>", "<D:getcontenttype>text/plain; charset=utf-8</D:getcontenttype>", "quota-available-bytes"} {
		if !strings.Contains(b, x) {
			t.Error("the listing does not have", x)
		}
	}
	if !strings.Contains(h.Get("Content-Type"), "xml") {
		t.Error(h)
	}
	_, _, h = c.do("GET", "/dav/Files/a.txt", nil)
	if !strings.Contains(strings.ReplaceAll(b, "&#34;", `"`), h.Get("ETag")) {
		t.Error("the ETag of the listing is different from", h.Get("ETag"))
	}
	if s, b, _ := c.with("GET", "/dav/Files/a.txt", nil, "Range", "bytes=6-"); s != 206 || b != "world" {
		t.Error(s, b)
	}
	// New file, with its time.
	s, _, h := c.with("PUT", "/dav/Files/கோப்பு 1.txt", []byte("new"), "X-OC-Mtime", "1700000000")
	st, err := os.Stat(e.d + "/files/கோப்பு 1.txt")
	if s != 201 || err != nil || st.ModTime().Unix() != 1700000000 || h.Get("ETag") != etag(st.Size(), st.ModTime().UnixNano()) {
		t.Error(s, err, h)
	}
	// The old version goes to the trash.
	c.status(201, "PUT", "/dav/Files/a.txt", []byte("version 2"))
	if e.file("/files/a.txt") != "version 2" || fmt.Sprint(e.trashed()) != "[a.txt]" {
		t.Error(e.file("/files/a.txt"), e.trashed())
	}
	for range 3 { // A file manager writes this file all the time.
		c.status(201, "PUT", "/dav/Files/.DS_Store", []byte("x"))
	}
	c.status(204, "DELETE", "/dav/Files/.DS_Store", nil)
	if len(e.trashed()) != 1 {
		t.Error("the trash has files of the file manager", e.trashed())
	}
	c.status(204, "DELETE", "/dav/Files/sub", nil)
	if len(e.trashed()) != 2 {
		t.Error("a deleted folder is not in the trash")
	}
	c.status(404, "DELETE", "/dav/Files/sub", nil)
	c.status(201, "MKCOL", "/dav/Files/new", nil)
	c.status(405, "MKCOL", "/dav/Files/new", nil)
	c.status(409, "MKCOL", "/dav/Files/none/new", nil)
	c.status(409, "PUT", "/dav/Files/none/x.txt", []byte("x"))
	c.status(405, "PUT", "/dav/Files/new", []byte("x"))
	c.status(403, "PUT", "/dav/Read/x.txt", []byte("x"))
	if s, _, _ := c.do("PROPPATCH", "/dav/Files/a.txt", []byte(patchTime)); s != 207 {
		t.Error(s)
	}
	if st, _ := os.Stat(e.d + "/files/a.txt"); st.ModTime().Unix() != 1700000000 {
		t.Error("Windows cannot set the time", st.ModTime())
	}
	e.clean()
	for range 100 { // The web app finds the new file.
		if strings.Contains(e.owner().ok("GET", "/api/search?q=1.txt", nil), "கோப்பு 1.txt") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the search does not find the new file")
}

func TestDavNoAccessOutside(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	os.Symlink("../secret.txt", e.d+"/files/link")
	for _, p := range []string{"/dav/Files/..%2f..%2fsecret.txt", "/dav/Files/%2e%2e/secret.txt", "/dav/Files/link", "/dav/Files/.koppu-trash", "/dav/Files/.KOPPU-trash/x", "/dav/etc/passwd"} {
		for _, m := range []string{"GET", "PROPFIND", "PUT", "DELETE", "MKCOL", "LOCK", "PROPPATCH"} {
			var body any
			if m == "PUT" {
				body = []byte("bad")
			}
			s, b, _ := c.with(m, p, body, "Depth", "0")
			if s/100 == 2 && !(p == "/dav/Files/link" && (m == "PUT" || m == "DELETE" || m == "MKCOL")) {
				t.Errorf("%s %s: %d %.80s", m, p, s, b)
			}
		}
		if s, _, _ := c.with("COPY", "/dav/Files/a.txt", nil, "Destination", p); s/100 == 2 && p != "/dav/Files/link" {
			t.Error("copy to", p)
		}
	}
	if e.file("/secret.txt") != "secret" {
		t.Error("a file outside the folders changed")
	}
	if s, _, _ := c.with("COPY", "/dav/Files/a.txt", nil, "Destination", "/raw/Files/x"); s != 502 {
		t.Error("copy to an address outside WebDAV", s)
	}
}

func TestDavMoveAndCopy(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	os.WriteFile(e.d+"/files/c.txt", []byte("ccc"), 0o644)
	do := func(want int, m, from, to string, h ...string) {
		t.Helper()
		if s, b, _ := c.with(m, "/dav"+from, nil, append(h, "Destination", "http://a-different-name.example/dav"+to)...); s != want {
			t.Errorf("%s %s to %s: got %d, want %d: %s", m, from, to, s, want, b)
		}
	}
	do(201, "COPY", "/Files/sub", "/Files/copy")
	do(201, "MOVE", "/Files/copy", "/Photos/copy")
	if e.file("/photos/copy/b.txt") != "bbb" || e.file("/files/copy/b.txt") != "no file" {
		t.Error("copy and move of a folder")
	}
	do(412, "MOVE", "/Files/c.txt", "/Files/a.txt", "Overwrite", "F")
	do(412, "COPY", "/Files/c.txt", "/Files/a.txt", "Overwrite", "F")
	if e.file("/files/a.txt") != "hello world" {
		t.Error("a file changed")
	}
	// These requests must not remove the destination.
	do(404, "MOVE", "/Files/none", "/Files/a.txt")
	do(404, "COPY", "/Files/none", "/Files/a.txt")
	do(403, "MOVE", "/Files/sub", "/Files")
	do(403, "MOVE", "/Files/sub/b.txt", "/Files/sub")
	do(403, "COPY", "/Files/sub/b.txt", "/Files/sub")
	do(403, "COPY", "/Files/sub", "/Files/sub/in")
	do(403, "MOVE", "/Files/a.txt", "/Read/a.txt")
	do(403, "MOVE", "/Files/a.txt", "/Files/a.txt")
	do(409, "MOVE", "/Files/a.txt", "/Files/none/a.txt")
	if e.file("/files/a.txt") != "hello world" || e.file("/files/sub/b.txt") != "bbb" || len(e.trashed()) != 0 {
		t.Error("a request with an error removed a file", e.trashed())
	}
	do(204, "MOVE", "/Files/c.txt", "/Files/a.txt")
	if e.file("/files/a.txt") != "ccc" || fmt.Sprint(e.trashed()) != "[a.txt]" {
		t.Error("the replaced file is not in the trash", e.trashed())
	}
	do(201, "MOVE", "/Files/a.txt", "/Files/A.txt") // Only the letters change.
	if e.file("/files/A.txt") != "ccc" || len(e.trashed()) != 1 {
		t.Error("the file is lost", e.trashed())
	}
	os.Symlink("..", e.d+"/files/sub/loop")
	do(201, "COPY", "/Files/sub", "/Files/once")
	if e.file("/files/once/b.txt") != "bbb" || e.file("/files/once/loop/once/b.txt") != "no file" {
		t.Error("the copy follows a circle")
	}
	e.clean()
}

func TestDavPartOfAFile(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	for _, head := range []string{"Content-Length: 100\r\n\r\npart", "Transfer-Encoding: chunked\r\n\r\n4\r\npart\r\n"} {
		for _, name := range []string{"a.txt", "new.txt"} {
			n, err := net.Dial("tcp", strings.TrimPrefix(e.url, "http://"))
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(n, "PUT /dav/Files/%s HTTP/1.1\r\nHost: x\r\nAuthorization: %s\r\n%s", name, c.header["Authorization"], head)
			time.Sleep(50 * time.Millisecond)
			n.(*net.TCPConn).CloseWrite()
			a, err := http.ReadResponse(bufio.NewReader(n), nil)
			if err == nil && a.StatusCode/100 == 2 {
				t.Error("the server accepted a part of a file")
			}
			if err == nil {
				io.Copy(io.Discard, a.Body)
			}
			n.Close()
		}
	}
	if s, _, _ := c.with("PUT", "/dav/Files/a.txt", []byte("x"), "Content-Range", "bytes 0-0/11"); s != 400 {
		t.Error(s)
	}
	time.Sleep(100 * time.Millisecond)
	if e.file("/files/a.txt") != "hello world" || e.file("/files/new.txt") != "no file" || len(e.trashed()) != 0 {
		t.Error("a stopped upload changed a file", e.file("/files/a.txt"), e.file("/files/new.txt"))
	}
	e.clean()
}

func TestDavConditions(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	_, _, h := c.do("GET", "/dav/Files/a.txt", nil)
	put := func(want int, p string, h ...string) {
		t.Helper()
		if s, _, _ := c.with("PUT", "/dav/Files/"+p, []byte("x"), h...); s != want {
			t.Error(p, h, s)
		}
	}
	put(412, "a.txt", "If-None-Match", "*")
	put(412, "a.txt", "If-Match", `"old"`)
	put(412, "none.txt", "If-Match", "*")
	put(201, "a.txt", "If-Match", h.Get("ETag"))
	put(201, "new.txt", "If-None-Match", "*")
	for _, d := range []string{"", "infinity"} {
		if s, _, _ := c.with("PROPFIND", "/dav/Files", nil, "Depth", d); s != 403 {
			t.Error("the server lists all folders at the same time", s)
		}
	}
}

func TestDavLock(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.dav("me", "long password")
	lock := []byte(`<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>x</D:owner></D:lockinfo>`)
	s, b, h := c.with("LOCK", "/dav/Files/lock.txt", lock, "Timeout", "Second-600", "Depth", "0")
	if s != 201 || !regexp.MustCompile("<D:locktoken>").MatchString(b) || e.file("/files/lock.txt") != "" {
		t.Error(s, b)
	}
	token := h.Get("Lock-Token")
	c.status(423, "PUT", "/dav/Files/lock.txt", []byte("other"))
	c.status(423, "DELETE", "/dav/Files/lock.txt", nil)
	if s, _, _ := c.with("PUT", "/dav/Files/lock.txt", []byte("mine"), "If", "("+token+")"); s != 201 || e.file("/files/lock.txt") != "mine" {
		t.Error(s)
	}
	if len(e.trashed()) != 0 {
		t.Error("an empty file is in the trash")
	}
	if s, _, _ := c.with("UNLOCK", "/dav/Files/lock.txt", nil, "Lock-Token", token); s != 204 {
		t.Error(s)
	}
	c.status(201, "PUT", "/dav/Files/lock.txt", []byte("other"))
	if s, _, _ := c.with("LOCK", "/dav/Files/a.txt", lock); s != 200 || e.file("/files/a.txt") != "hello world" {
		t.Error("a lock changed the file", s)
	}
	_, _, h = c.do("OPTIONS", "/dav/Files/", nil)
	if h.Get("DAV") != "1, 2" {
		t.Error(h)
	}
	e.clean()
}

func BenchmarkDavList(b *testing.B) {
	d := b.TempDir()
	os.MkdirAll(d+"/files", 0o755)
	for i := range 10000 {
		os.WriteFile(fmt.Sprintf("%s/files/File %d.txt", d, i), nil, 0o644)
	}
	s, err := New(b.Context(), &Config{Data: d + "/data", TrashDays: 30, WebDAV: true, Auth: AuthConfig{Mode: "none"}, Folders: []FolderConfig{{"Files", d + "/files", false}}}, nil)
	if err != nil {
		b.Fatal(err)
	}
	h := s.Handler()
	for b.Loop() {
		r, _ := http.NewRequest("PROPFIND", "/dav/Files/", strings.NewReader(""))
		r.Header.Set("Depth", "1")
		w := &sink{h: http.Header{}}
		h.ServeHTTP(w, r)
		if w.n < 1e6 {
			b.Fatal(w.n)
		}
	}
}

type sink struct {
	h http.Header
	n int
}

func (s *sink) Header() http.Header         { return s.h }
func (s *sink) WriteHeader(int)             {}
func (s *sink) Write(b []byte) (int, error) { s.n += len(b); return len(b), nil }

func TestDavLockNeedsWriteAccess(t *testing.T) {
	e := start(t, nil)
	e.owner()
	e.guest(map[string]string{"Files": "r"})
	lock := `<?xml version="1.0"?><D:lockinfo xmlns:D="DAV:"><D:lockscope><D:exclusive/></D:lockscope><D:locktype><D:write/></D:locktype><D:owner>%s</D:owner></D:lockinfo>`
	g, c := e.dav("guest", "guest password"), e.dav("me", "long password")
	for _, p := range []string{"/dav", "/dav/", "/dav/Files", "/dav/Files/a.txt"} {
		if s, _, _ := g.do("LOCK", p, []byte(fmt.Sprintf(lock, "x"))); s/100 == 2 {
			t.Error("a guest without write access locked", p)
		}
	}
	c.status(201, "PUT", "/dav/Files/a.txt", []byte("x"))
	if _, b, _ := c.with("LOCK", "/dav/Files/a.txt", []byte(fmt.Sprintf(lock, "x")), "Timeout", "Infinite"); !strings.Contains(b, "Second-3600") {
		t.Error("a lock without an end", b)
	}
	if s, _, _ := c.do("LOCK", "/dav/Files/sub/b.txt", []byte(fmt.Sprintf(lock, strings.Repeat("x", 2<<20)))); s/100 == 2 {
		t.Error("the server keeps a very large text")
	}
}

func TestDavAddressWithoutSlash(t *testing.T) {
	e := start(t, nil)
	e.owner()
	if _, b, _ := e.dav("me", "long password").with("PROPFIND", "/dav", nil, "Depth", "1"); !strings.Contains(b, "<D:href>/dav/Files/</D:href>") || strings.Contains(b, "Jan 0001") {
		t.Error("the list is empty", b)
	}
}

func TestDavRestart(t *testing.T) {
	e := start(t, nil)
	e.owner()
	d := &davRequest{s: e.s, u: e.s.db.Find("me"), path: "/Files/sub/big.bin"}
	f, err := d.create(d.path)
	if err != nil {
		t.Fatal(err)
	}
	f.Write([]byte("a part")) // The server stops here.
	if l, _ := filepath.Glob(e.d + "/files/sub/.koppu-dav-*"); len(l) != 1 {
		t.Fatal(l)
	}
	if _, err := New(t.Context(), e.s.cfg, nil); err != nil {
		t.Fatal(err)
	}
	e.clean()
	if l, _ := filepath.Glob(e.d + "/data/dav/*"); len(l) != 0 {
		t.Error(l)
	}
}
