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
	return native.WebAppHandle.Value(hid), nil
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
		return nil, native.OptionValueError("%s middleware must be function", call.Callee.String())
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.middlewares = append(app.middlewares, ownedCallback(call, args[1]))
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
		return nil, native.OptionValueError("%s middleware must be function", call.Callee.String())
	}
	app.mu.Lock()
	defer app.mu.Unlock()
	app.beforeMiddlewares = append(app.beforeMiddlewares, ownedCallback(call, args[1]))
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
		return nil, native.OptionValueError("%s method must be string", call.Callee.String())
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
		return nil, native.OptionValueError("%s path must be string", call.Callee.String())
	}
	if !runtime.IsCallableValue(handlerValue) {
		return nil, native.OptionValueError("%s handler must be function", call.Callee.String())
	}
	handlerValue = ownedCallback(call, handlerValue)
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

// webCallbackArgs builds a web callback's arguments as objects or dicts, whichever it declares; response is nil when it takes none.
func (e *Evaluator) webCallbackArgs(fn runtime.Value, request runtime.Dict, response runtime.Value) []runtime.Value {
	function, _ := callbackFunction(fn)
	specs := []callbackArg{e.webRequestCallbackArg(request)}
	if response != nil {
		specs = append(specs, callbackArg{
			class:  "Response",
			plain:  func() runtime.Value { return response },
			object: func() runtime.Value { return e.webResponseObject(response) },
		})
	}
	return callbackArgs(function, specs...)
}

func (e *Evaluator) webRequestCallbackArg(request runtime.Dict) callbackArg {
	return callbackArg{
		class:  "Request",
		plain:  func() runtime.Value { return request },
		object: func() runtime.Value { return e.webRequestObject(request) },
	}
}

func (e *Evaluator) webRequestObject(request runtime.Dict) runtime.Value {
	class := e.httpRequestClass
	if class == nil && e.parent != nil {
		class = e.parent.httpRequestClass
	}
	if class == nil {
		return request
	}
	return nativeInstance(class, fieldsFromDict(request))
}

func requestInstanceDict(request *runtime.Instance) runtime.Dict {
	dict := runtime.NewDict()
	for name, value := range request.Fields() {
		if _, unset := value.(runtime.Null); !unset {
			putDictV(dict, name, value)
		}
	}
	return dict
}

func (e *Evaluator) webResponseObject(response runtime.Value) runtime.Value {
	if instance, ok := responseObject(response); ok {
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
	return responseFromDict(class, dict)
}

// runWebAfterMiddlewares runs the response-phase chain (last-registered first).
// Each middleware receives request + response as objects or dicts per its own
// parameter types; the result is normalized back to a dict between hops so the
// chain stays uniform and the final value is always a response dict.
func (e *Evaluator) runWebAfterMiddlewares(call *ast.CallExpression, middlewares []runtime.Value, request runtime.Dict, response runtime.Value) (runtime.Value, error) {
	for i := len(middlewares) - 1; i >= 0; i-- {
		mw := middlewares[i]
		result, err := e.callWebCallback(call, mw, request, response)
		if err != nil {
			return nil, err
		}
		response = normalizeWebResponse(result)
	}
	return response, nil
}

// ownedCallback marks a callback a request registers as its own, so running it copies nothing.
func ownedCallback(call *ast.CallExpression, callback runtime.Value) runtime.Value {
	if call != nil && call.NativeHost != nil {
		if host, ok := call.NativeHost.(programHost); ok {
			return host.OwnedCallback(callback)
		}
	}
	return callback
}

// callWebCallback runs a route or middleware with the request, and the response when there is one, in the forms it declares.
func (e *Evaluator) callWebCallback(call *ast.CallExpression, fn runtime.Value, request runtime.Dict, response runtime.Value) (runtime.Value, error) {
	_, invokable := fn.(*runtime.Instance)
	target := e.requestCallback(call, fn)
	if invokable {
		fn = target
	}
	args := e.webCallbackArgs(fn, request, response)
	if f, ok := callbackFunction(target); ok && f.BridgeInvoke != nil && call != nil && call.NativeHost != nil {
		return runtime.SettleTasks(f.BridgeInvoke(call.NativeHost, args))
	}
	return e.callerOf(call).call(target, args)
}

// requestCallback is fn as the caller of web.handle runs it, so it runs inside that caller's request; an object becomes its __invoke.
func (e *Evaluator) requestCallback(call *ast.CallExpression, fn runtime.Value) runtime.Value {
	if call != nil && call.NativeHost != nil {
		if host, ok := call.NativeHost.(programHost); ok {
			return host.RequestCallback(fn)
		}
	}
	instance, ok := fn.(*runtime.Instance)
	if !ok {
		return fn
	}
	if e.isolation != nil {
		instance = e.isolation.adoptInstance(instance)
	}
	if method, ok := e.instanceMethodValue(instance, "__invoke"); ok {
		return method
	}
	return instance
}

func (e *Evaluator) webHandle(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects app and request", call.Callee.String())
	}
	app, err := e.webApp(args[0])
	if err != nil {
		return nil, err
	}
	if instance, ok := args[1].(*runtime.Instance); ok && isNativeHTTPObject(instance, "Request") {
		class := e.httpResponseClass
		if class == nil && e.parent != nil {
			class = e.parent.httpResponseClass
		}
		if class == nil {
			return nil, fmt.Errorf("Response class is not available")
		}
		response, err := e.routeWebRequest(call, app, requestInstanceDict(instance))
		if err != nil {
			return nil, err
		}
		if dict, ok := response.(runtime.Dict); ok {
			return responseFromDict(class, dict), nil
		}
		return response, nil
	}
	request, ok := args[1].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s request must be dict", call.Callee.String())
	}
	return e.routeWebRequest(call, app, request)
}

