package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/iamadhee/koppu/internal/store"
)

type env struct {
	t   *testing.T
	s   *Server
	url string
	d   string
}

func start(t *testing.T, change func(*Config)) *env {
	t.Helper()
	d := t.TempDir()
	for _, p := range []string{"files/sub", "photos", "data"} {
		os.MkdirAll(filepath.Join(d, p), 0o755)
	}
	os.WriteFile(d+"/secret.txt", []byte("secret"), 0o600)
	os.WriteFile(d+"/files/a.txt", []byte("hello world"), 0o644)
	os.WriteFile(d+"/files/sub/b.txt", []byte("bbb"), 0o644)
	os.WriteFile(d+"/files/page.html", []byte("<script>alert(1)</script>"), 0o644)
	os.WriteFile(d+"/photos/p.txt", []byte("photo"), 0o644)
	c := &Config{Listen: ":0", Data: d + "/data", TrashDays: 30, ShareLinks: true, WebDAV: true, Convert: true, Auth: AuthConfig{Mode: "password"},
		Folders: []FolderConfig{{"Files", d + "/files", false}, {"Photos", d + "/photos", false}, {"Read", d + "/photos", true}}}
	if change != nil {
		change(c)
	}
	if err := c.Check(); err != nil {
		t.Fatal(err)
	}
	s, err := New(t.Context(), c, fstest.MapFS{"index.html": {Data: []byte("APP")}, "assets/x.js": {Data: []byte("js")}, "assets/x.js.br": {Data: []byte("br")}})
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler())
	t.Cleanup(h.Close)
	for !s.ix.Ready() {
		time.Sleep(time.Millisecond)
	}
	return &env{t, s, h.URL, d}
}

type client struct {
	e      *env
	cookie string
	link   *http.Cookie
	header map[string]string
}

func (c *client) do(method, p string, body any) (int, string, http.Header) {
	c.e.t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case []byte:
		r = bytes.NewReader(b)
	default:
		j, _ := json.Marshal(b)
		r = bytes.NewReader(j)
	}
	q, err := http.NewRequest(method, c.e.url+p, r)
	if err != nil {
		c.e.t.Fatal(err)
	}
	if c.cookie != "" {
		q.AddCookie(&http.Cookie{Name: "koppu", Value: c.cookie})
	}
	if c.link != nil && strings.HasPrefix(p, c.link.Path) {
		q.AddCookie(c.link)
	}
	for k, v := range c.header {
		q.Header.Set(k, v)
	}
	a, err := http.DefaultTransport.RoundTrip(q)
	if err != nil {
		c.e.t.Fatal(err)
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	for _, k := range a.Cookies() {
		if k.Name == "koppu" {
			c.cookie = k.Value
		} else {
			c.link = k
		}
	}
	return a.StatusCode, string(b), a.Header
}

func (c *client) ok(method, p string, body any) string {
	c.e.t.Helper()
	s, b, _ := c.do(method, p, body)
	if s/100 != 2 {
		c.e.t.Fatalf("%s %s: %d %s", method, p, s, b)
	}
	return b
}

func (c *client) status(want int, method, p string, body any) {
	c.e.t.Helper()
	if s, b, _ := c.do(method, p, body); s != want {
		c.e.t.Errorf("%s %s: got %d, want %d: %.200s", method, p, s, want, b)
	}
}

func (e *env) owner() *client {
	e.t.Helper()
	c := &client{e: e}
	if e.s.db.Empty() {
		c.ok("POST", "/api/setup", map[string]string{"code": e.s.setup, "name": "me", "password": "long password"})
	} else {
		c.ok("POST", "/api/login", map[string]string{"name": "me", "password": "long password"})
	}
	return c
}

func (e *env) guest(grants map[string]string) *client {
	e.t.Helper()
	if err := e.s.db.Add("guest", "guest password", false, grants); err != nil {
		e.t.Fatal(err)
	}
	c := &client{e: e}
	c.ok("POST", "/api/login", map[string]string{"name": "guest", "password": "guest password"})
	return c
}

