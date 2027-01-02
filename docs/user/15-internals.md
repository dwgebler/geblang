# Geblang internals

This chapter describes how Geblang is implemented, written for readers who want
a structural walkthrough of a scripting language built in Go. It covers the full
pipeline from source text to execution, and the design choices made at each
layer.

All source paths below are relative to the repository root.

## The Pipeline

A Geblang program goes through these stages before any code executes:

```
source text
    |
    v
Lexer (internal/lexer)         -- produces a stream of tokens
    |
    v
Parser (internal/parser)       -- produces an AST
    |
    v
Semantic Analyzer (internal/semantic)  -- validates declarations
    |
    v
  two possible execution paths:

  [Bytecode Compiler]           -- preferred path
  (internal/bytecode/compiler)
    |
    v
  [VM]
  (internal/bytecode/vm)

  [Evaluator]                   -- compatibility / fallback path
  (internal/evaluator)
```

The bytecode path is tried first. If compilation succeeds the VM runs the
resulting chunk. If compilation fails because of a genuine static error the run
aborts; if it fails only because the compiler does not yet support a construct
(and `--vm-strict` is not set), the evaluator runs the AST directly. `--disable-vm`
forces the evaluator; `--vm-strict` forbids the fallback. The `--trace-exec`
flag prints which engine ran a given script.

---

## Tokens: `internal/token`

`token.Token` is the atom the lexer produces and the parser consumes. Each token
has a `Type` (an integer constant), a `Literal` string, a `Raw` string, and
source `Line`/`Column` fields.

Token types are simple integer constants declared in `token/token.go`: `Ident`,
`Int`, `Decimal`, `Float`, `String`, `Assign`, `Plus`, `Eq`, `And`, `Or`,
`LParen`, `LBracket`, `LBrace`, `Dot`, `Arrow`, `NullCoalesce`, `Range`,
`EOF`, and so on. The full list is about 80 types covering every syntactic atom
the language uses.

---

## Lexer: `internal/lexer`

`lexer.Lexer` turns a source string into a sequence of tokens. Its state is
minimal:

```go
type Lexer struct {
    input        string
    position     int       // current byte offset
    readPosition int       // next byte offset
    ch           rune      // current character
    line         int
    column       int
    pendingDocs  []string  // accumulated doc comments
}
```

`NextToken()` is the only interface the parser calls. It dispatches on the
current character using a large switch, emitting one token per call. Multi-byte
sequences like `==`, `!=`, `<=`, `**=`, `..`, `..<`, `?.`, and `??` are
handled by peeking one character ahead.

Identifiers and keywords share the same token type initially; the lexer checks a
keyword table before returning the token, upgrading `Ident` to the keyword type
where appropriate. String literals handle escape sequences and Unicode in the
lexer. Numeric literals support decimal underscores (`1_000_000`), scientific
notation (`1.5e-3`, `1e3f`), hex (`0xFF`), octal (`0o77`), and binary
(`0b1010`) prefixes.

Doc comments (`##` or `/** ... */`) are accumulated in `pendingDocs` and
attached to the next non-comment token so the parser can associate them with the
declaration they annotate.

---

## AST: `internal/ast`

The AST defines the tree of nodes the parser builds.

### Core interfaces

```go
type Node interface {
    TokenLiteral() string
    String() string
}

type Statement interface {
    Node
    statementNode()
}

type Expression interface {
    Node
    expressionNode()
}
```

`ast.Program` holds `[]Statement` and is the root returned by every parse call.

### Statements and expressions

There are around 40 statement types (`DeclarationStatement` for `let`,
`FunctionStatement`, `ClassStatement`, `ReturnStatement`, `ForStatement`,
`IfStatement`, `TryStatement`, `ImportStatement`, `InitStatement`,
`ModuleStatement`, etc.) and a similar number of expression types (`Identifier`,
`IntegerLiteral`, `StringLiteral`, `CallExpression`, `SelectorExpression`,
`IndexExpression`, `InfixExpression`, `PrefixExpression`, `FunctionLiteral`,
`ListLiteral`, `DictLiteral`, and more).

### TypeRef

`TypeRef` is a recursive type annotation node used everywhere a type appears:

```go
type TypeRef struct {
    Token     token.Token
    Name      string      // base name, e.g. "list", "string", "T"
    Nullable  bool        // ?string
    Arguments []*TypeRef  // generic arguments: list<string> -> Arguments[0].Name="string"
    ListAlias bool        // T[] shorthand -- Name holds the element type
    Left      *TypeRef    // left side of a union/intersection operator
    Operator  string      // "|" or "&"
    Right     *TypeRef    // right side
}
```

`list<int>` produces `{Name:"list", Arguments:[{Name:"int"}]}`. `int[]`
produces `{Name:"int", ListAlias:true}`. `string|int` produces
`{Operator:"|", Left:{Name:"string"}, Right:{Name:"int"}}`.

---

## Parser: `internal/parser`

The parser is a hand-written Pratt (top-down operator precedence) parser. Its
main entry point is `parser.New(lexer).ParseProgram()`, which returns
`*ast.Program`.

### Pratt parsing

Each token type optionally has two parse functions registered against it:

- a **prefix** function, called when the token appears at the start of an
  expression (literal values, prefix operators, `(grouped expr)`)
- an **infix** function, called when the token appears between two expressions
  (binary operators, `[index]`, `(call)`, `.member`)

`parseExpression(precedence)` calls the prefix function for the current token,
then repeatedly calls infix functions while the next token has higher precedence
than `precedence`. This naturally handles operator precedence and associativity
without a grammar table.

### Precedence levels

```
lowest
assign          =  +=  -=  ...
ternary         ?
nullCoalesce    ??
logicalOr       ||
logicalAnd      &&
bitOr           |
bitXor          ^
bitAnd          &
equality        ==  !=  is  instanceof
compare         <  <=  >  >=  ..  ..<  as
shift           <<  >>
sum             +  -
product         *  /  //  %
power           **
prefix          !  -  ~  ++  --
postfix         ++  --
call            .  ?.  (  [
```

### Type reference parsing

`parseTypeRefFromCurrent()` handles the full type syntax: nullable prefix `?`,
generic arguments `<T, U>`, union `|` and intersection `&` operators, and the
list shorthand `[]`. It converts `int[]` into a `TypeRef` with
`ListAlias=true` and `Name="int"`.

### Statement parsing

Top-level statements are parsed with `parseStatement()`. When a keyword is seen
(`let`, `func`, `class`, `if`, `for`, `return`, etc.) the corresponding
dedicated parse function is called. Otherwise the statement is treated as an
expression statement. The parser requires semicolons to terminate most
statements, following C-style syntax.

---

## Semantic Analyzer: `internal/semantic`

`semantic.Analyzer` performs a lightweight pre-execution pass over the AST.
It does not do full type inference; its job is to catch structural errors that
neither the parser nor runtime is well-placed to handle.

```go
type Analyzer struct {
    diagnostics []Diagnostic
    scopes      []map[string]typeInfo
    functions   map[string][]methodInfo
    classes     map[string]classInfo
    interfaces  map[string]interfaceInfo
    aliases     map[string]typeInfo
}
```

`Analyze(program)` runs a sequence of structural passes:

1. **`collectTypeDeclarations`**: walks all statements to register functions,
   classes and interfaces so that forward references work.
2. **`validateTopLevelOverloads`** / **`validateClassOverloads`** /
   **`validateInterfaceOverloads`**: check that overloaded functions, methods,
   constructors, and interface methods have distinct signatures.
3. **`validateInterfaceImplementations`**: verifies that classes marked
   `implements Foo` actually provide every method the interface declares.
4. **`validateCastDunderReturns`**: checks cast dunder methods return the type
   they cast to.
5. A per-statement walk then enforces module-file rules (a file opening with
   `module name;` allows only declarative statements plus a single `init {}`
   block at the top level) and flags identifiers that shadow reserved built-in
   module names.

Errors are collected as `[]Diagnostic` rather than halting immediately, so the
caller receives all problems at once. The analyzer is intentionally not a full
type checker; deeper type errors surface from the bytecode compiler, and
`geblang check` reconciles the analyzer and compiler diagnostics.

---

## Native Registry: `internal/native`

`native.Registry` holds pure, stateless functions shared between the evaluator
and the VM. These are functions whose behavior depends only on their arguments
and produces no side effects beyond their return value: math, string
manipulation, encoding, parsing, cryptography, and similar utilities.

