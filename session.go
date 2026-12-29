package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
	"golang.org/x/sys/unix"
)

var validName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,47}$`)

type savedJar struct {
	Origin  string
	Entries []*http.Cookie
}
type session struct {
	savedJar
	jar               *cookiejar.Jar
	file              string
	lock              *os.File
	changed, overflow bool
}

func statePath() (string, error) {
	d := os.Getenv("YIAN_STATE_DIR")
	if d != "" {
		if !filepath.IsAbs(d) {
			return "", errors.New("YIAN_STATE_DIR must be absolute")
		}
		return d, nil
	}
	dir := os.Getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(dir) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(dir, "yian"), nil
}
func startSession(name string, u *url.URL) (*session, error) {
	jar, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	s := &session{jar: jar}
	if name == "" {
		return s, nil
	}
	if !validName.MatchString(name) {
		return nil, errors.New("invalid session name")
	}
	dir, err := statePath()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	var st unix.Stat_t
	if unix.Lstat(dir, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFDIR || st.Mode&0077 != 0 || int(st.Uid) != os.Geteuid() {
		return nil, errors.New("session directory must be private, owned by this user (0700)")
	}
	s.file = filepath.Join(dir, name+".json")
	s.lock, err = os.OpenFile(s.file+".lock", os.O_RDWR|os.O_CREATE|unix.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if unix.Flock(int(s.lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		s.lock.Close()
		return nil, errors.New("session busy")
	}
	ok := false
	defer func() {
		if !ok {
			s.lock.Close()
		}
	}()
	s.Origin = origin(u)
	f, err := os.OpenFile(s.file, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err == nil {
		defer f.Close()
		if st, e := f.Stat(); e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 {
			return nil, errors.New("insecure session file")
		}
		data, e := limited(f, 1<<20)
		if e != nil || json.Unmarshal(data, &s.savedJar) != nil || len(s.Entries) > 128 {
			return nil, errors.New("invalid session file")
		}
		if s.Origin != origin(u) {
			return nil, errors.New("session bound to a different origin")
		}
		now := time.Now()
		kept := s.Entries[:0]
		for _, c := range s.Entries {
			if c == nil {
				return nil, errors.New("invalid session cookie")
			}
			if c.MaxAge < 0 || (!c.Expires.IsZero() && !c.Expires.After(now)) || !cookieDomainOK(u, c.Domain) {
				s.changed = true
				continue
			}
			kept = append(kept, c)
		}
		s.Entries = kept
		jar.SetCookies(u, s.Entries)
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	ok = true
	return s, nil
}

// Use the same domain and public-suffix rules as the live jar. Check a
// neutral cookie so expiry, Secure and a non-matching path can't hide a
// valid deletion or a cookie that belongs to a different path.
func cookieDomainOK(u *url.URL, domain string) bool {
	if domain == "" {
		return true
	}
	probe, _ := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	probe.SetCookies(u, []*http.Cookie{{Name: "check", Value: "1", Domain: domain, Path: "/"}})
	return len(probe.Cookies(u)) != 0
}

func (s *session) Cookies(u *url.URL) []*http.Cookie {
	if s.Origin != "" && s.Origin != origin(u) {
		return nil
	}
	return s.jar.Cookies(u)
}
func (s *session) SetCookies(u *url.URL, cs []*http.Cookie) {
	if s.Origin != "" && s.Origin != origin(u) {
		return
	}
	for _, item := range cs {
		c := *item
		if len(c.Name)+len(c.Value)+len(c.Path)+len(c.Domain) > 4096 {
			continue
		}
		if c.Secure && u.Scheme != "https" {
			continue
		}
		if strings.HasPrefix(c.Name, "__Secure-") && !c.Secure {
			continue
		}
		if strings.HasPrefix(c.Name, "__Host-") && (!c.Secure || c.Domain != "" || c.Path != "/") {
			continue
		}
		if s.file != "" && !cookieDomainOK(u, c.Domain) {
			continue
		}
		s.jar.SetCookies(u, []*http.Cookie{&c})
		if s.file == "" {
			continue
		}
		// Keep the original cookie's path semantics across later invocations.
		if !strings.HasPrefix(c.Path, "/") {
			i := strings.LastIndex(u.Path, "/")
			c.Path = "/"
			if i > 0 {
				c.Path = u.Path[:i]
			}
		}
		now := time.Now()
		if c.MaxAge > 0 {
			c.Expires = now.Add(time.Duration(min(c.MaxAge, 400*86400)) * time.Second)
			c.MaxAge = 0
		}
		c.Raw = ""
		c.RawExpires = ""
		c.Unparsed = nil
		kept := s.Entries[:0]
		for _, prev := range s.Entries {
			if (!prev.Expires.IsZero() && !prev.Expires.After(now)) || (prev.Name == c.Name && prev.Path == c.Path && strings.EqualFold(strings.TrimPrefix(prev.Domain, "."), strings.TrimPrefix(c.Domain, "."))) {
				continue
			}
			kept = append(kept, prev)
		}
		s.Entries = kept
		if c.MaxAge >= 0 && (c.Expires.IsZero() || c.Expires.After(now)) {
			if len(s.Entries) < 128 {
				s.Entries = append(s.Entries, &c)
			} else {
				s.overflow = true
			}
		}
		s.changed = true
	}
}
func (s *session) finish() error {
	if s.file == "" {
		return nil
	}
	defer s.lock.Close()
	if !s.changed {
		return nil
	}
	data, err := json.Marshal(s.savedJar)
	if err != nil || len(data) > 1<<20 || s.overflow {
		return errors.New("session capacity exceeded")
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.file), ".yian-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), s.file)
}