func TestEachRouteNeedsLogin(t *testing.T) {
	e := start(t, nil)
	c := &client{e: e}
	for _, r := range []string{"GET /api/list?p=/Files", "GET /api/search?q=a", "GET /raw/Files/a.txt", "GET /api/thumb?p=/Files/a.txt", "GET /api/zip?p=/Files", "GET /api/trash", "GET /api/events", "GET /api/jobs/x", "GET /api/links", "POST /api/links", "DELETE /api/links/x", "GET /dav/", "PROPFIND /dav/Files", "PUT /dav/Files/x", "DELETE /dav/Files/a.txt", "GET /dav/Files/a.txt",
		"POST /api/mkdir", "POST /api/rename", "POST /api/move", "POST /api/copy", "POST /api/trash", "POST /api/trash/restore", "POST /api/trash/purge", "POST /api/uploads", "POST /api/password", "POST /api/uploads/x", "PUT /api/uploads/x/0", "PUT /api/file", "DELETE /api/uploads/x", "DELETE /api/jobs/x",
		"GET /api/video?p=/Files/a.txt", "GET /api/video/list", "GET /api/video/part", "GET /api/video/subs", "GET /api/video/frame", "POST /api/video/stop", "POST /api/video/place"} {
		m, p, _ := strings.Cut(r, " ")
		c.status(401, m, p, nil)
	}
	c.status(401, "POST", "/api/setup", map[string]string{"code": "wrong", "name": "x", "password": "long password"})
	e.owner()
	c.status(409, "POST", "/api/setup", map[string]string{"code": e.s.setup, "name": "x", "password": "long password"})
	c.status(401, "POST", "/api/login", map[string]string{"name": "me", "password": "bad"})
}

func TestNoAccessOutsideTheFolders(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	os.Symlink("../secret.txt", e.d+"/files/link")
	for _, p := range []string{"/Files/../secret.txt", "/Files/..%2f..%2fsecret.txt", "/Files/%2e%2e/secret.txt", "/Files/link", "/etc/passwd", "/Files/sub/../../../secret.txt", "/Files//..//..//secret.txt"} {
		s, b, _ := c.do("GET", "/raw"+p, nil)
		if s == 200 || s == 500 || b == "secret" {
			t.Errorf("%s: %d %s", p, s, b)
		}
		u, _ := url.PathUnescape(p)
		s, b, _ = c.do("GET", "/api/list?p="+url.QueryEscape(u), nil)
		if s == 200 {
			t.Errorf("list %s: %s", p, b)
		}
		s, _, _ = c.do("GET", "/api/zip?p="+url.QueryEscape(u), nil)
		if s == 200 {
			t.Errorf("zip %s", p)
		}
	}
	c.status(400, "POST", "/api/rename", map[string]string{"path": "/Files/a.txt", "name": "../x"})
	c.status(400, "POST", "/api/mkdir", map[string]string{"path": "/Files/../x"})
	c.status(400, "GET", "/api/list?p=/Files/.koppu-trash", nil)
}

func TestAccessOfAGuest(t *testing.T) {
	e := start(t, nil)
	e.owner()
	c := e.guest(map[string]string{"Files": "r", "Photos": "rw"})
	c.ok("GET", "/api/list?p=/Files", nil)
	c.status(404, "GET", "/api/list?p=/Read", nil)
	c.status(404, "GET", "/raw/Read/p.txt", nil)
	ro := map[string]any{"paths": []string{"/Files/a.txt"}, "to": "/Photos"}
	c.status(403, "POST", "/api/move", ro)
	c.ok("POST", "/api/copy", ro)
	c.status(403, "POST", "/api/trash", ro)
	c.status(403, "POST", "/api/rename", map[string]string{"path": "/Files/a.txt", "name": "x"})
	c.status(403, "POST", "/api/mkdir", map[string]string{"path": "/Files/x"})
	c.status(403, "POST", "/api/uploads", map[string]any{"dir": "/Files", "name": "x", "size": 1})
	c.status(403, "POST", "/api/copy", map[string]any{"paths": []string{"/Photos/p.txt"}, "to": "/Files"})
	if b := c.ok("GET", "/api/me", nil); strings.Contains(b, "Read") {
		t.Error("the guest sees a folder without access")
	}
	if b := c.ok("GET", "/api/search?q=p.txt", nil); strings.Contains(b, "/Read/") {
		t.Error("the search shows a folder without access")
	}
	// The owner's upload and trash are not available to the guest.
	o := e.owner()
	var up struct{ ID string }
	json.Unmarshal([]byte(o.ok("POST", "/api/uploads", map[string]any{"dir": "/Files", "name": "x", "size": 5})), &up)
	c.status(404, "DELETE", "/api/uploads/"+up.ID, nil)
	var tr struct{ IDs []string }
	json.Unmarshal([]byte(o.ok("POST", "/api/trash", map[string]any{"paths": []string{"/Files/a.txt"}})), &tr)
	c.status(403, "POST", "/api/trash/purge", map[string]any{"ids": tr.IDs})
	// The configuration of a read-only folder is stronger than the rights of the owner.
	o.status(403, "POST", "/api/mkdir", map[string]string{"path": "/Read/x"})
}

