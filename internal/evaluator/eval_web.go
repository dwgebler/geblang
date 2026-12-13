package evaluator

import (
	"bytes"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"sort"
	"strings"
)

func (e *Evaluator) webNew(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("%s expects no arguments", call.Callee.String())
	}
	e.webMu.Lock()
	defer e.webMu.Unlock()
	hid := e.newHandleIDFor(e.callOwner(call))
	e.webApps[hid] = &webApp{routes: []webRoute{}, beforeMiddlewares: []runtime.Value{}, middlewares: []runtime.Value{}}
	return runtime.NewInt64(hid), nil
}

func (e *Evaluator) webUse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects app and middleware", call.Callee.String())
	}
	app, err := e.webApp(args[0])
	if err != nil {
		return nil, err
	}
	if !runtime.IsCallableValue(args[1]) {
		return nil, fmt.Errorf("%s middleware must be function", call.Callee.String())
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.middlewares = append(app.middlewares, args[1])
	return runtime.Null{}, nil
}

func (e *Evaluator) webBefore(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects app and middleware", call.Callee.String())
	}
	app, err := e.webApp(args[0])
	if err != nil {
		return nil, err
	}
	if !runtime.IsCallableValue(args[1]) {
		return nil, fmt.Errorf("%s middleware must be function", call.Callee.String())
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.beforeMiddlewares = append(app.beforeMiddlewares, args[1])
	return runtime.Null{}, nil
}

func (e *Evaluator) webGet(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.webRouteWithMethod(call, args, "GET")
}

func (e *Evaluator) webPost(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	return e.webRouteWithMethod(call, args, "POST")
}

func (e *Evaluator) webRoute(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 4 {
		return nil, fmt.Errorf("%s expects app, method, path, handler", call.Callee.String())
	}
	method, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s method must be string", call.Callee.String())
	}
	return e.registerWebRoute(call, args[0], method.Value, args[2], args[3])
}

func (e *Evaluator) webRouteWithMethod(call *ast.CallExpression, args []runtime.Value, method string) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("%s expects app, path, handler", call.Callee.String())
	}
	return e.registerWebRoute(call, args[0], method, args[1], args[2])
}

