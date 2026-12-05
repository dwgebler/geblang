package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestIDEServers_TCPBindingAndProtocol(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, server := range []string{"lsp", "dap"} {
		for _, tc := range []struct {
			name string
			args []string
			host string
		}{
			{"default", []string{"--tcp"}, "127.0.0.1"},
			{"port_implies_tcp", []string{"--port", "0"}, "127.0.0.1"},
			{"host_implies_tcp", []string{"--host", "127.0.0.1"}, "127.0.0.1"},
			{"ipv6", []string{"--host", "::1"}, "::1"},
		} {
			t.Run(server+"/"+tc.name, func(t *testing.T) {
				if tc.host == "::1" {
					probe, err := net.Listen("tcp6", "[::1]:0")
					if err != nil {
						t.Skipf("IPv6 loopback unavailable: %v", err)
					}
					_ = probe.Close()
				}
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				cmd := exec.CommandContext(ctx, bin, append([]string{server}, tc.args...)...)
				var stderr bytes.Buffer
				cmd.Stderr = &stderr
				stdout, err := cmd.StdoutPipe()
				if err != nil {
					t.Fatal(err)
				}
				if err := cmd.Start(); err != nil {
					t.Fatal(err)
				}
				defer func() {
					cancel()
					if cmd.ProcessState == nil {
						_ = cmd.Wait()
					}
				}()

				address, err := bufio.NewReader(stdout).ReadString('\n')
				if err != nil {
					cancel()
					_ = cmd.Wait()
					t.Fatalf("read address: %v\n%s", err, stderr.String())
				}
				address = strings.TrimSpace(address)
				host, port, err := net.SplitHostPort(address)
				if err != nil || host != tc.host || port == "0" {
					t.Fatalf("address %q, want %s and assigned port: %v", address, tc.host, err)
				}
				conn, err := net.DialTimeout("tcp", address, 5*time.Second)
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = conn.Close() }()
				if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
					t.Fatal(err)
				}
				request := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
				if server == "dap" {
					request = `{"seq":1,"type":"request","command":"initialize","arguments":{}}`
				}
				if _, err := fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(request), request); err != nil {
					t.Fatal(err)
				}
				reader := bufio.NewReader(conn)
				length := 0
				for {
					line, err := reader.ReadString('\n')
					if err != nil {
						t.Fatal(err)
					}
					if line == "\r\n" {
						break
					}
					if value, ok := strings.CutPrefix(line, "Content-Length:"); ok {
						length, err = strconv.Atoi(strings.TrimSpace(value))
						if err != nil {
							t.Fatal(err)
						}
					}
				}
				body := make([]byte, length)
				if _, err := io.ReadFull(reader, body); err != nil {
					t.Fatal(err)
				}
				var response map[string]any
				if err := json.Unmarshal(body, &response); err != nil {
					t.Fatal(err)
				}
				if server == "lsp" && (response["id"] != float64(1) || response["result"] == nil) {
					t.Fatalf("initialize response: %s", body)
				}
				if server == "dap" && (response["command"] != "initialize" || response["success"] != true) {
					t.Fatalf("initialize response: %s", body)
				}
				_ = conn.Close()
				if err := cmd.Wait(); err != nil {
					t.Fatalf("server exit: %v\n%s", err, stderr.String())
				}
			})
		}
	}

	for _, server := range []string{"lsp", "dap"} {
		t.Run(server+"/stdio_default", func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin, server)
			request := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
			capability := "capabilities"
			if server == "dap" {
				request = `{"seq":1,"type":"request","command":"initialize","arguments":{}}`
				capability = "supportsConfigurationDoneRequest"
			}
			cmd.Stdin = strings.NewReader(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(request), request))

			output, err := cmd.CombinedOutput()

			if err != nil || !bytes.HasPrefix(output, []byte("Content-Length:")) || !bytes.Contains(output, []byte(capability)) {
				t.Fatalf("stdio initialize: %v\n%s", err, output)
			}
		})
		for _, args := range [][]string{{"--host"}, {"--host", ""}, {"--host", "--tcp"}, {"--port", "65536"}, {"--host", "127.0.0.1:123"}} {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			output, err := exec.CommandContext(ctx, bin, append([]string{server}, args...)...).CombinedOutput()
			cancel()
			if err == nil || !strings.Contains(string(output), server+":") {
				t.Fatalf("%s %v: expected diagnostic, got %v, %s", server, args, err, output)
			}
		}
		for _, host := range []string{"0.0.0.0", "::", "[::]", "0:0:0:0:0:0:0:0", " "} {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			cmd := exec.CommandContext(ctx, bin, server, "--host", host)
			var stdout, stderr bytes.Buffer
			cmd.Stdout, cmd.Stderr = &stdout, &stderr
			err := cmd.Run()
			cancel()
			exit, ok := err.(*exec.ExitError)
			if !ok || exit.ExitCode() != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), server+": ") || !strings.Contains(stderr.String(), "concrete interface address") {
				t.Fatalf("%s --host %q: want wildcard rejection, got %v, stdout %q, stderr %q", server, host, err, stdout.String(), stderr.String())
			}
		}
		for _, flag := range []string{"--help", "-h"} {
			output, err := exec.Command(bin, server, flag).CombinedOutput()
			var want bytes.Buffer
			printHelp(&want, server)
			if err != nil || string(output) != want.String() {
				t.Fatalf("%s %s: %v\n%s", server, flag, err, output)
			}
		}
	}
}

func TestCommandHelp_ListsMissingOptions(t *testing.T) {
	for topic, options := range map[string][]string{
		"lsp": {"--tcp", "--port", "--host", "127.0.0.1"},
		"dap": {"--tcp", "--port", "--host", "127.0.0.1"},
		"fmt": {"--clean", "--strip-comments", "--stdin"},
		"run": {"--vm is an alias of --vm-strict"},
	} {
		var output bytes.Buffer
		printHelp(&output, topic)
		for _, option := range options {
			if !strings.Contains(output.String(), option) {
				t.Errorf("%s help missing %s", topic, option)
			}
		}
	}
}
