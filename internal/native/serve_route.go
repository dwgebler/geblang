package native

import (
	"net/url"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
)

// ServeRoutes is the page set of a `geblang serve` document root; a route ending in / is a folder's index page.
type ServeRoutes struct {
	root  string
	pages map[string]int
	wants []bool
}

// ServeRoute is the outcome for one request path: Kind is "file", "page", "index", "redirect" or "notFound".
type ServeRoute struct {
	Kind     string
	File     string
	Route    string
	PathInfo string
	Location string
	Page     int
	Request  bool
}

var serveRoutes atomic.Pointer[ServeRoutes]

// NewServeRoutes numbers routes in order; wants[i] reports whether route i's handler takes a Request.
func NewServeRoutes(root string, routes []string, wants []bool) (*ServeRoutes, error) {
	real, err := RealPath(root)
	if err != nil {
		return nil, err
	}
	r := &ServeRoutes{root: real, pages: map[string]int{}, wants: wants}
	for i, route := range routes {
		r.pages[route] = i
	}
	return r, nil
}

func (r *ServeRoutes) page(kind, route, pathInfo string) ServeRoute {
	n := r.pages[route]
	return ServeRoute{Kind: kind, Route: route, PathInfo: pathInfo, Page: n, Request: n < len(r.wants) && r.wants[n]}
}

func (r *ServeRoutes) has(route string) bool {
	_, ok := r.pages[route]
	return ok
}

func SetServeRoutes(r *ServeRoutes) { serveRoutes.Store(r) }

func CurrentServeRoutes() *ServeRoutes { return serveRoutes.Load() }

// contained resolves target and returns it only when the file actually opened is inside the root and not private.
func (r *ServeRoutes) contained(target string) string {
	real, err := RealPath(target)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(r.root, real)
	if err != nil {
		return ""
	}
	if rel == "." {
		return real
	}
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".") {
			return ""
		}
	}
	return real
}

// throughLinkCycle reports whether the path enters a linked folder that LinkCycles refuses.
func (r *ServeRoutes) throughLinkCycle(segments []string) bool {
	cur := r.root
	var expanding []string
	for _, s := range segments {
		next := filepath.Join(cur, s)
		fi, err := os.Lstat(next)
		if err != nil {
			return true
		}
		if fi.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
			if real, err := RealPath(next); err == nil {
				if st, err := os.Stat(real); err == nil && st.IsDir() {
					if LinkCycles(real, cur, expanding) {
						return true
					}
					expanding = append(expanding, real)
				}
			}
		}
		cur = next
	}
	return false
}

// NeverServed reports whether a document root never sends the file at path: page sources and project manifests.
func NeverServed(path string) bool {
	base := filepath.Base(path)
	if strings.EqualFold(filepath.Ext(base), ".gb") {
		return true
	}
	for _, name := range []string{"geblang.yaml", "geblang.yml", "geblang.json", "geblang.lock"} {
		if strings.EqualFold(base, name) {
			return true
		}
	}
	return false
}

// LinkCycles reports whether a link in parent to the folder target leads back into a folder being walked.
func LinkCycles(target, parent string, expanding []string) bool {
	if slices.Contains(expanding, target) {
		return true
	}
	realParent, err := RealPath(parent)
	if err != nil {
		return true
	}
	rel, err := filepath.Rel(target, realParent)
	return err != nil || !(rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (r *ServeRoutes) Route(path, query string) ServeRoute {
	if cleaned := pathpkg.Clean("/" + path); cleaned != "/" && strings.HasSuffix(path, "/") {
		path = cleaned + "/"
	} else {
		path = cleaned
	}
	var segments []string
	for _, s := range strings.Split(path, "/") {
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "_") || strings.HasPrefix(s, ".") {
			return ServeRoute{Kind: "notFound"}
		}
		segments = append(segments, s)
	}
	slash := strings.HasSuffix(path, "/")
	rel := strings.Join(segments, "/")
	target := r.root
	var info os.FileInfo
	if rel == "" {
		info, _ = os.Stat(target)
	} else {
		target = filepath.Join(r.root, filepath.FromSlash(rel))
		// Most page paths name nothing on disk; resolve symlinks only for what exists.
		lexical := target
		if info, _ = os.Stat(target); info == nil {
			target = ""
		} else if target = r.contained(target); target == "" || (target != lexical && r.throughLinkCycle(segments)) {
			target, info = "", nil
		}
	}
	if info != nil && info.Mode().IsRegular() && !slash && !NeverServed(target) {
		return ServeRoute{Kind: "file", File: target}
	}
	folder := "/"
	if rel != "" {
		folder = "/" + rel + "/"
	}
	if r.has(folder) || (info != nil && info.IsDir()) {
		if !slash {
			location := (&url.URL{Path: folder}).EscapedPath()
			if query != "" {
				location += "?" + query
			}
			return ServeRoute{Kind: "redirect", Location: location}
		}
		if r.has(folder) {
			return r.page("index", folder, "")
		}
		if index := r.contained(filepath.Join(target, "index.html")); index != "" {
			if st, err := os.Stat(index); err == nil && st.Mode().IsRegular() {
				return ServeRoute{Kind: "file", File: index}
			}
		}
		return ServeRoute{Kind: "notFound"}
	}
	for n := len(segments); n >= 1; n-- {
		prefix := "/" + strings.Join(segments[:n], "/")
		if !r.has(prefix) {
			continue
		}
		info := ""
		if n < len(segments) {
			info = "/" + strings.Join(segments[n:], "/")
			if slash {
				info += "/"
			}
		} else if slash {
			info = "/"
		}
		return r.page("page", prefix, info)
	}
	return ServeRoute{Kind: "notFound"}
}
