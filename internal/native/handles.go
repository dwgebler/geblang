package native

import "geblang/internal/runtime"

// HandleKind is an opaque resource handle type; only the engine can mint a value of one.
type HandleKind struct {
	Module string
	Name   string
}

var (
	FileHandle            = HandleKind{"io", "FileHandle"}
	DBConnectionHandle    = HandleKind{"db", "ConnectionHandle"}
	DBTransactionHandle   = HandleKind{"db", "TransactionHandle"}
	DBStatementHandle     = HandleKind{"db", "StatementHandle"}
	HTTPServerHandle      = HandleKind{"http", "ServerHandle"}
	HTTPStreamHandle      = HandleKind{"http", "StreamHandle"}
	HTTPClientHandle      = HandleKind{"http", "HttpClientHandle"}
	HTTPCookieJarHandle   = HandleKind{"http", "CookieJarHandle"}
	HTTPFetchStreamHandle = HandleKind{"http", "FetchStreamHandle"}
	HTTPResponseHandle    = HandleKind{"http", "ResponseStreamHandle"}
	WebSocketHandle       = HandleKind{"websocket", "WebSocketHandle"}
	WebAppHandle          = HandleKind{"web", "AppHandle"}
	ProcessHandle         = HandleKind{"process", "ProcessHandle"}
	SSHClientHandle       = HandleKind{"sshnative", "SshClientHandle"}
	SSHSessionHandle      = HandleKind{"sshnative", "SshSessionHandle"}
	SSHTunnelHandle       = HandleKind{"sshnative", "SshTunnelHandle"}
	ExtensionHandle       = HandleKind{"ext", "ExtensionHandle"}
	SocketHandle          = HandleKind{"net", "SocketHandle"}
	ListenerHandle        = HandleKind{"net", "ListenerHandle"}
	NetServerHandle       = HandleKind{"net", "NetServerHandle"}
	WatcherHandle         = HandleKind{"watch", "WatcherHandle"}
	SpanHandle            = HandleKind{"trace", "SpanHandle"}
	ONNXSessionHandle     = HandleKind{"onnx", "OnnxSessionHandle"}
	BrowserHandle         = HandleKind{"browser", "BrowserHandle"}
	PageHandle            = HandleKind{"browser", "PageHandle"}
	BrowserContextHandle  = HandleKind{"browser", "BrowserContextHandle"}
	AMQPConnectionHandle  = HandleKind{"amqp", "AmqpConnectionHandle"}
	AMQPChannelHandle     = HandleKind{"amqp", "AmqpChannelHandle"}
	KafkaWriterHandle     = HandleKind{"kafka", "KafkaWriterHandle"}
	KafkaReaderHandle     = HandleKind{"kafka", "KafkaReaderHandle"}
	FFILibraryHandle      = HandleKind{"ffinative", "LibraryHandle"}
	FFIStructHandle       = HandleKind{"ffinative", "StructHandle"}
)

// HandleKinds lists every handle type; NativeObject kinds match by bare name, so the names are unique across modules.
var HandleKinds = []HandleKind{
	FileHandle, DBConnectionHandle, DBTransactionHandle, DBStatementHandle,
	HTTPServerHandle, HTTPStreamHandle, HTTPClientHandle, HTTPCookieJarHandle, HTTPFetchStreamHandle, HTTPResponseHandle,
	WebSocketHandle, WebAppHandle, ProcessHandle, SSHClientHandle, SSHSessionHandle, SSHTunnelHandle, ExtensionHandle,
	SocketHandle, ListenerHandle, NetServerHandle, WatcherHandle, SpanHandle, ONNXSessionHandle,
	BrowserHandle, PageHandle, BrowserContextHandle, AMQPConnectionHandle, AMQPChannelHandle,
	KafkaWriterHandle, KafkaReaderHandle, FFILibraryHandle, FFIStructHandle,
}

// handleReexports names the extra modules whose functions create or take a kind owned by another module.
var handleReexports = map[string][]HandleKind{
	"procnative": {ProcessHandle},
	"sys":        {ProcessHandle},
	"http":       {WebSocketHandle},
}

