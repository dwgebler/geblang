package evaluator

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

type smtpMessage struct {
	from        string
	to          []string
	cc          []string
	bcc         []string
	replyTo     string
	subject     string
	text        string
	html        string
	headers     map[string][]string
	attachments []smtpAttachment
}

type smtpAttachment struct {
	filename    string
	contentType string
	content     []byte
	inline      bool
	contentID   string
}

type smtpConfig struct {
	host               string
	port               int
	username           string
	password           string
	from               string
	hello              string
	implicitTLS        bool
	startTLS           bool
	requireTLS         bool
	insecureSkipVerify bool
	minTLSVersion      uint16
	timeout            time.Duration
}

var (
	smtpConfigKeys     = []string{"host", "port", "username", "password", "from", "hello", "tls", "startTLS", "insecureSkipVerify", "timeoutMs", "requireTLS"}
	smtpMessageKeys    = []string{"from", "replyTo", "subject", "text", "html", "to", "cc", "bcc", "headers", "attachments"}
	smtpAttachmentKeys = []string{"filename", "contentType", "inline", "contentId", "contentID", "path", "content"}
)

const (
	defaultSMTPTimeoutMs = 30000
	maxSMTPReplyBytes    = 1 << 20
)

func smtpMessageBuiltin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects a message dict", call.Callee.String())
	}
	message, err := smtpMessageFromValue(args[0])
	if err != nil {
		return nil, smtpLabelled(call.Callee.String(), err)
	}
	data, err := buildSMTPMessage(message)
	if err != nil {
		return nil, smtpLabelled(call.Callee.String(), err)
	}
	return runtime.String{Value: string(data)}, nil
}

func smtpSendBuiltin(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
	if len(args) != 2 {
		return nil, fmt.Errorf("%s expects config and message dicts", call.Callee.String())
	}
	config, err := smtpConfigFromValue(args[0])
	if err != nil {
		return nil, smtpLabelled(call.Callee.String(), err)
	}
	message, err := smtpMessageFromValue(args[1])
	if err != nil {
		return nil, smtpLabelled(call.Callee.String(), err)
	}
	if message.from == "" {
		message.from = config.from
	}
	if message.from == "" {
		return nil, fmt.Errorf("%s message.from or config.from is required", call.Callee.String())
	}
	data, err := buildSMTPMessage(message)
	if err != nil {
		return nil, smtpLabelled(call.Callee.String(), err)
	}
	recipients := append(append([]string{}, message.to...), message.cc...)
	recipients = append(recipients, message.bcc...)
	if len(recipients) == 0 {
		return nil, fmt.Errorf("%s message must include to, cc, or bcc recipients", call.Callee.String())
	}
	envelopeFrom, err := envelopeAddress(message.from)
	if err != nil {
		return nil, native.OptionValueError("%s from: %v", call.Callee.String(), err)
	}
	envelopeTo := make([]string, len(recipients))
	for i, recipient := range recipients {
		if envelopeTo[i], err = envelopeAddress(recipient); err != nil {
			return nil, native.OptionValueError("%s recipient: %v", call.Callee.String(), err)
		}
	}
	if err := sendSMTP(config, envelopeFrom, envelopeTo, data); err != nil {
		return nil, smtpSendError(call.Callee.String(), err)
	}
	entries := map[string]runtime.DictEntry{}
	putDict(entries, "ok", runtime.Bool{Value: true})
	putDict(entries, "recipients", runtime.SmallInt{Value: int64(len(recipients))})
	return runtime.DictFromEntries(entries, nil), nil
}

// smtpLabelled prefixes the function name and keeps the error's class.
func smtpLabelled(label string, err error) error {
	var typed runtime.TypedError
	if errors.As(err, &typed) {
		return runtime.ClassifiedError{Class: typed.ErrorClass(), Message: label + " " + err.Error()}
	}
	return fmt.Errorf("%s %v", label, err)
}

// envelopeAddress reduces "Name <addr>" to the bare address SMTP commands require.
func envelopeAddress(address string) (string, error) {
	parsed, err := mail.ParseAddress(address)
	if err != nil {
		return "", err
	}
	return parsed.Address, nil
}

