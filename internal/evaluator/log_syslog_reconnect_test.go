package evaluator

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestSyslogSink_CollectorDownAfterRest_DropsThenRecovers(t *testing.T) {
	// Arrange
	collector, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := collector.Addr().String()
	sink := &syslogSink{framing: framingOctet, dial: func(timeout time.Duration) (net.Conn, syslogFraming, error) {
		conn, err := net.DialTimeout("tcp", address, timeout)
		return conn, framingOctet, err
	}}
	defer sink.Close()
	sink.rest()
	_ = collector.Close()

	// Act
	downErr := sink.WriteLevel("info", "while down")
	collector, err = net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer collector.Close()
	pausedErr := sink.WriteLevel("info", "while paused")
	connectedDuringPause := sink.conn != nil
	sink.retryAt = time.Now()
	backErr := sink.WriteLevel("info", "back again")
	_ = sink.Close()

	// Assert
	if downErr != nil || pausedErr != nil || backErr != nil {
		t.Fatalf("errors: %v, %v, %v", downErr, pausedErr, backErr)
	}
	if connectedDuringPause {
		t.Fatal("redialled at once after a failed dial")
	}
	conn, err := collector.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	received, err := io.ReadAll(conn)
	if err != nil || !strings.Contains(string(received), "back again") || strings.Contains(string(received), "while") {
		t.Fatalf("received %q, %v", received, err)
	}
}