func (e *Evaluator) registerWebRoute(call *ast.CallExpression, appValue runtime.Value, method string, pathValue runtime.Value, handlerValue runtime.Value) (runtime.Value, error) {
	app, err := e.webApp(appValue)
	if err != nil {
		return nil, err
	}
	path, ok := pathValue.(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s path must be string", call.Callee.String())
	}
	if !runtime.IsCallableValue(handlerValue) {
		return nil, fmt.Errorf("%s handler must be function", call.Callee.String())
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	route := webRoute{method: strings.ToUpper(method), path: path.Value, handler: handlerValue, parts: splitWebPath(path.Value), ordinal: len(app.routes)}
	app.routes = append(app.routes, route)
	dynamic := false
	for _, part := range route.parts {
		if strings.HasPrefix(part, ":") && len(part) > 1 {
			dynamic = true
			break
		}
	}
	if dynamic {
		if app.dynamicRoutes == nil {
			app.dynamicRoutes = make(map[webRouteKey][]webRoute)

		}
		prefix := webRouteKey{method: route.method}
		if len(route.parts) > 0 && !strings.HasPrefix(route.parts[0], ":") {
			prefix.path = route.parts[0]
		}
		app.dynamicRoutes[prefix] = append(app.dynamicRoutes[prefix], route)
	} else {
		if app.staticRoutes == nil {
			app.staticRoutes = make(map[webRouteKey]webRoute)

		}
		key := webRouteKey{route.method, strings.Trim(route.path, "/")}
		if _, exists := app.staticRoutes[key]; !exists {
			app.staticRoutes[key] = route
		}
	}
	return runtime.Null{}, nil
}

// webCallableParamIsType reports whether the callable's param at index declares
// the given bare type name (e.g. "Request", "Response"). Native functions carry
// no parameter metadata and so default to false (dict).
func webCallableParamIsType(fn runtime.Value, index int, name string) bool {
	function, ok := fn.(runtime.Function)
	if !ok {
		return false
	}
	if len(function.Parameters) <= index || function.Parameters[index].Type == nil {
		return false
	}
	typ := function.Parameters[index].Type
	return typ.Operator == "" && !typ.ListAlias && typeNamesEqual(typ.Name, name)
}

// webRequestArg returns a rich Request instance when the callable opts in by
// typing its first parameter `Request`; otherwise the request dict unchanged.
func (e *Evaluator) webRequestArg(fn runtime.Value, request runtime.Dict) runtime.Value {
	if !webCallableParamIsType(fn, 0, "Request") {
		return request
	}
	class := e.httpRequestClass
	if class == nil && e.parent != nil {
		class = e.parent.httpRequestClass
	}
	if class == nil {
		return request
	}
	return runtime.NewInstance(class, fieldsFromDict(request))
}

// webResponseArg returns a rich Response instance when the callable's parameter
// at index is typed `Response`; otherwise the response dict unchanged.
func (e *Evaluator) webResponseArg(fn runtime.Value, index int, response runtime.Value) runtime.Value {
	if !webCallableParamIsType(fn, index, "Response") {
		return response
	}
	if instance, ok := response.(*runtime.Instance); ok && strings.EqualFold(instance.Class.Name, "Response") {
		return instance
	}
	dict, ok := response.(runtime.Dict)
	if !ok {
		return response
	}
	class := e.httpResponseClass
	if class == nil && e.parent != nil {
		class = e.parent.httpResponseClass
	}
	if class == nil {
		return response
	}
	status, _ := dictField(dict, "status")
	if status == nil {
		status = runtime.NewInt64(200)
	}
	body, _ := dictField(dict, "body")
	if body == nil {
		body = runtime.String{}
	}
	headers, _ := dictField(dict, "headers")
	if headers == nil {
		headers = runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	}
	return newResponseInstance(class, status, body, headers, runtime.String{})
}

// runWebAfterMiddlewares runs the response-phase chain (last-registered first).
// Each middleware receives request + response as objects or dicts per its own
// parameter types; the result is normalized back to a dict between hops so the
// chain stays uniform and the final value is always a response dict.
func (e *Evaluator) runWebAfterMiddlewares(middlewares []runtime.Value, request runtime.Dict, response runtime.Value) (runtime.Value, error) {
	for i := len(middlewares) - 1; i >= 0; i-- {
		mw := middlewares[i]
		result, err := e.callValue(mw, []runtime.Value{e.webRequestArg(mw, request), e.webResponseArg(mw, 1, response)})
		if err != nil {
			return nil, err
		}
		response = normalizeWebResponse(result)
	}
	return response, nil
}

func (e *Evaluator) webHandle(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects app and request", call.Callee.String())
	}
	app, err := e.webApp(args[0])
	if err != nil {
		return nil, err
	}
	request, ok := args[1].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s request must be dict", call.Callee.String())
	}
	app.mu.Lock()
	// Entries are append-only; the ordinal bound excludes callback registrations.
	routeLimit := len(app.routes)
	beforeMiddlewares := app.beforeMiddlewares
	middlewares := app.middlewares
	app.mu.Unlock()
	request = normalizeWebRequestPath(request)
	for _, middleware := range beforeMiddlewares {
		result, err := e.callValue(middleware, []runtime.Value{e.webRequestArg(middleware, request)})
		if err != nil {
			return nil, err
		}
		if _, ok := result.(runtime.Null); !ok {
			response := normalizeWebResponse(result)
			return e.runWebAfterMiddlewares(middlewares, request, response)
		}
	}
	method, _ := dictStringField(request, "method")
	path, _ := dictStringField(request, "path")
	method = strings.ToUpper(method)
	pathParts := splitWebPath(path)
	app.mu.Lock()
	staticRoute, staticHit := app.staticRoutes[webRouteKey{method, strings.Trim(path, "/")}]
	staticHit = staticHit && staticRoute.ordinal < routeLimit
	routes := app.dynamicRoutes[webRouteKey{method: method}]
	var prefixed []webRoute
	if len(pathParts) > 0 {
		prefixed = app.dynamicRoutes[webRouteKey{method, pathParts[0]}]
	}
	allRoutes := app.routes[:routeLimit:routeLimit]
	app.mu.Unlock()
	var matched webRoute
	params := runtime.Dict{}
	found := false
	if staticHit {
		matched, params, found = staticRoute, runtime.NewDict(), true
	} else {
		for _, candidates := range [][]webRoute{routes, prefixed} {
			for _, route := range candidates {
				if route.ordinal >= routeLimit {
					continue
				}
				routeParams, ok := matchWebRouteParts(route, method, pathParts)
				if !ok || (found && !webRouteMoreSpecific(route, matched)) {
					continue
				}
				matched, params, found = route, routeParams, true
			}
		}
	}
	if found {
		route := matched
		requestWithParams := copyDict(request)
		putDictV(requestWithParams, "params", params)
		response, err := e.callValue(route.handler, []runtime.Value{e.webRequestArg(route.handler, requestWithParams)})
		if err != nil {
			return nil, err
		}
		response = normalizeWebResponse(response)
		return e.runWebAfterMiddlewares(middlewares, requestWithParams, response)
	}
	entries := map[string]runtime.DictEntry{}
	if allowed := webAllowedMethods(allRoutes, pathParts); len(allowed) > 0 {
		putDict(entries, "status", runtime.NewInt64(405))
		putDict(entries, "body", runtime.String{Value: "method not allowed"})
		headers := runtime.NewDict()
		putDictV(headers, "Allow", runtime.String{Value: strings.Join(allowed, ", ")})
		putDict(entries, "headers", headers)
		return e.runWebAfterMiddlewares(middlewares, request, runtime.DictFromEntries(entries, nil))
	}
	putDict(entries, "status", runtime.NewInt64(404))
	putDict(entries, "body", runtime.String{Value: "not found"})
	return e.runWebAfterMiddlewares(middlewares, request, runtime.DictFromEntries(entries, nil))
}

