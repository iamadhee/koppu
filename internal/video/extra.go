package video

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// once does a piece of work one time, also if many requests need it.
func (m *Maker) once(ctx context.Context, name string, f func() error) error {
	m.mu.Lock()
	for m.work[name] != nil {
		c := m.work[name]
		m.mu.Unlock()
		select {
		case <-c.done:
			if !errors.Is(c.err, context.Canceled) {
				return c.err
			}
		case <-ctx.Done():
			return ctx.Err()
		}
		m.mu.Lock() // The first client went away before the end, so do the work again.
	}
	c := &call{done: make(chan struct{})}
	m.work[name] = c
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.work, name)
		m.mu.Unlock()
		close(c.done)
	}()
	c.err = f()
	return c.err
}

// Subs gives the path of a subtitle track as a WebVTT file. The subtitles are in all
// parts of a film, so the server reads the film one time and keeps all its subtitles.
func (m *Maker) Subs(ctx context.Context, f *os.File, index int) (string, error) {
	i, err := m.Info(ctx, f)
	if err != nil {
		return "", err
	}
	key, err := Key(f)
	if err != nil {
		return "", err
	}
	ok := false
	for _, s := range i.Subs {
		ok = ok || s.Index == index
	}
	if !ok {
		return "", ErrPart
	}
	dir := filepath.Join(m.dir, "subs", key)
	out := filepath.Join(dir, fmt.Sprint(index, ".vtt"))
	if fresh(out) {
		return out, nil
	}
	return out, m.once(ctx, "subs "+key, func() error {
		if fresh(out) {
			return nil
		}
		select { // This reads complete films, so only some at the same time.
		case m.reads <- struct{}{}:
			defer func() { <-m.reads }()
		case <-ctx.Done():
			return ctx.Err()
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		tmp, err := os.MkdirTemp(dir, "new-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		// The work continues if the player closes, because the next player needs it too.
		c, stop := context.WithTimeout(context.Background(), 10*time.Minute)
		defer stop()
		a := append(input("-copyts"), "-nostdin") // The parts of the film have the original times too.
		for _, s := range i.Subs {
			a = append(a, "-map", fmt.Sprint("0:", s.Index), "-c:s", "webvtt", "-f", "webvtt", filepath.Join(tmp, fmt.Sprint(s.Index, ".vtt")))
		}
		if b, err := m.command(c, f, m.ffmpeg, a...).CombinedOutput(); err != nil {
			return fmt.Errorf("%w: %.300s", ErrKind, b)
		}
		for _, s := range i.Subs {
			n := fmt.Sprint(s.Index, ".vtt")
			if err := os.Rename(filepath.Join(tmp, n), filepath.Join(dir, n)); err != nil {
				return err
			}
		}
		return nil
	})
}

// fresh reports if a file exists. Clean uses the time of the last use.
func fresh(p string) bool {
	st, err := os.Stat(p)
	if err == nil && time.Since(st.ModTime()) > 24*time.Hour {
		os.Chtimes(p, time.Time{}, time.Now())
	}
	return err == nil
}

// Frame gives the path of a small picture near a time of the film.
func (m *Maker) Frame(ctx context.Context, f *os.File, at float64) (string, error) {
	i, err := m.Info(ctx, f)
	if err != nil {
		return "", err
	}
	key, err := Key(f)
	if err != nil {
		return "", err
	}
	step := 10.0 // Pictures nearer than this do not help in a long film.
	if i.Length < 600 {
		step = 2
	}
	if !(at > 0) { // This is also true for NaN.
		at = 0
	}
	at = step * float64(int(max(0, min(at, i.Length-0.5))/step))
	out := filepath.Join(m.dir, "frames", key, fmt.Sprint(int(at), ".jpg"))
	if fresh(out) {
		return out, nil
	}
	return out, m.once(ctx, out, func() error {
		select {
		case m.frames <- struct{}{}:
			defer func() { <-m.frames }()
		case <-ctx.Done():
			return ctx.Err()
		}
		c, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		b, err := m.command(c, f, m.ffmpeg, append(input("-threads", "4", "-thread_type", "slice", "-skip_loop_filter", "all", "-skip_frame", "nokey", "-noaccurate_seek", "-ss", fmt.Sprint(at)), "-nostdin",
			"-map", fmt.Sprint("0:", i.Video.Index), "-frames:v", "1", "-vf", "scale=w='trunc(320*min(1,iw*sar/ih)/2)*2':h=-2,setsar=1", "-q:v", "5", "-f", "mjpeg", "pipe:1")...).Output()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || len(b) == 0 {
			return ErrKind
		}
		if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
			return err
		}
		tmp := out + ".new"
		if err := os.WriteFile(tmp, b, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, out)
	})
}

// Clean removes the subtitles and the pictures that nobody used for the given time.
func (m *Maker) Clean(limit time.Duration) {
	for _, d := range []string{"subs", "frames"} {
		list, _ := filepath.Glob(filepath.Join(m.dir, d, "*"))
		for _, film := range list {
			files, _ := os.ReadDir(film)
			for _, e := range files {
				if st, err := e.Info(); err == nil && time.Since(st.ModTime()) > limit {
					os.RemoveAll(filepath.Join(film, e.Name()))
				}
			}
			os.Remove(film) // This works only if the directory is empty.
		}
	}
}
