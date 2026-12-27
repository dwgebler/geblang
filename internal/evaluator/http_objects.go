package evaluator

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	neturl "net/url"
	"strings"
	"time"

	"geblang/internal/native"
	"geblang/internal/runtime"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

func (e *Evaluator) httpClientObjectClasses() []*runtime.Class {
	resolveURL := func(base, rel string) string {
		if base == "" || strings.HasPrefix(rel, "http://") || strings.HasPrefix(rel, "https://") {
			return rel
		}
		return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(rel, "/")
	}

	applyDefaultHeaders := func(h *httpClientHandle, req *http.Request) {
		applyDefaultUserAgent(req)
		for key, vals := range h.headers {
			for i, v := range vals {
				if i == 0 {
					req.Header.Set(key, v)
				} else {
					req.Header.Add(key, v)
				}
			}
		}
	}

	getClientHandle := func(this *runtime.Instance) (*httpClientHandle, error) {
		id, ok := handleField(this, native.HTTPClientHandle)
		if !ok {
			return nil, fmt.Errorf("invalid client handle")
		}
		e.httpClientMu.Lock()
		defer e.httpClientMu.Unlock()
		h, ok := e.lookupHTTPClient(id)
		if !ok {
			return nil, fmt.Errorf("client handle not found")
		}
		return h, nil
	}

	newJarInst := func(id int64) *runtime.Instance {
		return runtime.NewInstance(e.httpCookieJarClass, map[string]runtime.Value{"handle": native.HTTPCookieJarHandle.Value(id)})
	}

	// CookieJar class
	cookieJarClass := &runtime.Class{
		Name:    "CookieJar",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
	}
	cookieJarClass.Methods["cookies"] = []runtime.Function{{Name: "cookies", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("CookieJar.cookies expects url argument")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("CookieJar.cookies url must be string")
		}
		id, ok := handleField(this, native.HTTPCookieJarHandle)
		if !ok {
			return nil, fmt.Errorf("invalid jar handle")
		}
		e.httpCookieJarMu.Lock()
		jar, ok := e.lookupCookieJar(id)
		e.httpCookieJarMu.Unlock()
		if !ok {
			return nil, fmt.Errorf("jar handle not found")
		}
		parsedURL, err := neturl.Parse(urlStr.Value)
		if err != nil {
			return nil, fmt.Errorf("CookieJar.cookies invalid url: %v", err)
		}
		cookies := jar.Cookies(parsedURL)
		elems := make([]runtime.Value, 0, len(cookies))
		for _, c := range cookies {
			entries := map[string]runtime.DictEntry{}
			putDict(entries, "name", runtime.String{Value: c.Name})
			putDict(entries, "value", runtime.String{Value: c.Value})
			putDict(entries, "domain", runtime.String{Value: c.Domain})
			putDict(entries, "path", runtime.String{Value: c.Path})
			putDict(entries, "secure", runtime.Bool{Value: c.Secure})
			putDict(entries, "httpOnly", runtime.Bool{Value: c.HttpOnly})
			elems = append(elems, runtime.DictFromEntries(entries, nil))
		}
		return &runtime.List{Elements: elems}, nil
	}}}
	cookieJarClass.Methods["setcookies"] = []runtime.Function{{Name: "setCookies", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("CookieJar.setCookies expects (url, list<dict>)")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("CookieJar.setCookies url must be string")
		}
		list, ok := args[1].(*runtime.List)
		if !ok {
			return nil, fmt.Errorf("CookieJar.setCookies expects a list of cookies")
		}
		id, ok := handleField(this, native.HTTPCookieJarHandle)
		if !ok {
			return nil, fmt.Errorf("invalid jar handle")
		}
		e.httpCookieJarMu.Lock()
		jar, found := e.lookupCookieJar(id)
		e.httpCookieJarMu.Unlock()
		if !found {
			return nil, fmt.Errorf("jar handle not found")
		}
		parsedURL, err := neturl.Parse(urlStr.Value)
		if err != nil {
			return nil, fmt.Errorf("CookieJar.setCookies invalid url: %v", err)
		}
		cookies := make([]*http.Cookie, 0, len(list.Elements))
		for i, el := range list.Elements {
			d, ok := el.(runtime.Dict)
			if !ok {
				return nil, fmt.Errorf("CookieJar.setCookies element %d is not a dict", i)
			}
			name, _ := dictStringField(d, "name")
			value, _ := dictStringField(d, "value")
			if name == "" {
				return nil, fmt.Errorf("CookieJar.setCookies element %d missing name", i)
			}
			c := &http.Cookie{Name: name, Value: value}
			if domain, ok := dictStringField(d, "domain"); ok {
				c.Domain = domain
			}
			if path, ok := dictStringField(d, "path"); ok {
				c.Path = path
			}
			if secure, ok := dictBoolField(d, "secure"); ok {
				c.Secure = secure
			}
			if httpOnly, ok := dictBoolField(d, "httpOnly"); ok {
				c.HttpOnly = httpOnly
			}
			cookies = append(cookies, c)
		}
		jar.SetCookies(parsedURL, cookies)
		return runtime.Null{}, nil
	}}}
	cookieJarClass.Methods["receivecookies"] = []runtime.Function{{Name: "receiveCookies", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("CookieJar.receiveCookies expects (url, headers)")
		}
		address, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("CookieJar.receiveCookies url must be string")
		}
		parsed, err := neturl.Parse(address.Value)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			return nil, fmt.Errorf("CookieJar.receiveCookies requires an absolute HTTP(S) URL")
		}
		headers, ok := args[1].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("CookieJar.receiveCookies headers must be a dict")
		}
		response := &http.Response{Header: http.Header{}}
		var headerErr error
		headers.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			key, ok := entry.Key.(runtime.String)
			if !ok {
				headerErr = native.OptionValueError("CookieJar.receiveCookies header names must be strings")
				return false
			}
			if !strings.EqualFold(key.Value, "Set-Cookie") {
				return true
			}
			switch value := entry.Value.(type) {
			case runtime.String:
				response.Header.Add("Set-Cookie", value.Value)
			case *runtime.List:
				for _, item := range value.Elements {
					text, ok := item.(runtime.String)
					if !ok {
						headerErr = native.OptionValueError("CookieJar.receiveCookies Set-Cookie values must be strings")
						return false
					}
					response.Header.Add("Set-Cookie", text.Value)
				}
			default:
				headerErr = native.OptionValueError("CookieJar.receiveCookies Set-Cookie must be a string or list of strings")
				return false
			}
			return true
		})
		if headerErr != nil {
			return nil, headerErr
		}
		jar, err := e.cookieJarFromValue(this, "CookieJar.receiveCookies")
		if err != nil {
			return nil, err
		}
		jar.SetCookies(parsed, response.Cookies())
		return runtime.Null{}, nil
	}}}
	cookieJarClass.Methods["clear"] = []runtime.Function{{Name: "clear", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		id, ok := handleField(this, native.HTTPCookieJarHandle)
		if !ok {
			return nil, fmt.Errorf("invalid jar handle")
		}
		newJar, _ := cookiejar.New(nil)
		e.httpCookieJarMu.Lock()
		ensureMap(&e.httpCookieJars)[id] = newJar
		e.httpCookieJarMu.Unlock()
		return runtime.Null{}, nil
	}}}

	// Client class
	clientClass := &runtime.Class{
		Name:    "Client",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
	}
	clientClass.Methods["get"] = []runtime.Function{{Name: "get", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("Client.get expects url and optional headers")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.get url must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodGet, resolveURL(h.baseURL, urlStr.Value), nil)
		if err != nil {
			return nil, err
		}
		applyDefaultHeaders(h, req)
		if len(args) == 2 {
			if err := applyRequestHeaders("Client.get", req, args[1]); err != nil {
				return nil, err
			}
		}
		return h.do(h.client, req)
	}}}
	clientClass.Methods["post"] = []runtime.Function{{Name: "post", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return nil, fmt.Errorf("Client.post expects url, body, and optional headers")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.post url must be string")
		}
		body, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.post body must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodPost, resolveURL(h.baseURL, urlStr.Value), strings.NewReader(body.Value))
		if err != nil {
			return nil, err
		}
		applyDefaultHeaders(h, req)
		if len(args) == 3 {
			if err := applyRequestHeaders("Client.post", req, args[2]); err != nil {
				return nil, err
			}
		}
		return h.do(h.client, req)
	}}}
	clientClass.Methods["request"] = []runtime.Function{{Name: "request", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.request expects one options dict")
		}
		opts, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("Client.request options must be dict")
		}
		if err := native.CheckOptionKeys(opts, "Client.request", httpClientRequestKeys); err != nil {
			return nil, err
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		method, body, err := requestSpecShape(opts, "Client.request options.")
		if err != nil {
			return nil, err
		}
		if method == "" {
			method = "GET"
		}
		urlStr, err := requiredURLOption(opts, "Client.request")
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(method, resolveURL(h.baseURL, urlStr), strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		applyDefaultHeaders(h, req)
		if hdrs, ok := dictField(opts, "headers"); ok {
			if err := applyRequestHeaders("Client.request", req, hdrs); err != nil {
				return nil, err
			}
		}
		client := h.client
		if ms, ok, err := optionNonNegativeInt(opts, "timeoutMs", "Client.request options.timeoutMs"); err != nil {
			return nil, err
		} else if ok {
			configured := *h.client
			configured.Timeout = time.Duration(ms) * time.Millisecond
			client = &configured
		}
		client, err = httpClientWithRedirectOptions(client, opts, "Client.request")
		if err != nil {
			return nil, err
		}
		retry, err := httpRetryOptionsFromDict(opts)
		if err != nil {
			return nil, err
		}
		if retry.maxResponseBytes == 0 {
			retry.maxResponseBytes = h.maxResponseBytes
		}
		if retry.phase, err = parseHTTPPhaseTimeouts(opts, "Client.request", h.phase); err != nil {
			return nil, err
		}
		return doHTTPRequestWithRetries(client, req, retry)
	}}}
	clientClass.Methods["settimeout"] = []runtime.Function{{Name: "setTimeout", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.setTimeout expects milliseconds argument")
		}
		ms, ok := toInt64(args[0])
		if !ok {
			return nil, native.OptionValueError("Client.setTimeout argument must be int")
		}
		if ms < 0 {
			return nil, native.OptionValueError("Client.setTimeout argument must be a non-negative int")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		h.client.Timeout = time.Duration(ms) * time.Millisecond
		return runtime.Null{}, nil
	}}}
	clientClass.Methods["setbaseurl"] = []runtime.Function{{Name: "setBaseUrl", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.setBaseUrl expects url argument")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.setBaseUrl argument must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		h.baseURL = urlStr.Value
		return runtime.Null{}, nil
	}}}
	clientClass.Methods["setdefaultheader"] = []runtime.Function{{Name: "setDefaultHeader", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Client.setDefaultHeader expects name and value arguments")
		}
		name, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.setDefaultHeader name must be string")
		}
		val, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.setDefaultHeader value must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		h.headers.Set(name.Value, val.Value)
		return runtime.Null{}, nil
	}}}
	clientClass.Methods["attachcookiejar"] = []runtime.Function{{Name: "attachCookieJar", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.attachCookieJar expects a CookieJar argument")
		}
		jarInst, ok := args[0].(*runtime.Instance)
		if !ok {
			return nil, native.OptionValueError("Client.attachCookieJar argument must be a CookieJar instance")
		}
		jarIDVal, ok := handleField(jarInst, native.HTTPCookieJarHandle)
		if !ok {
			return nil, fmt.Errorf("Client.attachCookieJar invalid jar instance")
		}
		e.httpCookieJarMu.Lock()
		jar, ok := e.lookupCookieJar(jarIDVal)
		e.httpCookieJarMu.Unlock()
		if !ok {
			return nil, fmt.Errorf("Client.attachCookieJar jar not found")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		h.client.Jar = jar
		return runtime.Null{}, nil
	}}}
	clientClass.Methods["cookiejar"] = []runtime.Function{{Name: "cookieJar", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		e.httpCookieJarMu.Lock()
		defer e.httpCookieJarMu.Unlock()
		for id, jar := range e.httpCookieJars {
			if jar == h.client.Jar {
				return newJarInst(id), nil
			}
		}
		jar, _ := cookiejar.New(nil)
		h.client.Jar = jar
		id := e.newHandleID()
		ensureMap(&e.httpCookieJars)[id] = jar
		return newJarInst(id), nil
	}}}

	// Helpers for async and batch operations
	doHTTPRequestAsync := func(h *httpClientHandle, client *http.Client, req *http.Request, phase httpPhaseTimeouts) *runtime.Task {
		task := runtime.NewTask()
		go func() {
			result, err := h.doWith(client, req, phase)
			task.Complete(result, err)
		}()
		return task
	}

	buildRequestFromSpec := func(h *httpClientHandle, spec runtime.Dict, label string) (*http.Request, string, error) {
		prefix := label + " request spec "
		if label == "Client.requestAsync" {
			prefix = label + " options."
		}
		method, body, err := requestSpecShape(spec, prefix)
		if err != nil {
			return nil, "", err
		}
		if method == "" {
			method = "GET"
		}
		method = strings.ToUpper(method)
		urlValue, found := dictField(spec, "url")
		if !found {
			return nil, "", fmt.Errorf("request spec missing url")
		}
		urlText, ok := urlValue.(runtime.String)
		if !ok {
			return nil, "", native.OptionValueError("request spec url must be a string")
		}
		urlStr := urlText.Value
		resolvedURL := urlStr
		if h != nil {
			resolvedURL = resolveURL(h.baseURL, urlStr)
		}
		req, err := http.NewRequest(method, resolvedURL, strings.NewReader(body))
		if err != nil {
			return nil, resolvedURL, err
		}
		if h != nil {
			applyDefaultHeaders(h, req)
		}
		if hdrs, ok := dictField(spec, "headers"); ok {
			if err := applyRequestHeaders(label, req, hdrs); err != nil {
				return nil, resolvedURL, err
			}
		}
		return req, resolvedURL, nil
	}

	clientClass.Methods["getasync"] = []runtime.Function{{Name: "getAsync", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("Client.getAsync expects url and optional headers")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.getAsync url must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodGet, resolveURL(h.baseURL, urlStr.Value), nil)
		if err != nil {
			return nil, err
		}
		applyDefaultHeaders(h, req)
		if len(args) == 2 {
			if err := applyRequestHeaders("Client.getAsync", req, args[1]); err != nil {
				return nil, err
			}
		}
		return doHTTPRequestAsync(h, h.client, req, h.phase), nil
	}}}
	clientClass.Methods["postasync"] = []runtime.Function{{Name: "postAsync", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 2 || len(args) > 3 {
			return nil, fmt.Errorf("Client.postAsync expects url, body, and optional headers")
		}
		urlStr, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.postAsync url must be string")
		}
		body, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Client.postAsync body must be string")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequest(http.MethodPost, resolveURL(h.baseURL, urlStr.Value), strings.NewReader(body.Value))
		if err != nil {
			return nil, err
		}
		applyDefaultHeaders(h, req)
		if len(args) == 3 {
			if err := applyRequestHeaders("Client.postAsync", req, args[2]); err != nil {
				return nil, err
			}
		}
		return doHTTPRequestAsync(h, h.client, req, h.phase), nil
	}}}
	clientClass.Methods["requestasync"] = []runtime.Function{{Name: "requestAsync", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.requestAsync expects one options dict")
		}
		opts, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("Client.requestAsync options must be dict")
		}
		if err := native.CheckOptionKeys(opts, "Client.requestAsync", httpClientAsyncKeys); err != nil {
			return nil, err
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		req, _, err := buildRequestFromSpec(h, opts, "Client.requestAsync")
		if err != nil {
			return nil, err
		}
		client := h.client
		if ms, ok, err := optionNonNegativeInt(opts, "timeoutMs", "Client.requestAsync options.timeoutMs"); err != nil {
			return nil, err
		} else if ok {
			configured := *h.client
			configured.Timeout = time.Duration(ms) * time.Millisecond
			client = &configured
		}
		client, err = httpClientWithRedirectOptions(client, opts, "Client.requestAsync")
		if err != nil {
			return nil, err
		}
		phase, err := parseHTTPPhaseTimeouts(opts, "Client.requestAsync", h.phase)
		if err != nil {
			return nil, err
		}
		return doHTTPRequestAsync(h, client, req, phase), nil
	}}}

	// FetchStream class - completion-ordered streaming parallel fetch
	fetchStreamClass := &runtime.Class{
		Name:    "FetchStream",
		Fields:  []runtime.Field{{Name: "handle"}},
		Methods: map[string][]runtime.Function{},
	}

	getFetchStreamHandle := func(this *runtime.Instance) (*httpFetchStreamHandle, error) {
		id, ok := handleField(this, native.HTTPFetchStreamHandle)
		if !ok {
			return nil, fmt.Errorf("invalid fetch stream handle")
		}
		e.httpFetchStreamMu.Lock()
		defer e.httpFetchStreamMu.Unlock()
		sh, ok := e.httpFetchStreams[id]
		if !ok {
			return nil, fmt.Errorf("fetch stream handle not found")
		}
		return sh, nil
	}

	releaseFetchStream := func(this *runtime.Instance) {
		if id, ok := handleField(this, native.HTTPFetchStreamHandle); ok {
			e.httpFetchStreamMu.Lock()
			delete(e.httpFetchStreams, id)
			e.releaseHandle(id)
			e.httpFetchStreamMu.Unlock()
		}
	}
	nextFn := func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		sh, err := getFetchStreamHandle(this)
		if err != nil {
			return runtime.Null{}, nil
		}
		sh.mu.Lock()
		if sh.read >= sh.total {
			sh.mu.Unlock()
			return runtime.Null{}, nil
		}
		sh.mu.Unlock()
		result := <-sh.ch
		sh.mu.Lock()
		sh.read++
		done := sh.read >= sh.total
		sh.mu.Unlock()
		if done {
			releaseFetchStream(this)
		}
		return result, nil
	}
	fetchStreamClass.Methods["next"] = []runtime.Function{{Name: "next", Native: nextFn}}
	fetchStreamClass.Methods["nextasync"] = []runtime.Function{{Name: "nextAsync", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		task := runtime.NewTask()
		go func() {
			result, err := nextFn(this, args)
			task.Complete(result, err)
		}()
		return task, nil
	}}}
	fetchStreamClass.Methods["remaining"] = []runtime.Function{{Name: "remaining", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		sh, err := getFetchStreamHandle(this)
		if err != nil {
			return runtime.NewInt64(0), nil
		}
		sh.mu.Lock()
		defer sh.mu.Unlock()
		return runtime.NewInt64(int64(sh.total - sh.read)), nil
	}}}
	fetchStreamClass.Methods["done"] = []runtime.Function{{Name: "done", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		sh, err := getFetchStreamHandle(this)
		if err != nil {
			return runtime.Bool{Value: true}, nil
		}
		sh.mu.Lock()
		defer sh.mu.Unlock()
		return runtime.Bool{Value: sh.read >= sh.total}, nil
	}}}

	buildClientStreamRequest := func(h *httpClientHandle, el runtime.Value) (*http.Request, error) {
		switch v := el.(type) {
		case runtime.Dict:
			req, _, err := buildRequestFromSpec(h, v, "Client.fetchStream request spec")
			return req, err
		case *runtime.Instance:
			if v.Class != nil && strings.EqualFold(v.Class.Name, "Builder") {
				req, _, err := httpRequestFromBuilder(v)
				return req, err
			}
		}
		return nil, native.OptionValueError("request must be a dict spec or a request Builder")
	}

	spawnFetchStream := func(h *httpClientHandle, specs []runtime.Value) (*runtime.Instance, error) {
		ch := make(chan runtime.Value, len(specs))
		sh := &httpFetchStreamHandle{ch: ch, total: len(specs)}
		e.httpFetchStreamMu.Lock()
		id := e.newHandleID()
		ensureMap(&e.httpFetchStreams)[id] = sh
		e.httpFetchStreamMu.Unlock()
		for i, specVal := range specs {
			runtime.AsyncEnter()
			go func(idx int, sv runtime.Value) {
				defer runtime.AsyncLeave()
				req, reqErr := buildClientStreamRequest(h, sv)
				resolvedURL := ""
				if req != nil {
					resolvedURL = req.URL.String()
				}
				if reqErr != nil {
					ch <- httpStreamResult(httpErrorResult(reqErr), idx, resolvedURL)
					return
				}
				var result runtime.Value
				var doErr error
				if h != nil {
					result, doErr = h.do(h.client, req)
				} else {
					result, doErr = doHTTPRequest(defaultHTTPClient, req)
				}
				if doErr != nil {
					ch <- httpStreamResult(httpErrorResult(doErr), idx, resolvedURL)
					return
				}
				ch <- httpStreamResult(result, idx, resolvedURL)
			}(i, specVal)
		}
		return runtime.NewInstance(fetchStreamClass, map[string]runtime.Value{"handle": native.HTTPFetchStreamHandle.Value(id)}), nil
	}

	clientClass.Methods["fetchall"] = []runtime.Function{{Name: "fetchAll", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) < 1 || len(args) > 2 {
			return nil, fmt.Errorf("Client.fetchAll expects a list of requests and optional options")
		}
		list, ok := args[0].(*runtime.List)
		if !ok {
			return nil, native.OptionValueError("Client.fetchAll argument must be a list")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		if err := checkHTTPBatchSpecs(list.Elements, "Client.fetchAll"); err != nil {
			return nil, err
		}
		limit, err := httpBatchLimit(args, 1, "Client.fetchAll")
		if err != nil {
			return nil, err
		}
		prepare := func(el runtime.Value) (*http.Request, *http.Client, error) {
			switch v := el.(type) {
			case runtime.Dict:
				req, _, reqErr := buildRequestFromSpec(h, v, "Client.fetchAll request spec")
				return req, h.client, reqErr
			case *runtime.Instance:
				if v.Class != nil && strings.EqualFold(v.Class.Name, "Builder") {
					req, _, reqErr := httpRequestFromBuilder(v)
					return req, h.client, reqErr
				}
			}
			return nil, nil, native.OptionValueError("request must be a dict spec or a request Builder")
		}
		return httpRunBatch(list.Items(), limit, prepare), nil
	}}}
	clientClass.Methods["fetchstream"] = []runtime.Function{{Name: "fetchStream", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Client.fetchStream expects a list of request specs")
		}
		list, ok := args[0].(*runtime.List)
		if !ok {
			return nil, native.OptionValueError("Client.fetchStream argument must be a list")
		}
		h, err := getClientHandle(this)
		if err != nil {
			return nil, err
		}
		if err := checkHTTPBatchSpecs(list.Elements, "Client.fetchStream"); err != nil {
			return nil, err
		}
		return spawnFetchStream(h, list.Items())
	}}}

	// RequestBuilder class
	builderClass := &runtime.Class{
		Name: "Builder",
		Fields: []runtime.Field{
			{Name: "_url"}, {Name: "_method"}, {Name: "_body"},
			{Name: "_timeoutMs"}, {Name: "_headers"}, {Name: "_query"},
		},
		Methods: map[string][]runtime.Function{},
	}
	builderClass.Methods["method"] = []runtime.Function{{Name: "method", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.method expects one argument")
		}
		m, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.method argument must be string")
		}
		this.SetField("_method", m)
		return this, nil
	}}}
	builderClass.Methods["header"] = []runtime.Function{{Name: "header", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Builder.header expects name and value arguments")
		}
		name, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.header name must be string")
		}
		val, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.header value must be string")
		}
		var hdrs runtime.HTTPHeaders
		if existing, ok := this.Field("_headers").(runtime.HTTPHeaders); ok {
			hdrs = existing
		} else {
			hdrs = runtime.HTTPHeaders{Values: map[string][]string{}}
		}
		hdrs.Values[http.CanonicalHeaderKey(name.Value)] = []string{val.Value}
		this.SetField("_headers", hdrs)
		return this, nil
	}}}
	builderClass.Methods["body"] = []runtime.Function{{Name: "body", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.body expects one argument")
		}
		b, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.body argument must be string")
		}
		this.SetField("_body", b)
		return this, nil
	}}}
	builderClass.Methods["timeout"] = []runtime.Function{{Name: "timeout", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.timeout expects milliseconds argument")
		}
		if !native.IsInt(args[0]) {
			return nil, native.OptionValueError("Builder.timeout argument must be int")
		}
		if ms, _ := native.AsInt64(args[0]); ms < 0 {
			return nil, native.OptionValueError("Builder.timeout argument must be a non-negative int")
		}
		this.SetField("_timeoutMs", args[0])
		return this, nil
	}}}
	builderClass.Methods["send"] = []runtime.Function{{Name: "send", Native: func(this *runtime.Instance, _ []runtime.Value) (runtime.Value, error) {
		req, client, err := httpRequestFromBuilder(this)
		if err != nil {
			return nil, err
		}
		return doHTTPRequest(client, req)
	}}}

	cloneBuilder := func(this *runtime.Instance) *runtime.Instance {
		fields := make(map[string]runtime.Value, this.FieldCount())
		for k, v := range this.Fields() {
			fields[k] = v
		}
		if h, ok := this.Field("_headers").(runtime.HTTPHeaders); ok {
			nh := runtime.HTTPHeaders{Values: map[string][]string{}}
			for k, vs := range h.Values {
				nh.Values[k] = append([]string(nil), vs...)
			}
			fields["_headers"] = nh
		}
		if q, ok := this.Field("_query").(*runtime.List); ok {
			fields["_query"] = &runtime.List{Elements: append([]runtime.Value(nil), q.Elements...)}
		}
		return runtime.NewInstance(this.Class, fields)
	}
	setBuilderHeader := func(this *runtime.Instance, name, value string) {
		hdrs, ok := this.Field("_headers").(runtime.HTTPHeaders)
		if !ok {
			hdrs = runtime.HTTPHeaders{Values: map[string][]string{}}
			this.SetField("_headers", hdrs)
		}
		hdrs.Values[http.CanonicalHeaderKey(name)] = []string{value}
	}

	builderClass.Methods["withmethod"] = []runtime.Function{{Name: "withMethod", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withMethod expects one argument")
		}
		m, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withMethod argument must be string")
		}
		next := cloneBuilder(this)
		next.SetField("_method", m)
		return next, nil
	}}}
	builderClass.Methods["withheader"] = []runtime.Function{{Name: "withHeader", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Builder.withHeader expects name and value arguments")
		}
		name, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withHeader name must be string")
		}
		val, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withHeader value must be string")
		}
		next := cloneBuilder(this)
		setBuilderHeader(next, name.Value, val.Value)
		return next, nil
	}}}
	builderClass.Methods["withheaders"] = []runtime.Function{{Name: "withHeaders", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withHeaders expects a dict argument")
		}
		dict, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("Builder.withHeaders argument must be a dict")
		}
		next := cloneBuilder(this)
		for _, entry := range dict.ForEachEntry {
			name, ok := entry.Key.(runtime.String)
			if !ok {
				return nil, native.OptionValueError("Builder.withHeaders keys must be strings")
			}
			val, ok := entry.Value.(runtime.String)
			if !ok {
				return nil, native.OptionValueError("Builder.withHeaders values must be strings")
			}
			setBuilderHeader(next, name.Value, val.Value)
		}
		return next, nil
	}}}
	builderClass.Methods["withquery"] = []runtime.Function{{Name: "withQuery", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Builder.withQuery expects name and value arguments")
		}
		name, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withQuery name must be string")
		}
		val, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withQuery value must be string")
		}
		next := cloneBuilder(this)
		list, ok := next.Field("_query").(*runtime.List)
		if !ok {
			list = &runtime.List{}
		}
		pair := &runtime.List{Elements: []runtime.Value{name, val}}
		next.SetField("_query", &runtime.List{Elements: append(append([]runtime.Value(nil), list.Elements...), pair)})
		return next, nil
	}}}
	builderClass.Methods["withbody"] = []runtime.Function{{Name: "withBody", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withBody expects one argument")
		}
		b, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withBody argument must be string")
		}
		next := cloneBuilder(this)
		next.SetField("_body", b)
		next.DeleteField("_bodyFile")
		return next, nil
	}}}
	builderClass.Methods["withbodyfile"] = []runtime.Function{{Name: "withBodyFile", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withBodyFile expects one argument (path)")
		}
		p, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withBodyFile argument must be a path string")
		}
		next := cloneBuilder(this)
		next.SetField("_bodyFile", p)
		next.DeleteField("_body")
		return next, nil
	}}}
	builderClass.Methods["withjson"] = []runtime.Function{callerMethod("withJson", func(caller any, this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withJson expects one argument")
		}
		encoded, err := native.EncodeJSONValueCtx(e.callerFrom(caller).conversion(), args[0])
		if err != nil {
			return nil, err
		}
		next := cloneBuilder(this)
		next.SetField("_body", runtime.String{Value: encoded})
		next.DeleteField("_bodyFile")
		setBuilderHeader(next, "Content-Type", "application/json")
		return next, nil
	})}
	builderClass.Methods["withbearer"] = []runtime.Function{{Name: "withBearer", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withBearer expects a token argument")
		}
		token, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withBearer token must be string")
		}
		next := cloneBuilder(this)
		setBuilderHeader(next, "Authorization", "Bearer "+token.Value)
		return next, nil
	}}}
	builderClass.Methods["withbasicauth"] = []runtime.Function{{Name: "withBasicAuth", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 2 {
			return nil, fmt.Errorf("Builder.withBasicAuth expects user and password arguments")
		}
		user, ok := args[0].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withBasicAuth user must be string")
		}
		pass, ok := args[1].(runtime.String)
		if !ok {
			return nil, native.OptionValueError("Builder.withBasicAuth password must be string")
		}
		next := cloneBuilder(this)
		creds := base64.StdEncoding.EncodeToString([]byte(user.Value + ":" + pass.Value))
		setBuilderHeader(next, "Authorization", "Basic "+creds)
		return next, nil
	}}}
	builderClass.Methods["withtimeout"] = []runtime.Function{{Name: "withTimeout", Native: func(this *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
		if len(args) != 1 {
			return nil, fmt.Errorf("Builder.withTimeout expects milliseconds argument")
		}
		if !native.IsInt(args[0]) {
			return nil, native.OptionValueError("Builder.withTimeout argument must be int")
		}
		if ms, _ := native.AsInt64(args[0]); ms < 0 {
			return nil, native.OptionValueError("Builder.withTimeout argument must be a non-negative int")
		}
		next := cloneBuilder(this)
		next.SetField("_timeoutMs", args[0])
		return next, nil
	}}}

	return []*runtime.Class{cookieJarClass, clientClass, builderClass, fetchStreamClass}
}

// httpRequestFromBuilder materialises an *http.Request and the client to
// run it from a Builder instance's fields. Shared by Builder.send and the

func (h *httpClientHandle) do(client *http.Client, req *http.Request) (runtime.Value, error) {
	return h.doWith(client, req, h.phase)
}

func (h *httpClientHandle) doWith(client *http.Client, req *http.Request, phase httpPhaseTimeouts) (runtime.Value, error) {
	applyDefaultUserAgent(req)
	return doHTTPRequestWithRetries(client, req, httpRetryOptions{maxResponseBytes: h.maxResponseBytes, phase: phase})
}
