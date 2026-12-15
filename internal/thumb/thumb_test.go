package thumb

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/iamadhee/koppu/internal/store"
)

func setup(t testing.TB) (*Maker, *store.Store, string) {
	d := t.TempDir()
	s, err := store.New([]store.Folder{{Name: "F", Path: d}})
	if err != nil {
		t.Fatal(err)
	}
	m, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return m, s, d
}

// photo makes a picture with a red left half. exif sets the orientation.
func photo(w, h, o int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{0, 0, 255, 255}
			if x < w/2 {
				c = color.RGBA{255, 0, 0, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, img, nil)
	if o == 0 {
		return b.Bytes()
	}
	exif := append([]byte("\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00"), byte(o), 0, 0, 0, 0, 0, 0)
	return append(append([]byte{0xff, 0xd8}, exif...), b.Bytes()[2:]...)
}

func TestPicture(t *testing.T) {
	m, s, d := setup(t)
	for _, c := range []struct {
		o, w, h int
		red     image.Point // a point that must be red
	}{{0, 480, 240, image.Pt(40, 120)}, {1, 480, 240, image.Pt(40, 120)}, {3, 480, 240, image.Pt(440, 120)}, {6, 240, 480, image.Pt(120, 40)}, {8, 240, 480, image.Pt(120, 440)}} {
		name := string(rune('a'+c.o)) + ".JPG"
		os.WriteFile(d+"/"+name, photo(1000, 500, c.o), 0o644)
		l, _ := s.Resolve("/F/" + name)
		p, err := m.Get(t.Context(), l, 480)
		if err != nil {
			t.Fatal(c.o, err)
		}
		f, _ := os.Open(p)
		img, err := jpeg.Decode(f)
		f.Close()
		if err != nil || img.Bounds().Dx() != c.w || img.Bounds().Dy() != c.h {
			t.Fatal(c.o, img.Bounds(), err)
		}
		if r, _, b, _ := img.At(c.red.X, c.red.Y).RGBA(); r < 50000 || b > 15000 {
			t.Errorf("orientation %d: the picture is turned incorrectly", c.o)
		}
	}
}

func TestBadFiles(t *testing.T) {
	m, s, d := setup(t)
	os.WriteFile(d+"/a.jpg", []byte("not a picture"), 0o644)
	os.WriteFile(d+"/b.txt", []byte("text"), 0o644)
	os.WriteFile(d+"/c.png", []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x01\x00\x00\x00\x01\x00\x00\x08\x02\x00\x00\x00"), 0o644)
	for _, n := range []string{"a.jpg", "b.txt", "c.png", "none.jpg"} {
		l, _ := s.Resolve("/F/" + n)
		if _, err := m.Get(t.Context(), l, 480); err == nil {
			t.Error("no error for", n)
		}
	}
	for _, b := range []string{"\xff\xd8\xff\xe1\x00\x10Exif\x00\x00MM\x00", "\xff\xd8\xff", "\xff\xd8\xff\xe1\xff\xff"} {
		if orientation(strings.NewReader(b)) != 1 {
			t.Error("bad EXIF data")
		}
	}
}

func TestManyRequestsAndClean(t *testing.T) {
	m, s, d := setup(t)
	os.WriteFile(d+"/a.jpg", photo(800, 600, 0), 0o644)
	l, _ := s.Resolve("/F/a.jpg")
	var wg sync.WaitGroup
	for range 30 {
		wg.Go(func() {
			if p, err := m.Get(t.Context(), l, 480); err != nil {
				t.Error(err)
			} else if _, err := os.Stat(p); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	p, _ := m.Get(t.Context(), l, 480)
	m.Clean(time.Hour)
	if _, err := os.Stat(p); err != nil {
		t.Error("a new thumbnail was removed")
	}
	m.Clean(-time.Hour)
	if _, err := os.Stat(p); err == nil {
		t.Error("an old thumbnail was not removed")
	}
}

func TestVideo(t *testing.T) {
	m, s, d := setup(t)
	if !m.Video() {
		t.Skip("ffmpeg is not installed")
	}
	if err := exec.Command(m.ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=d=2:s=640x360", d+"/v.mkv").Run(); err != nil {
		t.Skip(err)
	}
	l, _ := s.Resolve("/F/v.mkv")
	if _, err := m.Get(t.Context(), l, 480); err != nil {
		t.Error(err)
	}
	// A playlist with the name of a video must not open a different file.
	os.WriteFile(d+"/bad.mp4", []byte("#EXTM3U\n#EXTINF:10,\nfile://"+d+"/v.mkv\n#EXT-X-ENDLIST\n"), 0o644)
	l, _ = s.Resolve("/F/bad.mp4")
	if _, err := m.Get(t.Context(), l, 480); err == nil {
		t.Error("ffmpeg opened a playlist")
	}
}

func BenchmarkPhoto12MP(b *testing.B) {
	m, s, d := setup(b)
	os.WriteFile(d+"/a.jpg", photo(4000, 3000, 0), 0o644)
	l, _ := s.Resolve("/F/a.jpg")
	for b.Loop() {
		f, _, _ := l.Open()
		m.picture(f, d+"/out.jpg", 480)
		f.Close()
	}
}