// webRouteMoreSpecific reports whether a beats b: the first segment where they differ is static in a; ties go to the earlier route.
func webRouteMoreSpecific(a, b webRoute) bool {
	aParts, bParts := webRouteParts(a), webRouteParts(b)
	for i := range aParts {
		aParam, bParam := strings.HasPrefix(aParts[i], ":"), strings.HasPrefix(bParts[i], ":")
		if aParam != bParam {
			return bParam
		}
	}
	return a.ordinal < b.ordinal
}

func webRouteParts(route webRoute) []string {
	if route.parts != nil {
		return route.parts
	}
	return splitWebPath(route.path)
}

// webAllowedMethods lists, sorted, the methods whose routes match the path.
func webAllowedMethods(routes []webRoute, pathParts []string) []string {
	seen := map[string]bool{}
	for _, route := range routes {
		if seen[route.method] {
			continue
		}
		if _, ok := matchWebRouteParts(route, route.method, pathParts); ok {
			seen[route.method] = true
		}
	}
	allowed := make([]string, 0, len(seen))
	for method := range seen {
		allowed = append(allowed, method)
	}
	sort.Strings(allowed)
	return allowed
}

func normalizeWebResponse(response runtime.Value) runtime.Value {
	if instance, ok := response.(*runtime.Instance); ok && strings.EqualFold(instance.Class.Name, "Response") {
		return responseInstanceDict(instance)
	}
	if _, ok := response.(runtime.Dict); ok {
		return response
	}
	if _, ok := response.(runtime.Null); ok {
		entries := map[string]runtime.DictEntry{}
		putDict(entries, "status", runtime.NewInt64(204))
		putDict(entries, "body", runtime.String{Value: ""})
		return runtime.DictFromEntries(entries, nil)
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "status", runtime.NewInt64(200))
	putDict(entries, "body", runtime.String{Value: response.Inspect()})
	return runtime.DictFromEntries(entries, nil)
}