func (e *Evaluator) routeWebRequest(call *ast.CallExpression, app *webApp, request runtime.Dict) (runtime.Value, error) {
	app.mu.Lock()
	// Entries are append-only; the ordinal bound excludes callback registrations.
	routeLimit := len(app.routes)
	beforeMiddlewares := app.beforeMiddlewares
	middlewares := app.middlewares
	policy := app.headerPolicy
	app.mu.Unlock()
	routed := withWebRoutePath(request)
	if policy == nil {
		return e.dispatchWebRequest(call, app, routed, routeLimit, beforeMiddlewares, middlewares, nil)
	}
	if path, _ := dictStringField(request, "path"); path == "" {
		routed = copyDict(request)
	}
	run := startWebHeaderRun(policy, routed)
	response, err := e.dispatchWebRequest(call, app, routed, routeLimit, beforeMiddlewares, middlewares, run)
	if err != nil {
		return nil, err
	}
	if !run.resolved && len(policy.exact) > 0 {
		method, _ := dictStringField(routed, "method")
		path, _ := dictStringField(routed, "path")
		if route, _, found := lookupWebRoute(app, strings.ToUpper(method), path, routeLimit); found {
			run.routeMatched(route)
		}
	}
	return run.apply(routed, response), nil
}

func (e *Evaluator) dispatchWebRequest(call *ast.CallExpression, app *webApp, request runtime.Dict, routeLimit int, beforeMiddlewares, middlewares []runtime.Value, run *webHeaderRun) (runtime.Value, error) {
	for _, middleware := range beforeMiddlewares {
		result, err := e.callWebCallback(call, middleware, request, nil)
		if err != nil {
			return nil, err
		}
		if _, ok := result.(runtime.Null); !ok {
			response := normalizeWebResponse(result)
			return e.runWebAfterMiddlewares(call, middlewares, request, response)
		}
	}
	method, _ := dictStringField(request, "method")
	path, _ := dictStringField(request, "path")
	method = strings.ToUpper(method)
	matched, params, found := lookupWebRoute(app, method, path, routeLimit)
	if found {
		route := matched
		requestWithParams := copyDict(request)
		putDictV(requestWithParams, "params", params)
		if run != nil {
			if nonce := run.routeMatched(route); nonce != "" {
				putDictV(requestWithParams, webNonceRequestKey, runtime.String{Value: nonce})
			}
		}
		response, err := e.callWebCallback(call, route.handler, requestWithParams, nil)
		if err != nil {
			return nil, err
		}
		response = normalizeWebResponse(response)
		return e.runWebAfterMiddlewares(call, middlewares, requestWithParams, response)
	}
	if run != nil {
		run.resolved = true
	}
	app.mu.Lock()
	allRoutes := app.routes[:routeLimit:routeLimit]
	app.mu.Unlock()
	entries := map[string]runtime.DictEntry{}
	if allowed := webAllowedMethods(allRoutes, splitWebPath(path)); len(allowed) > 0 {
		putDict(entries, "status", runtime.NewInt64(405))
		putDict(entries, "body", runtime.String{Value: "method not allowed"})
		headers := runtime.NewDict()
		putDictV(headers, "Allow", runtime.String{Value: strings.Join(allowed, ", ")})
		putDict(entries, "headers", headers)
		return e.runWebAfterMiddlewares(call, middlewares, request, runtime.DictFromEntries(entries, nil))
	}
	putDict(entries, "status", runtime.NewInt64(404))
	putDict(entries, "body", runtime.String{Value: "not found"})
	return e.runWebAfterMiddlewares(call, middlewares, request, runtime.DictFromEntries(entries, nil))
}

