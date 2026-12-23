package evaluator

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestWithPrivateNetworkGuard_PerCallClient_ClosesConnectionAfterResponse(t *testing.T) {
	var kept atomic.Int32
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !r.Close {
			kept.Add(1)
		}
		w.Write([]byte("ok"))
	}))
	defer proxy.Close()
	proxyURL, _ := url.Parse(proxy.URL)
	base := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
	options := runtime.NewDict()
	key := runtime.String{Value: "blockPrivateNetworks"}
	options.PutEntry(native.DictKey(key), runtime.DictEntry{Key: key, Value: runtime.Bool{Value: true}})

	client, err := withPrivateNetworkGuard(base, options, "http.get")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		resp, err := client.Get("http://93.184.216.34/page")
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}

	if n := kept.Load(); n != 0 {
		t.Fatalf("%d of 3 requests kept their connection alive", n)
	}
}
