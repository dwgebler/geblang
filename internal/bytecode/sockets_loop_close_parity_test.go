package bytecode_test

import (
	"fmt"
	"io"
	"net"
	"testing"
	"time"
)

// closeCountingServer serves each connection. Connecting to waiter and writing a number waits until that many more clients have closed theirs, then answers "closed".
func closeCountingServer(t *testing.T, serve func(net.Conn)) (addr, waiter string) {
	t.Helper()
	closed := make(chan struct{}, 100)
	addr = acceptEach(t, func(conn net.Conn) {
		serve(conn)
		closed <- struct{}{}
	})
	waiter = acceptEach(t, func(conn net.Conn) {
		defer conn.Close()
		var want int
		if _, err := fmt.Fscan(conn, &want); err != nil {
			return
		}
		deadline := time.After(20 * time.Second)
		for n := 0; n < want; n++ {
			select {
			case <-closed:
			case <-deadline:
				fmt.Fprintf(conn, "only %d closed\n", n)
				return
			}
		}
		fmt.Fprintln(conn, "closed")
	})
	return addr, waiter
}

func acceptEach(t *testing.T, serve func(net.Conn)) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return listener.Addr().String()
}

// connectionSetup declares waitClosed, which waits for that many of the server's clients to close.
func connectionSetup(addr, waiter string) string {
	return `import io;
import sockets;

const A = "` + addr + `";
let at = A.split(":");
int port = at[1] as int;
func waitClosed(int n): void {
    let w = sockets.dial(at[0], "` + waiter + `".split(":")[1] as int);
    w.writeln(n as string);
    io.println(w.readLine());
    w.close();
}
`
}

// sendsTwoLines stays silent after them, so reading a third would wait until the client closes.
func sendsTwoLines(conn net.Conn) {
	defer conn.Close()
	_, _ = io.WriteString(conn, "one\ntwo\n")
	_, _ = io.Copy(io.Discard, conn)
}

func TestParityLoopClosesTheSocketItDials(t *testing.T) {
	// Arrange
	addr, waiter := closeCountingServer(t, sendsTwoLines)
	source := connectionSetup(addr, waiter) + `
import sockets as s;
from sockets import dial;

func first(): string { for (l in sockets.dial(at[0], port)) { return l as string; } return ""; }

for (l in sockets.dial(at[0], port)) { io.println(l); break; }
for (l in s.dial(at[0], port).lines()) { io.println(l); break; }
for (l in dial(at[0], port, {"timeoutMs": 5000})) { io.println(l); break; }
io.println(first());
try { for (l in sockets.dial(at[0], port)) { throw ValueError("body"); } } catch (ValueError e) { io.println(e.message); }
waitClosed(5);
let kept = sockets.dial(at[0], port);
for (l in kept) { break; }
io.println("${kept.readLine()} ${kept.isClosed()}");
kept.close();
waitClosed(1);
`
	want := "one\none\none\none\nbody\nclosed\ntwo false\nclosed\n"

	// Act
	ev, vm := parityOutputsStdlib(t, source)

	// Assert
	if ev != want || vm != want {
		t.Fatalf("evaluator %q\nvm        %q\nwant      %q", ev, vm, want)
	}
}
