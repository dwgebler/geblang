package evaluator

import (
	"bytes"
	"errors"
	"fmt"
	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"io"
	mrand "math/rand"
	"net/http"
	neturl "net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

func newHTTPRequest(method, address string, body io.Reader) (*http.Request, error) {
	return http.NewRequest(method, native.EncodeAddressQuery(address), body)
}

// batch helpers so a Builder can be passed directly to fetchAll.
func httpRequestFromBuilder(this *runtime.Instance) (*http.Request, *http.Client, error) {
	urlVal, ok := this.Field("_url").(runtime.String)
	if !ok {
		return nil, nil, fmt.Errorf("Builder: url is not set")
	}
	method := "GET"
	if m, ok := this.Field("_method").(runtime.String); ok {
		method = m.Value
	}
	finalURL, err := applyBuilderQuery(urlVal.Value, this.Field("_query"))
	if err != nil {
		return nil, nil, err
	}
	var req *http.Request
	if pathVal, ok := this.Field("_bodyFile").(runtime.String); ok {
		if err := native.RequireRestrictGroup(native.GroupFS, "http.Builder.withBodyFile"); err != nil {
			return nil, nil, err
		}
		// Stream the file as the body; the http client closes it after Do.
		file, err := os.Open(pathVal.Value)
		if err != nil {
			return nil, nil, fmt.Errorf("withBodyFile: %w", err)
		}
		info, err := file.Stat()
		if err != nil {
			file.Close()
			return nil, nil, fmt.Errorf("withBodyFile: %w", err)
		}
		req, err = newHTTPRequest(method, finalURL, file)
		if err != nil {
			file.Close()
			return nil, nil, err
		}
		req.ContentLength = info.Size()
	} else {
		body := ""
		if b, ok := this.Field("_body").(runtime.String); ok {
			body = b.Value
		}
		req, err = newHTTPRequest(method, finalURL, strings.NewReader(body))
		if err != nil {
			return nil, nil, err
		}
	}
	if hdrs, ok := this.Field("_headers").(runtime.HTTPHeaders); ok {
		for key, vals := range hdrs.Values {
			for i, v := range vals {
				if i == 0 {
					req.Header.Set(key, v)
				} else {
					req.Header.Add(key, v)
				}
			}
		}
	}
	client := defaultHTTPClient
	if msField, ok := this.GetField("_timeoutMs"); ok {
		if ms, ok := native.AsInt64(msField); ok {
			client = newHTTPClient(time.Duration(ms) * time.Millisecond)
		}
	}
	return req, client, nil
}

// applyBuilderQuery appends builder query pairs to a URL. The query value
// is a list of [name, value] pairs captured by Builder.withQuery.
func applyBuilderQuery(rawURL string, queryVal runtime.Value) (string, error) {
	list, ok := queryVal.(*runtime.List)
	if !ok || len(list.Elements) == 0 {
		return rawURL, nil
	}
	parsed, err := neturl.Parse(native.EncodeAddressQuery(rawURL))
	if err != nil {
		return "", err
	}
	q := neturl.Values{}
	for _, el := range list.Elements {
		pair, ok := el.(*runtime.List)
		if !ok || len(pair.Elements) != 2 {
			continue
		}
		name, _ := pair.Elements[0].(runtime.String)
		val, _ := pair.Elements[1].(runtime.String)
		q.Add(name.Value, val.Value)
	}
	existing := strings.TrimSuffix(parsed.RawQuery, "&")
	if existing != "" && len(q) > 0 {
		existing += "&"
	}
	parsed.RawQuery = existing + q.Encode()
	return parsed.String(), nil
}

// httpBodyReader converts a Geblang body value into an io.Reader the
// HTTP client can consume. Strings and bytes use in-memory readers
// (Content-Length is set automatically by net/http). An IOStream
// hands back its underlying reader, which produces chunked
// transfer-encoding for unknown-length bodies. Returns (nil, nil) for
// runtime.Null so callers can build requests without a body.
func (e *Evaluator) httpBodyReader(value runtime.Value, label string) (io.Reader, error) {
	switch v := value.(type) {
	case nil, runtime.Null:
		return nil, nil
	case runtime.String:
		return strings.NewReader(v.Value), nil
	case runtime.Bytes:
		return bytes.NewReader(v.Value), nil
	case runtime.NativeObject:
		if v.Kind == "IOStream" || v.Kind == "IOCapture" {
			handle, err := e.ioStreamHandle(v)
			if err != nil {
				return nil, err
			}
			if handle.reader == nil {
				return nil, fmt.Errorf("%s body stream is not readable", label)
			}
			if handle.bufReader != nil {
				return handle.bufReader, nil
			}
			return handle.reader, nil
		}
		if native.FileHandle.Is(v) {
			file, err := e.fileHandle(v)
			if err != nil {
				return nil, err
			}
			// The handle is borrowed: hiding Close stops the HTTP client closing the caller's file.
			return struct{ io.Reader }{file}, nil
		}
	case *runtime.Instance:
		if v == nil {
			break
		}
		inner, ok := v.GetField("handle")
		if !ok {
			break
		}
		if _, ok := inner.(runtime.NativeObject); ok {
			return e.httpBodyReader(inner, label)
		}
	}
	return nil, native.OptionValueError("%s body must be string, bytes, or IOStream (got %s)", label, value.TypeName())
}

func (e *Evaluator) httpRequest(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	// One-arg form starts a fluent request builder; the three/four-arg
	// form issues a request directly.
	if len(args) == 1 {
		return e.httpBuild(call, args)
	}
	if len(args) < 3 || len(args) > 5 {
		return nil, fmt.Errorf("%s expects a url, or method, url, body and optional headers and options", call.Callee.String())
	}
	method, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s method must be string", call.Callee.String())
	}
	url, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s URL must be string", call.Callee.String())
	}
	bodyReader, err := e.httpBodyReader(args[2], call.Callee.String())
	if err != nil {
		return nil, err
	}
	req, err := newHTTPRequest(method.Value, url.Value, bodyReader)
	if err != nil {
		return nil, err
	}
	if len(args) >= 4 {
		if err := applyRequestHeaders(call.Callee.String(), req, args[3]); err != nil {
			return nil, err
		}
	}
	return doSimpleHTTPRequest(req, args, 4, call.Callee.String())
}

