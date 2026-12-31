package bytecode_test

import "testing"

func TestParityHTTPServerOptions_WrongValuesRaiseValueError(t *testing.T) {
	// Arrange
	source := `import io;
import http;
import net;
let h = func(Request r): any { return "ok"; };
for (opts in [
    {"maxConcurrent": -1}, {"queueSize": "5"}, {"onOverload": 1}, {"onOverload": "queue"},
    {"maxBodyBytes": "1k"}, {"maxBodyValues": -2}, {"maxConnections": true}, {"maxStreams": -1},
    {"readHeaderTimeoutMs": "5"}, {"writeTimeoutMs": -1}, {"maxWebSocketMessageBytes": -1},
    {"webSocketPingIntervalMs": "x"}, {"webSocketAllowedOrigins": "https://a.example"},
    {"webSocketAllowedOrigins": ["a.example"]}, {"trustedProxies": "private"},
    {"trustedProxies": [1]}, {"trustedProxies": ["10.0.0.0/33"]}, {"trustedProxies": ["nope"]},
    {"trustedHeaders": "X-User"}, {"trustedHeaders": [1]}, {"trustedHeaders": ["X User"]}, {"trustedHeaders": ["host"]},
    {"ipBlocklist": "10.0.0.1"}, {"debug": "yes"}, {"shareHandler": 1}, {"onError": "log"}
]) {
    try {
        http.listen("127.0.0.1:0", h, opts);
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
let nh = func(dict<string, any> sock): void {};
for (opts in [{"maxConnections": -1}, {"idleTimeoutMs": "1"}, {"ipBlocklist": 3}, {"shareHandler": "no"}]) {
    try {
        net.serve("127.0.0.1", 0, nh, opts);
        io.println("accepted");
    } catch (ValueError e) {
        io.println(e.message);
    }
}
`
	want := `http.listen opts.maxConcurrent must be a non-negative int
http.listen opts.queueSize must be a non-negative int
http.listen opts.onOverload must be string
http.listen opts.onOverload must be "reject", "wait", or "drop"
http.listen opts.maxBodyBytes must be a non-negative int
http.listen opts.maxBodyValues must be a non-negative int
http.listen opts.maxConnections must be a non-negative int
http.listen opts.maxStreams must be a non-negative int
http.listen opts.readHeaderTimeoutMs must be a non-negative int
http.listen opts.writeTimeoutMs must be a non-negative int
http.listen opts.maxWebSocketMessageBytes must be a non-negative int
http.listen opts.webSocketPingIntervalMs must be a non-negative int
http.listen opts.webSocketAllowedOrigins must be a list of origins such as "https://app.example.com"
http.listen opts.webSocketAllowedOrigins entry "a.example" is not an origin such as "https://app.example.com"
http.listen opts.trustedProxies must be a list of strings
http.listen opts.trustedProxies entries must be strings
http.listen invalid trustedProxies CIDR "10.0.0.0/33"
http.listen invalid trustedProxies IP "nope"
http.listen opts.trustedHeaders must be a list of strings
http.listen opts.trustedHeaders entries must be strings
http.listen invalid trustedHeaders name "X User"
http.listen invalid trustedHeaders name "host"
http.listen opts.ipBlocklist must be a net.IpSet
http.listen opts.debug must be a bool
http.listen opts.shareHandler must be a bool
http.listen opts.onError must be a function
net.serve opts.maxConnections must be a non-negative int
net.serve opts.idleTimeoutMs must be a non-negative int
net.serve opts.ipBlocklist must be a net.IpSet
net.serve opts.shareHandler must be a bool
`

	// Act
	eval, vm := parityOutputsStdlib(t, source)

	// Assert
	if eval != want || vm != want {
		t.Fatalf("eval %q\nvm %q\nwant %q", eval, vm, want)
	}
}
