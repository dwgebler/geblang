package evaluator

import (
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"net/http"
	"sort"
	"strings"
)

// receivedHeadersDict renders wire headers as one string per name; Set-Cookie becomes a list when repeated because its values cannot be comma-joined.
func receivedHeadersDict(header http.Header) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	for name, values := range header {
		key := runtime.String{Value: http.CanonicalHeaderKey(name)}
		var value runtime.Value
		switch {
		case key.Value == "Set-Cookie" && len(values) > 1:
			value = stringListValue(values)
		case key.Value == "Cookie":
			value = runtime.String{Value: strings.Join(values, "; ")}
		default:
			value = runtime.String{Value: strings.Join(values, ",")}
		}
		entries[native.DictKey(key)] = runtime.DictEntry{Key: key, Value: value}
	}
	return runtime.DictFromEntries(entries, nil)
}

func rawHeaderValuesDict(header http.Header) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	for name, values := range header {
		key := runtime.String{Value: http.CanonicalHeaderKey(name)}
		entries[native.DictKey(key)] = runtime.DictEntry{Key: key, Value: stringListValue(values)}
	}
	return runtime.DictFromEntries(entries, nil)
}

// instanceHeaderValues reads all values of a header, preferring the raw received values over the rendered headers dict.
func instanceHeaderValues(this *runtime.Instance, method string, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects one argument", method)
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s name must be string", method)
	}
	source := this.Field("headers")
	if raw, ok := this.Field("_headerValues").(runtime.Dict); ok {
		source = raw
	}
	switch headers := source.(type) {
	case runtime.HTTPHeaders:
		return stringListValue(headers.Values[http.CanonicalHeaderKey(name.Value)]), nil
	case runtime.Dict:
		scan := scanDictHeader(headers, name.Value, func(dictHeaderScan) bool { return true })
		if scan.valid {
			return headerValuesList(scan.last), nil
		}
	}
	return stringListValue(nil), nil
}

func headerValuesList(value runtime.Value) runtime.Value {
	switch value := value.(type) {
	case runtime.String:
		return &runtime.List{Elements: []runtime.Value{value}}
	case *runtime.List:
		elements := make([]runtime.Value, len(value.Elements))
		copy(elements, value.Elements)
		return &runtime.List{Elements: elements}
	}
	return stringListValue(nil)
}

func setCookieName(line string) string {
	pair, _, _ := strings.Cut(line, ";")
	name, _, _ := strings.Cut(pair, "=")
	return strings.TrimSpace(name)
}

// appendSetCookie adds a Set-Cookie line, dropping an earlier line for the same cookie name.
func appendSetCookie(lines []string, line string) []string {
	name := setCookieName(line)
	out := make([]string, 0, len(lines)+1)
	for _, existing := range lines {
		if setCookieName(existing) != name {
			out = append(out, existing)
		}
	}
	return append(out, line)
}

func httpHeadersObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("%s expects optional dict or http.Headers", call.Callee.String())
	}
	if len(args) == 0 {
		return runtime.HTTPHeaders{Values: map[string][]string{}}, nil
	}
	headers, err := httpHeadersFromValue(args[0])
	if err != nil {
		return nil, fmt.Errorf("%s %v", call.Callee.String(), err)
	}
	return headers, nil
}

func httpCookieObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects dict, Set-Cookie string, or http.Cookie", call.Callee.String())
	}
	cookie, err := native.HTTPCookieFromValue(args[0])
	if err != nil {
		return nil, fmt.Errorf("%s %v", call.Callee.String(), err)
	}
	return cookie, nil
}

func httpHeadersFromValue(value runtime.Value) (runtime.HTTPHeaders, error) {
	switch value := value.(type) {
	case runtime.HTTPHeaders:
		return copyHTTPHeaders(value), nil
	case runtime.Dict:
		out := runtime.HTTPHeaders{Values: map[string][]string{}}
		for _, entry := range value.ForEachEntry {
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return out, native.OptionValueError("headers keys must be strings")
			}
			switch headerValue := entry.Value.(type) {
			case runtime.String:
				out.Values[http.CanonicalHeaderKey(key.Value)] = []string{headerValue.Value}
			case *runtime.List:
				values := make([]string, 0, len(headerValue.Elements))
				for _, element := range headerValue.Elements {
					text, ok := element.(runtime.String)
					if !ok {
						return out, native.OptionValueError("headers list values must be strings")
					}
					values = append(values, text.Value)
				}
				out.Values[http.CanonicalHeaderKey(key.Value)] = values
			default:
				return out, native.OptionValueError("headers values must be strings or list<string>")
			}
		}
		return out, nil
	default:
		return runtime.HTTPHeaders{}, native.OptionValueError("headers must be dict or http.Headers")
	}
}

func copyHTTPHeaders(headers runtime.HTTPHeaders) runtime.HTTPHeaders {
	out := runtime.HTTPHeaders{Values: map[string][]string{}}
	for key, values := range headers.Values {
		out.Values[http.CanonicalHeaderKey(key)] = append([]string(nil), values...)
	}
	return out
}