// handleDocs describes each handle type for the catalog.
var handleDocs = map[HandleKind]string{
	FileHandle:            "Open file from io.open; an opaque handle that cannot be built from a number.",
	DBConnectionHandle:    "Open database connection from db.open.",
	DBTransactionHandle:   "Open transaction from db.begin.",
	DBStatementHandle:     "Prepared statement from db.prepare.",
	HTTPServerHandle:      "Running HTTP server from http.listen.",
	HTTPStreamHandle:      "Streaming response writer passed to an http.stream handler.",
	HTTPClientHandle:      "Backing handle of an http.Client.",
	HTTPCookieJarHandle:   "Backing handle of an http.CookieJar.",
	HTTPFetchStreamHandle: "Backing handle of an http.FetchStream.",
	HTTPResponseHandle:    "Backing handle of an http.StreamResponse.",
	WebSocketHandle:       "WebSocket connection from websocket.connect or a websocket.upgrade handler.",
	WebAppHandle:          "Web application from web.new.",
	ProcessHandle:         "Running child process.",
	SSHClientHandle:       "SSH client connection.",
	SSHSessionHandle:      "SSH session with streaming pipes.",
	SSHTunnelHandle:       "SSH port forward.",
	ExtensionHandle:       "Extension connection from ext.load or ext.connect.",
	SocketHandle:          "TCP or UDP socket from net.connectTcp, net.accept, net.dial, net.listenUdp or net.dialUdp.",
	ListenerHandle:        "TCP listener from net.listenTcp.",
	NetServerHandle:       "Accept loop started by net.serve.",
	WatcherHandle:         "File watcher from watch.start.",
	SpanHandle:            "Trace span from trace.start.",
	ONNXSessionHandle:     "Backing handle of an onnx.Session.",
	BrowserHandle:         "Backing handle of a browser.Browser.",
	PageHandle:            "Backing handle of a browser.Page.",
	BrowserContextHandle:  "Backing handle of a browser.Context.",
	AMQPConnectionHandle:  "AMQP connection from amqp.dial.",
	AMQPChannelHandle:     "AMQP channel from amqp.channel.",
	KafkaWriterHandle:     "Kafka producer from kafka.writer.",
	KafkaReaderHandle:     "Kafka consumer from kafka.reader.",
	FFILibraryHandle:      "Shared library opened by dlopen.",
	FFIStructHandle:       "Struct layout from newStruct.",
}

func init() {
	exports := map[string][]HandleKind{}
	for _, kind := range HandleKinds {
		exports[kind.Module] = append(exports[kind.Module], kind)
		runtime.ReserveLanguageTypeName(kind.Name)
	}
	for module, kinds := range handleReexports {
		exports[module] = append(exports[module], kinds...)
	}
	for module, kinds := range exports {
		for _, kind := range kinds {
			NativeObjectTypes[module] = append(NativeObjectTypes[module], kind.Name)
		}
		entry, ok := stdlibCatalog[module]
		if !ok {
			continue
		}
		build := entry.build
		entry.build = func() ModuleDoc {
			mod := build()
			classes := make(map[string]string, len(mod.Classes)+len(kinds))
			for name, doc := range mod.Classes {
				classes[name] = doc
			}
			for _, kind := range kinds {
				classes[kind.Name] = handleDocs[kind]
			}
			mod.Classes = classes
			return mod
		}
	}
}

func (k HandleKind) String() string { return k.Module + "." + k.Name }

func (k HandleKind) Value(id int64) runtime.NativeObject {
	return runtime.NativeObject{Kind: k.Name, ID: id}
}

func (k HandleKind) Is(value runtime.Value) bool {
	obj, ok := value.(runtime.NativeObject)
	return ok && obj.Kind == k.Name
}

// ID returns the handle id, or a HandleTypeError when value is not a handle of this kind.
func (k HandleKind) ID(value runtime.Value) (int64, error) {
	if obj, ok := value.(runtime.NativeObject); ok && obj.Kind == k.Name {
		return obj.ID, nil
	}
	return 0, HandleTypeError{Want: k.String(), Got: handleGotName(value)}
}

// HandleIDOf returns the id of a handle of any of the listed kinds.
func HandleIDOf(value runtime.Value, kinds ...HandleKind) (int64, HandleKind, error) {
	if obj, ok := value.(runtime.NativeObject); ok {
		for _, kind := range kinds {
			if obj.Kind == kind.Name {
				return obj.ID, kind, nil
			}
		}
	}
	want := kinds[0].String()
	for _, kind := range kinds[1:] {
		want += " or " + kind.String()
	}
	return 0, HandleKind{}, HandleTypeError{Want: want, Got: handleGotName(value)}
}

// HandleKindNamed resolves a bare or module-qualified handle type name.
func HandleKindNamed(name string) (HandleKind, bool) {
	for _, kind := range HandleKinds {
		if name == kind.Name || name == kind.String() {
			return kind, true
		}
	}
	return HandleKind{}, false
}

func handleGotName(value runtime.Value) string {
	if value == nil {
		return "null"
	}
	return value.TypeName()
}

// HandleTypeError reports a value passed where a resource handle is required; Callee is the native that rejected it.
type HandleTypeError struct {
	Callee string
	Want   string
	Got    string
}

func (e HandleTypeError) Error() string {
	if e.Callee == "" {
		return "expected " + e.Want + ", got " + e.Got
	}
	return e.Callee + " expects " + e.Want + ", got " + e.Got
}

func (e HandleTypeError) ErrorClass() string { return "TypeError" }

// CloseModule is the module whose close function closes a file, stream or socket handle of that kind.
func CloseModule(kind string) string {
	if kind == SocketHandle.Name {
		return SocketHandle.Module
	}
	return FileHandle.Module
}
