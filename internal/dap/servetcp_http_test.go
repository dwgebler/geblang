package dap

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestServeTCP_BrowserPostIsNotReadAsADebugRequest(t *testing.T) {
	addrOut, addrIn := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- ServeTCP(addrIn, "127.0.0.1", 0) }()
	addr, err := bufio.NewReader(addrOut).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	go func() { _, _ = io.Copy(io.Discard, addrOut) }()
	conn, err := net.Dial("tcp", strings.TrimSpace(addr))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	body := `{"seq":1,"type":"request","command":"launch","arguments":{"program":"/tmp/x.gb"}}`

	fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: %s\r\nOrigin: https://evil.example\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s", strings.TrimSpace(addr), len(body), body)
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	reply, _ := io.ReadAll(conn)

	if strings.Contains(string(reply), `"success":true`) {
		t.Fatalf("browser POST was answered as a DAP request: %s", reply)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("server kept the session open after a non-DAP request")
	}
}
