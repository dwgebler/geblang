package evaluator

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"sort"
	"strings"
	"sync"
)

const (
	webNoncePlaceholder = "{nonce}"
	webNonceRequestKey  = "_cspNonce"
	webPolicySwitchKey  = "_headerPolicy"
)

type webPolicyHeader struct {
	name      string
	lower     string
	parts     []string
	httpsOnly bool
}

type webHeaderSet struct {
	headers []webPolicyHeader
	nonce   bool
}

type webPolicyPrefix struct {
	prefix string
	set    *webHeaderSet
}

type webHeaderPolicy struct {
	def      *webHeaderSet
	prefixes []webPolicyPrefix
	exact    map[string]*webHeaderSet
}

type webHeaderRun struct {
	policy   *webHeaderPolicy
	set      *webHeaderSet
	nonce    string
	resolved bool
}

func (e *Evaluator) webHeaderPolicy(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects app and policy", call.Callee.String())
	}
	app, err := e.webApp(args[0])
	if err != nil {
		return nil, err
	}
	policy, err := parseWebHeaderPolicy(args[1])
	if err != nil {
		return nil, err
	}
	app.mu.Lock()
	app.headerPolicy = policy
	app.mu.Unlock()
	return runtime.Null{}, nil
}

func parseWebHeaderPolicy(value runtime.Value) (*webHeaderPolicy, error) {
	spec, ok := value.(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("web.headerPolicy policy must be dict")
	}
	var defaults, routes runtime.Value
	var badKey error
	spec.ForEachEntry(func(_ string, item runtime.DictEntry) bool {
		key, _ := item.Key.(runtime.String)
		switch key.Value {
		case "default":
			defaults = item.Value
		case "routes":
			routes = item.Value
		default:
			badKey = native.OptionValueError("web.headerPolicy unknown key %q (known: default, routes)", item.Key.Inspect())
			return false
		}
		return true
	})
	if badKey != nil {
		return nil, badKey
	}
	base := []webPolicyHeader{}
	if defaults != nil {
		if _, isNull := defaults.(runtime.Null); !isNull {
			merged, err := mergeWebHeaderSet(nil, defaults, "default", false)
			if err != nil {
				return nil, err
			}
			base = merged
		}
	}
	policy := &webHeaderPolicy{def: newWebHeaderSet(base), exact: map[string]*webHeaderSet{}}
	if routes == nil {
		return policy, nil
	}
	if _, isNull := routes.(runtime.Null); isNull {
		return policy, nil
	}
	table, ok := routes.(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("web.headerPolicy routes must be dict")
	}
	var routeErr error
	table.ForEachEntry(func(_ string, item runtime.DictEntry) bool {
		key, ok := item.Key.(runtime.String)
		if !ok {
			routeErr = native.OptionValueError("web.headerPolicy route keys must be strings")
			return false
		}
		where := "routes[" + key.Value + "]"
		merged, err := mergeWebHeaderSet(base, item.Value, where, true)
		if err != nil {
			routeErr = err
			return false
		}
		set := newWebHeaderSet(merged)
		if strings.HasPrefix(key.Value, "/") {
			policy.prefixes = append(policy.prefixes, webPolicyPrefix{prefix: normalWebPolicyPath(key.Value), set: set})
			return true
		}
		method, path, found := strings.Cut(key.Value, " ")
		if !found || method == "" || !validHTTPToken(method) || !strings.HasPrefix(path, "/") {
			routeErr = native.OptionValueError("web.headerPolicy route key %q must be a path prefix such as \"/admin\" or a route such as \"GET /users/:id\"", key.Value)
			return false
		}
		policy.exact[webExactPolicyKey(method, path)] = set
		return true
	})
	if routeErr != nil {
		return nil, routeErr
	}
	sort.SliceStable(policy.prefixes, func(i, j int) bool {
		return len(policy.prefixes[i].prefix) > len(policy.prefixes[j].prefix)
	})
	return policy, nil
}