func smtpConfigFromValue(value runtime.Value) (smtpConfig, error) {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return smtpConfig{}, native.OptionValueError("config must be dict")
	}
	if err := native.CheckOptionKeys(dict, "config", smtpConfigKeys); err != nil {
		return smtpConfig{}, err
	}
	config := smtpConfig{port: 587, startTLS: true}
	if hostValue, found := dictField(dict, "host"); found {
		host, ok := hostValue.(runtime.String)
		if !ok {
			return smtpConfig{}, native.OptionValueError("config.host must be a string")
		}
		config.host = host.Value
	}
	if config.host == "" {
		return smtpConfig{}, fmt.Errorf("config.host is required")
	}
	if portValue, ok := dictField(dict, "port"); ok {
		port, err := intField(portValue, "config.port")
		if err != nil {
			return smtpConfig{}, native.OptionValueError("%s", err.Error())
		}
		config.port = port
	}
	for _, field := range []struct {
		key    string
		target *string
	}{{"username", &config.username}, {"password", &config.password}, {"from", &config.from}, {"hello", &config.hello}} {
		value, _, err := optionString(dict, field.key, "config."+field.key)
		if err != nil {
			return smtpConfig{}, err
		}
		*field.target = value
	}
	implicitTLS, implicitVersion, err := smtpTLSMode(dict, "tls", false)
	if err != nil {
		return smtpConfig{}, err
	}
	startTLS, startVersion, err := smtpTLSMode(dict, "startTLS", true)
	if err != nil {
		return smtpConfig{}, err
	}
	config.implicitTLS, config.startTLS, config.minTLSVersion = implicitTLS, startTLS, startVersion
	if config.implicitTLS {
		config.minTLSVersion = implicitVersion
		if _, hasStartTLS := dictField(dict, "startTLS"); !hasStartTLS {
			config.startTLS = false
		}
	}
	if config.insecureSkipVerify, _, err = optionBool(dict, "insecureSkipVerify", "config.insecureSkipVerify"); err != nil {
		return smtpConfig{}, err
	}
	timeoutMs := int64(defaultSMTPTimeoutMs)
	if value, found := dictField(dict, "timeoutMs"); found {
		n, ok := toInt64(value)
		if !ok || n < 0 {
			return smtpConfig{}, native.OptionValueError("config.timeoutMs must be a non-negative int")
		}
		timeoutMs = n
	}
	config.timeout = time.Duration(timeoutMs) * time.Millisecond
	config.requireTLS = true
	if value, found := dictField(dict, "requireTLS"); found {
		flag, ok := value.(runtime.Bool)
		if !ok {
			return smtpConfig{}, native.OptionValueError("config.requireTLS must be bool")
		}
		config.requireTLS = flag.Value
	}
	return config, nil
}

func smtpMessageFromValue(value runtime.Value) (smtpMessage, error) {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return smtpMessage{}, native.OptionValueError("message must be dict")
	}
	if err := native.CheckOptionKeys(dict, "message", smtpMessageKeys); err != nil {
		return smtpMessage{}, err
	}
	message := smtpMessage{headers: map[string][]string{}}
	for _, field := range []struct {
		key    string
		target *string
	}{{"from", &message.from}, {"replyTo", &message.replyTo}, {"subject", &message.subject}, {"text", &message.text}, {"html", &message.html}} {
		value, _, err := optionString(dict, field.key, "message."+field.key)
		if err != nil {
			return smtpMessage{}, err
		}
		*field.target = value
	}
	var err error
	message.to, err = addressListField(dict, "to")
	if err != nil {
		return smtpMessage{}, err
	}
	message.cc, err = addressListField(dict, "cc")
	if err != nil {
		return smtpMessage{}, err
	}
	message.bcc, err = addressListField(dict, "bcc")
	if err != nil {
		return smtpMessage{}, err
	}
	if headersValue, ok := dictField(dict, "headers"); ok {
		message.headers, err = smtpHeaderMap(headersValue)
		if err != nil {
			return smtpMessage{}, err
		}
	}
	if attachmentsValue, ok := dictField(dict, "attachments"); ok {
		attachments, err := smtpAttachmentsFromValue(attachmentsValue)
		if err != nil {
			return smtpMessage{}, err
		}
		message.attachments = attachments
	}
	if message.text == "" && message.html == "" && len(message.attachments) == 0 {
		return smtpMessage{}, fmt.Errorf("message must include text, html, or attachments")
	}
	return message, nil
}

