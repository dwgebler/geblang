package native

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"

	"geblang/internal/runtime"
)

// ChannelHandle is a channel whose operations commit under its lock, so a cancelled task never takes or hands off a value.
type ChannelHandle struct {
	mu        sync.Mutex
	buf       []runtime.Value
	cap       int
	closed    atomic.Bool
	senders   []*chanWaiter
	receivers []*chanWaiter
}

type chanWaiter struct {
	wait  *selectWait
	index int
	value runtime.Value
	// plain is a send statement, which stays deliverable after a close like a value sent before it.
	plain bool
}

// selectWait is one blocked operation or select; the first commit or cancellation to take it wins.
type selectWait struct {
	id   uint64
	mu   sync.Mutex
	done bool
	// task is known once resolved; until then epoch is the cancellation count when the wait last knew its task was not cancelled.
	resolved bool
	task     *runtime.Task
	epoch    uint64
	chosen   int
	value    runtime.Value
	err      error
	// ready is made only once the wait blocks, and closed when it finishes.
	ready chan struct{}
}

type chanCase struct {
	h     *ChannelHandle
	send  bool
	plain bool
	value runtime.Value
}

var (
	channelNextID   atomic.Int64
	selectWaitNext  atomic.Uint64
	errSendClosed   = errors.New("send on closed channel")
	errWaitTaken    = errors.New("select already completed")
	errWaitCanceled = errors.New("select cancelled")
)

// newSelectWait looks up the calling task only while some cancelled task is running, since the lookup is costly.
func newSelectWait(cancellable bool) *selectWait {
	w := &selectWait{id: selectWaitNext.Add(1), resolved: !cancellable}
	w.epoch, _ = runtime.CancelEpoch()
	if cancellable && runtime.CancelledRunning() > 0 {
		w.resolve()
	}
	return w
}

func (w *selectWait) resolve() {
	w.task, w.resolved = runtime.CurrentTask(), true
}

// blockedLocked reports why the calling goroutine's own wait w can no longer commit; nil when it can. Callers hold w.mu.
func (w *selectWait) blockedLocked() error {
	if w.done {
		return errWaitTaken
	}
	if !w.resolved {
		if epoch, _ := runtime.CancelEpoch(); epoch == w.epoch {
			return nil
		}
		w.resolve()
	}
	if w.task != nil && w.task.Cancelled() {
		return errWaitCanceled
	}
	return nil
}

// unavailableLocked is blockedLocked for another goroutine's wait, which cannot look up its task; a cancellation since it last checked makes it unavailable until it rechecks.
func (w *selectWait) unavailableLocked() bool {
	if w.done {
		return true
	}
	if !w.resolved {
		epoch, _ := runtime.CancelEpoch()
		return epoch != w.epoch
	}
	return w.task != nil && w.task.Cancelled()
}

func (w *selectWait) finishLocked(chosen int, value runtime.Value, err error) {
	w.done, w.chosen, w.value, w.err = true, chosen, value, err
	if w.ready != nil {
		close(w.ready)
	}
}

func (w *selectWait) claim(chosen int, value runtime.Value, err error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if blocked := w.blockedLocked(); blocked != nil {
		return blocked
	}
	w.finishLocked(chosen, value, err)
	return nil
}

// claimOther completes another goroutine's wait; false when it is unavailable.
func (w *selectWait) claimOther(chosen int, value runtime.Value, err error) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.unavailableLocked() {
		return false
	}
	w.finishLocked(chosen, value, err)
	return true
}

// pair commits self and other together; otherBlocked is true when only other could not commit.
func pair(self, other *selectWait, commit func()) (selfErr error, otherBlocked bool) {
	first, second := self, other
	if other.id < self.id {
		first, second = other, self
	}
	first.mu.Lock()
	second.mu.Lock()
	defer first.mu.Unlock()
	defer second.mu.Unlock()
	if err := self.blockedLocked(); err != nil {
		return err, false
	}
	if other.unavailableLocked() {
		return nil, true
	}
	commit()
	return nil, false
}

