package evaluator

import (
	"bytes"
	"errors"
	"math/big"
	"testing"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

func TestHandleLookups_PlainInts_AreRejected(t *testing.T) {
	// Arrange
	e := New(&bytes.Buffer{})
	lookups := map[string]func(runtime.Value) error{
		"fileHandleID":      func(v runtime.Value) error { _, err := fileHandleID(v); return err },
		"fileHandle":        func(v runtime.Value) error { _, err := e.fileHandle(v); return err },
		"ioReader":          func(v runtime.Value) error { _, err := e.ioReader(v); return err },
		"ioWriter":          func(v runtime.Value) error { _, err := e.ioWriter(v); return err },
		"dbHandle":          func(v runtime.Value) error { _, err := e.dbHandle(v); return err },
		"dbDriverFromValue": func(v runtime.Value) error { _, err := e.dbDriverFromValue(v); return err },
		"txHandle":          func(v runtime.Value) error { _, err := e.txHandle(v); return err },
		"takeTxHandle":      func(v runtime.Value) error { _, err := e.takeTxHandle(v); return err },
		"stmtHandle":        func(v runtime.Value) error { _, err := e.stmtHandle(v); return err },
		"takeStmtHandle":    func(v runtime.Value) error { _, err := e.takeStmtHandle(v); return err },
		"processHandle":     func(v runtime.Value) error { _, err := e.processHandle(v); return err },
		"processHandleID":   func(v runtime.Value) error { _, err := processHandleID(v); return err },
		"traceHandleID":     func(v runtime.Value) error { _, err := traceHandleID(v); return err },
		"websocketHandle":   func(v runtime.Value) error { _, err := e.websocketHandle(v); return err },
		"httpStreamHandle":  func(v runtime.Value) error { _, err := e.httpStreamHandle(v); return err },
		"httpServerHandle":  func(v runtime.Value) error { _, err := e.httpServerHandle(v); return err },
		"webApp":            func(v runtime.Value) error { _, err := e.webApp(v); return err },
		"netHandle": func(v runtime.Value) error {
			_, err := e.netHandle(v, native.SocketHandle, native.ListenerHandle)
			return err
		},
		"sshClient":       func(v runtime.Value) error { _, err := e.sshClient(v); return err },
		"sshSession":      func(v runtime.Value) error { _, err := e.sshSession(v); return err },
		"extHandle":       func(v runtime.Value) error { _, err := e.extHandle(v); return err },
		"ffiLibByHandle":  func(v runtime.Value) error { _, _, err := e.ffiLibByHandle(v); return err },
		"ffiStructLayout": func(v runtime.Value) error { _, err := e.ffiStructLayout(v); return err },
		"loggerHandle":    func(v runtime.Value) error { _, err := e.loggerHandle(v); return err },
		"streamSourceReader": func(v runtime.Value) error {
			_, err := e.streamSourceReader(syntheticCall("json.reader"), v)
			return err
		},
		"httpBodyReader": func(v runtime.Value) error { _, err := e.httpBodyReader(v, "http.post"); return err },
	}
	ints := []runtime.Value{runtime.SmallInt{Value: 1}, runtime.Int{Value: big.NewInt(1)}}

	for name, lookup := range lookups {
		for _, value := range ints {
			// Act
			err := lookup(value)

			// Assert
			if err == nil {
				t.Errorf("%s accepted %T as a handle", name, value)
			}
		}
	}
}

func TestHandleKinds_ForeignKindAndInt_AreTypeErrors(t *testing.T) {
	for i, kind := range native.HandleKinds {
		// Arrange
		foreign := native.HandleKinds[(i+1)%len(native.HandleKinds)].Value(1)
		values := []runtime.Value{runtime.SmallInt{Value: 1}, runtime.Int{Value: big.NewInt(1)}, foreign}

		for _, value := range values {
			// Act
			_, err := kind.ID(value)

			// Assert
			var typeErr native.HandleTypeError
			if !errors.As(err, &typeErr) || typeErr.ErrorClass() != "TypeError" || typeErr.Want != kind.String() {
				t.Errorf("%s.ID(%s) = %v, want a TypeError naming %s", kind, value.Inspect(), err, kind)
			}
		}
		if id, err := kind.ID(kind.Value(7)); err != nil || id != 7 {
			t.Errorf("%s.ID(own handle) = %d, %v", kind, id, err)
		}
	}
}

func TestHandleField_IntField_IsRejected(t *testing.T) {
	// Arrange
	class := &runtime.Class{Name: "Forged", Fields: []runtime.Field{{Name: "handle"}}}
	forged := runtime.NewInstance(class, map[string]runtime.Value{"handle": runtime.NewInt64(1)})
	genuine := runtime.NewInstance(class, map[string]runtime.Value{"handle": native.HTTPClientHandle.Value(1)})

	// Act
	_, forgedOK := handleField(forged, native.HTTPClientHandle)
	id, genuineOK := handleField(genuine, native.HTTPClientHandle)
	_, crossOK := handleField(genuine, native.HTTPCookieJarHandle)

	// Assert
	if forgedOK || crossOK || !genuineOK || id != 1 {
		t.Fatalf("handleField: forged=%v cross=%v genuine=%v id=%d", forgedOK, crossOK, genuineOK, id)
	}
}
