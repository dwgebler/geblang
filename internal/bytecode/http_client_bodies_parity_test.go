package bytecode_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// startBodyServer describes each request body; /flaky/KEY answers 503 twice before listing every body it received.
func startBodyServer(t *testing.T) string {
	t.Helper()
	var mu sync.Mutex
	attempts := map[string][]string{}
	mux := http.NewServeMux()
	describe := func(r *http.Request) string {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return "read failed: " + err.Error()
		}
		length := fmt.Sprintf("length=%d", r.ContentLength)
		if len(r.TransferEncoding) > 0 {
			length = strings.Join(r.TransferEncoding, ",")
		}
		return fmt.Sprintf("%s %x %s type=%q", r.Method, body, length, r.Header.Get("Content-Type"))
	}
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, describe(r)) })
	mux.HandleFunc("/moved/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		code := http.StatusTemporaryRedirect
		if strings.HasSuffix(r.URL.Path, "308") {
			code = http.StatusPermanentRedirect
		}
		http.Redirect(w, r, "/echo", code)
	})
	mux.HandleFunc("/flaky/", func(w http.ResponseWriter, r *http.Request) {
		seen := describe(r)
		mu.Lock()
		defer mu.Unlock()
		attempts[r.URL.Path] = append(attempts[r.URL.Path], seen)
		if len(attempts[r.URL.Path]) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		fmt.Fprint(w, strings.Join(attempts[r.URL.Path], " | "))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server.URL
}

// clientBodyOutputs runs body on both runtimes with helpers for files, pipes and the server in scope.
func clientBodyOutputs(t *testing.T, body string) (string, string) {
	t.Helper()
	source := `import io;
import http;
import proc;
import streams;

string base = "` + startBodyServer(t) + `";
string run = io.tempFile("run").split("/").last() as string;
Client c = http.newClient({});
bytes raw = bytes.fromList([0, 255, 10, 200]);
string path = io.tempFile("body");
io.writeBytes(path, raw);
func show(string name, func f): void {
    try { io.println("${name}: ${f()}"); } catch (Error e) { io.println("${name}: ${typeof(e)} ${e.message}"); }
}
func post(string where, any body): dict<string, any> {
    return {"method": "POST", "url": base + where, "body": body};
}
func pipe(): any {
    let p = proc.spawn("printf", ["abcd"]);
    return p.stdout;
}
`
	return parityOutputsStdlib(t, source+body)
}

func TestParityClientBodies_EveryCallForm_SendsBytesAndFiles(t *testing.T) {
	// Arrange
	source := `
for (string kind in ["bytes", "file", "wrapper"]) {
    func make(): any {
        if (kind == "bytes") { return raw; }
        return kind == "file" ? io.open(path, "r") : streams.open(path);
    }
    show("${kind} request", func(): any { return c.request(post("/echo", make())).text(); });
    show("${kind} requestAsync", func(): any { return (await c.requestAsync(post("/echo", make()))).text(); });
    show("${kind} post", func(): any { return c.post(base + "/echo", make()).text(); });
    show("${kind} postAsync", func(): any { return (await c.postAsync(base + "/echo", make())).text(); });
    show("${kind} client fetchAll", func(): any { return (await c.fetchAll([post("/echo", make())]))[0].text(); });
    show("${kind} client fetchStream", func(): any { return c.fetchStream([post("/echo", make())]).next().text(); });
    show("${kind} fetchAll", func(): any { return (await http.fetchAll([post("/echo", make())]))[0].text(); });
    show("${kind} fetchStream", func(): any { return http.fetchStream([post("/echo", make())]).next().text(); });
    show("${kind} withBody", func(): any { return http.request(base + "/echo").withMethod("POST").withBody(make()).send().text(); });
    show("${kind} body", func(): any { return http.build(base + "/echo").method("POST").body(make()).send().text(); });
    show("${kind} options", func(): any { return http.requestWithOptions(post("/echo", make())).text(); });
    show("${kind} http.post", func(): any { return http.post(base + "/echo", make()).text(); });
}
`
	var want strings.Builder
	for _, kind := range []string{"bytes", "file", "wrapper"} {
		for _, call := range []string{"request", "requestAsync", "post", "postAsync", "client fetchAll", "client fetchStream", "fetchAll", "fetchStream", "withBody", "body", "options", "http.post"} {
			fmt.Fprintf(&want, "%s %s: POST 00ff0ac8 length=4 type=\"\"\n", kind, call)
		}
	}

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != want.String() || vm != want.String() {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want.String())
	}
}

