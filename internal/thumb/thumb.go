// Package thumb makes small pictures of photos and videos and keeps them on the disk.
package thumb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/iamadhee/koppu/internal/store"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

var ErrKind = errors.New("this file type has no thumbnail")

// maxPixels stops a small file that opens as a very large picture.
const maxPixels = 120_000_000

// largePixels is the size from which only one picture opens at a time, because
// it can use some hundred megabytes of memory.
const largePixels = 30_000_000

type Maker struct {
	dir    string
	ffmpeg string
	sem    chan struct{}
	large  chan struct{}
	mu     sync.Mutex
	wait   map[string]*call
}

type call struct {
	done chan struct{}
	err  error
}

func New(dir string) (*Maker, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	m := &Maker{dir: dir, sem: make(chan struct{}, max(1, runtime.NumCPU()/2)), large: make(chan struct{}, 1), wait: map[string]*call{}}
	m.ffmpeg, _ = exec.LookPath("ffmpeg")
	return m, nil
}

// Video reports if the server can make thumbnails of videos.
func (m *Maker) Video() bool { return m.ffmpeg != "" }

// Size changes the requested size into one of the sizes that the server keeps.
func Size(n int) int {
	if n > 480 {
		return 1600
	}
	return 480
}

func kind(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return "image"
	case ".mp4", ".mkv", ".mov", ".m4v", ".webm", ".avi", ".mpg", ".mpeg", ".ts", ".3gp", ".wmv", ".flv":
		return "video"
	}
	return ""
}

// Get returns the path of the thumbnail. It makes the thumbnail if necessary.
// Many requests for the same picture do the work only one time.
func (m *Maker) Get(ctx context.Context, l store.Loc, size int) (string, error) {
	k := kind(l.Base())
	if k == "" || k == "video" && m.ffmpeg == "" {
		return "", ErrKind
	}
	f, st, err := l.Open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	key := fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%s\x00%d\x00%d\x00%d", l.Virtual(), st.Size(), st.ModTime().UnixNano(), size)))[:32]
	out := filepath.Join(m.dir, key[:2], key[2:]+".jpg")
	if c, err := os.Stat(out); err == nil {
		if time.Since(c.ModTime()) > 24*time.Hour { // Clean uses the time of the last use.
			os.Chtimes(out, time.Time{}, time.Now())
		}
		return out, nil
	}
	m.mu.Lock()
	if c := m.wait[key]; c != nil {
		m.mu.Unlock()
		select {
		case <-c.done:
			return out, c.err
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	c := &call{done: make(chan struct{})}
	m.wait[key] = c
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.wait, key)
		m.mu.Unlock()
		close(c.done)
	}()
	m.sem <- struct{}{}
	defer func() { <-m.sem }()
	if k == "video" {
		c.err = m.video(f, out, size)
	} else {
		c.err = m.picture(f, out, size)
	}
	return out, c.err
}

func (m *Maker) picture(f io.ReadSeeker, out string, size int) error {
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return ErrKind
	}
	if cfg.Width*cfg.Height > maxPixels || cfg.Width < 1 || cfg.Height < 1 {
		return ErrKind
	}
	if cfg.Width*cfg.Height > largePixels {
		m.large <- struct{}{}
		defer func() { <-m.large }()
	}
	f.Seek(0, io.SeekStart)
	turn := orientation(f)
	f.Seek(0, io.SeekStart)
	src, _, err := image.Decode(f)
	if err != nil {
		return ErrKind
	}
	w, h := cfg.Width, cfg.Height
	if s := float64(size) / float64(max(w, h)); s < 1 {
		w, h = max(1, int(float64(w)*s)), max(1, int(float64(h)*s))
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(dst, dst.Bounds(), image.White, image.Point{}, draw.Src) // JPEG has no transparency.
	draw.BiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Over, nil)
	return save(out, rotate(dst, turn))
}

func save(out string, img image.Image) error {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 80}); err != nil {
		return err
	}
	return write(out, b.Bytes())
}

func write(out string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return err
	}
	tmp := out + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, out)
}

// video gets one frame with ffmpeg. The file is already open, so ffmpeg does not
// get a path. The format list stops playlist files that point to other files.
func (m *Maker) video(f *os.File, out string, size int) error {
	for _, at := range []string{"12", "0"} { // A short video has no frame at 12 seconds.
		ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		c := exec.CommandContext(ctx, m.ffmpeg, "-v", "error", "-nostdin", "-threads", "2",
			"-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,matroska,webm,avi,mpeg,mpegts,asf,flv",
			"-ss", at, "-i", "/dev/fd/3", "-frames:v", "1", "-an", "-sn",
			"-vf", fmt.Sprintf("scale=%d:%d:force_original_aspect_ratio=decrease", size, size), "-q:v", "4", "-f", "mjpeg", "pipe:1")
		c.ExtraFiles = []*os.File{f}
		b, err := c.Output()
		stop()
		if err == nil && len(b) > 0 {
			return write(out, b)
		}
	}
	return ErrKind
}

// Clean removes the thumbnails that nobody used for the given time.
func (m *Maker) Clean(limit time.Duration) {
	filepath.WalkDir(m.dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if st, err := d.Info(); err == nil && time.Since(st.ModTime()) > limit {
				os.Remove(p)
			}
		}
		return nil
	})
}

func rotate(src *image.RGBA, o int) image.Image {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch o {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dst.PixOffset(dx, dy):][:4], src.Pix[src.PixOffset(x, y):][:4])
		}
	}
	return dst
}

// orientation reads the EXIF orientation of a JPEG file. It returns 1 if there is none.
func orientation(r io.Reader) int {
	b, _ := io.ReadAll(io.LimitReader(r, 128<<10))
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return 1
	}
	for i := 2; i+4 <= len(b) && b[i] == 0xff; {
		n := int(binary.BigEndian.Uint16(b[i+2:]))
		if n < 2 || i+2+n > len(b) || b[i+1] == 0xda {
			return 1
		}
		seg := b[i+4 : i+2+n]
		if b[i+1] == 0xe1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			t := seg[6:]
			var bo binary.ByteOrder = binary.LittleEndian
			if t[0] == 'M' {
				bo = binary.BigEndian
			}
			p := int(bo.Uint32(t[4:]))
			if p < 8 || p+2 > len(t) {
				return 1
			}
			for k := range int(bo.Uint16(t[p:])) {
				e := p + 2 + k*12
				if e+12 > len(t) {
					return 1
				}
				if bo.Uint16(t[e:]) == 0x0112 {
					return int(bo.Uint16(t[e+8:]))
				}
			}
			return 1
		}
		i += 2 + n
	}
	return 1
}