func httpHeadersToDict(headers runtime.HTTPHeaders) runtime.Dict {
	return httpHeadersToSpelledDict(headers, nil)
}

// headerSpellings maps each canonical header name to the latest spelling a dict used for it.
func headerSpellings(value runtime.Value) map[string]string {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, entry := range dict.ForEachEntry {
		if key, ok := entry.Key.(runtime.String); ok {
			out[http.CanonicalHeaderKey(key.Value)] = key.Value
		}
	}
	return out
}

func httpHeadersToSpelledDict(headers runtime.HTTPHeaders, spellings map[string]string) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	for key, values := range headers.Values {
		canonical := http.CanonicalHeaderKey(key)
		name := canonical
		if spelled, ok := spellings[canonical]; ok {
			name = spelled
		}
		keyValue := runtime.String{Value: name}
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
		entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
	}
	return runtime.DictFromEntries(entries, nil)
}

// spelledHeaders is a header dict rendered for a new dict: one entry per canonical name, spelled as the dict last spelled it.
type spelledHeaders struct {
	entries map[string]runtime.DictEntry
	names   []spelledName
}

type spelledName struct{ canonical, key string }

func newSpelledHeaders(n int) spelledHeaders {
	return spelledHeaders{entries: make(map[string]runtime.DictEntry, n), names: make([]spelledName, 0, n)}
}

// find returns the dict key holding canonical; header dicts are small, so a scan beats a second map.
func (h *spelledHeaders) find(canonical string) (int, bool) {
	for i := range h.names {
		if h.names[i].canonical == canonical {
			return i, true
		}
	}
	return -1, false
}

func (h *spelledHeaders) remove(i int) {
	delete(h.entries, h.names[i].key)
	h.names = append(h.names[:i], h.names[i+1:]...)
}

// spelledHeaderEntries matches httpHeadersToSpelledDict(httpHeadersFromValue(dict), headerSpellings(dict)) in one pass; spare sizes for later additions.
func spelledHeaderEntries(dict runtime.Dict, spare int) (spelledHeaders, bool) {
	out, ok, collided := fillSpelledHeaders(dict, spare, false)
	if collided {
		out, ok, _ = fillSpelledHeaders(dict, spare, true)
	}
	return out, ok
}

// fillSpelledHeaders walks unordered unless two names share a canonical form, where the later entry wins.
func fillSpelledHeaders(dict runtime.Dict, spare int, ordered bool) (spelledHeaders, bool, bool) {
	out := newSpelledHeaders(dict.Len() + spare)
	ok, collided := true, false
	walk := dict.RangeEntries
	if ordered {
		walk = dict.ForEachEntry
	}
	walk(func(dk string, entry runtime.DictEntry) bool {
		key, isString := entry.Key.(runtime.String)
		if !isString {
			ok = false
			return false
		}
		value, valid := spelledHeaderValue(entry.Value)
		if !valid {
			ok = false
			return false
		}
		canonical := http.CanonicalHeaderKey(key.Value)
		if i, seen := out.find(canonical); seen {
			if !ordered {
				collided = true
				return false
			}
			out.remove(i)
		}
		out.names = append(out.names, spelledName{canonical: canonical, key: dk})
		out.entries[dk] = runtime.DictEntry{Key: entry.Key, Value: value}
		return true
	})
	if collided {
		return out, false, true
	}
	return out, ok, false
}

func spelledHeaderValue(value runtime.Value) (runtime.Value, bool) {
	switch list := value.(type) {
	case runtime.String:
		return value, true
	case *runtime.List:
		elements := make([]runtime.Value, len(list.Elements))
		for i, element := range list.Elements {
			if _, ok := element.(runtime.String); !ok {
				return nil, false
			}
			elements[i] = element
		}
		if len(elements) == 1 {
			return elements[0], true
		}
		return &runtime.List{Elements: elements}, true
	}
	return nil, false
}

// headerLines lists the values of one spelled header entry.
func headerLines(value runtime.Value) []string {
	switch value := value.(type) {
	case runtime.String:
		return []string{value.Value}
	case *runtime.List:
		lines := make([]string, len(value.Elements))
		for i, element := range value.Elements {
			lines[i] = element.(runtime.String).Value
		}
		return lines
	}
	return nil
}

func headerLinesValue(lines []string) runtime.Value {
	if len(lines) == 1 {
		return runtime.String{Value: lines[0]}
	}
	elements := make([]runtime.Value, len(lines))
	for i, line := range lines {
		elements[i] = runtime.String{Value: line}
	}
	return &runtime.List{Elements: elements}
}

