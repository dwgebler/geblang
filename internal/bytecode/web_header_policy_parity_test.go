package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

const webHeaderPolicyProgram = `import io;
import web;

func show(any app, string method, string path, string scheme): void {
    let r = web.handle(app, {"method": method, "path": path, "scheme": scheme, "headers": {}, "query": {}, "body": ""}) as dict<string, any>;
    string text = "${r["status"]} ${r.keys()} ${r["headers"]}";
    int at = text.indexOf("nonce-");
    if (at >= 0) {
        string rest = text.substring(at + 6);
        text = text.substring(0, at + 6) + "N" + rest.substring(rest.indexOf("'"));
    }
    io.println(text);
}

let app = web.new();
web.before(app, func(dict<string, any> request): ?dict<string, any> {
    if (request["path"] == "/skip") {
        request["_headerPolicy"] = false;
    }
    return request["path"] == "/blocked" ? {"status": 403, "body": "no"} : null;
});
web.after(app, func(dict<string, any> request, dict<string, any> response): dict<string, any> {
    return web.withHeader(response, "X-After", "1");
});
web.get(app, "/", func(dict<string, any> request): dict<string, any> {
    return {"status": 200, "headers": {"x-frame-options": "SAMEORIGIN"}, "body": "${request.contains("_cspNonce")}"};
});
web.get(app, "/admin/users/:id", func(dict<string, any> request): dict<string, any> {
    return {"status": 200, "body": "${request.contains("_cspNonce")}"};
});
web.get(app, "/skip", func(dict<string, any> request): dict<string, any> {
    return {"status": 200, "body": "s"};
});
web.headerPolicy(app, {
    "default": {"X-Frame-Options": "DENY", "Strict-Transport-Security": {"value": "max-age=5", "httpsOnly": true}},
    "routes": {
        "/admin": {"X-Frame-Options": null, "Referrer-Policy": "no-referrer"},
        "GET /admin/users/:id": {"Content-Security-Policy": "script-src 'nonce-{nonce}'"},
    },
});
show(app, "GET", "/", "http");
show(app, "GET", "/", "https");
show(app, "GET", "/admin/users/4", "http");
show(app, "GET", "/admin/other", "http");
show(app, "GET", "/blocked", "http");
show(app, "GET", "/skip", "http");
show(app, "POST", "/", "http");
try {
    web.headerPolicy(app, {"default": {"X-A": null}});
} catch (ValueError e) {
    io.println(e.message);
}
`

const webHeaderPolicyWant = `200 ["body", "headers", "status"] {"X-After": "1", "x-frame-options": "SAMEORIGIN"}
200 ["body", "headers", "status"] {"X-After": "1", "x-frame-options": "SAMEORIGIN", "Strict-Transport-Security": "max-age=5"}
200 ["body", "headers", "status"] {"X-After": "1", "X-Frame-Options": "DENY", "Content-Security-Policy": "script-src 'nonce-N'"}
404 ["body", "headers", "status"] {"X-After": "1", "Referrer-Policy": "no-referrer"}
403 ["body", "headers", "status"] {"X-After": "1", "X-Frame-Options": "DENY"}
200 ["body", "headers", "status"] {"X-After": "1"}
405 ["body", "headers", "status"] {"Allow": "GET", "X-After": "1", "X-Frame-Options": "DENY"}
web.headerPolicy default header "X-A" must be text or dict
`

func TestWebHeaderPolicy_FillsMergesAndSkipsOnBothRuntimes(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, webHeaderPolicyProgram)

	if ev != webHeaderPolicyWant {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", ev, webHeaderPolicyWant)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}

const webHeaderPolicyModule = `module policyapp;

import web;

export class Pages {
    func page(dict<string, any> request): dict<string, any> {
        return {"status": 200, "body": request["_cspNonce"] as string};
    }
}

export class AdminPages extends Pages {}

export func build(): any {
    let app = web.new();
    web.get(app, "/page", AdminPages().page);
    web.headerPolicy(app, {"default": {"Content-Security-Policy": "script-src 'nonce-{nonce}'"}});
    return app;
}
`

func TestWebHeaderPolicy_RegisteredInAnotherModuleExposesTheNonce(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "policyapp.gb"), []byte(webHeaderPolicyModule), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import web;
import policyapp;

let app = policyapp.build();
let r = web.handle(app, {"method": "GET", "path": "/page", "headers": {}, "query": {}}) as dict<string, any>;
string header = (r["headers"] as dict<string, any>)["Content-Security-Policy"] as string;
io.println(header == "script-src 'nonce-${r["body"]}'");
io.println((r["body"] as string).length() > 0);
`

	ev, vm := parityOutputsModulesDir(t, dir, source)

	if ev != "true\ntrue\n" {
		t.Fatalf("evaluator output: %q", ev)
	}
	if vm != ev {
		t.Fatalf("vm output:\n%s\nevaluator output:\n%s", vm, ev)
	}
}
