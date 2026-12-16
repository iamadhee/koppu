package video

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Options tell what the server changes in a film.
type Options struct {
	Height    int  // the maximum height of the picture; 0 keeps the picture without a change
	Audio     int  // the index of the sound track; -1 for no sound
	AudioCopy bool // keep the sound without a change
}

const (
	copyPart    = 6.0  // seconds in one part, if the picture does not change
	convertPart = 2.0  // A short part lets the film start early.
	ahead       = 30.0 // the server makes this number of seconds before the player needs them
	behind      = 3    // the number of old parts that stay on the disk
	idle        = time.Minute
	maxPart     = 60.0 // A film with few key frames has very long parts. They need too much space.
)

// stream is the film of one player. The player asks for parts of some seconds. One
// ffmpeg process makes them in order. After a jump, a new process starts there.
type stream struct {
	key, dir string
	m        *Maker
	info     *Info
	opt      Options
	starts   []float64 // the start time of each part

	mu     sync.Mutex
	change chan struct{} // closed when something below changes
	have   map[int]bool
	head   bool // the first bytes of the film are there; all parts need them
	want   int  // the part that the player asked for last
	used   time.Time
	run    *run
	closed bool
}

type run struct {
	from, at int // the first part, and the part that it makes now
	first    int // the first part that the film really has here
	stop     context.CancelFunc
	end      chan struct{} // closed after the process ended
	over     bool
	err      error
}

// parts gives the start time of each part of a film.
func (m *Maker) parts(ctx context.Context, f *os.File, key string, i *Info, o Options) ([]float64, error) {
	if o.Height > 0 {
		n := max(1, int(math.Ceil((i.Length-1.5)/convertPart))) // A very short last part could have no picture.
		out := make([]float64, n)
		for k := range out {
			out[k] = float64(k) * convertPart
		}
		return out, nil
	}
	keys, err := m.keyframes(ctx, f, key, i)
	if err != nil {
		return nil, err
	}
	out := []float64{0}
	for _, t := range keys {
		if t-out[len(out)-1] >= copyPart && t < i.Length-0.5 {
			out = append(out, t)
		}
	}
	for n := range out {
		if end(out, n, i.Length)-out[n] > maxPart {
			return nil, ErrKind // The player can ask for a conversion.
		}
	}
	return out, nil
}

func (m *Maker) check(i *Info, o Options) error {
	if !m.Ready() {
		return ErrTool
	}
	if o.Height > 0 && !m.convert {
		return ErrOff
	}
	ok := o.Audio == -1
	for _, a := range i.Audio {
		ok = ok || a.Index == o.Audio
	}
	if !ok || o.Height < 0 || o.Height > 2160 || o.Height > 0 && o.Height < 144 {
		return ErrPart
	}
	if o.Height == 0 {
		switch i.Video.Codec {
		case "h264", "hevc", "av1", "vp9":
		default:
			return ErrKind
		}
	}
	return nil
}

