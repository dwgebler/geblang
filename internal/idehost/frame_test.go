package idehost

import (
	"bufio"
	"strings"
	"testing"
)

func TestReadFrameLength_AcceptsBaseProtocolHeaders(t *testing.T) {
	cases := map[string]int{
		"Content-Length: 12\r\n\r\n": 12,
		"content-length: 3\r\nContent-Type: application/vscode-jsonrpc; charset=utf-8\r\n\r\n": 3,
	}
	for header, want := range cases {
		got, err := ReadFrameLength(bufio.NewReader(strings.NewReader(header)))

		if err != nil || got != want {
			t.Errorf("ReadFrameLength(%q) = %d, %v; want %d", header, got, err, want)
		}
	}
}

func TestReadFrameLength_RefusesOtherProtocolsAndOversizedBodies(t *testing.T) {
	cases := map[string]string{
		"POST / HTTP/1.1\r\nHost: 127.0.0.1\r\nContent-Length: 2\r\n\r\n": "unexpected header line",
		"Content-Length: 2\r\nOrigin: https://evil.example\r\n\r\n":       "unexpected header line",
		"Content-Length: 99999999999\r\n\r\n":                             "exceeds",
		"Content-Length: -1\r\n\r\n":                                      "invalid Content-Length",
		"Content-Type: x\r\n\r\n":                                         "missing Content-Length",
	}
	for header, want := range cases {
		_, err := ReadFrameLength(bufio.NewReader(strings.NewReader(header)))

		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ReadFrameLength(%q) = %v, want error containing %q", header, err, want)
		}
	}
}

func TestReadFrameLength_RefusesAHeaderLineWithoutAnEnd(t *testing.T) {
	endless := bufio.NewReaderSize(strings.NewReader("Content-Length: "+strings.Repeat("9", 1<<20)), 64<<10)

	_, err := ReadFrameLength(endless)

	if err == nil || !strings.Contains(err.Error(), "header line longer than") {
		t.Fatalf("got %v, want the header line limit", err)
	}
}
