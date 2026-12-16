package server

import (
	"archive/zip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/cespare/xxhash/v2"
	"github.com/iamadhee/koppu/internal/share"
	"golang.org/x/sys/unix"
)

func (c *client) share(body map[string]any) (id, base string) {
	c.e.t.Helper()
	var l struct{ ID string }
	b := c.ok("POST", "/api/links", body)
	json.Unmarshal([]byte(b), &l)
	if strings.Contains(b, "argon") {
		c.e.t.Error("the answer has the hash of the password")
	}
	return l.ID, "/api/s/" + l.ID
}

func (c *client) put(u, text string) (int, string) {
	c.e.t.Helper()
	c.header = map[string]string{"X-Koppu-Hash": fmt.Sprintf("%x", xxhash.Sum64String(text))}
	s, b, _ := c.do("PUT", u, []byte(text))
	c.header = nil
	return s, b
}

func TestLinkToAFolder(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	os.Symlink("../a.txt", e.d+"/files/sub/up")
	os.Symlink("../../secret.txt", e.d+"/files/sub/out")
	os.MkdirAll(e.d+"/files/sub/deep", 0o755)
	os.WriteFile(e.d+"/files/sub/deep/c.txt", []byte("ccc"), 0o644)
	_, b := o.share(map[string]any{"path": "/Files/sub", "access": "read", "days": 7})
	if m := v.ok("GET", b+"/me", nil); !strings.Contains(m, `"name":"sub"`) || strings.Contains(m, "Files") {
		t.Error("the visitor gets wrong information", m)
	}
	if l := v.ok("GET", b+"/list?p=/", nil); !strings.Contains(l, `["b.txt",0,3,`) || !strings.Contains(l, `["deep",1,`) || strings.Contains(l, `"up"`) || strings.Contains(l, `"out"`) || !strings.Contains(l, `"write":false`) {
		t.Error("the list is not correct", l)
	}
	if v.ok("GET", b+"/raw/b.txt", nil) != "bbb" || v.ok("GET", b+"/raw/deep/c.txt", nil) != "ccc" {
		t.Error("the files are not correct")
	}
	z := v.ok("GET", b+"/zip?p=/deep&p=/b.txt", nil)
	if r, err := zip.NewReader(strings.NewReader(z), int64(len(z))); err != nil || len(r.File) != 3 {
		t.Error("the ZIP is not correct", err)
	}
	for _, p := range []string{"/../a.txt", "/..%2fa.txt", "/%2e%2e/a.txt", "/up", "/out", "/deep/../../a.txt", "/a.txt", "/Files/a.txt", "/.koppu-trash"} {
		for _, u := range []string{"/raw" + p, "/list?p=" + p, "/zip?p=" + p, "/thumb?p=" + p} {
			if s, x, _ := v.do("GET", b+u, nil); s == 200 {
				t.Errorf("%s is open: %.80s", u, x)
			}
		}
	}
	// A link opens no other route, and the visitor cannot change the files.
	v.status(401, "GET", "/api/list?p=/Files", nil)
	v.status(401, "GET", "/raw/Files/a.txt", nil)
	if s, _ := v.put(b+"/file?dir=/&name=x.txt", "x"); s != 403 {
		t.Error("upload with a link to read", s)
	}
	v.status(403, "POST", b+"/uploads", map[string]any{"dir": "/", "name": "x", "size": 1})
	v.status(404, "GET", "/api/s/wrong/list?p=/", nil)
	v.status(404, "GET", "/api/s/wrong/me", nil)
}

func TestLinkToAFile(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	_, b := o.share(map[string]any{"path": "/Files/sub/b.txt", "access": "read"})
	if l := v.ok("GET", b+"/list?p=/", nil); !strings.Contains(l, `"items":[["b.txt",0,3,`) {
		t.Error(l)
	}
	if v.ok("GET", b+"/raw/b.txt", nil) != "bbb" {
		t.Error("the file is not correct")
	}
	for _, p := range []string{"/raw/", "/raw/a.txt", "/raw/../a.txt", "/raw/b.txt/../../a.txt", "/list?p=/b.txt", "/list?p=/..", "/zip?p=/", "/zip?p=/../a.txt"} {
		if s, x, _ := v.do("GET", b+p, nil); s == 200 {
			t.Errorf("%s is open: %.80s", p, x)
		}
	}
	o.status(400, "POST", "/api/links", map[string]any{"path": "/Files/a.txt", "access": "both"})
	o.status(404, "POST", "/api/links", map[string]any{"path": "/Files/none", "access": "read"})
	o.status(400, "POST", "/api/links", map[string]any{"path": "/Files/a.txt", "access": "all"})
	o.status(403, "POST", "/api/links", map[string]any{"path": "/Read", "access": "both"})
}

