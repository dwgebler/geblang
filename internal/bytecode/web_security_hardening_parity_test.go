package bytecode_test

import (
	"testing"
)

func TestParityWebCookieValidationAndSameSiteDefault(t *testing.T) {
	// Arrange
	source := `import io;
import web.http as wh;

func attempt(callable fn): string {
    try {
        fn();
        return "ok";
    } catch (ValueError e) {
        return "rejected";
    }
}

let base = {"status": 200, "body": ""};
io.println(wh.header(wh.withCookie(base, "s", "v"), "Set-Cookie"));
io.println(wh.header(wh.withCookieOptions(base, "s", "a=b", {"sameSite": "Strict", "maxAge": 5}), "Set-Cookie"));
io.println(wh.Response(200, "").cookie("s", "v").headerValues("Set-Cookie"));
io.println(attempt(func(): void { wh.withCookie(base, "s", "x; Domain=evil"); }));
io.println(attempt(func(): void { wh.withCookie(base, "a b", "v"); }));
io.println(attempt(func(): void { wh.Response(200, "").cookieOptions("s", "v", {"path": "/; Secure"}); }));
io.println(attempt(func(): void { wh.withCookieOptions(base, "s", "v", {"maxAge": "1; x"}); }));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `s=v; SameSite=Lax
s=a=b; Max-Age=5; SameSite=Strict
["s=v; SameSite=Lax"]
rejected
rejected
rejected
rejected
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityWebCorsPreflightAndCredentialGuard(t *testing.T) {
	// Arrange
	source := `import io;
import web.middleware as wm;
import web.router as router;

let app = router.newRouter();
router.use(app, wm.cors("https://a.example", "GET,POST", "Content-Type", 60));
router.post(app, "/items", func(dict<string, any> req): dict<string, any> {
    return {"status": 201, "body": "created"};
});
let pre = router.handle(app, {"method": "OPTIONS", "path": "/items", "headers": {"Access-Control-Request-Method": "POST"}, "body": ""});
io.println(pre["status"]);
io.println(pre["headers"]["Access-Control-Max-Age"]);
io.println(pre["headers"].hasKey("Allow"));
let plain = router.handle(app, {"method": "POST", "path": "/items", "headers": {}, "body": ""});
io.println(plain["status"]);
io.println(plain["headers"].hasKey("Access-Control-Max-Age"));
try {
    wm.corsCredentials("*", "GET", "Content-Type");
    io.println("accepted");
} catch (ValueError e) {
    io.println("rejected");
}
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `204
60
false
201
false
rejected
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityWebSignedSessionExpiryAndRedisIdValidation(t *testing.T) {
	// Arrange
	source := `import crypt;
import datetime;
import io;
import web.session as session;

class RecordingRedis {
    dict<string, string> data = {};
    list<string> reads = [];

    func get(string key): any {
        this.reads.push(key);
        return this.data.contains(key) ? this.data[key] : null;
    }
}

let written = session.withSession({}, {"user": "ada"}, "k", {}, 60, {"scheme": "https"});
let header = written["headers"]["Set-Cookie"] as string;
io.println(header.contains("HttpOnly") && header.contains("SameSite=Lax") && header.contains("Secure") && header.contains("Max-Age=60"));
io.println(session.session({"headers": {"Cookie": header.split(";")[0]}}, "k"));
let stale = crypt.jwtSign({"session": {"user": "ada"}, "exp": datetime.nowUnix() - 5}, "k");
io.println(session.session({"headers": {"Cookie": "geb_session=" + stale}}, "k"));
let legacy = crypt.jwtSign({"user": "ada"}, "k");
io.println(session.session({"headers": {"Cookie": "geb_session=" + legacy}}, "k"));

let client = RecordingRedis();
let store = session.redisSessionStore(client, "s:", 60);
io.println(store.load({"headers": {"Cookie": "geb_sid=../x"}}));
io.println(client.reads);
string id = "ef".repeat(32);
client.data["s:" + id] = "[1]";
io.println(store.load({"headers": {"Cookie": "geb_sid=" + id}}));
client.data["s:" + id] = "{\"n\": 1}";
io.println(store.load({"headers": {"Cookie": "geb_sid=" + id}}));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `true
{"user": "ada"}
{}
{}
{}
[]
{}
{"n": 1}
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityWebCsrfExpiryAndBinding(t *testing.T) {
	// Arrange
	source := `import crypt;
import datetime;
import io;
import web.auth as auth;

func req(string token): dict<string, any> {
    return {"method": "POST", "path": "/", "headers": {"Cookie": "geb_csrf=" + token, "X-CSRF-Token": token}, "body": ""};
}

io.println(auth.verifyCsrf(req(auth.csrfToken("k")), "k"));
let bound = auth.csrfToken("k", 60, "sid-1");
io.println(auth.verifyCsrf(req(bound), "k", "geb_csrf", "sid-1"));
io.println(auth.verifyCsrf(req(bound), "k", "geb_csrf", "sid-2"));
io.println(auth.verifyCsrf(req(bound), "k"));
io.println(auth.verifyCsrf(req(crypt.jwtSign({"csrf": "x"}, "k")), "k"));
io.println(auth.verifyCsrf(req(crypt.jwtSign({"csrf": "x", "exp": datetime.nowUnix() - 1, "bind": ""}, "k")), "k"));
io.println(auth.withCsrf({}, "k", {}, 90)["headers"]["Set-Cookie"].contains("Max-Age=90"));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `true
true
false
false
false
false
true
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}

func TestParityWebRouterKeepsRawPathAndAddsRoutePath(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import web.router as router;

let app = router.newRouter();
router.before(app, func(dict<string, any> req): ?dict<string, any> {
    let path = req["path"] as string;
    io.println("before " + path + " " + (req["routePath"] as string));
    if ((req["routePath"] as string) == "/admin") {
        return {"status": 403, "body": "guarded"};
    }
    if (path.startsWith("/docs") && !path.endsWith("/")) {
        return {"status": 301, "headers": {"Location": path + "/"}, "body": ""};
    }
    return null;
});
router.get(app, "/docs", func(dict<string, any> req): dict<string, any> {
    return {"status": 200, "body": "docs"};
});
router.get(app, "/items/:id", func(http.Request req): dict<string, any> {
    return {"status": 200, "body": req.path + " " + req.routePath + " " + (req.toDict()["routePath"] as string)};
});
io.println(router.handle(app, {"method": "GET", "path": "/admin/", "headers": {}, "body": ""})["status"]);
io.println(router.handle(app, {"method": "GET", "path": "/docs", "headers": {}, "body": ""})["status"]);
io.println(router.handle(app, {"method": "GET", "path": "/docs/", "headers": {}, "body": ""})["body"]);
io.println(router.handle(app, {"method": "GET", "path": "/items/7/", "headers": {}, "body": ""})["body"]);
io.println(http.Request({"method": "GET", "path": "/x/"}).toDict().hasKey("routePath"));
`

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	want := `before /admin/ /admin
403
before /docs /docs
301
before /docs/ /docs
docs
before /items/7/ /items/7
/items/7/ /items/7 /items/7
false
`
	if ev != want {
		t.Fatalf("unexpected output:\n%s\nwant:\n%s", ev, want)
	}
}
