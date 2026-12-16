package video

import (
	"bufio"
	"context"
	"encoding/binary"
	"io"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

// A film without a conversion can start only at a key frame. MKV and MP4 files have a
// list of them, so the server does not read the complete film.

// keyframes gives the times of the key frames in seconds from the start of the film.
func (m *Maker) keyframes(ctx context.Context, f *os.File, key string, i *Info) ([]float64, error) {
	k := m.fact(key)
	if k == nil { // Many other films came in this moment.
		return m.findKeys(ctx, f, i)
	}
	known := func() ([]float64, bool) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return k.keys, k.none
	}
	if t, none := known(); t != nil || none {
		return t, kindIf(none)
	}
	err := m.once(ctx, "keys "+key, func() error {
		if t, none := known(); t != nil || none {
			return kindIf(none)
		}
		t, err := m.findKeys(ctx, f, i)
		if err != nil && ctx.Err() != nil {
			return context.Canceled // The client went away. The next one tries again.
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		k.keys, k.none = t, err != nil
		return err
	})
	if err != nil {
		return nil, err
	}
	t, _ := known()
	return t, nil
}

func kindIf(bad bool) error {
	if bad {
		return ErrKind
	}
	return nil
}

func (m *Maker) findKeys(ctx context.Context, f *os.File, i *Info) ([]float64, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	var t []float64
	switch i.Format {
	case "mkv":
		t = mkvKeys(f, st.Size(), i.Video.Index)
	case "mp4":
		t = mp4Keys(f, st.Size(), i.Video.Index)
	}
	if t != nil {
		for n := range t {
			t[n] -= i.start
		}
	} else if t, err = m.scan(ctx, f, i); err != nil {
		return nil, err
	}
	slices.Sort(t)
	t = slices.Compact(t)
	if len(t) == 0 || t[0] > 30 { // A useful list starts at the start.
		return nil, ErrKind
	}
	return t, nil
}

// scan reads the complete file. A conversion is better than a long wait.
func (m *Maker) scan(ctx context.Context, f *os.File, i *Info) ([]float64, error) {
	select {
	case m.scans <- struct{}{}:
		defer func() { <-m.scans }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	ctx, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	c := m.command(ctx, f, m.ffprobe, append(input("-select_streams", "v:0"), "-show_entries", "packet=pts_time,flags", "-of", "csv=p=0")...)
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	t := []float64{}
	for l := bufio.NewScanner(out); l.Scan(); {
		if at, flags, ok := strings.Cut(l.Text(), ","); ok && strings.Contains(flags, "K") && at != "N/A" {
			t = append(t, number(at)-i.start)
		}
	}
	if c.Wait() != nil {
		return nil, ErrKind
	}
	return t, nil
}

// ---------- MKV ----------

// The numbers of the MKV elements that the server needs.
const (
	mkvSegment  = 0x18538067
	mkvSeekHead = 0x114D9B74
	mkvSeek     = 0x4DBB
	mkvSeekID   = 0x53AB
	mkvSeekPos  = 0x53AC
	mkvInfo     = 0x1549A966
	mkvScale    = 0x2AD7B1
	mkvTracks   = 0x1654AE6B
	mkvTrack    = 0xAE
	mkvNumber   = 0xD7
	mkvCues     = 0x1C53BB6B
	mkvCuePoint = 0xBB
	mkvCueTime  = 0xB3
	mkvCuePlace = 0xB7
	mkvCueTrack = 0xF7
	mkvCluster  = 0x1F43B675
	mkvHeader   = 0x1A45DFA3
)

// element reads the number and the size of an MKV element. The size is -1 if it is not known.
func element(b []byte) (id uint32, size int64, head int) {
	if len(b) < 2 || b[0] < 0x10 {
		return 0, 0, 0
	}
	n := 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if len(b) < n+1 {
		return 0, 0, 0
	}
	for _, c := range b[:n] {
		id = id<<8 | uint32(c)
	}
	l, m := 1, byte(0x80)
	for ; m != 0 && b[n]&m == 0; m >>= 1 {
		l++
	}
	if m == 0 || len(b) < n+l {
		return 0, 0, 0
	}
	v, all := uint64(b[n]&(m-1)), b[n]&(m-1) == m-1
	for _, c := range b[n+1 : n+l] {
		v, all = v<<8|uint64(c), all && c == 0xff
	}
	if all {
		return id, -1, n + l
	}
	return id, int64(v), n + l
}

// children calls f for each element in b.
func children(b []byte, f func(id uint32, b []byte)) {
	for len(b) > 0 {
		id, size, n := element(b)
		if n == 0 || size < 0 || size > int64(len(b)-n) {
			return
		}
		f(id, b[n:n+int(size)])
		b = b[n+int(size):]
	}
}

func unsigned(b []byte) (v uint64) {
	if len(b) > 8 {
		return 0
	}
	for _, c := range b {
		v = v<<8 | uint64(c)
	}
	return v
}

// mkvKeys reads the list of key frames (Cues) of an MKV file.
func mkvKeys(f io.ReaderAt, size int64, track int) []float64 {
	head := make([]byte, 16)
	at := func(p int64) (uint32, int64, int64) { // the element at a place in the file
		n, _ := f.ReadAt(head, p)
		id, l, h := element(head[:n])
		return id, l, p + int64(h)
	}
	load := func(p, l int64) []byte {
		if l < 0 || l > 64<<20 || p+l > size {
			return nil
		}
		b := make([]byte, l)
		if _, err := f.ReadAt(b, p); err != nil {
			return nil
		}
		return b
	}
	id, l, p := at(0)
	if id != mkvHeader || l < 0 {
		return nil
	}
	id, _, base := at(p + l)
	if id != mkvSegment {
		return nil
	}
	var cues []byte
	scale, number, place := uint64(1_000_000), uint64(0), map[uint32]int64{}
	use := func(id uint32, p, l int64) {
		switch id {
		case mkvSeekHead:
			children(load(p, l), func(id uint32, b []byte) {
				var k, v uint64
				children(b, func(id uint32, b []byte) {
					switch id {
					case mkvSeekID:
						k = unsigned(b)
					case mkvSeekPos:
						v = unsigned(b)
					}
				})
				if id == mkvSeek && v < uint64(size) {
					place[uint32(k)] = base + int64(v)
				}
			})
		case mkvInfo:
			children(load(p, l), func(id uint32, b []byte) {
				if id == mkvScale {
					scale = unsigned(b)
				}
			})
		case mkvTracks:
			n := 0
			children(load(p, l), func(id uint32, b []byte) {
				if id != mkvTrack {
					return
				}
				if n == track {
					children(b, func(id uint32, b []byte) {
						if id == mkvNumber {
							number = unsigned(b)
						}
					})
				}
				n++
			})
		case mkvCues:
			cues = load(p, l)
		}
	}
	for p, n := base, 0; n < 64; n++ { // The lists are before or after the film data.
		id, l, b := at(p)
		if id == 0 || id == mkvCluster || l < 0 {
			break
		}
		use(id, b, l)
		p = b + l
	}
	if cues == nil && place[mkvCues] > 0 {
		if id, l, b := at(place[mkvCues]); id == mkvCues {
			use(id, b, l)
		}
	}
	if cues == nil || number == 0 || scale == 0 {
		return nil
	}
	var out []float64
	children(cues, func(id uint32, b []byte) {
		if id != mkvCuePoint {
			return
		}
		t, mine := uint64(0), false
		children(b, func(id uint32, b []byte) {
			switch id {
			case mkvCueTime:
				t = unsigned(b)
			case mkvCuePlace:
				children(b, func(id uint32, b []byte) { mine = mine || id == mkvCueTrack && unsigned(b) == number })
			}
		})
		if mine {
			out = append(out, float64(t)*float64(scale)/1e9)
		}
	})
	return out
}

// ---------- MP4 ----------

// boxes calls f for each MP4 box in b.
func boxes(b []byte, f func(kind string, b []byte)) {
	for len(b) >= 8 {
		n, h := uint64(binary.BigEndian.Uint32(b)), 8
		if n == 1 && len(b) >= 16 {
			n, h = binary.BigEndian.Uint64(b[8:]), 16
		}
		if n == 0 {
			n = uint64(len(b))
		}
		if n < uint64(h) || n > uint64(len(b)) {
			return
		}
		f(string(b[4:8]), b[h:n])
		b = b[n:]
	}
}

// box finds the first box on a path, such as "mdia", "mdhd".
func box(b []byte, path ...string) []byte {
	for _, k := range path {
		var in []byte
		boxes(b, func(kind string, b []byte) {
			if in == nil && kind == k {
				in = b
			}
		})
		if in == nil {
			return nil
		}
		b = in
	}
	return b
}

// table gives the rows of a list box. Each row has w numbers.
func table(b []byte, w int) func(yield func(row []byte) bool) {
	return func(yield func([]byte) bool) {
		if len(b) < 8 {
			return
		}
		n := binary.BigEndian.Uint32(b[4:])
		for b = b[8:]; n > 0 && len(b) >= 4*w; n, b = n-1, b[4*w:] {
			if !yield(b[:4*w]) {
				return
			}
		}
	}
}

// mp4Keys reads the list of key frames of an MP4 file.
func mp4Keys(f io.ReaderAt, size int64, track int) []float64 {
	var moov []byte
	head := make([]byte, 16)
	for p, n := int64(0), 0; p < size && n < 1000; n++ {
		if k, _ := f.ReadAt(head, p); k < 8 {
			return nil
		}
		l, h := int64(binary.BigEndian.Uint32(head)), int64(8)
		if l == 1 {
			l, h = int64(binary.BigEndian.Uint64(head[8:])), 16
		}
		if l == 0 {
			l = size - p
		}
		if l < h || l > size-p {
			return nil
		}
		if string(head[4:8]) == "moof" { // This file is in fragments, so its list is not complete.
			return nil
		}
		if string(head[4:8]) == "moov" {
			if l > 256<<20 {
				return nil
			}
			moov = make([]byte, l-h)
			if _, err := f.ReadAt(moov, p+h); err != nil {
				return nil
			}
		}
		p += l
	}
	var trak []byte
	n := 0
	boxes(moov, func(kind string, b []byte) {
		if kind == "trak" {
			if n == track {
				trak = b
			}
			n++
		}
	})
	mdia := box(trak, "mdia")
	mdhd, stbl, mvhd := box(mdia, "mdhd"), box(mdia, "minf", "stbl"), box(moov, "mvhd")
	if len(mdhd) < 24 || len(mvhd) < 24 || stbl == nil {
		return nil
	}
	u := binary.BigEndian.Uint32
	unit := func(b []byte) float64 {
		if b[0] == 1 {
			return float64(u(b[20:]))
		}
		return float64(u(b[12:]))
	}
	scale, film := unit(mdhd), unit(mvhd)
	// An edit list can start the film later, or after some pictures.
	shift := 0.0
	if e := box(trak, "edts", "elst"); len(e) >= 8 {
		w := 3
		if e[0] == 1 {
			w = 5
		}
		empty := 0.0
		for r := range table(e, w) {
			d, at := float64(u(r)), int64(int32(u(r[4:])))
			if w == 5 {
				d, at = float64(binary.BigEndian.Uint64(r)), int64(binary.BigEndian.Uint64(r[8:]))
			}
			if at < 0 {
				empty += d / film
				continue
			}
			shift = empty - float64(at)/scale
			break
		}
	}
	stss := box(stbl, "stss")
	if scale == 0 || film == 0 || len(stss) < 8 {
		return nil
	}
	keys := map[uint32]bool{}
	for r := range table(stss, 1) {
		keys[u(r)] = true
	}
	var offs []byte // one row for a group of pictures: their number, and their delay
	if c := box(stbl, "ctts"); len(c) >= 8 {
		offs = c[8:]
	}
	delay, same := 0.0, uint32(0)
	var out []float64
	t, no := 0.0, uint32(0)
	for r := range table(box(stbl, "stts"), 2) {
		count, d := u(r), float64(u(r[4:]))
		for range count {
			if no++; no > 100_000_000 {
				return nil
			}
			if same == 0 && len(offs) >= 8 {
				same, delay, offs = u(offs), float64(int32(u(offs[4:]))), offs[8:]
			}
			if same > 0 {
				same--
			}
			if keys[no] {
				if at := (t+delay)/scale + shift; !math.IsNaN(at) {
					out = append(out, max(0, at))
				}
			}
			t += d
		}
	}
	return out
}
