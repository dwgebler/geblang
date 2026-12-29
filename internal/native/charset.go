package native

import (
	"bytes"
	"errors"
	"io"
	"mime"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/htmlindex"
	"golang.org/x/text/transform"

	"geblang/internal/runtime"
)

const utf8Charset = "utf-8"

var byteOrderMarks = []struct{ charset, mark string }{
	{utf8Charset, "\xef\xbb\xbf"},
	{"utf-16le", "\xff\xfe"},
	{"utf-16be", "\xfe\xff"},
}

// charsetName resolves a WHATWG label to its canonical name; ok is false for a label nobody knows.
func charsetName(label string) (string, bool) {
	enc, err := htmlindex.Get(label)
	if err != nil {
		return "", false
	}
	name, err := htmlindex.Name(enc)
	return name, err == nil
}

func charsetEncoding(name string) encoding.Encoding {
	enc, err := htmlindex.Get(name)
	if err != nil {
		return encoding.Nop
	}
	return enc
}

// BOMCharset names the character set a leading byte order mark selects, and the mark's length.
func BOMCharset(data []byte) (string, int) {
	for _, bom := range byteOrderMarks {
		if bytes.HasPrefix(data, []byte(bom.mark)) {
			return bom.charset, len(bom.mark)
		}
	}
	return "", 0
}

// ContentTypeCharset returns the known character set a Content-Type value declares, or "".
func ContentTypeCharset(contentType string) string {
	_, params, err := mime.ParseMediaType(contentType)
	label := params["charset"]
	if err != nil {
		// Servers send parameters mime rejects; a readable charset among them still counts.
		for _, part := range strings.Split(contentType, ";")[1:] {
			if name, value, ok := strings.Cut(part, "="); ok && strings.EqualFold(strings.TrimSpace(name), "charset") {
				label = strings.Trim(strings.TrimSpace(value), `"'`)
				break
			}
		}
	}
	name, _ := charsetName(label)
	return name
}

// ReceivedCharset is the character set received bytes need decoding with, or "" when they can be read as they are.
func ReceivedCharset(data []byte, contentType string) string {
	if name, _ := BOMCharset(data); name != "" {
		return name
	}
	name := ContentTypeCharset(contentType)
	if name == utf8Charset && utf8.Valid(data) {
		return ""
	}
	return name
}

// DecodeReceived decodes received bytes, removing a byte order mark and replacing what the character set cannot hold.
func DecodeReceived(data []byte, charset string) string {
	if name, size := BOMCharset(data); size > 0 {
		charset, data = name, data[size:]
	}
	if charset == "" {
		return string(data)
	}
	return DecodeCharset(data, charset)
}

// NewReceivedReader decodes a streamed body whose byte order mark is already removed.
func NewReceivedReader(r io.Reader, charset string) io.Reader {
	return transform.NewReader(r, charsetEncoding(charset).NewDecoder())
}

// DecodeCharset decodes bytes in a known character set, replacing what it cannot hold.
func DecodeCharset(data []byte, charset string) string {
	return decodeReplacing(data, charsetEncoding(charset))
}

func decodeReplacing(data []byte, enc encoding.Encoding) string {
	out, _, err := transform.Bytes(enc.NewDecoder(), data)
	if err != nil {
		return strings.ToValidUTF8(string(data), string(utf8.RuneError))
	}
	return string(out)
}

// HTMLCharset picks a document's character set in browser order: byte order mark, header, meta, then a guess.
func HTMLCharset(data []byte, contentType string) string {
	if name, _ := BOMCharset(data); name != "" {
		return name
	}
	if name := ContentTypeCharset(contentType); name != "" {
		return name
	}
	if name := metaCharset(data[:min(len(data), 1024)]); name != "" {
		return name
	}
	if utf8.Valid(data) {
		return utf8Charset
	}
	return "windows-1252"
}

func metaCharset(head []byte) string {
	tokens := html.NewTokenizer(bytes.NewReader(head))
	for {
		kind := tokens.Next()
		if kind == html.ErrorToken {
			return ""
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokens.Token()
		if token.Data != "meta" {
			continue
		}
		var declared, equiv, content string
		for _, attr := range token.Attr {
			switch attr.Key {
			case "charset":
				declared = attr.Val
			case "http-equiv":
				equiv = attr.Val
			case "content":
				content = attr.Val
			}
		}
		name, _ := charsetName(declared)
		if name == "" && strings.EqualFold(strings.TrimSpace(equiv), "content-type") {
			name = metaContentCharset(content)
		}
		switch name {
		case "":
			continue
		case "utf-16le", "utf-16be":
			// A declaration readable as ASCII cannot be UTF-16; the standard reads it as UTF-8.
			return utf8Charset
		case "x-user-defined":
			return "windows-1252"
		}
		return name
	}
}

// metaContentCharset follows the HTML standard's extraction rule, which finds charset= anywhere in the value.
func metaContentCharset(content string) string {
	const key = "charset"
	for rest := content; ; {
		at := strings.Index(asciiLower(rest), key)
		if at < 0 {
			return ""
		}
		rest = strings.TrimLeft(rest[at+len(key):], htmlSpace)
		value, found := strings.CutPrefix(rest, "=")
		if !found {
			continue
		}
		value = strings.TrimLeft(value, htmlSpace)
		if value != "" && (value[0] == '"' || value[0] == '\'') {
			end := strings.IndexByte(value[1:], value[0])
			if end < 0 {
				return ""
			}
			value = value[1 : end+1]
		} else if end := strings.IndexAny(value, htmlSpace+";"); end >= 0 {
			value = value[:end]
		}
		name, _ := charsetName(value)
		return name
	}
}

const htmlSpace = " \t\n\f\r"

// asciiLower keeps byte offsets, which strings.ToLower may shift.
func asciiLower(s string) string {
	return string(bytes.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, []byte(s)))
}