// normalizedHeaders renders a headers value as a new spelled dict, leaving a dict that is not valid headers as it is.
func normalizedHeaders(value runtime.Value) runtime.Value {
	switch headers := value.(type) {
	case runtime.HTTPHeaders:
		return httpHeadersToSpelledDict(headers, nil)
	case runtime.Dict:
		if spelled, ok := spelledHeaderEntries(headers, 0); ok {
			return runtime.DictFromEntries(spelled.entries, nil)
		}
	}
	return value
}

func httpHeaderValue(value runtime.Value) (runtime.HTTPHeaders, bool) {
	headers, ok := value.(runtime.HTTPHeaders)
	if ok {
		return headers, true
	}
	dict, ok := value.(runtime.Dict)
	if !ok {
		return runtime.HTTPHeaders{}, false
	}
	headers, err := httpHeadersFromValue(dict)
	return headers, err == nil
}

func httpHeadersMethod(receiver runtime.HTTPHeaders, name string, args []runtime.Value) (runtime.Value, error) {
	headers := copyHTTPHeaders(receiver)
	switch name {
	case "get":
		key, err := singleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		values := headers.Values[key]
		if len(values) == 0 {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: values[0]}, nil
	case "getAll":
		key, err := singleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		values := headers.Values[key]
		elements := make([]runtime.Value, len(values))
		for i, value := range values {
			elements[i] = runtime.String{Value: value}
		}
		return &runtime.List{Elements: elements}, nil
	case "has":
		key, err := singleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: len(headers.Values[key]) > 0}, nil
	case "set":
		if len(args) != 2 {
			return nil, fmt.Errorf("http.Headers.set expects name and value")
		}
		key, value, err := headerNameValue("set", args)
		if err != nil {
			return nil, err
		}
		headers.Values[key] = []string{value}
		return headers, nil
	case "add":
		if len(args) != 2 {
			return nil, fmt.Errorf("http.Headers.add expects name and value")
		}
		key, value, err := headerNameValue("add", args)
		if err != nil {
			return nil, err
		}
		headers.Values[key] = append(headers.Values[key], value)
		return headers, nil
	case "delete":
		key, err := singleHeaderName(name, args)
		if err != nil {
			return nil, err
		}
		delete(headers.Values, key)
		return headers, nil
	case "keys":
		if len(args) != 0 {
			return nil, fmt.Errorf("http.Headers.keys expects no arguments")
		}
		keys := make([]string, 0, len(headers.Values))
		for key := range headers.Values {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		elements := make([]runtime.Value, len(keys))
		for i, key := range keys {
			elements[i] = runtime.String{Value: key}
		}
		return &runtime.List{Elements: elements}, nil
	case "toDict":
		if len(args) != 0 {
			return nil, fmt.Errorf("http.Headers.toDict expects no arguments")
		}
		return httpHeadersToDict(headers), nil
	default:
		return nil, fmt.Errorf("http.Headers has no method %s", name)
	}
}

func singleHeaderName(method string, args []runtime.Value) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("http.Headers.%s expects name", method)
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return "", native.OptionValueError("http.Headers.%s name must be string", method)
	}
	return http.CanonicalHeaderKey(name.Value), nil
}

func headerNameValue(method string, args []runtime.Value) (string, string, error) {
	name, ok := args[0].(runtime.String)
	if !ok {
		return "", "", native.OptionValueError("http.Headers.%s name must be string", method)
	}
	value, ok := args[1].(runtime.String)
	if !ok {
		return "", "", native.OptionValueError("http.Headers.%s value must be string", method)
	}
	return http.CanonicalHeaderKey(name.Value), value.Value, nil
}

