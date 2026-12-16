// Package auth keeps the users and their sessions.
package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"
)

var (
	ErrLogin = errors.New("the name or the password is not correct")
	ErrSlow  = errors.New("too many attempts; try again in one minute")
	ErrName  = errors.New("a name has 1 to 32 letters, numbers, dots, dashes or underscores")
	ErrShort = errors.New("a password has 8 characters or more")
	ErrUser  = errors.New("this user does not exist")
	ErrTaken = errors.New("this user exists")
)

const sessionAge = 90 * 24 * time.Hour

// User is one account. An owner has full access to all folders.
type User struct {
	Name   string            `json:"name"`
	Owner  bool              `json:"owner"`
	Hash   string            `json:"hash"`
	Grants map[string]string `json:"grants,omitempty"` // folder name: "r" or "rw"
}

func (u *User) CanRead(folder string) bool {
	return u.Owner || u.Grants[folder] == "r" || u.Grants[folder] == "rw"
}
func (u *User) CanWrite(folder string) bool { return u.Owner || u.Grants[folder] == "rw" }

type session struct {
	User string `json:"user"`
	Seen int64  `json:"seen"`
	// Pass identifies the password at the time of the login. With a new password,
	// the session is not valid, also if a different process changed the password.
	Pass string `json:"pass"`
}

// DB keeps the users in users.json and the sessions in sessions.json. A command
// on the server can change users.json while the server runs.
type DB struct {
	mu       sync.Mutex
	dir      string
	users    []*User
	stamp    time.Time
	checked  time.Time
	sessions map[string]session // the key is the hash of the token
	fails    map[string][]time.Time
	argon    chan struct{} // a limit, because each check uses 19 MB of memory

	basic sync.Mutex // one new WebDAV login at a time
	known map[[32]byte]time.Time
	salt  []byte
}

func Open(dir string) (*DB, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	d := &DB{dir: dir, sessions: map[string]session{}, fails: map[string][]time.Time{}, argon: make(chan struct{}, 2), known: map[[32]byte]time.Time{}, salt: []byte(rand.Text())}
	if err := d.load(); err != nil {
		return nil, err
	}
	if b, err := os.ReadFile(filepath.Join(dir, "sessions.json")); err == nil {
		json.Unmarshal(b, &d.sessions)
	}
	return d, nil
}

func (d *DB) load() error {
	p := filepath.Join(d.dir, "users.json")
	st, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		d.users = nil
		return nil
	}
	if err != nil {
		return err
	}
	if st.ModTime().Equal(d.stamp) {
		return nil
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	var u []*User
	if err := json.Unmarshal(b, &u); err != nil {
		return fmt.Errorf("users.json is not valid: %w", err)
	}
	d.users, d.stamp = u, st.ModTime()
	return nil
}

// Save writes v as JSON. The file is always complete, also after a power cut.
func Save(p string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(p), ".tmp-*") // The mode of this file is 0600.
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), p)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

func (d *DB) find(name string) *User {
	if time.Since(d.checked) > 2*time.Second {
		d.checked = time.Now()
		d.load()
	}
	for _, u := range d.users {
		if strings.EqualFold(u.Name, name) {
			return u
		}
	}
	return nil
}

func (d *DB) Find(name string) *User {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.find(name)
}

func (d *DB) Empty() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	return len(d.users) == 0
}

func (d *DB) List() []User {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	out := make([]User, len(d.users))
	for i, u := range d.users {
		out[i] = *u
	}
	return out
}

var nameRE = regexp.MustCompile(`^[\pL\pN][\pL\pM\pN._-]{0,31}$`)

func (d *DB) Add(name, password string, owner bool, grants map[string]string) error {
	if !nameRE.MatchString(name) {
		return ErrName
	}
	h, err := d.Hash(password)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	if d.find(name) != nil {
		return ErrTaken
	}
	return d.saveUsers(append(slices.Clone(d.users), &User{name, owner, h, grants}))
}

