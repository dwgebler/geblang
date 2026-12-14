package bytecode_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"geblang/internal/evaluator"
	"geblang/internal/native"
)

// uncataloguedHandleCalls covers the native modules that reach scripts only through a stdlib wrapper, so have no catalog entry to enumerate.
var uncataloguedHandleCalls = map[string]map[string]string{
	"procnative": {
		"wait": "procnative.wait(fake)", "kill": "procnative.kill(fake)",
		"signal": `procnative.signal(fake, "SIGTERM")`, "pid": "procnative.pid(fake)",
	},
	"sshnative": {
		"exec": `sshnative.exec(fake, "true")`, "spawn": `sshnative.spawn(fake, "true")`,
		"sessionWait": "sshnative.sessionWait(fake)", "sessionKill": "sshnative.sessionKill(fake)",
		"upload": `sshnative.upload(fake, "a", "b")`, "download": `sshnative.download(fake, "a", "b")`,
		"sftpList": `sshnative.sftpList(fake, "a")`, "sftpRemove": `sshnative.sftpRemove(fake, "a")`,
		"sftpMkdir": `sshnative.sftpMkdir(fake, "a")`, "sftpOpen": `sshnative.sftpOpen(fake, "a", "r")`,
		"forwardLocal": `sshnative.forwardLocal(fake, 0, "127.0.0.1:1")`, "forwardRemote": `sshnative.forwardRemote(fake, 0, "127.0.0.1:1")`,
		"tunnelClose": "sshnative.tunnelClose(fake)", "close": "sshnative.close(fake)",
	},
	"ffinative": {
		"symbol": `ffinative.symbol(fake, "puts", [], 0)`, "close": "ffinative.close(fake)",
		"structSize": "ffinative.structSize(fake)", "structGet": `ffinative.structGet(fake, 0, "a")`,
		"structSet": `ffinative.structSet(fake, 0, "a", 1)`,
	},
	"sys": {
		"processWrite": `sys.processWrite(fake, "x")`, "processCloseStdin": "sys.processCloseStdin(fake)",
		"processReadStdout": "sys.processReadStdout(fake)", "processReadStderr": "sys.processReadStderr(fake)",
		"processReadStdoutN": "sys.processReadStdoutN(fake, 1)", "processReadStderrN": "sys.processReadStderrN(fake, 1)",
		"processWait": "sys.processWait(fake)", "processKill": "sys.processKill(fake)",
		"processSignal": `sys.processSignal(fake, "SIGTERM")`, "processPid": "sys.processPid(fake)",
	},
}

// handleFreeNatives lists the functions of those modules that take no handle.
var handleFreeNatives = map[string]map[string]bool{
	"procnative": {"spawn": true},
	"sshnative":  {"connect": true},
	"ffinative": {
		"sizeOf": true, "writeArray": true, "readArray": true, "bytesView": true, "callback": true, "dlopen": true,
		"alloc": true, "free": true, "readBytes": true, "writeBytes": true, "readCString": true, "cString": true,
		"errno": true, "newStruct": true,
	},
}

func handleBranch(paramType string) (native.HandleKind, bool) {
	for _, branch := range strings.Split(paramType, "|") {
		if kind, ok := native.HandleKindNamed(strings.TrimPrefix(strings.TrimSpace(branch), "?")); ok {
			return kind, true
		}
	}
	return native.HandleKind{}, false
}

// takesPlainData reports a parameter that also accepts text or bytes, whose int rejection keeps the function's own message.
func takesPlainData(paramType string) bool {
	for _, branch := range strings.Split(paramType, "|") {
		switch strings.TrimPrefix(strings.TrimSpace(branch), "?") {
		case "string", "bytes", "any":
			return true
		}
	}
	return false
}

func splitParam(param string) (string, bool) {
	declaration, _, hasDefault := strings.Cut(param, "=")
	fields := strings.Fields(declaration)
	if len(fields) < 2 {
		return "any", hasDefault
	}
	paramType := strings.Join(fields[:len(fields)-1], " ")
	return paramType, hasDefault || strings.HasPrefix(paramType, "...") || strings.HasPrefix(fields[len(fields)-1], "...")
}

func dummyArgument(paramType string) string {
	first := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(strings.Split(paramType, "|")[0]), "?"))
	switch {
	case first == "int" || first == "number" || first == "float" || first == "decimal":
		return "1"
	case first == "bool":
		return "true"
	case first == "bytes":
		return "blob"
	case first == "func" || first == "callable" || strings.HasPrefix(first, "func("):
		return "func(any a = null, any b = null): any { return null; }"
	case strings.HasPrefix(first, "dict"):
		return "{}"
	case strings.HasPrefix(first, "list"):
		return "[]"
	case first == "dataframe.dataframe":
		return `dataframe.fromRecords([{"a": 1}])`
	}
	return `"x"`
}