func webWithHeader(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 3 {
		return nil, fmt.Errorf("%s expects response, name, and value", call.Callee.String())
	}
	response, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s response must be dict", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s header name must be string", call.Callee.String())
	}
	value, ok := args[2].(runtime.String)
	if !ok {
		return nil, fmt.Errorf("%s header value must be string", call.Callee.String())
	}
	out := copyDict(response)
	headersValue, ok := dictField(out, "headers")
	headers := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	canonical := http.CanonicalHeaderKey(name.Value)
	var cookies []string
	if ok {
		existing, ok := headersValue.(runtime.Dict)
		if !ok {
			return nil, fmt.Errorf("%s response.headers must be dict", call.Callee.String())
		}
		entries := map[string]runtime.DictEntry{}
		var badCookie bool
		existing.ForEachEntry(func(k string, entry runtime.DictEntry) bool {
			key, ok := entry.Key.(runtime.String)
			if !ok || !strings.EqualFold(key.Value, name.Value) {
				entries[k] = entry
				return true
			}
			if canonical == "Set-Cookie" {
				switch v := entry.Value.(type) {
				case runtime.String:
					cookies = append(cookies, v.Value)
				case *runtime.List:
					for _, item := range v.Elements {
						text, ok := item.(runtime.String)
						if !ok {
							badCookie = true
							return false
						}
						cookies = append(cookies, text.Value)
					}
				default:
					badCookie = true
					return false
				}
			}
			return true
		})
		if badCookie {
			return nil, fmt.Errorf("%s response Set-Cookie must be string or list<string>", call.Callee.String())
		}
		headers = runtime.DictFromEntries(entries, nil)
	}
	if canonical == "Set-Cookie" {
		if cookies = appendSetCookie(cookies, value.Value); len(cookies) > 1 {
			putDictV(headers, name.Value, stringListValue(cookies))
			putDictV(out, "headers", headers)
			return out, nil
		}
	}
	putDictV(headers, name.Value, value)
	putDictV(out, "headers", headers)
	return out, nil
}

// webServeFileMarker wraps a descriptor dict in an unforgeable native sentinel; the HTTP writer serves a file only when the __serveFile value is this type.
func webServeFileMarker(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a descriptor dict", call.Callee.String())
	}
	desc, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s descriptor must be dict", call.Callee.String())
	}
	if _, ok := dictStringField(desc, "path"); !ok {
		return nil, fmt.Errorf("%s descriptor requires a path", call.Callee.String())
	}
	return runtime.NativeObject{Kind: serveFileMarkerKind, Payload: copyDict(desc)}, nil
}

// webServeFilePath reads the path from a serve-file marker so the in-process TestClient can materialize the body; empty for anything else.
func webServeFilePath(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a marker value", call.Callee.String())
	}
	marker, ok := args[0].(runtime.NativeObject)
	if !ok || marker.Kind != serveFileMarkerKind {
		return runtime.String{}, nil
	}
	desc, ok := marker.Payload.(runtime.Dict)
	if !ok {
		return runtime.String{}, nil
	}
	path, _ := dictStringField(desc, "path")
	return runtime.String{Value: path}, nil
}