func httpGet(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects url and optional headers and options", call.Callee.String())
	}
	url, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s URL must be string", call.Callee.String())
	}
	req, err := newHTTPRequest(http.MethodGet, url.Value, nil)
	if err != nil {
		return nil, err
	}
	if len(args) >= 2 {
		if err := applyRequestHeaders(call.Callee.String(), req, args[1]); err != nil {
			return nil, err
		}
	}
	return doSimpleHTTPRequest(req, args, 2, call.Callee.String())
}

func (e *Evaluator) httpPost(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 4 {
		return nil, fmt.Errorf("%s expects url, body, and optional headers and options", call.Callee.String())
	}
	url, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s URL must be string", call.Callee.String())
	}
	bodyReader, err := e.httpBodyReader(args[1], call.Callee.String())
	if err != nil {
		return nil, err
	}
	req, err := newHTTPRequest(http.MethodPost, url.Value, bodyReader)
	if err != nil {
		return nil, err
	}
	if len(args) >= 3 {
		if err := applyRequestHeaders(call.Callee.String(), req, args[2]); err != nil {
			return nil, err
		}
	}
	return doSimpleHTTPRequest(req, args, 3, call.Callee.String())
}

func (e *Evaluator) httpPostJSON(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 2 || len(args) > 4 {
		return nil, fmt.Errorf("%s expects url, value, and optional headers and options", call.Callee.String())
	}
	url, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s URL must be string", call.Callee.String())
	}
	body, err := native.EncodeJSONValueCtx(e.callerOf(call).conversion(), args[1])
	if err != nil {
		return nil, err
	}
	req, err := newHTTPRequest(http.MethodPost, url.Value, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if len(args) >= 3 {
		if err := applyRequestHeaders(call.Callee.String(), req, args[2]); err != nil {
			return nil, err
		}
	}
	return doSimpleHTTPRequest(req, args, 3, call.Callee.String())
}

// doSimpleHTTPRequest sends req, honouring the options dict at args[optsIndex] when given.
func doSimpleHTTPRequest(req *http.Request, args []runtime.Value, optsIndex int, label string) (runtime.Value, error) {
	if len(args) <= optsIndex {
		return doHTTPRequest(defaultHTTPClient, req)
	}
	opts, ok := args[optsIndex].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s options must be dict", label)
	}
	for _, name := range httpRequestShapeKeys {
		if _, found := dictField(opts, name); found {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("%s options cannot set %s; pass it as an argument", label, name)}
		}
	}
	if err := native.CheckOptionKeys(opts, label, httpClientOptionKeys); err != nil {
		return nil, err
	}
	return sendWithRequestOptions(req, opts, label)
}

func httpParseJSON(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects response dict", call.Callee.String())
	}
	var body string
	switch response := args[0].(type) {
	case runtime.Dict:
		text, ok := dictStringField(response, "body")
		if !ok {
			return nil, native.OptionValueError("%s response.body must be string", call.Callee.String())
		}
		body = text
	case *runtime.Instance:
		body = responseBodyText(response)
	default:
		return nil, native.OptionValueError("%s response must be a Response or dict", call.Callee.String())
	}
	value, parseErr := native.ParseJSONText(body)
	if parseErr != nil {
		return nil, native.ParseFailure(parseErr)
	}
	return value, nil
}

func applyRequestHeaders(label string, req *http.Request, value runtime.Value) error {
	headers, ok := httpHeaderValue(value)
	if !ok {
		return native.OptionValueError("%s headers must be dict or http.Headers", label)
	}
	for key, values := range headers.Values {
		for i, value := range values {
			if i == 0 {
				req.Header.Set(key, value)
			} else {
				req.Header.Add(key, value)
			}
		}
	}
	return nil
}

func (e *Evaluator) httpRequestWithOptions(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	options, ok := args[0].(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("%s options must be dict", call.Callee.String())
	}
	if err := native.CheckOptionKeys(options, call.Callee.String(), httpRequestOptionKeys); err != nil {
		return nil, err
	}
	method, hasMethod, err := optionString(options, "method", call.Callee.String()+" options.method")
	if err != nil {
		return nil, err
	}
	if !hasMethod {
		method = "GET"
	}
	url, err := requiredURLOption(options, call.Callee.String())
	if err != nil {
		return nil, err
	}
	var bodyReader io.Reader
	if value, found := dictField(options, "body"); found {
		bodyReader, err = e.httpBodyReader(value, call.Callee.String())
		if err != nil {
			return nil, native.OptionValueError("%s", err.Error())
		}
	}
	req, err := newHTTPRequest(method, url, bodyReader)
	if err != nil {
		return nil, err
	}
	if headersValue, ok := dictField(options, "headers"); ok {
		if err := applyRequestHeaders(call.Callee.String(), req, headersValue); err != nil {
			return nil, native.OptionValueError("%s", err.Error())
		}
	}
	return sendWithRequestOptions(req, options, call.Callee.String())
}

// requiredURLOption reads options.url, which must be a string.
func requiredURLOption(options runtime.Dict, label string) (string, error) {
	value, found := dictField(options, "url")
	if !found {
		return "", fmt.Errorf("%s options.url is required", label)
	}
	text, ok := value.(runtime.String)
	if !ok {
		return "", native.OptionValueError("%s options.url must be a string", label)
	}
	return text.Value, nil
}

// sendWithRequestOptions sends req with the client options requestWithOptions accepts.
func sendWithRequestOptions(req *http.Request, options runtime.Dict, label string) (runtime.Value, error) {
	client := defaultHTTPClient
	if value, ok := dictField(options, "timeoutMs"); ok {
		n, ok := native.AsInt64(value)
		if !ok || n < 0 {
			return nil, native.OptionValueError("%s options.timeoutMs must be a non-negative int", label)
		}
		client = newHTTPClient(time.Duration(n) * time.Millisecond)
	}
	maxResponse, err := parseMaxResponseBytes(options, label)
	if err != nil {
		return nil, err
	}
	phase, err := parseHTTPPhaseTimeouts(options, label, httpPhaseTimeouts{})
	if err != nil {
		return nil, err
	}
	client, err = httpClientWithRedirectOptions(client, options, label)
	if err != nil {
		return nil, err
	}
	if client, err = withRequestTLS(client, options, label); err != nil {
		return nil, err
	}
	if client, err = withPrivateNetworkGuard(client, options, label); err != nil {
		return nil, err
	}
	applyDefaultUserAgent(req)
	return doHTTPRequestWithRetries(client, req, httpRetryOptions{maxResponseBytes: maxResponse, phase: phase})
}

