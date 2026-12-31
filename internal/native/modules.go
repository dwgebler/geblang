package native

import "sort"

// NativeModuleNames is the canonical set of module names that ship as
// Geblang natives. Both `geblang check` and the LSP read this so an
// `import foo;` to a name in this set is never flagged as unresolved,
// even when the engine doesn't yet expose every function in that
// module to the LSP catalog.
var NativeModuleNames = map[string]struct{}{
	"amqp": {}, "archive_native": {}, "args": {}, "async": {}, "binary": {},
	"async.atomic": {}, "async.channel": {}, "async.sync": {}, "hnsw": {},
	"bytes": {}, "clone": {}, "cli": {}, "cli.widgets": {}, "collections": {},
	"compress": {}, "cron": {}, "crypt": {}, "csv": {}, "datetime": {}, "calendar_native": {}, "db": {},
	"dataframe": {}, "dotenv": {}, "encoding": {}, "errors": {}, "ext": {}, "ffinative": {},
	"freeze": {}, "html": {}, "http": {}, "i18n_native": {}, "imagenative": {}, "io": {}, "json": {}, "kafka": {}, "locale": {}, "log": {},
	"markdown": {}, "mailparse_native": {}, "math": {}, "metrics": {}, "msgpack": {}, "ndarray": {}, "net": {}, "onnx": {}, "browser": {}, "path": {},
	"complex": {}, "geo": {}, "stats": {}, "physics": {},
	"pcre": {}, "proc": {}, "procnative": {}, "process": {}, "profile": {},
	"profiler": {}, "random": {}, "re": {}, "reflect": {}, "resources_native": {}, "schema": {},
	"secrets": {}, "secureRandom": {}, "semver": {}, "serde": {}, "servenative": {}, "smtp": {}, "sockets": {},
	"ssh": {}, "sshnative": {}, "store": {}, "strbuilder": {},
	"streams": {}, "string": {}, "strings": {}, "sys": {}, "template": {},
	"test": {}, "time": {}, "toml": {}, "trace": {}, "transformers": {}, "unicode": {}, "url": {},
	"uuid": {}, "vecmath": {}, "watch": {}, "web": {}, "websocket": {}, "xml": {},
	"yaml": {},
}

// IsNativeModule reports whether canonical names a Geblang-native
// module.
func IsNativeModule(canonical string) bool {
	_, ok := NativeModuleNames[canonical]
	return ok
}

// SourceNamedModules are the native names whose imports load a module written in Geblang from stdlib/.
var SourceNamedModules = map[string]struct{}{
	"async.atomic": {}, "async.channel": {}, "async.sync": {}, "cli.widgets": {}, "proc": {}, "profiler": {},
	"sockets": {}, "ssh": {}, "store": {}, "streams": {}, "strings": {},
}

// IsCallableMember reports whether module is wholly native and member is one of its functions or classes.
func IsCallableMember(module, member string) bool {
	if _, source := SourceNamedModules[module]; source || !IsNativeModule(module) {
		return false
	}
	doc, ok := StdlibModuleDoc(module)
	if !ok {
		return false
	}
	_, function := doc.Functions[member]
	_, class := doc.Classes[member]
	return function || class
}

// NativeModuleList returns the native module names as a sorted-by-insertion
// slice. Callers that need a deterministic order should sort themselves.
func NativeModuleList() []string {
	out := make([]string, 0, len(NativeModuleNames))
	for name := range NativeModuleNames {
		out = append(out, name)
	}
	return out
}

// ModuleDirNames returns the sorted member names dir() reports for a module,
// from the authoritative native-symbols map. Returns nil if the module is absent.
func ModuleDirNames(canonical string, symbols map[string]map[string]struct{}) []string {
	set, ok := symbols[canonical]
	if !ok {
		return nil
	}
	names := make([]string, 0, len(set))
	for name := range set {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// NativeObjectTypes names the built-in object kinds each module exports as a type, so `io.IOStream` is a valid annotation.
var NativeObjectTypes = map[string][]string{
	"io":           {"IOStream", "IOBuffer", "IOCapture"},
	"json":         {"JsonReader"},
	"yaml":         {"YamlReader"},
	"xml":          {"XmlReader"},
	"csv":          {"CsvReader"},
	"log":          {"Logger"},
	"complex":      {"Complex"},
	"stats":        {"Distribution"},
	"onnx":         {"Session"},
	"http":         {"StreamResponse"},
	"browser":      {"Browser", "Context", "Page"},
	"secureRandom": {"SecureRandomSession"},
	"strbuilder":   {"StringBuilder"},
	"errors":       {"StackTrace", "Frame"},
	"ndarray":      {"NDArray"},
	"dataframe":    {"DataFrame", "Series", "Expr", "GroupBy"},
	"html":         {"Node"},
	"hnsw":         {"HnswIndex"},
	"random":       {"Generator"},
}
