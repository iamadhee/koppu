package server

import (
	"encoding/json"
	"math"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// film puts a video of 12 seconds in a folder.
func (e *env) film(p string) {
	e.t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		e.t.Skip("this computer has no ffmpeg")
	}
	b, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=160x90:r=10:d=12", "-f", "lavfi", "-i", "sine=d=12", "-c:v", "libx264", "-g", "20", "-c:a", "ac3", e.d+p).CombinedOutput()
	if err != nil {
		e.t.Fatalf("%v: %s", err, b)
	}
}

func TestVideo(t *testing.T) {
	e := start(t, nil)
	e.film("/files/sub/a film.mkv")
	c := e.owner()
	p := "p=" + url.QueryEscape("/Files/sub/a film.mkv")
	var i struct {
		Length, At float64
		Format     string
		Convert    bool
		Audio      []struct{ I int }
	}
	json.Unmarshal([]byte(c.ok("GET", "/api/video?"+p, nil)), &i)
	if math.Abs(i.Length-12) > 0.1 || i.Format != "mkv" || !i.Convert || len(i.Audio) != 1 || i.At != 0 {
		t.Errorf("wrong information: %+v", i)
	}
	for _, o := range []string{"&a=1", "&a=1&h=144"} {
		l := c.ok("GET", "/api/video/list?id=x&t=0&"+p+o, nil)
		n := 0
		for line := range strings.SplitSeq(l, "\n") {
			if !strings.HasPrefix(line, "#") && line != "" {
				if b := c.ok("GET", "/api/video/"+line, nil); len(b) < 1000 || b[4:8] != "moof" {
					t.Errorf("%s has no film", line)
				}
				n++
			}
		}
		if n < 2 {
			t.Errorf("wrong list: %s", l)
		}
	}
	if b := c.ok("GET", "/api/video/part?id=x&n=-1&a=1&t=7&"+p, nil); b[4:8] != "ftyp" {
		t.Error("the start data is not correct")
	}
	c.ok("POST", "/api/video/stop?id=x", nil)
	if l, _ := os.ReadDir(e.d + "/data/video/parts"); len(l) != 0 {
		t.Error("the stream continues after its end")
	}
	if b := c.ok("GET", "/api/video/frame?t=5&"+p, nil); !strings.HasPrefix(b, "\xff\xd8") {
		t.Error("the preview is not a picture")
	}
	c.status(415, "GET", "/api/video?p=/Files/a.txt", nil)
	c.status(400, "GET", "/api/video?p=/Files/sub", nil)
	c.status(404, "GET", "/api/video?p=/Files/none.mkv", nil)
	c.status(404, "GET", "/api/video/subs?i=0&"+p, nil)
	c.status(404, "GET", "/api/video/part?id=x&n=99&a=1&"+p, nil)
	c.status(400, "GET", "/api/video/part?n=0&a=1&"+p, nil)
	c.status(404, "GET", "/api/video/list?id=x&a=7&"+p, nil)
	// A long address must not make a long list, because each row has the address.
	long := strings.Repeat("z", 20000)
	if l := c.ok("GET", "/api/video/list?a=1&h=144&id="+long+"&x="+long+"&"+p, nil); len(l) > 5000 {
		t.Errorf("the list has %d bytes", len(l))
	}
}