const (
	defaultHTTPClientTimeout   = 30 * time.Second
	defaultMaxHTTPResponseBody = 64 << 20
)

// defaultHTTPClient replaces http.DefaultClient so a stalled upstream cannot hang a caller forever.
var defaultHTTPClient = newHTTPClient(defaultHTTPClientTimeout)

func httpClientWithRedirectOptions(client *http.Client, opts runtime.Dict, label string) (*http.Client, error) {
	value, present := dictField(opts, "followRedirects")
	if !present {
		return client, nil
	}
	follow, ok := value.(runtime.Bool)
	if !ok {
		return nil, native.OptionValueError("%s options.followRedirects must be bool", label)
	}
	configured := *client
	configured.CheckRedirect = safeRedirects
	if !follow.Value {
		configured.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	}
	return &configured, nil
}

// parseMaxResponseBytes reads opts.maxResponseBytes; 0 lifts the cap (returned as -1), absent keeps the default (0).
func parseMaxResponseBytes(opts runtime.Dict, label string) (int64, error) {
	v, ok := dictField(opts, "maxResponseBytes")
	if !ok {
		return 0, nil
	}
	n, ok := toInt64(v)
	if !ok || n < 0 {
		return 0, native.OptionValueError("%s options.maxResponseBytes must be a non-negative int", label)
	}
	if n == 0 {
		return -1, nil
	}
	return n, nil
}

// readResponseBody reads at most limit bytes (0 = default, negative = unlimited) and fails on anything longer.
func readResponseBody(body io.Reader, limit int64) ([]byte, error) {
	if limit == 0 {
		limit = defaultMaxHTTPResponseBody
	}
	if limit < 0 {
		return io.ReadAll(body)
	}
	data, err := io.ReadAll(native.LimitedPast(body, limit))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, runtime.ClassifiedError{Class: "IOError", Message: fmt.Sprintf("http response body exceeds %d bytes", limit)}
	}
	return data, nil
}

// DefaultHTTPUserAgent is the User-Agent header value Geblang sets on
// every outgoing HTTP request that doesn't already specify one. Avoid
// the Go runtime's default "Go-http-client/1.1" so servers can identify
// Geblang traffic and so security/firewall filters can allow-list it.
const DefaultHTTPUserAgent = "Geblang/1.0"

// applyDefaultUserAgent sets the User-Agent header on req to the
// Geblang default if and only if no User-Agent has been set yet. Caller
// supplied headers always win.
func applyDefaultUserAgent(req *http.Request) {
	if req == nil || req.Header == nil {
		return
	}
	if req.Header.Get("User-Agent") != "" {
		return
	}
	req.Header.Set("User-Agent", DefaultHTTPUserAgent)
}

// httpResponseResultClass is the shared Response class used to build
// client results. Captured once at evaluator setup; child evaluators
// share the same pointer so dispatch is identity-safe.
var (
	httpResponseResultClass     *runtime.Class
	httpResponseResultClassOnce sync.Once
)

func doHTTPRequest(client *http.Client, req *http.Request) (runtime.Value, error) {
	applyDefaultUserAgent(req)
	return doHTTPRequestWithRetries(client, req, httpRetryOptions{})
}

// httpRetryOptions describes the retry behaviour of a single request. A
// zero value disables retries entirely (the request runs once). Network
// errors are always retried up to attempts; only the listed status codes
// trigger a retry for HTTP responses.
type httpRetryOptions struct {
	attempts         int   // total attempts (1 means no retry)
	backoffMs        int64 // base backoff between retries
	backoffMaxMs     int64 // upper bound on a single sleep
	retryStatuses    map[int]struct{}
	hasCustomStatus  bool
	maxResponseBytes int64
	phase            httpPhaseTimeouts
}

func defaultRetryStatuses() map[int]struct{} {
	return map[int]struct{}{502: {}, 503: {}, 504: {}, 429: {}}
}

// doHTTPRequestWithRetries wraps doHTTPRequest with attempt looping and
// exponential backoff plus full jitter. The request body is buffered up
// front so it can be re-sent on each attempt.
func doHTTPRequestWithRetries(client *http.Client, req *http.Request, opts httpRetryOptions) (runtime.Value, error) {
	ev := native.StartCapturedCall(native.CaptureHTTP)
	if ev == nil {
		value, _, err := doHTTPRequestAttempts(client, req, opts)
		return value, err
	}
	ev.SetRequest(req.Method, req.URL.String())
	value, status, err := doHTTPRequestAttempts(client, req, opts)
	if status > 0 {
		ev.SetStatus(status)
	}
	ev.Finish(err)
	return value, err
}

func doHTTPRequestAttempts(client *http.Client, req *http.Request, opts httpRetryOptions) (runtime.Value, int, error) {
	attempts := opts.attempts
	if attempts < 1 {
		attempts = 1
	}
	statuses := opts.retryStatuses
	if statuses == nil {
		statuses = defaultRetryStatuses()
	}
	var bodyBytes []byte
	if req.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, 0, err
		}
	}
	resetBody := func() {
		if bodyBytes == nil {
			return
		}
		req.Body = io.NopCloser(bytes.NewReader(bodyBytes))
		req.ContentLength = int64(len(bodyBytes))
	}
	resetBody()
	var lastErr error
	for attempt := 1; attempt <= attempts; attempt++ {
		resp, err := doWatchedHTTP(client, req, opts.phase)
		if err != nil {
			lastErr = err
			if attempt < attempts {
				httpRetrySleep(opts, attempt)
				resetBody()
				continue
			}
			return nil, 0, err
		}
		responseBody, readErr := readResponseBody(resp.Body, opts.maxResponseBytes)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			if attempt < attempts {
				httpRetrySleep(opts, attempt)
				resetBody()
				continue
			}
			return nil, resp.StatusCode, readErr
		}
		_, shouldRetry := statuses[resp.StatusCode]
		if shouldRetry && attempt < attempts {
			httpRetrySleep(opts, attempt)
			resetBody()
			continue
		}
		status := runtime.NewInt64(int64(resp.StatusCode))
		body := runtime.String{Value: string(responseBody)}
		headerDict := receivedHeadersDict(resp.Header)
		finalURL := req.URL.String()
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		urlVal := runtime.String{Value: finalURL}
		if httpResponseResultClass != nil {
			response := newResponseInstance(httpResponseResultClass, status, body, headerDict, urlVal)
			response.SetField("_headerValues", rawHeaderValuesDict(resp.Header))
			if charset := native.ReceivedCharset(responseBody, resp.Header.Get("Content-Type")); charset != "" {
				response.SetField(receivedCharsetField, runtime.String{Value: charset})
			}
			return response, resp.StatusCode, nil
		}
		entries := map[string]runtime.DictEntry{}
		putDict(entries, "status", status)
		putDict(entries, "body", body)
		putDict(entries, "headers", headerDict)
		putDict(entries, "url", urlVal)
		return runtime.DictFromEntries(entries, nil), resp.StatusCode, nil
	}
	if lastErr != nil {
		return nil, 0, lastErr
	}
	return nil, 0, fmt.Errorf("http request: exhausted %d attempts", attempts)
}

