package evaluator

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net/http"
	"os"
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

// newHTTPRequest builds a request; every body except a one-shot stream gets a length and can be sent again.
func newHTTPRequest(method, address string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequest(method, native.EncodeAddressQuery(address), body)
	if err != nil {
		return nil, err
	}
	if section, ok := body.(*io.SectionReader); ok {
		req.ContentLength = section.Size()
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(io.NewSectionReader(section.Outer())), nil
		}
		if section.Size() == 0 {
			req.Body = http.NoBody
			req.GetBody = func() (io.ReadCloser, error) { return http.NoBody, nil }
		}
	}
	return req, nil
}

// httpBodySource unwraps an object around an io handle, reporting whether value can be a request body.
func httpBodySource(value runtime.Value) (runtime.Value, bool) {
	switch v := value.(type) {
	case nil, runtime.Null, runtime.String, runtime.Bytes:
		return v, true
	case runtime.NativeObject:
		_, stream := isIOStreamKind(v)
		return v, stream || native.FileHandle.Is(v)
	case *runtime.Instance:
		if v == nil {
			return value, false
		}
		if inner, ok := v.GetField("handle"); ok {
			if handle, ok := inner.(runtime.NativeObject); ok {
				return httpBodySource(handle)
			}
		}
	}
	return value, false
}

// httpBodyReader makes the reader for one request from a body value; a file is read from its current position.
func (e *Evaluator) httpBodyReader(value runtime.Value, label string) (io.Reader, error) {
	return e.httpBodyReaderFrom(value, label, -1)
}

// httpBodyReaderFrom is httpBodyReader with the file offset to start at; negative means the current position.
func (e *Evaluator) httpBodyReaderFrom(value runtime.Value, label string, start int64) (io.Reader, error) {
	source, ok := httpBodySource(value)
	if !ok {
		return nil, native.OptionValueError("%s body must be string, bytes, or IOStream (got %s)", label, value.TypeName())
	}
	switch v := source.(type) {
	case runtime.String:
		return strings.NewReader(v.Value), nil
	case runtime.Bytes:
		// An ffi.bytesView can change or be freed while the request is being sent.
		return bytes.NewReader(bytes.Clone(v.Value)), nil
	case runtime.NativeObject:
		if native.FileHandle.Is(v) {
			return e.httpFileHandleReader(v, start)
		}
		handle, err := e.ioStreamHandle(v)
		if err != nil {
			return nil, err
		}
		if handle.reader == nil {
			return nil, fmt.Errorf("%s body stream is not readable", label)
		}
		reader := withReadAhead(handle.bufReader, handle.reader)
		if handle.memory == nil {
			return borrowedReader{reader}, nil
		}
		data, err := io.ReadAll(reader)
		return bytes.NewReader(data), err
	}
	return nil, nil
}

// borrowedReader hides Close, so the HTTP client cannot close the caller's handle.
type borrowedReader struct{ io.Reader }

// withReadAhead puts the bytes a line reader has already buffered back in front of source.
func withReadAhead(lines *bufio.Reader, source io.Reader) io.Reader {
	if lines == nil || lines.Buffered() == 0 {
		return source
	}
	ahead := make([]byte, lines.Buffered())
	_, _ = io.ReadFull(lines, ahead)
	return io.MultiReader(bytes.NewReader(ahead), source)
}

// httpFileHandleReader reads an open file from start and, like any read to the end, leaves its position there.
func (e *Evaluator) httpFileHandleReader(handle runtime.NativeObject, start int64) (io.Reader, error) {
	file, err := e.fileHandle(handle)
	if err != nil {
		return nil, err
	}
	position, regular, err := e.regularFilePosition(handle, file)
	if err != nil {
		return nil, err
	}
	if !regular {
		e.fileMu.Lock()
		lines := e.bufReaders[handle.ID]
		e.fileMu.Unlock()
		return borrowedReader{withReadAhead(lines, file)}, nil
	}
	if start < 0 {
		start = position
	}
	reader, err := httpFileReader(file, start)
	if err != nil {
		return nil, err
	}
	if sized, ok := reader.(interface{ Size() int64 }); ok {
		if _, err := file.Seek(start+sized.Size(), io.SeekStart); err != nil {
			return nil, err
		}
	}
	e.invalidateBufReader(handle)
	return reader, nil
}