// AddFirst makes the first owner. It fails if a user exists.
func (d *DB) AddFirst(name, password string) error {
	if !d.Empty() {
		return ErrTaken
	}
	return d.Add(name, password, true, nil)
}

func (d *DB) saveUsers(u []*User) error {
	p := filepath.Join(d.dir, "users.json")
	if err := Save(p, u); err != nil {
		return err
	}
	d.stamp = time.Time{}
	return d.load()
}

// SetPassword also ends all sessions of the user.
func (d *DB) SetPassword(name, password string) error {
	h, err := d.Hash(password)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	u := d.find(name)
	if u == nil {
		return ErrUser
	}
	u.Hash = h
	d.end(u.Name)
	return d.saveUsers(d.users)
}

func (d *DB) SetGrants(name string, grants map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	u := d.find(name)
	if u == nil {
		return ErrUser
	}
	u.Grants = grants
	return d.saveUsers(d.users)
}

func (d *DB) Remove(name string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load()
	u := d.find(name)
	if u == nil {
		return ErrUser
	}
	d.end(u.Name)
	return d.saveUsers(slices.DeleteFunc(slices.Clone(d.users), func(x *User) bool { return x == u }))
}

func (d *DB) end(user string) {
	for k, s := range d.sessions {
		if s.User == user {
			delete(d.sessions, k)
		}
	}
	Save(filepath.Join(d.dir, "sessions.json"), d.sessions)
}

// ---------- passwords ----------

const aTime, aMem, aPar = 2, 19 * 1024, 1

func (d *DB) key(password string, salt []byte) []byte {
	d.argon <- struct{}{}
	defer func() { <-d.argon }()
	return argon2.IDKey([]byte(password), salt, aTime, aMem, aPar, 32)
}

