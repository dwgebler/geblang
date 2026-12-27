package native

import (
	goruntime "runtime"
	"sync"
	"testing"

	"geblang/internal/runtime"
)

type opResult struct {
	chosen int
	value  runtime.Value
	err    error
}

func num(n int64) runtime.Value { return runtime.SmallInt{Value: n} }

func text(v runtime.Value) string {
	if v == nil {
		return "nothing"
	}
	return v.Inspect()
}

// block registers a wait on h whose goroutine never runs, so it stays stale after a cancellation until settled.
func block(t *testing.T, h *ChannelHandle, c chanCase) *selectWait {
	t.Helper()
	w := newSelectWait(true)
	w.ready = make(chan struct{})
	ok, err := h.try(c, w, 0, true)
	if ok || err != nil {
		t.Fatalf("operation did not block: %v %v", ok, err)
	}
	return w
}

func cancelUnrelatedTask() { runtime.NewTask().Cancel() }

func start(c chanCase, hasDefault bool) <-chan opResult {
	done := make(chan opResult, 1)
	go func() {
		chosen, value, err := runSelect([]chanCase{c}, hasDefault, !hasDefault)
		done <- opResult{chosen, value, err}
	}()
	return done
}

// settleOnceNeeded releases w as soon as another operation waits for it.
func settleOnceNeeded(w *selectWait) {
	for {
		w.mu.Lock()
		needed := w.settled != nil
		w.mu.Unlock()
		if needed {
			w.settle()
			return
		}
		goruntime.Gosched()
	}
}

func outcome(t *testing.T, w *selectWait) string {
	t.Helper()
	select {
	case <-w.ready:
	default:
		return "still waiting"
	}
	_, value, err := selectOutcome(w, nil)
	if err != nil {
		return err.Error()
	}
	return text(value)
}

func tryRecv(h *ChannelHandle) string {
	_, value, err := runSelect([]chanCase{{h: h}}, true, false)
	if err != nil {
		return err.Error()
	}
	return text(value)
}

func TestChannelSend_ReceiverStaleAfterCancellation_KeepsOrder(t *testing.T) {
	h := &ChannelHandle{cap: 8}
	receiver := block(t, h, chanCase{h: h})
	cancelUnrelatedTask()

	first := start(chanCase{h: h, send: true, plain: true, value: num(1)}, false)
	settleOnceNeeded(receiver)
	if r := <-first; r.err != nil {
		t.Fatal(r.err)
	}
	if r := <-start(chanCase{h: h, send: true, plain: true, value: num(2)}, false); r.err != nil {
		t.Fatal(r.err)
	}

	if got, next := outcome(t, receiver), tryRecv(h); got != "1" || next != "2" {
		t.Fatalf("received %s then %s, want 1 then 2", got, next)
	}
}

func TestChannelClose_ReceiverStaleAfterCancellation_KeepsSentMessage(t *testing.T) {
	h := &ChannelHandle{cap: 8}
	receiver := block(t, h, chanCase{h: h})
	cancelUnrelatedTask()

	sent := start(chanCase{h: h, send: true, plain: true, value: num(1)}, false)
	settleOnceNeeded(receiver)
	<-sent
	if err := h.close(); err != nil {
		t.Fatal(err)
	}

	if got := outcome(t, receiver); got != "1" {
		t.Fatalf("received %s, want 1", got)
	}
}

func TestChannelClose_StaleReceiversOnEmptyChannel_AllReceiveNull(t *testing.T) {
	h := &ChannelHandle{}
	first := block(t, h, chanCase{h: h})
	second := block(t, h, chanCase{h: h})
	cancelUnrelatedTask()

	closed := make(chan error, 1)
	go func() { closed <- h.close() }()
	settleOnceNeeded(first)
	settleOnceNeeded(second)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}

	if a, b := outcome(t, first), outcome(t, second); a != "null" || b != "null" {
		t.Fatalf("received %s and %s, want null and null", a, b)
	}
}

func TestChannelClose_StaleSelectSend_FailsAsClosed(t *testing.T) {
	h := &ChannelHandle{}
	sender := block(t, h, chanCase{h: h, send: true, value: num(1)})
	cancelUnrelatedTask()

	closed := make(chan error, 1)
	go func() { closed <- h.close() }()
	settleOnceNeeded(sender)
	if err := <-closed; err != nil {
		t.Fatal(err)
	}

	if got := outcome(t, sender); got != errSendClosed.Error() {
		t.Fatalf("select send ended with %q, want %q", got, errSendClosed)
	}
}

func TestChannelTrySend_StaleReceiverOnUnbufferedChannel_HandsOver(t *testing.T) {
	h := &ChannelHandle{}
	receiver := block(t, h, chanCase{h: h})
	cancelUnrelatedTask()

	sent := start(chanCase{h: h, send: true, value: num(1)}, true)
	settleOnceNeeded(receiver)

	r := <-sent
	if got := outcome(t, receiver); r.err != nil || r.chosen != 0 || got != "1" {
		t.Fatalf("trySend chose %d (%v) and the receiver got %s, want 0 and 1", r.chosen, r.err, got)
	}
}