// Playlist makes the list of all parts. The player knows the complete length
// immediately, also if no part exists. t is the time where the player starts. part gives
// the address of a part; -1 is the start data.
func (m *Maker) Playlist(ctx context.Context, f *os.File, o Options, t float64, part func(n int) string) ([]byte, error) {
	i, err := m.Info(ctx, f)
	if err != nil {
		return nil, err
	}
	if err := m.check(i, o); err != nil {
		return nil, err
	}
	key, err := Key(f)
	if err != nil {
		return nil, err
	}
	s, err := m.parts(ctx, f, key, i, o)
	if err != nil {
		return nil, err
	}
	most := 0.0
	for n := range s {
		most = max(most, end(s, n, i.Length)-s[n])
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-TARGETDURATION:%d\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n#EXT-X-MAP:URI=\"%s\"\n", int(math.Ceil(most)), part(-1))
	if t > 0 && t < i.Length {
		fmt.Fprintf(&b, "#EXT-X-START:TIME-OFFSET=%.3f,PRECISE=YES\n", t)
	}
	for n := range s {
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s\n", end(s, n, i.Length)-s[n], part(n))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.Bytes(), nil
}

func end(s []float64, n int, length float64) float64 {
	if n+1 < len(s) {
		return s[n+1]
	}
	return max(length, s[n]+0.1)
}

// Part gives one part of the film as an open file. Part -1 is the start data; t then
// tells where the player starts. who is the person, and id names the player.
func (m *Maker) Part(ctx context.Context, who, id string, f *os.File, o Options, n int, t float64) (*os.File, error) {
	i, err := m.Info(ctx, f)
	if err != nil {
		return nil, err
	}
	if err := m.check(i, o); err != nil {
		return nil, err
	}
	key, err := Key(f)
	if err != nil {
		return nil, err
	}
	s, err := m.stream(ctx, who+"\x00"+id, key, f, i, o)
	if err != nil {
		return nil, err
	}
	if n < -1 || n >= len(s.starts) {
		return nil, ErrPart
	}
	at := n
	if n < 0 {
		at = max(0, sort.Search(len(s.starts), func(k int) bool { return s.starts[k] > t })-1)
	}
	// Only the newest request tells where the player is. If two requests move the process
	// again and again, nobody gets a part.
	s.mu.Lock()
	if n >= 0 && s.want != n {
		s.want = n
		s.changed()
	} else if n < 0 && s.run == nil {
		s.want = at
	}
	s.mu.Unlock()
	begin := time.Now()
	for {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return nil, ErrBusy
		}
		s.used = time.Now()
		if n >= 0 && s.have[n] || n < 0 && s.head {
			out, err := os.Open(s.file(n))
			s.mu.Unlock()
			return out, err
		}
		r := s.run
		// A process that is near the part gets there soon. If not, start at the part.
		near := r != nil && !r.over && (n < 0 || s.near(r.at, at))
		if r != nil && r.err == nil && (n >= r.from && r.over && n > r.at || n == r.from && r.first > n || at == r.from && r.over && r.first < 0) {
			s.mu.Unlock() // The film has no picture here, or it ended before this part.
			return nil, ErrPart
		}
		if r != nil && r.over && r.err != nil && r.from == at {
			s.run = nil // The next request tries again.
			s.mu.Unlock()
			return nil, r.err
		}
		if !near {
			if n >= 0 && !s.near(n, s.want) && !s.near(s.want, n) {
				s.mu.Unlock() // The player is at a different place now.
				return nil, ErrBusy
			}
			if err := s.start(f, at); err == ErrBusy && time.Since(begin) < 15*time.Second {
				s.mu.Unlock() // Most conversions are far ahead of their player, so wait for a free place.
				var old chan struct{}
				if r != nil {
					old = r.end // The last process of this player has its place until it ends.
				}
				select {
				case <-old:
					continue
				case <-time.After(300 * time.Millisecond):
					continue
				case <-ctx.Done():
					return nil, ctx.Err()
				}
			} else if err != nil {
				s.mu.Unlock()
				return nil, err
			}
		}
		c := s.change
		s.mu.Unlock()
		select {
		case <-c:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// near tells if a process that is at part a gets to part b soon.
func (s *stream) near(a, b int) bool {
	return b == a || b == a+1 || b > a && s.starts[b]-s.starts[a] <= 12
}

// stream finds the stream of a player. If the player changed the film or the options, a new one starts.
func (m *Maker) stream(ctx context.Context, id, key string, f *os.File, i *Info, o Options) (*stream, error) {
	starts, err := m.parts(ctx, f, key, i, o)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.streams[id]; s != nil {
		if s.key == key && s.opt == o {
			return s, nil
		}
		delete(m.streams, id)
		go s.close()
	}
	mine := 0 // One person, or one share link, must not use all places.
	for k := range m.streams {
		if strings.HasPrefix(k, id[:strings.IndexByte(id, 0)+1]) {
			mine++
		}
	}
	if len(m.streams) >= 32 || mine >= 8 {
		return nil, ErrBusy
	}
	dir, err := os.MkdirTemp(filepath.Join(m.dir, "parts"), "")
	if err != nil {
		return nil, err
	}
	s := &stream{key: key, dir: dir, m: m, info: i, opt: o, starts: starts, change: make(chan struct{}), have: map[int]bool{}, used: time.Now()}
	m.streams[id] = s
	return s, nil
}

// Stop ends the stream of a player that closed.
func (m *Maker) Stop(who, id string) {
	m.mu.Lock()
	s := m.streams[who+"\x00"+id]
	delete(m.streams, who+"\x00"+id)
	m.mu.Unlock()
	if s != nil {
		s.close()
	}
}

// Run stops the streams that no player uses. A player that continues later gets a new one.
func (m *Maker) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			m.drop(func(*stream) bool { return true })
			return
		case <-time.After(10 * time.Second):
			m.drop(func(s *stream) bool { return time.Since(s.used) > idle })
		}
	}
}

func (m *Maker) drop(old func(*stream) bool) {
	var out []*stream
	m.mu.Lock()
	for id, s := range m.streams {
		s.mu.Lock()
		if old(s) {
			out = append(out, s)
			delete(m.streams, id)
		}
		s.mu.Unlock()
	}
	m.mu.Unlock()
	for _, s := range out {
		s.close()
	}
}

func (s *stream) close() {
	s.mu.Lock()
	s.closed = true
	r := s.run
	if r != nil {
		r.stop()
	}
	s.changed()
	s.mu.Unlock()
	if r != nil {
		<-r.end
	}
	os.RemoveAll(s.dir)
}

// changed wakes all that wait. The caller holds the lock.
func (s *stream) changed() {
	close(s.change)
	s.change = make(chan struct{})
}

func (s *stream) file(n int) string { return filepath.Join(s.dir, strconv.Itoa(n)+".m4s") }

// start starts a process at part n. The caller holds the lock.
func (s *stream) start(f *os.File, n int) error {
	if s.run != nil {
		s.run.stop()
		s.run = nil
	}
	if !s.work(1) {
		return ErrBusy
	}
	ctx, stop := context.WithCancel(context.Background())
	c := s.m.command(ctx, f, s.m.ffmpeg, s.args(n)...)
	var log bytes.Buffer
	c.Stderr = &limited{&log, 4000}
	out, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		stop()
		s.work(-1)
		return err
	}
	if s.opt.Height > 0 && s.m.alive.Add(1) > int32(s.m.jobs+1) {
		s.m.makeRoom()
	}
	unix.Setpriority(unix.PRIO_PROCESS, c.Process.Pid, 10) // The answers of the server are more important.
	r := &run{from: n, at: n, first: -1, stop: stop, end: make(chan struct{})}
	s.run = r
	go func() {
		defer close(r.end)
		defer stop()
		err := s.read(ctx, r, out)
		failed := err != nil && ctx.Err() == nil && !errors.Is(err, errRest)
		if err != nil {
			stop()
		}
		if e := c.Wait(); err == nil {
			err = e
		}
		s.work(-1)
		if s.opt.Height > 0 {
			s.m.alive.Add(-1)
		}
		ended := ctx.Err() != nil && !failed // The server does not need this process now.
		if err != nil && !ended {
			slog.Warn("ffmpeg could not play a video", "error", err, "ffmpeg", strings.TrimSpace(log.String()))
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			err = ErrKind
		}
		s.mu.Lock()
		r.over, r.err = true, err
		if ended && s.run == r {
			s.run = nil // The next request starts a new process at its part.
		}
		s.changed()
		s.mu.Unlock()
	}()
	return nil
}

