# Runtime internals

<!-- docsite:split-from 15-internals.md -->

This chapter continues [Geblang internals](15-internals.md), which follows a program
from source text to a checked syntax tree. Here the tree becomes bytecode and runs:
how values are represented, what the bytecode contains, and how the VM, the
evaluator and memory management work. All source paths are relative to the
repository root.

## Runtime Values: `internal/runtime`

Every value a Geblang program can hold implements the `Value` interface:

```go
type Value interface {
    TypeName() string
    Inspect() string
}
```

`TypeName()` returns the runtime type string (`"int"`, `"string"`, `"list"`,
`"func"`, etc.). `Inspect()` returns a human-readable representation.

### Primitive types

| Go type | Geblang type | Notes |
|---------|-------------|-------|
| `Null{}` | `null` | singleton |
| `Bool{Value bool}` | `bool` | |
| `SmallInt{Value int64}` | `int` | int64 fast path used by the VM |
| `Int{Value *big.Int}` | `int` | arbitrary precision; overflow / large literals |
| `Decimal{Value *big.Rat}` | `decimal` | exact rational arithmetic |
| `Float{Value float64}` | `float` | IEEE 754 double |
| `String{Value string}` | `string` | UTF-8 |
| `Bytes{Value []byte}` | `bytes` | raw byte slice |

`SmallInt` is the int64-backed representation used wherever the value
fits in a signed 64-bit register; the bytecode VM hot path operates on
`SmallInt` without ever touching `runtime.Value` (see `VMValue` below).
`Int` is the arbitrary-precision fallback for overflow and for literals
that do not fit in int64.

`Decimal` uses `math/big.Rat` so that `0.1 + 0.2` produces `0.3`
exactly. Literal `3.14` parses as `Decimal`, not `Float`; `3.14f` is a
`Float`.

### Collection types

| Go type | Geblang type | Notes |
|---------|-------------|-------|
| `List{Elements []Value}` | `list` | ordered, mutable |
| `Dict{Entries map[string]DictEntry}` | `dict` | string-keyed, mutable |
| `Set{Elements map[string]SetEntry}` | `set` | unordered, mutable |
| `Range{Start, End *big.Int, ...}` | `range` | lazy integer sequence |

Dict entries are keyed internally by the string form of the key value, but the
original key value is preserved alongside each entry so the runtime can return
the original type.

### Callable types

`Function` is the evaluator's callable value. It holds the AST parameter list,
body, captured environment, and optional `Native` hook for Go-implemented
functions. `OverloadedFunction` wraps a slice of `Function` values that share a
name; dispatch selects the overload whose parameter count and types match the
call arguments.

`BytecodeFunction` and `BytecodeClosure` are the VM equivalents. They store an
index into the chunk's `Functions` table and (for closures) a slice of captured
upvalues.

### Object types

`Instance` represents a class instance. It holds a pointer to its class
descriptor and a map of field names to values.

`Module` holds an exported name-to-value map and is what `import` statements
bind.

### Special runtime values

`Generator` wraps either a pre-computed value slice or a `next` callback
function, and provides `Next()/(value, bool, error)` iteration. Generator
coroutines in the VM communicate through a Go channel pair.

`DateTimeInstant`, `DateTimeDuration`, `DateTimeZone`, `URLValue`,
`HTTPHeaders`, `HTTPCookie`, `TemplateValue`, and `TemplateEngine` are typed
opaque wrappers for domain-specific native values. They carry type names like
`"datetime.Instant"` so the runtime can dispatch methods on them correctly.

---

## Bytecode Format: `internal/bytecode/bytecode.go`

### Chunk

A `Chunk` is the compiled form of one source file or module. The listing is a
simplified subset of the real struct in `internal/bytecode/bytecode.go`:

```go
type Chunk struct {
    SourceHash   [32]byte      // SHA-256 of the source bytes
    Compiler     string        // version string, for cache invalidation
    Constants    []Value       // literal pool
    Instructions []Instruction // flat instruction array
    Functions    []FunctionInfo
    Classes      []ClassInfo
    Interfaces   []InterfaceInfo
    Exports      []ExportInfo
}
```

All functions, including the top-level script, share the same flat
`Instructions` array. Each `FunctionInfo` holds an `Entry` offset into that
array, so function calls are just an IP jump.

### Instruction