func TestChannelTryRecv_StaleSenders_DrainsInOrder(t *testing.T) {
	for _, buffer := range []int{0, 1} {
		for _, closeFirst := range []bool{false, true} {
			h := &ChannelHandle{cap: buffer}
			if buffer == 1 {
				<-start(chanCase{h: h, send: true, plain: true, value: num(0)}, false)
			}
			first := block(t, h, chanCase{h: h, send: true, plain: true, value: num(1)})
			cancelUnrelatedTask()
			second := block(t, h, chanCase{h: h, send: true, plain: true, value: num(2)})
			if closeFirst {
				if err := h.close(); err != nil {
					t.Fatal(err)
				}
			}

			received := start(chanCase{h: h}, true)
			settleOnceNeeded(first)
			got := []string{text((<-received).value)}
			for len(got) < buffer+3 {
				got = append(got, tryRecv(h))
			}

			want := []string{"0", "1", "2", "null"}[1-buffer:]
			for i := range want {
				if got[i] != want[i] {
					t.Fatalf("buffer %d, closed %v: received %v, want %v", buffer, closeFirst, got, want)
				}
			}
			if a, b := outcome(t, first), outcome(t, second); a != "null" || b != "null" {
				t.Fatalf("buffer %d, closed %v: senders ended with %s and %s", buffer, closeFirst, a, b)
			}
		}
	}
}

func TestChannelClose_BlockedSendersStaleAcrossClose_StillDeliver(t *testing.T) {
	h := &ChannelHandle{}
	sender := block(t, h, chanCase{h: h, send: true, plain: true, value: num(1)})
	cancelUnrelatedTask()
	if err := h.close(); err != nil {
		t.Fatal(err)
	}

	received := start(chanCase{h: h}, false)
	settleOnceNeeded(sender)

	if got, end := text((<-received).value), outcome(t, sender); got != "1" || end != "null" {
		t.Fatalf("received %s and the sender ended with %s, want 1 and null", got, end)
	}
}

func TestChannelSend_StaleReceiverWasTheOneCancelled_StaysInChannel(t *testing.T) {
	h := &ChannelHandle{cap: 1}
	receiver := block(t, h, chanCase{h: h})
	task := runtime.NewTask()
	task.Cancel()

	sent := start(chanCase{h: h, send: true, plain: true, value: num(1)}, false)
	if _, err := runtime.RunAsTask(task, func() (runtime.Value, error) {
		settleOnceNeeded(receiver)
		return nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	<-sent

	if got, left := outcome(t, receiver), tryRecv(h); got != "still waiting" || left != "1" {
		t.Fatalf("cancelled receiver: %s, channel held %s, want still waiting and 1", got, left)
	}
}

func TestSelect_MessageArrivesBeforeAnotherCaseFails_KeepsMessage(t *testing.T) {
	open, closed := &ChannelHandle{}, &ChannelHandle{}
	if err := closed.close(); err != nil {
		t.Fatal(err)
	}
	w := block(t, open, chanCase{h: open})
	if r := <-start(chanCase{h: open, send: true, plain: true, value: num(1)}, false); r.err != nil {
		t.Fatal(r.err)
	}

	_, failure := closed.try(chanCase{h: closed, send: true, value: num(2)}, w, 1, true)

	chosen, value, err := selectOutcome(w, failure)
	if err != nil || chosen != 0 || text(value) != "1" {
		t.Fatalf("select gave case %d, %s, %v; want case 0, 1", chosen, text(value), err)
	}
}

func TestChannel_ConstantUnrelatedCancellation_LosesAndReordersNothing(t *testing.T) {
	const messages = 3000
	stop := make(chan struct{})
	var canceller sync.WaitGroup
	canceller.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				cancelUnrelatedTask()
				goruntime.Gosched()
			}
		}
	})
	defer func() {
		close(stop)
		canceller.Wait()
	}()
	for _, buffer := range []int{0, 1, 8} {
		a, b := &ChannelHandle{cap: buffer}, &ChannelHandle{cap: buffer}
		var senders sync.WaitGroup
		for _, h := range []*ChannelHandle{a, b} {
			senders.Go(func() {
				for i := range messages {
					if _, _, err := runSelect([]chanCase{{h: h, send: true, plain: true, value: num(int64(i))}}, false, true); err != nil {
						t.Error(err)
						return
					}
				}
			})
		}
		next := []int64{0, 0}
		for range 2 * messages {
			chosen, value, err := runSelect([]chanCase{{h: a}, {h: b}}, false, true)
			if err != nil {
				t.Fatal(err)
			}
			if got := value.(runtime.SmallInt).Value; got != next[chosen] {
				t.Fatalf("buffer %d: received %d on channel %d, want %d", buffer, got, chosen, next[chosen])
			}
			next[chosen]++
		}
		senders.Wait()
	}
}

func TestSelect_PeersStaleToEachOther_BothComplete(t *testing.T) {
	stop := make(chan struct{})
	var canceller sync.WaitGroup
	canceller.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				cancelUnrelatedTask()
			}
		}
	})
	a, b := &ChannelHandle{}, &ChannelHandle{}
	var totals [2]int64
	var peers sync.WaitGroup
	for side := range 2 {
		peers.Go(func() {
			in, out := a, b
			if side == 1 {
				in, out = b, a
			}
			for sent, received := 0, 0; sent < 2000 || received < 2000; {
				cases := []chanCase{{h: in}, {h: out, send: true, value: num(1)}}
				if sent == 2000 {
					cases = cases[:1]
				}
				chosen, value, err := runSelect(cases, false, true)
				if err != nil {
					t.Error(err)
					return
				}
				if chosen == 1 {
					sent++
					continue
				}
				received++
				totals[side] += value.(runtime.SmallInt).Value
			}
		})
	}
	peers.Wait()
	close(stop)
	canceller.Wait()
	if totals != [2]int64{2000, 2000} {
		t.Fatalf("received %v, want 2000 on each side", totals)
	}
}