// handleCall builds a call passing a plain int for every handle parameter, or "" when the list takes no handle.
func handleCall(module, name string, params []string) (string, string) {
	args := []string{}
	want := ""
	for _, param := range params {
		paramType, optional := splitParam(param)
		kind, isHandle := handleBranch(paramType)
		if isHandle {
			if want == "" {
				want = kind.String()
				if takesPlainData(paramType) {
					want = rejectedOnly
				}
			}
			args = append(args, "fake")
			continue
		}
		if optional {
			break
		}
		args = append(args, dummyArgument(paramType))
	}
	if want == "" {
		return "", ""
	}
	return module + "." + name + "(" + strings.Join(args, ", ") + ")", want
}

const rejectedOnly = "rejected"

type handleProbe struct {
	label string
	call  string
	want  string
}

func catalogHandleProbes() []handleProbe {
	symbols := evaluator.NativeModuleSymbols()
	probes := []handleProbe{}
	for module, doc := range native.StdlibCatalog() {
		if !native.IsNativeModule(module) {
			continue
		}
		for name, fn := range doc.Functions {
			if _, isNative := symbols[module][name]; !isNative {
				continue
			}
			for i, params := range append([][]string{fn.Params}, fn.Alternates...) {
				if call, want := handleCall(module, name, params); call != "" {
					probes = append(probes, handleProbe{label: fmt.Sprintf("%s.%s/%d", module, name, i), call: call, want: want})
				}
			}
		}
	}
	sort.Slice(probes, func(i, j int) bool { return probes[i].label < probes[j].label })
	return probes
}

func TestHandleParameters_PlainInt_IsRejectedOnBothBackends(t *testing.T) {
	// Arrange
	probes := catalogHandleProbes()
	for module, calls := range uncataloguedHandleCalls {
		for name, call := range calls {
			probes = append(probes, handleProbe{label: module + "." + name + "/0", call: call})
		}
	}
	sort.Slice(probes, func(i, j int) bool { return probes[i].label < probes[j].label })
	imports := map[string]bool{"io": true, "bytes": true}
	for _, probe := range probes {
		imports[strings.SplitN(probe.label, ".", 2)[0]] = true
	}
	modules := make([]string, 0, len(imports))
	for module := range imports {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	var source strings.Builder
	for _, module := range modules {
		source.WriteString("import " + module + ";\n")
	}
	source.WriteString("any fake = \"7\" as int;\nany blob = bytes.fromString(\"x\");\n")
	for _, probe := range probes {
		fmt.Fprintf(&source, "try { %s; io.println(\"%s: accepted\"); } catch (Error e) { io.println(\"%s: ${typeof(e)}: ${e.message}\"); }\n", probe.call, probe.label, probe.label)
	}

	// Act
	ev, vm := parityOutputsStdlib(t, source.String())

	// Assert
	if ev != vm {
		t.Fatalf("evaluator/VM divergence:\nevaluator:\n%s\nvm:\n%s", ev, vm)
	}
	lines := strings.Split(strings.TrimSuffix(ev, "\n"), "\n")
	if len(lines) != len(probes) {
		t.Fatalf("got %d result lines for %d probes:\n%s", len(lines), len(probes), ev)
	}
	if len(probes) < 100 {
		t.Fatalf("only %d handle parameters were probed; the catalog enumeration is broken", len(probes))
	}
	for i, probe := range probes {
		function := strings.SplitN(probe.label, "/", 2)[0]
		switch {
		case strings.HasPrefix(function, "ffinative."), probe.want == rejectedOnly:
			if strings.HasSuffix(lines[i], ": accepted") || !strings.HasSuffix(lines[i], "int)") && probe.want == rejectedOnly {
				t.Errorf("%s accepted an int as a handle", probe.call)
			}
		case probe.want == "":
			if !strings.HasPrefix(lines[i], probe.label+": TypeError: "+function+" expects ") || !strings.HasSuffix(lines[i], ", got int") {
				t.Errorf("%s: %s", probe.call, lines[i])
			}
		default:
			if !strings.HasPrefix(lines[i], probe.label+": TypeError: "+function+" expects ") || !strings.Contains(lines[i], probe.want) || !strings.HasSuffix(lines[i], ", got int") {
				t.Errorf("%s: got %q, want a TypeError naming %s", probe.call, lines[i], probe.want)
			}
		}
	}
}

func TestHandleParameters_UncataloguedModules_AreFullyClassified(t *testing.T) {
	// Arrange
	symbols := evaluator.NativeModuleSymbols()

	for module, calls := range uncataloguedHandleCalls {
		for name := range symbols[module] {
			if module == "sys" && !strings.HasPrefix(name, "process") {
				continue
			}
			if _, isType := native.HandleKindNamed(name); isType {
				continue
			}

			// Act
			_, probed := calls[name]

			// Assert
			if !probed && !handleFreeNatives[module][name] {
				t.Errorf("%s.%s is neither probed with an int handle nor listed as taking no handle", module, name)
			}
		}
	}
}