```go
type Instruction struct {
    Operands []int64  // variable-length operand list
    Op       Op       // opcode byte
    Discard  bool     // statement-form store: do not push the stored value
    Column   uint16
    Line     int32
}
```

Operands are 64-bit signed integers. Most opcodes take zero or one operand
(a constant pool index, a local slot, a jump target). Multi-operand instructions
are rare.

A store or increment normally pushes the value it stores, because an
assignment is an expression (`b = (a = 5) + 1`). When it is a statement
(`total = total + i;`, `i++`, a `for (... in ...)` element store), the
compiler sets `Discard` instead of following it with `OpPop`, so the VM
neither pushes nor pops the value.

### Opcodes

The `Op` type is a `byte`, so the instruction set has room for at most 256
opcodes; most of the existing ones are performance-specialised variants of
a more general opcode. Representative examples:

| Opcode | Action |
|--------|--------|
| `OpConstant` | push `Constants[operand]` onto the stack |
| `OpAdd` / `OpSub` / `OpMul` / `OpDiv` | pop two values, push result |
| `OpDefineGlobal` / `OpGetGlobal` / `OpSetGlobal` | named global access |
| `OpDefineLocal` / `OpGetLocal` / `OpSetLocal` | slot-indexed local access |
| `OpCall` | call top-of-stack function with N args |
| `OpMethodCall` | call named method on receiver |
| `OpNativeCall` | call a registered native function |
| `OpBuildList` / `OpBuildDict` / `OpBuildSet` | pop N values, push collection |
| `OpBuildDictConstKeys` | pop N values, push a dict whose string-literal keys were prepared at compile time |
| `OpJump` / `OpJumpIfFalse` | unconditional / conditional branch |
| `OpReturn` | pop return value, restore frame |
| `OpPushExceptionHandler` / `OpPopExceptionHandler` | try/catch frame management |
| `OpThrow` | raise an error value |
| `OpYield` | suspend a generator, send a value to the caller |
| `OpAwait` | suspend an async function until a Task resolves |
| `OpTypeAssert` | runtime check that the top-of-stack value matches a type string |
| `OpMakeClosure` | wrap a function with captured upvalues |
| `OpSetTypeBindings` | bind generic type parameters for the current call frame |
| `OpImportModule` | load and cache a module by name |
| `OpConstructClass` | allocate an instance and call its constructor |
| `OpDefineClass` | register a class descriptor in the global table |

### FunctionInfo

A simplified subset of the real struct:

```go
type FunctionInfo struct {
    Name             string
    TypeParameters   []string   // generic parameter names
    Entry            int64      // offset into Instructions
    ParamNames       []string
    ParamSlots       []int64    // local slot index for each parameter
    ParamTypes       []string   // type strings for runtime checks
    ReturnType       string
    DefaultConstants []int64    // constant pool indices for default values
    UpvalueCount     int64
    LocalCount       int64      // slots to reserve for a call frame
    SharesParentFrame bool      // nested function reusing the parent's slots
    Variadic         bool
    Async            bool
    IsGenerator      bool
    Decorators       []DecoratorMetadata
}
```

### Serialization

`bytecode.Encode(chunk)` serializes a `Chunk` to bytes. The format starts with
the magic bytes `"GEBBC"`, a 2-byte version number, the file's total length,
the SHA-256 source hash, the compiler version and the analysis dependencies
(below), then length-prefixed sections for constants, instructions, functions,
classes, interfaces, and exports. `bytecode.Decode(bytes)` is the inverse;
`bytecode.ReadHeader(path)` reads only the leading fields, which is all a
freshness check of an imported module needs. A file whose size differs from
its recorded length, or whose version differs, is rejected and rebuilt.

