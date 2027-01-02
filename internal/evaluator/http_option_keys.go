package evaluator

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

var (
	httpClientOptionKeys  = []string{"timeoutMs", "connectTimeoutMs", "readTimeoutMs", "maxResponseBytes", "followRedirects", "blockPrivateNetworks", "tls"}
	httpRequestShapeKeys  = []string{"method", "url", "body", "headers"}
	httpRequestOptionKeys = append(append([]string{}, httpRequestShapeKeys...), httpClientOptionKeys...)
	httpStreamOptionKeys  = []string{"method", "url", "body", "headers", "timeoutMs", "connectTimeoutMs", "readTimeoutMs", "followRedirects", "blockPrivateNetworks", "tls", "idleTimeoutMs", "maxEventBytes"}
	httpNewClientKeys     = []string{"timeoutMs", "connectTimeoutMs", "readTimeoutMs", "followRedirects", "maxResponseBytes", "baseUrl", "headers", "cookieJar", "keepAlive", "maxIdleConns", "proxy", "proxyFromEnv", "tls", "blockPrivateNetworks"}
	httpClientRequestKeys = []string{"method", "url", "body", "headers", "timeoutMs", "connectTimeoutMs", "readTimeoutMs", "followRedirects", "maxResponseBytes", "retries", "retryBackoffMs", "retryBackoffMaxMs", "retryStatuses"}
	httpClientAsyncKeys   = []string{"method", "url", "body", "headers", "timeoutMs", "connectTimeoutMs", "readTimeoutMs", "followRedirects"}
	httpBatchOptionKeys   = []string{"limit"}
	httpServerOptionKeys  = []string{"maxConcurrent", "queueSize", "onOverload", "tls", "trustedProxies", "trustedHeaders", "onError", "maxBodyBytes", "maxBodyValues", "debug", "shareHandler", "readHeaderTimeoutMs", "readBodyTimeoutMs", "idleTimeoutMs", "writeTimeoutMs", "maxWebSocketMessageBytes", "webSocketAllowedOrigins", "webSocketIdleTimeoutMs", "webSocketPingIntervalMs", "webSocketWriteTimeoutMs", "ipBlocklist", "maxConnections", "maxStreams"}
)

// checkHTTPBatchSpecs validates every dict request spec of a batch before any request starts.
func checkHTTPBatchSpecs(items []runtime.Value, label string) error {
	for _, item := range items {
		if spec, ok := item.(runtime.Dict); ok {
			if err := native.CheckOptionKeys(spec, label+" request spec", httpRequestShapeKeys); err != nil {
				return err
			}
			if _, _, err := requestSpecShape(spec, label+" request spec "); err != nil {
				return err
			}
			if hv, ok := dictField(spec, "headers"); ok {
				if _, ok := httpHeaderValue(hv); !ok {
					return native.OptionValueError("%s request spec headers must be dict or http.Headers", label)
				}
			}
		}
	}
	return nil
}

func optionString(opts runtime.Dict, key, name string) (string, bool, error) {
	v, ok := dictField(opts, key)
	if !ok {
		return "", false, nil
	}
	s, ok := v.(runtime.String)
	if !ok {
		return "", false, native.OptionValueError("%s must be a string", name)
	}
	return s.Value, true, nil
}

func optionBool(opts runtime.Dict, key, name string) (bool, bool, error) {
	v, ok := dictField(opts, key)
	if !ok {
		return false, false, nil
	}
	b, ok := v.(runtime.Bool)
	if !ok {
		return false, false, native.OptionValueError("%s must be a bool", name)
	}
	return b.Value, true, nil
}

func optionInt(opts runtime.Dict, key, name string) (int64, bool, error) {
	v, ok := dictField(opts, key)
	if !ok {
		return 0, false, nil
	}
	n, ok := toInt64(v)
	if !ok {
		return 0, false, native.OptionValueError("%s must be an int", name)
	}
	return n, true, nil
}

// optionNonNegativeInt is optionInt for limits and durations, where a negative would silently disable the limit.
func optionNonNegativeInt(opts runtime.Dict, key, name string) (int64, bool, error) {
	n, ok, err := optionInt(opts, key, name)
	if err == nil && n < 0 {
		return 0, false, native.OptionValueError("%s must be a non-negative int", name)
	}
	return n, ok, err
}

// requestSpecShape reads the method and body of a request spec or Client.requestAsync options dict.
func requestSpecShape(spec runtime.Dict, prefix string) (string, runtime.Value, error) {
	method, _, err := optionString(spec, "method", prefix+"method")
	if err != nil {
		return "", nil, err
	}
	body, _ := dictField(spec, "body")
	if _, ok := httpBodySource(body); !ok {
		return "", nil, native.OptionValueError("%sbody must be a string", prefix)
	}
	return method, body, nil
}
