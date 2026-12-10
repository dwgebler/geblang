package bytecode_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
)

func sigv4URIEncode(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteString("%" + strings.ToUpper(hex.EncodeToString([]byte{c})))
		}
	}
	return b.String()
}

func sigv4HMAC(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// sigv4Valid verifies an AWS SigV4 request the way AWS does for non-S3 services.
func sigv4Valid(r *http.Request, body []byte, secret string) bool {
	auth := r.Header.Get("Authorization")
	field := func(name string) string {
		rest := auth[strings.Index(auth, name+"=")+len(name)+1:]
		if i := strings.Index(rest, ","); i >= 0 {
			return rest[:i]
		}
		return rest
	}
	credential, signed, signature := field("Credential"), field("SignedHeaders"), field("Signature")
	scope := credential[strings.Index(credential, "/")+1:]
	segments := strings.Split(r.URL.EscapedPath(), "/")
	for i, s := range segments {
		segments[i] = sigv4URIEncode(s)
	}
	names := strings.Split(signed, ";")
	sort.Strings(names)
	var headers strings.Builder
	for _, n := range names {
		v := r.Header.Get(n)
		if n == "host" {
			v = r.Host
		}
		headers.WriteString(n + ":" + strings.TrimSpace(v) + "\n")
	}
	payload := sha256.Sum256(body)
	canonical := r.Method + "\n" + strings.Join(segments, "/") + "\n" + r.URL.RawQuery + "\n" + headers.String() + "\n" + signed + "\n" + hex.EncodeToString(payload[:])
	hashed := sha256.Sum256([]byte(canonical))
	toSign := "AWS4-HMAC-SHA256\n" + r.Header.Get("X-Amz-Date") + "\n" + scope + "\n" + hex.EncodeToString(hashed[:])
	key := []byte("AWS4" + secret)
	for _, part := range strings.Split(scope, "/") {
		key = sigv4HMAC(key, part)
	}
	return hex.EncodeToString(sigv4HMAC(key, toSign)) == signature
}

func TestLLMBedrockSigV4ForColonModelIds_MatchesOnBothBackends(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		verdict := "invalid"
		if sigv4Valid(r, body, "secret-key") {
			verdict = "valid"
		}
		_, _ = io.WriteString(w, `{"output":{"message":{"content":[{"text":"`+r.URL.EscapedPath()+` `+verdict+`"}]}},"stopReason":"end_turn"}`)
	}))
	t.Cleanup(srv.Close)
	src := `import io;
import llm;
let c = llm.client({"provider": "bedrock", "region": "us-east-1", "accessKey": "AKID", "secretKey": "secret-key", "endpoint": "` + srv.URL + `"});
for (model in ["amazon.nova-pro-v1", "meta.llama3-70b-instruct-v1:0", "arn:aws:bedrock:us-east-1:123:application-inference-profile/abc"]) {
    io.println(c.chat([{"role": "user", "content": "Hi"}], {"model": model, "api": "converse"})["content"]);
}
`

	ev, vm := parityOutputsStdlib(t, src)

	want := "/model/amazon.nova-pro-v1/converse valid\n" +
		"/model/meta.llama3-70b-instruct-v1%3A0/converse valid\n" +
		"/model/arn%3Aaws%3Abedrock%3Aus-east-1%3A123%3Aapplication-inference-profile%2Fabc/converse valid\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
