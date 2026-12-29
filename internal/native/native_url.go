package native

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	pathlib "path"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/idna"

	"geblang/internal/runtime"
)

func registerURL(r *Registry) {
	r.Register("url", "URL", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("url.URL expects string or dict")
		}
		switch value := args[0].(type) {
		case runtime.String:
			parsed, err := parseURL(value.Value)
			if err != nil {
				return nil, urlFailure("url.URL", err)
			}
			return runtime.URLValue{Raw: parsed.String()}, nil
		case runtime.Dict:
			text, err := buildURLString(value)
			if err != nil {
				return nil, urlFailure("url.URL", err)
			}
			return runtime.URLValue{Raw: text}, nil
		default:
			return nil, fmt.Errorf("url.URL expects string or dict")
		}
	})
	r.Register("url", "parse", func(args []runtime.Value) (runtime.Value, error) {
		raw, err := singleString(args, "url.parse")
		if err != nil {
			return nil, err
		}
		parsed, err := parseURL(raw)
		if err != nil {
			return nil, urlFailure("url.parse", err)
		}
		return urlPartsDict(parsed), nil
	})
	r.Register("url", "stringify", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("url.stringify expects exactly one argument")
		}
		parts, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("url.stringify expects dict")
		}
		text, err := buildURLString(parts)
		if err != nil {
			return nil, urlFailure("url.stringify", err)
		}
		return runtime.String{Value: text}, nil
	})
	r.Register("url", "encode", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "url.encode")
		if err != nil {
			return nil, err
		}
		return runtime.String{Value: url.QueryEscape(text)}, nil
	})
	r.Register("url", "decode", func(args []runtime.Value) (runtime.Value, error) {
		text, err := singleString(args, "url.decode")
		if err != nil {
			return nil, err
		}
		decoded, err := url.QueryUnescape(text)
		if err != nil {
			return nil, fmt.Errorf("url.decode: %v", err)
		}
		return runtime.String{Value: decoded}, nil
	})
	r.Register("url", "joinPath", func(args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 {
			return nil, fmt.Errorf("url.joinPath expects base and optional path parts")
		}
		base, ok := args[0].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("url.joinPath base must be string")
		}
		u, err := parseURL(base.Value)
		if err != nil {
			return nil, urlFailure("url.joinPath", err)
		}
		if len(args) == 1 {
			return runtime.String{Value: u.String()}, nil
		}
		parts := []string{u.Path}
		for _, arg := range args[1:] {
			part, ok := arg.(runtime.String)
			if !ok {
				return nil, fmt.Errorf("url.joinPath parts must be strings")
			}
			parts = append(parts, part.Value)
		}
		u.Path = pathlib.Join(parts...)
		if strings.HasSuffix(parts[len(parts)-1], "/") && !strings.HasSuffix(u.Path, "/") {
			u.Path += "/"
		}
		return runtime.String{Value: u.String()}, nil
	})
}

func parseURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	parsed.RawQuery = EncodeQuery(parsed.RawQuery)
	keepSpaces(parsed, raw)
	return parsed, asciiHost(parsed)
}

// keepSpaces rewrites the + of an address such as app://?q=a+b as %20, because String drops its empty // and + then means itself.
func keepSpaces(u *url.URL, raw string) {
	if hasNoSlashes(u) && strings.HasPrefix(raw[strings.IndexByte(raw, ':')+1:], "//") {
		u.RawQuery = strings.ReplaceAll(u.RawQuery, "+", "%20")
	}
}

// EncodeAddressQuery applies EncodeQuery before parsing, because url.Parse refuses control characters.
func EncodeAddressQuery(address string) string {
	end := strings.IndexByte(address, '#')
	if end < 0 {
		end = len(address)
	}
	start := strings.IndexByte(address[:end], '?')
	if start < 0 {
		return address
	}
	return address[:start+1] + EncodeQuery(address[start+1:end]) + address[end:]
}

