package server

import (
	"net/http"
	"net/url"
	"os"
	"strconv"

	"github.com/iamadhee/koppu/internal/auth"
	"github.com/iamadhee/koppu/internal/store"
	"github.com/iamadhee/koppu/internal/video"
)

// A player sends its requests through these handlers. A user and a visitor have the
// same handlers, but a different way to find the file.
type viewer struct {
	who  string                            // each person has their own streams
	open func(p string) (store.Loc, error) // a file that this person can read
	at   func(l store.Loc) float64         // where the person stopped
}

type viewHandler func(w http.ResponseWriter, r *http.Request, v viewer) error

func (s *Server) byWatcher(h viewHandler) handler {
	return func(w http.ResponseWriter, r *http.Request, u *auth.User) error {
		return h(w, r, viewer{u.Name, func(p string) (store.Loc, error) { return s.loc(u, p, false) },
			func(l store.Loc) float64 { return s.places.Get(u.Name, l.Virtual()) }})
	}
}

func (s *Server) byGuest(h viewHandler) visitHandler {
	return func(w http.ResponseWriter, r *http.Request, v *visitor) error {
		return h(w, r, viewer{"link:" + v.ID, func(p string) (store.Loc, error) {
			in, _, err := v.open(p)
			return in, err
		}, func(store.Loc) float64 { return 0 }})
	}
}

// film opens the video of a request.
func (v viewer) film(r *http.Request) (*os.File, store.Loc, error) {
	l, err := v.open(r.URL.Query().Get("p"))
	if err != nil {
		return nil, l, err
	}
	f, _, err := l.Open()
	return f, l, err
}

func (s *Server) videoInfo(w http.ResponseWriter, r *http.Request, v viewer) error {
	f, l, err := v.film(r)
	if err != nil {
		return err
	}
	defer f.Close()
	i, err := s.vid.Info(r.Context(), f)
	if err != nil {
		return err
	}
	reply(w, 200, struct {
		*video.Info
		Convert bool    `json:"convert"`
		At      float64 `json:"at"`
	}{i, s.vid.Convert(), v.at(l)})
	return nil
}

// options reads what the player wants: h is the height of the picture, a is the sound
// track, and c tells that the sound needs no change.
func options(q url.Values) video.Options {
	o := video.Options{Audio: -1, AudioCopy: q.Has("c")}
	o.Height, _ = strconv.Atoi(q.Get("h"))
	if n, err := strconv.Atoi(q.Get("a")); err == nil {
		o.Audio = n
	}
	return o
}

// videoList gives the list of the parts of a film (HLS).
func (s *Server) videoList(w http.ResponseWriter, r *http.Request, v viewer) error {
	f, _, err := v.film(r)
	if err != nil {
		return err
	}
	defer f.Close()
	// Each row of the list has the address, so it gets only the values that Koppu knows.
	q, all := url.Values{}, r.URL.Query()
	for _, k := range []string{"p", "id", "a", "c", "h", "t"} {
		if v := all.Get(k); all.Has(k) && (k == "p" || len(v) <= 40) {
			q.Set(k, v)
		}
	}
	start, _ := strconv.ParseFloat(q.Get("t"), 64)
	b, err := s.vid.Playlist(r.Context(), f, options(q), start, func(n int) string {
		q.Set("n", strconv.Itoa(n))
		return "part?" + q.Encode()
	})
	if err != nil {
		return err
	}
	return send(w, r, "application/vnd.apple.mpegurl", b)
}

func (s *Server) videoPart(w http.ResponseWriter, r *http.Request, v viewer) error {
	f, _, err := v.film(r)
	if err != nil {
		return err
	}
	defer f.Close()
	q := r.URL.Query()
	n, err := strconv.Atoi(q.Get("n"))
	id := q.Get("id")
	if err != nil || id == "" || len(id) > 40 {
		return errBody
	}
	start, _ := strconv.ParseFloat(q.Get("t"), 64)
	part, err := s.vid.Part(r.Context(), v.who, id, f, options(q), n, start)
	if err != nil {
		return err
	}
	defer part.Close()
	st, err := part.Stat()
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, "", st.ModTime(), part)
	return nil
}

// videoStop frees the processor and the disk when a player closes.
func (s *Server) videoStop(w http.ResponseWriter, r *http.Request, v viewer) error {
	s.vid.Stop(v.who, r.URL.Query().Get("id"))
	w.WriteHeader(204)
	return nil
}

func (s *Server) videoSubs(w http.ResponseWriter, r *http.Request, v viewer) error {
	f, _, err := v.film(r)
	if err != nil {
		return err
	}
	defer f.Close()
	n, err := strconv.Atoi(r.URL.Query().Get("i"))
	if err != nil {
		return errBody
	}
	p, err := s.vid.Subs(r.Context(), f, n)
	if err != nil {
		return err
	}
	return sendKept(w, r, p, "text/vtt; charset=utf-8")
}

func (s *Server) videoFrame(w http.ResponseWriter, r *http.Request, v viewer) error {
	f, _, err := v.film(r)
	if err != nil {
		return err
	}
	defer f.Close()
	at, err := strconv.ParseFloat(r.URL.Query().Get("t"), 64)
	if err != nil {
		return errBody
	}
	p, err := s.vid.Frame(r.Context(), f, at)
	if err != nil {
		return err
	}
	return sendKept(w, r, p, "image/jpeg")
}

// sendKept sends a file that the server made from a film.
func sendKept(w http.ResponseWriter, r *http.Request, p, kind string) error {
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if r.URL.Query().Get("v") != "" { // The address has the time of the film, so the answer cannot become old.
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	}
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, "", st.ModTime(), f)
	return nil
}

// videoPlace keeps where the user stopped.
func (s *Server) videoPlace(w http.ResponseWriter, r *http.Request, u *auth.User) error {
	var q struct {
		Path       string
		At, Length float64
	}
	if err := body(w, r, &q); err != nil {
		return err
	}
	l, err := s.loc(u, q.Path, false)
	if err != nil {
		return err
	}
	if st, err := l.Root.Stat(l.Rel); err != nil || !st.Mode().IsRegular() {
		return store.ErrNotFound
	}
	s.places.Set(u.Name, l.Virtual(), q.At, q.Length)
	w.WriteHeader(204)
	return nil
}