func buildSMTPMessage(message smtpMessage) ([]byte, error) {
	if message.from != "" {
		if err := validateAddressList("from", []string{message.from}); err != nil {
			return nil, err
		}
	}
	if message.replyTo != "" {
		if err := validateAddressList("replyTo", []string{message.replyTo}); err != nil {
			return nil, err
		}
	}
	if err := validateAddressList("to", message.to); err != nil {
		return nil, err
	}
	if err := validateAddressList("cc", message.cc); err != nil {
		return nil, err
	}
	if err := validateAddressList("bcc", message.bcc); err != nil {
		return nil, err
	}
	var body bytes.Buffer
	headers := textproto.MIMEHeader{}
	if message.from != "" {
		headers.Set("From", message.from)
	}
	if len(message.to) > 0 {
		headers.Set("To", strings.Join(message.to, ", "))
	}
	if len(message.cc) > 0 {
		headers.Set("Cc", strings.Join(message.cc, ", "))
	}
	if message.replyTo != "" {
		headers.Set("Reply-To", message.replyTo)
	}
	headers.Set("Subject", mime.QEncoding.Encode("utf-8", sanitizeHeaderValue(message.subject)))
	headers.Set("Date", time.Now().Format(time.RFC1123Z))
	headers.Set("MIME-Version", "1.0")
	for key, values := range message.headers {
		if !validHeaderName(key) {
			return nil, native.OptionValueError("invalid header name %q", key)
		}
		canonical := textproto.CanonicalMIMEHeaderKey(key)
		if reservedSMTPHeader(canonical) {
			continue
		}
		for _, value := range values {
			headers.Add(canonical, sanitizeHeaderValue(value))
		}
	}
	if len(message.attachments) > 0 {
		writer := multipart.NewWriter(&body)
		headers.Set("Content-Type", "multipart/mixed; boundary="+writer.Boundary())
		writeHeaders(&body, headers)
		if err := writeBodyPart(writer, message.text, message.html); err != nil {
			return nil, err
		}
		for _, attachment := range message.attachments {
			if err := writeAttachmentPart(writer, attachment); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		return body.Bytes(), nil
	}
	if message.text != "" && message.html != "" {
		writer := multipart.NewWriter(&body)
		headers.Set("Content-Type", "multipart/alternative; boundary="+writer.Boundary())
		writeHeaders(&body, headers)
		if err := writeTextPart(writer, "text/plain; charset=utf-8", message.text); err != nil {
			return nil, err
		}
		if err := writeTextPart(writer, "text/html; charset=utf-8", message.html); err != nil {
			return nil, err
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		return body.Bytes(), nil
	}
	if message.html != "" {
		headers.Set("Content-Type", "text/html; charset=utf-8")
	} else {
		headers.Set("Content-Type", "text/plain; charset=utf-8")
	}
	headers.Set("Content-Transfer-Encoding", "quoted-printable")
	writeHeaders(&body, headers)
	qp := quotedPrintableWriter{Writer: quotedprintable.NewWriter(&body)}
	if message.html != "" {
		_, _ = qp.Write([]byte(message.html))
	} else {
		_, _ = qp.Write([]byte(message.text))
	}
	_ = qp.Close()
	return body.Bytes(), nil
}

func writeBodyPart(writer *multipart.Writer, text, html string) error {
	if text != "" && html != "" {
		var nested bytes.Buffer
		alt := multipart.NewWriter(&nested)
		if err := writeTextPart(alt, "text/plain; charset=utf-8", text); err != nil {
			return err
		}
		if err := writeTextPart(alt, "text/html; charset=utf-8", html); err != nil {
			return err
		}
		if err := alt.Close(); err != nil {
			return err
		}
		header := textproto.MIMEHeader{}
		header.Set("Content-Type", "multipart/alternative; boundary="+alt.Boundary())
		part, err := writer.CreatePart(header)
		if err != nil {
			return err
		}
		_, err = part.Write(nested.Bytes())
		return err
	}
	if html != "" {
		return writeTextPart(writer, "text/html; charset=utf-8", html)
	}
	return writeTextPart(writer, "text/plain; charset=utf-8", text)
}

func writeTextPart(writer *multipart.Writer, contentType, text string) error {
	header := textproto.MIMEHeader{}
	header.Set("Content-Type", contentType)
	header.Set("Content-Transfer-Encoding", "quoted-printable")
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	qp := quotedPrintableWriter{Writer: quotedprintable.NewWriter(part)}
	if _, err := qp.Write([]byte(text)); err != nil {
		return err
	}
	return qp.Close()
}

func writeAttachmentPart(writer *multipart.Writer, attachment smtpAttachment) error {
	header := textproto.MIMEHeader{}
	contentType := attachment.contentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header.Set("Content-Type", contentType+"; name="+quoteMIMEParam(attachment.filename))
	header.Set("Content-Transfer-Encoding", "base64")
	disposition := "attachment"
	if attachment.inline {
		disposition = "inline"
	}
	header.Set("Content-Disposition", disposition+"; filename="+quoteMIMEParam(attachment.filename))
	if attachment.contentID != "" {
		header.Set("Content-ID", "<"+sanitizeHeaderValue(strings.Trim(attachment.contentID, "<>"))+">")
	}
	part, err := writer.CreatePart(header)
	if err != nil {
		return err
	}
	encoder := base64.NewEncoder(base64.StdEncoding, newBase64LineWriter(part))
	if _, err := encoder.Write(attachment.content); err != nil {
		return err
	}
	return encoder.Close()
}

func sendSMTP(config smtpConfig, from string, recipients []string, data []byte) error {
	addr := net.JoinHostPort(config.host, strconv.Itoa(config.port))
	dialer := &net.Dialer{Timeout: config.timeout}
	var conn net.Conn
	var err error
	if config.implicitTLS {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, smtpTLSConfig(config))
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return err
	}
	if config.timeout > 0 {
		_ = conn.SetDeadline(time.Now().Add(config.timeout))
	}
	client, err := smtp.NewClient(&smtpReplyLimitConn{Conn: conn}, config.host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	return sendSMTPWithClient(client, config, from, recipients, data)
}

var errSMTPReplyTooLarge = runtime.ClassifiedError{Class: "IOError", Message: fmt.Sprintf("server reply exceeds %d bytes", maxSMTPReplyBytes)}

// smtpReplyLimitConn caps the bytes read between client writes, so each server reply is bounded.
type smtpReplyLimitConn struct {
	net.Conn
	read int
}

func (c *smtpReplyLimitConn) Read(p []byte) (int, error) {
	if c.read >= maxSMTPReplyBytes {
		return 0, errSMTPReplyTooLarge
	}
	if room := maxSMTPReplyBytes - c.read; len(p) > room {
		p = p[:room]
	}
	n, err := c.Conn.Read(p)
	c.read += n
	return n, err
}

func (c *smtpReplyLimitConn) Write(p []byte) (int, error) {
	c.read = 0
	return c.Conn.Write(p)
}

// smtpSendError keeps the IOError and TimeoutError classes that callers catch.
func smtpSendError(label string, err error) error {
	switch class := runtime.RecoverableErrorClass(err); class {
	case "IOError", "TimeoutError", "TlsError":
		var classified runtime.ClassifiedError
		if errors.As(err, &classified) {
			return runtime.ClassifiedError{Class: class, Message: label + " " + classified.Message}
		}
		return runtime.ClassifiedError{Class: class, Message: label + " " + err.Error()}
	}
	// The server closing the connection mid-dialogue surfaces as a bare EOF.
	if errors.Is(err, io.EOF) {
		return runtime.ClassifiedError{Class: "IOError", Message: label + " " + err.Error()}
	}
	return fmt.Errorf("%s %v", label, err)
}

func sendSMTPWithClient(client *smtp.Client, config smtpConfig, from string, recipients []string, data []byte) error {
	defer client.Close()
	if config.hello != "" {
		if err := client.Hello(config.hello); err != nil {
			return err
		}
	}
	encrypted := config.implicitTLS
	if config.startTLS && !encrypted {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(smtpTLSConfig(config)); err != nil {
				return err
			}
			encrypted = true
		}
	}
	if !encrypted && config.requireTLS && !smtpLoopbackHost(config.host) {
		return fmt.Errorf("SMTP connection to %s is not encrypted (the server offers no STARTTLS, or TLS is turned off); set requireTLS: false to send in plain text", config.host)
	}
	if config.username != "" || config.password != "" {
		auth := smtp.PlainAuth("", config.username, config.password, config.host)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	for _, recipient := range recipients {
		if err := client.Rcpt(recipient); err != nil {
			return err
		}
	}
	writer, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := writer.Write(data); err != nil {
		_ = writer.Close()
		return err
	}
	if err := writer.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func smtpTLSConfig(config smtpConfig) *tls.Config {
	return &tls.Config{ServerName: config.host, InsecureSkipVerify: config.insecureSkipVerify, MinVersion: config.minTLSVersion} //nolint:gosec
}

// smtpTLSMode reads a bool, or a dict that turns the mode on and may set minVersion.
func smtpTLSMode(dict runtime.Dict, key string, fallback bool) (bool, uint16, error) {
	value, ok := dictField(dict, key)
	if !ok {
		return fallback, 0, nil
	}
	switch v := value.(type) {
	case runtime.Bool:
		return v.Value, 0, nil
	case runtime.Dict:
		if err := native.CheckOptionKeys(v, "config."+key, []string{"minVersion"}); err != nil {
			return false, 0, err
		}
		version, _, err := tlsMinVersionOption(v, "config."+key)
		if err != nil {
			return false, 0, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("config.%s.minVersion must be \"1.2\" or \"1.3\"", key)}
		}
		return true, version, nil
	}
	return false, 0, native.OptionValueError("config.%s must be bool or dict", key)
}

func addressListField(dict runtime.Dict, key string) ([]string, error) {
	value, ok := dictField(dict, key)
	if !ok {
		return nil, nil
	}
	switch value := value.(type) {
	case runtime.String:
		return []string{value.Value}, nil
	case *runtime.List:
		out := make([]string, 0, len(value.Elements))
		for _, item := range value.Elements {
			text, ok := item.(runtime.String)
			if !ok {
				return nil, native.OptionValueError("message.%s entries must be strings", key)
			}
			out = append(out, text.Value)
		}
		return out, nil
	default:
		return nil, native.OptionValueError("message.%s must be string or list<string>", key)
	}
}

func validateAddressList(label string, addresses []string) error {
	for _, address := range addresses {
		// An address comment may hold a line break that would start a new header.
		if strings.ContainsAny(address, "\r\n") {
			return native.OptionValueError("invalid %s address %q: contains a line break", label, address)
		}
		if _, err := mail.ParseAddress(address); err != nil {
			return native.OptionValueError("invalid %s address %q: %v", label, address, err)
		}
	}
	return nil
}

func smtpHeaderMap(value runtime.Value) (map[string][]string, error) {
	dict, ok := value.(runtime.Dict)
	if !ok {
		return nil, native.OptionValueError("message.headers must be dict")
	}
	out := map[string][]string{}
	for _, entry := range dict.ForEachEntry {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			return nil, native.OptionValueError("message.headers keys must be strings")
		}
		switch value := entry.Value.(type) {
		case runtime.String:
			out[key.Value] = []string{value.Value}
		case *runtime.List:
			values := make([]string, 0, len(value.Elements))
			for _, item := range value.Elements {
				text, ok := item.(runtime.String)
				if !ok {
					return nil, native.OptionValueError("message.headers list values must be strings")
				}
				values = append(values, text.Value)
			}
			out[key.Value] = values
		default:
			return nil, native.OptionValueError("message.headers values must be strings or list<string>")
		}
	}
	return out, nil
}

func smtpAttachmentsFromValue(value runtime.Value) ([]smtpAttachment, error) {
	list, ok := value.(*runtime.List)
	if !ok {
		return nil, native.OptionValueError("message.attachments must be list<dict>")
	}
	out := make([]smtpAttachment, 0, len(list.Elements))
	for _, item := range list.Elements {
		dict, ok := item.(runtime.Dict)
		if !ok {
			return nil, native.OptionValueError("message.attachments entries must be dict")
		}
		attachment, err := smtpAttachmentFromDict(dict)
		if err != nil {
			return nil, err
		}
		out = append(out, attachment)
	}
	return out, nil
}

func smtpAttachmentFromDict(dict runtime.Dict) (smtpAttachment, error) {
	if err := native.CheckOptionKeys(dict, "attachment", smtpAttachmentKeys); err != nil {
		return smtpAttachment{}, err
	}
	var attachment smtpAttachment
	var err error
	if attachment.filename, _, err = optionString(dict, "filename", "attachment.filename"); err != nil {
		return smtpAttachment{}, err
	}
	contentType, _, err := optionString(dict, "contentType", "attachment.contentType")
	if err != nil {
		return smtpAttachment{}, err
	}
	if contentType != "" {
		mediaType, params, err := mime.ParseMediaType(contentType)
		if err != nil {
			return smtpAttachment{}, native.OptionValueError("attachment contentType %q is not a valid media type", contentType)
		}
		delete(params, "name")
		attachment.contentType = mime.FormatMediaType(mediaType, params)
	}
	if attachment.inline, _, err = optionBool(dict, "inline", "attachment.inline"); err != nil {
		return smtpAttachment{}, err
	}
	if attachment.contentID, _, err = optionString(dict, "contentId", "attachment.contentId"); err != nil {
		return smtpAttachment{}, err
	}
	if attachment.contentID == "" {
		if attachment.contentID, _, err = optionString(dict, "contentID", "attachment.contentID"); err != nil {
			return smtpAttachment{}, err
		}
	}
	path, _, err := optionString(dict, "path", "attachment.path")
	if err != nil {
		return smtpAttachment{}, err
	}
	if path != "" {
		if err := native.RequireRestrictGroup(native.GroupFS, "attachment.path"); err != nil {
			return smtpAttachment{}, err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return smtpAttachment{}, err
		}
		attachment.content = data
		if attachment.filename == "" {
			attachment.filename = filepath.Base(path)
		}
	} else if content, ok := dictField(dict, "content"); ok {
		switch content := content.(type) {
		case runtime.Bytes:
			attachment.content = append([]byte(nil), content.Value...)
		case runtime.String:
			attachment.content = []byte(content.Value)
		default:
			return smtpAttachment{}, native.OptionValueError("attachment.content must be bytes or string")
		}
	} else {
		return smtpAttachment{}, fmt.Errorf("attachment requires path or content")
	}
	if attachment.filename == "" {
		return smtpAttachment{}, fmt.Errorf("attachment.filename is required when content is used directly")
	}
	return attachment, nil
}

func intField(value runtime.Value, label string) (int, error) {
	if _, ok := native.IntValueToBigInt(value); !ok {
		return 0, fmt.Errorf("%s must be int", label)
	}
	n, ok := native.AsInt64(value)
	if !ok {
		return 0, fmt.Errorf("%s is out of range", label)
	}
	return int(n), nil
}

func reservedSMTPHeader(key string) bool {
	switch strings.ToLower(key) {
	case "from", "to", "cc", "bcc", "reply-to", "subject", "date", "mime-version", "content-type", "content-transfer-encoding":
		return true
	default:
		return false
	}
}

// validHeaderName reports an RFC 5322 field name: printable ASCII without a colon.
func validHeaderName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		if name[i] < 33 || name[i] > 126 || name[i] == ':' {
			return false
		}
	}
	return true
}

