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
		return nil, fmt.Errorf("%s name must be string", method)
	}
	canonical := http.CanonicalHeaderKey(name.Value)
	source := this.Field("headers")
	if raw, ok := this.Field("_headerValues").(runtime.Dict); ok {
		source = raw
	}
	if headers, ok := httpHeaderValue(source); ok {
		return stringListValue(headers.Values[canonical]), nil
	}
	return stringListValue(nil), nil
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
		for _, __dk := range value.EntryKeys() {
			entry, _ := value.GetEntry(__dk)
			key, ok := entry.Key.(runtime.String)
			if !ok {
				return out, fmt.Errorf("headers keys must be strings")
			}
			switch headerValue := entry.Value.(type) {
			case runtime.String:
				out.Values[http.CanonicalHeaderKey(key.Value)] = []string{headerValue.Value}
			case *runtime.List:
				values := make([]string, 0, len(headerValue.Elements))
				for _, element := range headerValue.Elements {
					text, ok := element.(runtime.String)
					if !ok {
						return out, fmt.Errorf("headers list values must be strings")
					}
					values = append(values, text.Value)
				}
				out.Values[http.CanonicalHeaderKey(key.Value)] = values
			default:
				return out, fmt.Errorf("headers values must be strings or list<string>")
			}
		}
		return out, nil
	default:
		return runtime.HTTPHeaders{}, fmt.Errorf("headers must be dict or http.Headers")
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
	for _, k := range dict.EntryKeys() {
		entry, _ := dict.GetEntry(k)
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
		return "", fmt.Errorf("http.Headers.%s name must be string", method)
	}
	return http.CanonicalHeaderKey(name.Value), nil
}

func headerNameValue(method string, args []runtime.Value) (string, string, error) {
	name, ok := args[0].(runtime.String)
	if !ok {
		return "", "", fmt.Errorf("http.Headers.%s name must be string", method)
	}
	value, ok := args[1].(runtime.String)
	if !ok {
		return "", "", fmt.Errorf("http.Headers.%s value must be string", method)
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
			{Name: "query"},
			{Name: "remoteAddr"},
			{Name: "body"},
			{Name: "headers"},
		},
		Methods: map[string][]runtime.Function{
			"header":       []runtime.Function{{Name: "header", Native: nativeRequestHeader}},
			"headervalues": []runtime.Function{{Name: "headerValues", Native: nativeRequestHeaderValues}},
			"json":         []runtime.Function{{Name: "json", Native: nativeRequestJSON}},
			"bodytext":     []runtime.Function{{Name: "bodyText", Native: nativeRequestBodyText}},
			"bodybytes":    []runtime.Function{{Name: "bodyBytes", Native: nativeRequestBodyBytes}},
			"todict":       []runtime.Function{{Name: "toDict", Native: nativeRequestToDict}},
			"inspect":      []runtime.Function{{Name: "inspect", Native: nativeRequestInspect}},
			"scheme":       []runtime.Function{{Name: "scheme", Native: nativeRequestScheme}},
			"issecure":     []runtime.Function{{Name: "isSecure", Native: nativeRequestIsSecure}},
			"host":         []runtime.Function{{Name: "host", Native: nativeRequestHost}},
			"clientip":     []runtime.Function{{Name: "clientIp", Native: nativeRequestClientIP}},
			"clientcert":   []runtime.Function{{Name: "clientCert", Native: nativeRequestClientCert}},
			"text":         []runtime.Function{{Name: "text", Native: nativeRequestText}},
			"ismethod":     []runtime.Function{{Name: "isMethod", Native: nativeRequestIsMethod}},
			"isjson":       []runtime.Function{{Name: "isJson", Native: nativeRequestIsJSON}},
			"cookie":       []runtime.Function{{Name: "cookie", Native: nativeRequestCookie}},
			"query":        []runtime.Function{{Name: "query", Native: nativeRequestQuery}},
			"queryint":     []runtime.Function{{Name: "queryInt", Native: nativeRequestQueryInt}},
			"querybool":    []runtime.Function{{Name: "queryBool", Native: nativeRequestQueryBool}},
			"queryall":     []runtime.Function{{Name: "queryAll", Native: nativeRequestQueryAll}},
			"routeparam":   []runtime.Function{{Name: "routeParam", Native: nativeRequestRouteParam}},
			"routeparams":  []runtime.Function{{Name: "routeParams", Native: nativeRequestRouteParams}},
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
		return nil, fmt.Errorf("Request.header name must be string")
	}
	headers, ok := httpHeaderValue(this.Field("headers"))
	if !ok {
		return runtime.Null{}, nil
	}
	values := headers.Values[http.CanonicalHeaderKey(name.Value)]
	if len(values) == 0 {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: values[0]}, nil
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
		return nil, fmt.Errorf("Request.body must be string or bytes")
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
		return "", fmt.Errorf("Request.body must be string or bytes")
	}
}