func TestParityClientBodies_EmptyAndStreams_SetTheLength(t *testing.T) {
	// Arrange
	source := `
string empty = io.tempFile("empty");
show("string", func(): any { return c.post(base + "/echo", "text").text(); });
show("empty string", func(): any { return c.post(base + "/echo", "").text(); });
show("empty bytes", func(): any { return c.post(base + "/echo", bytes.fromList([])).text(); });
show("empty file", func(): any { return c.post(base + "/echo", io.open(empty, "r")).text(); });
show("body after withBodyFile", func(): any { return http.request(base + "/echo").withMethod("POST").withBodyFile(empty).body("x").send().text(); });
show("empty withBodyFile", func(): any { return http.request(base + "/echo").withMethod("POST").withBodyFile(empty).send().text(); });
show("null", func(): any { return c.request(post("/echo", null)).text(); });
show("memory", func(): any { return c.post(base + "/echo", io.memory("abcd")).text(); });
show("pipe", func(): any { return c.post(base + "/echo", pipe()).text(); });
show("pipe options", func(): any { return http.requestWithOptions(post("/echo", pipe())).text(); });
show("unsized file", func(): any { return c.post(base + "/echo", io.open("/proc/self/comm", "r")).text().length() > 20; });
`
	want := `string: POST 74657874 length=4 type=""
empty string: POST  length=0 type=""
empty bytes: POST  length=0 type=""
empty file: POST  length=0 type=""
body after withBodyFile: POST 78 length=1 type=""
empty withBodyFile: POST  length=0 type=""
null: POST  length=0 type=""
memory: POST 61626364 length=4 type=""
pipe: POST 61626364 chunked type=""
pipe options: POST 61626364 chunked type=""
unsized file: true
`

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}

func TestParityClientBodies_RetriesAndRedirects_ResendTheWholeBody(t *testing.T) {
	// Arrange
	source := `
func fromSecond(): any {
    let f = io.open(path, "r");
    io.seek(f, 1);
    return f;
}
func flaky(string key, any body): string {
    let options = post("/flaky/" + run + key, body);
    options["retries"] = 3;
    options["retryBackoffMs"] = 1;
    let r = c.request(options);
    return "${r.status()} ${r.text()}";
}
show("retry bytes", func(): any { return flaky("b", raw); });
show("retry file", func(): any { return flaky("f", fromSecond()); });
show("retry memory", func(): any { return flaky("m", io.memory("abcd")); });
show("retry pipe", func(): any { return flaky("p", pipe()); });
for (string code in ["307", "308"]) {
    string where = "/moved/" + code;
    show("${code} bytes", func(): any { return c.request(post(where, raw)).text(); });
    show("${code} file", func(): any { return c.request(post(where, fromSecond())).text(); });
    show("${code} options file", func(): any { return http.requestWithOptions(post(where, fromSecond())).text(); });
    show("${code} http.post file", func(): any { return http.post(base + where, fromSecond()).text(); });
    show("${code} stream file", func(): any { return http.requestStream(post(where, fromSecond())).read(); });
    show("${code} withBodyFile", func(): any { return http.request(base + where).withMethod("POST").withBodyFile(path).send().text(); });
    show("${code} pipe", func(): any { return c.request(post(where, pipe())).status(); });
}
`
	const part = `POST ff0ac8 length=3 type=""`
	const whole = `POST 00ff0ac8 length=4 type=""`
	const text = `POST 61626364 length=4 type=""`
	three := func(s string) string { return s + " | " + s + " | " + s }
	want := "retry bytes: 200 " + three(whole) + "\nretry file: 200 " + three(part) + "\nretry memory: 200 " + three(text) +
		"\nretry pipe: 503 POST 61626364 chunked type=\"\"\n"
	for _, code := range []string{"307", "308"} {
		want += code + " bytes: " + whole + "\n" + code + " file: " + part + "\n" + code + " options file: " + part + "\n" +
			code + " http.post file: " + part + "\n" + code + " stream file: " + part + "\n" + code + " withBodyFile: " + whole + "\n" + code + " pipe: " + code + "\n"
	}

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}

