package bytecode_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
)

func hmacSHA256(key []byte, data string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(data))
	return m.Sum(nil)
}

// verifySigV4 recomputes the request's SigV4 signature from what arrived on the wire.
func verifySigV4(r *http.Request, body, secret string) error {
	auth := r.Header.Get("Authorization")
	fields := map[string]string{}
	for _, part := range strings.Split(strings.TrimPrefix(auth, "AWS4-HMAC-SHA256 "), ",") {
		if k, v, ok := strings.Cut(strings.TrimSpace(part), "="); ok {
			fields[k] = v
		}
	}
	scope := strings.SplitN(fields["Credential"], "/", 2)
	if len(scope) != 2 {
		return fmt.Errorf("bad credential %q", fields["Credential"])
	}
	scopeParts := strings.Split(scope[1], "/")
	signed := strings.Split(fields["SignedHeaders"], ";")
	if !sort.StringsAreSorted(signed) {
		return fmt.Errorf("signed headers not sorted: %v", signed)
	}
	var canonical strings.Builder
	fmt.Fprintf(&canonical, "%s\n%s\n\n", r.Method, r.URL.EscapedPath())
	for _, name := range signed {
		value := r.Header.Get(name)
		if name == "host" {
			value = r.Host
		}
		fmt.Fprintf(&canonical, "%s:%s\n", name, value)
	}
	payloadHash := sha256.Sum256([]byte(body))
	fmt.Fprintf(&canonical, "\n%s\n%s", fields["SignedHeaders"], hex.EncodeToString(payloadHash[:]))
	reqHash := sha256.Sum256([]byte(canonical.String()))
	toSign := "AWS4-HMAC-SHA256\n" + r.Header.Get("X-Amz-Date") + "\n" + scope[1] + "\n" + hex.EncodeToString(reqHash[:])
	key := hmacSHA256([]byte("AWS4"+secret), scopeParts[0])
	for _, p := range scopeParts[1:] {
		key = hmacSHA256(key, p)
	}
	if got := hex.EncodeToString(hmacSHA256(key, toSign)); got != fields["Signature"] {
		return fmt.Errorf("signature mismatch: got %s want %s", fields["Signature"], got)
	}
	return nil
}

type capturedAWS struct {
	mu   sync.Mutex
	seen []string
}

// awsMock records "<path> token=<X-Amz-Security-Token> signed=<SignedHeaders> valid=<bool>" per request.
func awsMock(t *testing.T, cap *capturedAWS, reply string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		verr := verifySigV4(r, string(raw), "secret-key")
		signed := ""
		if _, after, ok := strings.Cut(r.Header.Get("Authorization"), "SignedHeaders="); ok {
			signed, _, _ = strings.Cut(after, ",")
		}
		cap.mu.Lock()
		cap.seen = append(cap.seen, fmt.Sprintf("%s token=%s signed=%s valid=%v", r.URL.Path, r.Header.Get("X-Amz-Security-Token"), signed, verr == nil))
		cap.mu.Unlock()
		if verr != nil {
			t.Errorf("%s: %v", r.URL.Path, verr)
		}
		_, _ = io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestParityAWSSessionToken(t *testing.T) {
	cap := &capturedAWS{}
	base := awsMock(t, cap, `{"modelSummaries": [], "MessageId": "m"}`)
	src := `import io;
import llm;
import messaging;
let creds = {"region": "us-east-1", "accessKey": "AKIDEXAMPLE", "secretKey": "secret-key", "sessionToken": "tok-123"};
let q = messaging.connect({"driver": "sqs", "queueUrl": "` + base + `/123/orders", ...creds});
q.publish("hi");
let plain = messaging.connect({"driver": "sqs", "queueUrl": "` + base + `/123/plain", "region": "us-east-1", "accessKey": "AKIDEXAMPLE", "secretKey": "secret-key"});
plain.publish("hi");
let topic = messaging.topic({"driver": "sns", "topicArn": "arn:aws:sns:us-east-1:123:t", "endpoint": "` + base + `/sns", ...creds});
topic.publish("hi");
let bedrock = llm.client({"provider": "bedrock", "endpoint": "` + base + `", "controlEndpoint": "` + base + `", ...creds});
bedrock.invoke("amazon.titan-text", {"inputText": "hi"});
io.println(bedrock.models().length());
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if ev != "0\n" {
		t.Fatalf("got %q", ev)
	}
	withToken := "token=tok-123 signed=content-type;host;x-amz-content-sha256;x-amz-date;x-amz-security-token valid=true"
	want := []string{
		"/123/orders " + withToken,
		"/123/plain token= signed=content-type;host;x-amz-content-sha256;x-amz-date valid=true",
		"/sns " + withToken,
		"/model/amazon.titan-text/invoke " + withToken,
		"/foundation-models token=tok-123 signed=host;x-amz-content-sha256;x-amz-date;x-amz-security-token valid=true",
	}
	cap.mu.Lock()
	defer cap.mu.Unlock()
	if len(cap.seen) != 2*len(want) {
		t.Fatalf("captured %d requests, want %d: %v", len(cap.seen), 2*len(want), cap.seen)
	}
	for i, w := range want {
		for _, got := range []string{cap.seen[i], cap.seen[len(want)+i]} {
			if got != w {
				t.Fatalf("request %d: got %q\nwant %q", i, got, w)
			}
		}
	}
}
