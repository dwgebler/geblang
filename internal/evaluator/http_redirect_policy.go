package evaluator

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"geblang/internal/native"
)

const maxHTTPRedirects = 10

// redirectSafeHeaders survive a redirect that leaves the original origin; everything else may carry credentials.
var redirectSafeHeaders = map[string]bool{
	"Accept":          true,
	"Accept-Language": true,
	"Content-Type":    true,
	"Referer":         true,
	"User-Agent":      true,
}

func newHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout, CheckRedirect: safeRedirects}
}

// safeRedirects strips caller headers once any hop leaves the first request's origin or downgrades from https.
func safeRedirects(req *http.Request, via []*http.Request) error {
	if len(via) >= maxHTTPRedirects {
		return errors.New("stopped after 10 redirects")
	}
	req.URL.RawQuery = native.EncodeQuery(req.URL.RawQuery)
	origin := via[0].URL
	leaves := leavesOrigin(origin, req.URL)
	for _, hop := range via[1:] {
		leaves = leaves || leavesOrigin(origin, hop.URL)
	}
	if leaves {
		for name := range req.Header {
			if !redirectSafeHeaders[name] {
				req.Header.Del(name)
			}
		}
	}
	return nil
}

func leavesOrigin(origin, dest *url.URL) bool {
	if origin.Scheme == "https" && dest.Scheme != "https" {
		return true
	}
	if !strings.EqualFold(origin.Hostname(), dest.Hostname()) {
		return true
	}
	from, to := effectivePort(origin), effectivePort(dest)
	if from == to {
		return false
	}
	// An http-to-https upgrade on default ports stays on the same site.
	return !(origin.Scheme == "http" && from == "80" && dest.Scheme == "https" && to == "443")
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}
