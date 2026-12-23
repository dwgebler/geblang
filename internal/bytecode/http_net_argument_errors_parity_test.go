package bytecode_test

import "testing"

func TestParityHTTPNet_ArgumentAndOptionTypeErrorsAreValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import net;
import websocket;
func show(string label, func(): any f): void {
    try {
        f();
        io.println("${label}: accepted");
    } catch (ValueError e) {
        io.println("${label}: ValueError ${e.message}");
    } catch (Error e) {
        io.println("${label}: ${typeof(e)} ${e.message}");
    }
}
any five = 5;
any str = "x";
show("ws opts", func(): any { return websocket.connect("ws://127.0.0.1:9/", {}, five); });
show("ws headers", func(): any { return websocket.connect("ws://127.0.0.1:9/", five); });
show("ws header value", func(): any { return websocket.connect("ws://127.0.0.1:9/", {"a": five}); });
show("ws max", func(): any { return websocket.connect("ws://127.0.0.1:9/", {}, {"maxMessageBytes": -1}); });
show("ws idle", func(): any { return websocket.connect("ws://127.0.0.1:9/", {}, {"idleTimeoutMs": str}); });
show("ws upgrade", func(): any { return websocket.upgrade(five); });
show("http.stream", func(): any { return http.stream(five); });
show("get opts", func(): any { return http.get("http://127.0.0.1:9/", five); });
show("requestWithOptions", func(): any { return http.requestWithOptions(five); });
show("requestStream", func(): any { return http.requestStream(five); });
show("newClient", func(): any { return http.newClient(five); });
let c = http.newClient();
show("Client.request", func(): any { return c.request(five); });
show("Client.requestAsync", func(): any { return c.requestAsync(five); });
show("setTimeout", func(): any { return c.setTimeout(str); });
show("Builder.timeout", func(): any { return http.build("http://x/").timeout(str); });
show("Builder.withTimeout", func(): any { return http.build("http://x/").withTimeout(str); });
show("listen addr", func(): any { return http.listen(five, func(any r): any { return r; }); });
show("listen handler", func(): any { return http.listen("127.0.0.1:0", five); });
show("serve addr", func(): any { return http.serve(five, func(any r): any { return r; }); });
show("serve opts", func(): any { return http.serve("127.0.0.1:0", func(any r): any { return r; }, five); });
show("joinHostPort host", func(): any { return net.joinHostPort(five, 1); });
show("joinHostPort port", func(): any { return net.joinHostPort("h", 70000); });
show("joinHostPort port type", func(): any { return net.joinHostPort("h", (true as any)); });
show("connectTcp addr", func(): any { return net.connectTcp(five); });
show("dial host", func(): any { return net.dial(five, 1); });
show("dial port", func(): any { return net.dial("h", str); });
show("net.serve handler", func(): any { return net.serve("127.0.0.1", 0, five); });
show("net.serve port", func(): any { return net.serve("127.0.0.1", str, func(any s): void {}); });
show("net.serve opts", func(): any { return net.serve("127.0.0.1", 0, func(any s): void {}, five); });
`
	want := `ws opts: ValueError websocket.connect opts must be dict<string, any>
ws headers: ValueError websocket.connect headers must be dict<string, string>
ws header value: ValueError websocket.connect headers must be dict<string, string>
ws max: ValueError websocket.connect opts.maxMessageBytes must be a non-negative int
ws idle: ValueError websocket.connect opts.idleTimeoutMs must be a non-negative int
ws upgrade: ValueError websocket.upgrade handler must be function
http.stream: ValueError http.stream handler must be function
get opts: ValueError http.get headers must be dict or http.Headers
requestWithOptions: ValueError http.requestWithOptions options must be dict
requestStream: ValueError http.requestStream options must be dict
newClient: ValueError http.newClient options must be dict
Client.request: ValueError Client.request options must be dict
Client.requestAsync: ValueError Client.requestAsync options must be dict
setTimeout: ValueError Client.setTimeout argument must be int
Builder.timeout: ValueError Builder.timeout argument must be int
Builder.withTimeout: ValueError Builder.withTimeout argument must be int
listen addr: ValueError http.listen address must be string
listen handler: ValueError http.listen handler must be a function
serve addr: ValueError http.serve address must be string
serve opts: ValueError http.serve opts must be dict
joinHostPort host: ValueError net.joinHostPort host must be string
joinHostPort port: ValueError net.joinHostPort port 70000 is out of range 0-65535
joinHostPort port type: ValueError net.joinHostPort port must be int or string
connectTcp addr: ValueError net.connectTcp address must be string
dial host: ValueError net.dial host must be string
dial port: ValueError net.dial port must be int
net.serve handler: ValueError net.serve handler must be a function
net.serve port: ValueError net.serve port must be int
net.serve opts: ValueError net.serve opts must be dict
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