func sanitizeHeaderValue(value string) string {
	value = strings.ReplaceAll(value, "\r", " ")
	value = strings.ReplaceAll(value, "\n", " ")
	return strings.TrimSpace(value)
}

func writeHeaders(buf *bytes.Buffer, headers textproto.MIMEHeader) {
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		for _, value := range headers[key] {
			buf.WriteString(key)
			buf.WriteString(": ")
			buf.WriteString(value)
			buf.WriteString("\r\n")
		}
	}
	buf.WriteString("\r\n")
}

func quoteMIMEParam(value string) string {
	return strconv.Quote(sanitizeHeaderValue(value))
}

type base64LineWriter struct {
	w    io.Writer
	line int
}

func newBase64LineWriter(w io.Writer) *base64LineWriter {
	return &base64LineWriter{w: w}
}

func (w *base64LineWriter) Write(data []byte) (int, error) {
	written := 0
	for _, b := range data {
		if w.line == 76 {
			if _, err := w.w.Write([]byte("\r\n")); err != nil {
				return written, err
			}
			w.line = 0
		}
		if _, err := w.w.Write([]byte{b}); err != nil {
			return written, err
		}
		w.line++
		written++
	}
	return written, nil
}

type quotedPrintableWriter struct {
	*quotedprintable.Writer
}

func (w quotedPrintableWriter) Write(data []byte) (int, error) {
	return w.Writer.Write(data)
}

func (w quotedPrintableWriter) Close() error {
	return w.Writer.Close()
}

func smtpLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