func httpObjectClasses(env *runtime.Environment) []*runtime.Class {
	requestClass := &runtime.Class{
		Name: "Request",
		Fields: []runtime.Field{
			{Name: "method"},
			{Name: "path"},
			{Name: "routePath"},
			{Name: "rawPath"},
			{Name: "pathInfo"},
			{Name: "query"},
			{Name: "remoteAddr"},
			{Name: "body"},
			{Name: "headers"},
		},
		Methods: map[string][]runtime.Function{
			"header":          []runtime.Function{{Name: "header", Native: nativeRequestHeader}},
			"headervalues":    []runtime.Function{{Name: "headerValues", Native: nativeRequestHeaderValues}},
			"json":            []runtime.Function{{Name: "json", Native: nativeRequestJSON}},
			"bodytext":        []runtime.Function{{Name: "bodyText", Native: nativeRequestBodyText}},
			"bodybytes":       []runtime.Function{{Name: "bodyBytes", Native: nativeRequestBodyBytes}},
			"todict":          []runtime.Function{{Name: "toDict", Native: nativeRequestToDict}},
			"inspect":         []runtime.Function{{Name: "inspect", Native: nativeRequestInspect}},
			"scheme":          []runtime.Function{{Name: "scheme", Native: nativeRequestScheme}},
			"issecure":        []runtime.Function{{Name: "isSecure", Native: nativeRequestIsSecure}},
			"host":            []runtime.Function{{Name: "host", Native: nativeRequestHost}},
			"clientip":        []runtime.Function{{Name: "clientIp", Native: nativeRequestClientIP}},
			"viatrustedproxy": []runtime.Function{{Name: "viaTrustedProxy", Native: nativeRequestViaTrustedProxy}},
			"clientcert":      []runtime.Function{{Name: "clientCert", Native: nativeRequestClientCert}},
			"text":            []runtime.Function{{Name: "text", Native: nativeRequestText}},
			"ismethod":        []runtime.Function{{Name: "isMethod", Native: nativeRequestIsMethod}},
			"isjson":          []runtime.Function{{Name: "isJson", Native: nativeRequestIsJSON}},
			"cookie":          []runtime.Function{{Name: "cookie", Native: nativeRequestCookie}},
			"query":           []runtime.Function{{Name: "query", Native: nativeRequestQuery}},
			"queryint":        []runtime.Function{{Name: "queryInt", Native: nativeRequestQueryInt}},
			"querybool":       []runtime.Function{{Name: "queryBool", Native: nativeRequestQueryBool}},
			"queryall":        []runtime.Function{{Name: "queryAll", Native: nativeRequestQueryAll}},
			"routeparam":      []runtime.Function{{Name: "routeParam", Native: nativeRequestRouteParam}},
			"routeparams":     []runtime.Function{{Name: "routeParams", Native: nativeRequestRouteParams}},
		},
		Constructors: []runtime.Function{{Name: "Request", Native: nativeRequestConstructor}},
		Env:          env.MarkShared(),
	}
	responseClass := &runtime.Class{
		Name: "Response",
		Fields: []runtime.Field{
			{Name: "status"},
			{Name: "body"},
			{Name: "headers"},
		},
		Methods: map[string][]runtime.Function{
			"withheader":    []runtime.Function{{Name: "withHeader", Native: nativeResponseWithHeader}},
			"withbody":      []runtime.Function{{Name: "withBody", Native: nativeResponseWithBody}},
			"withstatus":    []runtime.Function{{Name: "withStatus", Native: nativeResponseWithStatus}},
			"todict":        []runtime.Function{{Name: "toDict", Native: nativeResponseToDict}},
			"inspect":       []runtime.Function{{Name: "inspect", Native: nativeResponseInspect}},
			"status":        []runtime.Function{{Name: "status", Native: nativeResponseStatus}},
			"ok":            []runtime.Function{{Name: "ok", Native: responseStatusPredicate("ok", 200, 299)}},
			"issuccessful":  []runtime.Function{{Name: "isSuccessful", Native: responseStatusPredicate("isSuccessful", 200, 299)}},
			"isredirect":    []runtime.Function{{Name: "isRedirect", Native: responseStatusPredicate("isRedirect", 300, 399)}},
			"isclienterror": []runtime.Function{{Name: "isClientError", Native: responseStatusPredicate("isClientError", 400, 499)}},
			"isservererror": []runtime.Function{{Name: "isServerError", Native: responseStatusPredicate("isServerError", 500, 599)}},
			"isnotfound":    []runtime.Function{{Name: "isNotFound", Native: nativeResponseIsNotFound}},
			"iserror":       []runtime.Function{{Name: "isError", Native: nativeResponseIsError}},
			"error":         []runtime.Function{{Name: "error", Native: nativeResponseError}},
			"body":          []runtime.Function{{Name: "body", Native: nativeResponseBody}},
			"text":          []runtime.Function{{Name: "text", Native: nativeResponseText}},
			"bytes":         []runtime.Function{{Name: "bytes", Native: nativeResponseBytes}},
			"json":          []runtime.Function{{Name: "json", Native: nativeResponseJSON}},
			"header":        []runtime.Function{{Name: "header", Native: nativeResponseHeader}},
			"headers":       []runtime.Function{{Name: "headers", Native: nativeResponseHeaders}},
			"headervalues":  []runtime.Function{{Name: "headerValues", Native: nativeResponseHeaderValues}},
			"url":           []runtime.Function{{Name: "url", Native: nativeResponseURL}},
			"__index":       []runtime.Function{{Name: "__index", Native: nativeResponseIndex}},
		},
		Constructors: []runtime.Function{{Name: "Response", Native: nativeResponseConstructor}},
		Env:          env.MarkShared(),
	}
	return []*runtime.Class{requestClass, responseClass}
}

func nativeRequestConstructor(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("Request constructor expects optional dict")
	}
	if len(args) == 0 {
		return runtime.Null{}, nil
	}
	dict, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("Request constructor expects dict")
	}
	for key, value := range fieldsFromDict(dict) {
		this.SetField(key, value)
	}
	return runtime.Null{}, nil
}

func nativeRequestHeader(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Request.header expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Request.header name must be string")
	}
	switch headers := this.Field("headers").(type) {
	case runtime.HTTPHeaders:
		values := headers.Values[http.CanonicalHeaderKey(name.Value)]
		if len(values) == 0 {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: values[0]}, nil
	case runtime.Dict:
		scan := scanDictHeader(headers, name.Value, func(dictHeaderScan) bool { return true })
		if scan.valid {
			return firstHeaderValue(scan.last), nil
		}
	}
	return runtime.Null{}, nil
}

