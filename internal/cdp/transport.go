package cdp

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"geblang/internal/sigexit"
)

// transport carries DevTools messages to and from one Chrome.
type transport interface {
	read() ([]byte, error)
	write(msg []byte) error
	close()
}

// usePipe is false on Windows, where Go cannot hand a child process extra files.
var usePipe = runtime.GOOS != "windows"

// link prepares cmd for a DevTools connection; connect opens it once cmd has started, and release frees what cmd was given.
type link struct {
	args    []string
	connect func(timeout time.Duration) (transport, error)
	release func()
}

func newLink(cmd *exec.Cmd) (*link, error) {
	if usePipe {
		return newPipeLink(cmd)
	}
	return newPortLink(cmd)
}

type pipeTransport struct {
	in  *os.File
	out *os.File
	r   *bufio.Reader
}

// newPipeLink connects through file descriptors 3 and 4; Chrome ends by itself when this process, the only holder of the other ends, does.
func newPipeLink(cmd *exec.Cmd) (*link, error) {
	chromeIn, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out, chromeOut, err := os.Pipe()
	if err != nil {
		chromeIn.Close()
		in.Close()
		return nil, err
	}
	cmd.ExtraFiles = []*os.File{chromeIn, chromeOut}
	t := &pipeTransport{in: in, out: out, r: bufio.NewReaderSize(out, 64*1024)}
	return &link{
		args:    []string{"--remote-debugging-pipe"},
		connect: func(time.Duration) (transport, error) { return t, nil },
		release: func() {
			chromeIn.Close()
			chromeOut.Close()
			if cmd.Process == nil {
				t.close()
			}
		},
	}, nil
}

func (t *pipeTransport) read() ([]byte, error) {
	msg, err := t.r.ReadBytes(0)
	return bytes.TrimSuffix(msg, []byte{0}), err
}

func (t *pipeTransport) write(msg []byte) error {
	_, err := t.in.Write(append(msg, 0))
	return err
}

func (t *pipeTransport) close() {
	t.in.Close()
	t.out.Close()
}

type portTransport struct{ conn *websocket.Conn }

func newPortLink(cmd *exec.Cmd) (*link, error) {
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	return &link{
		args: []string{"--remote-debugging-port=0"},
		connect: func(timeout time.Duration) (transport, error) {
			wsURL, err := readWSURL(stderr, timeout)
			if err != nil {
				return nil, err
			}
			conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
			if err != nil {
				return nil, err
			}
			return portTransport{conn}, nil
		},
		release: func() {},
	}, nil
}

func (t portTransport) read() ([]byte, error) {
	_, msg, err := t.conn.ReadMessage()
	return msg, err
}

func (t portTransport) write(msg []byte) error {
	return t.conn.WriteMessage(websocket.TextMessage, msg)
}

func (t portTransport) close() { t.conn.Close() }

var errExitedEarly = errors.New("Chrome exited before it was ready")

var wsURLRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`ws://\S+`) })

// readWSURL scans Chrome's stderr for the devtools URL, then keeps draining it so the pipe never blocks Chrome.
func readWSURL(stderr io.Reader, timeout time.Duration) (string, error) {
	found := make(chan string, 1)
	failed := make(chan error, 1)
	go func() {
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		sent := false
		for sc.Scan() {
			if !sent && strings.Contains(sc.Text(), "DevTools listening on") {
				if m := wsURLRe().FindString(sc.Text()); m != "" {
					found <- m
					sent = true
				}
			}
		}
		if !sent {
			failed <- errExitedEarly
		}
	}()
	select {
	case u := <-found:
		return u, nil
	case err := <-failed:
		sigexit.Settle()
		return "", err
	case <-time.After(timeout):
		return "", fmt.Errorf("timed out after %v", timeout)
	}
}