// regularFilePosition reports where the program stands in a regular file, not counting lines read ahead.
func (e *Evaluator) regularFilePosition(handle runtime.NativeObject, file *os.File) (int64, bool, error) {
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0, false, err
	}
	position, err := file.Seek(0, io.SeekCurrent)
	return position - int64(e.bufferedCount(handle)), true, err
}

// httpFileReader reads file from start without moving its position, so that each send has its own reader.
func httpFileReader(file *os.File, start int64) (io.Reader, error) {
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() && !info.IsDir() {
		return borrowedReader{file}, nil
	}
	size := info.Size()
	_, err = file.ReadAt(make([]byte, 1), max(size-1, start))
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if (err == nil) == (size > start) {
		return io.NewSectionReader(file, start, max(size-start, 0)), nil
	}
	// Files under /proc and /sys report a size that is not the length of their content.
	data, err := io.ReadAll(io.NewSectionReader(file, start, math.MaxInt64-start))
	return bytes.NewReader(data), err
}

// ownedFileBody marks a file the request itself opened and must close once it is over.
type ownedFileBody struct {
	io.ReadCloser
	file *os.File
}

func newHTTPFileRequest(method, address, path string) (*http.Request, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("withBodyFile: %w", err)
	}
	reader, err := httpFileReader(file, 0)
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("withBodyFile: %w", err)
	}
	req, err := newHTTPRequest(method, address, reader)
	if err != nil {
		file.Close()
		return nil, err
	}
	if req.Body == http.NoBody {
		return req, file.Close()
	}
	req.Body = ownedFileBody{ReadCloser: req.Body, file: file}
	return req, nil
}

// httpBodyOptionError reports an unusable body option as a ValueError, and a failed file read as itself.
func httpBodyOptionError(err error) error {
	var readFailure *fs.PathError
	if errors.As(err, &readFailure) {
		return err
	}
	return native.OptionValueError("%s", err.Error())
}

// setBuilderBody replaces any earlier body; a file is sent from where it stands now, however often the builder is sent.
func (e *Evaluator) setBuilderBody(builder *runtime.Instance, value runtime.Value, label string) error {
	source, ok := httpBodySource(value)
	if !ok {
		return native.OptionValueError("%s argument must be string", label)
	}
	builder.DeleteField("_bodyOffset")
	builder.DeleteField("_bodyFile")
	if handle, ok := source.(runtime.NativeObject); ok && native.FileHandle.Is(handle) {
		file, err := e.fileHandle(handle)
		if err != nil {
			return err
		}
		position, regular, err := e.regularFilePosition(handle, file)
		if err != nil {
			return err
		}
		if regular {
			builder.SetField("_bodyOffset", runtime.NewInt64(position))
		}
	}
	builder.SetField("_body", value)
	return nil
}

func (e *Evaluator) builderBodyReader(builder *runtime.Instance) (io.Reader, error) {
	start := int64(-1)
	if offset, ok := builder.GetField("_bodyOffset"); ok {
		start, _ = native.AsInt64(offset)
	}
	return e.httpBodyReaderFrom(builder.Field("_body"), "http.Builder", start)
}

type httpPrepare func(runtime.Value) (*http.Request, *http.Client, error)

// httpBatchRequests makes the requests of a batch before it starts, except that a withBodyFile file is opened at its turn.
func httpBatchRequests(items []runtime.Value, prepare httpPrepare) []func() (*http.Request, *http.Client, error) {
	out := make([]func() (*http.Request, *http.Client, error), len(items))
	for i, item := range items {
		if builder, ok := item.(*runtime.Instance); ok {
			if _, opensFile := builder.Field("_bodyFile").(runtime.String); opensFile {
				out[i] = func() (*http.Request, *http.Client, error) { return prepare(item) }
				continue
			}
		}
		req, client, err := prepare(item)
		out[i] = func() (*http.Request, *http.Client, error) { return req, client, err }
	}
	return out
}
