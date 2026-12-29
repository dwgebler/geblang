package transpilert

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	pathlib "path"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// URLValue mirrors the interpreter's runtime.URLValue: it stores the raw URL
// string and re-parses on each method call (net/url, stdlib) so --native
// matches byte-for-byte. It backs url.URL(string|dict) and its chained methods.
type URLValue struct{ raw string }

// NewURL backs url.URL(arg): arg is a string (parsed) or a parts dict (built).
func NewURL(arg any) *URLValue {
	if s, ok := arg.(string); ok {
		parsed, err := url.Parse(s)
		if err != nil {
			panic(NewError("RuntimeError", "url.URL: "+err.Error()))
		}
		requireASCIIHost(parsed, "url.URL")
		parsed.RawQuery = encodeQuery(parsed.RawQuery)
		keepSpaces(parsed, s)
		return &URLValue{raw: parsed.String()}
	}
	if _, _, ok := urlStringKeyDict(arg); ok {
		return &URLValue{raw: urlBuildString(arg, "url.URL")}
	}
	panic(NewError("RuntimeError", "url.URL expects string or dict"))
}

// URLStringify backs url.stringify(dict): builds a URL string from a parts dict.
func URLStringify(parts any) string { return urlBuildString(parts, "url.stringify") }

// requireASCIIHost refuses a host the interpreter converts with IDNA tables this standard-library-only package lacks.
func requireASCIIHost(u *url.URL, label string) {
	host := u.Hostname()
	if strings.Contains(host, ":") || strings.IndexFunc(host, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
		return
	}
	panic(NewError("ValueError", label+": a native build cannot convert the international host name \""+host+"\"; write it in its xn-- form"))
}