func lookupWebRoute(app *webApp, method, path string, routeLimit int) (webRoute, runtime.Dict, bool) {
	pathParts := splitWebPath(path)
	app.mu.Lock()
	staticRoute, staticHit := app.staticRoutes[webRouteKey{method, strings.Trim(path, "/")}]
	staticHit = staticHit && staticRoute.ordinal < routeLimit
	routes := app.dynamicRoutes[webRouteKey{method: method}]
	var prefixed []webRoute
	if len(pathParts) > 0 {
		prefixed = app.dynamicRoutes[webRouteKey{method, pathParts[0]}]
	}
	app.mu.Unlock()
	if staticHit {
		return staticRoute, runtime.NewDict(), true
	}
	var matched webRoute
	params := runtime.Dict{}
	found := false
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
	return matched, params, found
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
	if instance, ok := responseObject(response); ok {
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
		return nil, native.OptionValueError("%s response must be dict", call.Callee.String())
	}
	name, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s header name must be string", call.Callee.String())
	}
	value, ok := args[2].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s header value must be string", call.Callee.String())
	}
	out := copyDict(response)
	headersValue, ok := dictField(out, "headers")
	headers := runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	canonical := http.CanonicalHeaderKey(name.Value)
	var cookies []string
	if ok {
		existing, ok := headersValue.(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("%s response.headers must be dict", call.Callee.String())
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
			return nil, native.OptionValueError("%s response Set-Cookie must be string or list<string>", call.Callee.String())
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
		return nil, native.OptionValueError("%s descriptor must be dict", call.Callee.String())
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
		return nil, native.OptionValueError("%s request must be dict", call.Callee.String())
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
		return nil, native.OptionValueError("%s request body must be string or bytes (got %s)", call.Callee.String(), bodyValue.TypeName())
	}

	reader := multipart.NewReader(bodyReader, boundary)
	fieldsEntries := map[string]runtime.DictEntry{}
	filesEntries := map[string]runtime.DictEntry{}
	fieldValues := map[string]runtime.DictEntry{}
	fileValues := map[string]runtime.DictEntry{}
	for {
		part, err := reader.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%s read part: %v", call.Callee.String(), err)
		}
		name := part.FormName()
		_, disposition, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		rawFilename := disposition["filename"]
		decoded, err := native.DecodeEncodedWords(rawFilename)
		if err != nil {
			_ = part.Close()
			return nil, fmt.Errorf("%s part %q filename: %v", call.Callee.String(), name, err)
		}
		filename := native.BaseFileName(decoded)
		data, err := io.ReadAll(part)
		_ = part.Close()
		if err != nil {
			return nil, fmt.Errorf("%s read part body: %v", call.Callee.String(), err)
		}
		if rawFilename == "" {
			value := runtime.String{Value: string(data)}
			putDict(fieldsEntries, name, value)
			appendDictList(fieldValues, name, value)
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
		file := runtime.DictFromEntries(fileEntries, nil)
		putDict(filesEntries, name, file)
		appendDictList(fileValues, name, file)
	}

	out := map[string]runtime.DictEntry{}
	putDict(out, "fields", runtime.DictFromEntries(fieldsEntries, nil))
	putDict(out, "files", runtime.DictFromEntries(filesEntries, nil))
	putDict(out, "fieldValues", runtime.DictFromEntries(fieldValues, nil))
	putDict(out, "fileValues", runtime.DictFromEntries(fileValues, nil))
	return runtime.DictFromEntries(out, nil), nil
}

func appendDictList(entries map[string]runtime.DictEntry, key string, value runtime.Value) {
	if entry, ok := entries[native.DictKey(runtime.String{Value: key})]; ok {
		list := entry.Value.(*runtime.List)
		list.Elements = append(list.Elements, value)
		return
	}
	putDict(entries, key, &runtime.List{Elements: []runtime.Value{value}})
}

func (e *Evaluator) webApp(value runtime.Value) (*webApp, error) {
	id, err := native.WebAppHandle.ID(value)
	if err != nil {
		return nil, err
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

// withWebRoutePath keeps path raw, since a trailing slash matters to redirects, and adds the path the router matches on.
func withWebRoutePath(request runtime.Dict) runtime.Dict {
	path, ok := dictStringField(request, "path")
	if !ok || path == "" {
		return request
	}
	out := copyDict(request)
	putDictV(out, "routePath", runtime.String{Value: "/" + strings.Trim(path, "/")})
	return out
}

func splitWebPath(path string) []string {
	path = strings.Trim(path, "/")
	if path == "" {
		return []string{}
	}
	return strings.Split(path, "/")
}
