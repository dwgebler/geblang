package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParityIsolatedRequests_SharedAndCopiedModulesKeepStatePerRequest(t *testing.T) {
	// Arrange
	dir := t.TempDir()
	donors := map[string]string{
		"shared_donor.gb": "module shared_donor;\n\nexport let label = \"lab\";\nlet current = \"none\";\n\nexport func setName(string n): void {\n    current = n;\n    label = n;\n}\n\nexport func name(): string {\n    return current;\n}\n",
		"listy_donor.gb":  "module listy_donor;\n\nexport let items = [];\n\nexport func add(string s): int {\n    items.push(s);\n    return items.length();\n}\n",
	}
	for name, body := range donors {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	source := `import io;
import http;
import shared_donor as s;
import listy_donor as l;
let srv = http.listen("127.0.0.1:0", func(Request r): Response {
    s.setName(r.path);
    int added = l.add(r.path);
    return http.response("${s.name()} ${s.label} ${added} ${l.items}", 200);
});
string base = "http://" + http.serverAddr(srv);
io.println(http.get(base + "/a").text());
io.println(http.get(base + "/b").text());
http.close(srv);
io.println("${s.name()} ${s.label} ${l.items}");
`

	// Act
	ev, vm := parityOutputsModulesDir(t, dir, source)

	// Assert
	want := "/a /a 1 [\"/a\"]\n/b /b 1 [\"/b\"]\nnone lab []\n"
	if ev != want || vm != want {
		t.Fatalf("evaluator=%q VM=%q want %q", ev, vm, want)
	}
}