// httpRetrySleep waits before retry N (1-indexed). Sleep is exponential
// in the base backoff with full jitter, capped at backoffMaxMs.
func httpRetrySleep(opts httpRetryOptions, attempt int) {
	base := opts.backoffMs
	if base <= 0 {
		base = 100
	}
	max := opts.backoffMaxMs
	if max <= 0 {
		max = 5000
	}
	// Exponential growth: base, 2*base, 4*base, ...
	delay := base
	for i := 1; i < attempt; i++ {
		delay *= 2
		if delay > max {
			delay = max
			break
		}
	}
	// Full jitter: uniform in [0, delay).
	jitter := mrand.Int63n(delay + 1)
	time.Sleep(time.Duration(jitter) * time.Millisecond)
}

// httpRetryOptionsFromDict reads retries / retryBackoffMs /
// retryBackoffMaxMs / retryStatuses from an options dict. Missing keys
// leave the zero-value (which disables retries).
func httpRetryOptionsFromDict(opts runtime.Dict) (httpRetryOptions, error) {
	out := httpRetryOptions{}
	retries, _, err := optionNonNegativeInt(opts, "retries", "Client.request options.retries")
	if err != nil {
		return out, err
	}
	out.attempts = int(retries)
	if out.backoffMs, _, err = optionNonNegativeInt(opts, "retryBackoffMs", "Client.request options.retryBackoffMs"); err != nil {
		return out, err
	}
	if out.backoffMaxMs, _, err = optionNonNegativeInt(opts, "retryBackoffMaxMs", "Client.request options.retryBackoffMaxMs"); err != nil {
		return out, err
	}
	if v, ok := dictField(opts, "retryStatuses"); ok {
		list, ok := v.(*runtime.List)
		if !ok {
			return out, native.OptionValueError("retryStatuses must be list<int>")
		}
		statuses := map[int]struct{}{}
		for _, elem := range list.Elements {
			n, ok := toInt64(elem)
			if !ok {
				return out, native.OptionValueError("retryStatuses must be list<int>")
			}
			statuses[int(n)] = struct{}{}
		}
		out.retryStatuses = statuses
		out.hasCustomStatus = true
	}
	maxResponse, err := parseMaxResponseBytes(opts, "Client.request")
	if err != nil {
		return out, err
	}
	out.maxResponseBytes = maxResponse
	return out, nil
}

func (e *Evaluator) websocketConnect(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects url, optional headers and optional opts", call.Callee.String())
	}
	url, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s URL must be string", call.Callee.String())
	}
	var optsArg runtime.Value = runtime.Null{}
	if len(args) == 3 {
		if _, ok := args[2].(runtime.Dict); !ok {
			return nil, native.OptionValueError("%s opts must be dict<string, any>", call.Callee.String())
		}
		optsArg = args[2]
	}
	opts, err := parseWebSocketClientOptions(optsArg, call.Callee.String())
	if err != nil {
		return nil, err
	}
	headers := http.Header{}
	if len(args) >= 2 {
		headerDict, ok := args[1].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("%s headers must be dict<string, string>", call.Callee.String())
		}
		for _, entry := range headerDict.ForEachEntry {
			key, keyOK := entry.Key.(runtime.String)
			value, valueOK := entry.Value.(runtime.String)
			if !keyOK || !valueOK {
				return nil, native.OptionValueError("%s headers must be dict<string, string>", call.Callee.String())
			}
			headers.Set(key.Value, value.Value)
		}
	}
	conn, _, err := websocket.DefaultDialer.Dial(native.EncodeAddressQuery(url.Value), headers)
	if err != nil {
		return nil, websocketIOError(err)
	}
	return e.registerClientWebSocket(e.callOwner(call), conn, opts), nil
}

var webSocketClientOptionKeys = []string{"maxMessageBytes", "idleTimeoutMs", "writeTimeoutMs", "pingIntervalMs"}

// parseWebSocketClientOptions reads websocket.connect opts; the size and write limits match the server defaults.
func parseWebSocketClientOptions(opts runtime.Value, label string) (wsOptions, error) {
	ws := wsOptions{maxMessageBytes: defaultWebSocketMessageBytes, writeTimeout: defaultWebSocketWriteTimeout}
	dict, ok := opts.(runtime.Dict)
	if !ok {
		return ws, nil
	}
	if err := native.CheckOptionKeys(dict, label, webSocketClientOptionKeys); err != nil {
		return wsOptions{}, err
	}
	if v, ok := dictField(dict, "maxMessageBytes"); ok {
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return wsOptions{}, native.OptionValueError("%s opts.maxMessageBytes must be a non-negative int", label)
		}
		ws.maxMessageBytes = n
	}
	durations := []struct {
		name   string
		target *time.Duration
	}{
		{"idleTimeoutMs", &ws.idleTimeout},
		{"writeTimeoutMs", &ws.writeTimeout},
		{"pingIntervalMs", &ws.pingInterval},
	}
	for _, field := range durations {
		v, ok := dictField(dict, field.name)
		if !ok {
			continue
		}
		n, ok := toInt64(v)
		if !ok || n < 0 {
			return wsOptions{}, native.OptionValueError("%s opts.%s must be a non-negative int", label, field.name)
		}
		*field.target = time.Duration(n) * time.Millisecond
	}
	return ws, nil
}

