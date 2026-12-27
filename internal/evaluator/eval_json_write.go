package evaluator

import "geblang/internal/runtime"

// WriteStream writes to an open stream or file handle; it never takes a path.
func (e *Evaluator) WriteStream(stream runtime.Value, data []byte) (int, error) {
	writer, err := e.ioWriter(stream)
	if err != nil {
		return 0, err
	}
	return writer.Write(data)
}