// encodeQuery matches the interpreter's native.EncodeQuery.
func encodeQuery(query string) string {
	unsafe := func(r rune) bool { return r <= ' ' || r >= 0x7f || r == '"' || r == '<' || r == '>' }
	if strings.IndexFunc(query, unsafe) < 0 {
		return query
	}
	var out strings.Builder
	for i := range len(query) {
		if c := query[i]; unsafe(rune(c)) {
			fmt.Fprintf(&out, "%%%02X", c)
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}

// normalizeQuery matches the interpreter's native.normalizeQuery.
func normalizeQuery(u *url.URL) string {
	values := url.Values{}
	var kept []string
	for _, part := range strings.Split(u.RawQuery, "&") {
		parsed, err := parsePairs(u, part)
		if err != nil {
			kept = append(kept, part)
		}
		for key, list := range parsed {
			values[key] = append(values[key], list...)
		}
	}
	if len(values) > 0 {
		kept = append([]string{encodePairs(u, values)}, kept...)
	}
	return strings.Join(kept, "&")
}

func (u *URLValue) parse(method string) *url.URL {
	parsed, err := url.Parse(u.raw)
	if err != nil {
		panic(NewError("RuntimeError", "url.URL."+method+": "+err.Error()))
	}
	return parsed
}

func (u *URLValue) ToString() string { return u.parse("toString").String() }

func (u *URLValue) ToDict() *OrderedDict[string, any] { return urlPartsDict(u.parse("toDict")) }

func (u *URLValue) Scheme() string { return u.parse("scheme").Scheme }

func (u *URLValue) Host() string { return u.parse("host").Hostname() }

func (u *URLValue) Port() string { return u.parse("port").Port() }

func (u *URLValue) Username() *string {
	user := u.parse("username").User
	if user == nil {
		return nil
	}
	name := user.Username()
	return &name
}

func (u *URLValue) Password() *string {
	password, ok := u.parse("password").User.Password()
	if !ok {
		return nil
	}
	return &password
}

func (u *URLValue) Path() string { return pathOf(u.parse("path")) }

func (u *URLValue) Query() *OrderedDict[string, any] { return urlQueryDict(queryOf(u.parse("query"))) }

func (u *URLValue) Fragment() string { return u.parse("fragment").Fragment }

func (u *URLValue) WithScheme(s string) *URLValue {
	p := u.parse("withScheme")
	p.Scheme = s
	return &URLValue{raw: p.String()}
}

func (u *URLValue) WithHost(s string) *URLValue {
	p := u.parse("withHost")
	p.Host = bracketIPv6(s)
	requireASCIIHost(p, "url.URL.withHost")
	return &URLValue{raw: p.String()}
}

func (u *URLValue) WithPath(s string) *URLValue {
	p := u.parse("withPath")
	setPath(p, s)
	return &URLValue{raw: p.String()}
}

func (u *URLValue) WithQuery(arg any) *URLValue {
	p := u.parse("withQuery")
	switch v := arg.(type) {
	case string:
		p.RawQuery = encodeQuery(strings.TrimPrefix(v, "?"))
	default:
		p.RawQuery = encodePairs(p, urlQueryValues(v))
	}
	return &URLValue{raw: p.String()}
}

func (u *URLValue) WithFragment(s string) *URLValue {
	p := u.parse("withFragment")
	p.Fragment = s
	return &URLValue{raw: p.String()}
}

func (u *URLValue) Resolve(arg any) *URLValue {
	p := u.parse("resolve")
	ref := urlFromArg(arg)
	return &URLValue{raw: p.ResolveReference(ref).String()}
}

func (u *URLValue) Normalize() *URLValue {
	p := u.parse("normalize")
	p.Path = pathlib.Clean(p.Path)
	if p.Path == "." {
		p.Path = ""
	}
	p.RawQuery = normalizeQuery(p)
	return &URLValue{raw: p.String()}
}

func urlFromArg(arg any) *url.URL {
	var raw string
	switch v := arg.(type) {
	case *URLValue:
		raw = v.raw
	case string:
		raw = v
	default:
		panic(NewError("RuntimeError", "url.URL.resolve: value must be url.URL or string"))
	}
	ref, err := url.Parse(raw)
	if err != nil {
		panic(NewError("RuntimeError", "url.URL.resolve: "+err.Error()))
	}
	requireASCIIHost(ref, "url.URL.resolve")
	ref.RawQuery = encodeQuery(ref.RawQuery)
	keepSpaces(ref, raw)
	return ref
}

// urlPartsDict matches the interpreter's toDict: keys inserted sorted (the
// interpreter's nil-Order dict renders keys alphabetically).
func urlPartsDict(parsed *url.URL) *OrderedDict[string, any] {
	parts := map[string]any{
		"scheme":   parsed.Scheme,
		"host":     parsed.Hostname(),
		"port":     parsed.Port(),
		"path":     pathOf(parsed),
		"fragment": parsed.Fragment,
		"query":    urlQueryDict(queryOf(parsed)),
	}
	if parsed.User != nil {
		parts["username"] = parsed.User.Username()
		if password, ok := parsed.User.Password(); ok {
			parts["password"] = password
		}
	}
	keys := make([]string, 0, len(parts))
	for k := range parts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	d := NewOrderedDict[string, any]()
	for _, k := range keys {
		d.Set(k, parts[k])
	}
	return d
}

// urlBuildString builds a URL string from a parts dict, mirroring the
// interpreter's buildURLString (scheme/host/port/path/query/fragment).
func urlBuildString(parts any, label string) string {
	_, get, _ := urlStringKeyDict(parts)
	text := map[string]string{}
	for _, key := range []string{"scheme", "username", "password", "host", "port", "path", "fragment"} {
		value, _ := get(key)
		switch value := value.(type) {
		case nil:
		case string:
			text[key] = value
		default:
			if key != "port" {
				panic(NewError("ValueError", label+": "+key+" must be a string"))
			}
			port, err := strconv.Atoi(Show(value))
			if gbTypeName(value) != "int" || err != nil || port < 0 || port > 65535 {
				panic(NewError("ValueError", label+": port must be a string or an int from 0 to 65535"))
			}
			text[key] = strconv.Itoa(port)
		}
	}
	u := url.URL{Scheme: text["scheme"], Fragment: text["fragment"]}
	host := bracketIPv6(text["host"])
	port := text["port"]
	if host != "" && port != "" {
		u.Host = host + ":" + port
	} else {
		u.Host = host
	}
	username, hasUsername := text["username"]
	password, hasPassword := text["password"]
	if hasPassword {
		u.User = url.UserPassword(username, password)
	} else if hasUsername {
		u.User = url.User(username)
	}
	setPath(&u, text["path"])
	if q, ok := get("query"); ok && q != nil {
		query, err := urlQueryPairs(q)
		if err != nil {
			panic(NewError("ValueError", label+": "+err.Error()))
		}
		u.RawQuery = encodePairs(&u, query)
	}
	requireASCIIHost(&u, label)
	return u.String()
}

// urlStringKeyDict extracts (keys, getter) from a dict whatever the types of its literal.
func urlStringKeyDict(arg any) ([]any, func(any) (any, bool), bool) {
	d, ok := arg.(AnyDict)
	if !ok {
		return nil, nil, false
	}
	return d.AnyKeys(), func(k any) (any, bool) { v, ok := d.AnyGet(k); return unwrapNullable(v), ok }, true
}

// unwrapNullable gives the value behind a nullable result such as Username, nil for null.
func unwrapNullable(v any) any {
	switch p := v.(type) {
	case *string:
		if p != nil {
			return *p
		}
		return nil
	case *int64:
		if p != nil {
			return *p
		}
		return nil
	case *Int:
		if p != nil {
			return *p
		}
		return nil
	case AnyDict, AnyList:
		if reflect.ValueOf(p).IsNil() {
			return nil
		}
	}
	return v
}

// setPath stores a path such as the one in mailto:ada@example.com as written, because no // may come before it.
func setPath(u *url.URL, path string) {
	u.Opaque, u.Path, u.RawPath = "", path, ""
	if hasNoSlashes(u) {
		u.Path = ""
		u.Opaque = strings.NewReplacer("?", "%3F", "#", "%23").Replace(encodeQuery(path))
	}
}

// hasNoSlashes reports an address such as mailto:ada@example.com or mailto:?subject=hi.
func hasNoSlashes(u *url.URL) bool {
	switch u.Scheme {
	case "", "http", "https", "ws", "wss", "ftp", "file":
		return u.Opaque != ""
	}
	return u.Opaque != "" || u.Host == "" && u.User == nil && !strings.HasPrefix(u.Path, "/")
}

func pathOf(u *url.URL) string {
	if u.Opaque != "" {
		return u.Opaque
	}
	return u.Path
}

// encodePairs writes a space as %20 in an address without //, where + means itself.
func encodePairs(u *url.URL, values url.Values) string {
	if !hasNoSlashes(u) {
		return values.Encode()
	}
	return strings.ReplaceAll(values.Encode(), "+", "%20")
}

func parsePairs(u *url.URL, query string) (url.Values, error) {
	if hasNoSlashes(u) {
		query = strings.ReplaceAll(query, "+", "%2B")
	}
	return url.ParseQuery(query)
}

// keepSpaces rewrites the + of an address such as app://?q=a+b as %20, because String drops its empty // and + then means itself.
func keepSpaces(u *url.URL, raw string) {
	if hasNoSlashes(u) && strings.HasPrefix(raw[strings.IndexByte(raw, ':')+1:], "//") {
		u.RawQuery = strings.ReplaceAll(u.RawQuery, "+", "%20")
	}
}

func queryOf(u *url.URL) url.Values {
	values, _ := parsePairs(u, u.RawQuery)
	return values
}

// bracketIPv6 adds the brackets an address needs around an IPv6 host.
func bracketIPv6(host string) string {
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		return "[" + host + "]"
	}
	return host
}

func urlQueryValues(arg any) url.Values {
	query, err := urlQueryPairs(arg)
	if err != nil {
		panic(NewError("RuntimeError", "url.URL: "+err.Error()))
	}
	return query
}

func urlQueryPairs(arg any) (url.Values, error) {
	keys, get, ok := urlStringKeyDict(arg)
	if !ok {
		return nil, errors.New("query must be dict")
	}
	query := url.Values{}
	for _, key := range keys {
		k, ok := key.(string)
		if !ok {
			return nil, errors.New("query keys must be strings")
		}
		raw, _ := get(key)
		switch value := raw.(type) {
		case string:
			query.Add(k, value)
		case AnyList:
			for _, item := range value.AnyItems() {
				s, ok := unwrapNullable(item).(string)
				if !ok {
					return nil, errors.New("query list values must be strings")
				}
				query.Add(k, s)
			}
		default:
			return nil, errors.New("query values must be strings or lists of strings")
		}
	}
	return query, nil
}
