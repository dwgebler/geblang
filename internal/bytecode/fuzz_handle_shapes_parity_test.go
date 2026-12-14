package bytecode_test

import (
	"bytes"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"strings"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/evaluator"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

type handleKindFixture struct {
	typ   string
	value string
}

var handleFuzzKinds = []handleKindFixture{
	{"io.FileHandle", "fh"},
	{"fsx.FileHandle", "fh"},
	{"db.ConnectionHandle", "conn"},
	{"net.ListenerHandle", "lst"},
	{"datetime.Instant", "inst"},
	{"dt.Instant", "inst"},
	{"errors.StackTrace", "st"},
	{"ex.StackTrace", "st"},
}

var handleFuzzNonHandles = []handleKindFixture{
	{"int", "7"},
	{"string", `"s"`},
	{"dict<string, any>", `{"k": 1}`},
}

// handleShapeForm writes a typed shape around elem and stores one value into it.
func handleShapeForm(rng *rand.Rand, n int, elem, value string) (decl, use string, isInstanceof bool) {
	name := fmt.Sprintf("hs%d", n)
	switch rng.Intn(9) {
	case 0:
		return "", fmt.Sprintf("list<%s> %s = []; %s.push(%s); return %s.length();", elem, name, name, value, name), false
	case 1:
		return "", fmt.Sprintf("dict<string, %s> %s = {}; %s[\"k\"] = %s; return %s.length();", elem, name, name, value, name), false
	case 2:
		return "", fmt.Sprintf("set<%s> %s = {}; %s.add(%s); return %s.length();", elem, name, name, value, name), false
	case 3:
		return fmt.Sprintf("func %s(%s ...xs): int { return xs.length(); }\n", name, elem), fmt.Sprintf("return %s(%s, %s);", name, value, value), false
	case 4:
		return fmt.Sprintf("func %s(%s|bool v): string { return \"${typeof(v)}\"; }\n", name, elem), fmt.Sprintf("return %s(%s);", name, value), false
	case 5:
		return fmt.Sprintf("func %s(list<%s> xs): int { return xs.length(); }\n", name, elem), fmt.Sprintf("return %s([%s]);", name, value), false
	case 6:
		return fmt.Sprintf("class C%s {\n    list<%s> items = [];\n    func put(any v): int { this.items.push(v); return this.items.length(); }\n}\n", name, elem), fmt.Sprintf("return C%s().put(%s);", name, value), false
	case 7:
		return "", fmt.Sprintf("return [%s] instanceof list<%s>;", value, elem), true
	default:
		return fmt.Sprintf("class B%s<T> {\n    T v;\n    func B%s(T v) { this.v = v; }\n}\n", name, name), fmt.Sprintf("let b = B%s<%s>(%s); return \"${typeof(b.v)}\";", name, elem, value), false
	}
}

// handleShapesProgram returns a program and, per attempt line, the expected outcome: "accepted", "TypeError", "true" or "false".
func handleShapesProgram(rng *rand.Rand) (string, map[int]string) {
	expected := map[int]string{}
	var decls, body strings.Builder
	decls.WriteString("import io;\nimport io as fsx;\nimport db;\nimport net;\nimport datetime;\nimport datetime as dt;\nimport errors;\nimport errors as ex;\n")
	decls.WriteString("let fh = io.open(io.tempFile(\"fz\"), \"r\");\nlet conn = db.open(\"sqlite\", \":memory:\");\nlet lst = net.listenTcp(\"127.0.0.1:0\");\nlet inst = datetime.nowInstant();\nlet st = errors.stackTrace(ValueError(\"fz\"));\n")
	decls.WriteString("func attempt(int n, func body): void {\n    try { io.println(\"${n}: ${body()}\"); } catch (TypeError e) { io.println(\"${n}: TypeError\"); }\n}\n")
	for i := 0; i < 4+rng.Intn(5); i++ {
		elem := handleFuzzKinds[rng.Intn(len(handleFuzzKinds))]
		pool := handleFuzzKinds
		if rng.Intn(4) == 0 {
			pool = handleFuzzNonHandles
		}
		value := pool[rng.Intn(len(pool))].value
		decl, use, isInstanceof := handleShapeForm(rng, i, elem.typ, "any_"+strconv.Itoa(i))
		matches := value == elem.value
		switch {
		case isInstanceof:
			expected[i] = strconv.FormatBool(matches)
		case matches:
			expected[i] = "accepted"
		default:
			expected[i] = "TypeError"
		}
		decls.WriteString(decl)
		body.WriteString(fmt.Sprintf("any any_%d = %s;\nattempt(%d, func(): any { %s });\n", i, value, i, use))
	}
	body.WriteString("io.close(fh);\nnet.close(lst);\ndb.close(conn);\n")
	return decls.String() + body.String(), expected
}

func handleShapeOutcomeMismatch(out string, expected map[int]string) string {
	got := map[int]string{}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		label, result, ok := strings.Cut(line, ": ")
		if n, err := strconv.Atoi(label); ok && err == nil {
			got[n] = result
		}
	}
	for n, want := range expected {
		result, ok := got[n]
		switch {
		case !ok:
			return fmt.Sprintf("attempt %d printed nothing", n)
		case want == "accepted" && result == "TypeError":
			return fmt.Sprintf("attempt %d: matching handle kind was rejected", n)
		case want != "accepted" && result != want:
			return fmt.Sprintf("attempt %d: got %q, want %q", n, result, want)
		}
	}
	return ""
}