// errRest ends a conversion that waits too long for its player.
var errRest = errors.New("the player does not need more of the film now")

// makeRoom ends the conversion that waits for the longest time. A conversion of a 4K film
// needs 1 GB of memory, also while it waits. Its player has film for some time, and then
// a new process starts.
func (m *Maker) makeRoom() {
	var old *run
	var since time.Time
	m.resting.Range(func(k, v any) bool {
		if t := v.(time.Time); old == nil || t.Before(since) {
			old, since = k.(*run), t
		}
		return true
	})
	if old != nil {
		old.stop()
	}
}

// work counts the processes that change a picture now. A process that waits for its
// player does not count. It reports false if there are too many.
func (s *stream) work(n int32) bool {
	if s.opt.Height == 0 {
		return true
	}
	if v := s.m.active.Add(n); n > 0 && v > int32(s.m.jobs) {
		s.m.active.Add(-n)
		return false
	}
	return true
}

type limited struct {
	w *bytes.Buffer
	n int
}

func (l *limited) Write(b []byte) (int, error) {
	if k := min(len(b), l.n-l.w.Len()); k > 0 {
		l.w.Write(b[:k])
	}
	return len(b), nil
}

// args makes the command line that writes the film from part n as one MP4 stream.
func (s *stream) args(n int) []string {
	i, o, at := s.info, s.opt, s.starts[n]
	sec := func(t float64) string { return strconv.FormatFloat(t, 'f', 6, 64) }
	var a []string
	// More threads need much more memory and save almost no time.
	threads := strconv.Itoa(min(6, runtime.NumCPU()))
	early, shift := 0.0, -i.start
	if i.Format == "other" {
		early = 10 // These files have no list of key frames, so a jump is not exact.
	}
	if o.Height == 0 {
		// ffmpeg finds the key frame before this time. The server drops the film before
		// part n, and thus the sound has no gap where two processes meet.
		a = input("-noaccurate_seek", "-ss", sec(max(0, at-0.01-early)), "-copyts")
	} else {
		a = input("-threads", threads, "-ss", sec(max(0, at-early)), "-copyts")
		if early > 0 {
			a = append(a, "-ss", sec(at+i.start)) // This also makes "at" the new zero.
			shift = at
		}
	}
	a = append(a, "-nostdin", "-map", fmt.Sprint("0:", i.Video.Index), "-sn", "-dn", "-map_metadata", "-1", "-map_chapters", "-1")
	if o.Height == 0 {
		a = append(a, "-c:v", "copy")
		if i.Video.Codec == "hevc" {
			a = append(a, "-tag:v", "hvc1") // Safari needs this name.
		}
	} else {
		rate := map[bool]string{true: "8M", false: "5M"}[o.Height > 1080]
		if o.Height <= 480 {
			rate = "1500k"
		} else if o.Height <= 720 {
			rate = "3M"
		}
		a = append(a, "-vf", s.filter(), "-c:v", "libx264", "-threads", threads, "-preset", "veryfast", "-crf", "22", "-maxrate", rate, "-bufsize", rate, "-profile:v", "high",
			"-sc_threshold", "0", "-g", "1000", "-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%g)", convertPart))
	}
	if o.Audio >= 0 {
		a = append(a, "-map", fmt.Sprint("0:", o.Audio))
		if o.AudioCopy {
			a = append(a, "-c:a", "copy")
			for _, t := range i.Audio {
				if t.Index == o.Audio && t.Codec == "aac" {
					a = append(a, "-bsf:a", "aac_adtstoasc") // TS files have another form of AAC.
				}
			}
		} else {
			a = append(a, "-c:a", "aac", "-ac", "2", "-b:a", "192k", "-af", "aresample=async=1000")
		}
	}
	return append(a, "-max_muxing_queue_size", "4000", "-output_ts_offset", sec(shift), "-strict", "-2", "-f", "mp4", "-use_editlist", "0",
		"-movflags", "frag_keyframe+empty_moov+default_base_moof+delay_moov+frag_discont+negative_cts_offsets", "pipe:1")
}

