package evaluator

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

func serveConfig(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("%s expects no arguments", call.Callee.String())
	}
	cfg, ok := native.ServeConfig()
	if !ok {
		return runtime.Null{}, nil
	}
	return runtime.String{Value: cfg}, nil
}

// serveWantsRequest applies the http.listen rule for whether a handler, called with any further arguments given, receives a Request or the request dict.
func (e *Evaluator) serveWantsRequest(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 0 {
		return nil, fmt.Errorf("%s expects a handler", call.Callee.String())
	}
	return runtime.Bool{Value: e.handlerTakesRequest(args[0], args[1:]...)}, nil
}

// handlerTakesRequest reports whether handler, called with a request and rest, gets a Request object.
func (e *Evaluator) handlerTakesRequest(handler runtime.Value, rest ...runtime.Value) bool {
	fn, ok := callbackFunction(handler)
	if !ok {
		return false
	}
	specs := []callbackArg{e.webRequestCallbackArg(httpRequestDict(sampleRequest(), nil, nil).(runtime.Dict))}
	for _, value := range rest {
		same := func() runtime.Value { return value }
		specs = append(specs, callbackArg{plain: same, object: same})
	}
	_, isObject := callbackArgs(fn, specs...)[0].(*runtime.Instance)
	return isObject
}

func serveAwaitStop(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 0 {
		return nil, fmt.Errorf("%s expects no arguments", call.Callee.String())
	}
	if _, ok := native.ServeConfig(); !ok {
		return nil, fmt.Errorf("%s is only available under geblang serve", call.Callee.String())
	}
	return runtime.String{Value: native.AwaitServeStop()}, nil
}

// serveStopServers stops every listener at once and drains for up to timeoutMs, then closes the connections of handlers still running; it reports whether any were cut off.
func (e *Evaluator) serveStopServers(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects servers and timeoutMs", call.Callee.String())
	}
	timeout, err := rawInt64(args[1], "timeoutMs")
	if err != nil {
		return nil, err
	}
	handles, err := e.serveHandles(call, args[0], false)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeout)*time.Millisecond)
	defer cancel()
	late := make([]bool, len(handles))
	var wg sync.WaitGroup
	for i, handle := range handles {
		wg.Add(1)
		go func() {
			defer wg.Done()
			late[i] = handle.server.Shutdown(ctx) != nil || !handle.inflight.wait(ctx)
		}()
	}
	wg.Wait()
	cut := false
	for i, handle := range handles {
		if late[i] {
			cut = true
			_ = handle.server.Close()
			handle.inflight.closeUpgraded()
		}
	}
	return runtime.Bool{Value: cut}, nil
}

// serveAwaitHandlers waits, without a limit, until every handler of the stopped servers has returned.
func (e *Evaluator) serveAwaitHandlers(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects servers", call.Callee.String())
	}
	handles, err := e.serveHandles(call, args[0], true)
	if err != nil {
		return nil, err
	}
	for _, handle := range handles {
		handle.inflight.wait(context.Background())
		err := waitHTTPServerDone(handle)
		handle.finishStop(err)
		if err != nil {
			return nil, err
		}
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) serveHandles(call *ast.CallExpression, value runtime.Value, take bool) ([]*httpServerHandle, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s expects a list of server handles", call.Callee.String())
	}
	var handles []*httpServerHandle
	for _, el := range list.Elements {
		id, err := native.HTTPServerHandle.ID(el)
		if err != nil {
			return nil, err
		}
		if take {
			if handle, ok := e.takeHTTPServerHandle(id); ok {
				handles = append(handles, handle)
			}
			continue
		}
		e.httpServerMu.Lock()
		handle, ok := e.httpServers[id]
		e.httpServerMu.Unlock()
		if ok {
			handles = append(handles, handle)
		}
	}
	return handles, nil
}

func serveStrings(call *ast.CallExpression, value runtime.Value) ([]string, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s expects list<string> arguments", call.Callee.String())
	}
	out := make([]string, 0, len(list.Elements))
	for _, el := range list.Elements {
		s, ok := el.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s expects list<string> arguments", call.Callee.String())
		}
		out = append(out, s.Value)
	}
	return out, nil
}

// serveSetRoutes installs the document root's routes and their handlers' argument shapes; the root comes from the serve config.
func (e *Evaluator) serveSetRoutes(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects two arguments", call.Callee.String())
	}
	cfg, ok := native.ServeConfig()
	if !ok {
		return nil, fmt.Errorf("%s is only available under geblang serve", call.Callee.String())
	}
	var parsed struct {
		Root string `json:"root"`
	}
	if err := json.Unmarshal([]byte(cfg), &parsed); err != nil || parsed.Root == "" {
		return nil, fmt.Errorf("%s needs a document root", call.Callee.String())
	}
	names, err := serveStrings(call, args[0])
	if err != nil {
		return nil, err
	}
	handlers, ok := args[1].(*runtime.List)
	if !ok || len(handlers.Elements) != len(names) {
		return nil, fmt.Errorf("%s expects one handler per route", call.Callee.String())
	}
	wants := make([]bool, len(names))
	for i, h := range handlers.Elements {
		wants[i] = e.handlerTakesRequest(h)
	}
	routes, err := native.NewServeRoutes(parsed.Root, names, wants)
	if err != nil {
		return nil, err
	}
	native.SetServeRoutes(routes)
	return runtime.Null{}, nil
}

func serveRoute(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects two arguments", call.Callee.String())
	}
	var parts [2]string
	for i, arg := range args {
		switch v := arg.(type) {
		case runtime.String:
			parts[i] = v.Value
		case runtime.Null:
		default:
			return nil, fmt.Errorf("%s expects string arguments", call.Callee.String())
		}
	}
	routes := native.CurrentServeRoutes()
	if routes == nil {
		return nil, fmt.Errorf("%s needs servenative.routes first", call.Callee.String())
	}
	r := routes.Route(parts[0], parts[1])
	entries := map[string]runtime.DictEntry{}
	put := func(key, value string) {
		k := runtime.String{Value: key}
		entries[native.DictKey(k)] = runtime.DictEntry{Key: k, Value: runtime.String{Value: value}}
	}
	put("kind", r.Kind)
	switch r.Kind {
	case "file":
		put("file", r.File)
	case "redirect":
		put("location", r.Location)
	case "page", "index":
		put("route", r.Route)
		put("pathInfo", r.PathInfo)
		pk, rk := runtime.String{Value: "page"}, runtime.String{Value: "request"}
		entries[native.DictKey(pk)] = runtime.DictEntry{Key: pk, Value: runtime.SmallInt{Value: int64(r.Page)}}
		entries[native.DictKey(rk)] = runtime.DictEntry{Key: rk, Value: runtime.Bool{Value: r.Request}}
	}
	return runtime.DictFromEntries(entries, nil), nil
}
