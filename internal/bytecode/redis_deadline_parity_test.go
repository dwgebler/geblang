package bytecode_test

import (
	"bufio"
	"fmt"
	"net"
	"strconv"
	"strings"
	"testing"
)

// fakeRedis answers PING and the pub/sub verbs, pushing one message per new subscription in the same write as its confirmation.
func fakeRedis(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveFakeRedis(conn)
		}
	}()
	return ln.Addr().String()
}

func bulk(s string) string { return "$" + strconv.Itoa(len(s)) + "\r\n" + s + "\r\n" }

func serveFakeRedis(conn net.Conn) {
	defer conn.Close()
	r := bufio.NewReader(conn)
	channels := []string{}
	patterns := []string{}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(strings.TrimSpace(line[1:]))
		args := make([]string, 0, n)
		for i := 0; i < n; i++ {
			if _, err := r.ReadString('\n'); err != nil {
				return
			}
			v, err := r.ReadString('\n')
			if err != nil {
				return
			}
			args = append(args, strings.TrimSuffix(v, "\r\n"))
		}
		var out strings.Builder
		count := func() int { return len(channels) + len(patterns) }
		switch strings.ToUpper(args[0]) {
		case "PING":
			out.WriteString("+PONG\r\n")
		case "SUBSCRIBE":
			for _, ch := range args[1:] {
				channels = append(channels, ch)
				fmt.Fprintf(&out, "*3\r\n%s%s:%d\r\n", bulk("subscribe"), bulk(ch), count())
			}
			for _, ch := range args[1:] {
				fmt.Fprintf(&out, "*3\r\n%s%s%s", bulk("message"), bulk(ch), bulk("hello "+ch))
			}
		case "PSUBSCRIBE":
			for _, p := range args[1:] {
				patterns = append(patterns, p)
				fmt.Fprintf(&out, "*3\r\n%s%s:%d\r\n", bulk("psubscribe"), bulk(p), count())
				fmt.Fprintf(&out, "*4\r\n%s%s%s%s", bulk("pmessage"), bulk(p), bulk("news.uk"), bulk("hi"))
			}
		case "UNSUBSCRIBE":
			for len(channels) > 0 {
				ch := channels[0]
				channels = channels[1:]
				if ch == "late" {
					fmt.Fprintf(&out, "*3\r\n%s%s%s", bulk("message"), bulk(ch), bulk("sent before the reply"))
				}
				fmt.Fprintf(&out, "*3\r\n%s%s:%d\r\n", bulk("unsubscribe"), bulk(ch), count())
			}
		case "PUNSUBSCRIBE":
			for len(patterns) > 0 {
				p := patterns[0]
				patterns = patterns[1:]
				fmt.Fprintf(&out, "*3\r\n%s%s:%d\r\n", bulk("punsubscribe"), bulk(p), count())
			}
		default:
			out.WriteString("-ERR unknown command\r\n")
		}
		if _, err := conn.Write([]byte(out.String())); err != nil {
			return
		}
	}
}

func TestParityRedisPerCommandDeadline(t *testing.T) {
	addr := fakeRedis(t)
	src := `import io;
import time;
import redis;
let c = redis.connect("` + addr + `", {"timeoutMs": 150});
io.println(c.ping());
time.sleep(400);
io.println(c.ping());
c.close();
`
	ev, vm := parityOutputsStdlib(t, src)
	if ev != vm {
		t.Fatalf("output mismatch:\n  evaluator: %q\n  vm:        %q", ev, vm)
	}
	if ev != "true\ntrue\n" {
		t.Fatalf("got %q", ev)
	}
}
