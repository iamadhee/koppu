// Package video lets a browser play films that it cannot play directly. It reads the
// tracks of a file, puts the film in a format for browsers, and makes subtitles and
// preview pictures. ffmpeg does the work. Without ffmpeg, this package does nothing.
package video

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

var (
	ErrKind = errors.New("the server cannot read this video")
	ErrTool = errors.New("this server has no ffmpeg, so it cannot change videos")
	ErrBusy = errors.New("the server converts too many videos now; try again later")
	ErrOff  = errors.New("the owner of this server turned off the conversion of videos")
	ErrPart = errors.New("this part of the video does not exist")
)

// longest is the limit for the length of a film in seconds. A harmful file can tell any
// length, and the list of the parts needs memory for it.
const longest = 24 * 3600

// Info tells which tracks a file has. The index of a track is its place in the file.
type Info struct {
	Length   float64   `json:"length"` // seconds
	Format   string    `json:"format"` // mp4, webm, mkv or other
	Video    Track     `json:"video"`
	Audio    []Track   `json:"audio"`
	Subs     []Track   `json:"subs"` // only subtitles that are text
	Chapters []Chapter `json:"chapters"`

	start      float64 // the time of the first packet; some files do not start at 0
	fps        string
	interlaced bool
}

type Track struct {
	Index    int    `json:"i"`
	Codec    string `json:"codec"`           // the name in ffmpeg
	Type     string `json:"type,omitempty"`  // the name in a browser, such as avc1.640028
	Lang     string `json:"lang,omitempty"`  // such as tam
	Title    string `json:"title,omitempty"` // such as Director's comments
	Default  bool   `json:"default,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
	Width    int    `json:"w,omitempty"`
	Height   int    `json:"h,omitempty"`
	HDR      bool   `json:"hdr,omitempty"`
	Channels int    `json:"channels,omitempty"`
}

type Chapter struct {
	At    float64 `json:"at"`
	Title string  `json:"title"`
}

type Maker struct {
	dir             string
	ffmpeg, ffprobe string
	convert         bool // the owner permits the conversion of the picture
	tone            bool // ffmpeg can change HDR colors into normal colors

	mu      sync.Mutex
	known   map[string]*fact
	streams map[string]*stream
	work    map[string]*call
	frames  chan struct{}
	probes  chan struct{}
	reads   chan struct{}
	scans   chan struct{}
	jobs    int // the limit for conversions at the same time
	active  atomic.Int32
	alive   atomic.Int32 // all conversions, also the ones that wait for their player
	resting sync.Map     // *run → the time since it waits
	rest    time.Duration
}

// fact is what the server knows about one file.
type fact struct {
	info *Info
	keys []float64 // the times of the key frames; nil if not read yet
	none bool      // the server cannot find the key frames
	used time.Time
}

type call struct {
	done chan struct{}
	err  error
}

func New(dir string, convert bool) (*Maker, error) {
	// The parts of a stream are only for a running player.
	if err := os.RemoveAll(filepath.Join(dir, "parts")); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dir, "parts"), 0o700); err != nil {
		return nil, err
	}
	m := &Maker{dir: dir, convert: convert, known: map[string]*fact{}, streams: map[string]*stream{}, work: map[string]*call{},
		frames: make(chan struct{}, 2), reads: make(chan struct{}, 2), scans: make(chan struct{}, 2), probes: make(chan struct{}, 4), jobs: max(1, min(4, runtime.NumCPU()/4)), rest: 20 * time.Second}
	m.ffmpeg, _ = exec.LookPath("ffmpeg")
	m.ffprobe, _ = exec.LookPath("ffprobe")
	if m.Ready() {
		b, _ := exec.Command(m.ffmpeg, "-hide_banner", "-filters").Output()
		m.tone = strings.Contains(string(b), " zscale ") && strings.Contains(string(b), " tonemap ")
	}
	return m, nil
}

// Ready reports if this server has the tools for videos.
func (m *Maker) Ready() bool { return m.ffmpeg != "" && m.ffprobe != "" }

// Convert reports if this server can change the picture, and not only the container.
func (m *Maker) Convert() bool { return m.Ready() && m.convert }

// input has the options that stop a harmful file: the file is already open, so ffmpeg
// gets no path, and a playlist cannot point to other files.
func input(before ...string) []string {
	a := []string{"-v", "error", "-protocol_whitelist", "file", "-format_whitelist", "mov,mp4,matroska,webm,avi,mpeg,mpegts,asf,flv"}
	return append(append(a, before...), "-i", "/dev/fd/3")
}

func (m *Maker) command(ctx context.Context, f *os.File, name string, args ...string) *exec.Cmd {
	c := exec.CommandContext(ctx, name, args...)
	f.Seek(0, io.SeekStart) // On a Mac, the program continues at the position of this file.
	c.ExtraFiles = []*os.File{f}
	c.WaitDelay = 2 * time.Second
	return c
}

// Key names the content of a file. It stays the same if the file gets a new name.
func Key(f *os.File) (string, error) {
	var st unix.Stat_t
	if err := unix.Fstat(int(f.Fd()), &st); err != nil {
		return "", err
	}
	t := st.Mtim
	return fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%d %d %d %d %d", uint64(st.Dev), st.Ino, st.Size, t.Sec, t.Nsec)))[:32], nil
}

func (m *Maker) fact(key string) *fact {
	m.mu.Lock()
	defer m.mu.Unlock()
	if k := m.known[key]; k != nil {
		k.used = time.Now()
		return k
	}
	return nil
}

// Info reads the tracks of a file.
func (m *Maker) Info(ctx context.Context, f *os.File) (*Info, error) {
	if !m.Ready() {
		return nil, ErrTool
	}
	key, err := Key(f)
	if err != nil {
		return nil, err
	}
	if k := m.fact(key); k != nil {
		return k.info, nil
	}
	select {
	case m.probes <- struct{}{}:
		defer func() { <-m.probes }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	b, err := m.command(ctx, f, m.ffprobe, append(input(), "-of", "json", "-show_entries",
		"format=format_name,start_time,duration:stream=index,codec_type,codec_name,profile,level,width,height,pix_fmt,color_transfer,field_order,avg_frame_rate,channels,duration"+
			":stream_disposition=default,forced,attached_pic:stream_tags=language,title,DURATION:chapter=start_time:chapter_tags=title")...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrKind
	}
	i, err := read(b)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.known) >= 200 {
		old := ""
		for k, v := range m.known {
			if old == "" || v.used.Before(m.known[old].used) {
				old = k
			}
		}
		delete(m.known, old)
	}
	m.known[key] = &fact{info: i, used: time.Now()}
	return i, nil
}

type probe struct {
	Streams []struct {
		Index       int
		Type        string `json:"codec_type"`
		Codec       string `json:"codec_name"`
		Profile     string
		Level       int
		Width       int
		Height      int
		Pixels      string `json:"pix_fmt"`
		Transfer    string `json:"color_transfer"`
		Fields      string `json:"field_order"`
		Rate        string `json:"avg_frame_rate"`
		Channels    int
		Duration    string
		Disposition struct {
			Default, Forced int
			Picture         int `json:"attached_pic"`
		}
		Tags struct {
			Language, Title string
			Duration        string `json:"DURATION"`
		}
	}
	Chapters []struct {
		Start string `json:"start_time"`
		Tags  struct{ Title string }
	}
	Format struct {
		Name     string `json:"format_name"`
		Start    string `json:"start_time"`
		Duration string
	}
}

func read(b []byte) (*Info, error) {
	var p probe
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, ErrKind
	}
	i := &Info{Audio: []Track{}, Subs: []Track{}, Chapters: []Chapter{}, Video: Track{Index: -1}, start: number(p.Format.Start), Length: number(p.Format.Duration), Format: "other"}
	for _, n := range []struct{ has, name string }{{"matroska", "mkv"}, {"mp4", "mp4"}} {
		if strings.Contains(p.Format.Name, n.has) {
			i.Format = n.name
		}
	}
	for _, s := range p.Streams {
		t := Track{Index: s.Index, Codec: s.Codec, Lang: s.Tags.Language, Title: s.Tags.Title, Default: s.Disposition.Default == 1, Forced: s.Disposition.Forced == 1}
		if t.Lang == "und" {
			t.Lang = ""
		}
		switch s.Type {
		case "video":
			if i.Video.Index >= 0 || s.Disposition.Picture == 1 || s.Width < 1 || s.Height < 1 {
				continue
			}
			t.Width, t.Height = s.Width, s.Height
			t.HDR = s.Transfer == "smpte2084" || s.Transfer == "arib-std-b67"
			t.Type = videoType(s.Codec, s.Profile, s.Level, s.Pixels)
			i.Video = t
			i.fps, i.interlaced = s.Rate, s.Fields != "" && s.Fields != "progressive" && s.Fields != "unknown"
			// The sound can be longer than the picture. The parts follow the picture.
			if d := max(number(s.Duration), clock(s.Tags.Duration)); d > 0 && (i.Length == 0 || d < i.Length) {
				i.Length = d
			}
		case "audio":
			t.Channels, t.Type = s.Channels, audioType(s.Codec, s.Profile)
			i.Audio = append(i.Audio, t)
		case "subtitle":
			switch s.Codec {
			case "subrip", "ass", "ssa", "webvtt", "mov_text", "text":
				i.Subs = append(i.Subs, t)
			}
		}
	}
	if i.Format == "mkv" {
		i.Length -= i.start // An MKV file has the time of its end, and not its length.
	}
	if i.Video.Index < 0 || i.Length <= 0 || i.Length > longest {
		return nil, ErrKind
	}
	for _, c := range p.Chapters {
		i.Chapters = append(i.Chapters, Chapter{max(0, number(c.Start)-i.start), c.Tags.Title})
	}
	return i, nil
}

func number(s string) float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != f || f > 1e7 || f < -1e7 {
		return 0
	}
	return f
}

// clock reads a time such as 02:38:15.147000000.
func clock(s string) float64 {
	p := strings.Split(s, ":")
	if len(p) != 3 {
		return 0
	}
	return number(p[0])*3600 + number(p[1])*60 + number(p[2])
}

// videoType gives the name that a browser needs to tell if it can play the picture.
func videoType(codec, profile string, level int, pixels string) string {
	bits := "08"
	if strings.Contains(pixels, "10") {
		bits = "10"
	}
	switch codec {
	case "h264":
		p := map[string]string{"Constrained Baseline": "42E0", "Baseline": "4200", "Main": "4D40", "High": "6400", "High 10": "6E00", "High 4:2:2": "7A00", "High 4:4:4 Predictive": "F400"}[profile]
		if p == "" {
			p = "6400"
		}
		return fmt.Sprintf("avc1.%s%02X", p, max(10, min(62, level)))
	case "hevc":
		p := "4.10"
		switch profile {
		case "Main":
			p = "1.6"
		case "Main 10":
			p = "2.4"
		}
		return fmt.Sprintf("hvc1.%s.L%d.B0", p, max(30, min(186, level)))
	case "av1":
		p := map[string]string{"High": "1", "Professional": "2"}[profile]
		if p == "" {
			p = "0"
		}
		return fmt.Sprintf("av01.%s.%02dM.%s", p, max(0, min(23, level)), bits)
	case "vp9":
		p := strings.TrimPrefix(profile, "Profile ")
		if len(p) != 1 {
			p = "0"
		}
		return "vp09.0" + p + ".51." + bits
	case "vp8":
		return "vp8"
	}
	return ""
}

func audioType(codec, profile string) string {
	switch codec {
	case "aac":
		switch profile {
		case "HE-AAC":
			return "mp4a.40.5"
		case "HE-AACv2":
			return "mp4a.40.29"
		}
		return "mp4a.40.2"
	case "ac3":
		return "ac-3"
	case "eac3":
		return "ec-3"
	case "mp3", "opus", "flac", "vorbis":
		return codec
	}
	return ""
}
