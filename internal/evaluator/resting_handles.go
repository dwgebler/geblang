package evaluator

import (
	goruntime "runtime"
	"weak"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// payloadHandle backs a value whose state lives as long as the value does.
func (e *Evaluator) payloadHandle(kind native.HandleKind, payload any) runtime.NativeObject {
	return runtime.NativeObject{Kind: kind.Name, ID: e.newDataID(), Payload: payload}
}

// restingHandle is a payloadHandle that holds connections or files: rest gives them up when owner's scope ends
// or the payload is collected, and the payload reopens them if it is used again. rest must not refer to payload.
func restingHandle[T any](e *Evaluator, owner *Evaluator, kind native.HandleKind, payload *T, rest func()) runtime.NativeObject {
	e.restMu.Lock()
	id := e.newHandleIDFor(owner)
	ensureMap(&e.resting)[id] = rest
	e.restMu.Unlock()
	goruntime.AddCleanup(payload, restAbandoned, abandonedHandle{store: weak.Make(e.handleStore), id: id, rest: rest})
	return runtime.NativeObject{Kind: kind.Name, ID: id, Payload: payload}
}

type abandonedHandle struct {
	store weak.Pointer[handleStore]
	id    int64
	rest  func()
}

func restAbandoned(h abandonedHandle) {
	h.rest()
	if store := h.store.Value(); store != nil {
		store.forgetResting(h.id)
	}
}

func (s *handleStore) forgetResting(id int64) {
	s.restMu.Lock()
	delete(s.resting, id)
	s.releaseHandle(id)
	s.restMu.Unlock()
}