// EncodeQuery leaves % and + alone, so a query that is already encoded does not change.
func EncodeQuery(query string) string {
	if strings.IndexFunc(query, unsafeInQuery) < 0 {
		return query
	}
	var out strings.Builder
	for i := range len(query) {
		if c := query[i]; unsafeInQuery(rune(c)) {
			fmt.Fprintf(&out, "%%%02X", c)
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}

// normalizeQuery sorts and re-encodes the pairs, then adds the parts it cannot decode as written.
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

func unsafeInQuery(r rune) bool {
	return r <= ' ' || r >= 0x7f || r == '"' || r == '<' || r == '>'
}

// asciiHost rewrites an international host name to the form DNS uses, which is what a request connects to.
func asciiHost(u *url.URL) error {
	host := u.Hostname()
	if strings.Contains(host, ":") || strings.IndexFunc(host, func(r rune) bool { return r >= utf8.RuneSelf }) < 0 {
		return nil
	}
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil {
		return OptionValueError("invalid host name %q: %v", host, err)
	}
	if port := u.Port(); port != "" {
		ascii += ":" + port
	}
	u.Host = ascii
	return nil
}

// urlFailure keeps the class of an invalid host name and leaves other parse failures as they were.
func urlFailure(label string, err error) error {
	var classified runtime.ClassifiedError
	if errors.As(err, &classified) {
		return runtime.ClassifiedError{Class: classified.Class, Message: label + ": " + classified.Message}
	}
	return fmt.Errorf("%s: %v", label, err)
}

func URLMethod(receiver runtime.URLValue, name string, args []runtime.Value) (runtime.Value, error) {
	parsed, err := url.Parse(receiver.Raw)
	if err != nil {
		return nil, fmt.Errorf("url.URL.%s: %v", name, err)
	}
	switch name {
	case "toString":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.toString expects no arguments")
		}
		return runtime.String{Value: parsed.String()}, nil
	case "toDict":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.toDict expects no arguments")
		}
		return urlPartsDict(parsed), nil
	case "scheme":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.scheme expects no arguments")
		}
		return runtime.String{Value: parsed.Scheme}, nil
	case "host":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.host expects no arguments")
		}
		return runtime.String{Value: parsed.Hostname()}, nil
	case "port":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.port expects no arguments")
		}
		return runtime.String{Value: parsed.Port()}, nil
	case "username", "password":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.%s expects no arguments", name)
		}
		if parsed.User == nil {
			return runtime.Null{}, nil
		}
		if name == "username" {
			return runtime.String{Value: parsed.User.Username()}, nil
		}
		password, ok := parsed.User.Password()
		if !ok {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: password}, nil
	case "path":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.path expects no arguments")
		}
		return runtime.String{Value: pathOf(parsed)}, nil
	case "query":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.query expects no arguments")
		}
		return queryDict(queryOf(parsed)), nil
	case "fragment":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.fragment expects no arguments")
		}
		return runtime.String{Value: parsed.Fragment}, nil
	case "withScheme":
		text, err := singleString(args, "url.URL.withScheme")
		if err != nil {
			return nil, err
		}
		parsed.Scheme = text
		return runtime.URLValue{Raw: parsed.String()}, nil
	case "withHost":
		text, err := singleString(args, "url.URL.withHost")
		if err != nil {
			return nil, err
		}
		parsed.Host = bracketIPv6(text)
		if err := asciiHost(parsed); err != nil {
			return nil, urlFailure("url.URL.withHost", err)
		}
		return runtime.URLValue{Raw: parsed.String()}, nil
	case "withPath":
		text, err := singleString(args, "url.URL.withPath")
		if err != nil {
			return nil, err
		}
		setPath(parsed, text)
		return runtime.URLValue{Raw: parsed.String()}, nil
	case "withQuery":
		if len(args) != 1 {
			return nil, fmt.Errorf("url.URL.withQuery expects dict or string")
		}
		switch value := args[0].(type) {
		case runtime.String:
			parsed.RawQuery = EncodeQuery(strings.TrimPrefix(value.Value, "?"))
		case runtime.Dict:
			query, err := queryValues(value)
			if err != nil {
				return nil, fmt.Errorf("url.URL.withQuery: %v", err)
			}
			parsed.RawQuery = encodePairs(parsed, query)
		default:
			return nil, fmt.Errorf("url.URL.withQuery expects dict or string")
		}
		return runtime.URLValue{Raw: parsed.String()}, nil
	case "withFragment":
		text, err := singleString(args, "url.URL.withFragment")
		if err != nil {
			return nil, err
		}
		parsed.Fragment = text
		return runtime.URLValue{Raw: parsed.String()}, nil
	case "resolve":
		if len(args) != 1 {
			return nil, fmt.Errorf("url.URL.resolve expects URL or string")
		}
		ref, err := urlFromValue(args[0])
		if err != nil {
			return nil, urlFailure("url.URL.resolve", err)
		}
		return runtime.URLValue{Raw: parsed.ResolveReference(ref).String()}, nil
	case "normalize":
		if len(args) != 0 {
			return nil, fmt.Errorf("url.URL.normalize expects no arguments")
		}
		parsed.Path = pathlib.Clean(parsed.Path)
		if parsed.Path == "." {
			parsed.Path = ""
		}
		parsed.RawQuery = normalizeQuery(parsed)
		return runtime.URLValue{Raw: parsed.String()}, nil
	default:
		return nil, fmt.Errorf("url.URL has no method %s", name)
	}
}