func TestRequestFromAnotherSite(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	c.header = map[string]string{"Sec-Fetch-Site": "cross-site", "Origin": "https://bad.example"}
	c.status(403, "POST", "/api/trash", map[string]any{"paths": []string{"/Files/a.txt"}})
	if _, err := os.Stat(e.d + "/files/a.txt"); err != nil {
		t.Error("a different site removed a file")
	}
}

func TestRaw(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	s, b, h := c.do("GET", "/raw/Files/a.txt", nil)
	if s != 200 || b != "hello world" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Error(s, b)
	}
	c.header = map[string]string{"If-None-Match": h.Get("ETag")}
	c.status(304, "GET", "/raw/Files/a.txt", nil)
	c.header = map[string]string{"Range": "bytes=6-"}
	if s, b, _ := c.do("GET", "/raw/Files/a.txt", nil); s != 206 || b != "world" {
		t.Error(s, b)
	}
	// A file that changed must start again from the beginning.
	c.header["If-Range"] = `"old"`
	if s, b, _ := c.do("GET", "/raw/Files/a.txt", nil); s != 200 || b != "hello world" {
		t.Error(s, b)
	}
	c.header = nil
	if _, _, h := c.do("GET", "/raw/Files/page.html", nil); !strings.HasPrefix(h.Get("Content-Security-Policy"), "sandbox;") {
		t.Error("a web page can run its scripts")
	}
	os.WriteFile(e.d+"/files/கோப்பு \"x\".txt", []byte("t"), 0o644)
	if _, _, h := c.do("GET", "/raw/Files/"+url.PathEscape("கோப்பு \"x\".txt")+"?dl", nil); !strings.HasPrefix(h.Get("Content-Disposition"), "attachment; filename*=utf-8''") {
		t.Error(h.Get("Content-Disposition"))
	}
	c.status(400, "GET", "/raw/Files/sub", nil)
	c.status(400, "GET", "/api/list?p=/Files/a.txt", nil)
	c.status(404, "GET", "/raw/Files/none", nil)
}