func websocketUpgradeResponse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects handler", call.Callee.String())
	}
	handler, ok := callbackFunction(args[0])
	if !ok {
		return nil, native.OptionValueError("%s handler must be function", call.Callee.String())
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "websocket", handler)
	return runtime.DictFromEntries(entries, nil), nil
}

func httpStreamResponse(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects handler", call.Callee.String())
	}
	handler, ok := callbackFunction(args[0])
	if !ok {
		return nil, native.OptionValueError("%s handler must be function", call.Callee.String())
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "stream", handler)
	return runtime.DictFromEntries(entries, nil), nil
}

type wsHandle struct {
	conn         *websocket.Conn
	writeMu      sync.Mutex
	idleTimeout  time.Duration
	writeTimeout time.Duration
	limitOption  string
	done         chan struct{}
	closeOnce    sync.Once
}

func (h *wsHandle) writeMessage(messageType int, data []byte) error {
	h.writeMu.Lock()
	defer h.writeMu.Unlock()
	if h.writeTimeout > 0 {
		_ = h.conn.SetWriteDeadline(time.Now().Add(h.writeTimeout))
	}
	return h.conn.WriteMessage(messageType, data)
}

// readMessage starts the idle window at the read so a handler that only sends is never cut off; pongs extend it.
func (h *wsHandle) readMessage() (int, []byte, error) {
	if h.idleTimeout > 0 {
		_ = h.conn.SetReadDeadline(time.Now().Add(h.idleTimeout))
	}
	return h.conn.ReadMessage()
}

func (h *wsHandle) close() error {
	h.closeOnce.Do(func() {
		if h.done != nil {
			close(h.done)
		}
	})
	return closeResource(h.conn)
}

func (h *wsHandle) startPings(interval time.Duration) {
	writeTimeout := h.writeTimeout
	if writeTimeout <= 0 {
		writeTimeout = interval
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-h.done:
				return
			case <-ticker.C:
				if err := h.conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(writeTimeout)); err != nil {
					return
				}
			}
		}
	}()
}

func (e *Evaluator) registerClientWebSocket(owner *Evaluator, conn *websocket.Conn, opts wsOptions) runtime.Value {
	if opts.maxMessageBytes > 0 {
		conn.SetReadLimit(opts.maxMessageBytes)
	}
	h := &wsHandle{conn: conn, idleTimeout: opts.idleTimeout, writeTimeout: opts.writeTimeout, limitOption: "maxMessageBytes", done: make(chan struct{})}
	if opts.idleTimeout > 0 {
		// Server pings count as activity, as pongs do on the server side.
		conn.SetPingHandler(func(data string) error {
			_ = conn.SetReadDeadline(time.Now().Add(opts.idleTimeout))
			err := conn.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(time.Second))
			if err == websocket.ErrCloseSent {
				return nil
			}
			return err
		})
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(opts.idleTimeout))
		})
	}
	if opts.pingInterval > 0 {
		h.startPings(opts.pingInterval)
	}
	return e.storeWebSocket(owner, h)
}

func (e *Evaluator) registerServerWebSocket(owner *Evaluator, conn *websocket.Conn, opts wsOptions) runtime.Value {
	h := &wsHandle{conn: conn, idleTimeout: opts.idleTimeout, writeTimeout: opts.writeTimeout, limitOption: "server's maxWebSocketMessageBytes", done: make(chan struct{})}
	if opts.idleTimeout > 0 {
		conn.SetPongHandler(func(string) error {
			return conn.SetReadDeadline(time.Now().Add(opts.idleTimeout))
		})
	}
	if opts.pingInterval > 0 {
		h.startPings(opts.pingInterval)
	}
	return e.storeWebSocket(owner, h)
}

func (e *Evaluator) storeWebSocket(owner *Evaluator, h *wsHandle) runtime.Value {
	e.wsMu.Lock()
	defer e.wsMu.Unlock()
	hid := e.newHandleIDFor(owner)
	ensureMap(&e.websockets)[hid] = h
	return native.WebSocketHandle.Value(hid)
}

func (e *Evaluator) registerHTTPStream(owner *Evaluator, w http.ResponseWriter, flusher http.Flusher) runtime.Value {
	e.httpStreamMu.Lock()
	defer e.httpStreamMu.Unlock()
	hid := e.newHandleIDFor(owner)
	ensureMap(&e.httpStreams)[hid] = &httpStreamHandle{writer: w, flusher: flusher}
	return native.HTTPStreamHandle.Value(hid)
}

func (e *Evaluator) httpStreamHandle(value runtime.Value) (*httpStreamHandle, error) {
	id, err := httpStreamHandleID(value)
	if err != nil {
		return nil, err
	}
	e.httpStreamMu.Lock()
	handle, ok := e.httpStreams[id]
	e.httpStreamMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown http stream handle %d", id)
	}
	return handle, nil
}

func (e *Evaluator) closeHTTPStreamID(id int64) error {
	e.httpStreamMu.Lock()
	handle, ok := e.httpStreams[id]
	if ok {
		handle.closed = true
		delete(e.httpStreams, id)
		e.releaseHandle(id)
	}
	e.httpStreamMu.Unlock()
	if !ok {
		return fmt.Errorf("unknown http stream handle %d", id)
	}
	return nil
}

func httpStreamHandleID(value runtime.Value) (int64, error) {
	return native.HTTPStreamHandle.ID(value)
}

func (e *Evaluator) httpStreamWrite(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects stream and text", call.Callee.String())
	}
	handle, err := e.httpStreamHandle(args[0])
	if err != nil {
		return nil, err
	}
	if handle.closed {
		return nil, fmt.Errorf("http stream is closed")
	}
	text, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s text must be string", call.Callee.String())
	}
	_, err = io.WriteString(handle.writer, text.Value)
	if err != nil {
		return nil, err
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) httpStreamFlush(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects stream", call.Callee.String())
	}
	handle, err := e.httpStreamHandle(args[0])
	if err != nil {
		return nil, err
	}
	if handle.closed {
		return runtime.Null{}, nil
	}
	if fe, ok := handle.writer.(interface{ FlushError() error }); ok {
		if err := fe.FlushError(); err != nil {
			return nil, err
		}
	} else if handle.flusher != nil {
		handle.flusher.Flush()
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) httpStreamClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects stream", call.Callee.String())
	}
	id, err := httpStreamHandleID(args[0])
	if err != nil {
		return nil, err
	}
	_ = e.closeHTTPStreamID(id)
	return runtime.Null{}, nil
}