The source hash lets the runtime skip recompilation: if the cached `.gbc` file's
hash matches the source file, the cached chunk is loaded directly. Module chunks
also record the files they read imported type aliases from, so an edit to one of
those files invalidates the entry too (see
[Bytecode module loader](15-internals.md#bytecode-module-loader)).
Every cached chunk also records the source modules its cross-module check
read, transitively through their imports, with the path each import resolved
to and a hash of its content. A cached chunk is used only while every one of
them still resolves to the same unchanged file; otherwise the file is checked
and compiled again, so a cached run reports the same errors as an uncached
one. A run reads and hashes each dependency file once and checks each search
path location once, then reuses the answers for every cached chunk that names
them; a file edited while the program is already running is noticed by the
next run.

---

## Bytecode Compiler: `internal/bytecode/compiler.go`

`bytecode.Compile(program, source, version)` is the entry point. It creates a
`Compiler`, walks the AST, and returns a `Chunk`.

### Compiler state

```go
type Compiler struct {
    chunk         Chunk
    loops         []loopContext      // break/continue target stack
    globals       map[string]int64   // name to constant pool index
    globalTypes   map[string]string  // name to type string
    scopes        []map[string]binding // lexical scope stack
    locals        int64              // next local slot
    funcs         map[string][]int64 // name to overload function indices
    classes       map[string]int64   // name to class index
    interfaces    map[string]int64
    enums         map[string]int64
    typeAliases   map[string]*ast.TypeRef
    inFunc        int                // nesting depth for functions
    classStack    []int64            // for `this` inside methods
    finalizers    []finalizerContext // defer/finally cleanup stack
    expectedTypes []string           // declared types of let bindings in scope
    returnTypes   []string           // expected return types of enclosing functions
    reflectFuncs  map[string]DecoratorTarget // decorator metadata
    ...
}
```

### Compilation pass

The compiler does a single forward pass over `program.Statements`. At the end it
patches all forward-reference jump targets by back-filling jump instruction
operands.

For each statement kind the compiler emits a sequence of instructions. A
function declaration, for example:

1. Appends a new `FunctionInfo` entry to `chunk.Functions`.
2. Saves the current emit position and emits an `OpJump` placeholder to skip
   over the function body.
3. Records the function entry point, then compiles the body.
4. Emits `OpReturn` at the end.
5. Patches the `OpJump` operand to point past the function body.
6. Emits `OpDefineGlobal` (or `OpDefineLocal`) to bind the function value in the
   current scope.

Local variable scopes are managed with a stack of maps (`scopes`). Each `let`
binding allocates the next `locals` slot, recorded in the innermost scope map.
Reads and writes emit `OpGetLocal`/`OpSetLocal` with the slot number. At scope
exit the slot count is not reclaimed immediately (the VM allocates a fixed local
array per call frame).

Closures are compiled as functions with a non-zero `UpvalueCount`. The compiler
identifies captured variables and emits `OpMakeClosure` with a list of upvalue
indices.

Type strings (for `OpTypeAssert`, `ParamTypes`, `ReturnType`) are produced by
`bytecodeTypeNameForParam`, which flattens a `TypeRef` tree into a string like
`"list<int>"`, `"?string"`, or `"dict<string,list<float>>"`. Nested generic
types are serialized with brackets, and the VM parses them back with
bracket-depth-aware helpers.

---

## VM: `internal/bytecode/vm.go`

### VM state

```go
type VM struct {
    chunk             Chunk
    curMod            *ModuleContext
    stdout            io.Writer
    stack             []runtime.VMValue // operand stack (tagged union)
    globals           []runtime.VMValue // indexed by global slot
    curGlobals        []runtime.VMValue
    localsStack       []runtime.VMValue // all frames' locals in one slice
    currentFrameBP    int               // base pointer: this frame's slot 0
    frames            []callFrame       // call stack
    defers            [][]deferredAction
    exceptionHandlers []exceptionHandler
    pendingThrow      *runtime.Error
    moduleLoader      ModuleLoader
    statefulNative    StatefulNativeCaller
    natives           *native.Registry
    ...
}
```

Locals for every active frame live in a single `localsStack`; each frame's
slot `n` is `localsStack[currentFrameBP + n]`. A call advances the base
pointer rather than copying a per-frame slice (see Call frame, below).
`curMod` currently identifies the chunk metadata used by opcode helpers and
`curGlobals` aliases the execution's globals. They are execution-local views,
not a mechanism for switching one active VM between modules.

The stack / locals / globals slices hold `runtime.VMValue`
(`internal/runtime/vmvalue.go`), a 32-byte tagged union with an inline
int64 payload and an interface-typed boxed fallback:

```go
type VMValue struct {
    Kind  VMKind        // 1-byte tag (Null, Bool, SmallInt, Float, Boxed, ...)
    I64   int64         // SmallInt payload / bool 0|1 / Float64bits
    Boxed runtime.Value // catch-all for List, Dict, Class, Instance, Int, Decimal, ...
}
```

This representation removes the two `runtime.SmallInt` heap
allocations per integer arithmetic step that a `runtime.Value`
interface previously imposed. The fast paths for `OpAddInt`,
`OpSubInt`, `OpLessInt`, the fused jump-compare opcodes, and the
load-op-store opcodes all operate on the `Kind == VMKindSmallInt`
case inline. Any non-primitive value takes the `VMKindBoxed`
fallback and routes through the same `runtime.Value` interface
used by the evaluator, preserving identity through `ToValue()` /
`VMValueFromValue()` at the boundary.

### Call frame

```go
type callFrame struct {
    returnIP     int
    basePointer  int                // this frame's slot 0 in localsStack
    localCount   int                // slots reserved for this frame
    typeBindings map[string]string  // generic type parameter bindings
    generator    chan vmGeneratorItem
    functionName string
    callLine     int
    ...
}
```

Each function call pushes a new `callFrame`. `returnIP` is the instruction index
to resume after the call returns. `basePointer` records where this frame's
locals begin in the shared `localsStack`, and `localCount` how many slots it
reserves; on return the VM restores the caller's base pointer and truncates the
locals stack. `typeBindings` holds generic type parameter names resolved to
concrete type strings for the duration of the call, populated by
`OpSetTypeBindings`.

### Run loop

`vm.Run()` is a simple fetch-decode-execute loop:

```go
ip := 0
for ip < len(vm.chunk.Instructions) {
    instr := vm.chunk.Instructions[ip]
    ip++
    switch instr.Op {
    case OpConstant:
        vm.pushVM(runtime.VMValueFromValue(vm.chunk.Constants[instr.Operands[0]]))
    case OpAddInt:
        // SmallInt fast path: operate on the inline I64 field, no boxing.
        ...
    // ... ~240 cases
    }
}
```

The stack grows upward; `pushVM` appends a `VMValue` to the slice and `popVM`
removes from the end. All arithmetic, comparisons, collections, control flow,
function calls, and error handling are implemented as opcode handlers in this
loop.

A handful of opcodes operate on `VMValue` directly without round-tripping
through `runtime.Value`:

- **Integer fast paths**: `OpAddInt`, `OpSubInt`, `OpMulInt`,
  `OpModInt`, `OpLessInt`, `OpGreaterInt`, `OpEqualInt`, `OpIncLocalInt`,
  `OpDecLocalInt`. Each checks `Kind == VMKindSmallInt` on its operands
  and performs the arithmetic on the inline `I64` field. Overflow falls
  back to `runtime.Int` (big.Int) promotion.
- **Fused compare-and-branch**: `OpJumpIfNotLessInt`,
  `OpJumpIfNotEqualInt`, etc. A single opcode pops two SmallInts and
  jumps when the underlying boolean condition is false, removing the
  intermediate Bool push/pop.
- **Fused load-op-store**: `OpAddLocalIntLocal`, `OpAddGlobalIntConst`,
  etc. Cover the `a = a + b` / `a = a + N` pattern with a single
  instruction.

The compiler emits these specialised opcodes whenever both operands
are statically typed as `int`; otherwise the generic dispatch path
runs and routes through `runtime.Value`.

### Function calls

`OpCall` pops N arguments and the callee value, then dispatches:

- If the callee is a `runtime.Function` (evaluator-style), it calls back into
  the evaluator via `StatefulNativeCaller`.
- If the callee is a `FunctionInfo` index, it pushes a new `callFrame` with the
  function's locals pre-allocated, sets `ip` to `Entry`, and continues the loop.
- For native functions, `startFunction` calls the registered Go function
  directly.
- For closures, captured upvalues are loaded into the new frame's leading
  slots before entering the body. Upvalues are shared `runtime.BytecodeCell`
  boxes, so an assignment to a captured variable is visible through every
  closure that captured it; a fresh `let` (including one re-run each loop
  iteration) binds a new value rather than writing through an existing box.
  The first assignment made while a task is running moves the variable into a
  `runtime.SharedVar` held by the box.

Type checking at call sites is done in `startFunction` using
`matchVMValueToTypeSpec`, which matches a value against a parsed type spec.
Generic type parameters in `typeBindings` are skipped during element-level
checks.

#### Frame-local storage

The VM keeps every active frame's locals in one shared `localsStack` slice and
gives each frame a `basePointer` into it, so entering a callee advances the base
pointer instead of copying a per-frame slice. A call reserves `localCount` slots
above the base pointer (growing the slice when needed) and a return truncates
back to the caller's region. This replaced an earlier per-call deep copy of the
locals slice that showed up as `runtime.duffcopy` in profiles of
recursion-heavy workloads.

### Generators

A generator function runs in a separate goroutine. When the VM compiles a
generator call it creates a Go channel pair. The generator goroutine runs the
function body, sending each yielded value on the channel. The outer VM receives
values through `OpIterNext`, which reads from the channel, and signals
completion through `OpIterClose`.

### Exception handling

`OpPushExceptionHandler` pushes an `exceptionHandler` onto a stack, recording
the instruction offset of the handler code. When an error is thrown (either by
`OpThrow` or a runtime operation), the VM unwinds to the nearest handler and
jumps to its offset. `OpPopExceptionHandler` removes the handler when the
protected block exits normally. Uncaught throws propagate as a Go error from
`Run()`.

### Deferred calls

`defer` statements push `deferredAction` values onto a per-scope slice. When a
function returns or a try block exits, the VM pops and executes all deferred
actions in reverse order.

### Module loading

`OpImportModule` calls `ModuleLoader.LoadModule(canonical, alias)`. The loader
compiles (or loads from cache) the target module's chunk, runs it in a fresh VM,
captures its initialized globals and decorator/interface state, and returns the
exported `runtime.Module`. Modules are cached after first load.

An imported callable retains its declaring module and function/class index.
Calling it from another chunk routes through the module loader. The loader owns
a pool of idle worker VMs per module and acquires one exclusive worker VM for
each active call. A pool grows with the number of concurrent calls; workers
that stay unused for a full trim period (about 10 seconds) are released, down
to a floor of two, so a server's memory falls back after a burst. It resets the worker, restores the module's live globals and runtime
metadata, enters supported synchronous callables directly, and returns a clean,
non-escaped worker to the pool. This removes synthetic wrapper-bytecode
construction while preserving the rule that mutable VM execution state is
owned by one goroutine.

Direct entry covers ordinary synchronous functions, closures, constructors,
instance methods, and static methods. Decorated, raw, generator, async, and
other special cases retain fallback paths where their lifetime or dispatch
semantics require them. A generator or async task creates its own execution
before its goroutine starts; a suspended or running task must never refer to a
worker that has returned to a pool.

A fallback call runs on a pooled wrapper VM. All wrapper VMs of a module share
one read-only copy of the module's code followed by a two-instruction entry
point. Each VM holds only its call's short sequence (the argument loads and the
call), which the entry point runs, so pooling more wrapper VMs adds no copies
of the module code.

A cross-module call writes its dirty global slots back to the loader's
canonical module record, so a later call observes them. This includes a call
that throws: the assignments it made before the throw are still written back,
matching the evaluator's immediate mutation, whether the call reached the
module directly, through an inherited method, or as a callback run on a
wrapper VM. A synchronous re-entrant call
(host -> module -> callback -> back into the same module, all on one goroutine)
shares the in-flight worker and so observes the outer call's pending
assignments. A call into a module whose globals are live on a VM already on
the call chain (the entry script, or a module running further up the chain)
works on a copy of that VM's globals and writes its assignments back to it,
so a bound method value or a `reflect.method` handle sees and updates the same
state as a direct call. A generator reloads module globals each time it is
advanced, from the code advancing it (or, if that code runs in another module,
from the module's live state), and writes its own assignments back before each
`yield` and when it finishes. Snapshot and write-back copies are serialized, but execution occurs
outside that lock.

This copying is only correct while one goroutine runs the program. Just before
the first task, shared server handler or `watch` callback starts, every global
slot that some instruction reassigns, or that is not declared yet, is replaced by
a `runtime.SharedVar` in all places that hold the module's globals: the main VM,
the module records and the VMs on the call chain. From then on every copy of the
slot points at the same variable, so there is nothing to write back. The dispatch
loop needs no extra check: a slot holding a `SharedVar` fails the inline fast
paths as any boxed value does, and the slower path resolves it. Slots that are
never reassigned stay plain values. `SharedVar` keeps each kind of value in its
own word, so an assignment that keeps the kind is one atomic store, and a change
of kind marks the variable busy for a moment instead of tearing.

An isolated request copies the values out of the program's variables, and gets
`SharedVar`s of its own if it starts a task. A read and a later assignment are
still two steps, so coordinate tasks through a primitive such as `store.Store`.

Published module records and VM pools are concurrency-safe, and cross-module
dispatch reads a stable snapshot of the base search paths, so dispatching an
already-loaded module is race-free even while another module lazily loads on a
different goroutine. Loads themselves serialize on the loader's load lock;
loading the module graph before accepting concurrent work remains the simplest
model.

---

## Evaluator: `internal/evaluator`

The evaluator is a tree-walking interpreter that executes the AST directly
without compilation. It is the runtime for the `--disable-vm` mode, the
`geblang test --runtime=evaluator` lane, and the fallback when the bytecode
compiler does not yet support a construct. (`geblang test` runs on the bytecode
VM by default.) The evaluator and VM are held to strict output parity (enforced by
the parity and fuzz suites in `internal/bytecode`); a language feature is not
considered done until both backends implement it and parity tests pass.

The main types are `Evaluator` (holds stdlib registrations, import caches, and
the evaluator configuration) and `Session` (wraps an `Evaluator` and an
`Environment` for one REPL session or script run).

`evalExpression(expr, env)` and `evalStatements(stmts, env)` are the core
recursive functions. They return a `runtime.Value` and an `error`.

Control-flow signals (return, break, continue, throw, exit) are communicated
as a `signal` struct rather than a Go error, avoiding the need to unwrap
errors at each level:

```go
type signal struct {
    kind     string        // "return", "break", "continue", "throw"
    value    runtime.Value // return or thrown value
    thrown   runtime.Value
    exited   bool
    exitCode int
}
```

The evaluator handles all the same language features as the VM but through direct
Go function calls rather than opcode dispatch.

### Builtin modules

The evaluator implements stateful standard library modules (HTTP client, database,
filesystem, Redis, templates, etc.) as Go structs with method maps. Each module
is registered in `e.builtins` under its canonical name and provides a
`map[string]builtinFunction` of callable entries. Module functions receive
`[]runtime.Value` arguments and return `(runtime.Value, error)`.

---

## Memory management

Geblang runtime values (strings, bytes, lists, dicts, instances) are ordinary Go
objects, so the Go garbage collector reclaims them automatically once no Geblang
reference remains - there is no separate Geblang heap or manual `free`. Dropping
the last reference (a variable going out of scope, overwriting it, removing it
from a collection) is all that is needed; the collector does the rest.

Two things are worth knowing for long-running servers:

- **Returning memory to the OS.** After a burst of large allocations (e.g. a
  server buffering many photo uploads), the Go runtime reclaims the heap but does
  not immediately hand the pages back to the operating system, so RSS plateaus at
  the burst high-water mark. A running program therefore starts a background
  memory sweeper that, on a cadence, runs a GC and returns freed pages to the OS
  (`runtime/debug.FreeOSMemory`) when the heap has grown notably or Go is holding
  a notable amount of freed-but-unreturned memory. It is on by default and tuned
  with environment variables:

  | Variable | Default | Effect |
  |---|---|---|
  | `GEBLANG_GC` | on | Set to `off` (or `0`/`false`) to disable the sweeper |
  | `GEBLANG_GC_INTERVAL` | `10s` | How often the sweeper checks (any Go duration) |
  | `GEBLANG_GC_THRESHOLD_MB` | `16` | Heap growth / unreturned slack that triggers a sweep |

  The sweeper skips a check when the program ran two or more collections since
  the previous one: a busy program would soon reuse the pages, so returning them
  would only cost page faults. The first three quiet checks after a busy one
  always sweep, so memory freed shortly after a burst (idle VMs released by the
  pools, for example) also goes back to the OS within about 30 seconds. The
  sweep is a no-op for short scripts (they exit before the first tick) and
  costs only a periodic `ReadMemStats` while idle.

- **Forcing a collection.** `profile.gc()` runs a GC cycle on demand; useful right
  after dropping a large object when you want the space reclaimed immediately
  rather than at the next automatic cycle. (Note the one-letter difference: the
  `profile` module here controls GC, while the separate `profiler` module is for
  CPU/heap measurement - `profiler.snapshot()` / `profiler.delta()`.)

Resources backed by an OS handle - open files, sockets, database connections,
streaming response bodies - are not pure memory and should be released explicitly
with their `close()` method (typically via `defer`) so the underlying handle is
freed promptly rather than at program shutdown. Class destructors
(`func ~ClassName()`) also run cleanup at teardown.

---