func TestLinkWithPassword(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	o.status(400, "POST", "/api/links", map[string]any{"path": "/Files/sub", "access": "read", "password": "short"})
	_, b := o.share(map[string]any{"path": "/Files/sub", "access": "both", "password": "open sesame"})
	_, other := o.share(map[string]any{"path": "/Files/sub", "access": "read", "password": "different one"})
	if m := v.ok("GET", b+"/me", nil); strings.Contains(m, "sub") {
		t.Error("the name is visible without the password", m)
	}
	closed := func(v *client, b string) {
		t.Helper()
		v.status(401, "GET", b+"/list?p=/", nil)
		v.status(401, "GET", b+"/raw/b.txt", nil)
		v.status(401, "GET", b+"/zip?p=/", nil)
		v.status(401, "POST", b+"/uploads", map[string]any{"dir": "/", "name": "x", "size": 1})
	}
	closed(v, b)
	v.status(401, "POST", b+"/login", map[string]string{"password": "wrong word"})
	closed(v, b)
	v.ok("POST", b+"/login", map[string]string{"password": "open sesame"})
	if v.ok("GET", b+"/raw/b.txt", nil) != "bbb" {
		t.Error("the file is not correct")
	}
	// The cookie of one link does not open a different link.
	v.link.Path = "/"
	closed(v, other)
	x := &client{e: e}
	for range 8 {
		x.status(401, "POST", other+"/login", map[string]string{"password": "guess guess"})
	}
	x.status(429, "POST", other+"/login", map[string]string{"password": "different one"})
}

func TestUploadWithALink(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	_, both := o.share(map[string]any{"path": "/Files/sub", "access": "both"})
	_, add := o.share(map[string]any{"path": "/Files/sub", "access": "add"})
	if s, b := v.put(both+"/file?dir=/new/deep&name=x.txt", "xyz"); s != 200 || !strings.Contains(b, `"path":"/new/deep/x.txt"`) {
		t.Error("the upload did not work, or the answer shows the path on the server", s, b)
	}
	if b, _ := os.ReadFile(e.d + "/files/sub/new/deep/x.txt"); string(b) != "xyz" {
		t.Error("the file is not correct")
	}
	// An upload never replaces a file.
	if s, b := v.put(add+"/file?dir=/&name=b.txt", "other"); s != 200 || !strings.Contains(b, "b (2).txt") {
		t.Error(s, b)
	}
	if b, _ := os.ReadFile(e.d + "/files/sub/b.txt"); string(b) != "bbb" {
		t.Error("the visitor changed a file")
	}
	os.Symlink("..", e.d+"/files/sub/loop")
	for _, d := range []string{"/..", "/../photos", "/loop", "/loop/x", "/.koppu-trash"} {
		if s, b := v.put(both+"/file?dir="+d+"&name=bad.txt", "x"); s == 200 {
			t.Error("upload to", d, b)
		}
		if s, _, _ := v.do("POST", both+"/uploads", map[string]any{"dir": d, "name": "bad.txt", "size": 5}); s == 200 {
			t.Error("large upload to", d)
		}
	}
	// With "only add files", the visitor does not see the files.
	if l := v.ok("GET", add+"/list?p=/", nil); !strings.Contains(l, `{"write":true`) || strings.Contains(l, "b.txt") {
		t.Error(l)
	}
	for _, u := range []string{"/list?p=/new", "/raw/b.txt", "/zip?p=/", "/thumb?p=/b.txt"} {
		v.status(404, "GET", add+u, nil)
	}
	// The parts of a large upload belong to one link.
	var up struct{ ID string }
	json.Unmarshal([]byte(v.ok("POST", both+"/uploads", map[string]any{"dir": "/big", "name": "l.bin", "size": 3})), &up)
	v.header = map[string]string{"X-Koppu-Hash": fmt.Sprintf("%x", xxhash.Sum64String("123"))}
	v.status(404, "PUT", add+"/uploads/"+up.ID+"/0", []byte("123"))
	v.status(204, "PUT", both+"/uploads/"+up.ID+"/0", []byte("123"))
	v.header = nil
	v.status(404, "DELETE", add+"/uploads/"+up.ID, nil)
	o.status(404, "POST", "/api/uploads/"+up.ID, nil)
	if b := v.ok("POST", both+"/uploads/"+up.ID, nil); !strings.Contains(b, `"path":"/big/l.bin"`) {
		t.Error(b)
	}
	if b, _ := os.ReadFile(e.d + "/files/sub/big/l.bin"); string(b) != "123" {
		t.Error("the large upload is not correct")
	}
}