func (e *Evaluator) websocketSendText(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects connection and text", call.Callee.String())
	}
	h, err := e.websocketHandle(args[0])
	if err != nil {
		return nil, websocketIOError(fmt.Errorf("%s %w", call.Callee.String(), err))
	}
	text, ok := args[1].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s text must be string", call.Callee.String())
	}
	if err := h.writeMessage(websocket.TextMessage, []byte(text.Value)); err != nil {
		return nil, websocketIOError(err)
	}
	return runtime.Null{}, nil
}

func websocketReadError(call *ast.CallExpression, h *wsHandle, err error) error {
	if errors.Is(err, websocket.ErrReadLimit) {
		err = fmt.Errorf("%s: message exceeds the %s limit; the connection was closed", call.Callee.String(), h.limitOption)
	}
	return websocketIOError(err)
}

// websocketIOError reports any connection failure as IOError, keeping the TimeoutError and TlsError subclasses.
func websocketIOError(err error) error {
	var handleErr native.HandleTypeError
	if errors.As(err, &handleErr) {
		return handleErr
	}
	switch runtime.RecoverableErrorClass(err) {
	case "IOError", "TimeoutError", "TlsError":
		return err
	}
	return runtime.ClassifiedError{Class: "IOError", Message: err.Error()}
}

func (e *Evaluator) websocketReadText(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects connection", call.Callee.String())
	}
	h, err := e.websocketHandle(args[0])
	if err != nil {
		return nil, websocketIOError(fmt.Errorf("%s %w", call.Callee.String(), err))
	}
	messageType, data, err := h.readMessage()
	if err != nil {
		return nil, websocketReadError(call, h, err)
	}
	if messageType != websocket.TextMessage {
		return nil, fmt.Errorf("%s received non-text message", call.Callee.String())
	}
	return runtime.String{Value: string(data)}, nil
}

func (e *Evaluator) websocketSendBytes(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects connection and bytes", call.Callee.String())
	}
	h, err := e.websocketHandle(args[0])
	if err != nil {
		return nil, websocketIOError(fmt.Errorf("%s %w", call.Callee.String(), err))
	}
	data, ok := args[1].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s data must be bytes", call.Callee.String())
	}
	if err := h.writeMessage(websocket.BinaryMessage, data.Value); err != nil {
		return nil, websocketIOError(err)
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) websocketReadBytes(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects connection", call.Callee.String())
	}
	h, err := e.websocketHandle(args[0])
	if err != nil {
		return nil, websocketIOError(fmt.Errorf("%s %w", call.Callee.String(), err))
	}
	_, data, err := h.readMessage()
	if err != nil {
		return nil, websocketReadError(call, h, err)
	}
	return runtime.Bytes{Value: data}, nil
}

func (e *Evaluator) websocketClose(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects connection", call.Callee.String())
	}
	id, err := websocketHandleID(args[0])
	if err != nil {
		return nil, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	if err := e.closeWebSocketID(id); err != nil {
		return nil, websocketIOError(fmt.Errorf("%s %w", call.Callee.String(), err))
	}
	return runtime.Null{}, nil
}

func (e *Evaluator) closeWebSocketID(id int64) error {
	e.wsMu.Lock()
	h, ok := e.websockets[id]
	if ok {
		delete(e.websockets, id)
		e.releaseHandle(id)
	}
	e.wsMu.Unlock()
	if !ok {
		return fmt.Errorf("unknown websocket connection %d", id)
	}
	return h.close()
}

func (e *Evaluator) websocketHandle(value runtime.Value) (*wsHandle, error) {
	id, err := websocketHandleID(value)
	if err != nil {
		return nil, err
	}
	e.wsMu.Lock()
	h, ok := e.websockets[id]
	e.wsMu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unknown websocket connection %d", id)
	}
	return h, nil
}

func websocketHandleID(value runtime.Value) (int64, error) {
	return native.WebSocketHandle.ID(value)
}

func (e *Evaluator) httpNewClient(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) > 1 {
		return nil, fmt.Errorf("%s expects optional options dict", call.Callee.String())
	}
	h := &httpClientHandle{
		client:  newHTTPClient(defaultHTTPClientTimeout),
		headers: http.Header{},
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transportChanged := false
	blockPrivate := false
	if len(args) == 1 {
		opts, ok := args[0].(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("%s options must be dict", call.Callee.String())
		}
		if err := native.CheckOptionKeys(opts, call.Callee.String(), httpNewClientKeys); err != nil {
			return nil, err
		}
		configured, err := httpClientWithRedirectOptions(h.client, opts, call.Callee.String())
		if err != nil {
			return nil, err
		}
		h.client = configured
		label := call.Callee.String()
		if ms, ok, err := optionNonNegativeInt(opts, "timeoutMs", label+" options.timeoutMs"); err != nil {
			return nil, err
		} else if ok {
			h.client.Timeout = time.Duration(ms) * time.Millisecond
		}
		maxResponse, err := parseMaxResponseBytes(opts, call.Callee.String())
		if err != nil {
			return nil, err
		}
		h.maxResponseBytes = maxResponse
		if h.phase, err = parseHTTPPhaseTimeouts(opts, call.Callee.String(), httpPhaseTimeouts{}); err != nil {
			return nil, err
		}
		if h.baseURL, _, err = optionString(opts, "baseUrl", label+" options.baseUrl"); err != nil {
			return nil, err
		}
		if hdrsVal, ok := dictField(opts, "headers"); ok {
			hdrs, ok := httpHeaderValue(hdrsVal)
			if !ok {
				return nil, native.OptionValueError("%s headers must be dict or http.Headers", label)
			}
			for k, vals := range hdrs.Values {
				for _, v := range vals {
					h.headers.Add(k, v)
				}
			}
		}
		if jarVal, ok := dictField(opts, "cookieJar"); ok {
			jar, err := e.cookieJarFromValue(jarVal, call.Callee.String())
			if err != nil {
				return nil, err
			}
			h.client.Jar = jar
		}
		if keepAlive, ok, err := optionBool(opts, "keepAlive", label+" options.keepAlive"); err != nil {
			return nil, err
		} else if ok {
			transport.DisableKeepAlives = !keepAlive
			transportChanged = true
		}
		if n, ok, err := optionNonNegativeInt(opts, "maxIdleConns", label+" options.maxIdleConns"); err != nil {
			return nil, err
		} else if ok {
			transport.MaxIdleConns = int(n)
			transport.MaxIdleConnsPerHost = int(n)
			transportChanged = true
		}
		proxyURL, hasProxy, err := optionString(opts, "proxy", label+" options.proxy")
		if err != nil {
			return nil, err
		}
		useEnv, hasUseEnv, err := optionBool(opts, "proxyFromEnv", label+" options.proxyFromEnv")
		if err != nil {
			return nil, err
		}
		if hasProxy {
			parsed, err := neturl.Parse(proxyURL)
			if err != nil {
				return nil, native.OptionValueError("%s proxy: %v", call.Callee.String(), err)
			}
			transport.Proxy = http.ProxyURL(parsed)
			transportChanged = true
		} else if hasUseEnv && !useEnv {
			transport.Proxy = nil
			transportChanged = true
		}
		if block, ok := dictField(opts, "blockPrivateNetworks"); ok {
			flag, isBool := block.(runtime.Bool)
			if !isBool {
				return nil, native.OptionValueError("%s blockPrivateNetworks must be a bool", call.Callee.String())
			}
			blockPrivate = flag.Value
		}
		if tlsVal, ok := dictField(opts, "tls"); ok {
			cfg, err := buildHTTPClientTLSConfig(tlsVal, call.Callee.String())
			if err != nil {
				return nil, err
			}
			if cfg != nil {
				transport.TLSClientConfig = cfg
				transportChanged = true
			}
		}
	}
	if blockPrivate {
		h.client.Transport = guardPrivateNetworks(transport)
	} else if transportChanged {
		h.client.Transport = transport
	}
	if e.httpClientClass == nil {
		return nil, fmt.Errorf("Client class is not initialized")
	}
	handle := restingHandle(e, e.callOwner(call), native.HTTPClientHandle, h, transport.CloseIdleConnections)
	return runtime.NewInstance(e.httpClientClass, map[string]runtime.Value{"handle": handle}), nil
}

