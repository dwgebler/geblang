package evaluator

import (
	"bufio"
	"net"
	"net/smtp"
	"strings"
	"sync"
	"testing"
)

// fakePlainSMTP answers without advertising STARTTLS and records every command it receives.
func fakePlainSMTP(conn net.Conn, commands *[]string, mu *sync.Mutex) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	_, _ = conn.Write([]byte("220 fake ESMTP\r\n"))
	inData := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		if inData {
			if line == "." {
				inData = false
				_, _ = conn.Write([]byte("250 queued\r\n"))
			}
			continue
		}
		verb, _, _ := strings.Cut(strings.ToUpper(line), " ")
		mu.Lock()
		*commands = append(*commands, verb)
		mu.Unlock()
		switch verb {
		case "EHLO":
			_, _ = conn.Write([]byte("250-fake\r\n250 AUTH PLAIN\r\n"))
		case "DATA":
			inData = true
			_, _ = conn.Write([]byte("354 go ahead\r\n"))
		case "QUIT":
			_, _ = conn.Write([]byte("221 bye\r\n"))
			return
		default:
			_, _ = conn.Write([]byte("250 ok\r\n"))
		}
	}
}

func sendOverPipe(t *testing.T, config smtpConfig) ([]string, error) {
	t.Helper()
	clientConn, serverConn := net.Pipe()
	var commands []string
	var mu sync.Mutex
	done := make(chan struct{})
	go func() { fakePlainSMTP(serverConn, &commands, &mu); close(done) }()
	client, err := smtp.NewClient(clientConn, config.host)
	if err != nil {
		t.Fatal(err)
	}
	sendErr := sendSMTPWithClient(client, config, "a@example.com", []string{"b@example.com"}, []byte("Subject: x\r\n\r\nbody\r\n"))
	_ = clientConn.Close()
	<-done
	mu.Lock()
	defer mu.Unlock()
	return commands, sendErr
}

func TestSMTPRequireTLSRefusesPlaintextToRemoteHost(t *testing.T) {
	for _, startTLS := range []bool{true, false} {
		commands, err := sendOverPipe(t, smtpConfig{host: "mail.example.com", startTLS: startTLS, requireTLS: true, username: "u", password: "p"})
		if err == nil || !strings.Contains(err.Error(), "set requireTLS: false") {
			t.Fatalf("startTLS=%v: want requireTLS refusal, got %v", startTLS, err)
		}
		for _, command := range commands {
			if command == "AUTH" || command == "MAIL" {
				t.Fatalf("startTLS=%v: %s was sent before refusing: %v", startTLS, command, commands)
			}
		}
	}
}

func TestSMTPRequireTLSAllowsOptOutAndLoopback(t *testing.T) {
	if _, err := sendOverPipe(t, smtpConfig{host: "mail.example.com", startTLS: true, requireTLS: false}); err != nil {
		t.Fatalf("requireTLS false: %v", err)
	}
	for _, host := range []string{"localhost", "127.0.0.1", "::1", "127.0.0.2"} {
		if _, err := sendOverPipe(t, smtpConfig{host: host, startTLS: true, requireTLS: true}); err != nil {
			t.Fatalf("%s: loopback must be exempt, got %v", host, err)
		}
	}
}
