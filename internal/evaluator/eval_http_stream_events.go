package evaluator

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"strings"

	"geblang/internal/runtime"
)

type sseEvent struct {
	event string
	data  string
	id    string
}

// readSSEEvent returns the next dispatched event, or nil at end of stream. lastID carries the id across events, as the SSE spec requires.
// maxBytes bounds one event's accumulated data; 0 means unlimited.
func readSSEEvent(r *bufio.Reader, lastID *string, maxBytes int) (*sseEvent, error) {
	var data strings.Builder
	hasData := false
	eventType := ""
	for {
		line, err := readLineLimited(r, maxNetworkLineBytes)
		if _, tooLong := err.(runtime.ClassifiedError); tooLong {
			return nil, err
		}
		if len(line) == 0 && err != nil {
			if !errors.Is(err, io.EOF) {
				return nil, fmt.Errorf("http stream read: %w", err)
			}
			// Unlike browsers, an unterminated final event is delivered: some servers omit the closing blank line.
			if hasData {
				return &sseEvent{event: defaultSSEType(eventType), data: data.String(), id: *lastID}, nil
			}
			return nil, nil
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if hasData {
				return &sseEvent{event: defaultSSEType(eventType), data: data.String(), id: *lastID}, nil
			}
			eventType = ""
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if found {
			value = strings.TrimPrefix(value, " ")
		}
		switch field {
		case "event":
			eventType = value
		case "data":
			if hasData {
				data.WriteByte('\n')
			}
			if maxBytes > 0 && data.Len()+len(value) > maxBytes {
				return nil, runtime.ClassifiedError{Class: "IOError", Message: fmt.Sprintf("server-sent event data exceeds %d bytes", maxBytes)}
			}
			data.WriteString(value)
			hasData = true
		case "id":
			if !strings.Contains(value, "\x00") {
				*lastID = value
			}
		}
	}
}

func defaultSSEType(t string) string {
	if t == "" {
		return "message"
	}
	return t
}

type awsEvent struct {
	headers runtime.Dict
	payload []byte
}

// AWS event-stream framing: prelude (total length, headers length, prelude CRC), headers, payload, message CRC.
const awsPreludeLen = 12

const awsMaxMessageBytes = 16 << 20

var awsFixedHeaderSizes = map[byte]int{2: 1, 3: 2, 4: 4, 5: 8, 8: 8, 9: 16}

// readAWSEvent decodes the next AWS event-stream message, or returns nil at a clean end of stream.
func readAWSEvent(r *bufio.Reader) (*awsEvent, error) {
	prelude := make([]byte, awsPreludeLen)
	n, err := io.ReadFull(r, prelude)
	if n == 0 && errors.Is(err, io.EOF) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("aws event stream: truncated prelude: %w", err)
	}
	total := binary.BigEndian.Uint32(prelude[0:4])
	headersLen := binary.BigEndian.Uint32(prelude[4:8])
	if crc32.ChecksumIEEE(prelude[0:8]) != binary.BigEndian.Uint32(prelude[8:12]) {
		return nil, fmt.Errorf("aws event stream: prelude checksum mismatch")
	}
	if total < awsPreludeLen+4 || total > awsMaxMessageBytes || headersLen > total-awsPreludeLen-4 {
		return nil, fmt.Errorf("aws event stream: invalid message length %d (headers %d)", total, headersLen)
	}
	rest := make([]byte, total-awsPreludeLen)
	if _, err := io.ReadFull(r, rest); err != nil {
		return nil, fmt.Errorf("aws event stream: truncated message: %w", err)
	}
	body := rest[:len(rest)-4]
	crc := crc32.NewIEEE()
	crc.Write(prelude)
	crc.Write(body)
	if crc.Sum32() != binary.BigEndian.Uint32(rest[len(rest)-4:]) {
		return nil, fmt.Errorf("aws event stream: message checksum mismatch")
	}
	headers, err := decodeAWSHeaders(body[:headersLen])
	if err != nil {
		return nil, err
	}
	return &awsEvent{headers: headers, payload: append([]byte(nil), body[headersLen:]...)}, nil
}

func decodeAWSHeaders(b []byte) (runtime.Dict, error) {
	var pairs []any
	short := fmt.Errorf("aws event stream: truncated header")
	for len(b) > 0 {
		nameLen := int(b[0])
		if len(b) < 2+nameLen {
			return runtime.Dict{}, short
		}
		name := string(b[1 : 1+nameLen])
		kind := b[1+nameLen]
		b = b[2+nameLen:]
		var value runtime.Value
		if size, ok := awsFixedHeaderSizes[kind]; ok && len(b) < size {
			return runtime.Dict{}, short
		}
		switch kind {
		case 0, 1:
			value = runtime.Bool{Value: kind == 0}
		case 2:
			value = runtime.NewInt64(int64(int8(b[0])))
			b = b[1:]
		case 3:
			value = runtime.NewInt64(int64(int16(binary.BigEndian.Uint16(b))))
			b = b[2:]
		case 4:
			value = runtime.NewInt64(int64(int32(binary.BigEndian.Uint32(b))))
			b = b[4:]
		case 5, 8:
			value = runtime.NewInt64(int64(binary.BigEndian.Uint64(b)))
			b = b[8:]
		case 6, 7:
			if len(b) < 2 || len(b) < 2+int(binary.BigEndian.Uint16(b)) {
				return runtime.Dict{}, short
			}
			size := int(binary.BigEndian.Uint16(b))
			raw := b[2 : 2+size]
			if kind == 6 {
				value = runtime.Bytes{Value: append([]byte(nil), raw...)}
			} else {
				value = runtime.String{Value: string(raw)}
			}
			b = b[2+size:]
		case 9:
			u := hex.EncodeToString(b[:16])
			value = runtime.String{Value: u[0:8] + "-" + u[8:12] + "-" + u[12:16] + "-" + u[16:20] + "-" + u[20:32]}
			b = b[16:]
		default:
			return runtime.Dict{}, fmt.Errorf("aws event stream: unknown header type %d", kind)
		}
		pairs = append(pairs, name, value)
	}
	return orderedDict(pairs...), nil
}
