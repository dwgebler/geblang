package evaluator

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"strings"
	"testing"
)

func TestReadSSEEvent_FollowsTheEventStreamFormat(t *testing.T) {
	stream := ": comment\n" +
		"event: start\nid: 1\ndata: first\n\n" +
		"data: line one\ndata:line two\n\n" +
		"\n\n" +
		"retry: 100\nevent: end\ndata\n\n" +
		"data: unterminated"
	r := bufio.NewReader(strings.NewReader(stream))
	lastID := ""

	var got []sseEvent
	for {
		ev, err := readSSEEvent(r, &lastID, 0)
		if err != nil {
			t.Fatal(err)
		}
		if ev == nil {
			break
		}
		got = append(got, *ev)
	}

	want := []sseEvent{
		{event: "start", data: "first", id: "1"},
		{event: "message", data: "line one\nline two", id: "1"},
		{event: "end", data: "", id: "1"},
		{event: "message", data: "unterminated", id: "1"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d events %+v, want %+v", len(got), got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("event %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestReadSSEEvent_HandlesCRLFLineEndings(t *testing.T) {
	r := bufio.NewReader(strings.NewReader("event: ping\r\ndata: {}\r\n\r\n"))
	lastID := ""

	ev, err := readSSEEvent(r, &lastID, 0)

	if err != nil || ev == nil || ev.event != "ping" || ev.data != "{}" {
		t.Fatalf("got %+v, %v", ev, err)
	}
}

func awsFrame(headers []byte, payload []byte) []byte {
	total := uint32(12 + len(headers) + len(payload) + 4)
	var buf bytes.Buffer
	_ = binary.Write(&buf, binary.BigEndian, total)
	_ = binary.Write(&buf, binary.BigEndian, uint32(len(headers)))
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(buf.Bytes()))
	buf.Write(headers)
	buf.Write(payload)
	_ = binary.Write(&buf, binary.BigEndian, crc32.ChecksumIEEE(buf.Bytes()))
	return buf.Bytes()
}

func awsStringHeader(name, value string) []byte {
	out := []byte{byte(len(name))}
	out = append(out, name...)
	out = append(out, 7)
	out = binary.BigEndian.AppendUint16(out, uint16(len(value)))
	return append(out, value...)
}

func TestReadAWSEvent_DecodesHeadersAndPayloadThenEnds(t *testing.T) {
	headers := append(awsStringHeader(":event-type", "chunk"), awsStringHeader(":message-type", "event")...)
	headers = append(headers, 5, 'c', 'o', 'u', 'n', 't', 4, 0, 0, 0, 42)
	headers = append(headers, 4, 'f', 'l', 'a', 'g', 0)
	stream := append(awsFrame(headers, []byte(`{"bytes":"eyJ9"}`)), awsFrame(nil, nil)...)
	r := bufio.NewReader(bytes.NewReader(stream))

	first, err := readAWSEvent(r)
	if err != nil {
		t.Fatal(err)
	}
	second, err := readAWSEvent(r)
	if err != nil {
		t.Fatal(err)
	}
	end, err := readAWSEvent(r)

	if err != nil || end != nil {
		t.Fatalf("want clean end, got %+v %v", end, err)
	}
	if string(first.payload) != `{"bytes":"eyJ9"}` || len(second.payload) != 0 {
		t.Fatalf("payloads %q %q", first.payload, second.payload)
	}
	if got := first.headers.Inspect(); got != `{":event-type": "chunk", ":message-type": "event", "count": 42, "flag": true}` {
		t.Fatalf("headers %s", got)
	}
}

func TestReadAWSEvent_RejectsCorruptOrTruncatedFrames(t *testing.T) {
	good := awsFrame(awsStringHeader(":event-type", "chunk"), []byte("x"))
	badPrelude := append([]byte(nil), good...)
	badPrelude[9] ^= 0xff
	badMessage := append([]byte(nil), good...)
	badMessage[len(badMessage)-5] ^= 0xff
	cases := map[string][]byte{
		"prelude crc": badPrelude,
		"message crc": badMessage,
		"truncated":   good[:len(good)-3],
		"short":       good[:5],
	}
	for name, frame := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := readAWSEvent(bufio.NewReader(bytes.NewReader(frame)))

			if err == nil {
				t.Fatalf("expected an error")
			}
		})
	}
}