func nativeRequestToDict(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("Request.toDict expects no arguments")
	}
	entries := map[string]runtime.DictEntry{}
	for _, name := range []string{"method", "path", "routePath", "rawPath", "query", "remoteAddr", "body", "headers"} {
		value, ok := this.GetField(name)
		if !ok || value == nil {
			value = runtime.Null{}
		}
		if _, isNull := value.(runtime.Null); isNull && (name == "routePath" || name == "rawPath") {
			continue
		}
		if name == "headers" {
			if headers, ok := httpHeaderValue(value); ok {
				value = httpHeadersToSpelledDict(headers, headerSpellings(value))
			}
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
	headers := runtime.HTTPHeaders{Values: map[string][]string{}}
	if existing, ok := httpHeaderValue(this.Field("headers")); ok {
		headers = copyHTTPHeaders(existing)
	}
	key := http.CanonicalHeaderKey(name.Value)
	if key == "Set-Cookie" {
		headers.Values[key] = appendSetCookie(headers.Values[key], value.Value)
	} else {
		headers.Values[key] = []string{value.Value}
	}
	spellings := headerSpellings(this.Field("headers"))
	spellings[key] = name.Value
	return newResponseInstance(this.Class, this.Field("status"), this.Field("body"), httpHeadersToSpelledDict(headers, spellings), this.Field("url")), nil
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
		return nil, fmt.Errorf("Response.withStatus status must be int")
	}
	return withRawHeaderValues(this, newResponseInstance(this.Class, args[0], this.Field("body"), this.Field("headers"), this.Field("url"))), nil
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
	return runtime.String{Value: responseBodyText(this)}, nil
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
		return nil, fmt.Errorf("Response.header name must be string")
	}
	if headers, ok := httpHeaderValue(this.Field("headers")); ok {
		values := headers.Values[http.CanonicalHeaderKey(name.Value)]
		if len(values) == 0 {
			return runtime.Null{}, nil
		}
		return runtime.String{Value: values[0]}, nil
	}
	if dict, ok := this.Field("headers").(runtime.Dict); ok {
		canonical := http.CanonicalHeaderKey(name.Value)
		var found runtime.Value
		dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			if key, ok := entry.Key.(runtime.String); ok && http.CanonicalHeaderKey(key.Value) == canonical {
				found = entry.Value
				return false
			}
			return true
		})
		if found != nil {
			return found, nil
		}
	}
	return runtime.Null{}, nil
}

func nativeResponseIndex(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("Response.__index expects one argument")
	}
	key, ok := args[0].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("Response index key must be string")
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
	if headerValue, ok := httpHeaderValue(headers); ok {
		headers = httpHeadersToSpelledDict(headerValue, headerSpellings(headers))
	}
	putDict(entries, "status", status)
	putDict(entries, "body", body)
	putDict(entries, "headers", headers)
	if url, ok := instance.Field("url").(runtime.String); ok && url.Value != "" {
		putDict(entries, "url", url)
	}
	return runtime.DictFromEntries(entries, nil)
}

func newResponseInstance(class *runtime.Class, status runtime.Value, body runtime.Value, headers runtime.Value, url runtime.Value) *runtime.Instance {
	if status == nil {
		status = runtime.NewInt64(http.StatusOK)
	}
	if s, ok := status.(runtime.SmallInt); ok {
		status = runtime.NewInt64(s.Value)
	}
	if body == nil {
		body = runtime.String{}
	}
	if headers == nil {
		headers = runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	} else if dict, ok := headers.(runtime.Dict); ok {
		if parsed, err := httpHeadersFromValue(dict); err == nil {
			headers = httpHeadersToSpelledDict(parsed, headerSpellings(dict))
		}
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
			return nil, fmt.Errorf("%s status must be int", call.Callee.String())
		}
		status = args[1]
	}
	body, err := e.jsonStringFromValue(args[0])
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
		return nil, fmt.Errorf("%s url must be string", call.Callee.String())
	}
	status := runtime.Value(runtime.NewInt64(http.StatusFound))
	if len(args) == 2 {
		if _, ok := toInt64(args[1]); !ok {
			return nil, fmt.Errorf("%s status must be int", call.Callee.String())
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