func (s *stream) filter() string {
	i, h := s.info, s.opt.Height
	var f []string
	if i.interlaced {
		f = append(f, "yadif=deint=interlaced")
	}
	// A constant rate gives each part its pictures.
	rate := i.fps
	if v := ratio(rate); v < 5 || v > 61 {
		rate = "30"
		if v > 61 {
			rate = "60"
		}
	}
	f = append(f, "fps="+rate)
	// The shorter side of the picture gets the height, so a film from a phone stays sharp.
	f = append(f, fmt.Sprintf("scale=w='trunc(iw*sar*min(1,%d/min(iw*sar,ih))/2)*2':h='trunc(ih*min(1,%d/min(iw*sar,ih))/2)*2',setsar=1", h, h))
	if i.Video.HDR && s.m.tone {
		f = append(f, "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709,tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv")
	}
	return strings.Join(append(f, "format=yuv420p"), ",")
}

func ratio(s string) float64 {
	a, b, ok := strings.Cut(s, "/")
	if v := number(b); ok && v > 0 {
		return number(a) / v
	}
	return number(a)
}

// ---------- the MP4 stream of ffmpeg ----------

// read takes the stream apart. It writes each fragment to the part of its time. If the
// player is far behind, it waits, and then ffmpeg also waits.
func (s *stream) read(ctx context.Context, r *run, in io.Reader) error {
	b := bufio.NewReaderSize(in, 256<<10)
	var head bytes.Buffer
	var t tracks
	var out *os.File
	now, skip, last := -1, true, false // last is true if no other fragment comes for this part.
	defer func() {
		if out != nil {
			out.Close()
			os.Remove(out.Name()) // This part is not complete. A complete part has a different name.
		}
	}()
	for {
		h, err := b.Peek(8)
		if err == io.EOF && len(h) == 0 {
			return s.finish(r, out, now)
		}
		if err != nil {
			return err
		}
		size, kind := int64(binary.BigEndian.Uint32(h)), string(h[4:8])
		if size == 1 {
			if h, err = b.Peek(16); err != nil {
				return err
			}
			size = int64(binary.BigEndian.Uint64(h[8:]))
		}
		if size < 8 || kind != "mdat" && size > 32<<20 {
			return ErrKind
		}
		switch kind {
		case "ftyp", "moov":
			if _, err := io.CopyN(&head, b, size); err != nil {
				return err
			}
			if kind == "moov" {
				moov := head.Bytes()[int64(head.Len())-size+8:]
				if t = readTracks(moov); t.video == 0 {
					return ErrKind
				}
				if err := s.setHead(head.Bytes()); err != nil {
					return err
				}
			}
		case "moof":
			moof := make([]byte, size)
			if _, err := io.ReadFull(b, moof); err != nil {
				return err
			}
			at, to, ok := t.fix(moof[8:])
			last = false
			if ok {
				n := s.index(at)
				if n == now && out == nil { // This part is already complete.
					n = min(n+1, len(s.starts)-1)
				}
				last = n+1 < len(s.starts) && to >= s.starts[n+1]-0.1
				if skip = n < r.from; !skip && n != now {
					if err := s.finish(r, out, now); err != nil {
						return err
					}
					if out, err = s.next(ctx, r, n); err != nil {
						return err
					}
					now = n
				}
			}
			if !skip && out != nil {
				if _, err := out.Write(moof); err != nil {
					return err
				}
			}
		default:
			to := io.Discard
			if kind == "mdat" && !skip && out != nil {
				to = out
			}
			if _, err := io.CopyN(to, b, size); err != nil {
				return err
			}
			if kind == "mdat" && !skip && last && out != nil {
				if err := s.finish(r, out, now); err != nil {
					return err
				}
				out = nil
			}
		}
	}
}