func TestLinkEnds(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	g := e.guest(map[string]string{"Files": "rw"})
	id, mine := o.share(map[string]any{"path": "/Files/sub", "access": "read"})
	gid, his := g.share(map[string]any{"path": "/Files/sub", "access": "both"})
	g.status(404, "POST", "/api/links", map[string]any{"path": "/Photos", "access": "read"})
	// A user sees and stops only the own links. The owner sees all.
	if l := g.ok("GET", "/api/links", nil); strings.Contains(l, id) || !strings.Contains(l, gid) {
		t.Error(l)
	}
	if l := o.ok("GET", "/api/links", nil); !strings.Contains(l, id) || !strings.Contains(l, gid) {
		t.Error(l)
	}
	g.status(404, "DELETE", "/api/links/"+id, nil)
	// The link has the access of its user, also later.
	v.ok("GET", his+"/raw/b.txt", nil)
	e.s.db.SetGrants("guest", map[string]string{"Files": "r"})
	v.status(404, "GET", his+"/raw/b.txt", nil)
	e.s.db.SetGrants("guest", map[string]string{"Files": "rw"})
	v.ok("GET", his+"/raw/b.txt", nil)
	e.s.db.Remove("guest")
	v.status(404, "GET", his+"/raw/b.txt", nil)
	// The link follows its item.
	o.ok("POST", "/api/rename", map[string]string{"path": "/Files/sub", "name": "new"})
	if v.ok("GET", mine+"/raw/b.txt", nil) != "bbb" {
		t.Error("the link does not follow a new name")
	}
	o.ok("POST", "/api/move", map[string]any{"paths": []string{"/Files/new"}, "to": "/Photos"})
	v.ok("GET", mine+"/raw/b.txt", nil)
	var tr struct{ IDs []string }
	json.Unmarshal([]byte(o.ok("POST", "/api/trash", map[string]any{"paths": []string{"/Photos/new"}})), &tr)
	v.status(404, "GET", mine+"/me", nil)
	if l := o.ok("GET", "/api/links", nil); !strings.Contains(l, `"gone":true`) {
		t.Error(l)
	}
	o.ok("POST", "/api/trash/restore", map[string]any{"ids": tr.IDs})
	v.ok("GET", mine+"/me", nil)
	// The links are still there after a restart.
	db, err := share.Open(e.d + "/data")
	if l, _ := db.Get(id); err != nil || l.Path != "/Photos/new" {
		t.Error(l, err)
	}
	o.ok("DELETE", "/api/links/"+id, nil)
	v.status(404, "GET", mine+"/me", nil)
	old, _ := e.s.links.Add(share.Link{Path: "/Files/a.txt", By: "me", Access: share.Read, Ends: time.Now().Unix() - 1})
	v.status(404, "GET", "/api/s/"+old.ID+"/raw/a.txt", nil)
}

func TestLinksOff(t *testing.T) {
	e := start(t, func(c *Config) { c.ShareLinks, c.WebDAV = false, false })
	o := e.owner()
	o.status(404, "POST", "/api/links", map[string]any{"path": "/Files/sub", "access": "read"})
	o.status(404, "GET", "/api/s/x/me", nil)
	if s, b, _ := o.do("GET", "/dav/Files/a.txt", nil); s == 200 && b != "APP" {
		t.Error("WebDAV is on", b)
	}
	o.status(405, "PROPFIND", "/dav/", nil)
}

func TestFolderNamesOfTheServer(t *testing.T) {
	c := &Config{Data: "/srv/data", TrashDays: 1, Auth: AuthConfig{Mode: "password"}, Folders: []FolderConfig{{"dav", "/srv/files", false}}}
	if c.Check() == nil {
		t.Error("the address of this folder is the address of WebDAV")
	}
}

func TestVisitorCannotFillTheDiskWithoutData(t *testing.T) {
	e := start(t, nil)
	o, v := e.owner(), &client{e: e}
	_, b := o.share(map[string]any{"path": "/Files/sub", "access": "add"})
	_, free := disk(e.d)
	big := func(i int, size uint64) int {
		s, _, _ := v.do("POST", b+"/uploads", map[string]any{"dir": "/", "name": fmt.Sprint(i, ".bin"), "size": size})
		return s
	}
	if s := big(0, free*2); s != 507 {
		t.Error("the file is larger than the disk", s)
	}
	if s := big(1, 100<<20); s != 200 {
		t.Fatal(s)
	}
	l, _ := filepath.Glob(e.d + "/files/sub/.koppu-upload-*")
	if len(l) != 1 {
		t.Fatal(l)
	}
	var st unix.Stat_t
	if unix.Stat(l[0], &st); st.Blocks*512 > 1<<20 {
		t.Error("the visitor uses the disk without data:", st.Blocks*512)
	}
	last := 0
	for i := range 250 {
		last = big(i+2, 5)
	}
	if last != 429 {
		t.Error("no limit for open uploads", last)
	}
}
