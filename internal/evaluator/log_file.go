package evaluator

import (
	"os"
	"path/filepath"
	"sync"
)

type logFile struct {
	mu     sync.Mutex
	path   string
	file   *os.File
	closed bool
}

func openLogFile(path string) (*logFile, error) {
	// The program may change directory before the file is reopened.
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	l := &logFile{path: path}
	return l, l.open()
}

func (l *logFile) open() error {
	file, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o666)
	if err != nil {
		return err
	}
	l.file = file
	return nil
}

func (l *logFile) Write(data []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return 0, os.ErrClosed
	}
	if l.file == nil {
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	return l.file.Write(data)
}

func (l *logFile) rest() {
	l.mu.Lock()
	defer l.mu.Unlock()
	_ = l.release()
}

func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	return l.release()
}

func (l *logFile) release() error {
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