// cookieJarFromValue resolves a cookieJar argument: either a CookieJar
// instance (created via http.newCookieJar()) or the bare value `true` to
// auto-create a fresh jar inline.
func (e *Evaluator) cookieJarFromValue(v runtime.Value, label string) (http.CookieJar, error) {
	if b, ok := v.(runtime.Bool); ok {
		if !b.Value {
			return nil, nil
		}
		return e.newCookieJarHandle(), nil
	}
	inst, ok := v.(*runtime.Instance)
	if !ok || inst.Class == nil || inst.Class.Name != "CookieJar" {
		return nil, native.OptionValueError("%s cookieJar must be an http.CookieJar instance or true", label)
	}
	jar, ok := handlePayload[*cookieJarHandle](inst, native.HTTPCookieJarHandle)
	if !ok {
		return nil, native.OptionValueError("%s cookieJar handle invalid", label)
	}
	return jar, nil
}

func (e *Evaluator) httpNewCookieJar(_ *ast.CallExpression, _ []runtime.Value) (runtime.Value, error) {
	return e.cookieJarInstance(e.newCookieJarHandle())
}

func (e *Evaluator) cookieJarInstance(jar *cookieJarHandle) (runtime.Value, error) {
	if e.httpCookieJarClass == nil {
		return nil, fmt.Errorf("CookieJar class is not initialized")
	}
	return runtime.NewInstance(e.httpCookieJarClass, map[string]runtime.Value{"handle": runtime.NativeObject{Kind: native.HTTPCookieJarHandle.Name, ID: jar.id, Payload: jar}}), nil
}

func (e *Evaluator) httpBuild(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects url argument", call.Callee.String())
	}
	urlStr, ok := args[0].(runtime.String)
	if !ok {
		return nil, native.OptionValueError("%s url must be string", call.Callee.String())
	}
	if e.httpBuilderClass == nil {
		return nil, fmt.Errorf("Builder class is not initialized")
	}
	return runtime.NewInstance(e.httpBuilderClass, map[string]runtime.Value{
		"_url":       urlStr,
		"_method":    runtime.String{Value: "GET"},
		"_body":      runtime.Null{},
		"_timeoutMs": runtime.Null{},
		"_headers":   runtime.Null{},
		"_query":     runtime.Null{},
	}), nil
}

func httpBuildReqFromSpec(spec runtime.Dict) (*http.Request, string, error) {
	method, body, err := requestSpecShape(spec, "request spec ")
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
	req, err := newHTTPRequest(method, urlStr, strings.NewReader(body))
	if err != nil {
		return nil, urlStr, err
	}
	if hdrs, ok := dictField(spec, "headers"); ok {
		if err := applyRequestHeaders("request spec", req, hdrs); err != nil {
			return nil, urlStr, err
		}
	}
	return req, urlStr, nil
}

func httpErrorResult(err error) runtime.Value {
	if httpResponseResultClass != nil {
		return newErrorResponseInstance(httpResponseResultClass, err.Error())
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "error", runtime.String{Value: err.Error()})
	return runtime.DictFromEntries(entries, nil)
}

// httpStreamResult annotates a fetchStream result with its input index and
// resolved URL so out-of-order streamed results can be correlated. Exposed
// on a Response via resp["index"] / resp["url"].
func httpStreamResult(result runtime.Value, idx int, url string) runtime.Value {
	switch v := result.(type) {
	case *runtime.Instance:
		v.SetField("_index", runtime.NewInt64(int64(idx)))
		if url != "" {
			v.SetField("_url", runtime.String{Value: url})
		}
	case runtime.Dict:
		putDictV(v, "index", runtime.NewInt64(int64(idx)))
		if url != "" {
			putDictV(v, "url", runtime.String{Value: url})
		}
	}
	return result
}

// httpPrepareElement materialises a request from a batch element, which may
// be a request-spec dict or a Builder instance.
func httpPrepareElement(el runtime.Value) (*http.Request, *http.Client, error) {
	switch v := el.(type) {
	case runtime.Dict:
		req, _, err := httpBuildReqFromSpec(v)
		return req, defaultHTTPClient, err
	case *runtime.Instance:
		if v.Class != nil && strings.EqualFold(v.Class.Name, "Builder") {
			return httpRequestFromBuilder(v)
		}
	}
	return nil, nil, fmt.Errorf("request must be a dict spec or a request Builder")
}

