package native

import (
	"fmt"
	"sync"

	"geblang/internal/runtime"
)

type cancellableLock struct {
	mu             sync.Mutex
	changed        chan struct{}
	readers        int
	writer         bool
	waitingWriters int
}

func newCancellableLock() *cancellableLock {
	return &cancellableLock{changed: make(chan struct{})}
}

func taskCancellation() <-chan struct{} {
	if task := runtime.CurrentTask(); task != nil {
		return task.CancelChan()
	}
	return nil
}

func (m *cancellableLock) notify() {
	close(m.changed)
	m.changed = make(chan struct{})
}

func (m *cancellableLock) lock(read bool) error {
	if runtime.CancelledRunning() == 0 && m.tryLock(read) {
		return nil
	}
	cancel := taskCancellation()
	m.mu.Lock()
	if !read {
		m.waitingWriters++
	}
	for {
		select {
		case <-cancel:
			if !read {
				m.waitingWriters--
				m.notify()
			}
			m.mu.Unlock()
			return runtime.ErrTaskCancelled
		default:
		}
		if !m.writer && (read && m.waitingWriters == 0 || !read && m.readers == 0) {
			if read {
				m.readers++
			} else {
				m.waitingWriters--
				m.writer = true
			}
			m.mu.Unlock()
			return nil
		}
		changed := m.changed
		m.mu.Unlock()
		select {
		case <-changed:
		case <-cancel:
		}
		m.mu.Lock()
	}
}

func (m *cancellableLock) tryLock(read bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.writer || read && m.waitingWriters > 0 || !read && m.readers > 0 {
		return false
	}
	if read {
		m.readers++
	} else {
		m.writer = true
	}
	return true
}

func (m *cancellableLock) unlock(read bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if read {
		if m.readers == 0 {
			return fmt.Errorf("unlock of unlocked read mutex")
		}
		m.readers--
	} else {
		if !m.writer {
			return fmt.Errorf("unlock of unlocked mutex")
		}
		m.writer = false
	}
	m.notify()
	return nil
}

type cancellableWaitGroup struct {
	mu    sync.Mutex
	count int64
	done  chan struct{}
}

func newCancellableWaitGroup() *cancellableWaitGroup {
	done := make(chan struct{})
	close(done)
	return &cancellableWaitGroup{done: done}
}

func (w *cancellableWaitGroup) add(delta int64) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.count + delta
	if next < 0 || delta > 0 && next < w.count {
		return fmt.Errorf("invalid wait group counter")
	}
	if w.count == 0 && next > 0 {
		w.done = make(chan struct{})
	}
	if w.count > 0 && next == 0 {
		close(w.done)
	}
	w.count = next
	return nil
}

func (w *cancellableWaitGroup) isDone() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.count == 0
}

func (w *cancellableWaitGroup) wait() error {
	if runtime.CancelledRunning() == 0 && w.isDone() {
		return nil
	}
	cancel := taskCancellation()
	select {
	case <-cancel:
		return runtime.ErrTaskCancelled
	default:
	}
	w.mu.Lock()
	done := w.done
	w.mu.Unlock()
	select {
	case <-cancel:
		return runtime.ErrTaskCancelled
	case <-done:
		select {
		case <-cancel:
			return runtime.ErrTaskCancelled
		default:
			return nil
		}
	}
}
