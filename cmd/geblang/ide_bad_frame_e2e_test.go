package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestIDEServers_BadFrameReportsOnStderrAndExitsOne(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, server := range []string{"lsp", "dap"} {
		for _, tc := range []struct {
			name, input, stderr string
			code                int
		}{
			{"disallowed_header", "Content-Length: 2\r\nOrigin: https://evil.example\r\n\r\n{}", server + ": unexpected header line \"Origin: https://evil.example\"\n", 1},
			{"http_request_line", "POST / HTTP/1.1\r\nContent-Length: 2\r\n\r\n{}", server + ": unexpected header line \"POST / HTTP/1.1\"\n", 1},
			{"short_body", "Content-Length: 50\r\n\r\n{}", server + ": unexpected EOF\n", 1},
			{"invalid_json", "Content-Length: 2\r\n\r\n{x", server + ": invalid character 'x' looking for beginning of object key string\n", 1},
			{"empty_input", "", "", 0},
			{"after_initialize", initializeFrame(server) + "Content-Length: 2\r\nOrigin: https://evil.example\r\n\r\n{}", server + ": unexpected header line \"Origin: https://evil.example\"\n", 1},
		} {
			t.Run(server+"/"+tc.name, func(t *testing.T) {
				// Arrange
				ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, bin, server)
				cmd.Stdin = strings.NewReader(tc.input)
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr

				// Act
				err := cmd.Run()

				// Assert
				code := 0
				if exit, ok := err.(*exec.ExitError); ok {
					code = exit.ExitCode()
				} else if err != nil {
					t.Fatal(err)
				}
				replied := tc.name == "after_initialize"
				if code != tc.code || stderr.String() != tc.stderr || (stdout.Len() != 0) != replied {
					t.Fatalf("exit %d, stderr %q, stdout %q; want exit %d, stderr %q", code, stderr.String(), stdout.String(), tc.code, tc.stderr)
				}
			})
		}
	}
}

func initializeFrame(server string) string {
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	if server == "dap" {
		body = `{"seq":1,"type":"request","command":"initialize","arguments":{}}`
	}
	return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

func TestDAP_ClientResetAfterInitializeExitsZero(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "dap", "--tcp")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", strings.TrimSpace(address), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, initializeFrame("dap")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	// Act
	_ = conn.(*net.TCPConn).SetLinger(0)
	_ = conn.Close()
	err = cmd.Wait()

	// Assert
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("server exit: %v, stderr %q", err, stderr.String())
	}
}

func TestLSP_ClientResetAfterInitializeExitsZero(t *testing.T) {
	// Arrange
	bin := buildGeblangBinary(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "lsp", "--tcp")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	address, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", strings.TrimSpace(address), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(conn, initializeFrame("lsp")); err != nil {
		t.Fatal(err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := bufio.NewReader(conn).ReadString('\n'); err != nil {
		t.Fatal(err)
	}

	// Act
	_ = conn.(*net.TCPConn).SetLinger(0)
	_ = conn.Close()
	err = cmd.Wait()

	// Assert
	if err != nil || stderr.Len() != 0 {
		t.Fatalf("server exit: %v, stderr %q", err, stderr.String())
	}
}
