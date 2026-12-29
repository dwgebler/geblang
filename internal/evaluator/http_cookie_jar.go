package evaluator

import (
	"net/http"
	"net/http/cookiejar"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// cookieJarHandle backs one CookieJar value and is the jar its clients use, so clear reaches them too.
type cookieJarHandle struct {
	// id is the same in every value for this jar, so those values are equal.
	id    int64
	store atomic.Pointer[cookieStore]
}

// cookieStore gives the standard jar a token as each cookie's value, because the jar returns no other attributes.
type cookieStore struct {
	mu      sync.Mutex
	jar     *cookiejar.Jar
	cookies map[string]storedCookie
	next    int
	sweepAt int
}

type storedCookie struct {
	cookie  http.Cookie
	expires time.Time
}

func (e *Evaluator) newCookieJarHandle() *cookieJarHandle {
	h := &cookieJarHandle{id: e.newDataID()}
	h.clear()
	return h
}

func (h *cookieJarHandle) clear() {
	jar, _ := cookiejar.New(nil)
	h.store.Store(&cookieStore{jar: jar, cookies: map[string]storedCookie{}, sweepAt: 64})
}

func (h *cookieJarHandle) Cookies(u *url.URL) []*http.Cookie {
	found := h.listed(u)
	for i, c := range found {
		found[i] = &http.Cookie{Name: c.Name, Value: c.Value, Quoted: c.Quoted}
	}
	return found
}

// listed returns the cookies a request to u sends, with the attributes they were set with.
func (h *cookieJarHandle) listed(u *url.URL) []*http.Cookie {
	s := h.store.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	var found []*http.Cookie
	for _, sent := range s.jar.Cookies(u) {
		if stored, ok := s.cookies[sent.Value]; ok {
			found = append(found, &stored.cookie)
		}
	}
	return found
}

func (h *cookieJarHandle) SetCookies(u *url.URL, cookies []*http.Cookie) {
	if u.Scheme != "http" && u.Scheme != "https" {
		return
	}
	s := h.store.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range cookies {
		s.set(u, c)
	}
	if len(s.cookies) >= s.sweepAt {
		s.sweep()
	}
}

func (s *cookieStore) set(u *url.URL, c *http.Cookie) {
	stored := storedCookie{cookie: *c}
	stored.cookie.Domain = strings.ToLower(strings.TrimPrefix(c.Domain, "."))
	if _, err := netip.ParseAddr(u.Hostname()); err == nil {
		stored.cookie.Domain = ""
	}
	if !strings.HasPrefix(c.Path, "/") {
		stored.cookie.Path = defaultCookiePath(u.Path)
	}
	if c.MaxAge > 0 {
		stored.expires = time.Now().Add(time.Duration(c.MaxAge) * time.Second)
	} else if c.MaxAge == 0 {
		stored.expires = c.Expires
	}
	s.next++
	token := strconv.Itoa(s.next)
	sent := *c
	sent.Value = token

	// The jar alone knows which cookie a new one replaces and whether it is accepted.
	scope := &url.URL{Scheme: "https", Host: u.Host, Path: stored.cookie.Path}
	before := s.jar.Cookies(scope)
	s.jar.SetCookies(u, []*http.Cookie{&sent})
	held := map[string]bool{}
	for _, now := range s.jar.Cookies(scope) {
		held[now.Value] = true
	}
	for _, old := range before {
		if !held[old.Value] {
			delete(s.cookies, old.Value)
		}
	}
	if held[token] {
		s.cookies[token] = stored
	}
}

func (s *cookieStore) sweep() {
	for token, stored := range s.cookies {
		if stored.expired() {
			delete(s.cookies, token)
		}
	}
	s.sweepAt = 2*len(s.cookies) + 64
}

func (c storedCookie) expired() bool {
	return !c.expires.IsZero() && !c.expires.After(time.Now())
}

// defaultCookiePath is the default path of RFC 6265 section 5.1.4.
func defaultCookiePath(path string) string {
	end := strings.LastIndex(path, "/")
	if end <= 0 || path[0] != '/' {
		return "/"
	}
	return path[:end]
}
