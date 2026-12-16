package video

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func tool(t testing.TB) *Maker {
	m, err := New(t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Ready() {
		t.Skip("this computer has no ffmpeg")
	}
	ctx, stop := context.WithCancel(t.Context())
	end := make(chan struct{})
	go func() { m.Run(ctx); close(end) }()
	t.Cleanup(func() { stop(); <-end })
	return m
}

var films sync.Map

// film makes a test film one time. Its key frames are 3.7 seconds apart.
func film(t testing.TB, name string, args ...string) *os.File {
	t.Helper()
	p := filepath.Join(os.TempDir(), fmt.Sprint("koppu-test-", os.Getpid(), "-", name))
	once, _ := films.LoadOrStore(name, sync.OnceValue(func() error {
		srt := p + ".srt"
		os.WriteFile(srt, []byte("1\n00:00:01,000 --> 00:00:04,000\nHello <i>there</i>\n\n2\n00:00:31,500 --> 00:00:34,000\nSecond line\n"), 0o600)
		defer os.Remove(srt)
		a := []string{"-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24000/1001:d=60", "-f", "lavfi", "-i", "sine=d=60:f=440", "-f", "lavfi", "-i", "sine=d=60:f=880", "-i", srt}
		if len(args) == 0 {
			args = strings.Fields("-map 0 -map 1 -map 2 -map 3 -c:v libx264 -preset ultrafast -bf 2 -force_key_frames expr:gte(t,n_forced*3.7) -g 500 -c:a:0 ac3 -c:a:1 aac -ac 2 -c:s srt -metadata:s:a:0 language=tam -metadata:s:a:1 language=eng -metadata:s:s:0 language=eng")
		}
		b, err := exec.Command("ffmpeg", append(append(a, args...), p)...).CombinedOutput()
		if err != nil {
			return fmt.Errorf("%w: %s", err, b)
		}
		return nil
	}))
	if err := once.(func() error)(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

func TestMain(m *testing.M) {
	n := m.Run()
	films.Range(func(k, _ any) bool {
		os.Remove(filepath.Join(os.TempDir(), fmt.Sprint("koppu-test-", os.Getpid(), "-", k)))
		return true
	})
	os.Exit(n)
}

const h264 = "-c:v libx264 -preset ultrafast -bf 2 -force_key_frames expr:gte(t,n_forced*3.7) -g 500 -c:a aac"

func TestInfo(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	i, err := m.Info(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	if i.Format != "mkv" || math.Abs(i.Length-60) > 0.2 || i.Video.Width != 320 || i.Video.Height != 180 || !strings.HasPrefix(i.Video.Type, "avc1.") {
		t.Errorf("wrong film: %+v", i)
	}
	if len(i.Audio) != 2 || i.Audio[0].Codec != "ac3" || i.Audio[0].Lang != "tam" || i.Audio[1].Type != "mp4a.40.2" || len(i.Subs) != 1 || i.Subs[0].Lang != "eng" {
		t.Errorf("wrong tracks: %+v %+v", i.Audio, i.Subs)
	}
	text := filepath.Join(t.TempDir(), "x.mkv")
	os.WriteFile(text, []byte("This is not a film."), 0o600)
	g, _ := os.Open(text)
	defer g.Close()
	if _, err := m.Info(t.Context(), g); !errors.Is(err, ErrKind) {
		t.Errorf("a text file gives %v", err)
	}
}

// A playlist that has the name of a film must not let ffmpeg open other files.
func TestHarmfulFile(t *testing.T) {
	m, d := tool(t), t.TempDir()
	os.WriteFile(d+"/secret.ts", []byte("secret"), 0o600)
	for n, s := range map[string]string{"a.mkv": "#EXTM3U\n#EXT-X-TARGETDURATION:10\n#EXTINF:10,\nfile://" + d + "/secret.ts\n#EXT-X-ENDLIST\n", "b.mkv": "ffconcat version 1.0\nfile " + d + "/secret.ts\n"} {
		os.WriteFile(d+"/"+n, []byte(s), 0o600)
		f, _ := os.Open(d + "/" + n)
		if _, err := m.Info(t.Context(), f); !errors.Is(err, ErrKind) {
			t.Errorf("%s gives %v", n, err)
		}
		f.Close()
	}
}

func TestTypes(t *testing.T) {
	for _, c := range [][6]string{
		{"h264", "High", "40", "yuv420p", "avc1.640028"}, {"h264", "Constrained Baseline", "31", "yuv420p", "avc1.42E01F"}, {"h264", "High 10", "51", "yuv420p10le", "avc1.6E0033"},
		{"hevc", "Main 10", "150", "yuv420p10le", "hvc1.2.4.L150.B0"}, {"hevc", "Main", "93", "yuv420p", "hvc1.1.6.L93.B0"},
		{"av1", "Main", "8", "yuv420p10le", "av01.0.08M.10"}, {"vp9", "Profile 2", "-99", "yuv420p10le", "vp09.02.51.10"}, {"mpeg4", "Simple Profile", "1", "yuv420p", ""},
	} {
		l, _ := strconv.Atoi(c[2])
		if got := videoType(c[0], c[1], l, c[3]); got != c[4] {
			t.Errorf("%v gives %q", c, got)
		}
	}
}

// The times from the lists in the file must be the same as the times that ffprobe finds in the film.
func TestKeyframes(t *testing.T) {
	m := tool(t)
	for _, c := range []struct{ name, args string }{
		{"a.mkv", ""},
		{"b.mp4", h264},
		{"front.mp4", h264 + " -movflags +faststart"},
		{"noedit.mp4", h264 + " -use_editlist 0"},
		{"late.mp4", h264 + " -output_ts_offset 2.5"},
		{"sound-first.mkv", "-map 1 -map 0 " + h264},
		{"c.webm", "-map 0 -c:v libvpx-vp9 -deadline realtime -cpu-used 8 -g 100"},
	} {
		f := film(t, c.name, strings.Fields(c.args)...)
		i, err := m.Info(t.Context(), f)
		if err != nil {
			t.Fatal(c.name, err)
		}
		st, _ := f.Stat()
		var got []float64
		if i.Format == "mp4" {
			got = mp4Keys(f, st.Size(), i.Video.Index)
		} else {
			got = mkvKeys(f, st.Size(), i.Video.Index)
		}
		want, err := m.scan(t.Context(), f, i)
		if err != nil || len(want) < 5 || len(got) != len(want) {
			t.Errorf("%s: %d key frames, not %d: %v", c.name, len(got), len(want), err)
			continue
		}
		for n := range got {
			if math.Abs(got[n]-i.start-want[n]) > 0.002 {
				t.Errorf("%s: key frame %d is at %.3f, not %.3f", c.name, n, got[n]-i.start, want[n])
				break
			}
		}
	}
}

// again opens the file one more time, as the server does for each request. On a Mac,
// two programs that get the same open file also share its position.
func again(f *os.File) *os.File {
	g, err := os.Open(f.Name())
	if err != nil {
		panic(err)
	}
	return g
}

// part reads one part of a film.
func part(t testing.TB, m *Maker, id string, f *os.File, o Options, n int) []byte {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	f = again(f)
	defer f.Close()
	p, err := m.Part(ctx, "", id, f, o, n, 0)
	if err != nil {
		t.Fatalf("part %d: %v", n, err)
	}
	defer p.Close()
	b, _ := io.ReadAll(p)
	return b
}

// packets gives the times of the pictures or the sounds in an MP4 stream.
func packets(t testing.TB, b []byte, track string) (at []float64) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "x.mp4")
	os.WriteFile(p, b, 0o600)
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", track, "-show_entries", "packet=pts_time", "-of", "csv=p=0", p).CombinedOutput()
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, l := range strings.Fields(string(out)) {
		at = append(at, number(strings.TrimSuffix(l, ",")))
	}
	return at
}

func length(t testing.TB, m *Maker, f *os.File, o Options) int {
	t.Helper()
	b, err := m.Playlist(t.Context(), f, o, 0, func(n int) string { return fmt.Sprint(n, ".m4s") })
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "#EXTINF")
}

// All parts together must have each picture one time, also if the player jumps.
func TestParts(t *testing.T) {
	m := tool(t)
	for _, c := range []struct {
		name, args string
		o          Options
	}{
		{"a.mkv", "", Options{Audio: 1}},
		{"a.mkv", "", Options{Audio: 2, AudioCopy: true}},
		{"a.mkv", "", Options{Audio: -1}},
		{"b.mp4", h264, Options{Audio: 1, AudioCopy: true}},
		{"late.mp4", h264 + " -output_ts_offset 2.5", Options{Audio: 1}},
		{"d.ts", h264, Options{Audio: 1, AudioCopy: true}},
		{"a.mkv", "", Options{Audio: 1, Height: 144}},
		{"d.ts", h264, Options{Audio: 1, Height: 144}},
	} {
		f := film(t, c.name, strings.Fields(c.args)...)
		n := length(t, m, f, c.o)
		if n < 7 {
			t.Fatalf("%s: only %d parts", c.name, n)
		}
		order := []int{}
		for k := range n {
			order = append(order, k)
		}
		for _, way := range []struct {
			name  string
			order []int
		}{{"in order", order}, {"with jumps", append(append([]int{}, order[n/2:]...), order[:n/2]...)}} {
			id := fmt.Sprint(c.name, c.o, way.name)
			all := make([][]byte, n)
			for _, k := range way.order {
				all[k] = part(t, m, id, f, c.o, k)
			}
			b := append(part(t, m, id, f, c.o, -1), bytes.Join(all, nil)...)
			at := packets(t, b, "v")
			if want := 1438; len(at) < want-3 || len(at) > want+4 { // 60 s of film
				t.Errorf("%s %+v %s: %d pictures, not %d", c.name, c.o, way.name, len(at), want)
			}
			if c.o.Audio >= 0 {
				last := 0.0
				for _, a := range packets(t, b, "a") {
					if a-last > 0.1 || a < last-0.5 {
						t.Errorf("%s %+v %s: the sound has a gap from %.3f to %.3f", c.name, c.o, way.name, last, a)
					}
					last = a
				}
				if last < 59 {
					t.Errorf("%s %+v %s: the sound ends at %.3f", c.name, c.o, way.name, last)
				}
			}
			m.Stop("", id)
		}
	}
	if l, _ := os.ReadDir(filepath.Join(m.dir, "parts")); len(l) != 0 {
		t.Errorf("%d streams stay on the disk", len(l))
	}
}

// The picture at a time must be the picture of the film at this time.
func TestPartHasItsTime(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	for _, o := range []Options{{Audio: 1}, {Audio: 1, Height: 144}} {
		i, _ := m.Info(t.Context(), f)
		key, _ := Key(f)
		starts, err := m.parts(t.Context(), f, key, i, o)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range []int{len(starts) - 2, 3, 1} {
			id := fmt.Sprint(o, n)
			tr := readTracks(box(part(t, m, id, f, o, -1), "moov"))
			at, _, ok := tr.fix(box(part(t, m, id, f, o, n), "moof"))
			if !ok || math.Abs(at-starts[n]) > 0.043 {
				t.Errorf("%+v: part %d starts at %.4f, not %.3f", o, n, at, starts[n])
			}
		}
	}
}

// A jump back to a part that is not on the disk now must work.
func TestOldPartsGo(t *testing.T) {
	m, f, o := tool(t), film(t, "a.mkv"), Options{Audio: 1}
	n := length(t, m, f, o)
	for k := range n {
		part(t, m, "p", f, o, k)
	}
	m.mu.Lock()
	s := m.streams["\x00p"]
	m.mu.Unlock()
	s.mu.Lock()
	if s.have[0] {
		t.Error("the first part is still on the disk")
	}
	s.mu.Unlock()
	for _, k := range []int{0, 1, n - 1, 2, 0} {
		part(t, m, "p", f, o, k)
	}
}

func TestWrongRequests(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	get := func(o Options, n int) error {
		p, err := m.Part(t.Context(), "", "w", f, o, n, 0)
		if err == nil {
			p.Close()
		}
		return err
	}
	for _, c := range []struct {
		o    Options
		n    int
		want error
	}{{Options{Audio: 1}, 999, ErrPart}, {Options{Audio: 1}, -2, ErrPart}, {Options{Audio: 0}, 0, ErrPart}, {Options{Audio: 3}, 0, ErrPart}, {Options{Audio: 1, Height: 9000}, 0, ErrPart}, {Options{Audio: 1, Height: -1}, 0, ErrPart}} {
		if err := get(c.o, c.n); !errors.Is(err, c.want) {
			t.Errorf("%+v part %d gives %v", c.o, c.n, err)
		}
	}
	m.convert = false
	if err := get(Options{Audio: 1, Height: 360}, 0); !errors.Is(err, ErrOff) {
		t.Errorf("a conversion that is off gives %v", err)
	}
	old := film(t, "old.avi", strings.Fields("-map 0 -c:v mpeg4")...)
	if _, err := m.Playlist(t.Context(), old, Options{Audio: -1}, 0, func(int) string { return "" }); !errors.Is(err, ErrKind) {
		t.Errorf("an old format without a conversion gives %v", err)
	}
}

// A paused player does not use the processor, so it does not stop other players.
func TestLimit(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	m.jobs = 1
	o := Options{Audio: 1, Height: 144}
	for k := range 4 {
		part(t, m, fmt.Sprint("p", k), f, o, 0)
	}
	m.drop(func(*stream) bool { return true })
	if v := m.active.Load(); v != 0 {
		t.Errorf("%d conversions are active after the end", v)
	}
}

func TestManyRequests(t *testing.T) {
	m, f, o := tool(t), film(t, "a.mkv"), Options{Audio: 1}
	var g sync.WaitGroup
	for k := range 40 {
		g.Go(func() {
			ctx, stop := context.WithTimeout(t.Context(), time.Duration(k*7%90)*time.Millisecond)
			defer stop()
			f := again(f)
			defer f.Close()
			if p, err := m.Part(ctx, "", fmt.Sprint(k%3), f, o, k%7, 0); err == nil {
				p.Close()
			}
			if k%9 == 0 {
				m.Stop("", fmt.Sprint(k%3))
			}
		})
	}
	g.Wait()
	part(t, m, "0", f, o, 2)
}

func TestSubs(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	p, err := m.Subs(t.Context(), f, 3)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if !strings.HasPrefix(string(b), "WEBVTT") || !strings.Contains(string(b), "00:31.500 --> 00:34.000\nSecond line") {
		t.Errorf("wrong subtitles: %s", b)
	}
	if _, err := m.Subs(t.Context(), f, 1); !errors.Is(err, ErrPart) {
		t.Errorf("a sound track gives %v", err)
	}
}

func TestFrame(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	a, err := m.Frame(t.Context(), f, 31)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(a); !bytes.HasPrefix(b, []byte{0xff, 0xd8}) {
		t.Error("this is not a JPEG picture")
	}
	if b, _ := m.Frame(t.Context(), f, 30.2); a != b {
		t.Error("near times must have the same picture")
	}
	for _, at := range []float64{-5, 59.99, 1e9, math.NaN(), math.Inf(1)} {
		if _, err := m.Frame(t.Context(), f, at); err != nil {
			t.Errorf("time %v gives %v", at, err)
		}
	}
	os.Chtimes(a, time.Time{}, time.Now().Add(-100*24*time.Hour))
	m.Clean(90 * 24 * time.Hour)
	if _, err := os.Stat(a); err == nil {
		t.Error("an old picture stays on the disk")
	}
}

func FuzzLists(f *testing.F) {
	for _, n := range []string{"a.mkv", "b.mp4"} {
		if _, err := exec.LookPath("ffmpeg"); err == nil {
			g := film(f, n, map[string][]string{"b.mp4": strings.Fields(h264)}[n]...)
			b, _ := io.ReadAll(g)
			f.Add(b[:min(len(b), 4000)])
			f.Add(b[max(0, len(b)-60000):])
		}
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		r := bytes.NewReader(b)
		mkvKeys(r, int64(len(b)), 0)
		mp4Keys(r, int64(len(b)), 0)
		mp4Keys(r, int64(len(b)), 1)
		readTracks(b)
		tracks{video: 1, unit: map[uint32]float64{1: 1000}}.fix(bytes.Clone(b))
	})
}

// A client that goes away must not break the request of the next client.
func TestFrameAfterACancel(t *testing.T) {
	m, f := tool(t), film(t, "a.mkv")
	var g sync.WaitGroup
	for k := range 12 {
		g.Go(func() {
			f := again(f)
			defer f.Close()
			ctx, stop := context.WithCancel(t.Context())
			if k%2 == 0 {
				time.AfterFunc(time.Duration(k*5)*time.Millisecond, stop)
			}
			defer stop()
			if _, err := m.Frame(ctx, f, 20); err != nil && k%2 == 1 {
				t.Errorf("request %d: %v", k, err)
			}
		})
	}
	g.Wait()
}