func removeWaiter(list []*chanWaiter, i int) []*chanWaiter {
	return append(list[:i], list[i+1:]...)
}

// tryLocked attempts case index of w without blocking; h.mu is held.
func (h *ChannelHandle) tryLocked(c chanCase, w *selectWait, index int) (bool, error) {
	if c.send {
		return h.trySendLocked(c, w, index)
	}
	return h.tryRecvLocked(w, index)
}

func (h *ChannelHandle) trySendLocked(c chanCase, w *selectWait, index int) (bool, error) {
	if h.closed.Load() {
		return false, errSendClosed
	}
	for i := 0; i < len(h.receivers); i++ {
		r := h.receivers[i]
		if r.wait == w {
			continue
		}
		selfErr, otherBlocked := pair(w, r.wait, func() {
			r.wait.finishLocked(r.index, c.value, nil)
			w.finishLocked(index, runtime.Null{}, nil)
		})
		if selfErr != nil {
			return false, selfErr
		}
		if otherBlocked {
			continue
		}
		h.receivers = removeWaiter(h.receivers, i)
		return true, nil
	}
	if len(h.buf) < h.cap {
		if err := w.claim(index, runtime.Null{}, nil); err != nil {
			return false, err
		}
		h.buf = append(h.buf, c.value)
		return true, nil
	}
	return false, nil
}

func (h *ChannelHandle) tryRecvLocked(w *selectWait, index int) (bool, error) {
	if len(h.buf) > 0 {
		if err := w.claim(index, h.buf[0], nil); err != nil {
			return false, err
		}
		h.buf[0] = nil
		h.buf = h.buf[1:]
		for i := 0; i < len(h.senders); i++ {
			s := h.senders[i]
			if s.wait.claimOther(s.index, runtime.Null{}, nil) {
				h.buf = append(h.buf, s.value)
				h.senders = removeWaiter(h.senders, i)
				break
			}
		}
		return true, nil
	}
	for i := 0; i < len(h.senders); i++ {
		s := h.senders[i]
		if s.wait == w {
			continue
		}
		selfErr, otherBlocked := pair(w, s.wait, func() {
			s.wait.finishLocked(s.index, runtime.Null{}, nil)
			w.finishLocked(index, s.value, nil)
		})
		if selfErr != nil {
			return false, selfErr
		}
		if otherBlocked {
			continue
		}
		h.senders = removeWaiter(h.senders, i)
		return true, nil
	}
	if h.closed.Load() {
		if err := w.claim(index, runtime.Null{}, nil); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (h *ChannelHandle) close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed.CompareAndSwap(false, true) {
		return fmt.Errorf("close on already-closed channel")
	}
	for _, r := range h.receivers {
		r.wait.claimOther(r.index, runtime.Null{}, nil)
	}
	h.receivers = nil
	kept := h.senders[:0]
	for _, s := range h.senders {
		if s.plain {
			kept = append(kept, s)
			continue
		}
		s.wait.claimOther(s.index, nil, errSendClosed)
	}
	h.senders = kept
	return nil
}

func (h *ChannelHandle) deregister(w *selectWait) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.senders = dropWait(h.senders, w)
	h.receivers = dropWait(h.receivers, w)
}

func dropWait(list []*chanWaiter, w *selectWait) []*chanWaiter {
	kept := list[:0]
	for _, entry := range list {
		if entry.wait != w {
			kept = append(kept, entry)
		}
	}
	for i := len(kept); i < len(list); i++ {
		list[i] = nil
	}
	return kept
}