func registerCharsets(r *Registry) {
	r.Register("encoding", "decodeText", func(args []runtime.Value) (runtime.Value, error) {
		const label = "encoding.decodeText"
		if len(args) < 2 || len(args) > 3 {
			return nil, OptionValueError("%s expects (data, charset, opts?)", label)
		}
		data, ok := args[0].(runtime.Bytes)
		if !ok {
			return nil, OptionValueError("%s data must be bytes, got %s", label, args[0].TypeName())
		}
		name, strict, err := textCodecOptions(args, label)
		if err != nil {
			return nil, err
		}
		body, skipped := data.Value, 0
		if marked, size := BOMCharset(body); size > 0 && marked == name {
			body, skipped = body[size:], size
		}
		enc := charsetEncoding(name)
		text := decodeReplacing(body, enc)
		if strict && strings.ContainsRune(text, utf8.RuneError) {
			if at := firstInvalidByte(body, enc); at >= 0 {
				return nil, OptionValueError("%s: byte %d is not valid %s", label, at+skipped, name)
			}
		}
		return runtime.String{Value: text}, nil
	})
	r.Register("encoding", "encodeText", func(args []runtime.Value) (runtime.Value, error) {
		const label = "encoding.encodeText"
		if len(args) < 2 || len(args) > 3 {
			return nil, OptionValueError("%s expects (text, charset, opts?)", label)
		}
		text, ok := args[0].(runtime.String)
		if !ok {
			return nil, OptionValueError("%s text must be string, got %s", label, args[0].TypeName())
		}
		name, strict, err := textCodecOptions(args, label)
		if err != nil {
			return nil, err
		}
		if name == "replacement" {
			return nil, OptionValueError("%s: character set %q can only be decoded", label, args[1].(runtime.String).Value)
		}
		data, at := encodeText(text.Value, charsetEncoding(name), strict)
		if at >= 0 {
			char, _ := utf8.DecodeRuneInString(text.Value[at:])
			return nil, OptionValueError("%s: character %d (%q) has no %s form", label, utf8.RuneCountInString(text.Value[:at]), char, name)
		}
		return runtime.Bytes{Value: data}, nil
	})
}

func textCodecOptions(args []runtime.Value, label string) (charset string, strict bool, err error) {
	given, ok := args[1].(runtime.String)
	if !ok {
		return "", false, OptionValueError("%s charset must be string, got %s", label, args[1].TypeName())
	}
	charset, ok = charsetName(given.Value)
	if !ok {
		return "", false, OptionValueError("%s: unknown character set %q", label, given.Value)
	}
	if len(args) < 3 {
		return charset, false, nil
	}
	opts, ok := args[2].(runtime.Dict)
	if !ok {
		return "", false, OptionValueError("%s options must be dict", label)
	}
	if err := CheckOptionKeys(opts, label, []string{"errors"}); err != nil {
		return "", false, err
	}
	if value, found := dictLookup(opts, "errors"); found {
		mode, ok := value.(runtime.String)
		if !ok || !slices.Contains([]string{"replace", "strict"}, mode.Value) {
			return "", false, OptionValueError(`%s options.errors must be "replace" or "strict"`, label)
		}
		strict = mode.Value == "strict"
	}
	return charset, strict, nil
}

// firstInvalidByte finds the input behind the first replacement character that the input does not itself contain.
func firstInvalidByte(data []byte, enc encoding.Encoding) int {
	genuine, _ := encodeText(string(utf8.RuneError), enc, true)
	decoder := enc.NewDecoder()
	var dst [utf8.UTFMax]byte
	for pos := 0; pos < len(data); {
		// A buffer this small yields one replacement character per step, which ties it to its bytes.
		written, read, err := decoder.Transform(dst[:3], data[pos:], true)
		if written == 0 && read == 0 && errors.Is(err, transform.ErrShortDst) {
			written, read, _ = decoder.Transform(dst[:], data[pos:], true)
		}
		if at := bytes.IndexRune(dst[:written], utf8.RuneError); at >= 0 {
			if len(genuine) == 0 || !bytes.HasSuffix(data[pos:pos+read], genuine) {
				return pos + at
			}
		}
		if read == 0 {
			return pos
		}
		pos += read
	}
	return -1
}

func invalidUTF8From(src []byte, pos int) int {
	for pos < len(src) {
		r, size := utf8.DecodeRune(src[pos:])
		if r == utf8.RuneError && size == 1 {
			return pos
		}
		pos += size
	}
	return pos
}

// encodeText writes ? for a character the encoding lacks, or stops at its byte offset when strict; -1 means none.
func encodeText(text string, enc encoding.Encoding, strict bool) ([]byte, int) {
	encoder := enc.NewEncoder().Transformer
	out := make([]byte, 0, len(text)+16)
	put := func(src []byte, last bool) (int, error) {
		read := 0
		for {
			out = slices.Grow(out, 64+len(src)-read)
			written, n, err := encoder.Transform(out[len(out):cap(out)], src[read:], last)
			out = out[:len(out)+written]
			read += n
			if !errors.Is(err, transform.ErrShortDst) {
				return read, err
			}
		}
	}
	src := []byte(text)
	end := invalidUTF8From(src, 0)
	for pos := 0; ; {
		if pos > end {
			end = invalidUTF8From(src, pos)
		}
		read, err := put(src[pos:end], end == len(src))
		pos += read
		if err == nil && pos >= len(src) {
			return out, -1
		}
		if strict {
			return nil, pos
		}
		_, size := utf8.DecodeRune(src[pos:])
		pos += size
		_, _ = put([]byte("?"), pos == len(src))
		if pos == len(src) {
			return out, -1
		}
	}
}