func nativeRequestJSON(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.json expects no arguments")
	}
	body, err := requestBodyText(this)
	if err != nil {
		return nil, err
	}
	var maxValues int64
	if limit, ok := this.Field("_maxBodyValues").(runtime.SmallInt); ok {
		maxValues = limit.Value
	}
	value, parseErr := native.ParseJSONTextLimited(body, maxValues)
	if parseErr != nil {
		return nil, native.ParseFailure(parseErr)
	}
	return value, nil
}

func nativeRequestBodyText(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.bodyText expects no arguments")
	}
	body, err := requestBodyText(this)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: body}, nil
}

func nativeRequestBodyBytes(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.bodyBytes expects no arguments")
	}
	switch body := this.Field("body").(type) {
	case runtime.String:
		return runtime.Bytes{Value: []byte(body.Value)}, nil
	case runtime.Bytes:
		return body, nil
	case runtime.Null:
		return runtime.Bytes{}, nil
	default:
		return nil, native.OptionValueError("Request.body must be string or bytes")
	}
}

func requestBodyText(this *runtime.Instance) (string, error) {
	switch body := this.Field("body").(type) {
	case runtime.String:
		return body.Value, nil
	case runtime.Bytes:
		return string(body.Value), nil
	case runtime.Null:
		return "", nil
	default:
		return "", native.OptionValueError("Request.body must be string or bytes")
	}
}

func nativeRequestToDict(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.toDict expects no arguments")
	}
	entries := map[string]runtime.DictEntry{}
	for _, name := range []string{"method", "path", "routePath", "rawPath", "pathInfo", "query", "remoteAddr", "body", "headers"} {
		value, ok := this.GetField(name)
		if !ok || value == nil {
			value = runtime.Null{}
		}
		if _, isNull := value.(runtime.Null); isNull && (name == "routePath" || name == "rawPath" || name == "pathInfo") {
			continue
		}
		if name == "headers" {
			value = normalizedHeaders(value)
		}
		putDict(entries, name, value)
	}
	if params, ok := this.Field("params").(runtime.Dict); ok {
		putDict(entries, "params", params)
	}
	return runtime.DictFromEntries(entries, nil), nil
}

func nativeRequestInspect(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.inspect expects no arguments")
	}
	method, _ := this.Field("method").(runtime.String)
	path, _ := this.Field("path").(runtime.String)
	return runtime.String{Value: method.Value + " " + path.Value}, nil
}

func nativeResponseConstructor(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	value, err := buildResponseInstance(this.Class, "Response constructor", args)
	if err != nil {
		return nil, err
	}
	instance := value.(*runtime.Instance)
	this.ReplaceFields(instance.SharedFieldMap())
	return runtime.Null{}, nil
}

func nativeResponseWithHeader(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("Response.withHeader expects name and value")
	}
	name, nameOK := args[0].(runtime.String)
	value, valueOK := args[1].(runtime.String)
	if !nameOK || !valueOK {
		return nil, fmt.Errorf("Response.withHeader expects string name and value")
	}
	headers := newSpelledHeaders(1)
	switch existing := this.Field("headers").(type) {
	case runtime.HTTPHeaders:
		headers, _ = spelledHeaderEntries(httpHeadersToSpelledDict(existing, nil), 1)
	case runtime.Dict:
		if spelled, ok := spelledHeaderEntries(existing, 1); ok {
			headers = spelled
		}
	}
	key := http.CanonicalHeaderKey(name.Value)
	headerValue := args[1]
	if i, ok := headers.find(key); ok {
		if key == "Set-Cookie" {
			headerValue = headerLinesValue(appendSetCookie(headerLines(headers.entries[headers.names[i].key].Value), value.Value))
		}
		headers.remove(i)
	}
	headers.entries[native.DictKey(name)] = runtime.DictEntry{Key: args[0], Value: headerValue}
	return withResponseExtra(this, responseInstance(this.Class, this.Field("status"), this.Field("body"), runtime.DictFromEntries(headers.entries, nil), this.Field("url"))), nil
}

// receivedCharsetField marks a body that arrived as bytes in another character set, so text a program wrote is never decoded.
const receivedCharsetField = "_receivedCharset"

// withResponseExtra keeps a streamed, WebSocket or file response what it is across a header or status change.
func withResponseExtra(from, to *runtime.Instance) *runtime.Instance {
	if extra, ok := from.GetField(native.ResponseExtraField); ok {
		to.SetField(native.ResponseExtraField, extra)
	}
	if charset, ok := from.GetField(receivedCharsetField); ok {
		to.SetField(receivedCharsetField, charset)
	}
	return to
}