// runSelect performs the first ready case, blocking unless hasDefault; when cancellable it is a cancellation point that cancellation always wins.
func runSelect(cases []chanCase, hasDefault bool, cancellable bool) (int, runtime.Value, error) {
	w := newSelectWait(cancellable)
	if w.task != nil && w.task.Cancelled() {
		return 0, nil, runtime.ErrTaskCancelled
	}
	order := selectOrder(len(cases))
	for _, i := range order {
		h := cases[i].h
		h.mu.Lock()
		ok, err := h.tryLocked(cases[i], w, i)
		h.mu.Unlock()
		if err != nil || ok {
			return selectOutcome(w, err)
		}
	}
	if hasDefault {
		return -1, runtime.Null{}, nil
	}
	w.ready = make(chan struct{})
	registered := 0
	var failure error
	for _, i := range order {
		h := cases[i].h
		h.mu.Lock()
		ok, err := h.tryLocked(cases[i], w, i)
		if err == nil && !ok {
			entry := &chanWaiter{wait: w, index: i, value: cases[i].value, plain: cases[i].plain}
			if cases[i].send {
				h.senders = append(h.senders, entry)
			} else {
				h.receivers = append(h.receivers, entry)
			}
		}
		h.mu.Unlock()
		registered++
		if err != nil || ok {
			failure = err
			break
		}
	}
	for failure == nil && w.await() {
		for _, i := range order {
			h := cases[i].h
			h.mu.Lock()
			ok, err := h.tryLocked(cases[i], w, i)
			h.mu.Unlock()
			if err != nil || ok {
				failure = err
				break
			}
		}
	}
	for _, i := range order[:registered] {
		cases[i].h.deregister(w)
	}
	return selectOutcome(w, failure)
}

// await blocks until w finishes or is cancelled, returning true when a cancellation elsewhere means its cases must be retried.
func (w *selectWait) await() bool {
	var cancel, announced <-chan struct{}
	w.mu.Lock()
	switch {
	case w.resolved && w.task != nil:
		cancel = w.task.CancelChan()
	case !w.resolved:
		epoch, signal := runtime.CancelEpoch()
		if epoch != w.epoch {
			w.mu.Unlock()
			return w.recheck()
		}
		announced = signal
	}
	w.mu.Unlock()
	select {
	case <-w.ready:
		return false
	case <-cancel:
	case <-announced:
	}
	return w.recheck()
}

// recheck resolves w's task after a cancellation and finishes w if its task was cancelled.
func (w *selectWait) recheck() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.done {
		return false
	}
	if !w.resolved {
		w.resolve()
	}
	if w.task != nil && w.task.Cancelled() {
		w.finishLocked(0, nil, runtime.ErrTaskCancelled)
		return false
	}
	return true
}

func selectOutcome(w *selectWait, err error) (int, runtime.Value, error) {
	switch {
	case errors.Is(err, errWaitCanceled):
		return 0, nil, runtime.ErrTaskCancelled
	case err != nil && !errors.Is(err, errWaitTaken):
		return 0, nil, err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.chosen, w.value, w.err
}

func selectOrder(n int) []int {
	if n == 1 {
		return []int{0}
	}
	return rand.Perm(n)
}

func registerAsyncChannel(r *Registry) {
	r.Register("async.channel", "make", func(args []runtime.Value) (runtime.Value, error) {
		buf, err := channelBufSize(args)
		if err != nil {
			return nil, err
		}
		h := &ChannelHandle{cap: buf}
		return runtime.NativeObject{Kind: "AsyncChannel", ID: channelNextID.Add(1), Payload: h}, nil
	})
	r.Register("async.channel", "send", func(args []runtime.Value) (runtime.Value, error) {
		h, v, err := channelSendArgs(args, "async.channel.send")
		if err != nil {
			return nil, err
		}
		_, _, err = runSelect([]chanCase{{h: h, send: true, plain: true, value: v}}, false, true)
		return runtime.Null{}, err
	})
	r.Register("async.channel", "recv", func(args []runtime.Value) (runtime.Value, error) {
		h, err := channelHandleFrom(args, "async.channel.recv")
		if err != nil {
			return nil, err
		}
		_, v, err := runSelect([]chanCase{{h: h}}, false, true)
		if err != nil {
			return nil, err
		}
		return v, nil
	})
	r.Register("async.channel", "tryRecv", func(args []runtime.Value) (runtime.Value, error) {
		h, err := channelHandleFrom(args, "async.channel.tryRecv")
		if err != nil {
			return nil, err
		}
		_, v, err := runSelect([]chanCase{{h: h}}, true, false)
		if err != nil {
			return nil, err
		}
		return v, nil
	})
	r.Register("async.channel", "trySend", func(args []runtime.Value) (runtime.Value, error) {
		h, v, err := channelSendArgs(args, "async.channel.trySend")
		if err != nil {
			return nil, err
		}
		chosen, _, err := runSelect([]chanCase{{h: h, send: true, value: v}}, true, false)
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: chosen == 0}, nil
	})
	r.Register("async.channel", "close", func(args []runtime.Value) (runtime.Value, error) {
		h, err := channelHandleFrom(args, "async.channel.close")
		if err != nil {
			return nil, err
		}
		return runtime.Null{}, h.close()
	})
	r.Register("async.channel", "isClosed", func(args []runtime.Value) (runtime.Value, error) {
		h, err := channelHandleFrom(args, "async.channel.isClosed")
		if err != nil {
			return nil, err
		}
		return runtime.Bool{Value: h.closed.Load()}, nil
	})
}

