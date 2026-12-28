package evaluator

import (
	"io"
	"net/http"
	"strings"
)

func (h *httpClientHandle) resolve(rel string) string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if h.baseURL == "" || strings.HasPrefix(rel, "http://") || strings.HasPrefix(rel, "https://") {
		return rel
	}
	return strings.TrimRight(h.baseURL, "/") + "/" + strings.TrimLeft(rel, "/")
}

func (h *httpClientHandle) newRequest(method, rel string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, h.resolve(rel), body)
	if err != nil {
		return nil, err
	}
	h.applyDefaultHeaders(req)
	return req, nil
}

func (h *httpClientHandle) applyDefaultHeaders(req *http.Request) {
	applyDefaultUserAgent(req)
	h.mu.RLock()
	defer h.mu.RUnlock()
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

// requestClient copies the settings, so a setter called while the request runs only affects later ones.
func (h *httpClientHandle) requestClient() *http.Client {
	h.mu.RLock()
	defer h.mu.RUnlock()
	client := *h.client
	return &client
}
