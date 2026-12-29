package bytecode_test

import (
	"bufio"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
)

// serveRequestLines answers each request with the exact request line it read, and /last with the line before it.
func serveRequestLines(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { listener.Close() })
	var mu sync.Mutex
	last := ""
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				reader := bufio.NewReader(conn)
				line, _ := reader.ReadString('\n')
				for {
					header, err := reader.ReadString('\n')
					if err != nil || header == "\r\n" {
						break
					}
				}
				line = strings.TrimSuffix(line, "\r\n")
				mu.Lock()
				body := line
				if strings.HasPrefix(line, "GET /last ") {
					body = last
				}
				last = line
				mu.Unlock()
				status := "200 OK"
				if strings.HasPrefix(line, "GET /moved ") {
					status = "302 Found\r\nLocation: /to?q=\u00e9 <\"b\">&p=%C3%A9+%zz#there \u00e9"
				}
				fmt.Fprintf(conn, "HTTP/1.1 %s\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", status, len(body), body)
			}()
		}
	}()
	return listener.Addr().String()
}

func TestParityHTTPQueryEncodingRequestLines(t *testing.T) {
	addr := serveRequestLines(t)
	ev, vm := parityOutputsStdlib(t, `import io;
import http;
import websocket;
import async.http as ahttp;
let addr = "`+addr+`";
let base = "http://" + addr;
for (query in ["a=b c", "q=é", "q=<\"x\">", "a=\u{1}\t\r\n\u{7F}", "q=%C3%A9%20x", "q=100%&r=%zz", "q=a+b", "'|{}^[]=\\", "", "q=a?b"]) {
    io.println(http.get(base + "/x?" + query).text());
}
io.println(http.get(base + "/ü").text());
io.println(http.get(base + "/x?q=é#é ?").text());
io.println(http.get(base + "/x#a?b c").text());
io.println(http.get(base + "/x?q=é").url() == base + "/x?q=%C3%A9");

io.println(http.get(base + "/moved").text());
io.println(http.requestWithOptions({"url": base + "/moved", "followRedirects": true}).text());
io.println(http.newClient().get(base + "/moved").text());

string address = base + "/s?q=é b";
io.println(http.post(address, "").text());
io.println(http.postJson(address, 1).text());
io.println(http.request("PUT", address, "").text());
io.println(http.request(address).send().text());
io.println(http.request(base + "/s?q=é\t").withQuery("w", "é b").send().text());
io.println(http.requestWithOptions({"url": address}).text());
io.println((await http.getAll([address]))[0].text());
io.println((await http.fetchAll([{"url": address}]))[0].text());
io.println(http.fetchStream([{"url": address}]).next().text());
io.println((await ahttp.get(address)).text());

let client = http.newClient({"baseUrl": base});
io.println(client.get("/c?q=é b").text());
io.println(client.request({"url": "/c?q=é b"}).text());
io.println((await client.getAsync("/c?q=é b")).text());
io.println((await client.requestAsync({"url": "/c?q=é b"})).text());
io.println((await client.fetchAll([{"url": "/c?q=é b"}]))[0].text());
io.println(http.newClient({"proxy": base}).get("http://target.invalid/p?q=é b").text());

http.requestStream({"url": address}).close();
io.println(http.get(base + "/last").text());
try { websocket.connect("ws://" + addr + "/ws?q=é b"); } catch (IOError e) { io.println("IOError"); }
io.println(http.get(base + "/last").text());
`)
	redirected := "GET /to?q=%C3%A9%20%3C%22b%22%3E&p=%C3%A9+%zz HTTP/1.1\n"
	want := "GET /x?a=b%20c HTTP/1.1\n" +
		"GET /x?q=%C3%A9 HTTP/1.1\n" +
		"GET /x?q=%3C%22x%22%3E HTTP/1.1\n" +
		"GET /x?a=%01%09%0D%0A%7F HTTP/1.1\n" +
		"GET /x?q=%C3%A9%20x HTTP/1.1\n" +
		"GET /x?q=100%&r=%zz HTTP/1.1\n" +
		"GET /x?q=a+b HTTP/1.1\n" +
		"GET /x?'|{}^[]=\\ HTTP/1.1\n" +
		"GET /x? HTTP/1.1\n" +
		"GET /x?q=a?b HTTP/1.1\n" +
		"GET /%C3%BC HTTP/1.1\n" +
		"GET /x?q=%C3%A9 HTTP/1.1\n" +
		"GET /x HTTP/1.1\n" +
		"true\n" +
		strings.Repeat(redirected, 3) +
		"POST /s?q=%C3%A9%20b HTTP/1.1\n" +
		"POST /s?q=%C3%A9%20b HTTP/1.1\n" +
		"PUT /s?q=%C3%A9%20b HTTP/1.1\n" +
		"GET /s?q=%C3%A9%20b HTTP/1.1\n" +
		"GET /s?q=%C3%A9%09&w=%C3%A9+b HTTP/1.1\n" +
		strings.Repeat("GET /s?q=%C3%A9%20b HTTP/1.1\n", 5) +
		strings.Repeat("GET /c?q=%C3%A9%20b HTTP/1.1\n", 5) +
		"GET http://target.invalid/p?q=%C3%A9%20b HTTP/1.1\n" +
		"GET /s?q=%C3%A9%20b HTTP/1.1\n" +
		"IOError\n" +
		"GET /ws?q=%C3%A9%20b HTTP/1.1\n"
	if ev != want || vm != want {
		t.Fatalf("request lines:\nevaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}

func TestParityURLQueryEncoding(t *testing.T) {
	ev, vm := parityOutputsStdlib(t, `import io;
import url;
let u = url.URL("http://a.com/x?q=é <\"b\">&p=%C3%A9+%zz#f");
io.println(u.toString());
io.println(url.URL("http://a.com/x?q=é b").query()["q"]);
io.println(url.parse("http://a.com/x?q=é b")["query"]["q"]);
io.println(url.URL("http://a.com/x").resolve("y?q=é b").toString());
io.println(url.URL("http://a.com/x").withQuery("?q=é\tb").toString());
io.println(url.joinPath("http://a.com/x?q=é b", "y"));
io.println(url.URL("http://a.com/x?z=100%&b=é&a=1").normalize().toString());
`)
	want := "http://a.com/x?q=%C3%A9%20%3C%22b%22%3E&p=%C3%A9+%zz#f\n" +
		"\u00e9 b\n\u00e9 b\n" +
		"http://a.com/y?q=%C3%A9%20b\n" +
		"http://a.com/x?q=%C3%A9%09b\n" +
		"http://a.com/x/y?q=%C3%A9%20b\n" +
		"http://a.com/x?a=1&b=%C3%A9&z=100%\n"
	if ev != want || vm != want {
		t.Fatalf("url queries:\nevaluator:\n%s\nvm:\n%s\nwant:\n%s", ev, vm, want)
	}
}