func TestParityClientBodies_ClonedBuilders_SendTheWholeFileEachTime(t *testing.T) {
	// Arrange
	source := `
import async;
let f = io.open(path, "r");
io.seek(f, 1);
let first = http.request(base + "/echo").withMethod("POST").withBody(f);
let second = first.withHeader("Content-Type", "image/png");
io.println(first.send().text());
io.println(second.send().text());
io.println(first.send().text());
list<any> tasks = [];
for (int i in 0..15) { tasks.push(async.run(func(): string { return (i % 2 == 0 ? first : second).send().text(); })); }
for (any t in tasks) { assert((await t).startsWith("POST ff0ac8 length=3 ")); }
for (any r in await http.fetchAll([first, second, first])) { io.println(r.text()); }
for (any r in await c.fetchAll([first, second])) { io.println(r.text()); }
io.println(first.withBody("x").send().text());
io.close(f);
show("closed", func(): any { return first.send().text(); });
`
	const plain = `POST ff0ac8 length=3 type=""` + "\n"
	const image = `POST ff0ac8 length=3 type="image/png"` + "\n"
	want := plain + image + plain + plain + image + plain + plain + image + "POST 78 length=1 type=\"\"\n"

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != vm || !strings.HasPrefix(eval, want) || !strings.Contains(eval, "closed: RuntimeError unknown file handle") {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}

func TestParityClientBodies_FileHandle_StaysOpenAtItsEnd(t *testing.T) {
	// Arrange
	source := `
string lines = io.tempFile("lines");
io.writeText(lines, "one\ntwo\n");
let f = io.open(lines, "r");
io.readLine(f);
io.println(c.request(post("/echo", f)).text());
io.println("${io.tell(f)} ${io.readLine(f)}");
io.seek(f, 4);
io.println((await c.fetchAll([post("/echo", f)]))[0].text());
io.close(f);
`
	want := "POST 74776f0a length=4 type=\"\"\n8 null\nPOST 74776f0a length=4 type=\"\"\n"

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}

func TestParityClientBodies_OtherValues_AreRefused(t *testing.T) {
	// Arrange
	source := `
class Forged { any handle; func Forged(any h) { this.handle = h; } }
let open = io.open(path, "r");
for (any bad in [3, {"handle": open}, [open], Forged(3)]) {
    string kind = "${typeof(bad)}";
    show("${kind} request", func(): any { return c.request(post("/echo", bad)).text(); });
    show("${kind} requestAsync", func(): any { return (await c.requestAsync(post("/echo", bad))).text(); });
    show("${kind} post", func(): any { return c.post(base + "/echo", bad).text(); });
    show("${kind} postAsync", func(): any { return (await c.postAsync(base + "/echo", bad)).text(); });
    show("${kind} fetchAll", func(): any { return await http.fetchAll([post("/echo", bad)]); });
    show("${kind} withBody", func(): any { return http.request(base).withBody(bad); });
    show("${kind} body", func(): any { return http.build(base).body(bad); });
}
io.println(io.tell(open));
`
	want := ""
	for _, kind := range []string{"int", "dict", "list", "Forged"} {
		want += kind + " request: ValueError Client.request options.body must be a string\n" +
			kind + " requestAsync: ValueError Client.requestAsync options.body must be a string\n" +
			kind + " post: ValueError Client.post body must be string\n" +
			kind + " postAsync: ValueError Client.postAsync body must be string\n" +
			kind + " fetchAll: ValueError http.fetchAll request spec body must be a string\n" +
			kind + " withBody: ValueError Builder.withBody argument must be string\n" +
			kind + " body: ValueError Builder.body argument must be string\n"
	}
	want += "0\n"

	// Act
	eval, vm := clientBodyOutputs(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval:\n%s\nvm:\n%s\nwant:\n%s", eval, vm, want)
	}
}
