package native

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"errors"
	"fmt"
	"io"

	"geblang/internal/runtime"
)

const (
	deflateFormatZlib = "zlib"
	deflateFormatRaw  = "raw"
)

func registerDeflate(r *Registry) {
	r.Register("compress", "deflate", deflateFn)
	r.Register("compress", "inflate", inflateFn)
	r.Register("compress", "inflatePartial", inflatePartialFn)
}

func optionError(format string, args ...any) error {
	return runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf(format, args...)}
}

// bytesAndOptions reads (bytes data, opts = {}) and refuses options other than known.
func bytesAndOptions(args []runtime.Value, label string, known ...string) ([]byte, runtime.Dict, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, runtime.Dict{}, fmt.Errorf("%s expects data and optional options", label)
	}
	data, err := singleBytes(args[:1], label)
	if err != nil {
		return nil, runtime.Dict{}, err
	}
	opts, err := knownOptions(args, 1, label, known...)
	return data, opts, err
}

func knownOptions(args []runtime.Value, index int, label string, known ...string) (runtime.Dict, error) {
	if len(args) <= index {
		return runtime.Dict{}, nil
	}
	opts, ok := args[index].(runtime.Dict)
	if !ok {
		return runtime.Dict{}, fmt.Errorf("%s options must be a dict", label)
	}
	if err := rejectUnknownOptions(opts, label, known...); err != nil {
		return runtime.Dict{}, runtime.ClassifiedError{Class: "ValueError", Message: err.Error()}
	}
	return opts, nil
}

func choiceOption(opts runtime.Dict, label, key string, choices ...string) (string, error) {
	value, found := dictLookup(opts, key)
	if !found {
		return choices[0], nil
	}
	if text, ok := value.(runtime.String); ok {
		for _, choice := range choices {
			if text.Value == choice {
				return choice, nil
			}
		}
	}
	return "", optionError("%s options.%s must be %q or %q", label, key, choices[0], choices[1])
}

func deflateFn(args []runtime.Value) (runtime.Value, error) {
	const label = "compress.deflate"
	data, opts, err := bytesAndOptions(args, label, "format", "level")
	if err != nil {
		return nil, err
	}
	format, err := choiceOption(opts, label, "format", deflateFormatZlib, deflateFormatRaw)
	if err != nil {
		return nil, err
	}
	level := int64(flate.DefaultCompression)
	if value, found := dictLookup(opts, "level"); found {
		n, ok := AsInt64(value)
		if !ok || n < 0 || n > 9 {
			return nil, optionError("%s options.level must be an int from 0 to 9", label)
		}
		level = n
	}
	var out bytes.Buffer
	var writer io.WriteCloser
	if format == deflateFormatRaw {
		writer, err = flate.NewWriter(&out, int(level))
	} else {
		writer, err = zlib.NewWriterLevel(&out, int(level))
	}
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(data); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return runtime.Bytes{Value: out.Bytes()}, nil
}

type inflated struct {
	data     []byte
	consumed int
	problem  error
}

// inflateArgs unpacks as far as the data is good; err is for bad arguments and the size limit only.
func inflateArgs(args []runtime.Value, label string) (inflated, error) {
	data, opts, err := bytesAndOptions(args, label, "format", "maxBytes")
	if err != nil {
		return inflated{}, err
	}
	format, err := choiceOption(opts, label, "format", deflateFormatZlib, deflateFormatRaw)
	if err != nil {
		return inflated{}, err
	}
	limit := int64(defaultMaxDecompressedBytes)
	if value, found := dictLookup(opts, "maxBytes"); found {
		n, ok := AsInt64(value)
		if !ok || n < 0 {
			return inflated{}, optionError("%s options.maxBytes must be a non-negative int", label)
		}
		limit = n
	}
	source := bytes.NewReader(data)
	var reader io.Reader
	if format == deflateFormatRaw {
		reader = flate.NewReader(source)
	} else {
		unwrapped, err := zlib.NewReader(source)
		if errors.Is(err, zlib.ErrDictionary) {
			err = errors.New("the data needs a preset dictionary, which is not supported")
		}
		if err != nil {
			return inflated{data: []byte{}, consumed: len(data) - source.Len(), problem: err}, nil
		}
		reader = unwrapped
	}
	if limit > 0 {
		reader = LimitedPast(reader, limit)
	}
	out, problem := io.ReadAll(reader)
	if limit > 0 && int64(len(out)) > limit {
		return inflated{}, runtime.ClassifiedError{Class: "IOError", Message: fmt.Sprintf("%s: decompressed data exceeds %d bytes", label, limit)}
	}
	return inflated{data: out, consumed: len(data) - source.Len(), problem: problem}, nil
}

func inflateFn(args []runtime.Value) (runtime.Value, error) {
	const label = "compress.inflate"
	result, err := inflateArgs(args, label)
	if err != nil {
		return nil, err
	}
	if result.problem != nil {
		return nil, fmt.Errorf("%s: %w", label, result.problem)
	}
	return runtime.Bytes{Value: result.data}, nil
}

func inflatePartialFn(args []runtime.Value) (runtime.Value, error) {
	result, err := inflateArgs(args, "compress.inflatePartial")
	if err != nil {
		return nil, err
	}
	var problem runtime.Value = runtime.Null{}
	if result.problem != nil {
		problem = runtime.String{Value: result.problem.Error()}
	}
	out := runtime.NewDictHint(4)
	for _, entry := range []runtime.DictEntry{
		{Key: runtime.String{Value: "data"}, Value: runtime.Bytes{Value: result.data}},
		{Key: runtime.String{Value: "complete"}, Value: runtime.Bool{Value: result.problem == nil}},
		{Key: runtime.String{Value: "error"}, Value: problem},
		{Key: runtime.String{Value: "consumed"}, Value: runtime.SmallInt{Value: int64(result.consumed)}},
	} {
		out.PutEntry(DictKey(entry.Key), entry)
	}
	return out, nil
}
