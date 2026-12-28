package bytecode_test

import (
	"path/filepath"
	"strconv"
	"testing"
)

func TestParityLoggerLifetime_KeptAcrossRequests(t *testing.T) {
	// Arrange
	path := strconv.Quote(filepath.Join(t.TempDir(), "app.log"))
	modules := map[string]string{"trail.gb": `module trail;
import log;
export class Trail {
    any logger = null;
    func record(string path): void {
        if (this.logger == null) { this.logger = log.file(path); }
        this.logger.info("seen");
    }
}
`}
	source := `import io;
import http;
import trail;
string path = ` + path + `;
io.writeText(path, "");
let kept = trail.Trail();
let server = http.listen("127.0.0.1:0", func(dict<string, any> r): any {
    try { kept.record(path); return {"status": 200, "body": "ok"}; } catch (Error e) { return {"status": 200, "body": e.message}; }
}, {"shareHandler": true});
for (i in 1..3) { io.println(http.get("http://" + http.serverAddr(server) + "/").text()); }
http.close(server);
kept.logger.close();
io.println(io.readText(path).trim().split("\n").length());
try { kept.record(path); } catch (Error e) { io.println("closed"); }
`
	want := "ok\nok\nok\n3\nclosed\n"

	// Act
	eval, vm := parityModuleOutputs(t, modules, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
