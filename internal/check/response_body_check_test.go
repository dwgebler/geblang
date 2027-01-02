package check_test

import (
	"path/filepath"
	"testing"

	"geblang/internal/check"
)

func TestHTTPResponse_BodyOfAnyType_IsAccepted(t *testing.T) {
	// Arrange
	file := filepath.Join(t.TempDir(), "main.gb")
	source := `import http;
bytes raw = bytes.fromList([0, 255, 10]);
http.response(raw);
http.response(raw, 201, {"Content-Type": "image/png"});
http.response(body: raw);
http.response(5);
http.response("text", 404);
http.response(raw).withBody(raw);
http.response({"status": 200, "body": raw});
`

	// Act
	_, diags := check.Source(file, source, check.Options{Resolver: check.NewDefaultResolver(file), CrossModule: true})

	// Assert
	if len(diags) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", diags)
	}
}