func mergeWebHeaderSet(base []webPolicyHeader, value runtime.Value, where string, allowNull bool) ([]webPolicyHeader, error) {
	set, ok := value.(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("web.headerPolicy %s must be dict", where)
	}
	out := append([]webPolicyHeader(nil), base...)
	var err error
	set.ForEachEntry(func(_ string, item runtime.DictEntry) bool {
		key, ok := item.Key.(runtime.String)
		if !ok || !validHTTPToken(key.Value) {
			err = native.OptionValueError("web.headerPolicy %s has an invalid header name %s", where, item.Key.Inspect())
			return false
		}
		lower := strings.ToLower(key.Value)
		at := -1
		for i := range out {
			if out[i].lower == lower {
				at = i
				break
			}
		}
		if _, isNull := item.Value.(runtime.Null); isNull {
			if !allowNull {
				err = native.OptionValueError("web.headerPolicy %s header %q must be text or dict", where, key.Value)
				return false
			}
			if at >= 0 {
				out = append(out[:at], out[at+1:]...)
			}
			return true
		}
		header, parseErr := parseWebPolicyHeader(key.Value, item.Value, where)
		if parseErr != nil {
			err = parseErr
			return false
		}
		if at >= 0 {
			out[at] = header
		} else {
			out = append(out, header)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func parseWebPolicyHeader(name string, value runtime.Value, where string) (webPolicyHeader, error) {
	header := webPolicyHeader{name: name, lower: strings.ToLower(name)}
	text := ""
	switch v := value.(type) {
	case runtime.String:
		text = v.Value
	case runtime.Dict:
		var err error
		hasValue := false
		v.ForEachEntry(func(_ string, item runtime.DictEntry) bool {
			key, _ := item.Key.(runtime.String)
			switch key.Value {
			case "value":
				s, ok := item.Value.(runtime.String)
				if !ok {
					err = native.OptionValueError("web.headerPolicy %s header %q value must be string", where, name)
					return false
				}
				text, hasValue = s.Value, true
			case "httpsOnly":
				b, ok := item.Value.(runtime.Bool)
				if !ok {
					err = native.OptionValueError("web.headerPolicy %s header %q httpsOnly must be bool", where, name)
					return false
				}
				header.httpsOnly = b.Value
			default:
				err = native.OptionValueError("web.headerPolicy %s header %q has unknown key %s (known: value, httpsOnly)", where, name, item.Key.Inspect())
				return false
			}
			return true
		})
		if err != nil {
			return header, err
		}
		if !hasValue {
			return header, native.OptionValueError("web.headerPolicy %s header %q needs a value", where, name)
		}
	default:
		return header, native.OptionValueError("web.headerPolicy %s header %q must be text or dict", where, name)
	}
	if strings.ContainsAny(text, "\r\n\x00") {
		return header, native.OptionValueError("web.headerPolicy %s header %q value must not contain CR, LF or NUL", where, name)
	}
	header.parts = strings.Split(text, webNoncePlaceholder)
	return header, nil
}

func newWebHeaderSet(headers []webPolicyHeader) *webHeaderSet {
	set := &webHeaderSet{headers: headers}
	for _, h := range headers {
		if len(h.parts) > 1 {
			set.nonce = true
		}
	}
	return set
}

func validHTTPToken(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		if !strings.ContainsRune("!#$%&'*+-.^_`|~", rune(c)) {
			return false
		}
	}
	return true
}

func normalWebPolicyPath(path string) string {
	return "/" + strings.Trim(path, "/")
}

func webExactPolicyKey(method, path string) string {
	return strings.ToUpper(method) + " " + normalWebPolicyPath(path)
}

func (p *webHeaderPolicy) prefixSet(path string) *webHeaderSet {
	if len(p.prefixes) == 0 {
		return p.def
	}
	path = normalWebPolicyPath(path)
	for _, entry := range p.prefixes {
		if entry.prefix == "/" || path == entry.prefix || strings.HasPrefix(path, entry.prefix+"/") {
			return entry.set
		}
	}
	return p.def
}

// Nonces are cut from a pooled block so each request avoids its own getrandom call.
var webNoncePool struct {
	sync.Mutex
	buf [4096]byte
	off int
}

func mintWebNonce() string {
	var raw [16]byte
	webNoncePool.Lock()
	if webNoncePool.off == 0 || webNoncePool.off+len(raw) > len(webNoncePool.buf) {
		_, _ = rand.Read(webNoncePool.buf[:])
		webNoncePool.off = 0
	}
	copy(raw[:], webNoncePool.buf[webNoncePool.off:])
	webNoncePool.off += len(raw)
	webNoncePool.Unlock()
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

// The nonce goes on the request before middleware runs so before-middleware can use it.
func startWebHeaderRun(policy *webHeaderPolicy, request runtime.Dict) *webHeaderRun {
	path, _ := dictStringField(request, "path")
	run := &webHeaderRun{policy: policy, set: policy.prefixSet(path)}
	if run.set.nonce {
		run.nonce = mintWebNonce()
		putDictV(request, webNonceRequestKey, runtime.String{Value: run.nonce})
	}
	return run
}

// A route entry may need a nonce the prefix set did not, so it is minted here for the handler.
func (r *webHeaderRun) routeMatched(route webRoute) string {
	r.resolved = true
	set, ok := r.policy.exact[webExactPolicyKey(route.method, route.path)]
	if !ok {
		return ""
	}
	r.set = set
	if set.nonce && r.nonce == "" {
		r.nonce = mintWebNonce()
		return r.nonce
	}
	return ""
}

func (r *webHeaderRun) apply(request runtime.Dict, response runtime.Value) runtime.Value {
	if v, ok := dictField(request, webPolicySwitchKey); ok {
		if b, ok := v.(runtime.Bool); ok && !b.Value {
			return response
		}
	}
	if r.set.nonce && r.nonce == "" {
		r.nonce = mintWebNonce()
	}
	out, ok := response.(runtime.Dict)
	if !ok || len(r.set.headers) == 0 {
		return response
	}
	var headers runtime.Dict
	switch v, _ := dictField(out, "headers"); h := v.(type) {
	case nil, runtime.Null:
		headers = runtime.NewDict()
	case runtime.Dict:
		headers = h
	default:
		return response
	}
	names := make([]string, 0, 8)
	headers.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		if key, ok := entry.Key.(runtime.String); ok {
			names = append(names, key.Value)
		}
		return true
	})
	scheme, _ := dictStringField(request, "scheme")
	https := strings.EqualFold(scheme, "https")
	var added runtime.Dict
	changed := false
	for _, h := range r.set.headers {
		if (h.httpsOnly && !https) || webHeaderPresent(names, h.name) {
			continue
		}
		if !changed {
			added, changed = orderedDictCopy(headers), true
		}
		putDictV(added, h.name, runtime.String{Value: strings.Join(h.parts, r.nonce)})
	}
	if !changed {
		return response
	}
	result := orderedDictCopy(out)
	putDictV(result, "headers", added)
	return result
}

func webHeaderPresent(names []string, name string) bool {
	for _, n := range names {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

func orderedDictCopy(d runtime.Dict) runtime.Dict {
	out := runtime.NewDictHint(d.Len() + 5)
	d.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
		out.PutEntry(key, entry)
		return true
	})
	return out
}
