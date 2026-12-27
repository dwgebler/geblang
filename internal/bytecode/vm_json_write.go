package bytecode

import (
	"geblang/internal/runtime"
)

// streamWritingNative writes to a stream the program already holds; io.writeBytes also takes a path, so restricted mode refuses it.
type streamWritingNative interface {
	WriteStream(stream runtime.Value, data []byte) (int, error)
}

func (vm *VM) writeJSONBytes(stream runtime.Value, data []byte) (int, error) {
	writer, ok := vm.statefulNative.(streamWritingNative)
	if !ok {
		return 0, runtime.ClassifiedError{Class: "TypeError", Message: "json.write: stream is unavailable"}
	}
	count, err := writer.WriteStream(stream, data)
	return count, bridgedError(err)
}