// Hash changes a password into the form that Koppu stores.
func (d *DB) Hash(password string) (string, error) {
	if len([]rune(password)) < 8 {
		return "", ErrShort
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	e := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", aMem, aTime, aPar, e.EncodeToString(salt), e.EncodeToString(d.key(password, salt))), nil
}

func (d *DB) check(h, password string) bool {
	p := strings.Split(h, "$")
	if len(p) != 6 || p[3] != fmt.Sprintf("m=%d,t=%d,p=%d", aMem, aTime, aPar) {
		return false
	}
	salt, e1 := base64.RawStdEncoding.DecodeString(p[4])
	want, e2 := base64.RawStdEncoding.DecodeString(p[5])
	return e1 == nil && e2 == nil && subtle.ConstantTimeCompare(d.key(password, salt), want) == 1
}

// ---------- sessions ----------

// noHash is the hash of no password. The check runs also for an unknown name, so the
// time does not show if a name exists.
const noHash = "$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

// Guess checks a password. Each key, such as an address or a name, can fail 8 times
// in one minute.
func (d *DB) Guess(hash, password string, keys ...string) error {
	d.mu.Lock()
	for _, k := range keys {
		d.fails[k] = slices.DeleteFunc(d.fails[k], func(t time.Time) bool { return time.Since(t) > time.Minute })
		if len(d.fails[k]) >= 8 {
			d.mu.Unlock()
			return ErrSlow
		}
	}
	// Count first. Thus many requests at the same time cannot pass the limit.
	now := time.Now()
	for _, k := range keys {
		d.fails[k] = append(d.fails[k], now)
	}
	if len(d.fails) > 10000 {
		// Remove only the old attempts. If not, many attempts could reset the limit.
		maps.DeleteFunc(d.fails, func(_ string, t []time.Time) bool { return len(t) == 0 || time.Since(t[len(t)-1]) > time.Minute })
	}
	d.mu.Unlock()
	if !d.check(hash, password) {
		return ErrLogin
	}
	d.mu.Lock()
	for _, k := range keys {
		delete(d.fails, k)
	}
	d.mu.Unlock()
	return nil
}

// verify finds the user of a name and a password. from is the address of the client.
func (d *DB) verify(name, password, from string) (*User, error) {
	u, h := d.Find(name), noHash
	if u != nil {
		h = u.Hash
	}
	if err := d.Guess(h, password, "a:"+from, "n:"+strings.ToLower(name)); err != nil {
		return nil, err
	}
	if u == nil {
		return nil, ErrLogin
	}
	return u, nil
}

// Login checks the password and returns a new session token.
func (d *DB) Login(name, password, from string) (string, *User, error) {
	u, err := d.verify(name, password, from)
	if err != nil {
		return "", nil, err
	}
	t, err := d.NewSession(u)
	return t, u, err
}

// Basic is the login for a client that sends the password with each request. The slow
// check runs only one time in 10 minutes for the same password.
func (d *DB) Basic(name, password, from string) (*User, error) {
	if u := d.remembered(name, password, nil); u != nil {
		return u, nil
	}
	d.basic.Lock()
	defer d.basic.Unlock()
	// A client opens many connections. The first one can be complete now.
	if u := d.remembered(name, password, nil); u != nil {
		return u, nil
	}
	ok, err := d.verify(name, password, from)
	if err != nil {
		return nil, err
	}
	if u := d.remembered(name, password, ok); u != nil {
		return u, nil
	}
	return nil, ErrLogin
}

// remembered finds a login from before. If ok is the user of a login that was checked
// now, it adds that login.
func (d *DB) remembered(name, password string, ok *User) *User {
	d.mu.Lock()
	defer d.mu.Unlock()
	u := d.find(name)
	if u == nil {
		return nil
	}
	// The key has the stored hash in it, so a new password ends the old login.
	m := hmac.New(sha256.New, d.salt)
	fmt.Fprintf(m, "%s\x00%s\x00%s", u.Name, u.Hash, password)
	k := [32]byte(m.Sum(nil))
	if ok != nil && ok.Hash == u.Hash { // The password can change during the check.
		maps.DeleteFunc(d.known, func(_ [32]byte, end time.Time) bool { return time.Now().After(end) })
		d.known[k] = time.Now().Add(10 * time.Minute)
	}
	if time.Now().After(d.known[k]) {
		return nil
	}
	return u
}

func tokenKey(t string) string { h := sha256.Sum256([]byte(t)); return hex.EncodeToString(h[:]) }

func (d *DB) NewSession(u *User) (string, error) {
	t := rand.Text() + rand.Text()
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, s := range d.sessions {
		if time.Since(time.Unix(s.Seen, 0)) > sessionAge {
			delete(d.sessions, k)
		}
	}
	if u = d.find(u.Name); u == nil {
		return "", ErrUser
	}
	d.sessions[tokenKey(t)] = session{u.Name, time.Now().Unix(), tokenKey(u.Hash)[:16]}
	return t, Save(filepath.Join(d.dir, "sessions.json"), d.sessions)
}

// Session returns the user of a token, or nil.
func (d *DB) Session(token string) *User {
	if token == "" {
		return nil
	}
	k := tokenKey(token)
	d.mu.Lock()
	defer d.mu.Unlock()
	s, ok := d.sessions[k]
	if !ok || time.Since(time.Unix(s.Seen, 0)) > sessionAge {
		return nil
	}
	if time.Since(time.Unix(s.Seen, 0)) > 24*time.Hour {
		s.Seen = time.Now().Unix()
		d.sessions[k] = s
		Save(filepath.Join(d.dir, "sessions.json"), d.sessions)
	}
	u := d.find(s.User)
	if u == nil || s.Pass != tokenKey(u.Hash)[:16] {
		return nil
	}
	return u
}

func (d *DB) Logout(token string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.sessions, tokenKey(token))
	Save(filepath.Join(d.dir, "sessions.json"), d.sessions)
}