func buildURLString(parts runtime.Dict) (string, error) {
	text := map[string]string{}
	for _, key := range []string{"scheme", "username", "password", "host", "port", "path", "fragment"} {
		value, _ := dictLookup(parts, key)
		switch value := value.(type) {
		case nil, runtime.Null:
		case runtime.String:
			text[key] = value.Value
		default:
			if key != "port" {
				return "", OptionValueError("%s must be a string", key)
			}
			port, ok := AsInt64(value)
			if !ok || port < 0 || port > 65535 {
				return "", OptionValueError("port must be a string or an int from 0 to 65535")
			}
			text[key] = strconv.FormatInt(port, 10)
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
	if queryValue, ok := dictLookup(parts, "query"); ok && queryValue != (runtime.Null{}) {
		query, err := queryValues(queryValue)
		if err != nil {
			return "", OptionValueError("%v", err)
		}
		u.RawQuery = encodePairs(&u, query)
	}
	if err := asciiHost(&u); err != nil {
		return "", err
	}
	return u.String(), nil
}

// bracketIPv6 adds the brackets an address needs around an IPv6 host.
func bracketIPv6(host string) string {
	if ip, err := netip.ParseAddr(host); err == nil && ip.Is6() {
		return "[" + host + "]"
	}
	return host
}

// setPath stores a path such as the one in mailto:ada@example.com as written, because no // may come before it.
func setPath(u *url.URL, path string) {
	u.Opaque, u.Path, u.RawPath = "", path, ""
	if hasNoSlashes(u) {
		u.Path = ""
		u.Opaque = strings.NewReplacer("?", "%3F", "#", "%23").Replace(EncodeQuery(path))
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

func queryOf(u *url.URL) url.Values {
	values, _ := parsePairs(u, u.RawQuery)
	return values
}

func urlFromValue(value runtime.Value) (*url.URL, error) {
	switch value := value.(type) {
	case runtime.URLValue:
		return parseURL(value.Raw)
	case runtime.String:
		return parseURL(value.Value)
	default:
		return nil, fmt.Errorf("value must be url.URL or string")
	}
}

func urlPartsDict(parsed *url.URL) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	putString := func(key string, value string) {
		keyValue := runtime.String{Value: key}
		entries[DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: runtime.String{Value: value}}
	}
	putString("scheme", parsed.Scheme)
	putString("host", parsed.Hostname())
	putString("port", parsed.Port())
	putString("path", pathOf(parsed))
	keyValue := runtime.String{Value: "query"}
	entries[DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: queryDict(queryOf(parsed))}
	putString("fragment", parsed.Fragment)
	if parsed.User != nil {
		putString("username", parsed.User.Username())
		if password, ok := parsed.User.Password(); ok {
			putString("password", password)
		}
	}
	return runtime.DictFromEntries(entries, nil)
}

func queryDict(query url.Values) runtime.Dict {
	queryEntries := map[string]runtime.DictEntry{}
	for key, values := range query {
		keyValue := runtime.String{Value: key}
		var value runtime.Value
		if len(values) == 1 {
			value = runtime.String{Value: values[0]}
		} else {
			elements := make([]runtime.Value, len(values))
			for i, item := range values {
				elements[i] = runtime.String{Value: item}
			}
			value = &runtime.List{Elements: elements}
		}
		queryEntries[DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
	}
	return runtime.DictFromEntries(queryEntries, nil)
}

func queryValues(value runtime.Value) (url.Values, error) {
	query := url.Values{}
	dict, ok := value.(runtime.Dict)
	if !ok {
		return query, fmt.Errorf("query must be dict")
	}
	for _, entry := range dict.ForEachEntry {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			return query, fmt.Errorf("query keys must be strings")
		}
		switch value := entry.Value.(type) {
		case runtime.String:
			query.Add(key.Value, value.Value)
		case *runtime.List:
			for _, item := range value.Elements {
				text, ok := item.(runtime.String)
				if !ok {
					return query, fmt.Errorf("query list values must be strings")
				}
				query.Add(key.Value, text.Value)
			}
		default:
			return query, fmt.Errorf("query values must be strings or lists of strings")
		}
	}
	return query, nil
}