// webParseMultipart parses a `multipart/form-data` request body and
// returns a dict of the form
//
//	{"fields": dict<string, string>, "files": dict<string, dict>}
//
// where each file entry is `{filename, contentType, bytes}`. The
// argument is the same request dict the framework dispatches to
// route handlers: it must carry a `body` (string or bytes) and a
// `headers` dict with `Content-Type: multipart/form-data; boundary=...`.
//
// Returns an error if the body isn't multipart or the boundary is
// missing/malformed; callers can wrap that as a 400.
func webParseMultipart(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects request dict", call.Callee.String())
	}
	request, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("%s request must be dict", call.Callee.String())
	}

	headersValue, _ := dictField(request, "headers")
	contentType := ""
	if headers, ok := headersValue.(runtime.Dict); ok {
		headers.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			if key, ok := entry.Key.(runtime.String); ok && strings.EqualFold(key.Value, "Content-Type") {
				if v, ok := entry.Value.(runtime.String); ok {
					contentType = v.Value
					return false
				}
			}
			return true
		})
	}
	if contentType == "" {
		return nil, fmt.Errorf("%s request has no Content-Type header", call.Callee.String())
	}
	mediaType, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		return nil, fmt.Errorf("%s parse Content-Type: %v", call.Callee.String(), err)
	}
	if !strings.HasPrefix(mediaType, "multipart/") {
		return nil, fmt.Errorf("%s Content-Type is not multipart (got %q)", call.Callee.String(), mediaType)
	}
	boundary, ok := params["boundary"]
	if !ok || boundary == "" {
		return nil, fmt.Errorf("%s Content-Type missing boundary", call.Callee.String())
	}

	bodyValue, _ := dictField(request, "body")
	var bodyReader io.Reader
	switch v := bodyValue.(type) {
	case runtime.String:
		bodyReader = strings.NewReader(v.Value)
	case runtime.Bytes:
		bodyReader = bytes.NewReader(v.Value)
	case nil, runtime.Null:
		bodyReader = strings.NewReader("")
	default:
		return nil, fmt.Errorf("%s request body must be string or bytes (got %s)", call.Callee.String(), bodyValue.TypeName())
	}

	reader := multipart.NewReader(bodyReader, boundary)
	fieldsEntries := map[string]runtime.DictEntry{}
	filesEntries := map[string]runtime.DictEntry{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s read part: %v", call.Callee.String(), err)
		}
		name := part.FormName()
		filename := part.FileName()
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, fmt.Errorf("%s read part body: %v", call.Callee.String(), err)
		}
		if filename == "" {
			putDict(fieldsEntries, name, runtime.String{Value: string(data)})
			continue
		}
		partContentType := part.Header.Get("Content-Type")
		if partContentType == "" {
			partContentType = "application/octet-stream"
		}
		fileEntries := map[string]runtime.DictEntry{}
		putDict(fileEntries, "filename", runtime.String{Value: filename})
		putDict(fileEntries, "contentType", runtime.String{Value: partContentType})
		putDict(fileEntries, "bytes", runtime.Bytes{Value: data})
		putDict(filesEntries, name, runtime.DictFromEntries(fileEntries, nil))
	}

	out := map[string]runtime.DictEntry{}
	putDict(out, "fields", runtime.DictFromEntries(fieldsEntries, nil))
	putDict(out, "files", runtime.DictFromEntries(filesEntries, nil))
	return runtime.DictFromEntries(out, nil), nil
}

func (e *Evaluator) webApp(value runtime.Value) (*webApp, error) {
	id, ok := native.AsInt64(value)
	if !ok {
		return nil, fmt.Errorf("web app handle must be int")
	}
	app, ok := e.lookupWebApp(id)
	if !ok {
		return nil, fmt.Errorf("unknown web app handle %d", id)
	}
	return app, nil
}

func matchWebRoute(route webRoute, method string, path string) (runtime.Dict, bool) {
	return matchWebRouteParts(route, strings.ToUpper(method), splitWebPath(path))
}

func matchWebRouteParts(route webRoute, method string, pathParts []string) (runtime.Dict, bool) {
	if route.method != method {
		return runtime.Dict{}, false
	}
	routeParts := route.parts
	if routeParts == nil {
		routeParts = splitWebPath(route.path)
	}
	if len(routeParts) != len(pathParts) {
		return runtime.Dict{}, false
	}
	for i, routePart := range routeParts {
		if strings.HasPrefix(routePart, ":") && len(routePart) > 1 {
			continue
		}
		if routePart != pathParts[i] {
			return runtime.Dict{}, false
		}
	}
	params := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	for i, routePart := range routeParts {
		if strings.HasPrefix(routePart, ":") && len(routePart) > 1 {
			putDictV(params, routePart[1:], runtime.String{Value: pathParts[i]})
			continue
		}
		if routePart != pathParts[i] {
			return runtime.Dict{}, false
		}
	}
	return params, true
}

// normalizeWebRequestPath trims slashes the way route matching does, so path guards agree with the router.
func normalizeWebRequestPath(request runtime.Dict) runtime.Dict {
	path, ok := dictStringField(request, "path")
	if !ok || path == "" {
		return request
	}
	normalized := "/" + strings.Trim(path, "/")
	if normalized == path {
		return request
	}
	out := copyDict(request)
	putDictV(out, "path", runtime.String{Value: normalized})
	return out
}

func splitWebPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return []string{}
	}
	return strings.Split(path, "/")
}
