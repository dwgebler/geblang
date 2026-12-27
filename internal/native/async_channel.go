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
	// settled is made by another goroutine waiting for this wait to resolve, and closed when it does.
	settled chan struct{}
}

// peerState is what another goroutine may do with a wait.
type peerState int

const (
	peerReady peerState = iota
	// peerGone has finished or been cancelled.
	peerGone
	// peerStale must look up its own task before anyone can tell whether it was the one cancelled.
	peerStale
)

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
	if w.settled != nil {
		close(w.settled)
	}
}

// awaitSettled waits until the goroutine of a stale wait, already woken by the cancellation, has resolved it.
func (w *selectWait) awaitSettled() {
	w.mu.Lock()
	if w.resolved {
		w.mu.Unlock()
		return
	}
	if w.settled == nil {
		w.settled = make(chan struct{})
	}
	settled := w.settled
	w.mu.Unlock()
	<-settled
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

// peerLocked is blockedLocked for another goroutine's wait, which cannot look up its task. Callers hold w.mu.
func (w *selectWait) peerLocked() peerState {
	if w.done {
		return peerGone
	}
	if !w.resolved {
		if epoch, _ := runtime.CancelEpoch(); epoch != w.epoch {
			return peerStale
		}
		return peerReady
	}
	if w.task != nil && w.task.Cancelled() {
		return peerGone
	}
	return peerReady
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

// claimOther completes another goroutine's wait if it is ready.
func (w *selectWait) claimOther(chosen int, value runtime.Value, err error) peerState {
	w.mu.Lock()
	defer w.mu.Unlock()
	state := w.peerLocked()
	if state == peerReady {
		w.finishLocked(chosen, value, err)
	}
	return state
}

// pair commits self and other together when other is ready.
func pair(self, other *selectWait, commit func()) (peerState, error) {
	first, second := self, other
	if other.id < self.id {
		first, second = other, self
	}
	first.mu.Lock()
	second.mu.Lock()
	defer first.mu.Unlock()
	defer second.mu.Unlock()
	if err := self.blockedLocked(); err != nil {
		return peerReady, err
	}
	state := other.peerLocked()
	if state == peerReady {
		commit()
	}
	return state, nil
}

func removeWaiter(list []*chanWaiter, i int) []*chanWaiter {
	return append(list[:i], list[i+1:]...)
}

// try attempts case index of w once, waiting out a stale peer because passing it over would reorder messages; enqueue registers a case that is not ready.
func (h *ChannelHandle) try(c chanCase, w *selectWait, index int, enqueue bool) (bool, error) {
	for {
		h.mu.Lock()
		ok, stale, err := h.tryLocked(c, w, index)
		if enqueue && !ok && stale == nil && err == nil {
			entry := &chanWaiter{wait: w, index: index, value: c.value, plain: c.plain}
			if c.send {
				h.senders = append(h.senders, entry)
			} else {
				h.receivers = append(h.receivers, entry)
			}
		}
		h.mu.Unlock()
		if stale == nil {
			return ok, err
		}
		// Two waits can be stale to each other, so w settles itself first.
		w.settle()
		stale.awaitSettled()
	}
}

// tryLocked is one attempt at case index of w, which commits only if no stale peer comes first; h.mu is held.
func (h *ChannelHandle) tryLocked(c chanCase, w *selectWait, index int) (ok bool, stale *selectWait, err error) {
	if c.send {
		return h.trySendLocked(c, w, index)
	}
	return h.tryRecvLocked(w, index)
}

func (h *ChannelHandle) trySendLocked(c chanCase, w *selectWait, index int) (ok bool, stale *selectWait, err error) {
	if h.closed.Load() {
		err := w.claim(index, nil, errSendClosed)
		return err == nil, nil, err
	}
	for i, r := range h.receivers {
		if r.wait == w {
			continue
		}
		state, err := pair(w, r.wait, func() {
			r.wait.finishLocked(r.index, c.value, nil)
			w.finishLocked(index, runtime.Null{}, nil)
		})
		switch {
		case err != nil:
			return false, nil, err
		case state == peerStale:
			return false, r.wait, nil
		case state == peerReady:
			h.receivers = removeWaiter(h.receivers, i)
			return true, nil, nil
		}
	}
	if len(h.buf) < h.cap {
		if err := w.claim(index, runtime.Null{}, nil); err != nil {
			return false, nil, err
		}
		h.buf = append(h.buf, c.value)
		return true, nil, nil
	}
	return false, nil, nil
}

func (h *ChannelHandle) tryRecvLocked(w *selectWait, index int) (ok bool, stale *selectWait, err error) {
	for i, s := range h.senders {
		if s.wait == w {
			continue
		}
		state, err := pair(w, s.wait, func() {
			value := s.value
			if len(h.buf) > 0 {
				value = h.shift()
				h.buf = append(h.buf, s.value)
			}
			s.wait.finishLocked(s.index, runtime.Null{}, nil)
			w.finishLocked(index, value, nil)
		})
		switch {
		case err != nil:
			return false, nil, err
		case state == peerStale:
			return false, s.wait, nil
		case state == peerReady:
			h.senders = removeWaiter(h.senders, i)
			return true, nil, nil
		}
	}
	if len(h.buf) > 0 {
		if err := w.claim(index, h.buf[0], nil); err != nil {
			return false, nil, err
		}
		h.shift()
		return true, nil, nil
	}
	if h.closed.Load() {
		err := w.claim(index, runtime.Null{}, nil)
		return err == nil, nil, err
	}
	return false, nil, nil
}

func (h *ChannelHandle) shift() runtime.Value {
	value := h.buf[0]
	h.buf[0] = nil
	h.buf = h.buf[1:]
	return value
}

func (h *ChannelHandle) close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed.CompareAndSwap(false, true) {
		return fmt.Errorf("close on already-closed channel")
	}
	for {
		stale := h.finishClosedLocked()
		if stale == nil {
			return nil
		}
		h.mu.Unlock()
		stale.awaitSettled()
		h.mu.Lock()
	}
}

// finishClosedLocked ends the waits a close ends, returning a stale one that must settle first.
func (h *ChannelHandle) finishClosedLocked() *selectWait {
	for len(h.receivers) > 0 {
		r := h.receivers[0]
		if r.wait.claimOther(r.index, runtime.Null{}, nil) == peerStale {
			return r.wait
		}
		h.receivers = removeWaiter(h.receivers, 0)
	}
	for i := 0; i < len(h.senders); {
		s := h.senders[i]
		if s.plain {
			i++
			continue
		}
		if s.wait.claimOther(s.index, nil, errSendClosed) == peerStale {
			return s.wait
		}
		h.senders = removeWaiter(h.senders, i)
	}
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
	for i := range cases {
		if cases[i].send {
			runtime.ShareUncopied(cases[i].value)
		}
	}
	order := selectOrder(len(cases))
	for _, i := range order {
		if ok, err := cases[i].h.try(cases[i], w, i, false); err != nil || ok {
			return selectOutcome(w, err)
		}
	}
	if hasDefault {
		return -1, runtime.Null{}, nil
	}
	w.ready = make(chan struct{})
	registered := 0
	finished := false
	var failure error
	for _, i := range order {
		registered++
		if finished, failure = cases[i].h.try(cases[i], w, i, true); failure != nil || finished {
			break
		}
	}
	if failure == nil && !finished {
		w.await()
	}
	for _, i := range order[:registered] {
		cases[i].h.deregister(w)
	}
	return selectOutcome(w, failure)
}

// await blocks until w finishes or its task is cancelled.
func (w *selectWait) await() {
	for {
		var cancel, announced <-chan struct{}
		w.mu.Lock()
		if w.resolved {
			if w.task != nil {
				cancel = w.task.CancelChan()
			}
		} else if epoch, signal := runtime.CancelEpoch(); epoch == w.epoch {
			announced = signal
		} else {
			w.resolve()
			w.mu.Unlock()
			continue
		}
		w.mu.Unlock()
		select {
		case <-w.ready:
			return
		case <-cancel:
			w.cancel()
			return
		case <-announced:
			w.settle()
		}
	}
}

// settle looks up the task of the calling goroutine's own wait, so that no peer finds it stale again.
func (w *selectWait) settle() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.resolved {
		w.resolve()
	}
}

func (w *selectWait) cancel() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.done {
		w.finishLocked(0, nil, runtime.ErrTaskCancelled)
	}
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
