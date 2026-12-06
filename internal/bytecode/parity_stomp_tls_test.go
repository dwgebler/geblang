package bytecode_test

import (
	"bufio"
	"net"
	"strconv"
	"strings"
	"testing"
)

// serveFakeStomp answers CONNECT with CONNECTED and SUBSCRIBE with one MESSAGE echoing the destination.
func serveFakeStomp(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	for {
		frame, err := r.ReadString(0)
		if err != nil {
			return
		}
		frame = strings.TrimLeft(frame, "\r\n")
		command, rest, _ := strings.Cut(frame, "\n")
		headers := map[string]string{}
		for _, line := range strings.Split(rest, "\n") {
			if line == "" {
				break
			}
			if k, v, ok := strings.Cut(line, ":"); ok {
				headers[k] = v
			}
		}
		var out string
		switch command {
		case "CONNECT":
			out = "CONNECTED\nversion:1.2\n\n\x00"
		case "SUBSCRIBE":
			body := "hello " + headers["destination"]
			out = "MESSAGE\nsubscription:" + headers["id"] + "\nmessage-id:m-1\nack:a-1\ncontent-length:" + strconv.Itoa(len(body)) + "\n\n" + body + "\x00"
		default:
			continue
		}
		if _, err := conn.Write([]byte(out)); err != nil {
			return
		}
	}
}

func TestParityStompTLS(t *testing.T) {
	pki := newTestPKI(t)
	addr := tlsListen(t, pki, false, serveFakeStomp)
	host, port, _ := net.SplitHostPort(addr)
	plainAddr := plainGreeter(t, "CONNECTED\n\n\x00")
	_, plainPort, _ := net.SplitHostPort(plainAddr)
	ca := geblangString(pki.caPEM)
	src := `import io;
import messaging;
import sockets;
let ca = ` + ca + `;
let q = messaging.connect({"driver": "stomp", "host": "` + host + `", "port": ` + port + `, "destination": "/queue/orders", "tls": {"caCerts": ca, "serverName": "localhost"}});
io.println(q.receive(2000)["body"]);
q.close();
let t = messaging.topic({"driver": "activemq", "host": "` + host + `", "port": ` + port + `, "destination": "news", "tls": {"verify": false}});
t.close();
io.println("topic over tls");
try {
    messaging.connect({"driver": "stomp", "host": "` + host + `", "port": ` + port + `, "destination": "/queue/x", "tls": true});
} catch (TlsError e) {
    io.println("untrusted: TlsError");
}
try {
    messaging.connect({"driver": "stomp", "host": "127.0.0.1", "port": ` + plainPort + `, "destination": "/queue/x", "tls": {"verify": false}});
} catch (TlsError e) {
    io.println("plain broker: TlsError");
}
let raw = sockets.dial("` + host + `", ` + port + `, {"tls": {"caCerts": ca, "serverName": "localhost"}});
raw.write("CONNECT\naccept-version:1.2\nhost:/\n\n\u{0}");
io.println(raw.readLine());
raw.close();
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	want := "hello /queue/orders\ntopic over tls\nuntrusted: TlsError\nplain broker: TlsError\nCONNECTED\n"
	if ev != want {
		t.Fatalf("got %q\nwant %q", ev, want)
	}
}
