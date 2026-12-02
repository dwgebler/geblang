package evaluator

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"testing"
)

func TestLeavesOrigin(t *testing.T) {
	cases := []struct {
		from, to string
		leaves   bool
	}{
		{"https://a.example/x", "https://a.example/y", false},
		{"https://a.example/x", "https://A.example:443/y", false},
		{"https://a.example/x", "http://a.example/y", true},
		{"http://a.example/x", "https://a.example/y", false},
		{"http://a.example:8080/x", "https://a.example/y", true},
		{"https://a.example/x", "https://b.example/y", true},
		{"https://a.example/x", "https://sub.a.example/y", true},
		{"http://127.0.0.1:1000/", "http://127.0.0.1:2000/", true},
	}
	for _, c := range cases {
		from, _ := url.Parse(c.from)
		to, _ := url.Parse(c.to)
		if got := leavesOrigin(from, to); got != c.leaves {
			t.Errorf("leavesOrigin(%s, %s) = %v, want %v", c.from, c.to, got, c.leaves)
		}
	}
}

func headerNames(r *http.Request) string {
	var names []string
	for name := range r.Header {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// An https -> http redirect on the same host must not forward credentials, and a 307 keeps its body and Content-Type.
func TestSafeRedirectsStripOnSchemeDowngrade(t *testing.T) {
	var seen, body string
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = headerNames(r)
		b, _ := io.ReadAll(r.Body)
		body = string(b)
	}))
	defer plain.Close()
	secure := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+"/landing", http.StatusTemporaryRedirect)
	}))
	defer secure.Close()
	client := secure.Client()
	client.CheckRedirect = safeRedirects
	req, _ := http.NewRequest("POST", secure.URL, strings.NewReader("payload"))
	for name, value := range map[string]string{"Authorization": "Bearer s", "Cookie": "sid=1", "Proxy-Authorization": "Basic x", "X-Api-Key": "k", "Accept": "text/plain", "Content-Type": "text/plain", "User-Agent": "probe"} {
		req.Header.Set(name, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if seen != "Accept,Accept-Encoding,Content-Length,Content-Type,User-Agent" {
		t.Fatalf("downgraded redirect forwarded %q", seen)
	}
	if body != "payload" {
		t.Fatalf("307 body = %q", body)
	}
}

func TestSafeRedirectsLimit(t *testing.T) {
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, server.URL+"/again", http.StatusFound)
	}))
	defer server.Close()
	_, err := newHTTPClient(0).Get(server.URL)
	if err == nil || !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Fatalf("err = %v", err)
	}
}
