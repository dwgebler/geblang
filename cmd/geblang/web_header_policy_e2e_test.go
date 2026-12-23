//go:build !windows

package main

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestServe_HeaderPolicyAddsANoncePerRequest_OnBothRuntimes(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for name, runtimeFlags := range serveRuntimes {
		t.Run(name, func(t *testing.T) {
			p := startServe(t, bin, append(append([]string{"serve"}, runtimeFlags...), serveFixture(t, "headerpolicy", "site.gb"), "--port", "0")...)
			base := "http://" + p.awaitListeners(1, 1)["http"]

			_, first, firstHeaders := fetch(t, "GET", base+"/", "")
			_, second, secondHeaders := fetch(t, "GET", base+"/", "")
			missing, _, missingHeaders := fetch(t, "GET", base+"/nope", "")

			if first == "" || first == second {
				t.Fatalf("nonces not fresh per request: %q, %q", first, second)
			}
			if got := firstHeaders.Get("Content-Security-Policy"); got != "script-src 'nonce-"+first+"'" {
				t.Fatalf("csp %q for nonce %q", got, first)
			}
			if secondHeaders.Get("Content-Security-Policy") != "script-src 'nonce-"+second+"'" {
				t.Fatalf("second csp %q", secondHeaders.Get("Content-Security-Policy"))
			}
			if missing != 404 || missingHeaders.Get("X-Frame-Options") != "DENY" {
				t.Fatalf("404 without policy: %d %q", missing, missingHeaders.Get("X-Frame-Options"))
			}
		})
	}
}

func TestHeaderPolicy_RealServerAcrossCachedAndBuiltPaths(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	dir := t.TempDir()
	writeFixtureFiles(t, dir, map[string]string{
		"geblang.yaml": "name: headerpolicy\nversion: 0.0.1\n",
		"pages.gb": `module pages;
import web;
export func build(): any {
    let app = web.new();
    web.get(app, "/admin/:id", func(dict<string, any> request): dict<string, any> {
        return {"status": 200, "headers": {"Content-Type": "text/plain"}, "body": request["_cspNonce"] as string};
    });
    web.headerPolicy(app, {
        "default": {"X-Frame-Options": "DENY", "Strict-Transport-Security": {"value": "max-age=9", "httpsOnly": true}},
        "routes": {"/admin": {"X-Frame-Options": null, "Content-Security-Policy": "script-src 'nonce-{nonce}'"}},
    });
    return app;
}
`,
		"app.gb": `module app;
import http;
import io;
import web;
import pages;
export func main(list<string> args): int {
    let app = pages.build();
    let server = http.listen("127.0.0.1:0", func(dict<string, any> request): dict<string, any> {
        return web.handle(app, request);
    });
    string base = "http://" + http.serverAddr(server);
    let page = http.get(base + "/admin/7");
    let missing = http.get(base + "/x");
    http.close(server);
    io.println(page.header("Content-Security-Policy") == "script-src 'nonce-" + page.text() + "'");
    io.println(page.header("X-Frame-Options"));
    io.println(page.header("Strict-Transport-Security"));
    io.println([missing.status(), missing.header("X-Frame-Options")]);
    return 0;
}
`,
	})
	run := func(path string, args ...string) string {
		t.Helper()
		cmd := exec.Command(path, args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run %s %v: %v\n%s", path, args, err, out)
		}
		return string(out)
	}
	out := filepath.Join(dir, "headerpolicy")
	if built, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, built)
	}

	results := map[string]string{
		"cold VM":      run(bin, "-m", "app"),
		"cached VM":    run(bin, "-m", "app"),
		"evaluator":    run(bin, "--disable-vm", "-m", "app"),
		"built binary": run(out),
	}

	want := "true\nnull\nnull\n[404, \"DENY\"]\n"
	for lane, got := range results {
		if got != want {
			t.Fatalf("%s output:\n%s\nwant:\n%s", lane, got, want)
		}
	}
}