func channelBufSize(args []runtime.Value) (int, error) {
	if len(args) != 1 {
		return 0, fmt.Errorf("async.channel.make expects (buffer)")
	}
	n, ok := AsInt64(args[0])
	if !ok {
		return 0, fmt.Errorf("async.channel.make buffer must be int")
	}
	if n < 0 {
		return 0, fmt.Errorf("async.channel.make buffer must be >= 0")
	}
	return int(n), nil
}

func channelHandleFrom(args []runtime.Value, label string) (*ChannelHandle, error) {
	obj, err := singleHandleObject(args, "AsyncChannel", label)
	if err != nil {
		return nil, err
	}
	h, ok := obj.Payload.(*ChannelHandle)
	if !ok {
		return nil, fmt.Errorf("%s: unknown handle", label)
	}
	return h, nil
}

func channelSendArgs(args []runtime.Value, label string) (*ChannelHandle, runtime.Value, error) {
	if len(args) != 2 {
		return nil, nil, fmt.Errorf("%s expects (handle, value)", label)
	}
	obj, ok := args[0].(runtime.NativeObject)
	if !ok || obj.Kind != "AsyncChannel" {
		return nil, nil, fmt.Errorf("%s: argument is not a Channel handle", label)
	}
	h, ok := obj.Payload.(*ChannelHandle)
	if !ok {
		return nil, nil, fmt.Errorf("%s: unknown handle", label)
	}
	return h, args[1], nil
}

// SelectChannels runs a select statement: the returned index is -1 when default fires, and a recv case yields null once its channel is closed and drained.
func SelectChannels(handles []*ChannelHandle, kinds []string, sendValues []runtime.Value, hasDefault bool) (int, runtime.Value, error) {
	cases := make([]chanCase, len(handles))
	for i, h := range handles {
		switch kinds[i] {
		case "recv":
			cases[i] = chanCase{h: h}
		case "send":
			cases[i] = chanCase{h: h, send: true, value: sendValues[i]}
		default:
			return 0, nil, fmt.Errorf("unknown select case kind %q", kinds[i])
		}
	}
	return runSelect(cases, hasDefault, true)
}

// ChannelHandleFromValue extracts the *ChannelHandle of an "AsyncChannel" NativeObject.
func ChannelHandleFromValue(v runtime.Value) (*ChannelHandle, bool) {
	obj, ok := v.(runtime.NativeObject)
	if !ok || obj.Kind != "AsyncChannel" {
		return nil, false
	}
	h, ok := obj.Payload.(*ChannelHandle)
	return h, ok
}