// httpBatchLimit reads an optional {limit} concurrency cap from a trailing
// options dict. Zero means unbounded.
func httpBatchLimit(args []runtime.Value, from int, label string) (int, error) {
	if len(args) <= from {
		return 0, nil
	}
	opts, ok := args[from].(runtime.Dict)
	if !ok {
		return 0, native.OptionValueError("%s options must be a dict", label)
	}
	if err := native.CheckOptionKeys(opts, label, httpBatchOptionKeys); err != nil {
		return 0, err
	}
	n, _, err := optionNonNegativeInt(opts, "limit", label+" options.limit")
	if err != nil || n <= 0 {
		return 0, err
	}
	return int(n), nil
}

// httpRunBatch runs prepare+request for each element concurrently, capped at
// limit (0 = unbounded), preserving input order. Returns a Task resolving to
// a list where each element is a Response or an {error} dict.
func httpRunBatch(items []runtime.Value, limit int, prepare func(runtime.Value) (*http.Request, *http.Client, error)) *runtime.Task {
	task := runtime.NewTask()
	items = slices.Clone(items)
	runtime.AsyncEnter()
	go func() {
		defer runtime.AsyncLeave()
		results := make([]runtime.Value, len(items))
		var sem chan struct{}
		if limit > 0 {
			sem = make(chan struct{}, limit)
		}
		var wg sync.WaitGroup
		for i, item := range items {
			wg.Add(1)
			go func(idx int, it runtime.Value) {
				defer wg.Done()
				if sem != nil {
					sem <- struct{}{}
					defer func() { <-sem }()
				}
				req, client, err := prepare(it)
				if err != nil {
					results[idx] = httpErrorResult(err)
					return
				}
				result, doErr := doHTTPRequest(client, req)
				if doErr != nil {
					results[idx] = httpErrorResult(doErr)
					return
				}
				results[idx] = result
			}(i, item)
		}
		wg.Wait()
		task.Complete(&runtime.List{Elements: results}, nil)
	}()
	return task
}

func (e *Evaluator) httpFetchAll(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects a list of requests and optional options", call.Callee.String())
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s argument must be a list", call.Callee.String())
	}
	if err := checkHTTPBatchSpecs(list.Elements, call.Callee.String()); err != nil {
		return nil, err
	}
	limit, err := httpBatchLimit(args, 1, call.Callee.String())
	if err != nil {
		return nil, err
	}
	return httpRunBatch(list.Items(), limit, httpPrepareElement), nil
}

func (e *Evaluator) httpGetAll(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) < 1 || len(args) > 2 {
		return nil, fmt.Errorf("%s expects a list of urls and optional options", call.Callee.String())
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, native.OptionValueError("%s argument must be a list of urls", call.Callee.String())
	}
	prepare := func(el runtime.Value) (*http.Request, *http.Client, error) {
		url, ok := el.(runtime.String)
		if !ok {
			return nil, nil, native.OptionValueError("getAll urls must be strings")
		}
		req, err := newHTTPRequest(http.MethodGet, url.Value, nil)
		return req, defaultHTTPClient, err
	}
	limit, err := httpBatchLimit(args, 1, call.Callee.String())
	if err != nil {
		return nil, err
	}
	return httpRunBatch(list.Items(), limit, prepare), nil
}

func (e *Evaluator) httpFetchStream(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a list of request specs", call.Callee.String())
	}
	list, ok := args[0].(*runtime.List)
	if !ok {
		return nil, fmt.Errorf("%s argument must be a list", call.Callee.String())
	}
	if e.httpFetchStreamClass == nil {
		return nil, fmt.Errorf("FetchStream class is not initialized")
	}
	if err := checkHTTPBatchSpecs(list.Elements, call.Callee.String()); err != nil {
		return nil, err
	}
	specs := list.Items()
	ch := make(chan runtime.Value, len(specs))
	sh := &httpFetchStreamHandle{ch: ch, total: len(specs)}
	e.httpFetchStreamMu.Lock()
	id := e.newHandleIDFor(e.callOwner(call))
	ensureMap(&e.httpFetchStreams)[id] = sh
	e.httpFetchStreamMu.Unlock()
	for i, specVal := range specs {
		runtime.AsyncEnter()
		go func(idx int, sv runtime.Value) {
			defer runtime.AsyncLeave()
			req, client, prepErr := httpPrepareElement(sv)
			resolvedURL := ""
			if req != nil {
				resolvedURL = req.URL.String()
			}
			if prepErr != nil {
				ch <- httpStreamResult(httpErrorResult(prepErr), idx, resolvedURL)
				return
			}
			result, doErr := doHTTPRequest(client, req)
			if doErr != nil {
				ch <- httpStreamResult(httpErrorResult(doErr), idx, resolvedURL)
				return
			}
			ch <- httpStreamResult(result, idx, resolvedURL)
		}(i, specVal)
	}
	return runtime.NewInstance(e.httpFetchStreamClass, map[string]runtime.Value{"handle": native.HTTPFetchStreamHandle.Value(id)}), nil
}

func buildResponseInstance(class *runtime.Class, label string, args []runtime.Value) (runtime.Value, error) {
	if len(args) == 1 {
		if dict, ok := args[0].(runtime.Dict); ok {
			return responseFromDict(class, dict), nil
		}
	}
	if len(args) > 3 {
		return nil, fmt.Errorf("%s expects optional body, status, and headers", label)
	}
	var status runtime.Value = runtime.NewInt64(http.StatusOK)
	var body runtime.Value = runtime.String{}
	var headers runtime.Value = runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil)
	// Positional order is body-first (body, status, headers), matching
	// http.jsonResponse(value, status) / http.redirect(url, status). The
	// single-dict form above stays keyed.
	if len(args) >= 1 {
		switch args[0].(type) {
		case runtime.String, runtime.Bytes, runtime.Int, runtime.NativeObject:
			body = args[0]
		default:
			body = runtime.String{Value: args[0].Inspect()}
		}
	}
	if len(args) >= 2 {
		if _, ok := toInt64(args[1]); !ok {
			return nil, fmt.Errorf("%s status must be int", label)
		}
		status = args[1]
	}
	if len(args) >= 3 {
		if _, ok := httpHeaderValue(args[2]); !ok {
			return nil, fmt.Errorf("%s headers must be dict<string, string>", label)
		}
		headers = args[2]
	}
	return newResponseInstance(class, status, body, headers, runtime.String{}), nil
}