func TestZip(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	os.Symlink("..", e.d+"/files/sub/loop")
	b := c.ok("GET", "/api/zip?p=/Files/sub&p=/Files/a.txt", nil)
	z, err := zip.NewReader(strings.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, f := range z.File {
		r, _ := f.Open()
		x, err := io.ReadAll(r)
		if err != nil {
			t.Error(err)
		}
		got[f.Name] = string(x)
	}
	if len(got) != 3 || got["sub/b.txt"] != "bbb" || got["a.txt"] != "hello world" {
		t.Error(got)
	}
	c.status(404, "GET", "/api/zip?p=/Files/none", nil)
}

func TestUploadOverHTTP(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	data := make([]byte, 5<<20+7)
	for i := range data {
		data[i] = byte(rand.Uint32())
	}
	var up struct {
		ID, Have string
		Part     int
	}
	q := map[string]any{"dir": "/Files/new/deep", "name": "big.bin", "size": len(data), "mtime": 1700000000000}
	json.Unmarshal([]byte(c.ok("POST", "/api/uploads", q)), &up)
	if up.Have != "000" {
		t.Fatal(up)
	}
	var wg sync.WaitGroup
	for n := range up.Have {
		wg.Go(func() {
			p := data[n*up.Part : min(len(data), (n+1)*up.Part)]
			x := &client{e: e, cookie: c.cookie, header: map[string]string{"X-Koppu-Hash": fmt.Sprintf("%016x", xxhash.Sum64(p))}}
			x.status(204, "PUT", fmt.Sprintf("/api/uploads/%s/%d", up.ID, n), p)
		})
	}
	wg.Wait()
	c.ok("POST", "/api/uploads/"+up.ID, nil)
	if got, _ := os.ReadFile(e.d + "/files/new/deep/big.bin"); !bytes.Equal(got, data) {
		t.Error("the file is different")
	}
	c.header = map[string]string{"X-Koppu-Hash": "0"}
	c.status(422, "PUT", "/api/file?dir=/Files&name=s.txt", []byte("abc"))
	c.header["X-Koppu-Hash"] = fmt.Sprintf("%x", xxhash.Sum64String("abc"))
	c.ok("PUT", "/api/file?dir=/Files&name=s.txt", []byte("abc"))
	for range 100 { // The search finds a new file after a short time.
		if strings.Contains(c.ok("GET", "/api/search?q=big.bin", nil), "/Files/new/deep/big.bin") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the search does not find the new file")
}

func TestChangesAndTrash(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	c.ok("POST", "/api/mkdir", map[string]string{"path": "/Files/n"})
	c.status(409, "POST", "/api/mkdir", map[string]string{"path": "/Files/n"})
	c.ok("POST", "/api/move", map[string]any{"paths": []string{"/Files/a.txt", "/Files/sub"}, "to": "/Files/n"})
	c.status(400, "POST", "/api/move", map[string]any{"paths": []string{"/Files/n"}, "to": "/Files/n/sub"})
	if b := c.ok("GET", "/api/list?p=/Files/n", nil); !strings.Contains(b, `["sub",1,3,`) || !strings.Contains(b, `["a.txt",0,11,`) {
		t.Error(b)
	}
	var tr struct{ IDs []string }
	json.Unmarshal([]byte(c.ok("POST", "/api/trash", map[string]any{"paths": []string{"/Files/n"}})), &tr)
	if b := c.ok("GET", "/api/trash", nil); !strings.Contains(b, `"size":14`) {
		t.Error("the trash shows a wrong size", b)
	}
	if b := c.ok("GET", "/api/search?q=a.txt", nil); strings.Contains(b, "/n/") {
		t.Error("the search finds a deleted file")
	}
	c.ok("POST", "/api/trash/restore", map[string]any{"ids": tr.IDs})
	if b, _ := os.ReadFile(e.d + "/files/n/sub/b.txt"); string(b) != "bbb" {
		t.Error("the restore did not work")
	}
	c.status(400, "POST", "/api/trash", map[string]any{"paths": []string{"/Files"}})
}

func TestEvents(t *testing.T) {
	e := start(t, nil)
	c := e.owner()
	q, _ := http.NewRequest("GET", e.url+"/api/events", nil)
	q.AddCookie(&http.Cookie{Name: "koppu", Value: c.cookie})
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b := make([]byte, 200)
	r.Body.Read(b)
	c.ok("POST", "/api/mkdir", map[string]string{"path": "/Files/live"})
	n, _ := r.Body.Read(b)
	if string(b[:n]) != "data: \"/Files\"\n\n" {
		t.Errorf("%q", b[:n])
	}
}

func TestProxyLogin(t *testing.T) {
	set := func(trusted string) func(*Config) {
		return func(c *Config) {
			c.Auth.Proxy = ProxyConfig{Header: "Tailscale-User-Login", Trusted: []string{trusted}, Users: map[string]string{"me@example.com": "me"}}
		}
	}
	for _, x := range []struct {
		trusted, login string
		want           int
	}{{"127.0.0.1", "me@example.com", 200}, {"127.0.0.1", "other@example.com", 401}, {"10.0.0.1", "me@example.com", 401}} {
		e := start(t, set(x.trusted))
		e.owner()
		c := &client{e: e, header: map[string]string{"Tailscale-User-Login": x.login}}
		c.status(x.want, "GET", "/api/list?p=/Files", nil)
	}
}

func TestNoLoginMode(t *testing.T) {
	e := start(t, func(c *Config) { c.Auth.Mode = "none" })
	(&client{e: e}).ok("GET", "/api/list?p=/Files", nil)
}

func TestConfigRefusesDataInFolder(t *testing.T) {
	c := &Config{Data: "/srv/files/data", TrashDays: 1, Auth: AuthConfig{Mode: "password"}, Folders: []FolderConfig{{"F", "/srv/files", false}}}
	if c.Check() == nil {
		t.Error("the password hashes are in a folder that users can open")
	}
}

func TestStatic(t *testing.T) {
	e := start(t, nil)
	c := &client{e: e}
	if b := c.ok("GET", "/Files/Movies", nil); b != "APP" {
		t.Error(b)
	}
	c.status(404, "GET", "/assets/none.js", nil)
	c.header = map[string]string{"Accept-Encoding": "gzip, br"}
	if _, b, h := c.do("GET", "/assets/x.js", nil); b != "br" || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Error(b, h)
	}
}

func TestNaturalOrder(t *testing.T) {
	l := []store.Entry{{Name: "b10"}, {Name: "B2"}, {Name: "a"}, {Name: "b02"}, {Name: "z", Dir: true}, {Name: "b1"}, {Name: "b"}}
	sortEntries(l)
	var got []string
	for _, e := range l {
		got = append(got, e.Name)
	}
	if !slices.Equal(got, []string{"z", "a", "b", "b1", "B2", "b02", "b10"}) {
		t.Error(got)
	}
}

func TestSlowBody(t *testing.T) {
	old := bodyTime
	bodyTime = 200 * time.Millisecond
	defer func() { bodyTime = old }()
	e := start(t, nil)
	r, w := io.Pipe()
	defer w.Close()
	go w.Write([]byte(`{"name":`))
	done := make(chan struct{})
	go func() {
		if a, err := http.Post(e.url+"/api/login", "application/json", r); err == nil {
			a.Body.Close()
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("the connection stays open")
	}
}