func runHandleFuzzBoth(source string) (evOut string, evErr error, vmOut string, vmErr error, compileErr error) {
	p := parser.New(lexer.New(source))
	program := p.ParseProgram()
	if len(p.Errors()) != 0 {
		return "", nil, "", nil, fmt.Errorf("parse: %s", strings.Join(p.Errors(), "; "))
	}
	var evBuf bytes.Buffer
	_, evErr = evaluator.New(&evBuf).Eval(program)
	chunk, err := bytecode.Compile(program, []byte(source), "fuzz")
	if err != nil {
		return "", nil, "", nil, fmt.Errorf("compile: %w", err)
	}
	var vmBuf bytes.Buffer
	stateful := evaluator.New(&vmBuf)
	loader := newHarnessLoader(&vmBuf, stateful)
	loader.SetMainChunk(chunk)
	vm := bytecode.NewVMWithModuleLoader(chunk, &vmBuf, loader)
	loader.SetMainVM(vm)
	vm.SetStatefulNativeCaller(stateful)
	stateful.SetMethodDispatcher(vm)
	vmErr = vm.Run()
	return evBuf.String(), evErr, vmBuf.String(), vmErr, nil
}

func TestParityFuzzHandleShapes_RandomTypedShapes_BackendsAgree(t *testing.T) {
	// Arrange
	seed, iters := int64(1), 150
	if s := os.Getenv("GEBLANG_FUZZ_SEED"); s != "" {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			seed = v
		}
	}
	if s := os.Getenv("GEBLANG_FUZZ_ITERS"); s != "" {
		if v, err := strconv.Atoi(s); err == nil {
			iters = v
		}
	}
	rng := rand.New(rand.NewSource(seed))

	for i := 0; i < iters; i++ {
		src, expected := handleShapesProgram(rng)

		// Act
		evOut, evErr, vmOut, vmErr, compileErr := runHandleFuzzBoth(src)

		// Assert
		if compileErr != nil {
			t.Fatalf("generated program did not compile (seed %d, iter %d): %v\n%s", seed, i, compileErr, src)
		}
		if evErr != nil || vmErr != nil {
			t.Fatalf("PARITY: uncaught failure (seed %d, iter %d)\nprogram:\n%s\neval err: %v\nvm err: %v", seed, i, src, evErr, vmErr)
		}
		if evOut != vmOut {
			t.Fatalf("PARITY: stdout divergence (seed %d, iter %d)\nprogram:\n%s\neval: %q\nvm:   %q", seed, i, src, evOut, vmOut)
		}
		if problem := handleShapeOutcomeMismatch(evOut, expected); problem != "" {
			t.Fatalf("handle shape outcome (seed %d, iter %d): %s\nprogram:\n%s\noutput:\n%s", seed, i, problem, src, evOut)
		}
	}
}