func withRawHeaderValues(from, to *runtime.Instance) *runtime.Instance {
	if raw, ok := from.GetField("_headerValues"); ok {
		to.SetField("_headerValues", raw)
	}
	return to
}

func nativeResponseHeaderValues(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	return instanceHeaderValues(this, "Response.headerValues", args)
}

func nativeRequestHeaderValues(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	return instanceHeaderValues(this, "Request.headerValues", args)
}

func nativeResponseWithBody(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Response.withBody expects one argument")
	}
	return withRawHeaderValues(this, newResponseInstance(this.Class, this.Field("status"), args[0], this.Field("headers"), this.Field("url"))), nil
}

func nativeResponseWithStatus(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Response.withStatus expects one argument")
	}
	if _, ok := toInt64(args[0]); !ok {
		return nil, native.OptionValueError("Response.withStatus status must be int")
	}
	return withResponseExtra(this, withRawHeaderValues(this, newResponseInstance(this.Class, args[0], this.Field("body"), this.Field("headers"), this.Field("url")))), nil
}

func nativeResponseToDict(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.toDict expects no arguments")
	}
	return responseInstanceDict(this), nil
}

func responseStatusInt64(this *runtime.Instance) int64 {
	if v, ok := toInt64(this.Field("status")); ok {
		return v
	}
	return 0
}

func nativeResponseStatus(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.status expects no arguments")
	}
	return runtime.NewInt64(responseStatusInt64(this)), nil
}

// nativeResponseURL returns the final URL after redirects (empty for non-request responses).
func nativeResponseURL(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.url expects no arguments")
	}
	if v, ok := this.Field("url").(runtime.String); ok {
		return v, nil
	}
	return runtime.String{}, nil
}

func responseStatusPredicate(name string, lo, hi int64) func(*runtime.Instance, []runtime.Value) (runtime.Value, error) {
	return func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 0 {
			return nil, fmt.Errorf("Response.%s expects no arguments", name)
		}
		s := responseStatusInt64(this)
		return runtime.Bool{Value: s >= lo && s <= hi}, nil
	}
}

func nativeResponseIsNotFound(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.isNotFound expects no arguments")
	}
	return runtime.Bool{Value: responseStatusInt64(this) == http.StatusNotFound}, nil
}

func responseBodyText(this *runtime.Instance) string {
	switch v := this.Field("body").(type) {
	case runtime.String:
		return v.Value
	case *runtime.Bytes:
		return string(v.Value)
	}
	return ""
}

func nativeResponseText(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.text expects no arguments")
	}
	text := responseBodyText(this)
	if charset, ok := this.Field(receivedCharsetField).(runtime.String); ok {
		text = native.DecodeReceived([]byte(text), charset.Value)
	}
	return runtime.String{Value: text}, nil
}

// nativeResponseBody returns the raw stored body value (the method form of
// resp["body"]); text()/bytes()/json() give typed access instead.
func nativeResponseBody(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.body expects no arguments")
	}
	if v := this.Field("body"); v != nil {
		return v, nil
	}
	return runtime.Null{}, nil
}

func nativeResponseBytes(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.bytes expects no arguments")
	}
	switch body := this.Field("body").(type) {
	case runtime.Bytes:
		return body, nil
	case *runtime.Bytes:
		return *body, nil
	}
	return runtime.Bytes{Value: []byte(responseBodyText(this))}, nil
}

func nativeResponseJSON(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.json expects no arguments")
	}
	value, parseErr := native.ParseJSONText(responseBodyText(this))
	if parseErr != nil {
		return nil, native.ParseFailure(parseErr)
	}
	return value, nil
}

func nativeResponseHeaders(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.headers expects no arguments")
	}
	if headers := this.Field("headers"); headers != nil {
		return headers, nil
	}
	return runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil), nil
}

func nativeResponseHeader(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Response.header expects one argument")
	}
	name, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Response.header name must be string")
	}
	switch headers := this.Field("headers").(type) {
	case runtime.HTTPHeaders:
		values := headers.Values[http.CanonicalHeaderKey(name.Value)]
		if len(values) == 0 {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: values[0]}, nil
	case runtime.Dict:
		return dictHeaderLookup(headers, name.Value), nil
	}
	return runtime.Null{}, nil
}

// dictHeaderLookup gives the first value of the last entry named like name, or for a dict that is not valid headers the first such entry as stored.
func dictHeaderLookup(dict runtime.Dict, name string) runtime.Value {
	scan := scanDictHeader(dict, name, func(scan dictHeaderScan) bool { return scan.first != nil })
	if scan.valid {
		return firstHeaderValue(scan.last)
	}
	if scan.first == nil {
		return runtime.Null{}
	}
	return scan.first
}

type dictHeaderScan struct {
	first, firstString, last runtime.Value
	valid                    bool
}