// index finds the part for a fragment that starts at a time.
func (s *stream) index(t float64) int {
	slack := 0.01 // MKV files have times in milliseconds.
	if s.opt.Height > 0 {
		slack = convertPart / 4 // The first picture can be some milliseconds before or after the start.
	}
	return max(0, sort.Search(len(s.starts), func(n int) bool { return s.starts[n] > t+slack })-1)
}

func (s *stream) setHead(b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.head || s.closed { // Each process writes the same start data.
		return nil
	}
	if err := os.WriteFile(s.file(-1), b, 0o600); err != nil {
		return err
	}
	s.head = true
	s.changed()
	return nil
}

// finish gives a complete part to the player.
func (s *stream) finish(r *run, f *os.File, n int) error {
	if f == nil {
		return nil
	}
	if err := f.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != r || s.closed {
		os.Remove(f.Name())
		return context.Canceled
	}
	if err := os.Rename(f.Name(), s.file(n)); err != nil {
		return err
	}
	s.have[n] = true
	s.changed()
	return nil
}

// next waits until the player comes near part n, and then opens the file for it.
func (s *stream) next(ctx context.Context, r *run, n int) (*os.File, error) {
	paused := false
	var rest <-chan time.Time
	defer func() {
		s.m.resting.Delete(r)
		if paused {
			s.pause(1) // The process ends now, and then its place becomes free.
		}
	}()
	for {
		s.mu.Lock()
		if s.run != r || s.closed {
			s.mu.Unlock()
			return nil, context.Canceled
		}
		for k := range s.have { // Remove the parts that the player does not need now.
			if k < s.want-behind || s.starts[k] > s.starts[s.want]+2*ahead {
				os.Remove(s.file(k))
				delete(s.have, k)
			}
		}
		var wait <-chan time.Time
		if n <= s.want+1 || s.starts[n] <= s.starts[s.want]+ahead {
			if !paused || s.work(1) {
				paused = false
				if r.at = n; r.first < 0 {
					r.first = n
				}
				defer s.mu.Unlock()
				return os.CreateTemp(s.dir, "new-")
			}
			wait = time.After(300 * time.Millisecond) // Other players use all places now.
		}
		c := s.change
		s.mu.Unlock()
		if !paused {
			paused = true
			s.pause(-1)
			if s.opt.Height > 0 {
				s.m.resting.Store(r, time.Now())
				rest = time.After(s.m.rest)
			}
		}
		select {
		case <-c:
		case <-wait:
		case <-rest:
			return nil, errRest
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

func (s *stream) pause(n int32) {
	if s.opt.Height > 0 {
		s.m.active.Add(n)
	}
}

// tracks has the time units of the tracks in the stream.
type tracks struct {
	video uint32
	unit  map[uint32]float64
}

func readTracks(moov []byte) tracks {
	t := tracks{unit: map[uint32]float64{}}
	boxes(moov, func(kind string, b []byte) {
		if kind != "trak" {
			return
		}
		tkhd, mdhd, hdlr := box(b, "tkhd"), box(b, "mdia", "mdhd"), box(b, "mdia", "hdlr")
		if len(tkhd) < 24 || len(mdhd) < 24 || len(hdlr) < 12 {
			return
		}
		id, unit := binary.BigEndian.Uint32(tkhd[12:]), binary.BigEndian.Uint32(mdhd[12:])
		if tkhd[0] == 1 {
			id = binary.BigEndian.Uint32(tkhd[20:])
		}
		if mdhd[0] == 1 {
			unit = binary.BigEndian.Uint32(mdhd[20:])
		}
		t.unit[id] = float64(max(1, unit))
		if string(hdlr[8:12]) == "vide" && t.video == 0 {
			t.video = id
		}
	})
	return t
}

// fix gives the times where the picture of a fragment starts and ends. The first sound of a film can
// start some milliseconds before 0. A browser cannot read such a time, so it becomes 0.
func (t tracks) fix(moof []byte) (at, end float64, ok bool) {
	boxes(moof, func(kind string, b []byte) {
		tfhd, tfdt := box(b, "tfhd"), box(b, "tfdt")
		if kind != "traf" || len(tfhd) < 8 || len(tfdt) < 8 {
			return
		}
		v := int64(binary.BigEndian.Uint32(tfdt[4:]))
		if tfdt[0] == 1 && len(tfdt) >= 12 {
			if v = int64(binary.BigEndian.Uint64(tfdt[4:])); v < 0 {
				v = 0
				clear(tfdt[4:12])
			}
		}
		if id := binary.BigEndian.Uint32(tfhd[4:]); id == t.video {
			trun := box(b, "trun")
			at, ok = float64(v+first(trun))/t.unit[id], true
			end = at + float64(duration(tfhd, trun))/t.unit[id]
		}
	})
	return at, end, ok
}

// The fields of one picture in a list of pictures (trun). The bits tell which fields exist.
const (
	hasOffset, hasFirst            = 0x1, 0x4
	hasDuration, hasSize, hasFlags = 0x100, 0x200, 0x400
	hasDelay                       = 0x800
)

// rows gives the flags of the list, the length of one row, and the rows.
func rows(trun []byte) (flags uint32, width int, b []byte) {
	if len(trun) < 8 {
		return 0, 0, nil
	}
	flags, b = binary.BigEndian.Uint32(trun), trun[8:]
	for _, f := range []uint32{hasOffset, hasFirst} {
		if flags&f != 0 {
			b = b[min(4, len(b)):]
		}
	}
	for _, f := range []uint32{hasDuration, hasSize, hasFlags, hasDelay} {
		if flags&f != 0 {
			width += 4
		}
	}
	return flags, width, b
}

// first gives the delay between the decoding and the display of the first picture.
func first(trun []byte) int64 {
	flags, w, b := rows(trun)
	if flags&hasDelay == 0 || len(b) < w {
		return 0
	}
	return int64(int32(binary.BigEndian.Uint32(b[w-4:])))
}

// duration adds the durations of all pictures in a fragment.
func duration(tfhd, trun []byte) (sum int64) {
	flags, w, b := rows(trun)
	if flags&hasDuration == 0 {
		h, at := binary.BigEndian.Uint32(tfhd), 8
		for _, f := range []uint32{0x1, 0x2} { // the fields before the usual duration
			if h&f != 0 {
				at += map[uint32]int{0x1: 8, 0x2: 4}[f]
			}
		}
		if h&0x8 == 0 || len(tfhd) < at+4 || len(trun) < 8 {
			return 0
		}
		return int64(binary.BigEndian.Uint32(trun[4:])) * int64(binary.BigEndian.Uint32(tfhd[at:]))
	}
	for ; len(b) >= w; b = b[w:] {
		sum += int64(binary.BigEndian.Uint32(b))
	}
	return sum
}
