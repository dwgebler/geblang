package evaluator

import (
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sync/atomic"
)

// cookieJarHandle backs one CookieJar value and is the jar its clients use, so clear reaches them too.
type cookieJarHandle struct {
	// id is the same in every value for this jar, so those values are equal.
	id  int64
	jar atomic.Pointer[cookiejar.Jar]
}

func (e *Evaluator) newCookieJarHandle() *cookieJarHandle {
	h := &cookieJarHandle{id: e.newDataID()}
	h.clear()
	return h
}

func (h *cookieJarHandle) clear() {
	jar, _ := cookiejar.New(nil)
	h.jar.Store(jar)
}

func (h *cookieJarHandle) Cookies(u *url.URL) []*http.Cookie { return h.jar.Load().Cookies(u) }

func (h *cookieJarHandle) SetCookies(u *url.URL, cookies []*http.Cookie) {
	h.jar.Load().SetCookies(u, cookies)
}