// scanDictHeader matches httpHeadersFromValue's validity and casing rules without building the headers; stop ends the walk once the dict is known invalid.
func scanDictHeader(dict runtime.Dict, name string, stop func(dictHeaderScan) bool) dictHeaderScan {
	canonical := http.CanonicalHeaderKey(name)
	scan := dictHeaderScan{valid: true}
	dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		key, isString := entry.Key.(runtime.String)
		if scan.valid && (!isString || !validHeaderValue(entry.Value)) {
			scan.valid = false
		}
		if isString && strings.EqualFold(key.Value, name) && http.CanonicalHeaderKey(key.Value) == canonical {
			if scan.first == nil {
				scan.first = entry.Value
			}
			if _, ok := entry.Value.(runtime.String); ok && scan.firstString == nil {
				scan.firstString = entry.Value
			}
			scan.last = entry.Value
		}
		return scan.valid || !stop(scan)
	})
	return scan
}

func firstHeaderValue(value runtime.Value) runtime.Value {
	switch value := value.(type) {
	case runtime.String:
		return value
	case *runtime.List:
		if len(value.Elements) > 0 {
			return value.Elements[0]
		}
	}
	return runtime.Null{}
}

func validHeaderValue(value runtime.Value) bool {
	switch value := value.(type) {
	case runtime.String:
		return true
	case *runtime.List:
		for _, element := range value.Elements {
			if _, ok := element.(runtime.String); !ok {
				return false
			}
		}
		return true
	}
	return false
}

func nativeResponseIndex(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Response.__index expects one argument")
	}
	key, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("Response index key must be string")
	}
	switch key.Value {
	case "status", "body", "headers":
		if v := this.Field(key.Value); v != nil {
			return v, nil
		}
		return runtime.Null{}, nil
	case "error":
		if v := this.Field("_error"); v != nil {
			return v, nil
		}
		return runtime.Null{}, nil
	case "url":
		// Real client responses carry the post-redirect URL; fetchStream sets _url for input correlation.
		if v := this.Field("url"); v != nil {
			return v, nil
		}
		if v := this.Field("_url"); v != nil {
			return v, nil
		}
		return runtime.Null{}, nil
	case "index":
		if v := this.Field("_index"); v != nil {
			return v, nil
		}
		return runtime.Null{}, nil
	}
	return runtime.Null{}, nil
}

func nativeResponseIsError(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.isError expects no arguments")
	}
	_, ok := this.Field("_error").(runtime.String)
	return runtime.Bool{Value: ok}, nil
}

func nativeResponseError(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.error expects no arguments")
	}
	if v, ok := this.Field("_error").(runtime.String); ok {
		return v, nil
	}
	return runtime.Null{}, nil
}

// newErrorResponseInstance builds a Response that represents a request that
// never completed a round trip. isError() is true and error() carries the
// message; status() is 0 and ok() is false.
func newErrorResponseInstance(class *runtime.Class, message string) *runtime.Instance {
	return runtime.NewInstance(class, map[string]runtime.Value{
		"status":  runtime.NewInt64(0),
		"body":    runtime.String{},
		"headers": runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil),
		"url":     runtime.String{},
		"_error":  runtime.String{Value: message},
	})
}

func nativeResponseInspect(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Response.inspect expects no arguments")
	}
	status := "200"
	if value, ok := native.IntValueToBigInt(this.Field("status")); ok {
		status = value.String()
	}
	return runtime.String{Value: "HTTP " + status}, nil
}

func builtinClass(env *runtime.Environment, name string) (*runtime.Class, error) {
	if env == nil {
		return nil, fmt.Errorf("%s class is not available", name)
	}
	value, ok := env.Get(name)
	if !ok {
		return nil, fmt.Errorf("%s class is not available", name)
	}
	class, ok := value.(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("%s is not a class", name)
	}
	return class, nil
}

// nativeInstance gives every declared field a value, as construction does, so unset fields stay assignable.
func nativeInstance(class *runtime.Class, fields map[string]runtime.Value) *runtime.Instance {
	for _, field := range class.Fields {
		if _, ok := fields[field.Name]; !ok {
			fields[field.Name] = runtime.Null{}
		}
	}
	return runtime.NewInstance(class, fields)
}

func fieldsFromEntries(entries map[string]runtime.DictEntry) map[string]runtime.Value {
	fields := map[string]runtime.Value{}
	for _, entry := range entries {
		if key, ok := entry.Key.(runtime.String); ok {
			fields[key.Value] = entry.Value
		}
	}
	return fields
}

func responseInstanceDict(instance *runtime.Instance) runtime.Dict {
	entries := map[string]runtime.DictEntry{}
	status, ok := instance.GetField("status")
	if !ok {
		status = runtime.NewInt64(http.StatusOK)
	}
	body, ok := instance.GetField("body")
	if !ok {
		body = runtime.String{}
	}
	headers, ok := instance.GetField("headers")
	if !ok {
		headers = runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	}
	headers = normalizedHeaders(headers)
	putDict(entries, "status", status)
	putDict(entries, "body", body)
	putDict(entries, "headers", headers)
	if url, ok := instance.Field("url").(runtime.String); ok && url.Value != "" {
		putDict(entries, "url", url)
	}
	if extra, ok := instance.Field(native.ResponseExtraField).(runtime.Dict); ok {
		extra.RangeEntries(func(key string, entry runtime.DictEntry) bool {
			entries[key] = entry
			return true
		})
	}
	return runtime.DictFromEntries(entries, nil)
}

