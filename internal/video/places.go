package video

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/iamadhee/koppu/internal/auth"
)

// Places keeps where each user stopped in a film, so that the film continues there on
// each device.
type Places struct {
	mu    sync.Mutex
	file  string
	m     map[string]map[string]Place // user, path
	timer *time.Timer
}

type Place struct {
	At   float64 `json:"at"`
	When int64   `json:"when"`
}

const manyPlaces = 500 // for one user

func OpenPlaces(file string) (*Places, error) {
	p := &Places{file: file, m: map[string]map[string]Place{}}
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &p.m)
	}
	return p, err
}

func (p *Places) Get(user, path string) float64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[user][path].At
}

// Set keeps a place. The start and the end of a film, and a short video, need no place.
func (p *Places) Set(user, path string, at, length float64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !(length >= 180 && at >= 15 && at <= length-max(15, length*0.03)) {
		if _, ok := p.m[user][path]; ok {
			delete(p.m[user], path)
			p.later()
		}
		return
	}
	m := p.m[user]
	if m == nil {
		m = map[string]Place{}
		p.m[user] = m
	}
	m[path] = Place{at, time.Now().Unix()}
	if len(m) > manyPlaces {
		old := path
		for k, v := range m {
			if v.When < m[old].When {
				old = k
			}
		}
		delete(m, old)
	}
	p.later()
}

// Moved changes the places of an item that has a new path.
func (p *Places) Moved(from, to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, m := range p.m {
		for k, v := range m {
			if k == from || strings.HasPrefix(k, from+"/") {
				delete(m, k)
				m[to+strings.TrimPrefix(k, from)] = v
				p.later()
			}
		}
	}
}

// later saves the places some seconds later, because a player sends its place often.
func (p *Places) later() {
	if p.timer == nil {
		p.timer = time.AfterFunc(5*time.Second, p.Save)
	}
}

// Save writes the changes to the disk.
func (p *Places) Save() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.timer == nil {
		return
	}
	p.timer.Stop()
	p.timer = nil
	if err := auth.Save(p.file, p.m); err != nil {
		slog.Error("cannot save the places in the films", "error", err)
	}
}