// No route for videos gives a file to a person without access to it.
func TestVideoAccess(t *testing.T) {
	e := start(t, nil)
	e.film("/files/a.mkv")
	e.film("/photos/b.mkv")
	os.Symlink("../a.mkv", e.d+"/files/sub/up.mkv")
	o := e.owner()
	g := e.guest(map[string]string{"Files": "r"})
	_, link := o.share(map[string]any{"path": "/Files/sub", "access": "read"})
	_, add := o.share(map[string]any{"path": "/Files/sub", "access": "add"})
	_, one := o.share(map[string]any{"path": "/Files/a.mkv", "access": "read"})
	_, lock := o.share(map[string]any{"path": "/Files/a.mkv", "access": "read", "password": "long password"})
	v := &client{e: e}
	for _, r := range []string{"?", "/list?id=x&a=1&", "/part?id=x&n=0&a=1&", "/subs?i=2&", "/frame?t=1&"} {
		v.status(401, "GET", "/api/video"+r+"p=/Files/a.mkv", nil)
		g.status(404, "GET", "/api/video"+r+"p=/Photos/b.mkv", nil)
		for _, p := range []string{"/up.mkv", "/../a.mkv", "/a.mkv", "/Files/a.mkv"} {
			if s, _, _ := v.do("GET", link+"/video"+r+"p="+p, nil); s != 404 && s != 400 {
				t.Errorf("the link gives %d for %s%s", s, r, p)
			}
		}
		v.status(404, "GET", add+"/video"+r+"p=/a.mkv", nil)
		v.status(401, "GET", lock+"/video"+r+"p=/a.mkv", nil)
		if s, _, _ := v.do("GET", one+"/video"+r+"p=/a.mkv", nil); s != 200 && r[1] != 's' {
			t.Errorf("the link to the film gives %d for %s", s, r)
		}
	}
	// One link cannot use all places of the server.
	for k := range 12 {
		s, _, _ := v.do("GET", one+"/video/part?n=0&a=1&p=/a.mkv&id="+string(rune('a'+k)), nil)
		if k >= 8 && s != 503 {
			t.Errorf("stream %d of one link gives %d", k, s)
		}
	}
	o.ok("GET", "/api/video/part?id=x&n=0&a=1&p=/Files/a.mkv", nil)
}

func TestVideoPlace(t *testing.T) {
	e := start(t, nil)
	e.film("/files/a.mkv")
	o, g := e.owner(), e.guest(map[string]string{"Files": "r"})
	at := func(c *client, p string) float64 {
		var i struct{ At float64 }
		json.Unmarshal([]byte(c.ok("GET", "/api/video?p="+p, nil)), &i)
		return i.At
	}
	set := func(c *client, p string, at float64) {
		c.ok("POST", "/api/video/place", map[string]any{"path": p, "at": at, "length": 6000})
	}
	set(o, "/Files/a.mkv", 1200.5)
	set(g, "/Files/a.mkv", 300)
	if at(o, "/Files/a.mkv") != 1200.5 || at(g, "/Files/a.mkv") != 300 {
		t.Error("each user must have their own place")
	}
	_, link := o.share(map[string]any{"path": "/Files/a.mkv", "access": "read"})
	if b := (&client{e: e}).ok("GET", link+"/video?p=/a.mkv", nil); !strings.Contains(b, `"at":0`) {
		t.Error("a visitor sees the place of the user", b)
	}
	o.ok("POST", "/api/rename", map[string]string{"path": "/Files/a.mkv", "name": "c.mkv"})
	if at(o, "/Files/c.mkv") != 1200.5 {
		t.Error("the place did not follow the new name")
	}
	e.s.Close()
	if b, _ := os.ReadFile(e.d + "/data/places.json"); !strings.Contains(string(b), "/Files/c.mkv") {
		t.Errorf("the places are not on the disk: %s", b)
	}
	set(o, "/Files/c.mkv", 5990) // the end of the film
	if at(o, "/Files/c.mkv") != 0 {
		t.Error("a film that ended must start again at the start")
	}
	g.status(404, "POST", "/api/video/place", map[string]any{"path": "/Photos/p.txt", "at": 100, "length": 6000})
	o.status(404, "POST", "/api/video/place", map[string]any{"path": "/Files/none.mkv", "at": 100, "length": 6000})
}

func TestConversionOff(t *testing.T) {
	e := start(t, func(c *Config) { c.Convert = false })
	e.film("/files/a.mkv")
	c := e.owner()
	if b := c.ok("GET", "/api/video?p=/Files/a.mkv", nil); !strings.Contains(b, `"convert":false`) {
		t.Error("the player cannot know that the conversion is off", b)
	}
	c.status(403, "GET", "/api/video/list?id=x&a=1&h=144&p=/Files/a.mkv", nil)
	c.ok("GET", "/api/video/part?id=x&a=1&n=0&p=/Files/a.mkv", nil)
}