// responseFromDict keeps the keys a Response has no field for, such as a stream handler.
func responseFromDict(class *runtime.Class, dict runtime.Dict) *runtime.Instance {
	status, _ := dictField(dict, "status")
	body, _ := dictField(dict, "body")
	headers, _ := dictField(dict, "headers")
	url, _ := dictField(dict, "url")
	response := newResponseInstance(class, status, body, headers, url)
	var extra runtime.Dict
	found := false
	dict.RangeEntries(func(key string, entry runtime.DictEntry) bool {
		if name, ok := entry.Key.(runtime.String); ok {
			switch name.Value {
			case "status", "body", "headers", "url":
				return true
			}
		}
		if !found {
			extra, found = runtime.NewDict(), true
		}
		extra.PutEntry(key, entry)
		return true
	})
	if found {
		response.SetField(native.ResponseExtraField, extra)
	}
	return response
}

// responseObject accepts an instance of a class named Response or of a subclass of one.
func responseObject(value runtime.Value) (*runtime.Instance, bool) {
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return nil, false
	}
	for class := instance.Class; class != nil; class = class.Parent {
		if strings.EqualFold(class.Name, "Response") {
			return instance, true
		}
	}
	return nil, false
}

// isNativeHTTPObject accepts http.Request or http.Response and their subclasses, but not a program's own class of the same name.
func isNativeHTTPObject(instance *runtime.Instance, name string) bool {
	for class := instance.Class; class != nil; class = class.Parent {
		if class.Name == name && len(class.Constructors) == 1 && class.Constructors[0].Native != nil {
			return true
		}
	}
	return false
}

func newResponseInstance(class *runtime.Class, status runtime.Value, body runtime.Value, headers runtime.Value, url runtime.Value) *runtime.Instance {
	if headers == nil {
		headers = runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	} else if dict, ok := headers.(runtime.Dict); ok {
		headers = normalizedHeaders(dict)
	}
	return responseInstance(class, status, body, headers, url)
}

// responseInstance takes headers already in their stored form.
func responseInstance(class *runtime.Class, status runtime.Value, body runtime.Value, headers runtime.Value, url runtime.Value) *runtime.Instance {
	if status == nil {
		status = runtime.NewInt64(http.StatusOK)
	}
	if s, ok := status.(runtime.SmallInt); ok {
		status = runtime.NewInt64(s.Value)
	}
	if body == nil {
		body = runtime.String{}
	}
	if url == nil {
		url = runtime.String{}
	}
	return runtime.NewInstance(class, map[string]runtime.Value{
		"status":  status,
		"body":    body,
		"headers": headers,
		"url":     url,
	})
}

func (e *Evaluator) httpResponseObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if e.httpResponseClass == nil {
		return nil, fmt.Errorf("Response class is not available")
	}
	return buildResponseInstance(e.httpResponseClass, call.Callee.String(), args)
}

func (e *Evaluator) httpJSONResponseObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects value and optional status", call.Callee.String())
	}
	if e.httpResponseClass == nil {
		return nil, fmt.Errorf("Response class is not available")
	}
	status := runtime.Value(runtime.NewInt64(http.StatusOK))
	if len(args) == 2 {
		if _, ok := toInt64(args[1]); !ok {
			return nil, native.OptionValueError("%s status must be int", call.Callee.String())
		}
		status = args[1]
	}
	body, err := native.EncodeJSONValueCtx(e.callerOf(call).conversion(), args[0])
	if err != nil {
		return nil, err
	}
	headers := map[string]runtime.DictEntry{}
	putDict(headers, "Content-Type", runtime.String{Value: "application/json"})
	return newResponseInstance(e.httpResponseClass, status, runtime.String{Value: body}, runtime.DictFromEntries(headers, nil), runtime.String{}), nil
}

func (e *Evaluator) httpRedirectObject(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects url and optional status", call.Callee.String())
	}
	url, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s url must be string", call.Callee.String())
	}
	status := runtime.Value(runtime.NewInt64(http.StatusFound))
	if len(args) == 2 {
		if _, ok := toInt64(args[1]); !ok {
			return nil, native.OptionValueError("%s status must be int", call.Callee.String())
		}
		status = args[1]
	}
	if e.httpResponseClass == nil {
		return nil, fmt.Errorf("Response class is not available")
	}
	headers := map[string]runtime.DictEntry{}
	putDict(headers, "Location", runtime.String{Value: url.Value})
	return newResponseInstance(e.httpResponseClass, status, runtime.String{}, runtime.DictFromEntries(headers, nil), runtime.String{}), nil
}
