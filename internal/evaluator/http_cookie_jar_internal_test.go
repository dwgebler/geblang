package evaluator

import (
	"fmt"
	"math/rand"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"testing"
	"time"
)

// Every cookie the standard jar sends must be listed with the attributes of the Set-Cookie that stored it.
func TestCookieJarListsAttributesOfTheCookiesItSends(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	pick := func(from ...string) string { return from[rng.Intn(len(from))] }
	address := func() *url.URL {
		u, err := url.Parse(pick("http", "https", "https", "ftp") + "://" + pick("a.test", "www.a.test", "x.www.a.test", "WWW.a.test:8080", "127.0.0.1", "[::1]:80", "[::1]", "bücher.test", "localhost", "app.localhost", "api.localhost") + pick("", "/", "/p", "/p/", "/p/q", "/pq"))
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	for round := range 300 {
		handle := &cookieJarHandle{}
		handle.clear()
		standard, _ := cookiejar.New(nil)
		set := map[string]*http.Cookie{}
		for step := range 40 {
			u := address()
			c := &http.Cookie{
				Name: pick("s", "t"), Value: fmt.Sprint(step), Path: pick("", "/", "/p", "/p/", "bad"),
				Domain: pick("", "", "a.test", ".www.A.test", "other.test", ".", "127.0.0.1", "localhost", "test", "::1"),
				Secure: rng.Intn(2) == 0, HttpOnly: rng.Intn(2) == 0, MaxAge: rng.Intn(4) - 1,
			}
			if c.MaxAge > 0 {
				c.MaxAge = 3600
			}
			set[c.Value] = c
			handle.SetCookies(u, []*http.Cookie{c})
			standard.SetCookies(u, []*http.Cookie{c})

			at := address()
			want, got, sent := standard.Cookies(at), handle.listed(at), handle.Cookies(at)
			if len(want) != len(got) || fmt.Sprint(sent) != fmt.Sprint(want) {
				t.Fatalf("round %d: %s: listed %d cookies, the jar sends %d", round, at, len(got), len(want))
			}
			for i, g := range got {
				original := set[want[i].Value]
				if g.Name != want[i].Name || g.Value != want[i].Value || g.Secure != original.Secure || g.HttpOnly != original.HttpOnly || g.Path == "" {
					t.Fatalf("round %d: %s: listed %+v for %+v", round, at, g, original)
				}
			}
		}
	}
}

func TestCookieJarForgetsReplacedAndRefusedCookies(t *testing.T) {
	handle := &cookieJarHandle{}
	handle.clear()
	u := &url.URL{Scheme: "https", Host: "a.test", Path: "/"}

	for i := range 500 {
		tenant := &url.URL{Scheme: "https", Host: fmt.Sprintf("t%d.shop.test", i), Path: "/"}
		handle.SetCookies(tenant, []*http.Cookie{{Name: "sid", Value: "x", Domain: "shop.test"}, {Name: "sid", Value: "y", Domain: "other.test"}})
		handle.SetCookies(u, []*http.Cookie{{Name: "session", Value: fmt.Sprint(i)}})
	}

	if got := handle.listed(u); len(got) != 1 || got[0].Value != "499" {
		t.Fatalf("listed %v, want only the last session cookie", got)
	}
	if kept := len(handle.store.Load().cookies); kept != 2 {
		t.Fatalf("the jar holds %d records, want 2", kept)
	}
}

func TestCookieJarForgetsExpiredCookies(t *testing.T) {
	handle := &cookieJarHandle{}
	handle.clear()
	fill := func(name string, count int) {
		for i := range count {
			u := &url.URL{Scheme: "https", Host: fmt.Sprintf("%s%d.test", name, i), Path: "/"}
			handle.SetCookies(u, []*http.Cookie{{Name: name, Value: "x", MaxAge: 3600}})
		}
	}
	fill("old", 1000)
	s := handle.store.Load()
	for token, stored := range s.cookies {
		stored.expires = time.Unix(1, 0)
		s.cookies[token] = stored
	}

	fill("new", 1200)

	if kept := len(s.cookies); kept != 1200 {
		t.Fatalf("the jar holds %d records, want the 1200 current ones", kept)
	}
}