Registering a native function associates a module name, a function name, and a
Go `func([]runtime.Value) (runtime.Value, error)` implementation. The registry
is initialized once and passed to both the evaluator and the VM.

The evaluator calls `registry.Call(module, name, args)` directly. The VM emits
`OpNativeCall` with the module and name embedded as constants, and resolves the
call through the same registry at runtime.

---

## Foreign Function Interface: `internal/ffi`

The FFI layer calls into C-ABI shared libraries in-process, with no cgo and no
subprocess. It is built on [purego](https://github.com/ebitengine/purego), which
provides `Dlopen`/`Dlsym`/`Dlclose` and, crucially, `RegisterFunc` and
`NewCallback`: these synthesise calling-convention trampolines at runtime using
architecture-specific assembly, so a Go program can call an arbitrary C function
(and hand C a Go callback) without cgo. That is why FFI works in ordinary
cross-compiled builds.

### Library and Symbol

`ffi.Open(path)` calls `purego.Dlopen(path, RTLD_NOW|RTLD_GLOBAL)` and wraps the
resulting handle in a `Library`:

```go
type Library struct {
    Path    string
    mu      sync.Mutex
    handle  uintptr
    closed  bool
    symbols map[symbolKey]*Symbol
}
```

`Library.Symbol(name, argTypes, retType)` is mutex-guarded. It builds a
`symbolKey{name, sig}` where `sig` encodes the return type and argument types as
a byte string, consults the per-library `symbols` cache, and on a miss resolves
the address with `purego.Dlsym` and constructs a `Symbol`. Keying by the full
signature lets the same C symbol be registered under more than one declared
signature. `Close` calls `purego.Dlclose` and marks the library closed; later
`Symbol` calls return `ErrClosed`.

### Trampoline construction

A resolved `Symbol` holds a `reflect.Value` caller built by `makeCaller`
(`marshal.go`). `makeCaller` maps each `Type` code to a Go `reflect.Type`
(`reflectType`), assembles `reflect.FuncOf(in, out, false)` for the C signature,
allocates a function holder with `reflect.New`, and points it at the C address
with `purego.RegisterFunc(holder.Interface(), addr)`. The holder's `Elem` is the
callable trampoline; it is cached on the `Symbol`, so repeated calls re-use one.

`Symbol.Call(args []any)` is the per-call hot path: it converts each argument to
the Go-native type the trampoline expects (`goValueFor` in `marshal.go`),
invokes `caller.Call(in)` (a reflect call straight into the purego trampoline),
and converts the single return value back (`goValueOut`), or returns nil for a
`Void` return.

### Marshalling and memory

`marshal.go` maps the `Type` enum (`Int8`..`Int64`, the unsigned variants,
`Float32`/`Float64`, `Ptr`, `CString`, `Bytes`) to Go reflect types and converts
runtime values across the boundary. `memory.go` exposes the libc heap
(`alloc`/`free`/`readBytes`/`writeBytes`/`cString`/`readCString`) by binding
`malloc`/`free` and the platform `errno` location through this same FFI layer,
cached behind a `sync.Once`. `struct.go` and `array.go` compute C struct field
offsets (standard alignment rules) and pack or unpack typed arrays. `Errno`
reads the C `errno` of the calling OS thread by dereferencing the thread-local
errno location.

### Callbacks (Go as a C function pointer)

`callback.go` runs the reverse direction. The runtime registers a
`CallableInvoker` once at startup via `SetCallableInvoker` (called from
`internal/evaluator/ffi.go`'s `init`, which installs `invokeFFICallback`); it is
held in a package-level `atomic.Pointer[invokerCell]`. `NewCallback(token,
argTypes, retType)` builds a `reflect.MakeFunc` bridge whose signature matches
the C-ABI callback, then returns a C function pointer via
`purego.NewCallback(bridge.Interface())`. When C invokes the pointer, the bridge
converts the incoming C arguments to Go values, calls the stored invoker with the
opaque `token` (the Geblang callable), and converts the result back. Argument
types are restricted to the integer and pointer set `purego.NewCallback`
supports; strings and structs cross as `Ptr` and are decoded on the Geblang side.

### Capability policy

`policy.go` holds the allow-list built from the `permissions.ffi` manifest block
(or `--allow-ffi` patterns). The policy is enforced by the Geblang surface
*before* it reaches `Open`; this Go layer itself does no policy checking. A
disallowed path produces a `PermissionError` the program can catch.

### Threading model

Geblang async is genuinely multi-threaded: `async.run` starts a task on a real
Go goroutine on both backends, and goroutines migrate across OS threads at
scheduling points, so an FFI call runs on whichever OS thread the calling
goroutine currently occupies. The mechanism tolerates this: purego trampolines
are reentrant and `Library`'s symbol cache is mutex-guarded. The loaded
library's own state is not managed here, so a binding over a non-thread-safe
handle must serialize its calls (for example with an `async.sync.Mutex`). Two
implementation consequences: `Errno` is only meaningful on the calling OS thread
immediately after the call that set it, never across a suspension point; and a
multi-threaded C library may invoke a registered callback from an arbitrary OS
thread, reaching the runtime through the shared atomic invoker, so the callback
path must be safe from any thread.

FFI is unsafe in the C sense: a bad pointer inside the library crashes the
process. The capability gate prevents accidental loads but does not sandbox a
library once it is open.

---

## Module System: `internal/modules`

`modules.Resolver` locates `.gb` source files for import statements.

```go
type Resolver struct {
    ModulePaths   []string  // user-specified search paths
    StdlibPaths   []string  // stdlib installation paths
    DisableStdlib bool
    Manifests     map[string]*Manifest
}
```

Resolution order (`Resolver.Resolve`):

1. A `geblang.` prefix (`import geblang.io`) resolves strictly against the
   stdlib, never user or package files. Declaring a module named `geblang` (or
   `geblang.*`) is rejected.
2. A reserved built-in name (a native module or a stdlib module shipped with the
   toolchain) resolves only to the built-in; user or package files may not
   shadow it. This keeps resolution identical on both backends (the VM always
   treats these names natively).
3. When the importing file's package declares a name and the import is in that
   namespace, search the package's own module roots.
4. Otherwise, search the configured search paths in order -- `ModulePaths`, then
   `StdlibPaths` (unless stdlib is disabled), then any `GEBLANG_PATH` entries --
   for `<name>.gb` or `<name>/init.gb` (dotted names map to nested directories).
5. Search the module roots of any package dependencies declared in manifests.
6. Fall back to a path relative to the current working directory.

`NewImportResolver(importer, paths)` builds a resolver for one importing file.
A running program holds a `modules.Program`, which resolves each import from the
module that contains it and refuses a name that reaches a second file.

A `Manifest` (`geblang.yaml`) can declare a module name, version, source
entrypoint, resource globs, additional module paths, and dependencies. The
resolver loads manifests to support multi-file packages.

---

## Source Stdlib: `stdlib/`

Not all standard library code is written in Go. Several modules are written in
Geblang itself and distributed as source files in the `stdlib/` directory:

| File / directory | Module |
|-----------------|--------|
| `stdlib/option.gb` | `option` (`Option<T>` type) |
| `stdlib/result.gb` | `result` (`Result<T, E>` type) |
| `stdlib/pathlib.gb` | `pathlib` (path manipulation) |
| `stdlib/mailer.gb` | `mailer` (high-level mailer) |
| `stdlib/config.gb` | `config` (typed configuration loading) |
| `stdlib/redis.gb` | `redis` (Redis client wrapper) |
| `stdlib/functools.gb` | `functools` (pipe / compose / partial / memoize) |
| `stdlib/http/` | HTTP server utilities |
| `stdlib/web/` | Web framework helpers |
| `stdlib/cli/` | CLI argument parsing, `cli.color` ANSI styling |
| `stdlib/async/` | Async utilities, `async.rate` throttle/debounce |
| `stdlib/testing/` | Test runner and assertions |
| `stdlib/schema/` | Schema validation |

These modules are installed alongside the `geblang` binary and are found via
`StdlibPaths`. They are compiled and cached like any other user module.

### Dual-name module authoring

A stdlib `.gb` module may share its canonical name with a native module
(`async.sync`, `store`): the stdlib surface wins externally and calls
that miss its exports fall back to the native registry. A dual-name
module must not export a member whose name also exists on its native
namesake - the fallback relies on the two surfaces being disjoint, and
an overlapping name would resolve native-first on the evaluator but
stdlib-first on the VM. The engine test suite enforces disjointness for
every bundled dual-name module. When the native side needs functions
the wrapper reuses internally, give the native module a distinct name
(the convention is a `native` suffix, as with `ffinative`) and import
that, rather than colliding on the shared name.

---

## CLI: `cmd/geblang`

The `geblang` binary entry point is `cmd/geblang/main.go`. It parses command-
line arguments and delegates to one of several execution modes:

- **Script mode**: `geblang script.gb` reads and parses the file, runs the
  semantic analyzer, then tries the bytecode path and falls back to the
  evaluator. If the file declares an exported top-level `main`, it is
  auto-invoked after analysis (arguments forwarded, an `int` return becomes the
  exit code); a file without an exported `main` runs its top-level statements.
- **Module mode**: `geblang -m moduleName` generates a thin wrapper script
  that imports the named module and calls its `main()` function. Use this to run
  a module by canonical name; running the file directly auto-invokes `main` too.
- **REPL mode**: `geblang` with no arguments starts an interactive session.
  The REPL (`repl.go`) maintains a persistent `evaluator.Session`. Each input
  line is parsed and evaluated; expression results are printed if non-void.
- **Check mode**: `geblang check script.gb` runs parse and semantic analysis
  only, reporting errors without executing.
- **Format mode**: `geblang fmt script.gb` runs the formatter
  (`internal/formatter`), rewriting files in place (or `geblang fmt --stdin`
  reads stdin and writes stdout). By default it follows a width-aware layout
  standard (a 100-column target): it keeps explicit grouping parentheses,
  intentional blank lines, and any construct the author wrote across multiple
  lines (operator and method chains, list/dict/set literals, and call argument
  lists), and it wraps a collection or argument list onto one item per line when
  a single line would exceed the width. Block bodies always go on their own
  lines: `if`, `else`, loops, functions, and methods are expanded, and a
  function literal stays on one line only when its body is a single `return`
  that fits the width (`func(int x): int { return x * 2; }`). An empty class,
  interface, or function body is written `{}`. A body or empty list or dict
  literal that holds only comments keeps them inside: block comments written
  on the same line as both brackets stay there (`{ /* no-op */ }`), and any
  other comment goes on its own indented line. A comment written after a
  closing brace stays after it. Comments stay where they were
  written, including at the end of a body, with any blank lines around them,
  and the spacing before an end-of-line comment is kept so aligned comments
  stay aligned. When the author lined up consecutive declarations,
  assignments, match arms, enum backing values, or the values of a multi-line
  dict or named-argument list in a column (the declared name, `=`, `=>`, or
  value), the formatter keeps that group aligned, recomputing the padding
  from its own output; spacing that does not line anything up is reduced to
  one space. Comments inside multi-line chains, collections,
  argument lists, and match arms stay next to the code they follow, and
  comment text is never changed. When only the last argument of a call is a
  multi-line collection, the other arguments stay on the call line and the
  collection opens there (`f(a, {` ... `});`). A field decorator written
  on the field's line stays there. Parentheses the author wrote around any
  expression are kept, as in `(2.5).round()`. `--clean` produces the minimal canonical
  form instead (drops redundant parentheses but keeps those that change what a
  call means, as in `(this.test)(value)`; flattens multi-line chains,
  concatenations, and collections onto one line); `--strip-comments` removes all
  comments. The two flags are independent and may be combined. Every mode
  re-parses its own output and refuses to write anything that is not identical
  to the input at the AST level, so formatting can never silently change a
  program's meaning or break its syntax.
- **Build mode**: `geblang build` compiles the application and its
  dependencies into a self-contained binary (`build.go`, `internal/bundle`).
- **LSP mode**: `geblang lsp` starts the Language Server Protocol server
  (`lsp.go`, `internal/lsp`).
- **DAP mode**: `geblang dap` starts the Debug Adapter Protocol server
  (`dap.go`, `internal/dap`).

### Execution mode selection

`runScript` tries the bytecode path by calling `loadOrCompileBytecode`, which
either decodes a cached `.gbc` file (if the source hash matches) or calls
`bytecode.Compile`. If compilation succeeds, a `VM` is constructed and `Run()`
is called. If compilation fails only because a construct is not yet implemented
in the compiler, the function falls back to `runEvaluator` (unless `--vm-strict`
was passed); a genuine static error aborts instead of falling back. `--disable-vm`
skips the bytecode path for execution, but the evaluator still compiles the
entry program and every module it imports before running them, discarding the
chunk and rejecting any genuine static error, so both backends refuse the same
programs. Imported modules go through `loadOrCompileBytecode`, so a warm cache
makes the check a cache read.

The `--trace-exec` flag writes a one-line note to stderr indicating which path
(`vm` or `evaluator`) handled the script and, on the evaluator path, the
compilation error that triggered the fallback.

### Bytecode module loader

The VM calls into the `ModuleLoader` implementation (`bcloader.Loader` in
`internal/bcloader`) for each `OpImportModule` instruction. The loader:

1. Resolves the module name to a file path via `modules.Resolver`.
2. Reads the source file and looks for a cached `.gbc` chunk. A cached module
   chunk carries everything that would otherwise need the source parsed: its
   signatures with imported type aliases already expanded, the type aliases it
   exports, and the resolved path and SHA-256 of every module it read aliases
   from. If the source hash, those dependency files and any embedded files are
   unchanged, the chunk is used without parsing.
3. Otherwise parses the source, analyses it, compiles it to a `Chunk` and
   writes the cache entry. When an importer's analysis already parsed the
   unchanged source of a module without `embed()` calls, that parse is
   compiled instead of parsing again.
4. Creates a VM, runs the chunk once, and collects the exported values and
   load-time state.
5. Caches the resulting `runtime.Module` so subsequent imports of the same
   module in the same process return the cached value.

For modules that use stateful native functions (HTTP, database, etc.) the loader
holds a shared `evaluator.Evaluator` instance and routes `StatefulNativeCaller`
calls through it.

Cross-module calls after loading acquire an exclusive VM from the declaring
module's pool. Supported synchronous callables use direct external entry;
fallback cases use the established wrapper path. Workers are reset and restored
from the module's live globals before use, write back any reassigned globals on
release, and only recyclable workers are returned to the pool.

---

## Adding a New Feature

The typical path for adding a language feature is:

1. Add any new token types to `internal/token/token.go`.
2. Update `internal/lexer/lexer.go` to emit the new tokens.
3. Add AST node types to `internal/ast/ast.go`.
4. Update `internal/parser/parser.go` to parse the new syntax into AST nodes.
5. Update `internal/semantic/analyzer.go` if the feature involves declarations
   that need structural validation.
6. Implement the feature in `internal/evaluator/evaluator.go`.
7. Add opcode(s) to `internal/bytecode/bytecode.go`.
8. Emit the opcodes in `internal/bytecode/compiler.go`.
9. Handle the opcodes in `internal/bytecode/vm.go`. If a new opcode has
   operands that index the constant pool, list them in `isConstantOperand` so
   `shiftInstructionOperands` relocates them when chunks are merged.
10. If the encoded chunk format changes, bump `Version` in
    `internal/bytecode/bytecode.go` so stale `.gbc` cache files are rejected
    instead of misread.
11. Teach `internal/formatter` the new syntax, so `geblang fmt` preserves it.
12. Add new keywords to the TextMate grammar
    (`vscode-geblang/syntaxes/geblang.tmLanguage.json`);
    `TestGrammarKeywordsMatchTokenKeywords` fails until it matches
    `token.Keywords()`.
13. Add new stdlib functions and their signatures to the editor catalog
    (`internal/native/catalog.go`); the catalog guard tests fail when an engine
    symbol is missing.
14. Native builds (`internal/gocompile`) run an instruction without a compiled form
    on the VM. Add a new instruction to its lists, and give it a Go form if
    programs run it often. `make test-compiled` runs the suite on compiled code.
15. Add parity tests in a new `internal/bytecode/*_parity_test.go` file to
    verify that the evaluator and VM produce the same result, plus a
    Geblang-level test under `tests/`. Extend the generator in
    `fuzz_parity_test.go` when the construct could diverge between backends.
16. Update documentation in `docs/user/` and add examples in `examples/`.

A feature may be prototyped in the evaluator first, but it is not finished until
both backends implement it and the parity (and fuzz) tests agree. Backend
divergence is treated as a bug: the evaluator's fallback exists for constructs
the compiler does not yet handle, not as a place for permanent behaviour
differences.
