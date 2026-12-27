package evaluator

import (
	"bufio"
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"math/big"
	"net"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"geblang/internal/ast"
	"geblang/internal/binding"
	"geblang/internal/bytecode"
	"geblang/internal/concurrent"
	"geblang/internal/desugar"
	"geblang/internal/inheritance"
	"geblang/internal/limits"
	"geblang/internal/modules"
	"geblang/internal/native"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"geblang/internal/typealias"

	tomllib "github.com/BurntSushi/toml"
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
	yamllib "gopkg.in/yaml.v3"
	_ "modernc.org/sqlite"
)

type Result struct {
	ExitCode int
	Exited   bool
	// ExitDestructor names the class whose destructor called sys.exit during the exit sweep.
	ExitDestructor string
}

const DefaultMaxCallDepth = runtime.DefaultCallDepth

type Evaluator struct {
	moduleStaticChecker ModuleStaticChecker
	forwardTypes        *forwardTypeScope
	typeNameScopes      map[string]func(*ast.TypeRef) *ast.TypeRef
	typeDeclarations    map[string]func(string) bool
	// ambientTypes resolves the native types a module names without importing them.
	ambientTypes          map[string]func(string) (string, bool)
	decoratorTypeBindings map[string]string
	// boundWrapperCalls pair a bound-method decorator wrapper's own receiver with the decorated call's receiver.
	boundWrapperCalls []boundWrapperCall
	stdout            io.Writer
	stderr            io.Writer
	// processStdout/processStderr are the original streams; redirects and captures never replace them.
	processStdout io.Writer
	processStderr io.Writer
	input         *consoleInput
	// declAnnotation distinguishes a declaration annotation from other
	// expected-type contexts (return position, arg hints) by pointer identity.
	declAnnotation *ast.TypeRef
	// pendingEnumThis binds `this` to a non-Instance receiver (an enum
	// variant) for the next method body; consumed at call-env setup.
	pendingEnumThis runtime.Value
	// enumThisForChild carries the enum receiver into a generator/async
	// child evaluator, which runs the body on its own goroutine.
	enumThisForChild runtime.Value
	imports          map[string]bool
	importNames      map[string]string
	// nativeTypeModules caches native modules by path for type lookups; children share it.
	nativeTypeModules *sync.Map
	currentModule     string
	entryModule       string
	topModule         string
	modulePaths       []string
	program           *modules.Program
	modules           map[string]*runtime.Module
	loading           map[string]bool
	modulePrograms    map[string]*ast.Program
	// typeSources holds the modules read for their types while a module loads.
	typeSources          map[string]*ast.Program
	manifests            map[string]*packageManifest
	natives              *native.Registry
	builtins             map[string]map[string]builtinFunc
	testClass            *runtime.Class
	httpRequestClass     *runtime.Class
	httpResponseClass    *runtime.Class
	httpClientClass      *runtime.Class
	httpBuilderClass     *runtime.Class
	httpCookieJarClass   *runtime.Class
	httpFetchStreamClass *runtime.Class
	processClass         *runtime.Class
	processResultClass   *runtime.Class
	dbConnectionClass    *runtime.Class
	dbTransactionClass   *runtime.Class
	dbStatementClass     *runtime.Class
	dbRowsClass          *runtime.Class
	errorClassParents    map[string]string
	// globalClasses is the cross-module class registry. Every user
	// class registers here at definition time so reflect.class(name)
	// from any module can find it.
	globalClasses map[string]*runtime.Class
	// moduleClasses keys every user class by "module.Name" so same-named classes stay distinct.
	moduleClasses      map[string]*runtime.Class
	classModulesByName map[string][]string
	// classOrder and moduleLoadOrder give reflect.classes() the VM's order.
	classOrder      []*runtime.Class
	moduleLoadOrder []string
	// moduleInterfaces and interfaceModulesByName mirror the class registry for reflect.interface.
	moduleInterfaces       map[string]*runtime.Interface
	interfaceModulesByName map[string][]string
	moduleEnums            map[string]*runtime.EnumDef
	enumModulesByName      map[string][]string
	stringAppendMu         sync.Mutex
	stringAppend           runtime.StringAppender
	// Cross-module function registry mirroring globalClasses, so
	// reflect.function(name) resolves an imported module's export.
	exportedFunctions map[string]map[string]runtime.Value
	// undecoratedTopLevel holds hoisted top-level functions whose decorators run when their declaration is reached.
	undecoratedTopLevel map[*ast.FunctionStatement]runtime.Function
	// Identifier name -> original class name for class identifiers
	// that a class decorator rebound to a callable. Used by
	// applyCallableValue to stamp the returned instance.
	decoratedClassIdents map[string]string
	deferFrames          []*deferFrame
	yieldFrames          []*yieldFrame
	callStack            []evalFrame
	profileTick          uint64 // the profiling tick this evaluator last sampled at
	debugPath            string
	builtinFunctionsOnce sync.Once
	currentLine          int // most recent statement/call/throw line, for error attribution
	hofCallLine          int // call-site line of the primitive HOF dispatching a callback, so the caller frame's trace line is the HOF call site, not a stale callback line
	topLevelLine         int // line of the call that left the top-level frame
	faultLine            int // line of the innermost expression a pending untraced fault came from
	callDepth            int
	callBody             *runtime.CallBody // the task or generator body callDepth belongs to
	maxCallDepth         int
	// classStack tracks the lexical class of the currently executing
	// method/constructor. `parent(...)` resolves to the parent of the top of
	// this stack rather than to `this.Class.Parent`, so that calling
	// `parent(msg)` inside e.g. AppError's body always dispatches to Error,
	// not back to AppError, regardless of the runtime class of `this`.
	classStack []*runtime.Class
	// literalArgMask carries a selector call's integer-literal argument positions into evalMethodCall.
	literalArgMask []bool
	// literalResult records whether the expression being evaluated yielded one of its integer-literal result branches.
	literalResult  *bool
	branchLiterals branchLiteralArgs
	// lifetime owns the destructor-bearing instances this evaluator makes.
	lifetime *runtime.Lifetime
	// ownsLifetime marks the evaluator whose cleanup ends lifetime.
	ownsLifetime bool
	// entry is the server entry this evaluator is the scope of, if any.
	entry           *serverEntry
	args            []string
	debug           *debugState
	threadID        int
	debugSuppressed int // > 0: callDebugHook/startDebugThread are no-ops
	debugEvalCancel <-chan struct{}
	parent          *Evaluator
	// detachedID names the task, generator or callback body this child runs, for rethrow tracking.
	detachedID uint64
	// detachedCallback marks a child running on its own goroutine, outside any VM call that could forward a receiver.
	detachedCallback bool
	// isolation is the isolated server request this evaluator runs inside, nil outside one.
	isolation *requestIsolation
	// entryEnv is the entry program's top-level scope.
	entryEnv            *runtime.Environment
	AssertionsDisabled  bool
	vmDispatcher        MethodDispatcher
	builtinTypesMu      sync.Mutex
	builtinTypesReady   atomic.Bool
	messaging           *messagingState
	rowMapCache         *sync.Map
	httpStreamRespClass *runtime.Class
	onnxClass           *runtime.Class
	browserClassCache   *runtime.Class
	pageClassCache      *runtime.Class
	contextClassCache   *runtime.Class
	ffi                 *ffiState
	*handleStore
	scope   *Evaluator
	ownedMu sync.Mutex
	owned   map[int64]struct{}
}

type builtinFunc func(call *ast.CallExpression, args []runtime.Value) (runtime.Value, error)

// MethodDispatcher is implemented by the VM so the evaluator can call methods
// on VM-owned instances and run test classes compiled to bytecode.
type MethodDispatcher interface {
	programHost
	RunTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string) (runtime.Value, error)
	PatchNative(module, name string, fn native.Function)
	UnpatchNative(module, name string)
	NativeSnapshot() map[string]native.Function
	RestoreNatives(snapshot map[string]native.Function)
	RuntimeClassFor(class runtime.BytecodeClass) (*runtime.Class, bool)
	CallableArity(fn runtime.Value) (required, max int, variadic, ok bool)
	RowMapFieldsFor(class runtime.Value) (runtime.Value, string, []native.RowMapField, error)
}

type httpClientHandle struct {
	client           *http.Client
	baseURL          string
	headers          http.Header
	maxResponseBytes int64
	phase            httpPhaseTimeouts
}

type httpFetchStreamHandle struct {
	ch    chan runtime.Value
	total int
	mu    sync.Mutex
	read  int
}

// dbRowsHandle backs one Rows value, which owns it through its NativeObject
// payload; Evaluator.dbRows only tracks open handles weakly for the shutdown
// sweep, so an abandoned Rows is collected with its cached rows.
type dbRowsHandle struct {
	// owner and id locate the handle's weak entry in owner.dbRows.
	owner   *Evaluator
	id      int64
	cancel  context.CancelFunc
	rows    *sql.Rows
	columns []string
	kinds   []sqlColumnKind
	current runtime.Value
	// cache backs all/get/first random access; empty and unused until one
	// of those is called, so a plain next()/row() scan stays O(1) memory.
	cache      []runtime.Value
	caching    bool
	prefetched runtime.Value
	// streaming is set once next() or for-in steps the cursor; random access
	// on a non-streaming handle drains it so the connection is released.
	streaming bool
	closed    bool
	exhausted bool
	capture   *native.CaptureEvent
	fetched   int64
}

type dbStmtHandle struct {
	db         *sql.DB
	stmt       *sql.Stmt
	driver     string
	paramNames []string
	sql        string
}

type dbTxHandle struct {
	ctx    context.Context
	cancel context.CancelFunc
	tx     *sql.Tx
	driver string
	db     *sql.DB
	owner  dbTxOwner
}

type processHandle struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser
	cancel context.CancelFunc
}

type ioStreamHandle struct {
	console   *consoleInput
	name      string
	reader    io.Reader
	writer    io.Writer
	closer    io.Closer
	memory    *memoryStream
	restore   func()
	closed    bool
	bufReader *bufio.Reader
	network   bool
	process   bool
}

type netHandle struct {
	listener net.Listener
	conn     net.Conn
	packet   net.PacketConn
}

// netServerHandle owns an accept-loop goroutine for net.serve. The
// goroutine exits when the listener is closed; stopServerHandle
// closes the listener and waits for the goroutine to drain.
type netServerHandle struct {
	listener net.Listener
	wg       sync.WaitGroup
	stopped  bool
	pool     *concurrent.Pool
}

// sshClientHandle wraps an established ssh.Client plus a lazily
// created sftp.Client (shared across SFTP calls on the same
// connection).
type sshClientHandle struct {
	client  *ssh.Client
	sftpMu  sync.Mutex
	sftpCli *sftp.Client
	closed  bool
}

// sshSessionHandle wraps a long-running ssh.Session whose stdin /
// stdout / stderr have been wired to streamable pipes. Mirrors
// processHandle for proc.spawn.
type sshSessionHandle struct {
	session *ssh.Session
	stdin   io.WriteCloser
	stdout  io.Reader
	stderr  io.Reader
}

// sshTunnelHandle owns the accept-loop goroutine for a local or
// remote port forward.
type sshTunnelHandle struct {
	listener net.Listener
	wg       sync.WaitGroup
	stopped  bool
}

type httpServerHandle struct {
	server   *http.Server
	listener net.Listener
	// done yields what Serve returned, which a graceful stop makes return before the requests end.
	done chan error
	// stopped is closed once the server has failed or a stop has completed; stopErr is the failure.
	stopped  chan struct{}
	stopOnce sync.Once
	stopErr  error
	pool     *concurrent.Pool
	certPEM  []byte // served TLS certificate (PEM); nil for plain HTTP
	inflight *serverInflight
}

type httpStreamHandle struct {
	writer  http.ResponseWriter
	flusher http.Flusher
	closed  bool
}

type jsonStreamReader struct {
	decoder   *json.Decoder
	exponents runtime.ExponentBudget
	stack     []jsonContext
	pending   runtime.Value
	done      bool
}

type jsonContext struct {
	kind      byte
	expectKey bool
}

type xmlStreamReader struct {
	decoder *xml.Decoder
	pending runtime.Value
	done    bool
	source  string
	depth   int
	roots   int
}

type csvStreamReader struct {
	reader  *csv.Reader
	pending runtime.Value
	done    bool
	row     int64
}

type yamlStreamReader struct {
	decoder            *yamllib.Decoder
	pending            runtime.Value
	queue              []runtime.Value
	done               bool
	allowDuplicateKeys bool
}

type processSpec struct {
	command string
	args    []string
	cwd     string
	env     map[string]string
	timeout time.Duration
}

type traceSpan struct {
	name         string
	start        time.Time
	end          time.Time
	ended        bool
	attrs        map[string]runtime.Value
	events       []traceEvent
	traceID      []byte // 16 bytes; empty for legacy spans created before OTLP support
	spanID       []byte // 8 bytes
	parentSpanID []byte // 8 bytes; empty for root spans
}

type traceEvent struct {
	name  string
	at    time.Time
	attrs map[string]runtime.Value
}

type webApp struct {
	mu                sync.Mutex
	routes            []webRoute
	staticRoutes      map[webRouteKey]webRoute
	dynamicRoutes     map[webRouteKey][]webRoute
	beforeMiddlewares []runtime.Value
	middlewares       []runtime.Value
	headerPolicy      *webHeaderPolicy
}

type webRouteKey struct{ method, path string }

type webRoute struct {
	parts   []string
	ordinal int
	method  string
	path    string
	handler runtime.Value
}

// leveledSink receives the log level too, for sinks (syslog) whose framing depends on severity.
type leveledSink interface {
	WriteLevel(level, line string) error
}

type loggerHandle struct {
	target   string
	writer   io.Writer
	closer   io.Closer
	handler  *runtime.Instance
	leveled  leveledSink
	minLevel atomic.Int32
}

type deferredCall struct {
	expr ast.Expression
	env  *runtime.Environment
	line int
}

type deferFrame struct {
	calls []deferredCall
}

type evalFrame struct {
	path     string
	module   string
	name     string
	line     int
	callLine int // source line of the call that entered this frame
	fn       *runtime.Function
	env      *runtime.Environment // environment at function entry (for per-frame variable inspection)
}

type yieldFrame struct {
	values []runtime.Value
	pipe   *runtime.GeneratorPipe
	check  *yieldCheck
	// held is nil while the generator waits at a yield: its handle has it then.
	held *heldValues
}

// heldValues are the values one generator body holds. While it waits its goroutine must not reach them, so a dropped generator goes in the same collection as the ones only it holds.
type heldValues struct {
	// open are the generators its loops are walking, outermost first.
	open []*runtime.Generator
	// calls is set while the values below are put aside too.
	calls  bool
	scopes []runtime.ScopeContents
	env    *runtime.Environment
	defers []*deferFrame
}

// generatorWalk finds a loop's generator without holding it.
type generatorWalk struct {
	frame *yieldFrame
	index int
}

func (e *Evaluator) walk(generator *runtime.Generator) generatorWalk {
	frame := &yieldFrame{}
	if n := len(e.yieldFrames); n > 0 {
		frame = e.yieldFrames[n-1]
	}
	if frame.held == nil {
		frame.held = &heldValues{}
	}
	frame.held.open = append(frame.held.open, generator)
	return generatorWalk{frame: frame, index: len(frame.held.open) - 1}
}

func (w generatorWalk) generator() *runtime.Generator { return w.frame.held.open[w.index] }

func (w generatorWalk) end() {
	clear(w.frame.held.open[w.index:])
	w.frame.held.open = w.frame.held.open[:w.index]
}

type yieldCheck struct {
	name       string
	elem       *ast.TypeRef
	typeParams map[string]bool
	bindings   map[string]string
}

type signal struct {
	value    runtime.Value
	thrown   *runtime.Error
	exited   bool
	exitCode int
	kind     string
}

type thrownError struct {
	value runtime.Error
}

// destructorFailure recovers the typed throw from a destructor error; non-throw faults class as RuntimeError.
func destructorFailure(err error) runtime.Error {
	var thrown thrownError
	if errors.As(err, &thrown) {
		return thrown.value
	}
	return runtime.NewRecoverableError(err)
}

// uncaughtFromError converts a top-level thrownError exit to the canonical contract; other errors pass through.
func uncaughtFromError(err error) error {
	var thrown thrownError
	if errors.As(err, &thrown) {
		return uncaughtFromThrown(thrown.value)
	}
	return err
}

func uncaughtFromThrown(v runtime.Error) *runtime.UncaughtError {
	return &runtime.UncaughtError{
		Class:          v.Class,
		Message:        v.Message,
		ErrorLine:      v.ErrorLine,
		Frames:         runtime.CollapseFrames(v.TraceFrames),
		TopLevelLine:   v.TopLevelLine,
		TopLevelSource: v.TopLevelSource,
	}
}

func (e thrownError) Error() string {
	return e.value.Inspect()
}

// ErrorClass exposes the carried Geblang error class so the VM /
// other native call sites can preserve the typed throw across the
// native-to-script boundary via runtime.TypedError.
func (e thrownError) ErrorClass() string {
	return e.value.Class
}

func (e thrownError) Thrown() runtime.Error { return e.value }

func New(stdout io.Writer) *Evaluator {
	return NewWithArgs(stdout, nil)
}

func NewWithArgs(stdout io.Writer, args []string) *Evaluator {
	return NewWithArgsAndModulePaths(stdout, args, nil)
}

func newEvaluatorCore(stdout io.Writer, args []string, modulePaths []string) *Evaluator {
	e := newEvaluatorShell(stdout, args, modulePaths)
	e.program = modules.NewProgram(modules.EntryImporter("", "", e.modulePaths))
	e.imports = map[string]bool{}
	e.importNames = map[string]string{}
	e.modulePrograms = map[string]*ast.Program{}
	e.manifests = map[string]*packageManifest{}
	e.handleStore = newHandleStore()
	e.messaging = &messagingState{}
	e.rowMapCache = &sync.Map{}
	e.nativeTypeModules = &sync.Map{}
	e.useOwnLifetime(runtime.NewProgramLifetime())
	return e
}

// newEvaluatorShell builds everything except the state childForCallback takes from its parent, so a per-request child does not allocate it only to discard it.
func newEvaluatorShell(stdout io.Writer, args []string, modulePaths []string) *Evaluator {
	if stdout == nil {
		stdout = io.Discard
	}
	e := &Evaluator{stdout: stdout, stderr: os.Stderr, modulePaths: append([]string(nil), modulePaths...), modules: map[string]*runtime.Module{}, loading: map[string]bool{}, maxCallDepth: runtime.CallDepthLimit(), args: append([]string(nil), args...), ffi: newFFIState(), natives: native.NewBuiltinRegistry(), errorClassParents: map[string]string{}, globalClasses: map[string]*runtime.Class{}, moduleClasses: map[string]*runtime.Class{}, classModulesByName: map[string][]string{}, exportedFunctions: map[string]map[string]runtime.Value{}, decoratedClassIdents: map[string]string{}}
	e.processStdout, e.processStderr = e.stdout, e.stderr
	e.scope = e
	e.natives.SetConversionContext(native.ConversionContext{InstanceInvoker: e.isolatedInstanceInvoker, ClassDeserializer: e.isolatedClassDeserializer, ClassFields: e.classFieldsForConversion, ResolveType: e.resolveConversionType, StreamWriter: e.WriteStream, CopyHooks: e.copyHooks()})
	return e
}

func (e *Evaluator) ensureBuiltinFunctions() {
	e.builtinFunctionsOnce.Do(func() {
		modules := e.builtinModules()
		if policy := native.ActiveRestriction(); policy != nil {
			restrictBuiltins(policy, modules)
		}
		e.builtins = withTestPatches(modules)
	})
}

// NewWithArgsAndModulePaths builds a root evaluator; newEvaluatorCore installs its serialize/deserialize context on its own native registry, so concurrent or independent evaluators never cross-dispatch.
func NewWithArgsAndModulePaths(stdout io.Writer, args []string, modulePaths []string) *Evaluator {
	e := newEvaluatorCore(stdout, args, modulePaths)
	e.stderr, e.processStderr = limits.Stderr(), limits.Stderr()
	e.input = newConsoleInput(os.Stdin)
	return e
}

// isolatedInstanceInvoker dispatches a native instance callback (e.g. __serialize) on a fresh child evaluator so concurrent calls never share the root's mutable call state. lookupMethod is read-only, so the existence check avoids a child clone for instances without the method.
func (e *Evaluator) isolatedInstanceInvoker(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error) {
	if instance == nil || instance.Class == nil {
		return nil, false, nil
	}
	if _, ok := lookupMethod(instance.Class, method); !ok {
		return nil, false, nil
	}
	result, ok, err := e.childInScope().invokeInstanceMethod(instance, method, args)
	return result, ok, detached(err)
}

// isolatedClassDeserializer deserializes on a fresh child evaluator for the same reason.
func (e *Evaluator) isolatedClassDeserializer(classValue runtime.Value, value runtime.Value, budget *runtime.ExponentBudget) (runtime.Value, error) {
	result, err := e.childInScope().deserializeIntoClass(classValue, value, budget)
	return result, detached(err)
}

// deserializeIntoClass implements native.ClassDeserializer for
// the tree-walking evaluator. Tries static __deserialize__ first;
// falls back to positional constructor calls with dict keys
// matched against constructor parameter names.
func (e *Evaluator) classFieldsForConversion(classValue runtime.Value) ([]native.ClassFieldInfo, error) {
	var bindings map[string]string
	if bound, isBound := classValue.(runtime.BoundClass); isBound {
		classValue = bound.Class
		if class, ok := classValue.(*runtime.Class); ok {
			bindings = boundTypeBindings(class, bound.TypeArgs)
		}
	}
	class, ok := classValue.(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
	}
	seen := map[string]bool{}
	var out []native.ClassFieldInfo
	for c := class; c != nil; c = c.Parent {
		for _, field := range c.Fields {
			if seen[field.Name] {
				continue
			}
			seen[field.Name] = true
			out = append(out, native.ClassFieldInfo{Name: field.Name, Type: typeRefToString(field.Type), Declaring: c})
		}
	}
	return native.BindFieldTypes(out, bindings, parseBoundTypeRefOrNil), nil
}

// resolveConversionType resolves a field type name in its declaring class's module, falling back to any loaded class of that simple name for type arguments bound elsewhere.
func (e *Evaluator) resolveConversionType(declaring runtime.Value, name string) (runtime.Value, *runtime.EnumDef) {
	base, args := native.SplitGenericTypeName(name)
	var found runtime.Value
	class, scoped := declaring.(*runtime.Class)
	scoped = scoped && class.Env != nil
	if scoped {
		found = nonNullValue(e.resolveScopedClass(base, class.Env))
		if found == nil && len(args) == 0 {
			if enum := e.rowMapEnum(base, class); enum != nil {
				return nil, enum
			}
		}
	}
	if found == nil {
		found, _ = e.resolveDeserializeClass(native.SimpleTypeName(base))
	}
	if found == nil || len(args) == 0 {
		return found, nil
	}
	if scoped {
		for i, arg := range args {
			args[i] = native.QualifyTypeNames(arg, func(name string) string { return e.bindingTypeName(name, class.Env) })
		}
	}
	return runtime.BoundClass{Class: found, TypeArgs: args}, nil
}

// bindingTypeName spells a type name as a type argument written in scope binds it: alias qualifiers become canonical modules and module-level names gain their module.
func (e *Evaluator) bindingTypeName(name string, scope *runtime.Environment) string {
	if prefix, member, qualified := cutLastDot(name); qualified {
		return e.typeModule(prefix, scope) + "." + member
	}
	value, ok := scope.Get(name)
	if !ok {
		return name
	}
	module := ""
	switch v := value.(type) {
	case *runtime.Class:
		module = v.DefinitionModule
	case *runtime.EnumDef:
		module = v.Module
	}
	if module == "" {
		return name
	}
	return module + "." + name
}

func nonNullValue(v runtime.Value) runtime.Value {
	if _, isNull := v.(runtime.Null); isNull {
		return nil
	}
	return v
}

// resolveDeserializeClass resolves a field's declared class name to a
// class value for nested parseAs via the cross-module class registry.
func (e *Evaluator) resolveDeserializeClass(name string) (runtime.Value, bool) {
	// Walk the parent chain: a per-call callback child has empty globalClasses and resolves nested classes against the root that declared them.
	if class, ok := e.bareClass(name); ok {
		return class, true
	}
	return nil, false
}

func (e *Evaluator) deserializeIntoClass(classValue runtime.Value, value runtime.Value, budget *runtime.ExponentBudget) (runtime.Value, error) {
	target := classValue
	var bindings map[string]string
	if bound, isBound := classValue.(runtime.BoundClass); isBound {
		classValue = bound.Class
		if class, ok := classValue.(*runtime.Class); ok {
			bindings = boundTypeBindings(class, bound.TypeArgs)
		}
	}
	class, ok := classValue.(*runtime.Class)
	if !ok {
		return nil, fmt.Errorf("deserialize: expected class, got %s", classValue.TypeName())
	}
	if method, ok := lookupStaticDunderEval(class, "__deserialize", "__deserialize__"); ok {
		return e.applyFunction(method, []runtime.Value{value})
	}
	dict, ok := value.(runtime.Dict)
	if !ok {
		return nil, fmt.Errorf("deserialize %s: expected dict, got %s", class.Name, value.TypeName())
	}
	fields := append(append([]runtime.Field(nil), class.Fields...), runtime.InheritedFields(class)...)
	fieldInfos, err := e.classFieldsForConversion(target)
	if err != nil {
		return nil, err
	}
	hydrated, herr := native.HydrateNestedClassFields(class.Name, fieldInfos, dict, e.resolveConversionType, e.deserializeIntoClass, budget)
	if herr != nil {
		return nil, herr
	}
	dict = hydrated
	if len(class.Constructors) == 0 {
		// Classes without an explicit constructor get their fields
		// populated directly from the dict, matching the implicit
		// "data class" shape. Missing keys leave the default; extra
		// keys are ignored.
		v, err := e.instantiateClassWithBindings(class, nil, bindings)
		if err != nil {
			return nil, err
		}
		instance, ok := v.(*runtime.Instance)
		if !ok {
			return v, nil
		}
		for _, field := range fields {
			key := runtime.String{Value: field.Name}
			entry, hit := native.LookupDictEntry(dict, key)
			if hit {
				value := entry.Value
				declared := field.TypeName
				if field.CheckType != nil {
					declared = field.CheckType.String()
				}
				if declared != "" {
					converted, err := native.ConvertParsedNumbers(value, declared, budget)
					if err != nil {
						return nil, err
					}
					value = converted
				}
				value = widenFieldValue(instance, field.Name, value)
				if err := checkFieldWrite(instance, field.Name, value); err != nil {
					return nil, err
				}
				instance.SetField(field.Name, value)
			}
		}
		return instance, nil
	}
	params := class.Constructors[0].CallParameters()
	args := make([]runtime.Value, 0, len(params))
	for _, param := range params {
		paramName := ""
		if param.Name != nil {
			paramName = param.Name.Value
		}
		key := runtime.String{Value: paramName}
		entry, ok := native.LookupDictEntry(dict, key)
		paramType := ""
		if param.Type != nil {
			paramType = param.Type.String()
		}
		if ok && param.Variadic {
			spread, err := native.DeserializeVariadicArgs(class.Name, paramName, paramType, entry.Value, budget)
			if err != nil {
				return nil, err
			}
			args = append(args, spread...)
			continue
		}
		if ok {
			converted, err := native.ConvertParsedNumbers(entry.Value, paramType, budget)
			if err != nil {
				return nil, err
			}
			args = append(args, converted)
			continue
		}
		if param.Variadic {
			continue
		}
		if param.Default != nil {
			// A nil hole makes the call evaluate the default with the earlier parameters in scope.
			args = append(args, nil)
			continue
		}
		return nil, fmt.Errorf("deserialize %s: missing field %q", class.Name, paramName)
	}
	return e.instantiateClassWithBindings(class, args, bindings)
}

// invokeInstanceMethod implements native.InstanceInvoker for the
// tree-walking evaluator. Returns (result, true, nil) when the
// method exists and was called, (nil, false, nil) when the class
// has no such method, (nil, false, err) on call error.
func (e *Evaluator) invokeInstanceMethod(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error) {
	if instance == nil || instance.Class == nil {
		return nil, false, nil
	}
	fn, ok := lookupMethod(instance.Class, method)
	if !ok {
		return nil, false, nil
	}
	result, err := e.applyFunctionWithThis(fn, args, instance)
	if err != nil {
		return nil, false, err
	}
	return result, true, nil
}

// displayString renders a value for interpolation/println via __string when defined, else Inspect.
func (e *Evaluator) displayString(value runtime.Value) (string, error) {
	if text, ok := native.DateTimeText(value); ok {
		return text, nil
	}
	if variant, ok := value.(runtime.EnumVariant); ok {
		if result, handled, err := e.enumDunder(variant, "__string"); err != nil {
			return "", err
		} else if handled {
			if err := checkCastDunderReturn("string", result); err != nil {
				return "", thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: err.Error()})}
			}
			return result.(runtime.String).Value, nil
		}
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return value.Inspect(), nil
	}
	if result, handled, err := e.invokeInstanceMethod(instance, "__string", nil); err != nil {
		return "", err
	} else if handled {
		if err := checkCastDunderReturn("string", result); err != nil {
			return "", thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: err.Error()})}
		}
		return result.(runtime.String).Value, nil
	}
	return value.Inspect(), nil
}

func (e *Evaluator) SetMaxCallDepth(limit int) {
	e.maxCallDepth = limit
}

func (e *Evaluator) SetMethodDispatcher(d MethodDispatcher) {
	e.vmDispatcher = d
}

// NativeSnapshot / RestoreNatives expose the bridge registry's test.mock patches so the VM test runner can roll them back per @test method (stateful natives dispatch through this evaluator).
func (e *Evaluator) NativeSnapshot() map[string]native.Function {
	return e.natives.Snapshot()
}

func (e *Evaluator) RestoreNatives(snapshot map[string]native.Function) {
	e.natives.Restore(snapshot)
}

func (e *Evaluator) HandleDirectPrint() bool {
	return true
}

// nativeBuiltinValue wraps a pure native builtin (canonical.name) as a
// first-class callable value, or returns false if no such native exists.
// Gated on the pure-native registry so the VM resolves the identical set.
func (e *Evaluator) nativeBuiltinValue(canonical, name string) (runtime.Value, bool) {
	if e.natives.LookupKey(native.Key(canonical, name)) == nil {
		return nil, false
	}
	return e.wrapBuiltinAsFunction(canonical, name, e.registryBuiltin(canonical, name)), true
}

func (e *Evaluator) registryBuiltin(module, name string) builtinFunc {
	key := native.Key(module, name)
	return func(_ *ast.CallExpression, args []runtime.Value) (runtime.Value, error) {
		return e.natives.CallKey(key, args)
	}
}

func (e *Evaluator) CallBuiltin(module, name string, args []runtime.Value, argNames []string) (runtime.Value, error) {
	return e.callBuiltinScoped(nil, module, name, args, argNames)
}

func (e *Evaluator) CallBuiltinHosted(host any, module, name string, args []runtime.Value, argNames []string) (runtime.Value, error) {
	return e.callBuiltinHosted(nil, host, module, name, args, argNames)
}

func (e *Evaluator) callBuiltinScoped(scope *Evaluator, module, name string, args []runtime.Value, argNames []string) (runtime.Value, error) {
	return e.callBuiltinHosted(scope, nil, module, name, args, argNames)
}

func (e *Evaluator) callBuiltinHosted(scope *Evaluator, host any, module, name string, args []runtime.Value, argNames []string) (runtime.Value, error) {
	e.ensureBuiltinFunctions()
	if err := e.ensureBuiltinTypes(); err != nil {
		return nil, err
	}
	functions, ok := e.builtins[module]
	if !ok {
		return nil, fmt.Errorf("%w module %s", runtime.ErrUnknownBuiltin, module)
	}
	function, ok := functions[name]
	if !ok {
		if class, isClass := e.builtinModuleValue(module, "").Exports[name].(*runtime.Class); isClass && !hasArgName(argNames) {
			return e.instantiateClass(class, args)
		}
		return nil, runtime.UnknownBuiltinFunctionError(module, name)
	}
	call := &ast.CallExpression{
		Callee: &ast.SelectorExpression{
			Object: &ast.Identifier{Value: module},
			Name:   &ast.Identifier{Value: name},
		},
		Arguments: make([]ast.CallArgument, len(args)),
	}
	if scope != nil {
		call.NativeScope = scope
	}
	call.NativeHost = host
	for i := range args {
		call.Arguments[i].Value = &ast.Literal{Value: nil}
		if i < len(argNames) && argNames[i] != "" {
			call.Arguments[i].Name = &ast.Identifier{Value: argNames[i]}
		}
	}
	return function(call, args)
}

// ensureMap allocates a handle map on first write; most evaluators (one per request) never open one.
func ensureMap[K comparable, V any](m *map[K]V) map[K]V {
	if *m == nil {
		*m = map[K]V{}
	}
	return *m
}

// declaringEvaluator is e, or the nearest ancestor with declarations of its own, so a chain of tasks does not keep every finished one alive.
func (e *Evaluator) declaringEvaluator() *Evaluator {
	for e.parent != nil && len(e.modules) == 0 && len(e.moduleLoadOrder) == 0 && len(e.classOrder) == 0 &&
		len(e.moduleClasses) == 0 && len(e.moduleInterfaces) == 0 && len(e.moduleEnums) == 0 && len(e.errorClassParents) == 0 {
		e = e.parent
	}
	return e
}

func (e *Evaluator) childForCallback() *Evaluator {
	child := newEvaluatorShell(e.stdout, e.args, e.modulePaths)
	child.stderr = e.stderr
	child.program = e.program
	child.processStdout, child.processStderr = e.processStdout, e.processStderr
	child.input = e.input
	child.parent = e.declaringEvaluator()
	child.detachedID = runtime.NextTraceBody()
	child.detachedCallback = true
	child.messaging = e.messaging
	child.rowMapCache = e.rowMapCache
	child.handleStore = e.handleStore
	child.ffi = e.ffi
	child.maxCallDepth = e.maxCallDepth
	child.imports = maps.Clone(e.imports)
	child.importNames = maps.Clone(e.importNames)
	child.nativeTypeModules = e.nativeTypeModules
	child.modulePrograms = maps.Clone(e.modulePrograms)
	child.manifests = maps.Clone(e.manifests)
	child.testClass = e.testClass
	child.httpRequestClass = e.httpRequestClass
	child.httpResponseClass = e.httpResponseClass
	child.httpClientClass = e.httpClientClass
	child.httpBuilderClass = e.httpBuilderClass
	child.httpCookieJarClass = e.httpCookieJarClass
	child.httpFetchStreamClass = e.httpFetchStreamClass
	child.processClass = e.processClass
	child.processResultClass = e.processResultClass
	child.dbConnectionClass = e.dbConnectionClass
	child.dbTransactionClass = e.dbTransactionClass
	child.dbStatementClass = e.dbStatementClass
	child.dbRowsClass = e.dbRowsClass
	child.typeNameScopes = maps.Clone(e.typeNameScopes)
	child.typeDeclarations = maps.Clone(e.typeDeclarations)
	child.ambientTypes = maps.Clone(e.ambientTypes)
	child.decoratorTypeBindings = e.decoratorTypeBindings
	child.boundWrapperCalls = e.innermostWrapperCall()
	child.debug = e.debug
	child.debugPath = e.debugPath
	child.entryModule = e.entryModule
	child.topModule = e.topModule
	child.entryEnv = e.entryEnv
	child.isolation = e.isolation
	child.lifetime = e.lifetime
	child.threadID = e.threadID // goroutine spawns override this with a fresh id
	child.debugSuppressed = e.debugSuppressed
	child.debugEvalCancel = e.debugEvalCancel
	return child
}

// childInScope builds a child whose handles belong to e's cleanup scope, for callers that never run Cleanup.
func (e *Evaluator) childInScope() *Evaluator {
	child := e.childForCallback()
	child.scope = e.scope
	child.detachedCallback = e.detachedCallback
	return child
}

func (e *Evaluator) lookupWebApp(id int64) (*webApp, bool) {
	e.webMu.Lock()
	defer e.webMu.Unlock()
	app, ok := e.webApps[id]
	return app, ok
}

// lookupHTTPClient requires the caller to hold httpClientMu.
func (e *Evaluator) lookupHTTPClient(id int64) (*httpClientHandle, bool) {
	v, ok := e.httpClientHandles[id]
	return v, ok
}

// lookupCookieJar requires the caller to hold httpCookieJarMu.
func (e *Evaluator) lookupCookieJar(id int64) (http.CookieJar, bool) {
	v, ok := e.httpCookieJars[id]
	return v, ok
}

func (e *Evaluator) Eval(program *ast.Program) (result Result, err error) {
	defer func() {
		sweepCode, sweepClass, sweepExited := e.sweepDestructors(true)
		// Closing handles the program leaked is best effort; it never changes the result.
		_ = e.Cleanup()
		if sweepExited && err == nil && result.ExitCode == 0 {
			result = Result{ExitCode: sweepCode, Exited: true, ExitDestructor: sweepClass}
		}
	}()
	ast.NormalizeBuiltinTypeCase(program)
	if err := e.staticCheck(program); err != nil {
		return Result{}, err
	}
	desugar.ModuleTypeNames(program, nil)
	desugar.TypeParamsHideNames(program, nil)
	desugar.ScopedImportTypes(program)
	if err := desugar.Dataclasses(program); err != nil {
		return Result{}, err
	}
	if err := desugar.Memoize(program); err != nil {
		return Result{}, err
	}
	if err := desugar.Arrows(program); err != nil {
		return Result{}, err
	}
	env := runtime.NewEnvironment()
	if err := e.installBuiltinTypes(env); err != nil {
		return Result{}, err
	}
	e.entryModule = program.SourceModule()
	if declared := program.DeclaredModule(); declared != "" {
		e.nameEntry(declared)
	}
	e.entryEnv = env
	e.pushDeferFrame()
	sig, err := e.evalTopLevelStatements(program.Statements, env)
	if err != nil {
		return Result{}, uncaughtFromError(err)
	}
	sig, err = e.runAndPopDefers(sig)
	if err != nil {
		return Result{}, uncaughtFromError(err)
	}
	if sig.exited {
		return Result{ExitCode: sig.exitCode, Exited: true}, nil
	}
	if sig.kind == "throw" && sig.thrown != nil {
		return Result{}, uncaughtFromThrown(*sig.thrown)
	}
	if sig.kind == "debugCancelled" {
		return Result{}, ErrDebugEvaluationCancelled
	}
	return Result{ExitCode: 0}, nil
}

func (e *Evaluator) useOwnLifetime(lifetime *runtime.Lifetime) {
	e.lifetime, e.ownsLifetime = lifetime, true
}

// serverEntry collects what must end with one isolated server entry besides its scope's own objects and handles.
type serverEntry struct {
	mu   sync.Mutex
	ends []func()
	done bool
}

// entryScope opens the scope of one server entry (see native.IsolatedEntries): its Cleanup closes the entry's handles and, unless the server shares program state, destroys the objects the entry made.
func (e *Evaluator) entryScope(shared bool) *Evaluator {
	child := e.childForCallback()
	if !shared {
		child.useOwnLifetime(e.lifetime.ForEntry())
		child.entry = &serverEntry{}
		child.callBody = child.callBody.Spawn(0, child.callDepthLimit())
	}
	return child
}

// atEntryEnd makes end run when this entry ends; false when e is no entry's scope or it has ended.
func (e *Evaluator) atEntryEnd(end func()) bool {
	entry := e.entry
	if entry == nil {
		return false
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.done {
		return false
	}
	entry.ends = append(entry.ends, end)
	return true
}

func (e *Evaluator) endEntry() {
	entry := e.entry
	if entry == nil {
		return
	}
	e.callBody.End()
	entry.mu.Lock()
	ends := entry.ends
	entry.ends, entry.done = nil, true
	entry.mu.Unlock()
	for _, end := range ends {
		end()
	}
}

// enterTask gives this evaluator's task its own lifetime inside a request.
func (e *Evaluator) enterTask() {
	if lifetime := e.lifetime.ForTask(); lifetime != e.lifetime {
		e.useOwnLifetime(lifetime)
	}
}

// runDestructorSweep invokes the destructor of every tracked
// instance that hasn't already been destroyed via `del`. Instances
// are visited in reverse-creation order (LIFO) so younger objects -
// which may depend on older ones - clean up first. A destructor
// itself may instantiate new destructor-bearing objects; this is
// handled by draining the registry repeatedly, up to maxDepth
// rounds, to guard against accidental destructor recursion.
func (e *Evaluator) runDestructorSweep() {
	if !e.ownsLifetime {
		return
	}
	e.sweepDestructors(false)
}

// sweepDestructors runs the destructor sweep; with captureExit a destructor's sys.exit is returned (the last one wins) instead of reported.
func (e *Evaluator) sweepDestructors(captureExit bool) (exitCode int, exitClass string, exited bool) {
	const maxDepth = 4
	defer e.lifetime.Close()
	batch := e.lifetime.End()
	if len(batch) == 0 {
		return exitCode, exitClass, exited
	}
	depth, body := e.callDepth, e.callBody
	e.continueCallDepth(body.Sweep())
	defer func() { e.callDepth, e.callBody = depth, body }()
	for round := 0; round < maxDepth; round++ {
		if round > 0 {
			if batch = e.lifetime.End(); len(batch) == 0 {
				return exitCode, exitClass, exited
			}
		}
		for i := len(batch) - 1; i >= 0; i-- {
			inst := batch[i]
			if inst == nil || inst.Destroyed || !inst.Class.Destructible() {
				continue
			}
			inst.Destroyed = true
			for _, failure := range e.runDestructors(inst.Class, inst) {
				if code, ok := runtime.SysExitCode(failure.Err); ok && captureExit {
					exitCode, exitClass, exited = code, failure.Class, true
					continue
				}
				e.reportDestructorFailure(failure)
			}
		}
	}
	return exitCode, exitClass, exited
}

// runDestructors runs the destructors of instance from class upwards, stopping above one that calls parent() itself; each runs whatever the ones before raised.
func (e *Evaluator) runDestructors(class *runtime.Class, instance *runtime.Instance) runtime.DestructorFailures {
	var failures runtime.DestructorFailures
	for ; class != nil; class = class.Parent {
		if class.Destructor == nil {
			continue
		}
		if _, err := e.applyFunctionWithThis(*class.Destructor, nil, instance); err != nil {
			failures = append(failures, runtime.DestructorFailure{Class: class.Name, Err: err})
		}
		if class.DestructorCallsParent {
			break
		}
	}
	return failures
}

// destroy is runDestructors that returns the error to raise and prints the others.
func (e *Evaluator) destroy(class *runtime.Class, instance *runtime.Instance) error {
	raised, contained := e.runDestructors(class, instance).Outcome()
	for _, failure := range contained {
		e.reportDestructorFailure(failure)
	}
	return raised
}

func (e *Evaluator) reportDestructorFailure(failure runtime.DestructorFailure) {
	fmt.Fprintln(e.stderr, runtime.RenderDestructorFailure(failure.Class, destructorFailure(failure.Err)))
}

func (e *Evaluator) Cleanup() error {
	var firstErr error
	record := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}

	// User-defined destructors run before native handle pools are
	// drained so destructors can still call io.close / db.close etc.
	e.endEntry()
	e.runDestructorSweep()

	ids := e.takeOwnedIDs()
	root := e.parent == nil

	e.fileMu.Lock()
	files := takeHandles(e, &e.files, ids)
	if !root {
		takeHandles(e, &e.bufReaders, ids)
	}
	e.fileMu.Unlock()
	for _, file := range files {
		record(file.Close())
	}

	if !root {
		e.bufferMu.Lock()
		takeHandles(e, &e.buffers, ids)
		e.bufferMu.Unlock()
	}

	e.streamMu.Lock()
	streams := takeHandles(e, &e.streams, ids)
	e.streamMu.Unlock()
	for _, stream := range streams {
		record(closeIOStreamHandle(stream))
	}

	e.watchMu.Lock()
	watches := takeHandles(e, &e.watches, ids)
	e.watchMu.Unlock()
	for _, watcher := range watches {
		record(stopWatchHandle(watcher))
	}

	e.signalMu.Lock()
	var signalSubs []*signalSubscription
	for name, sub := range e.signalHandlers {
		if root || sub.owner == e {
			signalSubs = append(signalSubs, sub)
			delete(e.signalHandlers, name)
		}
	}
	e.signalMu.Unlock()
	for _, sub := range signalSubs {
		sub.stop()
	}

	e.netServerMu.Lock()
	netServers := takeHandles(e, &e.netServers, ids)
	e.netServerMu.Unlock()
	for _, server := range netServers {
		record(stopNetServerHandle(server))
	}

	e.sshMu.Lock()
	sshTunnels := takeHandles(e, &e.sshTunnels, ids)
	sshSessions := takeHandles(e, &e.sshSessions, ids)
	sshClients := takeHandles(e, &e.sshClients, ids)
	e.sshMu.Unlock()
	for _, tunnel := range sshTunnels {
		record(stopSSHTunnelHandle(tunnel))
	}
	for _, session := range sshSessions {
		_ = session.session.Close()
	}
	for _, client := range sshClients {
		record(closeSSHClientHandle(client))
	}

	e.dbMu.Lock()
	dbRows := takeHandles(e, &e.dbRows, ids)
	stmts := takeHandles(e, &e.stmts, ids)
	txs := takeHandles(e, &e.txs, ids)
	dbs := takeHandles(e, &e.dbs, ids)
	takeHandles(e, &e.dbDrivers, ids)
	takeHandles(e, &e.dbPinned, ids)
	e.dbMu.Unlock()
	for _, ref := range dbRows {
		rows := ref.Value()
		if rows == nil {
			continue
		}
		if rows.cancel != nil {
			rows.cancel()
		}
		if !rows.closed {
			record(rows.rows.Close())
		}
	}
	for _, stmt := range stmts {
		record(stmt.stmt.Close())
	}
	for _, tx := range txs {
		if tx.cancel != nil {
			tx.cancel()
		}
		// database/sql already rolled back a transaction whose deadline passed.
		if err := tx.tx.Rollback(); !errors.Is(err, sql.ErrTxDone) {
			record(err)
		}
	}
	for _, db := range dbs {
		record(db.Close())
	}

	e.netMu.Lock()
	netHandles := takeHandles(e, &e.netHandles, ids)
	e.netMu.Unlock()
	for _, handle := range netHandles {
		record(closeNetHandle(handle))
	}

	e.httpServerMu.Lock()
	httpServers := takeHandles(e, &e.httpServers, ids)
	e.httpServerMu.Unlock()
	for _, handle := range httpServers {
		record(closeHTTPServerHandle(handle))
	}

	e.httpStreamMu.Lock()
	takeHandles(e, &e.httpStreams, ids)
	e.httpStreamMu.Unlock()

	e.httpResponseStreamMu.Lock()
	respStreams := takeHandles(e, &e.httpResponseStreams, ids)
	e.httpResponseStreamMu.Unlock()
	for _, h := range respStreams {
		h.closeBody()
	}

	e.httpFetchStreamMu.Lock()
	takeHandles(e, &e.httpFetchStreams, ids)
	e.httpFetchStreamMu.Unlock()

	e.httpClientMu.Lock()
	clientHandles := takeHandles(e, &e.httpClientHandles, ids)
	e.httpClientMu.Unlock()
	for _, h := range clientHandles {
		if h.client != nil {
			h.client.CloseIdleConnections()
		}
	}

	if !root {
		e.httpCookieJarMu.Lock()
		takeHandles(e, &e.httpCookieJars, ids)
		e.httpCookieJarMu.Unlock()
		e.webMu.Lock()
		takeHandles(e, &e.webApps, ids)
		e.webMu.Unlock()
		e.onnxMu.Lock()
		for _, session := range takeHandles(e, &e.onnxSessions, ids) {
			session.Close()
		}
		e.onnxMu.Unlock()
	}

	e.browserMu.Lock()
	browsers := takeHandles(e, &e.browsers, ids)
	pages := takeHandles(e, &e.pages, ids)
	takeHandles(e, &e.browserContexts, ids)
	for _, b := range browsers {
		delete(e.browserSetups, b)
	}
	for _, p := range pages {
		delete(e.browserRoutes, p.SessionID)
	}
	if root {
		e.browserRoutes = nil
		e.browserSetups = nil
	}
	e.browserMu.Unlock()
	for _, b := range browsers {
		b.Close()
	}

	e.wsMu.Lock()
	websockets := takeHandles(e, &e.websockets, ids)
	e.wsMu.Unlock()
	for _, h := range websockets {
		record(h.close())
	}

	e.logMu.Lock()
	loggers := takeHandles(e, &e.loggers, ids)
	e.logMu.Unlock()
	for _, logger := range loggers {
		if logger.closer != nil {
			record(logger.closer.Close())
		}
	}

	e.processMu.Lock()
	processes := takeHandles(e, &e.processes, ids)
	e.processMu.Unlock()
	for _, process := range processes {
		cleanupProcess(process)
	}

	if root {
		e.traceMu.Lock()
		e.traces = nil
		e.traceMu.Unlock()
	}

	e.jsonMu.Lock()
	takeHandles(e, &e.jsonReaders, ids)
	e.jsonMu.Unlock()

	e.xmlMu.Lock()
	takeHandles(e, &e.xmlReaders, ids)
	e.xmlMu.Unlock()

	e.csvMu.Lock()
	takeHandles(e, &e.csvReaders, ids)
	e.csvMu.Unlock()

	e.yamlMu.Lock()
	takeHandles(e, &e.yamlReaders, ids)
	e.yamlMu.Unlock()

	e.extMu.Lock()
	extConns := takeHandles(e, &e.extConns, ids)
	e.extMu.Unlock()
	for _, h := range extConns {
		closeExtHandle(h)
	}

	return firstErr
}

func (e *Evaluator) evalStatements(stmts []ast.Statement, env *runtime.Environment) (signal, error) {
	for _, stmt := range stmts {
		if sig, stop := e.evalStatementInList(stmt, env); stop {
			return sig, nil
		}
	}
	return signal{}, nil
}

func (e *Evaluator) evalStatementInList(stmt ast.Statement, env *runtime.Environment) (signal, bool) {
	if e.debugEvaluationCancelled() {
		return signal{kind: "debugCancelled"}, true
	}
	e.callDebugHook(stmt, env, "step")
	sig, err := e.evalStatement(stmt, env)
	if err != nil {
		return e.statementErrorSignal(err), true
	}
	if sig.kind != "" || sig.exited {
		return sig, true
	}
	return signal{}, false
}

//go:noinline
func (e *Evaluator) statementErrorSignal(err error) signal {
	if errors.Is(err, ErrDebugEvaluationCancelled) {
		return signal{kind: "debugCancelled"}
	}
	if exit, ok := asExitError(err); ok {
		return signal{exited: true, exitCode: exit.code}
	}
	var thrown thrownError
	if errors.As(err, &thrown) {
		errValue := e.withTrace(e.withConsumerFrames(err, thrown.value))
		return signal{kind: "throw", thrown: &errValue}
	}
	errValue := e.traceRaw(err)
	return signal{kind: "throw", thrown: &errValue}
}

// evalTopLevelStatements runs declarations (in source order) before imperative
// statements so top-level code can call a function declared later, matching the
// VM's compile-time hoisting.
func (e *Evaluator) evalTopLevelStatements(stmts []ast.Statement, env *runtime.Environment) (signal, error) {
	if e.typeNameScopes == nil {
		e.typeNameScopes = map[string]func(*ast.TypeRef) *ast.TypeRef{}
	}
	if e.ambientTypes == nil {
		e.ambientTypes = map[string]func(string) (string, bool){}
	}
	if e.typeDeclarations == nil {
		e.typeDeclarations = map[string]func(string) bool{}
	}
	program := &ast.Program{Statements: stmts}
	e.typeNameScopes[e.currentModule] = typealias.Canonicalizer(program, e.currentModule)
	e.ambientTypes[e.currentModule] = native.AmbientTypesInScope(program)
	e.typeDeclarations[e.currentModule] = typealias.TypeDeclarations(program)
	if cycles := inheritance.Find(stmts, false); len(cycles) > 0 {
		return signal{}, cycles[0]
	}
	prevForward := e.forwardTypes
	e.forwardTypes = newForwardTypeScope(stmts, env)
	defer func() { e.forwardTypes = prevForward }()
	for _, stmt := range hoistOrder(stmts) {
		if fnStmt := decoratedFunctionStatement(stmt); fnStmt != nil {
			if sig, stop := e.evalStatementInList(&hoistedFunction{fnStmt}, env); stop {
				return sig, nil
			}
		} else if sig, stop := e.evalStatementInList(stmt, env); stop {
			return sig, nil
		}
		e.registerExportedFunction(stmt, env)
	}
	for _, stmt := range stmts {
		if fnStmt := decoratedFunctionStatement(stmt); fnStmt != nil {
			if sig, stop := e.evalStatementInList(&sourceOrderDecoration{fnStmt}, env); stop {
				return sig, nil
			}
			e.registerExportedFunction(stmt, env)
			continue
		}
		if isHoistedDeclaration(stmt) {
			continue
		}
		if sig, stop := e.evalStatementInList(stmt, env); stop {
			return sig, nil
		}
	}
	return signal{}, nil
}

// hoistedFunction defines a decorated top-level function without its decorators; sourceOrderDecoration applies them later.
type hoistedFunction struct {
	*ast.FunctionStatement
}

type sourceOrderDecoration struct {
	*ast.FunctionStatement
}

func (e *Evaluator) functionStatementValue(stmt *ast.FunctionStatement, env *runtime.Environment) runtime.Function {
	captured := snapshotEnvTypeBindings(env)
	for name := range captured {
		for _, param := range stmt.Generics {
			if strings.EqualFold(name, param.Name.Value) {
				delete(captured, name)
			}
		}
	}
	fn := runtime.Function{Name: stmt.Name.Value, Doc: stmt.Doc, TypeParameters: typeParameterNames(stmt.Generics), OuterTypeParameters: e.enclosingTypeParameters(), ClassTypeParameters: e.lexicalClassTypeParams(), LexicalClass: e.lexicalClass(), TypeParamConstraints: typeParamConstraints(stmt.Generics), Parameters: e.resolveParameters(stmt.Parameters, env), ReturnType: e.resolveTypeRef(stmt.ReturnType, env), Body: stmt.Body, Env: env.MarkShared(), TypeBindings: captured, Decorators: stmt.Decorators, Target: "function", Async: stmt.Async, IsGenerator: ast.BlockContainsYield(stmt.Body), DefinitionModule: e.currentModule, DefinitionLine: stmt.Token.Line, DefinitionColumn: stmt.Token.Column}
	fn.DefinitionPath = e.currentDebugPath()
	if e.callDepth > 0 {
		fn.Identity = runtime.NewFunctionIdentity()
	}
	return fn
}

func decoratedFunctionStatement(stmt ast.Statement) *ast.FunctionStatement {
	if exp, ok := stmt.(*ast.ExportStatement); ok {
		stmt = exp.Statement
	}
	if fn, ok := stmt.(*ast.FunctionStatement); ok && len(fn.Decorators) > 0 && !fn.Static {
		return fn
	}
	return nil
}

// hoistOrder lists the hoisted declarations so each finds the types it names: imports, then aliases, then functions.
func hoistOrder(stmts []ast.Statement) []ast.Statement {
	var hoisted, functions []ast.Statement
	for _, stmt := range stmts {
		if !isHoistedDeclaration(stmt) {
			continue
		}
		if _, isAlias := typealias.Declared(stmt); isAlias {
			continue
		}
		declared := stmt
		if export, ok := stmt.(*ast.ExportStatement); ok {
			declared = export.Statement
		}
		if _, isFunction := declared.(*ast.FunctionStatement); isFunction {
			functions = append(functions, stmt)
		} else {
			hoisted = append(hoisted, stmt)
		}
	}
	for _, alias := range typealias.InOrder(stmts) {
		hoisted = append(hoisted, alias)
	}
	return append(hoisted, functions...)
}

func isHoistedDeclaration(stmt ast.Statement) bool {
	switch s := stmt.(type) {
	case *ast.ModuleStatement, *ast.ImportStatement, *ast.FromImportStatement,
		*ast.TypeAliasStatement, *ast.FunctionStatement:
		return true
	case *ast.ExportStatement:
		return isHoistedDeclaration(s.Statement)
	}
	return false
}

func (e *Evaluator) evalStatement(stmt ast.Statement, env *runtime.Environment) (signal, error) {
	if line := statementLine(stmt); line > 0 {
		e.currentLine = line
	}
	e.faultLine = 0
	if profiling.Active.Load() {
		e.profileSample()
	}
	switch stmt := stmt.(type) {
	case *ast.ModuleStatement:
		return signal{}, nil
	case *ast.ImportStatement:
		return e.evalImportStatement(stmt, env)
	case *ast.FromImportStatement:
		return e.evalFromImportStatement(stmt, env)
	case *ast.ExportStatement:
		return e.evalStatement(stmt.Statement, env)
	case *ast.InitStatement:
		return e.evalBlock(stmt.Body, env)
	case *ast.TypeAliasStatement:
		return e.evalTypeAliasStatement(stmt, env)
	case *ast.DeclarationStatement:
		return e.evalDeclarationStatement(stmt, env)
	case *ast.DestructuringStatement:
		return e.evalDestructuringStatement(stmt, env)
	case *hoistedFunction:
		return e.evalHoistedFunction(stmt, env)
	case *sourceOrderDecoration:
		return e.evalSourceOrderDecoration(stmt, env)
	case *ast.FunctionStatement:
		return e.evalFunctionStatement(stmt, env)
	case *ast.ExpressionStatement:
		return e.evalExpressionStatement(stmt, env)
	case *ast.IfStatement:
		return e.evalIfStatement(stmt, env)
	case *ast.WhileStatement:
		return e.evalWhileStatement(stmt, env)
	case *ast.ForStatement:
		return e.evalForStatement(stmt, env)
	case *ast.SimpleStatement:
		return e.evalSimpleStatement(stmt, env)
	case *ast.ReturnStatement:
		return e.evalReturnStatement(stmt, env)
	case *ast.YieldStatement:
		return e.evalYieldStatement(stmt, env)
	case *ast.TryStatement:
		return e.evalTryStatement(stmt, env)
	case *ast.WithStatement:
		return e.evalWithStatement(stmt, env)
	case *ast.DelStatement:
		return signal{}, e.evalDelStatement(stmt, env)
	case *ast.MatchStatement:
		return e.evalMatchStatement(stmt, env)
	case *ast.SelectStatement:
		return e.evalSelectStatement(stmt, env)
	case *ast.ClassStatement:
		return e.evalClassStatement(stmt, env)
	case *ast.InterfaceStatement:
		return e.evalInterfaceStatement(stmt, env)
	case *ast.EnumStatement:
		return e.evalEnumStatement(stmt, env)
	default:
		return signal{}, fmt.Errorf("unsupported statement %T", stmt)
	}
}

//go:noinline
func (e *Evaluator) evalTypeAliasStatement(stmt *ast.TypeAliasStatement, env *runtime.Environment) (signal, error) {
	if !stmt.ExportOnly {
		env.DefineTypeAlias(stmt.Name.Value, e.resolveTypeRef(stmt.Type, env))
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalDeclarationStatement(stmt *ast.DeclarationStatement, env *runtime.Environment) (signal, error) {
	value := runtime.Value(runtime.Null{})
	expectedType := e.resolveTypeRef(stmt.Type, env)
	if stmt.Value != nil {
		prevDecl := e.declAnnotation
		e.declAnnotation = expectedType
		evaluated, err := e.evalExpressionWithExpectedType(stmt.Value, env, expectedType)
		e.declAnnotation = prevDecl
		if err != nil {
			return signal{}, err
		}
		value = evaluated
		checked, err := e.checkTypedVariable(expectedType, value, env)
		if err != nil {
			return signal{}, err
		}
		value = checked
	}
	constant := stmt.Kind == "const" || stmt.Kind == "static const"
	if stmt.Type == nil {
		return signal{}, env.Define(stmt.Name.Value, value, constant)
	}
	return signal{}, env.DefineTyped(stmt.Name.Value, value, constant, expectedType)
}

//go:noinline
func (e *Evaluator) evalHoistedFunction(stmt *hoistedFunction, env *runtime.Environment) (signal, error) {
	fn := e.functionStatementValue(stmt.FunctionStatement, env)
	if e.undecoratedTopLevel == nil {
		e.undecoratedTopLevel = map[*ast.FunctionStatement]runtime.Function{}
	}
	e.undecoratedTopLevel[stmt.FunctionStatement] = fn
	return signal{}, env.DefineFunction(stmt.Name.Value, fn)
}

//go:noinline
func (e *Evaluator) evalSourceOrderDecoration(stmt *sourceOrderDecoration, env *runtime.Environment) (signal, error) {
	fn, ok := e.undecoratedTopLevel[stmt.FunctionStatement]
	if !ok {
		return signal{}, nil
	}
	delete(e.undecoratedTopLevel, stmt.FunctionStatement)
	e.currentLine = stmt.Token.Line
	decorated, err := e.applyCallableFunctionDecorators(fn, stmt.Decorators, env)
	if err != nil {
		return signal{}, err
	}
	return signal{}, env.ReplaceFunction(stmt.Name.Value, fn.Body, decorated)
}

//go:noinline
func (e *Evaluator) evalFunctionStatement(stmt *ast.FunctionStatement, env *runtime.Environment) (signal, error) {
	if stmt.Static {
		return signal{}, fmt.Errorf("static functions are parsed but not evaluated yet")
	}
	fn := e.functionStatementValue(stmt, env)
	decorated, err := e.applyCallableFunctionDecorators(fn, stmt.Decorators, env)
	if err != nil {
		return signal{}, err
	}
	fn = decorated
	return signal{}, env.DefineFunction(stmt.Name.Value, fn)
}

//go:noinline
func (e *Evaluator) evalExpressionStatement(stmt *ast.ExpressionStatement, env *runtime.Environment) (signal, error) {
	if stmt.Expression == nil {
		return signal{}, nil
	}
	_, err := e.evalExpression(stmt.Expression, env)
	return signal{}, err
}

//go:noinline
func (e *Evaluator) evalIfStatement(stmt *ast.IfStatement, env *runtime.Environment) (signal, error) {
	condition, err := e.evalBoolCondition(stmt.Condition, env)
	if err != nil {
		return signal{}, err
	}
	if condition {
		return e.evalBlock(stmt.Consequence, env)
	}
	for _, elseif := range stmt.ElseIfs {
		condition, err := e.evalBoolCondition(elseif.Condition, env)
		if err != nil {
			return signal{}, err
		}
		if condition {
			return e.evalBlock(elseif.Body, env)
		}
	}
	if stmt.Alternative != nil {
		return e.evalBlock(stmt.Alternative, env)
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalWhileStatement(stmt *ast.WhileStatement, env *runtime.Environment) (signal, error) {
	for {
		if e.debugEvaluationCancelled() {
			return signal{kind: "debugCancelled"}, nil
		}
		condition, err := e.evalBoolCondition(stmt.Condition, env)
		if err != nil {
			return signal{}, err
		}
		if !condition {
			return signal{}, nil
		}
		sig, err := e.evalBlock(stmt.Body, env)
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue":
			continue
		case "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
	}
}

//go:noinline
func (e *Evaluator) evalSimpleStatement(stmt *ast.SimpleStatement, env *runtime.Environment) (signal, error) {
	switch stmt.Kind {
	case "break", "continue":
		return signal{kind: stmt.Kind}, nil
	case "defer":
		frozen, err := e.freezeDeferredCall(stmt, env)
		if err != nil || frozen == nil {
			return signal{}, err
		}
		e.registerDefer(frozen, env, stmt.Token.Line)
		return signal{}, nil
	case "throw":
		if stmt.Token.Line > 0 {
			e.currentLine = stmt.Token.Line
		}
		value, err := e.evalExpression(stmt.Value, env)
		if err != nil {
			return signal{}, err
		}
		errValue, ok := runtime.AsError(value)
		if !ok {
			return signal{}, fmt.Errorf("throw expects Error, got %s", value.TypeName())
		}
		errValue.SealOnRethrow(e.detachedID, e.detachedID == 0)
		errValue = e.withTrace(errValue)
		return signal{kind: "throw", thrown: &errValue}, nil
	default:
		return signal{}, fmt.Errorf("unsupported simple statement %q", stmt.Kind)
	}
}

//go:noinline
func (e *Evaluator) evalReturnStatement(stmt *ast.ReturnStatement, env *runtime.Environment) (signal, error) {
	value := runtime.Value(runtime.Null{})
	if stmt.Value != nil {
		var expected *ast.TypeRef
		if fn := e.currentFunction(); fn != nil {
			expected = fn.ReturnType
		}
		evaluated, err := e.evalExpressionWithExpectedType(stmt.Value, env, expected)
		if err != nil {
			return signal{}, err
		}
		value = evaluated
	}
	return signal{kind: "return", value: value}, nil
}

//go:noinline
func (e *Evaluator) evalYieldStatement(stmt *ast.YieldStatement, env *runtime.Environment) (signal, error) {
	value := runtime.Value(runtime.Null{})
	if stmt.Value != nil {
		evaluated, err := e.evalExpressionWithExpectedType(stmt.Value, env, e.currentYieldElem())
		if err != nil {
			return signal{}, err
		}
		value = evaluated
	}
	closed, err := e.appendYield(value, env)
	if err != nil {
		return signal{}, err
	}
	if closed {
		return signal{kind: "generatorClosed"}, nil
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalClassStatement(stmt *ast.ClassStatement, env *runtime.Environment) (signal, error) {
	var class *runtime.Class
	prebuilt, effects, ok := e.prebuiltType(stmt, env)
	if ok {
		class = prebuilt.(*runtime.Class)
	} else {
		built, builtEffects, err := e.buildClass(stmt, env)
		if err != nil {
			return signal{}, err
		}
		class, effects = built, builtEffects
	}
	if err := e.runClassBodyEffects(stmt.Name.Value, class, effects, env); err != nil {
		return signal{}, err
	}
	callableDecorators := make([]ast.Decorator, 0, len(stmt.Decorators))
	for _, dec := range stmt.Decorators {
		if dec.Name.Value == "immutable" && len(dec.Arguments) == 0 {
			class.Immutable = true
		} else {
			callableDecorators = append(callableDecorators, dec)
		}
	}
	decorated, err := e.applyCallableClassDecorators(class, callableDecorators, env)
	if err != nil {
		return signal{}, err
	}
	if decoratedClass, ok := decorated.(*runtime.Class); ok {
		class = decoratedClass
	} else {
		e.decoratedClassIdents[stmt.Name.Value] = class.Name
	}
	e.registerGlobalClass(class)
	return signal{}, env.Define(stmt.Name.Value, decorated, true)
}

//go:noinline
func (e *Evaluator) evalInterfaceStatement(stmt *ast.InterfaceStatement, env *runtime.Environment) (signal, error) {
	if prebuilt, _, ok := e.prebuiltType(stmt, env); ok {
		if iface, isIface := prebuilt.(*runtime.Interface); isIface {
			e.registerGlobalInterface(iface)
		}
		return signal{}, env.Define(stmt.Name.Value, prebuilt, true)
	}
	iface, err := e.buildInterface(stmt, env)
	if err != nil {
		return signal{}, err
	}
	e.registerGlobalInterface(iface)
	return signal{}, env.Define(stmt.Name.Value, iface, true)
}

//go:noinline
func (e *Evaluator) evalEnumStatement(stmt *ast.EnumStatement, env *runtime.Environment) (signal, error) {
	enum, err := e.buildEnum(stmt, env)
	if err != nil {
		return signal{}, err
	}
	e.registerGlobalEnum(enum)
	return signal{}, env.Define(stmt.Name.Value, enum, true)
}

func (e *Evaluator) evalBlock(block *ast.BlockStatement, outer *runtime.Environment) (signal, error) {
	if block == nil {
		return signal{}, nil
	}
	if !block.DeclaresBindings() {
		// Nothing in the block can bind a name in its own scope, so an
		// enclosed environment would only add an empty chain hop.
		return e.evalStatements(block.Statements, outer)
	}
	env := runtime.NewLocalEnclosedEnvironment(outer)
	for _, name := range block.FunctionNames() {
		env.DeclarePendingFunction(name)
	}
	return e.evalStatements(block.Statements, env)
}

func (e *Evaluator) evalExpression(expr ast.Expression, env *runtime.Environment) (runtime.Value, error) {
	return e.evalExpressionWithExpectedType(expr, env, nil)
}

func (e *Evaluator) evalExpressionWithExpectedType(expr ast.Expression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	var track *bool
	if e.literalResult != nil {
		track, e.literalResult = e.literalResult, nil
		if _, branched := expr.(*ast.TernaryExpression); !branched && ast.IsIntegerLiteral(expr) {
			*track = true
		}
	}
	switch expr := expr.(type) {
	case *ast.PrecomputedValue:
		if v, ok := expr.Value.(runtime.Value); ok {
			return v, nil
		}
		return runtime.Null{}, nil
	case *ast.Identifier:
		if value, ok := env.Get(expr.Value); ok {
			return value, nil
		}
		if value, handled, err := e.typeParamValue(expr.ParamName(), env); handled {
			return value, err
		}
		if class, ok := runtime.BuiltinErrorClass(expr.Value); ok {
			return class, nil
		}
		if runtime.IsBuiltinTypeName(strings.ToLower(expr.Value)) {
			return runtime.Type{Name: strings.ToLower(expr.Value)}, nil
		}
		return nil, fmt.Errorf("%q is not declared", expr.ParamName())
	case *ast.IntegerLiteral:
		return e.evalIntegerLiteralCase(expr, env, expected, track)
	case *ast.DecimalLiteral:
		return e.evalDecimalLiteralCase(expr, env, expected, track)
	case *ast.FloatLiteral:
		return e.evalFloatLiteralCase(expr, env, expected, track)
	case *ast.StringLiteral:
		return runtime.String{Value: expr.Value}, nil
	case *ast.EmbeddedLiteral:
		return e.evalEmbeddedLiteralCase(expr, env, expected, track)
	case *ast.InterpolatedString:
		return e.evalInterpolatedStringCase(expr, env, expected, track)
	case *ast.FormattedInterpolation:
		return e.evalFormattedInterpolationCase(expr, env, expected, track)
	case *ast.Literal:
		return e.evalLiteralCase(expr, env, expected, track)
	case *ast.ListLiteral:
		return e.evalListLiteralCase(expr, env, expected, track)
	case *ast.DictLiteral:
		return e.evalDictLiteralCase(expr, env, expected, track)
	case *ast.SetLiteral:
		return e.evalSetLiteralCase(expr, env, expected, track)
	case *ast.RangeExpression:
		return e.evalRangeCase(expr, env, expected, track)
	case *ast.PrefixExpression:
		return e.evalPrefixCase(expr, env, expected, track)
	case *ast.PostfixExpression:
		return e.evalPostfixCase(expr, env, expected, track)
	case *ast.InfixExpression:
		return e.evalInfixCase(expr, env, expected, track)
	case *ast.AssignmentExpression:
		return e.evalAssignmentCase(expr, env, expected, track)
	case *ast.CallExpression:
		value, err := e.evalCallWithExpectedType(expr, env, expected)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	case *ast.IndexExpression:
		value, err := e.evalIndexExpression(expr, env)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	case *ast.SelectorExpression:
		value, err := e.evalSelectorExpression(expr, env)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	case *ast.CastExpression:
		return e.evalCastCase(expr, env, expected, track)
	case *ast.FunctionLiteral:
		return e.evalFunctionLiteralCase(expr, env, expected, track)
	case *ast.AwaitExpression:
		return e.evalAwaitCase(expr, env, expected, track)
	case *ast.MatchExpression:
		return e.evalMatchExpression(expr, env, expected, track)
	case *ast.PipeExpression:
		return e.evalPipeCase(expr, env, expected, track)
	case *ast.PartialExpression:
		return e.evalExpression(ast.LowerPartial(expr), env)
	case *ast.GeneratorComprehension:
		return e.evalExpression(ast.LowerGeneratorComprehension(expr), env)
	case *ast.IterableSource:
		return e.evalIterableSourceCase(expr, env, expected, track)
	case *ast.ListComprehension:
		return e.evalListComprehensionCase(expr, env, expected, track)
	case *ast.SetComprehension:
		return e.evalSetComprehensionCase(expr, env, expected, track)
	case *ast.DictComprehension:
		return e.evalDictComprehensionCase(expr, env, expected, track)
	case *ast.TernaryExpression:
		return e.evalTernaryCase(expr, env, expected, track)
	default:
		return nil, fmt.Errorf("unsupported expression %T", expr)
	}
}

//go:noinline
func (e *Evaluator) evalIntegerLiteralCase(expr *ast.IntegerLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	parsed, err := expr.ParsedValue()
	if err != nil {
		return nil, err
	}
	value := runtime.Int{Value: parsed}
	if expected != nil {
		switch ast.IntegerLiteralTarget(expected) {
		case "decimal":
			return intToDecimal(value), nil
		case "float":
			if runtime.IntFitsFloat(value) {
				f, _ := new(big.Rat).SetInt(value.Value).Float64()
				return runtime.Float{Value: f}, nil
			}
		}
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalDecimalLiteralCase(expr *ast.DecimalLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	parsed, err := expr.ParsedValue()
	if err != nil {
		return nil, err
	}
	return runtime.Decimal{Value: parsed}, nil
}

//go:noinline
func (e *Evaluator) evalFloatLiteralCase(expr *ast.FloatLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	parsed, err := expr.ParsedValue()
	if err != nil {
		return nil, err
	}
	return runtime.Float{Value: parsed}, nil
}

//go:noinline
func (e *Evaluator) evalEmbeddedLiteralCase(expr *ast.EmbeddedLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	if expr.Binary {
		return runtime.Bytes{Value: expr.Content}, nil
	}
	return runtime.String{Value: string(expr.Content)}, nil
}

//go:noinline
func (e *Evaluator) evalInterpolatedStringCase(expr *ast.InterpolatedString, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	var sb strings.Builder
	for _, part := range expr.Parts {
		val, err := e.evalExpression(part, env)
		if err != nil {
			return nil, err
		}
		if s, ok := val.(runtime.String); ok {
			sb.WriteString(s.Value)
		} else {
			text, err := e.displayString(val)
			if err != nil {
				return nil, err
			}
			sb.WriteString(text)
		}
	}
	return runtime.String{Value: sb.String()}, nil
}

//go:noinline
func (e *Evaluator) evalFormattedInterpolationCase(expr *ast.FormattedInterpolation, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	val, err := e.evalExpression(expr.Value, env)
	if err != nil {
		return nil, err
	}
	formatted, err := native.FormatValueWithSpec(val, expr.Spec)
	if err != nil {
		return nil, err
	}
	return runtime.String{Value: formatted}, nil
}

//go:noinline
func (e *Evaluator) evalLiteralCase(expr *ast.Literal, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	switch v := expr.Value.(type) {
	case bool:
		return runtime.Bool{Value: v}, nil
	case nil:
		return runtime.Null{}, nil
	default:
		return nil, fmt.Errorf("unsupported literal %v", expr.Value)
	}
}

//go:noinline
func (e *Evaluator) evalListLiteralCase(expr *ast.ListLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	elements := make([]runtime.Value, 0, len(expr.Elements))
	for _, element := range expr.Elements {
		if spread, ok := element.(*ast.SpreadExpression); ok {
			value, err := e.evalExpression(spread.Value, env)
			if err != nil {
				return nil, err
			}
			list, ok := value.(*runtime.List)
			if !ok {
				e.faultLine = spread.Token.Line
				return nil, fmt.Errorf("spread element must be a list")
			}
			elements = append(elements, list.Items()...)
			continue
		}
		value, err := e.evalExpression(element, env)
		if err != nil {
			return nil, err
		}
		elements = append(elements, value)
	}
	return &runtime.List{Elements: elements}, nil
}

//go:noinline
func (e *Evaluator) evalDictLiteralCase(expr *ast.DictLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	d := runtime.NewDict()
	for _, entry := range expr.Entries {
		if entry.Spread {
			src, err := e.evalExpression(entry.Value, env)
			if err != nil {
				return nil, err
			}
			srcDict, ok := src.(runtime.Dict)
			if !ok {
				e.faultLine = entry.SpreadLine(expr.Token.Line)
				return nil, fmt.Errorf("dict literal spread source must be dict, got %s", src.TypeName())
			}
			srcDict.ForEachEntry(func(k string, srcEntry runtime.DictEntry) bool {
				d.PutEntry(k, runtime.DictEntry{Key: srcEntry.Key, Value: srcEntry.Value})
				return true
			})
			continue
		}
		key, err := e.evalExpression(entry.Key, env)
		if err != nil {
			return nil, err
		}
		value, err := e.evalExpression(entry.Value, env)
		if err != nil {
			return nil, err
		}
		k, err := native.DictKeyChecked(key)
		if err != nil {
			return nil, err
		}
		d.PutEntry(k, runtime.DictEntry{Key: key, Value: value})
	}
	return d, nil
}

//go:noinline
func (e *Evaluator) evalSetLiteralCase(expr *ast.SetLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	elements := map[string]runtime.SetEntry{}
	for _, element := range expr.Elements {
		if spread, ok := element.(*ast.SpreadExpression); ok {
			src, err := e.evalExpression(spread.Value, env)
			if err != nil {
				return nil, err
			}
			switch s := src.(type) {
			case runtime.Set:
				for k, entry := range s.All() {
					elements[k] = entry
				}
			case *runtime.List:
				for _, v := range s.Items() {
					k, err := native.DictKeyChecked(v)
					if err != nil {
						return nil, err
					}
					elements[k] = runtime.SetEntry{Value: v}
				}
			default:
				e.faultLine = spread.Token.Line
				return nil, fmt.Errorf("set literal spread source must be set or list, got %s", src.TypeName())
			}
			continue
		}
		value, err := e.evalExpression(element, env)
		if err != nil {
			return nil, err
		}
		k, err := native.DictKeyChecked(value)
		if err != nil {
			return nil, err
		}
		elements[k] = runtime.SetEntry{Value: value}
	}
	return runtime.NewSet(elements), nil
}

//go:noinline
func (e *Evaluator) evalRangeCase(expr *ast.RangeExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalRangeExpression(expr, env)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalPrefixCase(expr *ast.PrefixExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	if ast.IsIncrementOperator(expr.Operator) {
		value, err := e.evalIncrement(expr.Right, expr.Operator, true, expr.Token, env)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	var operandExpected *ast.TypeRef
	if expr.Operator == "-" && ast.IsIntegerLiteral(expr) {
		operandExpected = expected
	}
	right, err := e.evalExpressionWithExpectedType(expr.Right, env, operandExpected)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	value, err := e.evalPrefix(expr.Operator, right)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalPostfixCase(expr *ast.PostfixExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalIncrement(expr.Left, expr.Operator, false, expr.Token, env)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalInfixCase(expr *ast.InfixExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	if expr.Operator == "instanceof" {
		left, err := e.evalExpression(expr.Left, env)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		typeName, err := typeNameFromExpression(expr.Right)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		value, err := e.instanceofTarget(left, typeName, env)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	if expr.Operator == "&&" || expr.Operator == "||" {
		left, err := e.evalExpression(expr.Left, env)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		leftBool, ok := left.(runtime.Bool)
		if !ok {
			return nil, e.fault(expr.Token.Line, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("condition must be bool, got %s", left.TypeName())})
		}
		if expr.Operator == "&&" && !leftBool.Value {
			return runtime.Bool{Value: false}, nil
		}
		if expr.Operator == "||" && leftBool.Value {
			return runtime.Bool{Value: true}, nil
		}
		right, err := e.evalExpression(expr.Right, env)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		rightBool, ok := right.(runtime.Bool)
		if !ok {
			return nil, e.fault(expr.Token.Line, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("condition must be bool, got %s", right.TypeName())})
		}
		return runtime.Bool{Value: rightBool.Value}, nil
	}
	if expr.Operator == "??" {
		e.literalResult = track
		left, err := e.evalExpressionWithExpectedType(expr.Left, env, expected)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		if _, isNull := left.(runtime.Null); !isNull {
			return left, nil
		}
		e.literalResult = track
		value, err := e.evalExpressionWithExpectedType(expr.Right, env, expected)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	left, err := e.evalExpression(expr.Left, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	right, err := e.evalExpression(expr.Right, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	value, err := e.evalInfix(expr.Operator, left, right)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalAssignmentCase(expr *ast.AssignmentExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	if lowering, ok := ast.LowerCompound(expr); ok {
		scope := runtime.NewEnclosedEnvironment(env)
		for _, temp := range lowering.Temps {
			value, err := e.evalExpression(temp.Value, scope)
			if err != nil {
				return nil, e.fault(expr.Token.Line, err)
			}
			if err := scope.Define(temp.Name, value, false); err != nil {
				return nil, e.fault(expr.Token.Line, err)
			}
		}
		value, err := e.evalExpression(lowering.Assign, scope)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	// Selector and index targets evaluate left to right (target, then value), matching the VM.
	var value runtime.Value
	evalValue := func() (runtime.Value, error) {
		v, err := e.evalExpression(expr.Value, env)
		value = v
		return v, err
	}
	evalTyped := func(expected *ast.TypeRef) (runtime.Value, error) {
		if expected == nil {
			return evalValue()
		}
		v, err := e.evalExpressionWithExpectedType(expr.Value, env, expected)
		value = v
		return v, err
	}
	switch left := expr.Left.(type) {
	case *ast.IndexExpression:
		if err := e.assignIndex(left, evalValue, env); err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		return value, nil
	case *ast.SelectorExpression:
		value, err := e.assignSelector(left, evalTyped, ast.IsIntegerLiteral(expr.Value), env)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	if ident, ok := expr.Left.(*ast.Identifier); ok {
		declared := env.DeclaredType(ident.Value)
		if _, err := evalTyped(declared); err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		checked, err := e.checkTypedVariable(declared, value, env)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		if err := env.Assign(ident.Value, checked); err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		return checked, nil
	}
	if targets, ok := expr.Left.(*ast.ListLiteral); ok {
		names := make([]*ast.Identifier, len(targets.Elements))
		for i, element := range targets.Elements {
			names[i], _ = element.(*ast.Identifier)
		}
		v, err := e.evalDestructuringValue(names, nil, true, expr.Value, env)
		if err != nil {
			return nil, e.fault(expr.Token.Line, err)
		}
		value = v
	} else if _, err := evalValue(); err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	switch left := expr.Left.(type) {
	case *ast.ListLiteral:
		list, ok := value.(*runtime.List)
		if !ok {
			return nil, e.fault(expr.Token.Line, fmt.Errorf("cannot list-destructure %s", value.TypeName()))
		}
		items := list.Items()
		if len(items) < len(left.Elements) {
			return nil, e.fault(expr.Token.Line, fmt.Errorf("list has %d elements, destructuring expects %d", len(items), len(left.Elements)))
		}
		for i, element := range left.Elements {
			ident, ok := element.(*ast.Identifier)
			if !ok {
				return nil, e.fault(expr.Token.Line, fmt.Errorf("list destructuring target must be identifier"))
			}
			if err := e.assignDestructuredName(env, ident.Value, items[i]); err != nil {
				return nil, e.fault(expr.Token.Line, err)
			}
		}
	default:
		return nil, e.fault(expr.Token.Line, fmt.Errorf("unsupported assignment target %T", expr.Left))
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalCastCase(expr *ast.CastExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalExpression(expr.Value, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	if castIsIdentity(value, expr.Type, env) {
		return value, nil
	}
	target := typealias.Qualified(e.resolveTypeRef(e.bindCastTarget(e.resolveTypeRef(expr.Type, env), env), env))
	finish := func(converted runtime.Value) (runtime.Value, error) {
		matches := func(value runtime.Value, typ *ast.TypeRef) bool { return matchValueToTypeRef(nil, value, typ) }
		if !runtime.MatchesCheckedCast(converted, target, matches) {
			e.stampLine(expr.Token.Line)
			expanded := runtime.ExpandListAliasRef(target)
			message := runtime.CastFailureMessage(converted, expanded.String(), expanded, matches, func(text string, value runtime.Value, got ...string) (string, []string) {
				return qualifyMismatch(target, text, value, got...)
			}, nil)
			return nil, thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: message})}
		}
		return tagCollectionWithTypeRef(converted, target), nil
	}
	baseTarget := target.Name
	if target.ListAlias {
		baseTarget = "list"
	}
	if target.Operator != "" || target.Signature {
		return finish(value)
	}
	// Nullable cast: `null as ?T` is null; `value as ?T` for
	// non-null falls through to the underlying type's cast logic.
	// Must check before the class-chain match below, otherwise
	// null/T mismatches reject what the user explicitly opted into
	// by writing the `?` prefix.
	if target.Nullable {
		if _, isNull := value.(runtime.Null); isNull {
			return runtime.Null{}, nil
		}
	}
	// Class / interface / parent-chain widening: a value whose
	// class chain contains the target (with the module prefix
	// stripped) is already an instance of the target, so cast
	// is a no-op. Falls through to castValue for primitive
	// conversions when the chain doesn't match.
	if e.valueMatchesType(value, baseTarget) {
		return finish(value)
	}
	if variant, ok := value.(runtime.EnumVariant); ok {
		if dunder := castDunderName(target.Name); dunder != "" {
			if result, handled, err := e.enumDunder(variant, dunder); err != nil {
				return nil, e.fault(expr.Token.Line, err)
			} else if handled {
				if err := checkCastDunderReturn(target.Name, result); err != nil {
					e.stampLine(expr.Token.Line)
					return nil, thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: err.Error()})}
				}
				return finish(result)
			}
		}
	}
	if instance, ok := value.(*runtime.Instance); ok {
		if dunder := castDunderName(target.Name); dunder != "" {
			if result, handled, err := e.invokeInstanceMethod(instance, dunder, nil); err != nil {
				return nil, e.fault(expr.Token.Line, err)
			} else if handled {
				if err := checkCastDunderReturn(target.Name, result); err != nil {
					e.stampLine(expr.Token.Line)
					return nil, thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: err.Error()})}
				}
				return finish(result)
			}
		}
	}
	if _, isError := value.(runtime.Error); isError {
		if _, _, nominal := nominalIdentity(target, nil); nominal || strings.Contains(baseTarget, ".") {
			return finish(value)
		}
	}
	converted, err := castValue(value, baseTarget)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	return finish(converted)
}

//go:noinline
func (e *Evaluator) evalFunctionLiteralCase(expr *ast.FunctionLiteral, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	// Capture the enclosing scope's type bindings so an inner `T x`
	// parameter or `instanceof T` check can resolve against the
	// outer generic frame's concrete bindings. snapshotTypeBindings
	// walks the env chain so all reachable bindings come along.
	captured := snapshotEnvTypeBindings(env)
	return runtime.Function{Identity: runtime.NewFunctionIdentity(), Parameters: e.resolveParameters(expr.Parameters, env), ReturnType: e.resolveTypeRef(expr.ReturnType, env), Body: expr.Body, Env: env.MarkShared(), Async: expr.Async, IsGenerator: ast.BlockContainsYield(expr.Body), TypeBindings: captured, OuterTypeParameters: e.enclosingTypeParameters(), ClassTypeParameters: e.lexicalClassTypeParams(), LexicalClass: e.lexicalClass(), DefinitionPath: e.currentDebugPath(), DefinitionModule: e.currentModule, DefinitionLine: expr.Token.Line, DefinitionColumn: expr.Token.Column}, nil
}

//go:noinline
func (e *Evaluator) evalAwaitCase(expr *ast.AwaitExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalExpression(expr.Value, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	e.stampLine(expr.Token.Line)
	value, err = awaitValue(value)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalPipeCase(expr *ast.PipeExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	call, ok := ast.LowerPipe(expr)
	if !ok {
		return nil, fmt.Errorf("`|>` right side must be a call, identifier, or selector")
	}
	return e.evalExpression(call, env)
}

//go:noinline
func (e *Evaluator) evalIterableSourceCase(expr *ast.IterableSource, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalExpression(expr.Value, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	if !forInAccepts(value) {
		return nil, e.fault(expr.Token.Line, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s is not iterable", descriptiveTypeName(value))})
	}
	return value, nil
}

//go:noinline
func (e *Evaluator) evalListComprehensionCase(expr *ast.ListComprehension, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	acc := []runtime.Value{}
	if err := e.walkComprehensionClauses(expr.Clauses, 0, env, func(itEnv *runtime.Environment) error {
		v, err := e.evalExpression(expr.Body, itEnv)
		if err != nil {
			return err
		}
		acc = append(acc, v)
		return nil
	}); err != nil {
		return nil, err
	}
	return &runtime.List{Elements: acc}, nil
}

//go:noinline
func (e *Evaluator) evalSetComprehensionCase(expr *ast.SetComprehension, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	elements := map[string]runtime.SetEntry{}
	if err := e.walkComprehensionClauses(expr.Clauses, 0, env, func(itEnv *runtime.Environment) error {
		v, err := e.evalExpression(expr.Body, itEnv)
		if err != nil {
			return err
		}
		k, err := native.DictKeyChecked(v)
		if err != nil {
			return err
		}
		elements[k] = runtime.SetEntry{Value: v}
		return nil
	}); err != nil {
		return nil, err
	}
	return runtime.NewSet(elements), nil
}

//go:noinline
func (e *Evaluator) evalDictComprehensionCase(expr *ast.DictComprehension, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	out := runtime.NewDict()
	if err := e.walkComprehensionClauses(expr.Clauses, 0, env, func(itEnv *runtime.Environment) error {
		key, err := e.evalExpression(expr.KeyBody, itEnv)
		if err != nil {
			return err
		}
		val, err := e.evalExpression(expr.ValueBody, itEnv)
		if err != nil {
			return err
		}
		k, err := native.DictKeyChecked(key)
		if err != nil {
			return err
		}
		out.PutEntry(k, runtime.DictEntry{Key: key, Value: val})
		return nil
	}); err != nil {
		return nil, err
	}
	return out, nil
}

//go:noinline
func (e *Evaluator) evalTernaryCase(expr *ast.TernaryExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	b, err := e.evalBoolCondition(expr.Condition, env)
	if err != nil {
		return nil, e.fault(expr.Token.Line, err)
	}
	e.literalResult = track
	if b {
		value, err := e.evalExpressionWithExpectedType(expr.ThenExpr, env, expected)
		if err != nil {
			return value, e.fault(expr.Token.Line, err)
		}
		return value, nil
	}
	value, err := e.evalExpressionWithExpectedType(expr.ElseExpr, env, expected)
	if err != nil {
		return value, e.fault(expr.Token.Line, err)
	}
	return value, nil
}

func (e *Evaluator) evalSelectStatement(stmt *ast.SelectStatement, env *runtime.Environment) (signal, error) {
	handles := make([]*native.ChannelHandle, 0, len(stmt.Cases))
	kinds := make([]string, 0, len(stmt.Cases))
	sendValues := make([]runtime.Value, 0, len(stmt.Cases))
	for _, c := range stmt.Cases {
		chanValue, err := e.evalExpression(c.Channel, env)
		if err != nil {
			return signal{}, err
		}
		handle, err := selectChannelHandle(chanValue)
		if err != nil {
			return signal{}, err
		}
		handles = append(handles, handle)
		kinds = append(kinds, c.Kind)
		if c.Kind == "send" {
			sendValue, err := e.evalExpression(c.Value, env)
			if err != nil {
				return signal{}, err
			}
			sendValues = append(sendValues, sendValue)
		} else {
			sendValues = append(sendValues, nil)
		}
	}
	chosen, recvValue, err := native.SelectChannels(handles, kinds, sendValues, stmt.Default != nil)
	if errors.Is(err, runtime.ErrTaskCancelled) {
		return signal{}, err
	}
	if err != nil {
		return signal{}, fmt.Errorf("select: %s", err.Error())
	}
	if chosen == -1 {
		return e.evalBlock(stmt.Default, env)
	}
	caseEnv := runtime.NewLocalEnclosedEnvironment(env)
	c := stmt.Cases[chosen]
	if c.Kind == "recv" && c.Binding != "" {
		if err := caseEnv.Define(c.Binding, recvValue, true); err != nil {
			return signal{}, err
		}
	}
	return e.evalBlock(c.Body, caseEnv)
}

func selectChannelHandle(v runtime.Value) (*native.ChannelHandle, error) {
	instance, ok := v.(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("select case channel must be a Channel instance")
	}
	handleValue, ok := instance.GetField("_h")
	if !ok {
		return nil, fmt.Errorf("select case channel is not a Channel (no _h field)")
	}
	h, ok := native.ChannelHandleFromValue(handleValue)
	if !ok {
		return nil, fmt.Errorf("select case channel handle is invalid")
	}
	return h, nil
}

func (e *Evaluator) evalMatchStatement(stmt *ast.MatchStatement, env *runtime.Environment) (signal, error) {
	value, err := e.evalExpression(stmt.Expr, env)
	if err != nil {
		return signal{}, err
	}
	for _, c := range stmt.Cases {
		caseEnv, ok, err := e.matchCase(value, c, env)
		if err != nil {
			return signal{}, err
		}
		if !ok {
			continue
		}
		if c.Body == nil {
			// Arrow-bodied arm in statement position: run the action,
			// discard the value.
			if c.Value != nil {
				if _, err := e.evalExpression(c.Value, caseEnv); err != nil {
					return signal{}, err
				}
			}
			return signal{}, nil
		}
		return e.evalBlock(c.Body, caseEnv)
	}
	hint := matchExhaustivenessHint(stmt.Cases)
	msg := fmt.Sprintf("%s; got %s (type: %s)", hint, value.Inspect(), value.TypeName())
	errValue := e.withTrace(runtime.Error{Class: "MatchError", Message: msg})
	return signal{kind: "throw", thrown: &errValue}, nil
}

func (e *Evaluator) evalMatchExpression(expr *ast.MatchExpression, env *runtime.Environment, expected *ast.TypeRef, track *bool) (runtime.Value, error) {
	value, err := e.evalExpression(expr.Expr, env)
	if err != nil {
		return nil, err
	}
	for _, c := range expr.Cases {
		caseEnv, ok, err := e.matchCase(value, c, env)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if c.Value == nil {
			return runtime.Null{}, nil
		}
		e.literalResult = track
		return e.evalExpressionWithExpectedType(c.Value, caseEnv, expected)
	}
	hint := matchExhaustivenessHint(expr.Cases)
	msg := fmt.Sprintf("%s; got %s (type: %s)", hint, value.Inspect(), value.TypeName())
	e.stampLine(expr.Token.Line)
	return nil, thrownError{value: e.withTrace(runtime.Error{Class: "MatchError", Message: msg})}
}

func matchExhaustivenessHint(cases []ast.MatchCase) string {
	for _, mc := range cases {
		if mc.Default && mc.Guard == nil {
			return "no match case matched"
		}
	}
	return "no match case matched (add a 'default:' case to handle all values)"
}

func (e *Evaluator) matchCase(value runtime.Value, c ast.MatchCase, env *runtime.Environment) (*runtime.Environment, bool, error) {
	caseEnv := runtime.NewLocalEnclosedEnvironment(env)
	matched := false
	switch {
	case c.Default:
		matched = true
	case c.EnumVariant != nil:
		ev := c.EnumVariant
		enumVal, ok := value.(runtime.EnumVariant)
		if ok {
			matched, _ = e.enumVariantTest(enumVal, ev.Enum.Value+"."+ev.Variant.Value, env)
		}
		if matched {
			for i, param := range ev.Params {
				if i >= len(enumVal.Fields) {
					break
				}
				if err := caseEnv.Define(param.Name.Value, enumVal.Fields[i], false); err != nil {
					return nil, false, err
				}
			}
		}
	case c.Type != nil:
		if leaves, ok := ast.CaseNameLeaves(c.Type); ok && c.Name == nil {
			for _, leaf := range leaves {
				leafMatched, err := e.matchNamePattern(value, leaf.Name, leaf.ModuleTyped().Name, env)
				if err != nil {
					return nil, false, err
				}
				if leafMatched {
					matched = true
					break
				}
			}
			break
		}
		result, err := e.instanceofTarget(value, c.Type.String(), env)
		if err != nil {
			return nil, false, err
		}
		matched = result.(runtime.Bool).Value
		if matched && c.Name != nil {
			if err := caseEnv.Define(c.Name.Value, value, false); err != nil {
				return nil, false, err
			}
		}
	case c.ListPattern != nil:
		list, ok := value.(*runtime.List)
		if !ok {
			matched = false
			break
		}
		items := list.Items()
		if len(items) != len(c.ListPattern.Bindings) {
			matched = false
			break
		}
		matched = true
		for i, binding := range c.ListPattern.Bindings {
			elem := items[i]
			if binding.Literal != nil {
				pattern, err := e.evalExpression(binding.Literal, env)
				if err != nil {
					return nil, false, err
				}
				equal, err := e.evalInfix("==", elem, pattern)
				if err != nil {
					return nil, false, err
				}
				if !equal.(runtime.Bool).Value {
					matched = false
					break
				}
				continue
			}
			if binding.Type != nil {
				result, err := e.instanceofTarget(elem, binding.Type.String(), env)
				if err != nil {
					return nil, false, err
				}
				if !result.(runtime.Bool).Value {
					matched = false
					break
				}
			}
			if binding.Name != nil && binding.Name.Value != "_" {
				if err := caseEnv.Define(binding.Name.Value, elem, false); err != nil {
					return nil, false, err
				}
			}
		}
	case c.Pattern != nil:
		pattern, err := e.evalExpression(c.Pattern, env)
		if err != nil {
			return nil, false, err
		}
		equal, err := e.evalInfix("==", value, pattern)
		if err != nil {
			return nil, false, err
		}
		matched = equal.(runtime.Bool).Value
	}
	if !matched && len(c.Alternates) > 0 {
		for _, alt := range c.Alternates {
			altMatched, err := e.matchOrAlternate(value, alt, env)
			if err != nil {
				return nil, false, err
			}
			if altMatched {
				matched = true
				break
			}
		}
	}
	if !matched {
		return nil, false, nil
	}
	if c.Guard != nil {
		guard, err := e.evalBoolCondition(c.Guard, caseEnv)
		if err != nil {
			return nil, false, err
		}
		if !guard {
			return nil, false, nil
		}
	}
	return caseEnv, true, nil
}

// matchOrAlternate tests one or-pattern alternate: names follow the case-name rule, other expressions compare by equality.
func (e *Evaluator) matchOrAlternate(value runtime.Value, alt ast.Expression, env *runtime.Environment) (bool, error) {
	if ident, ok := alt.(*ast.Identifier); ok {
		if isBuiltinTypeNameForMatch(ident.Value) {
			return e.valueMatchesType(value, ident.Value), nil
		}
		return e.matchNamePattern(value, ident.Value, ident.Value, env)
	}
	patternVal, err := e.evalExpression(alt, env)
	if err != nil {
		return false, err
	}
	eq, err := e.evalInfix("==", value, patternVal)
	if err != nil {
		return false, err
	}
	if b, ok := eq.(runtime.Bool); ok {
		return b.Value, nil
	}
	return false, nil
}

// matchNamePattern tests a bare case name: a name denoting a type is a type test, any other value an equality test.
func (e *Evaluator) matchNamePattern(value runtime.Value, name, typeName string, env *runtime.Environment) (bool, error) {
	typeTest := func() (bool, error) {
		result, err := e.instanceofTarget(value, typeName, env)
		if err != nil {
			return false, err
		}
		return result.(runtime.Bool).Value, nil
	}
	var target runtime.Value
	if prefix, member, dotted := cutLastDot(name); dotted {
		if module := e.caseModulePrefix(prefix, env); module != nil {
			value, ok := module.Export(member)
			if !ok {
				canonical := module.Canonical
				if canonical == "" {
					canonical = module.Name
				}
				value, ok = e.NativeMemberValue(canonical, member)
			}
			if !ok {
				return typeTest()
			}
			target = value
		} else {
			parent, err := e.evalExpression(ast.NameExpression(token.Token{}, prefix), env)
			if err != nil {
				return false, err
			}
			if _, isEnum := parent.(*runtime.EnumDef); isEnum {
				return typeTest()
			}
			value, err := e.evalExpression(ast.NameExpression(token.Token{}, name), env)
			if err != nil {
				return false, err
			}
			target = value
		}
	} else {
		bound, ok := env.Get(name)
		if !ok {
			return typeTest()
		}
		target = bound
	}
	if runtime.CaseNameIsType(target) {
		return typeTest()
	}
	equal, err := e.evalInfix("==", value, target)
	if err != nil {
		return false, err
	}
	return equal.(runtime.Bool).Value, nil
}

// caseModulePrefix resolves a case name's module prefix unless a non-module binding shadows its head.
func (e *Evaluator) caseModulePrefix(prefix string, env *runtime.Environment) *runtime.Module {
	head, _, _ := strings.Cut(prefix, ".")
	if bound, ok := env.Get(head); ok {
		if _, isModule := bound.(*runtime.Module); !isModule {
			return nil
		}
	}
	return e.importedModule(prefix, env)
}

// ambientTypeStatics reports an unshadowed string or bytes namespace, whose statics need no import.
func (e *Evaluator) ambientTypeStatics(module string, env *runtime.Environment) bool {
	if module != "string" && module != "bytes" {
		return false
	}
	_, bound := env.Get(module)
	return !bound
}

func isBuiltinTypeNameForMatch(name string) bool {
	switch name {
	case "string", "int", "float", "decimal", "bool", "bytes", "list", "dict", "set", "range", "null":
		return true
	}
	return false
}

func syntheticCall(name string) *ast.CallExpression {
	return &ast.CallExpression{Callee: &ast.Identifier{Value: name}}
}

func currentInstance(env *runtime.Environment) (*runtime.Instance, error) {
	value, ok := env.Get("this")
	if !ok {
		return nil, fmt.Errorf("parent is only available inside methods")
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return nil, fmt.Errorf("this is not an instance")
	}
	return instance, nil
}

func (e *Evaluator) evalForStatement(stmt *ast.ForStatement, env *runtime.Environment) (signal, error) {
	loopEnv := runtime.NewLocalEnclosedEnvironment(env)
	if stmt.Iterable != nil {
		return e.evalForInStatement(stmt, loopEnv)
	}
	if stmt.Init != nil {
		if _, err := e.evalStatement(stmt.Init, loopEnv); err != nil {
			return signal{}, err
		}
	}
	for {
		if e.debugEvaluationCancelled() {
			return signal{kind: "debugCancelled"}, nil
		}
		if stmt.Condition != nil {
			condition, err := e.evalBoolCondition(stmt.Condition, loopEnv)
			if err != nil {
				return signal{}, err
			}
			if !condition {
				return signal{}, nil
			}
		}
		sig, err := e.evalBlock(stmt.Body, loopEnv)
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
		if stmt.Update != nil {
			if _, err := e.evalStatement(stmt.Update, loopEnv); err != nil {
				return signal{}, err
			}
		}
	}
}

func (e *Evaluator) evalTryStatement(stmt *ast.TryStatement, env *runtime.Environment) (signal, error) {
	sig, err := e.evalBlock(stmt.Body, env)
	if err != nil {
		return signal{}, err
	}
	if fatalSignal(sig, nil) {
		return sig, nil
	}
	if sig.kind == "throw" && sig.thrown != nil {
		handled := false
		for _, clause := range stmt.Catches {
			if !e.catchMatches(clause, *sig.thrown, env) {
				continue
			}
			catchEnv := runtime.NewLocalEnclosedEnvironment(env)
			sig.thrown.SealOnCatch(e.detachedID)
			if clause.Name != nil {
				if err := catchEnv.Define(clause.Name.Value, runtime.ErrorObject(*sig.thrown), false); err != nil {
					return signal{}, err
				}
			}
			sig, err = e.evalBlock(clause.Body, catchEnv)
			if err != nil {
				return signal{}, err
			}
			if fatalSignal(sig, nil) {
				return sig, nil
			}
			handled = true
			break
		}
		if !handled {
			// Preserve the original throw if no catch matches.
			sig = signal{kind: "throw", thrown: sig.thrown}
		}
	}
	if stmt.Finally != nil {
		finallySig, err := e.evalBlock(stmt.Finally, env)
		if err != nil {
			return signal{}, err
		}
		if finallySig.kind != "" || finallySig.exited {
			return finallySig, nil
		}
	}
	return sig, nil
}

// evalWithStatement implements `with (expr) { ... }` and
// `with (name = expr) { ... }`. The bound value's `__enter__()`
// (if defined) supplies the binding; otherwise the binding is the
// expression itself. At any block exit - normal completion,
// exception, return, break, or continue - the runtime invokes
// `__exit__()` when present, else the class destructor
// (`~ClassName`) when present, else nothing. Errors from cleanup
// shadow a clean exit but defer to an in-flight exception.
func (e *Evaluator) evalWithStatement(stmt *ast.WithStatement, env *runtime.Environment) (signal, error) {
	resource, err := e.evalExpression(stmt.Value, env)
	if err != nil {
		return signal{}, err
	}
	bound := resource
	if instance, ok := resource.(*runtime.Instance); ok {
		if method, ok := lookupDunderEval(instance.Class, "__enter", "__enter__"); ok {
			value, err := e.applyFunctionWithThis(method, nil, instance)
			if err != nil {
				return signal{}, err
			}
			bound = value
		}
	}
	scope := runtime.NewLocalEnclosedEnvironment(env)
	if stmt.Name != nil {
		if err := scope.Define(stmt.Name.Value, bound, false); err != nil {
			return signal{}, err
		}
	}
	sig, bodyErr := e.evalBlock(stmt.Body, scope)
	if fatalSignal(sig, bodyErr) {
		return sig, bodyErr
	}
	cleanupErr := e.runWithCleanup(resource)
	// __exit raising replaces any body outcome (Python __exit__ semantics), matching the VM.
	if cleanupErr != nil {
		return signal{}, cleanupErr
	}
	if bodyErr != nil {
		return signal{}, bodyErr
	}
	return sig, nil
}

// evalDelStatement implements `del x`. Looks up the binding,
// invokes the destructor (when the bound value is a class
// instance whose class declares one and hasn't already been
// destroyed), removes the entry from `e.lifetime`,
// and removes the binding from the surrounding environment.
func (e *Evaluator) evalDelStatement(stmt *ast.DelStatement, env *runtime.Environment) error {
	if stmt.Target == nil {
		return fmt.Errorf("del requires an identifier")
	}
	name := stmt.Target.Value
	value, ok := env.Get(name)
	if !ok {
		return fmt.Errorf("del: unknown identifier %q", name)
	}
	if instance, ok := value.(*runtime.Instance); ok && instance != nil && !instance.Destroyed && instance.Class.Destructible() {
		// Mark destroyed before the call so a destructor that
		// somehow triggers `del this` doesn't recurse.
		instance.Destroyed = true
		// Unregister from the lifetime list before invoking so the
		// program-exit sweep doesn't visit it again.
		e.lifetime.Forget(instance)
		if err := e.destroy(instance.Class, instance); err != nil {
			return err
		}
	}
	env.Delete(name)
	return nil
}

// runWithCleanup invokes __exit__ when the resource is a class
// instance whose class defines that magic method. Otherwise it is a
// no-op: the destructor (if any) belongs to the object's lifetime,
// not to the with-block's scope, and fires later via the program-
// exit sweep or an explicit `del`.
func (e *Evaluator) runWithCleanup(resource runtime.Value) error {
	instance, ok := resource.(*runtime.Instance)
	if !ok {
		return nil
	}
	if method, ok := lookupDunderEval(instance.Class, "__exit", "__exit__"); ok {
		_, err := e.applyFunctionWithThis(method, nil, instance)
		return err
	}
	return nil
}

func lookupDunderEval(class *runtime.Class, canonical, legacy string) (runtime.Function, bool) {
	if m, ok := lookupMethod(class, canonical); ok {
		return m, true
	}
	return lookupMethod(class, legacy)
}

func lookupStaticDunderEval(class *runtime.Class, canonical, legacy string) (runtime.Function, bool) {
	if m, ok := lookupStaticMethod(class, canonical); ok {
		return m, true
	}
	return lookupStaticMethod(class, legacy)
}

func (e *Evaluator) errorParent(class string) string {
	for cur := e; cur != nil; cur = cur.parent {
		if parent, ok := cur.errorClassParents[class]; ok {
			return parent
		}
	}
	return runtime.BuiltinErrorParent(class)
}

func (e *Evaluator) errorTypeMatches(class string, target string) bool {
	if target == "" || target == "Error" {
		// FatalError is its own tier, not an Error.
		return class != "FatalError"
	}
	for current := class; current != ""; current = e.errorParent(current) {
		if current == target {
			return true
		}
	}
	return false
}

// typeIdentity resolves a type name to the module and name env declares it under; a name nothing declares may be a built-in error.
func (e *Evaluator) typeIdentity(typeName string, env *runtime.Environment) (module, name string, ok bool) {
	var value runtime.Value
	if prefix, member, qualified := cutLastDot(typeName); qualified {
		value = e.typeInModule(e.typeModule(prefix, env), member)
	} else if value = envValue(env, typeName); value == nil && runtime.IsBuiltinErrorClass(typeName) && e.leavesBuiltinError(typeName, nil, env) {
		return runtime.BuiltinModule, typeName, true
	}
	switch decl := value.(type) {
	case *runtime.Class:
		return decl.IdentityModule(), decl.Name, true
	case *runtime.EnumDef:
		return decl.Module, decl.Name, true
	}
	return nominalIdentity(e.resolveTypeRef(&ast.TypeRef{Name: typeName}, env), nil)
}

func envValue(env *runtime.Environment, name string) runtime.Value {
	value, _ := env.Get(name)
	return value
}

// errorHasIdentity decides a type test against an error by class identity.
func (e *Evaluator) errorHasIdentity(err runtime.Error, module, name string) bool {
	if runtime.ErrorMatchesExact(err, module, name) {
		return true
	}
	return runtime.ErrorClassOf(err) == nil && e.errorTypeMatches(err.Class, name)
}

func (e *Evaluator) catchMatches(clause ast.CatchClause, err runtime.Error, env *runtime.Environment) bool {
	if clause.Type == nil {
		return true
	}
	return e.catchTypeMatches(clause.Type, err, env)
}

func (e *Evaluator) catchTypeMatches(ref *ast.TypeRef, err runtime.Error, env *runtime.Environment) bool {
	switch ref.Operator {
	case "|":
		return e.catchTypeMatches(ref.Left, err, env) || e.catchTypeMatches(ref.Right, err, env)
	case "&":
		return e.catchTypeMatches(ref.Left, err, env) && e.catchTypeMatches(ref.Right, err, env)
	}
	if isAnyTypeRef(ref) {
		return true
	}
	if !ref.Signature && !ref.ListAlias {
		if module, name, ok := e.typeIdentity(ref.Name, env); ok {
			if !e.errorHasIdentity(err, module, name) {
				return false
			}
			if len(ref.Arguments) == 0 {
				return true
			}
		}
	}
	result, ierr := e.instanceofTarget(runtime.ErrorObject(err), ref.String(), env)
	matched, ok := result.(runtime.Bool)
	return ierr == nil && ok && matched.Value
}

// evalSmallRangeLoop runs a for-in loop over a range whose bounds fit in
// int64, counting in an int64 (no big.Int per value). Like the VM's range
// iterator it stops instead of wrapping when the next value would overflow.
func (e *Evaluator) evalSmallRangeLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, cur, end, step int64, exclusive bool) (signal, error) {
	for {
		var inRange bool
		switch {
		case step > 0 && exclusive:
			inRange = cur < end
		case step > 0:
			inRange = cur <= end
		case exclusive:
			inRange = cur > end
		default:
			inRange = cur >= end
		}
		if !inRange {
			return signal{}, nil
		}
		sig, err := e.evalForInIteration(stmt, loopEnv, names, fresh, runtime.SmallInt{Value: cur})
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
		next := cur + step
		if (step > 0 && next < cur) || (step < 0 && next > cur) {
			return signal{}, nil
		}
		cur = next
	}
}

// fatalSignal reports a FatalError outcome, which skips catch, finally, with cleanup and deferred calls.
func fatalSignal(sig signal, err error) bool {
	if sig.kind == "throw" && sig.thrown != nil && sig.thrown.IsFatal() {
		return true
	}
	var thrown thrownError
	return err != nil && errors.As(err, &thrown) && thrown.value.IsFatal()
}

// closeUnlessFatal closes a for-in loop's generator as the loop ends, except when a FatalError ends it; an error or exit its cleanup raises replaces the loop's outcome.
func (e *Evaluator) closeUnlessFatal(generator *runtime.Generator, sig *signal, err *error) {
	if fatalSignal(*sig, *err) {
		return
	}
	if cerr := generator.CloseFor(e); cerr != nil {
		*sig, *err = signal{}, cerr
	}
}

func (e *Evaluator) evalForInStatement(stmt *ast.ForStatement, loopEnv *runtime.Environment) (signal, error) {
	iterable, err := e.evalExpression(stmt.Iterable, loopEnv)
	if err != nil {
		return signal{}, err
	}
	names := stmt.VarNames
	if len(names) == 0 && stmt.VarName != nil {
		names = []*ast.Identifier{stmt.VarName}
	}
	if len(names) == 0 {
		return signal{}, fmt.Errorf("for-in loop has no loop variable")
	}
	var loopType *ast.TypeRef
	if stmt.VarType != nil {
		loopType = e.resolveTypeRef(stmt.VarType, loopEnv)
	}
	for _, name := range names {
		if err := loopEnv.DefineTyped(name.Value, runtime.Null{}, false, loopType); err != nil {
			return signal{}, err
		}
	}
	fresh := bytecode.LoopBodyCapturesVariables(stmt)
	if r, ok := iterable.(runtime.Range); ok {
		if r.Start.IsInt64() && r.End.IsInt64() && r.Step.IsInt64() {
			return e.evalSmallRangeLoop(stmt, loopEnv, names, fresh, r.Start.Int64(), r.End.Int64(), r.Step.Int64(), r.Exclusive)
		}
		return e.evalBigRangeLoop(stmt, loopEnv, names, fresh, r)
	}
	if generator, ok := iterable.(*runtime.Generator); ok {
		return e.evalGeneratorLoop(stmt, loopEnv, names, fresh, generator)
	}
	if instance, ok := iterable.(*runtime.Instance); ok {
		iter, passthrough, iterableOk, err := e.resolveUserIterator(instance)
		if err != nil {
			return signal{}, err
		}
		if iterableOk {
			if passthrough != nil {
				iterable = passthrough
				goto dispatchPassthrough
			}
			return e.evalUserIteratorLoop(stmt, loopEnv, names, fresh, iter)
		}
	}
dispatchPassthrough:
	if generator, ok := iterable.(*runtime.Generator); ok {
		return e.evalGeneratorLoop(stmt, loopEnv, names, fresh, generator)
	}
	return e.evalValuesLoop(stmt, loopEnv, names, fresh, iterable)
}

//go:noinline
func (e *Evaluator) evalBigRangeLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, r runtime.Range) (signal, error) {
	current := new(big.Int).Set(r.Start)
	step := new(big.Int).Set(r.Step)
	for {
		cmp := current.Cmp(r.End)
		if step.Sign() > 0 {
			if r.Exclusive && cmp >= 0 {
				break
			}
			if !r.Exclusive && cmp > 0 {
				break
			}
		} else {
			if r.Exclusive && cmp <= 0 {
				break
			}
			if !r.Exclusive && cmp < 0 {
				break
			}
		}
		sig, err := e.evalForInIteration(stmt, loopEnv, names, fresh, runtime.Int{Value: new(big.Int).Set(current)})
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
		current.Add(current, step)
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalGeneratorLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, generator *runtime.Generator) (signal, error) {
	// Not deferred: an abandoned generator leaves this loop by Goexit, when no program code may run.
	walk := e.walk(generator)
	sig, err := e.runGeneratorLoop(stmt, loopEnv, names, fresh, walk)
	e.closeUnlessFatal(walk.generator(), &sig, &err)
	walk.end()
	return sig, err
}

func (e *Evaluator) runGeneratorLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, walk generatorWalk) (signal, error) {
	for {
		e.stampLine(stmt.Token.Line)
		value, ok, err := walk.generator().NextFor(e)
		if err != nil {
			return signal{}, err
		}
		if !ok {
			break
		}
		sig, err := e.evalForInIteration(stmt, loopEnv, names, fresh, value)
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalUserIteratorLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, iter *runtime.Instance) (signal, error) {
	for {
		if doneFn, ok := lookupMethod(iter.Class, "__done"); ok {
			doneResult, err := e.applyFunctionWithThis(doneFn, nil, iter)
			if err != nil {
				return signal{}, err
			}
			doneBool, ok := doneResult.(runtime.Bool)
			if !ok {
				return signal{}, fmt.Errorf("%s.__done must return bool, got %s", iter.Class.Name, doneResult.TypeName())
			}
			if doneBool.Value {
				break
			}
		}
		nextFn, ok := lookupMethod(iter.Class, "__next")
		if !ok {
			return signal{}, fmt.Errorf("%s is not an iterator: define __next()", iter.Class.Name)
		}
		value, err := e.applyFunctionWithThis(nextFn, nil, iter)
		if err != nil {
			return signal{}, err
		}
		sig, err := e.evalForInIteration(stmt, loopEnv, names, fresh, value)
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
	}
	return signal{}, nil
}

//go:noinline
func (e *Evaluator) evalValuesLoop(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, iterable runtime.Value) (signal, error) {
	values, err := e.iterableValues(iterable)
	if err != nil {
		return signal{}, err
	}
	list, _ := iterable.(*runtime.List)
	for i, value := range values {
		if list != nil {
			live, ok := list.At(i)
			if !ok {
				break
			}
			value = live
		}
		sig, err := e.evalForInIteration(stmt, loopEnv, names, fresh, value)
		if err != nil {
			return signal{}, err
		}
		switch sig.kind {
		case "break":
			return signal{}, nil
		case "continue", "":
		default:
			return sig, nil
		}
		if sig.exited {
			return sig, nil
		}
	}
	return signal{}, nil
}

func (e *Evaluator) evalForInIteration(stmt *ast.ForStatement, loopEnv *runtime.Environment, names []*ast.Identifier, fresh bool, value runtime.Value) (signal, error) {
	if fresh {
		passEnv := runtime.NewEnclosedEnvironment(loopEnv)
		for _, name := range names {
			if err := passEnv.DefineTyped(name.Value, runtime.Null{}, false, loopEnv.DeclaredType(name.Value)); err != nil {
				return signal{}, err
			}
		}
		loopEnv = passEnv
	}
	if len(names) == 1 {
		if err := e.assignLoopVar(stmt, loopEnv, names[0].Value, value); err != nil {
			return signal{}, err
		}
	} else {
		list, ok := value.(*runtime.List)
		var items []runtime.Value
		if ok {
			items = list.Items()
		}
		if !ok || len(items) != len(names) {
			kind := "loop"
			if stmt.Comprehension {
				kind = "comprehension"
			}
			return signal{}, fmt.Errorf("cannot destructure %s into %d %s variables", value.TypeName(), len(names), kind)
		}
		for i, name := range names {
			if err := e.assignLoopVar(stmt, loopEnv, name.Value, items[i]); err != nil {
				return signal{}, err
			}
		}
	}
	return e.evalBlock(stmt.Body, loopEnv)
}

func (e *Evaluator) assignLoopVar(stmt *ast.ForStatement, loopEnv *runtime.Environment, name string, value runtime.Value) error {
	if stmt.VarType != nil {
		checked, err := e.checkTypedVariable(loopEnv.DeclaredType(name), value, loopEnv)
		if err != nil {
			return err
		}
		value = checked
	}
	return loopEnv.Assign(name, value)
}

func (e *Evaluator) walkComprehensionClauses(clauses []ast.ComprehensionClause, idx int, env *runtime.Environment, body func(*runtime.Environment) error) error {
	if idx >= len(clauses) {
		return body(env)
	}
	switch c := clauses[idx].(type) {
	case *ast.ComprehensionIf:
		v, err := e.evalExpression(c.Filter, env)
		if err != nil {
			return err
		}
		keep, ok := v.(runtime.Bool)
		if !ok {
			return e.fault(c.Token.Line, runtime.ClassifiedError{Class: "TypeError", Message: "condition must be bool, got " + v.TypeName()})
		}
		if !keep.Value {
			return nil
		}
		return e.walkComprehensionClauses(clauses, idx+1, env, body)
	case *ast.ComprehensionFor:
		return e.iterateComprehensionFor(c, env, func(itEnv *runtime.Environment) error {
			return e.walkComprehensionClauses(clauses, idx+1, itEnv, body)
		})
	}
	return fmt.Errorf("unknown comprehension clause %T", clauses[idx])
}

// driveUserIterator steps a __next/__done iterator, calling fn with each value.
func (e *Evaluator) driveUserIterator(iter *runtime.Instance, fn func(runtime.Value) error) error {
	for {
		if doneFn, ok := lookupMethod(iter.Class, "__done"); ok {
			doneResult, err := e.applyFunctionWithThis(doneFn, nil, iter)
			if err != nil {
				return err
			}
			doneBool, ok := doneResult.(runtime.Bool)
			if !ok {
				return fmt.Errorf("%s.__done must return bool, got %s", iter.Class.Name, doneResult.TypeName())
			}
			if doneBool.Value {
				return nil
			}
		}
		nextFn, ok := lookupMethod(iter.Class, "__next")
		if !ok {
			return fmt.Errorf("%s is not an iterator: define __next()", iter.Class.Name)
		}
		value, err := e.applyFunctionWithThis(nextFn, nil, iter)
		if err != nil {
			return err
		}
		if err := fn(value); err != nil {
			return err
		}
	}
}

func (e *Evaluator) iterateComprehensionFor(c *ast.ComprehensionFor, env *runtime.Environment, body func(*runtime.Environment) error) error {
	iterable, err := e.evalExpression(c.Iterable, env)
	if err != nil {
		return err
	}
	names := c.VarNames
	if len(names) == 0 && c.VarName != nil {
		names = []*ast.Identifier{c.VarName}
	}
	if len(names) == 0 {
		return fmt.Errorf("comprehension `for` has no loop variable")
	}
	step := func(value runtime.Value) error {
		itEnv := runtime.NewLocalEnclosedEnvironment(env)
		if len(names) == 1 {
			if err := itEnv.Define(names[0].Value, value, false); err != nil {
				return err
			}
		} else {
			list, ok := value.(*runtime.List)
			var items []runtime.Value
			if ok {
				items = list.Items()
			}
			if !ok || len(items) != len(names) {
				e.faultLine = c.Token.Line
				return fmt.Errorf("cannot destructure %s into %d comprehension variables", value.TypeName(), len(names))
			}
			for i, name := range names {
				if err := itEnv.Define(name.Value, items[i], false); err != nil {
					return err
				}
			}
		}
		return body(itEnv)
	}
	if instance, ok := iterable.(*runtime.Instance); ok {
		iter, passthrough, iterableOk, err := e.resolveUserIterator(instance)
		if err != nil {
			return err
		}
		if iterableOk && passthrough == nil {
			return e.driveUserIterator(iter, step)
		}
		if passthrough != nil {
			iterable = passthrough
		}
	}
	switch it := iterable.(type) {
	case *runtime.List:
		limit := it.Len()
		for i := 0; i < limit; i++ {
			element, ok := it.At(i)
			if !ok {
				break
			}
			if err := step(element); err != nil {
				return err
			}
		}
		return nil
	case runtime.Set:
		ordered := runtime.SetValues(it)
		for _, v := range ordered {
			if err := step(v); err != nil {
				return err
			}
		}
		return nil
	case runtime.Dict:
		for _, pair := range runtime.DictPairs(it) {
			if err := step(pair); err != nil {
				return err
			}
		}
		return nil
	case runtime.String:
		for _, c := range runtime.StringChars(it) {
			if err := step(c); err != nil {
				return err
			}
		}
		return nil
	case runtime.Range:
		current := new(big.Int).Set(it.Start)
		step := new(big.Int).Set(it.Step)
		fn := func() error {
			for {
				cmp := current.Cmp(it.End)
				if step.Sign() > 0 {
					if it.Exclusive && cmp >= 0 {
						return nil
					}
					if !it.Exclusive && cmp > 0 {
						return nil
					}
				} else {
					if it.Exclusive && cmp <= 0 {
						return nil
					}
					if !it.Exclusive && cmp < 0 {
						return nil
					}
				}
				if err := body(envWithSingleBinding(env, names[0].Value, runtime.Int{Value: new(big.Int).Set(current)})); err != nil {
					return err
				}
				current.Add(current, step)
			}
		}
		return fn()
	case *runtime.Generator:
		var sig signal
		walk := e.walk(it)
		err := e.eachGenerated(c.Token.Line, walk, step)
		e.closeUnlessFatal(walk.generator(), &sig, &err)
		walk.end()
		return err
	}
	e.faultLine = c.Token.Line
	return fmt.Errorf("comprehension cannot iterate over %s", iterable.TypeName())
}

func (e *Evaluator) eachGenerated(line int, walk generatorWalk, step func(runtime.Value) error) error {
	for {
		e.stampLine(line)
		value, ok, err := walk.generator().NextFor(e)
		if err != nil || !ok {
			return err
		}
		if err := step(value); err != nil {
			return err
		}
	}
}

func envWithSingleBinding(parent *runtime.Environment, name string, value runtime.Value) *runtime.Environment {
	itEnv := runtime.NewLocalEnclosedEnvironment(parent)
	_ = itEnv.Define(name, value, false)
	return itEnv
}

func (e *Evaluator) evalDestructuringStatement(stmt *ast.DestructuringStatement, env *runtime.Environment) (signal, error) {
	var val runtime.Value
	var err error
	if stmt.Define {
		val, err = e.evalExpression(stmt.Value, env)
	} else {
		val, err = e.evalDestructuringValue(stmt.Names, stmt.Keys, stmt.IsList, stmt.Value, env)
	}
	if err != nil {
		return signal{}, err
	}
	if stmt.IsList {
		list, ok := val.(*runtime.List)
		if !ok {
			return signal{}, fmt.Errorf("cannot list-destructure %s", val.TypeName())
		}
		items := list.Items()
		if len(items) < len(stmt.Names) {
			return signal{}, fmt.Errorf("list has %d elements, destructuring expects %d", len(items), len(stmt.Names))
		}
		for i, name := range stmt.Names {
			if err := e.bindDestructuredName(env, name.Value, items[i], stmt); err != nil {
				return signal{}, err
			}
		}
	} else {
		dict, ok := val.(runtime.Dict)
		if !ok {
			return signal{}, fmt.Errorf("cannot dict-destructure %s", val.TypeName())
		}
		for i, name := range stmt.Names {
			key := name.Value
			if i < len(stmt.Keys) && stmt.Keys[i] != "" {
				key = stmt.Keys[i]
			}
			v, ok := dictField(dict, key)
			if !ok {
				v = runtime.Null{}
			}
			if err := e.bindDestructuredName(env, name.Value, v, stmt); err != nil {
				return signal{}, err
			}
		}
	}
	return signal{}, nil
}

// evalDestructuringValue evaluates each literal element against its target's declared type, as a plain assignment does.
func (e *Evaluator) evalDestructuringValue(names []*ast.Identifier, keys []string, isList bool, value ast.Expression, env *runtime.Environment) (runtime.Value, error) {
	targets := ast.DestructuringTargetsByElement(names, keys, isList, value)
	if targets == nil {
		return e.evalExpression(value, env)
	}
	element := func(expr ast.Expression) (runtime.Value, error) {
		if target, ok := targets[expr]; ok {
			return e.evalExpressionWithExpectedType(expr, env, env.DeclaredType(target.Value))
		}
		return e.evalExpression(expr, env)
	}
	if list, ok := value.(*ast.ListLiteral); ok {
		elements := make([]runtime.Value, 0, len(list.Elements))
		for _, expr := range list.Elements {
			v, err := element(expr)
			if err != nil {
				return nil, err
			}
			elements = append(elements, v)
		}
		return &runtime.List{Elements: elements}, nil
	}
	d := runtime.NewDict()
	for _, entry := range value.(*ast.DictLiteral).Entries {
		key, err := e.evalExpression(entry.Key, env)
		if err != nil {
			return nil, err
		}
		v, err := element(entry.Value)
		if err != nil {
			return nil, err
		}
		d.PutEntry(native.DictKey(key), runtime.DictEntry{Key: key, Value: v})
	}
	return d, nil
}

func (e *Evaluator) bindDestructuredName(env *runtime.Environment, name string, value runtime.Value, stmt *ast.DestructuringStatement) error {
	if stmt.Define {
		return env.Define(name, value, stmt.Const)
	}
	return e.assignDestructuredName(env, name, value)
}

func (e *Evaluator) assignDestructuredName(env *runtime.Environment, name string, value runtime.Value) error {
	checked, err := e.checkTypedVariable(env.DeclaredType(name), value, env)
	if err != nil {
		return err
	}
	return env.Assign(name, checked)
}

// resolveUserIterator returns the iterator backing a `for (x in obj)`
// loop where obj is a user-defined class instance. Calls obj.__iter()
// when defined and returns:
//   - (*runtime.Instance, true, nil) when the result is itself an
//     iterator instance (has __next or is `this` for self-iterating
//     classes).
//   - (any other runtime.Value via the "passthrough" path, true, nil)
//     by setting the value into `passthrough` so the caller falls back
//     to the standard iteration dispatcher on List / Generator / etc.
//   - (nil, false, nil) when the instance implements neither protocol
//     side (caller surfaces the existing "not iterable" error).
func forInAccepts(value runtime.Value) bool {
	switch v := value.(type) {
	case *runtime.List, *runtime.Generator, runtime.Range, runtime.Dict, runtime.Set, runtime.String:
		return true
	case *runtime.Instance:
		if v.Class == nil {
			return false
		}
		_, hasIter := lookupMethod(v.Class, "__iter")
		_, hasNext := lookupMethod(v.Class, "__next")
		return hasIter || hasNext
	}
	return false
}

func (e *Evaluator) resolveUserIterator(instance *runtime.Instance) (*runtime.Instance, runtime.Value, bool, error) {
	if instance == nil || instance.Class == nil {
		return nil, nil, false, nil
	}
	// Follow the __iter chain: __iter may return another object that itself
	// needs resolving (e.g. a Socket whose __iter returns an IOStream whose
	// __iter returns a generator). The VM resolves this recursively; match it.
	// Bounded so a pathological self-cycle cannot spin forever.
	current := instance
	for depth := 0; depth <= 100; depth++ {
		iterFn, ok := lookupMethod(current.Class, "__iter")
		if !ok {
			if _, hasNext := lookupMethod(current.Class, "__next"); hasNext {
				return current, nil, true, nil
			}
			if current == instance {
				return nil, nil, false, nil
			}
			return nil, current, true, nil
		}
		result, err := e.applyFunctionWithThis(iterFn, nil, current)
		if err != nil {
			return nil, nil, true, err
		}
		inst, ok := result.(*runtime.Instance)
		if !ok {
			return nil, result, true, nil
		}
		if inst == current {
			if _, hasNext := lookupMethod(current.Class, "__next"); hasNext {
				return current, nil, true, nil
			}
			return nil, inst, true, nil
		}
		if _, hasNext := lookupMethod(inst.Class, "__next"); hasNext {
			return inst, nil, true, nil
		}
		current = inst
	}
	return nil, nil, true, fmt.Errorf("__iter chain too deep")
}

// sortElements stably sorts elements in place, via the optional
// less/comparator callback in args.
func (e *Evaluator) sortElements(elements []runtime.Value, args []runtime.Value) error {
	args = native.WithoutNullComparator(args)
	var sortErr error
	sort.SliceStable(elements, func(i, j int) bool {
		if sortErr != nil {
			return false
		}
		if len(args) == 1 {
			result, err := e.callValue(args[0], []runtime.Value{elements[i], elements[j]})
			if err != nil {
				sortErr = err
				return false
			}
			less, err := native.SortLess(result)
			if err != nil {
				sortErr = err
				return false
			}
			return less
		}
		cmp, err := e.compareForOrdering(elements[i], elements[j])
		if err != nil {
			sortErr = err
			return false
		}
		return cmp < 0
	})
	return sortErr
}

func (e *Evaluator) iterableValues(value runtime.Value) ([]runtime.Value, error) {
	switch value := value.(type) {
	case *runtime.List:
		return value.Items(), nil
	case *runtime.Generator:
		values := []runtime.Value{}
		for {
			next, ok, err := value.NextFor(e)
			if err != nil {
				return nil, err
			}
			if !ok {
				return values, nil
			}
			values = append(values, next)
		}
	case runtime.Dict:
		return runtime.DictPairs(value), nil
	case runtime.Set:
		return runtime.SetValues(value), nil
	case runtime.String:
		return runtime.StringChars(value), nil
	default:
		return nil, fmt.Errorf("%s is not iterable", value.TypeName())
	}
}

func (e *Evaluator) evalBoolCondition(expr ast.Expression, env *runtime.Environment) (bool, error) {
	value, err := e.evalExpression(expr, env)
	if err != nil {
		return false, err
	}
	boolValue, ok := value.(runtime.Bool)
	if !ok {
		return false, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("condition must be bool, got %s", value.TypeName())}
	}
	return boolValue.Value, nil
}

// applyCallableValue dispatches a CallExpression whose callee has
// already been evaluated to a runtime value. Used both for the normal
// "callee is an expression" path and for the parenthesized-selector
// form `(obj.fn)(args)` that must invoke obj.fn's value rather than
// dispatch as a method call.
func (e *Evaluator) applyCallableValue(callee runtime.Value, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	result, err := e.applyCallableValueRaw(callee, call, env, expected)
	if err == nil {
		e.stampDecoratedClassResult(call.Callee, result)
	}
	return result, err
}

func (e *Evaluator) applyCallableValueRaw(callee runtime.Value, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	if fn, ok := callee.(runtime.Function); ok {
		if fn.Bound != nil && len(fn.Bound.Overloads) > 1 {
			return e.applyOverloadedFunction(fn.Bound.Label, fn.Bound.Overloads, call, env, fn.Bound.Instance, expected)
		}
		if variant, ok := fn.PrimitiveReceiver.(runtime.EnumVariant); ok && fn.PrimitiveMethod != "" {
			return e.evalMethodCallExpression(variant, fn.PrimitiveMethod, call, env, expected)
		}
		if fn.UnboundClass != nil && len(call.Arguments) > 0 && call.Arguments[0].Name == nil && !call.Arguments[0].Spread && len(lookupMethodOverloads(fn.UnboundClass, fn.Name)) > 1 {
			return e.applyUnboundOverloadedMethod(fn, call, env, expected)
		}
		args, err := e.evalFunctionCallArguments(fn, call, env)
		if err != nil {
			return nil, err
		}
		if call.Token.Line > 0 {
			e.currentLine = call.Token.Line
		}
		if fn.ForwardThis {
			if value, ok := env.Get("this"); ok {
				if instance, ok := value.(*runtime.Instance); ok {
					return e.applyFunctionWithThis(fn, args, e.forwardedReceiver(fn, instance))
				}
				if variant, ok := value.(runtime.EnumVariant); ok && (fn.DecoratorOriginal || fn.WrapperLabel != "") {
					return e.applyEnumMethod(fn, args, variant)
				}
			}
		}
		return e.applyFunctionWithTypeArgs(fn, args, call.TypeArguments)
	}
	if overloaded, ok := callee.(runtime.OverloadedFunction); ok {
		return e.applyOverloadedFunction(overloaded.Name, overloaded.Overloads, call, env, nil, expected)
	}
	if class, ok := callee.(*runtime.Class); ok {
		return e.instantiateClassFromCall(class, call, env, expected)
	}
	if bound, ok := callee.(runtime.BoundClass); ok {
		if class, ok := bound.Class.(*runtime.Class); ok {
			return e.instantiateClassFromCall(class, callWithTypeArgs(call, bound.TypeArgs), env, expected)
		}
	}
	if builtin, ok := callee.(runtime.Type); ok {
		if ident, isIdent := call.Callee.(*ast.Identifier); isIdent {
			if _, declared := env.Get(ident.Value); !declared {
				if _, isTypeParam := e.typeParamOwner(ident.ParamName()); isTypeParam {
					return nil, runtime.TypeParamNotConstructibleError(ident.ParamName(), builtin.Name)
				}
			}
		}
	}
	if runtime.IsNominalTypeValue(callee) {
		if ident, isIdent := call.Callee.(*ast.Identifier); isIdent {
			if _, declared := env.Get(ident.Value); !declared {
				if bound, isTypeParam := env.GetTypeBinding(ident.ParamName()); isTypeParam {
					return nil, runtime.TypeParamNotClassError(ident.ParamName(), bound)
				}
			}
		}
	}
	if instance, ok := callee.(*runtime.Instance); ok {
		method, ok := lookupMethod(instance.Class, "__invoke")
		if !ok {
			return nil, fmt.Errorf("%s is not callable", call.Callee.String())
		}
		if len(lookupMethodOverloads(instance.Class, "__invoke")) > 1 {
			if overloads, found := e.instanceMethodValue(instance, "__invoke"); found {
				return e.applyCallableValue(overloads, call, env, expected)
			}
		}
		args, err := e.evalFunctionCallArguments(method, call, env)
		if err != nil {
			return nil, err
		}
		if call.Token.Line > 0 {
			e.currentLine = call.Token.Line
		}
		return e.applyFunctionWithThis(method, args, instance)
	}
	return nil, fmt.Errorf("%s is not callable", call.Callee.String())
}

// applyUnboundOverloadedMethod calls a method reflected from a class with its receiver first, selecting over the receiver's overloads.
func (e *Evaluator) applyUnboundOverloadedMethod(fn runtime.Function, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	first, err := e.evalExpression(call.Arguments[0].Value, env)
	if err != nil {
		return nil, err
	}
	class := fn.UnboundClass
	receiver, err := unboundMethodReceiver(class.DeclaringModule(), class.Name, fn.Name, []runtime.Value{first})
	if err != nil {
		return nil, err
	}
	rest := *call
	rest.Arguments = call.Arguments[1:]
	return e.applyOverloadedFunction(class.Name+"."+fn.Name, lookupMethodOverloads(receiver.Class, fn.Name), &rest, env, receiver, expected)
}

func (e *Evaluator) stampDecoratedClassResult(callee ast.Expression, result runtime.Value) {
	ident, ok := callee.(*ast.Identifier)
	if !ok {
		return
	}
	className, ok := e.decoratedClassIdents[ident.Value]
	if !ok {
		return
	}
	instance, ok := result.(*runtime.Instance)
	if !ok || instance == nil || instance.Class == nil {
		return
	}
	if instance.Class.Name == className {
		return
	}
	instance.ExtraTypeNames = append(instance.ExtraTypeNames, className)
}

func (e *Evaluator) evalCallWithExpectedType(call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	if len(call.TypeArguments) > 0 {
		copied := *call
		copied.TypeArguments = make([]*ast.TypeRef, len(call.TypeArguments))
		for i, arg := range call.TypeArguments {
			copied.TypeArguments[i] = typealias.Qualified(substituteEnvBindings(e.resolveTypeRef(arg, env), env))
		}
		call = &copied
	}
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "parent" {
		this, err := currentInstance(env)
		if err != nil {
			return nil, err
		}
		// Resolve the lexical class (the class whose method body is currently
		// executing) rather than the runtime class of `this`. Falling back to
		// `this.Class` is only correct when the method body is directly that
		// of the runtime class - otherwise parent() inside an inherited
		// constructor would re-target the same class it lives in.
		lexicalClass := this.Class
		if len(e.classStack) > 0 {
			lexicalClass = e.classStack[len(e.classStack)-1]
		}
		parentClass := lexicalClass.Parent
		if call.InDestructor {
			return runtime.Null{}, e.destroy(parentClass, this)
		}
		if parentClass == nil || len(parentClass.Constructors) == 0 {
			if parentClass != nil && isErrorDerived(parentClass) {
				args, err := e.errorMessageCallArgs(parentClass.Name, call, env)
				if err != nil {
					return nil, err
				}
				message, given, err := runtime.ErrorMessageArg(parentClass.Name, args)
				if err != nil {
					return nil, err
				}
				if !runtime.IsBuiltinErrorClassValue(parentClass) {
					if err := e.constructInherited(this, parentClass.Parent); err != nil {
						return nil, err
					}
				}
				if given {
					this.SetErrorMessage(message.Value)
				}
				return runtime.Null{}, nil
			}
			if parentClass != nil {
				if passes, err := e.callPassesArguments(call, env); err != nil {
					return nil, err
				} else if passes {
					return nil, fmt.Errorf("%s constructor expects no arguments", parentClass.Name)
				}
			}
			if parentClass != nil {
				return runtime.Null{}, e.constructInherited(this, parentClass.Parent)
			}
			return runtime.Null{}, nil
		}
		_, err = e.applyOverloadedMethod(parentClass.Name, parentConstructors(parentClass, this), nil, call, env, this, nil)
		if err != nil {
			return nil, err
		}
		for _, f := range parentClass.ImmutableFields {
			this.LockField(f)
		}
		return runtime.Null{}, nil
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "typeof" {
		args, err := e.evalCallArguments(call, env)
		if err != nil {
			return nil, err
		}
		if len(args) != 1 {
			return nil, fmt.Errorf("typeof expects exactly one argument")
		}
		switch evalTypeofArg := args[0].(type) {
		case runtime.BoundClass:
			return runtime.Type{Name: runtime.ClassValueName(evalTypeofArg.Class)}, nil
		case *runtime.Class:
			return runtime.Type{Name: evalTypeofArg.Name}, nil
		case runtime.BytecodeClass:
			return runtime.Type{Name: evalTypeofArg.Name}, nil
		default:
			return runtime.Type{Name: args[0].TypeName()}, nil
		}
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "dump" {
		return e.evalDumpCall(call, env)
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "dir" {
		return e.evalDirCall(call, env)
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "range" {
		return e.evalRangeBuiltin(call, env)
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "zrange" {
		return e.evalZRangeBuiltin(call, env)
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && e.namesBuiltinError(ident.Value, env) {
		args, err := e.errorMessageCallArgs(ident.Value, call, env)
		if err != nil {
			return nil, err
		}
		return newErrorValue(ident.Value, args)
	}
	if ident, ok := call.Callee.(*ast.Identifier); ok && ident.Value == "assert" {
		return e.evalAssertCall(call, env)
	}
	// A parenthesized selector like `(this.fn)(args)` is a
	// "call the value" expression, not a method call. Bypass the
	// module / method dispatch and evaluate the selector as a value.
	if selector, ok := call.Callee.(*ast.SelectorExpression); ok && selector.Parenthesized {
		callee, err := e.evalExpression(call.Callee, env)
		if err != nil {
			return nil, err
		}
		return e.applyCallableValue(callee, call, env, expected)
	}
	module, name, ok := selectorName(call.Callee)
	/* Local shadowing wins over module-call dispatch: if the
	 * receiver of an `X.Y(...)` call resolves in the current
	 * scope to a non-module value (a list, a class instance, a
	 * closure, ...), treat it as a method call on that value
	 * rather than as a module-export lookup. Important because
	 * the evaluator's `imports` table is process-wide - a sibling
	 * module's `import errors as errors` would otherwise cause
	 * `let errors = []` in our function to dispatch to the
	 * unrelated module's namespace. */
	if ok {
		if value, found := env.Get(module); found {
			if _, isModule := value.(*runtime.Module); !isModule {
				if selector, ok := call.Callee.(*ast.SelectorExpression); ok {
					if v, handled, err := e.evalParentMethodCall(selector, call, env, expected); handled {
						return v, err
					}
					receiver, err := e.evalExpression(selector.Object, env)
					if err != nil {
						return nil, err
					}
					if selector.Optional {
						if _, isNull := receiver.(runtime.Null); isNull {
							return runtime.Null{}, nil
						}
					}
					return e.evalMethodCallExpression(receiver, selector.Name.Value, call, env, expected)
				}
			}
		}
	}
	if !ok {
		if selector, ok := call.Callee.(*ast.SelectorExpression); ok && !selector.Parenthesized {
			if value, handled, err := e.evalParentMethodCall(selector, call, env, expected); handled {
				return value, err
			}
			receiver, err := e.evalExpression(selector.Object, env)
			if err != nil {
				return nil, err
			}
			if selector.Optional {
				if _, isNull := receiver.(runtime.Null); isNull {
					return runtime.Null{}, nil
				}
			}
			return e.evalMethodCallExpression(receiver, selector.Name.Value, call, env, expected)
		}
		callee, err := e.evalExpression(call.Callee, env)
		if err != nil {
			return nil, err
		}
		return e.applyCallableValue(callee, call, env, expected)
	}
	// An env-local Module binding is authoritative; do not consult the global
	// last-write-wins importNames alias map when one is present in scope.
	canonical, hasImportName := e.importNames[module]
	if envValue, ok := env.Get(module); ok {
		if mod, ok := envValue.(*runtime.Module); ok {
			canonical = mod.Canonical
			hasImportName = true
		}
	}
	isReflect := strings.EqualFold(module, "reflect")
	if hasImportName {
		isReflect = strings.EqualFold(canonical, "reflect")
	}
	if isReflect && (name == "function" || name == "class" || name == "interface" || name == "module") {
		return e.evalReflectLookupCall(call, env, name)
	}
	if isReflect && name == "classes" {
		return e.evalReflectClassesCall(call, env)
	}
	// reflect is fully ambient on the VM (compiler special form); an
	// unshadowed bare `reflect.X(...)` dispatches without an import here too.
	ambientReflect := strings.EqualFold(module, "reflect")
	if !e.imports[module] && !ambientReflect && !e.ambientTypeStatics(module, env) {
		if selector, ok := call.Callee.(*ast.SelectorExpression); ok {
			if value, handled, err := e.evalParentMethodCall(selector, call, env, expected); handled {
				return value, err
			}
			receiver, err := e.evalExpression(selector.Object, env)
			if err != nil {
				return nil, err
			}
			if selector.Optional {
				if _, isNull := receiver.(runtime.Null); isNull {
					return runtime.Null{}, nil
				}
			}
			return e.evalMethodCallExpression(receiver, selector.Name.Value, call, env, expected)
		}
		return nil, fmt.Errorf("module %q has not been imported", module)
	}

	functions, ok := map[string]builtinFunc(nil), false
	e.ensureBuiltinFunctions()
	if hasImportName {
		functions, ok = e.builtins[canonical]
	} else {
		functions, ok = e.builtins[module]
	}
	if !ok {
		return e.callModuleExport(module, name, call, env, expected)
	}
	function, ok := functions[name]
	if !ok {
		if e.moduleExportExists(module, name, env) {
			return e.callModuleExport(module, name, call, env, expected)
		}
		if hasImportName {
			return nil, fmt.Errorf("unknown function %s.%s", canonical, name)
		}
		return nil, fmt.Errorf("unknown function %s.%s", module, name)
	}
	effModule := module
	if hasImportName {
		effModule = canonical
	}
	return e.callNativeModuleFunction(function, call, env, effModule, name)
}

func (e *Evaluator) callNativeModuleFunction(function builtinFunc, call *ast.CallExpression, env *runtime.Environment, module, name string) (runtime.Value, error) {
	if native.ForwardsNamedArgs(module, name) {
		return e.callForwardingNative(function, call, env, module, name)
	}
	args, err := e.evalNativeCallArguments(call, env, module, name)
	if err != nil {
		return nil, err
	}
	return function(call, args)
}

// callForwardingNative evaluates a forwarding native's arguments in source order, then hands it a call whose arguments put its fixed parameters first so the remaining names are forwarded.
func (e *Evaluator) callForwardingNative(function func(*ast.CallExpression, []runtime.Value) (runtime.Value, error), call *ast.CallExpression, env *runtime.Environment, module, name string) (runtime.Value, error) {
	provided, err := e.evalDetailedCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(provided))
	order := make([]int, len(provided))
	outNames := names
	hasNamed := false
	for i, arg := range provided {
		names[i], order[i] = arg.name, i
		hasNamed = hasNamed || arg.name != ""
	}
	if hasNamed {
		if order, outNames, err = native.ForwardedArgOrder(module, name, names); err != nil {
			return nil, err
		}
	}
	rewritten := *call
	rewritten.Arguments = make([]ast.CallArgument, len(order))
	args := make([]runtime.Value, len(order))
	for k, idx := range order {
		args[k] = provided[idx].value
		if outNames[k] != "" {
			rewritten.Arguments[k].Name = &ast.Identifier{Token: call.Token, Value: outNames[k]}
		}
	}
	return function(&rewritten, args)
}

// evalNativeCallArguments evaluates a native call's arguments, binding named arguments to the native's declared parameter order; falls back to positional evaluation when there are no names, a spread is present, or the native has no signature.
func (e *Evaluator) evalNativeCallArguments(call *ast.CallExpression, env *runtime.Environment, module, function string) ([]runtime.Value, error) {
	hasNamed, hasSpread := false, false
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			hasNamed = true
		}
		if arg.Spread {
			hasSpread = true
		}
	}
	if !hasNamed || hasSpread {
		return e.evalCallArguments(call, env)
	}
	bargs := make([]binding.Arg, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			bargs[i].Name = arg.Name.Value
		}
	}
	sources, ok, bindErr := native.BindNativeCall(module, function, bargs)
	if !ok {
		return e.evalCallArguments(call, env)
	}
	values := make([]runtime.Value, len(call.Arguments))
	for i, arg := range call.Arguments {
		v, err := e.evalExpression(arg.Value, env)
		if err != nil {
			return nil, err
		}
		values[i] = v
	}
	if bindErr != nil {
		return nil, bindErr
	}
	return native.ApplyArgSources(sources, values), nil
}

func (e *Evaluator) moduleExportExists(module, name string, env *runtime.Environment) bool {
	moduleValue, ok := env.Get(module)
	if !ok {
		return false
	}
	userModule, ok := moduleValue.(*runtime.Module)
	if !ok {
		return false
	}
	return userModule.HasExport(name)
}

func (e *Evaluator) callModuleExport(module, name string, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	moduleValue, valueOK := env.Get(module)
	if !valueOK {
		return nil, fmt.Errorf("unknown module %s", module)
	}
	userModule, moduleOK := moduleValue.(*runtime.Module)
	if !moduleOK {
		return nil, fmt.Errorf("%s is not a module", module)
	}
	return e.callModuleValueExport(module, userModule, name, call, env, expected)
}

// callModuleValueExport calls a module's export by name, whether the module was reached by its import alias or as a value.
func (e *Evaluator) callModuleValueExport(module string, userModule *runtime.Module, name string, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	value, exportOK := userModule.Export(name)
	if !exportOK {
		return nil, fmt.Errorf("module %s has no export %s%s", module, name, e.shadowNote(userModule.Canonical))
	}
	if fn, ok := value.(runtime.Function); ok && (fn.Bound == nil || len(fn.Bound.Overloads) <= 1) {
		args, err := e.evalFunctionCallArguments(fn, call, env)
		if err != nil {
			return nil, err
		}
		if call.Token.Line > 0 {
			e.currentLine = call.Token.Line
		}
		return e.applyFunctionWithTypeArgs(fn, args, call.TypeArguments)
	}
	if overloaded, ok := value.(runtime.OverloadedFunction); ok {
		return e.applyOverloadedFunction(module+"."+name, overloaded.Overloads, call, env, nil, expected)
	}
	if class, ok := value.(*runtime.Class); ok {
		return e.instantiateClassFromCall(class, call, env, expected)
	}
	if runtime.IsCallableValue(value) {
		return e.applyCallableValue(value, call, env, expected)
	}
	return nil, fmt.Errorf("%s.%s is not callable", module, name)
}

// namesBuiltinType reports whether object is a built-in type name written directly, whose statics it reaches.
func namesBuiltinType(object ast.Expression, env *runtime.Environment) bool {
	ident, ok := object.(*ast.Identifier)
	if !ok || !runtime.IsBuiltinTypeName(strings.ToLower(ident.Value)) {
		return false
	}
	_, bound := env.Get(ident.Value)
	return !bound
}

// moduleMemberSelector splits mod.Name where mod is an imported user module.
func moduleMemberSelector(expr ast.Expression, env *runtime.Environment) (*runtime.Module, *ast.Identifier, string, bool) {
	selector, ok := expr.(*ast.SelectorExpression)
	if !ok || selector.Optional || selector.Name == nil {
		return nil, nil, "", false
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return nil, nil, "", false
	}
	value, ok := env.Get(ident.Value)
	if !ok {
		return nil, nil, "", false
	}
	module, ok := value.(*runtime.Module)
	return module, ident, selector.Name.Value, ok
}

// moduleTypeAliasType is .type of mod.Alias for an exported alias that has no runtime value.
func (e *Evaluator) moduleTypeAliasType(object ast.Expression, env *runtime.Environment) (runtime.Value, bool, error) {
	module, ident, member, ok := moduleMemberSelector(object, env)
	if !ok {
		return nil, false, nil
	}
	if module.HasExport(member) {
		return nil, false, nil
	}
	if _, isAlias := module.TypeAliases[member]; !isAlias {
		return nil, false, nil
	}
	written := ident.Value + "." + member
	target := e.resolveTypeRef(&ast.TypeRef{Token: ident.Token, Name: written}, env)
	if _, plain := typealias.NameExpression(target, ident.Token); plain && runtime.IsBuiltinTypeName(target.Name) {
		return runtime.Type{Name: strings.ToLower(target.Name)}, true, nil
	}
	if kind, className, _ := runtime.ClassifyTypeParamBinding(target); kind == runtime.TypeParamBindingClass {
		return runtime.Type{Name: className[strings.LastIndexByte(className, '.')+1:]}, true, nil
	}
	return nil, true, runtime.TypeAliasNotClassError(written, target.String())
}

// namesTypeDirectly reports whether object spells a declared or imported type rather than reading a variable.
func (e *Evaluator) namesTypeDirectly(object ast.Expression, name string, env *runtime.Environment) bool {
	if ident, ok := object.(*ast.Identifier); ok {
		return ident.Value == name || env.IsImported(ident.Value)
	}
	_, _, _, ok := moduleMemberSelector(object, env)
	return ok
}

func (e *Evaluator) evalSelectorExpression(expr *ast.SelectorExpression, env *runtime.Environment) (runtime.Value, error) {
	if expr.Name.Value == "type" && !expr.Optional {
		if ident, ok := expr.Object.(*ast.Identifier); ok {
			if _, bound := env.Get(ident.Value); !bound {
				if alias, aliased := env.GetTypeAlias(ident.Value); aliased {
					if target, named := typealias.NameExpression(alias, ident.Token); named {
						return e.evalSelectorExpression(&ast.SelectorExpression{Token: expr.Token, Object: target, Name: expr.Name}, env)
					}
					if kind, className, _ := runtime.ClassifyTypeParamBinding(alias); kind == runtime.TypeParamBindingClass {
						return runtime.Type{Name: className[strings.LastIndexByte(className, '.')+1:]}, nil
					}
					return nil, runtime.TypeAliasNotClassError(ident.Token.Literal, alias.String())
				}
			}
		}
		if value, handled, err := e.moduleTypeAliasType(expr.Object, env); handled {
			return value, err
		}
		obj, err := e.evalExpression(expr.Object, env)
		var undeclared runtime.TypeNotDeclaredError
		if (err != nil && !errors.As(err, &undeclared)) || runtime.IsNominalTypeValue(obj) {
			if nominal, ok := e.nominalTypeParamName(expr.Object, env); ok {
				return runtime.Type{Name: nominal}, nil
			}
		}
		if err != nil {
			return nil, err
		}
		switch v := obj.(type) {
		case runtime.Type:
			if ident, ok := expr.Object.(*ast.Identifier); ok {
				if _, bound := env.Get(ident.Value); !bound {
					return v, nil
				}
			}
			return runtime.Type{Name: v.TypeName()}, nil
		case *runtime.Class:
			return runtime.Type{Name: v.Name}, nil
		case runtime.BytecodeClass:
			return runtime.Type{Name: v.Name}, nil
		case runtime.BoundClass:
			return runtime.Type{Name: runtime.ClassValueName(v.Class)}, nil
		case *runtime.Interface:
			if e.namesTypeDirectly(expr.Object, v.Name, env) {
				return runtime.Type{Name: v.Name}, nil
			}
			return runtime.Type{Name: v.TypeName()}, nil
		default:
			return runtime.Type{Name: obj.TypeName()}, nil
		}
	}
	object, err := e.evalExpression(expr.Object, env)
	if err != nil {
		return nil, err
	}
	if expr.Optional {
		if _, isNull := object.(runtime.Null); isNull {
			return runtime.Null{}, nil
		}
	}
	if instance, ok := object.(*runtime.Instance); ok {
		if instance.Err != nil {
			if value, ok := runtime.ErrorMember(instance.Err, expr.Name.Value); ok {
				return value, nil
			}
		}
		if value, ok := instance.GetField(expr.Name.Value); ok {
			return value, nil
		}
		if bound, ok := e.instanceMethodValue(instance, expr.Name.Value); ok {
			return bound, nil
		}
		if instance.Err != nil && native.IsErrorMethod(expr.Name.Value) {
			return e.primitiveMethodValue(instance, expr.Name.Value), nil
		}
		if method, ok, err := e.lookupMethodFor(instance.Class, "__get", runtime.String{Value: expr.Name.Value}); err != nil {
			return nil, err
		} else if ok {
			return e.applyFunctionWithThis(method, []runtime.Value{runtime.String{Value: expr.Name.Value}}, instance)
		}
		if err := staticViaInstanceError(instance.Class, expr.Name.Value, false); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s has no field %s", instance.Class.Name, expr.Name.Value)
	}
	if class, ok := object.(*runtime.Class); ok {
		if value, ok := lookupStaticValue(class, expr.Name.Value); ok {
			return value, nil
		}
		if overloads := lookupStaticMethodOverloads(class, expr.Name.Value); len(overloads) > 0 {
			if len(overloads) > 1 {
				return e.overloadSetMethodValue(class.Name+"."+expr.Name.Value, overloads, nil), nil
			}
			return overloads[0], nil
		}
		if method, ok := lookupStaticMethod(class, "__getStatic"); ok {
			return e.applyFunction(method, []runtime.Value{runtime.String{Value: expr.Name.Value}})
		}
		return nil, fmt.Errorf("unknown static member %s.%s", class.Name, expr.Name.Value)
	}
	if module, ok := object.(*runtime.Module); ok {
		if value, ok := module.Export(expr.Name.Value); ok {
			return value, nil
		}
		canonical := module.Canonical
		if canonical == "" {
			canonical = module.Name
		}
		if value, ok := e.NativeMemberValue(canonical, expr.Name.Value); ok {
			return value, nil
		}
		return nil, fmt.Errorf("module %s has no export %s%s", module.Name, expr.Name.Value, e.shadowNote(canonical))
	}
	if typeVal, ok := object.(runtime.Type); ok {
		// Builtin type statics as first-class values (no import):
		// string.compare, bytes.fromString, ...
		if !namesBuiltinType(expr.Object, env) {
			return nil, native.UnknownMethodError("Type", expr.Name.Value)
		}
		if v, ok := e.nativeBuiltinValue(typeVal.Name, expr.Name.Value); ok {
			return v, nil
		}
		return nil, fmt.Errorf("%s has no static member %s", typeVal.Name, expr.Name.Value)
	}
	if errValue, ok := object.(runtime.Error); ok {
		if value, ok := runtime.ErrorMember(&errValue, expr.Name.Value); ok {
			return value, nil
		}
		if v, ok := errValue.Fields[expr.Name.Value]; ok {
			return v, nil
		}
		if native.IsErrorMethod(expr.Name.Value) {
			return e.primitiveMethodValue(errValue, expr.Name.Value), nil
		}
		return nil, fmt.Errorf("%s has no field %s", errValue.Class, expr.Name.Value)
	}
	if task, ok := object.(*runtime.Task); ok {
		switch expr.Name.Value {
		case "done":
			return runtime.Bool{Value: task.Done()}, nil
		case "cancelled":
			return runtime.Bool{Value: task.Cancelled()}, nil
		}
		return nil, fmt.Errorf("Task has no field %s", expr.Name.Value)
	}
	if enum, ok := object.(*runtime.EnumDef); ok {
		return runtime.EnumVariantMember(enum, expr.Name.Value)
	}
	if ev, ok := object.(runtime.EnumVariant); ok {
		value, err := enumVariantField(ev, expr.Name.Value)
		if err != nil {
			if method, found := e.lookupEnumMethod(ev.Enum, expr.Name.Value); found {
				return enumMethodValue(method, ev, expr.Name.Value), nil
			}
		}
		return value, err
	}
	if r, ok := object.(runtime.Range); ok {
		switch expr.Name.Value {
		case "start":
			return runtime.Int{Value: new(big.Int).Set(r.Start)}, nil
		case "end":
			return runtime.Int{Value: new(big.Int).Set(r.End)}, nil
		case "step":
			return runtime.Int{Value: new(big.Int).Set(r.Step)}, nil
		case "length":
			return runtime.Int{Value: r.Length()}, nil
		case "first":
			if r.Length().Sign() == 0 {
				return runtime.Null{}, nil
			}
			return runtime.Int{Value: new(big.Int).Set(r.Start)}, nil
		case "last":
			n := r.Length()
			if n.Sign() == 0 {
				return runtime.Null{}, nil
			}
			last := new(big.Int).Mul(r.Step, new(big.Int).Sub(n, big.NewInt(1)))
			last.Add(last, r.Start)
			return runtime.Int{Value: last}, nil
		}
		return nil, fmt.Errorf("range has no field %s", expr.Name.Value)
	}
	if expr.Name.Value == "length" {
		switch v := object.(type) {
		case runtime.String:
			return runtime.SmallInt{Value: int64(len([]rune(v.Value)))}, nil
		case runtime.Bytes:
			return runtime.SmallInt{Value: int64(len(v.Value))}, nil
		case *runtime.List:
			return runtime.SmallInt{Value: int64(v.Len())}, nil
		case runtime.Dict:
			return runtime.SmallInt{Value: int64(v.Len())}, nil
		case runtime.Set:
			return runtime.SmallInt{Value: int64(v.Len())}, nil
		}
	}
	if native.IsPrimitiveMethod(object.TypeName(), expr.Name.Value) {
		return e.primitiveMethodValue(object, expr.Name.Value), nil
	}
	return nil, fmt.Errorf("%s has no field %s", object.TypeName(), expr.Name.Value)
}

// primitiveMethodValue binds a primitive's method to its receiver as a callable value.
func (e *Evaluator) primitiveMethodValue(receiver runtime.Value, name string) runtime.Function {
	return runtime.Function{
		Name:              receiver.TypeName() + "." + name,
		PrimitiveReceiver: receiver,
		PrimitiveMethod:   name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return e.evalMethodCall(receiver, name, args)
		},
		Rebinding: &runtime.MethodRebinding{Receiver: receiver, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
			return e.primitiveMethodValue(copy, name), true
		}},
	}
}

// instanceMethodValue is the bound value `instance.name` evaluates to when name is a method.
func (e *Evaluator) instanceMethodValue(instance *runtime.Instance, name string) (runtime.Function, bool) {
	method, ok := lookupMethod(instance.Class, name)
	if !ok {
		return runtime.Function{}, false
	}
	owner := instance.Class
	for owner != nil {
		if len(owner.Methods[strings.ToLower(name)]) > 0 {
			break
		}
		owner = owner.Parent
	}
	var bound runtime.Function
	switch overloads := lookupMethodOverloads(instance.Class, name); {
	case method.Native != nil && owner != nil && native.IsNativeModule(owner.Module):
		bound = boundReflectMethodFunction(instance.Class.Name+"."+name, []runtime.Function{method}, instance, e)
		bound.Identity = runtime.NewFunctionIdentity()
	case len(overloads) > 1:
		bound = e.overloadSetMethodValue(instance.Class.Name+"."+name, overloads, instance)
	default:
		bound = method
		bound.TypeBindings = functionCheckBindings(method, instance)
		bound.Env = bindMethodEnv(method, instance)
		// this is captured on bound.Env; don't also forward the caller's this when this value is invoked inside another method.
		bound.ForwardThis = false
		if method.ReceiverBound {
			bound.DecoratedReceiver = instance
		}
		bound.ReceiverBound = true
		bound.Identity = runtime.NewFunctionIdentity()
	}
	bound.Rebinding = &runtime.MethodRebinding{Receiver: instance, Rebind: func(copy runtime.Value) (runtime.Function, bool) {
		receiver, ok := copy.(*runtime.Instance)
		if !ok {
			return runtime.Function{}, false
		}
		return e.instanceMethodValue(receiver, name)
	}}
	return bound, true
}

func randomBytes(n int) []byte {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		// Fall back to a low-quality timestamp seed - never blocks the
		// VM on entropy starvation. Tracing IDs are not security-
		// sensitive; collision risk is negligible for typical loads.
		for i := range buf {
			buf[i] = byte(time.Now().UnixNano() >> uint(i*8))
		}
	}
	return buf
}

func copyDict(value runtime.Dict) runtime.Dict {
	entries := make(map[string]runtime.DictEntry, value.Len())
	value.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
		entries[key] = entry
		return true
	})
	return runtime.DictFromEntries(entries, nil)
}

func stringWithOptionalUTF8Encoding(call *ast.CallExpression, args []runtime.Value) (string, error) {
	if len(args) != 1 && len(args) != 2 {
		return "", fmt.Errorf("%s expects string and optional encoding", call.Callee.String())
	}
	text, ok := args[0].(runtime.String)
	if !ok {
		return "", fmt.Errorf("%s text must be string", call.Callee.String())
	}
	if len(args) == 2 {
		encoding, ok := args[1].(runtime.String)
		if !ok {
			return "", fmt.Errorf("%s encoding must be string", call.Callee.String())
		}
		if !isUTF8Encoding(encoding.Value) {
			return "", fmt.Errorf("%s currently supports only utf-8 encoding", call.Callee.String())
		}
	}
	return text.Value, nil
}

func bytesWithOptionalUTF8Encoding(call *ast.CallExpression, args []runtime.Value) ([]byte, error) {
	if len(args) != 1 && len(args) != 2 {
		return nil, fmt.Errorf("%s expects bytes and optional encoding", call.Callee.String())
	}
	data, ok := args[0].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s data must be bytes", call.Callee.String())
	}
	if len(args) == 2 {
		encoding, ok := args[1].(runtime.String)
		if !ok {
			return nil, fmt.Errorf("%s encoding must be string", call.Callee.String())
		}
		if !isUTF8Encoding(encoding.Value) {
			return nil, fmt.Errorf("%s currently supports only utf-8 encoding", call.Callee.String())
		}
	}
	return data.Value, nil
}

func isUTF8Encoding(value string) bool {
	normalized := strings.ToLower(strings.ReplaceAll(value, "_", "-"))
	return normalized == "utf-8" || normalized == "utf8"
}

func singleBytesValue(call *ast.CallExpression, args []runtime.Value) ([]byte, error) {
	if len(args) != 1 {
		return nil, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	value, ok := args[0].(runtime.Bytes)
	if !ok {
		return nil, fmt.Errorf("%s expects bytes", call.Callee.String())
	}
	return value.Value, nil
}

func int64Argument(call *ast.CallExpression, value runtime.Value, name string) (int64, error) {
	n, err := rawInt64(value, name)
	if err != nil {
		return 0, fmt.Errorf("%s %w", call.Callee.String(), err)
	}
	return n, nil
}

func rawInt64(value runtime.Value, name string) (int64, error) {
	n, ok := native.AsInt64(value)
	if !ok {
		return 0, fmt.Errorf("%s must be int", name)
	}
	return n, nil
}

func bytesFromStringOrBytes(call *ast.CallExpression, value runtime.Value, name string) ([]byte, error) {
	switch value := value.(type) {
	case runtime.String:
		return []byte(value.Value), nil
	case runtime.Bytes:
		return value.Value, nil
	default:
		return nil, fmt.Errorf("%s %s must be string or bytes", call.Callee.String(), name)
	}
}

func putDict(entries map[string]runtime.DictEntry, key string, value runtime.Value) {
	keyValue := runtime.String{Value: key}
	entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: value}
}

// putDictV mutates a Dict through its accessor, so it works for both
// literal map-state dicts and inline-store dicts.
func putDictV(d runtime.Dict, key string, value runtime.Value) {
	keyValue := runtime.String{Value: key}
	d.PutEntry(native.DictKey(keyValue), runtime.DictEntry{Key: keyValue, Value: value})
}

func fieldsFromDict(d runtime.Dict) map[string]runtime.Value {
	fields := map[string]runtime.Value{}
	d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		if key, ok := entry.Key.(runtime.String); ok {
			fields[key.Value] = entry.Value
		}
		return true
	})
	return fields
}

func dictField(dict runtime.Dict, key string) (runtime.Value, bool) {
	entry, ok := dict.GetStringEntry(key)
	if ok {
		return entry.Value, true
	}
	var found runtime.Value
	hit := false
	dict.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
		if stringKey, ok := entry.Key.(runtime.String); ok && stringKey.Value == key {
			found = entry.Value
			hit = true
			return false
		}
		return true
	})
	return found, hit
}

func dictStringField(dict runtime.Dict, key string) (string, bool) {
	value, ok := dictField(dict, key)
	if !ok {
		return "", false
	}
	text, ok := value.(runtime.String)
	if !ok {
		return "", false
	}
	return text.Value, true
}

func firstDictStringField(dict runtime.Dict, keys ...string) (string, bool) {
	for _, key := range keys {
		if value, ok := dictStringField(dict, key); ok {
			return value, true
		}
	}
	return "", false
}

func dictBoolField(dict runtime.Dict, key string) (bool, bool) {
	value, ok := dictField(dict, key)
	if !ok {
		return false, false
	}
	boolValue, ok := value.(runtime.Bool)
	if !ok {
		return false, false
	}
	return boolValue.Value, true
}

func runtimeInt64(value runtime.Value, name string) (int64, error) {
	intValue, ok := native.AsInt64(value)
	if !ok {
		return 0, fmt.Errorf("%s must be int", name)
	}
	return intValue, nil
}

func toInt64(v runtime.Value) (int64, bool) {
	switch x := v.(type) {
	case runtime.SmallInt:
		return x.Value, true
	case runtime.Int:
		if x.Value.IsInt64() {
			return x.Value.Int64(), true
		}
	}
	return 0, false
}

// NativeObjectMethod is the shared NativeObject dispatch the VM routes to for backend parity.
func (e *Evaluator) NativeObjectMethod(nativeObject runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	return e.NativeObjectMethodHosted(nil, nativeObject, name, args)
}

// NativeObjectMethodHosted is NativeObjectMethod for the VM or evaluator that calls it.
func (e *Evaluator) NativeObjectMethodHosted(caller any, nativeObject runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error) {
	switch nativeObject.Kind {
	case "IOBuffer":
		return e.ioBufferMethod(nativeObject, name, args)
	case "IOStream", "IOCapture":
		return e.ioStreamMethod(nativeObject, name, args)
	case "JsonReader":
		return e.jsonReaderMethod(nativeObject, name, args)
	case "XmlReader":
		return e.xmlReaderMethod(nativeObject, name, args)
	case "CsvReader":
		return e.csvReaderMethod(nativeObject, name, args)
	case "YamlReader":
		return e.yamlReaderMethod(nativeObject, name, args)
	case "Logger":
		return e.loggerMethod(caller, nativeObject, name, args)
	default:
		return nil, fmt.Errorf("%s has no method %s", nativeObject.TypeName(), name)
	}
}

func jsonToValue(value any, exponents *runtime.ExponentBudget) (runtime.Value, error) {
	switch value := value.(type) {
	case nil:
		return runtime.Null{}, nil
	case bool:
		return runtime.Bool{Value: value}, nil
	case string:
		return runtime.String{Value: value}, nil
	case json.Number:
		text := value.String()
		if strings.ContainsAny(text, ".eE") {
			decimal, err := exponents.ParseDecimal(text)
			if err != nil {
				return nil, err
			}
			return decimal, nil
		}
		return runtime.ParseIntText(text)
	case []any:
		elements := make([]runtime.Value, 0, len(value))
		for _, item := range value {
			converted, err := jsonToValue(item, exponents)
			if err != nil {
				return nil, err
			}
			elements = append(elements, converted)
		}
		return &runtime.List{Elements: elements}, nil
	case map[string]any:
		entries := map[string]runtime.DictEntry{}
		for key, item := range value {
			converted, err := jsonToValue(item, exponents)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: converted}
		}
		return runtime.DictFromEntries(entries, nil), nil
	default:
		return nil, fmt.Errorf("unsupported JSON value %T", value)
	}
}

func tomlParseError(err error, text string) native.ParseError {
	var parseErr tomllib.ParseError
	if errors.As(err, &parseErr) {
		message := parseErr.Message
		if message == "" {
			message = parseErr.Error()
		}
		offset := int64(-1)
		if parseErr.Position.Start >= 0 {
			offset = int64(parseErr.Position.Start + 1)
		}
		result := native.NewParseError(message, text, offset)
		if parseErr.Position.Line > 0 {
			result.Line = int64(parseErr.Position.Line)
		}
		return result
	}
	return native.NewParseError(err.Error(), text, -1)
}

func yamlTextParseError(err error, text string) native.ParseError {
	parseErr := native.NewParseError(err.Error(), text, -1)
	if yamlErr, ok := err.(*yamllib.TypeError); ok && len(yamlErr.Errors) > 0 {
		parseErr.Message = strings.Join(yamlErr.Errors, "; ")
	}
	if line := native.ParseLineNumberFromMessage(parseErr.Message); line > 0 {
		parseErr.Line = line
	}
	return parseErr
}

// The library formats positional errors as "line N: ..."; update if that changes.
func nativeToValue(value any) (runtime.Value, error) {
	switch value := value.(type) {
	case nil:
		return runtime.Null{}, nil
	case bool:
		return runtime.Bool{Value: value}, nil
	case int:
		return runtime.NewInt64(int64(value)), nil
	case int64:
		return runtime.NewInt64(value), nil
	case float64:
		return runtime.Float{Value: value}, nil
	case string:
		return runtime.String{Value: value}, nil
	case []byte:
		return runtime.Bytes{Value: value}, nil
	case time.Time:
		return runtime.String{Value: value.UTC().Format(time.RFC3339Nano)}, nil
	case []any:
		elements := make([]runtime.Value, 0, len(value))
		for _, item := range value {
			converted, err := nativeToValue(item)
			if err != nil {
				return nil, err
			}
			elements = append(elements, converted)
		}
		return &runtime.List{Elements: elements}, nil
	case map[string]any:
		entries := map[string]runtime.DictEntry{}
		for key, item := range value {
			converted, err := nativeToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: converted}
		}
		return runtime.DictFromEntries(entries, nil), nil
	case map[any]any:
		entries := map[string]runtime.DictEntry{}
		for key, item := range value {
			keyText, ok := key.(string)
			if !ok {
				return nil, fmt.Errorf("only string map keys are supported")
			}
			converted, err := nativeToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: keyText}
			entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: converted}
		}
		return runtime.DictFromEntries(entries, nil), nil
	case map[string]map[string]any:
		entries := map[string]runtime.DictEntry{}
		for key, item := range value {
			converted, err := nativeToValue(item)
			if err != nil {
				return nil, err
			}
			keyValue := runtime.String{Value: key}
			entries[native.DictKey(keyValue)] = runtime.DictEntry{Key: keyValue, Value: converted}
		}
		return runtime.DictFromEntries(entries, nil), nil
	default:
		return nil, fmt.Errorf("unsupported native value %T", value)
	}
}

// namesBuiltinError reports whether name means the built-in error class in env rather than a type declared or imported under that name; a value binding does not hide it.
func (e *Evaluator) namesBuiltinError(name string, env *runtime.Environment) bool {
	return runtime.IsBuiltinErrorClass(name) && e.leavesBuiltinError(name, envValue(env, name), env)
}

func (e *Evaluator) leavesBuiltinError(name string, bound runtime.Value, env *runtime.Environment) bool {
	switch bound.(type) {
	case *runtime.Class, *runtime.Interface, *runtime.EnumDef:
		return false
	}
	if _, aliased := env.GetTypeAlias(name); aliased {
		return false
	}
	declared := e.typeDeclarations[e.currentModule]
	return declared == nil || !declared(name)
}

func isBuiltinErrorClass(name string) bool {
	return runtime.IsBuiltinErrorClass(name)
}

func newErrorValue(class string, args []runtime.Value) (runtime.Value, error) {
	message, _, err := runtime.ErrorMessageArg(class, args)
	if err != nil {
		return nil, err
	}
	return runtime.Error{Class: class, Message: message.Value}, nil
}

func formatArgs(args []runtime.Value) []any {
	out := make([]any, len(args))
	for i, arg := range args {
		out[i] = formatArg(arg)
	}
	return out
}

func formatString(format string, args []runtime.Value) (string, error) {
	formatted := fmt.Sprintf(format, formatArgs(args)...)
	if strings.Contains(formatted, "%!") {
		return "", fmt.Errorf("invalid string.format arguments for %q", format)
	}
	return formatted, nil
}

func decimalFormatScale(value runtime.Value) (int, error) {
	scale, err := indexInt(value)
	if err != nil {
		return 0, fmt.Errorf("decimal scale must be int")
	}
	if scale < 0 || scale > 10000 {
		return 0, fmt.Errorf("decimal scale must be between 0 and 10000")
	}
	return scale, nil
}

func formatArg(value runtime.Value) any {
	switch value := value.(type) {
	case runtime.Null:
		return nil
	case runtime.Bool:
		return value.Value
	case runtime.Int:
		if value.Value.IsInt64() {
			return value.Value.Int64()
		}
		return value.Value.String()
	case runtime.Decimal:
		f, _ := value.Value.Float64()
		return f
	case runtime.Float:
		return value.Value
	case runtime.String:
		return value.Value
	case runtime.Bytes:
		return value.Value
	default:
		return value.Inspect()
	}
}

func (e *Evaluator) evalMethodCallExpression(receiver runtime.Value, name string, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	if _, isNull := receiver.(runtime.Null); isNull {
		if _, err := e.evalDetailedCallArguments(call, env); err != nil {
			return nil, err
		}
		return nil, native.NullReceiverError(name)
	}
	if enumDef, ok := receiver.(*runtime.EnumDef); ok {
		return e.evalEnumDefMethodCall(enumDef, name, call, env)
	}
	if module, ok := receiver.(*runtime.Module); ok {
		if _, exported := module.Export(name); exported {
			return e.callModuleValueExport(module.Name, module, name, call, env, expected)
		}
		canonical := module.Canonical
		if canonical == "" {
			canonical = module.Name
		}
		e.ensureBuiltinFunctions()
		if function, ok := e.builtins[canonical][name]; ok {
			return e.callNativeModuleFunction(function, call, env, canonical, name)
		}
		return nil, fmt.Errorf("module %s has no export %s%s", module.Name, name, e.shadowNote(canonical))
	}
	if class, ok := receiver.(*runtime.Class); ok {
		methods := lookupStaticMethodOverloads(class, name)
		if len(methods) > 0 {
			return e.applyOverloadedMethod(class.Name+"."+name, methods, class, call, env, nil, expected)
		}
		if hooks := lookupStaticMethodOverloads(class, "__callStatic"); len(hooks) > 0 {
			args, err := e.evalMagicCallArguments(call, env, class.Name, name, "__callStatic", hooks)
			if err != nil {
				return nil, err
			}
			if call.Token.Line > 0 {
				e.currentLine = call.Token.Line
			}
			hook, err := e.selectHook(class.Name+".__callStatic", hooks, args, expected)
			if err != nil {
				return nil, err
			}
			return e.applyFunction(hook, args)
		}
		if _, err := e.evalDetailedCallArguments(call, env); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("unknown static method %s.%s", class.Name, name)
	}
	if variant, ok := receiver.(runtime.EnumVariant); ok && (callHasNamedArgument(call) || callHasSpreadArgument(call) && len(variant.Enum.Methods[strings.ToLower(name)]) > 0) {
		return e.evalEnumNamedMethodCall(variant, name, call, env, expected)
	}
	if instance, ok := receiver.(*runtime.Instance); ok {
		methods := lookupMethodOverloads(instance.Class, name)
		if args, bound, err := e.evalCatalogNamedArguments(receiver, name, call, env); bound {
			if err != nil {
				return nil, err
			}
			return e.applyFunctionWithThis(methods[0], args, instance)
		}
		if len(methods) > 0 {
			return e.applyOverloadedMethod(instance.Class.Name+"."+name, methods, nil, call, env, instance, expected)
		}
		if instance.Err != nil && native.IsErrorMethod(name) {
			args, err := e.evalCallArguments(call, env)
			if err != nil {
				return nil, err
			}
			value, _, err := native.ErrorInstanceMethod(instance, name, args)
			return value, err
		}
		hooks := lookupMethodOverloads(instance.Class, "__call")
		if len(hooks) > 0 {
			args, err := e.evalMagicCallArguments(call, env, instance.Class.Name, name, "__call", hooks)
			if err != nil {
				return nil, err
			}
			if call.Token.Line > 0 {
				e.currentLine = call.Token.Line
			}
			hook, err := e.selectHook(instance.Class.Name+".__call", hooks, args, expected)
			if err != nil {
				return nil, err
			}
			return e.applyFunctionWithThis(hook, args, instance)
		}
		if _, err := e.evalDetailedCallArguments(call, env); err != nil {
			return nil, err
		}
		if err := staticViaInstanceError(instance.Class, name, false); err != nil {
			return nil, err
		}
		return nil, native.UnknownMethodError(instance.Class.Name, name)
	}
	return e.evalValueMethodCall(receiver, name, call, env, expected)
}

//go:noinline
func (e *Evaluator) evalEnumDefMethodCall(enumDef *runtime.EnumDef, name string, call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	if callHasNamedArgument(call) {
		if _, err := e.evalDetailedCallArguments(call, env); err != nil {
			return nil, err
		}
		return nil, errors.New(runtime.NamedArgsUnsupported)
	}
	args, err := e.evalCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	for _, v := range enumDef.Variants {
		if strings.EqualFold(v.Name, name) {
			if v.FieldCount != len(args) {
				return nil, fmt.Errorf("enum variant %s.%s expects %d argument(s), got %d", enumDef.Name, v.Name, v.FieldCount, len(args))
			}
			return runtime.EnumVariant{Enum: enumDef, Variant: v.Name, Fields: args}, nil
		}
	}
	if value, handled, err := runtime.EnumStaticMethod(enumDef, name, args); handled {
		return value, err
	}
	return nil, fmt.Errorf("enum %s has no variant %s", enumDef.Name, name)
}

//go:noinline
func (e *Evaluator) evalValueMethodCall(receiver runtime.Value, name string, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, error) {
	if name == "__invoke" {
		switch receiver.(type) {
		case runtime.Function, runtime.OverloadedFunction:
			return e.applyCallableValue(receiver, call, env, expected)
		}
	}
	args, bound, err := e.evalCatalogNamedArguments(receiver, name, call, env)
	if !bound && callHasNamedArgument(call) && (receiver.TypeName() == "func" || native.UnknownPrimitiveMethod(receiver, name)) {
		if _, err := e.evalDetailedCallArguments(call, env); err != nil {
			return nil, err
		}
		return nil, native.UnknownMethodError(receiver.TypeName(), name)
	}
	if !bound {
		args, err = e.evalCallArguments(call, env)
	}
	if err != nil {
		return nil, err
	}
	if nativeObject, ok := receiver.(runtime.NativeObject); ok {
		return e.NativeObjectMethod(nativeObject, name, args)
	}
	if gen, ok := receiver.(*runtime.Generator); ok {
		return native.GeneratorMethod(gen, name, args, e)
	}
	if arr, ok := receiver.(*runtime.NDArray); ok {
		return native.NDArrayMethod(arr, name, args)
	}
	if node, ok := receiver.(*runtime.HtmlNode); ok {
		return native.HtmlNodeMethod(node, name, args)
	}
	if dist, ok := receiver.(*runtime.Distribution); ok {
		return native.DistributionMethod(dist, name, args)
	}
	if z, ok := receiver.(*runtime.Complex); ok {
		return native.ComplexMethod(z, name, args)
	}
	if frame, ok := receiver.(*runtime.DataFrame); ok {
		return native.DataFrameMethod(frame, name, args, e.callValue)
	}
	if series, ok := receiver.(*runtime.DFSeries); ok {
		return native.DFSeriesMethod(series, name, args)
	}
	if expr, ok := receiver.(*runtime.DFExpr); ok {
		return native.DFExprMethod(expr, name, args)
	}
	if group, ok := receiver.(*runtime.DFGroupBy); ok {
		return native.DFGroupByMethod(group, name, args)
	}
	if instant, ok := receiver.(runtime.DateTimeInstant); ok {
		return native.DateTimeInstantMethod(instant, name, args)
	}
	if duration, ok := receiver.(runtime.DateTimeDuration); ok {
		return native.DateTimeDurationMethod(duration, name, args)
	}
	if zone, ok := receiver.(runtime.DateTimeZone); ok {
		return native.DateTimeZoneMethod(zone, name, args)
	}
	if urlValue, ok := receiver.(runtime.URLValue); ok {
		return native.URLMethod(urlValue, name, args)
	}
	if headers, ok := receiver.(runtime.HTTPHeaders); ok {
		return httpHeadersMethod(headers, name, args)
	}
	if cookie, ok := receiver.(runtime.HTTPCookie); ok {
		return native.HTTPCookieMethod(cookie, name, args)
	}
	if tmpl, ok := receiver.(runtime.TemplateValue); ok {
		return native.TemplateMethod(tmpl, name, args)
	}
	if engine, ok := receiver.(runtime.TemplateEngine); ok {
		return native.TemplateEngineMethod(engine, name, args)
	}
	if errValue, ok := receiver.(runtime.Error); ok {
		return native.ErrorMethod(errValue, name, args)
	}
	if trace, ok := receiver.(runtime.ErrorStackTrace); ok {
		return native.ErrorStackTraceMethod(trace, name, args)
	}
	if frame, ok := receiver.(runtime.ErrorStackFrame); ok {
		return native.ErrorStackFrameMethod(frame, name, args)
	}
	if task, ok := receiver.(*runtime.Task); ok {
		switch name {
		case "await":
			if len(args) != 0 {
				return nil, fmt.Errorf("Task.await expects no arguments")
			}
			return awaitValue(task)
		case "done":
			if len(args) != 0 {
				return nil, fmt.Errorf("Task.done expects no arguments")
			}
			return runtime.Bool{Value: task.Done()}, nil
		case "cancel":
			if len(args) != 0 {
				return nil, fmt.Errorf("Task.cancel expects no arguments")
			}
			task.Cancel()
			return runtime.Null{}, nil
		case "cancelled":
			if len(args) != 0 {
				return nil, fmt.Errorf("Task.cancelled expects no arguments")
			}
			return runtime.Bool{Value: task.Cancelled()}, nil
		default:
			return nil, fmt.Errorf("Task has no method %s", name)
		}
	}
	// Re-stamp: argument evaluation can move currentLine off this call site.
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	if variant, ok := receiver.(runtime.EnumVariant); ok {
		if methods := variant.Enum.Methods[strings.ToLower(name)]; len(methods) > 1 {
			return e.applyOverloadedEnumMethod(variant, name, methods, args, expected)
		}
	}
	e.literalArgMask = e.callLiteralMask(call)
	return e.evalMethodCall(receiver, name, args)
}

func (e *Evaluator) evalParentMethodCall(selector *ast.SelectorExpression, call *ast.CallExpression, env *runtime.Environment, expected *ast.TypeRef) (runtime.Value, bool, error) {
	object, ok := selector.Object.(*ast.Identifier)
	if !ok || object.Value != "parent" {
		return nil, false, nil
	}
	this, err := currentInstance(env)
	if err != nil {
		return nil, true, err
	}
	// Resolve parent from the lexically-enclosing class, not this.Class:
	// a multi-level override chain otherwise re-enters the same method.
	lexicalClass := this.Class
	if len(e.classStack) > 0 {
		lexicalClass = e.classStack[len(e.classStack)-1]
	}
	if lexicalClass.Parent == nil {
		return nil, true, fmt.Errorf("%s has no parent class", lexicalClass.Name)
	}
	methods := lookupMethodOverloads(lexicalClass.Parent, selector.Name.Value)
	if len(methods) == 0 {
		return nil, true, fmt.Errorf("unknown parent method %s.%s", lexicalClass.Parent.Name, selector.Name.Value)
	}
	value, err := e.applyOverloadedMethod(lexicalClass.Parent.Name+"."+selector.Name.Value, methods, lexicalClass.Parent, call, env, this, expected)
	return value, true, err
}

func (e *Evaluator) evalIndexExpression(expr *ast.IndexExpression, env *runtime.Environment) (runtime.Value, error) {
	left, err := e.evalExpression(expr.Left, env)
	if err != nil {
		return nil, err
	}
	if rng, ok := expr.Index.(*ast.RangeExpression); ok {
		return e.evalSliceExpression(left, rng, env)
	}
	index, err := e.evalExpression(expr.Index, env)
	if err != nil {
		return nil, err
	}
	switch value := left.(type) {
	case *runtime.List:
		i, err := indexInt(index)
		if err != nil {
			return nil, err
		}
		return listElement(value, i)
	case runtime.Dict:
		entry, ok := native.LookupDictEntry(value, index)
		if !ok {
			return runtime.Null{}, nil
		}
		return entry.Value, nil
	case runtime.String:
		i, err := indexInt(index)
		if err != nil {
			return nil, err
		}
		return stringElement(value, i)
	case runtime.Bytes:
		i, err := indexInt(index)
		if err != nil {
			return nil, err
		}
		return bytesElement(value, i)
	case *runtime.Instance:
		if method, ok, err := e.lookupMethodFor(value.Class, "__index", index); err != nil {
			return nil, err
		} else if ok {
			bound := method
			bound.Env = bindMethodEnv(method, value)
			return e.applyFunctionWithThis(bound, []runtime.Value{index}, value)
		}
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s is not indexable", left.TypeName())}
	default:
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s is not indexable", left.TypeName())}
	}
}

func (e *Evaluator) evalSliceExpression(left runtime.Value, rng *ast.RangeExpression, env *runtime.Environment) (runtime.Value, error) {
	switch value := left.(type) {
	case *runtime.List:
		items := value.Items()
		indices, err := e.sliceIndices(rng, len(items), env)
		if err != nil {
			return nil, err
		}
		elements := make([]runtime.Value, len(indices))
		for i, idx := range indices {
			elements[i] = items[idx]
		}
		return &runtime.List{Elements: elements}, nil
	case runtime.String:
		runes := []rune(value.Value)
		indices, err := e.sliceIndices(rng, len(runes), env)
		if err != nil {
			return nil, err
		}
		out := make([]rune, len(indices))
		for i, idx := range indices {
			out[i] = runes[idx]
		}
		return runtime.String{Value: string(out)}, nil
	case runtime.Bytes:
		indices, err := e.sliceIndices(rng, len(value.Value), env)
		if err != nil {
			return nil, err
		}
		out := make([]byte, len(indices))
		for i, idx := range indices {
			out[i] = value.Value[idx]
		}
		return runtime.Bytes{Value: out}, nil
	default:
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s is not sliceable", left.TypeName())}
	}
}

// sliceIndices computes the indices a slice expression produces, honouring
// Python-style step (including negative). When step is absent (Step == nil),
// it falls back to sliceBounds for the contiguous case.
func (e *Evaluator) sliceIndices(rng *ast.RangeExpression, length int, env *runtime.Environment) ([]int, error) {
	step := 1
	if rng.Step != nil {
		v, err := e.evalExpression(rng.Step, env)
		if err != nil {
			return nil, err
		}
		s, err := indexInt(v)
		if err != nil {
			return nil, err
		}
		step = s
	}
	if step == 0 {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "slice step cannot be zero"}
	}
	if step == 1 {
		start, end, err := e.sliceBounds(rng, length, env)
		if err != nil {
			return nil, err
		}
		out := make([]int, 0, end-start)
		for i := start; i < end; i++ {
			out = append(out, i)
		}
		return out, nil
	}
	// Python-style start/stop defaults depend on step sign.
	var start, stop int
	if step > 0 {
		start = 0
		stop = length
	} else {
		start = length - 1
		stop = -1
	}
	if rng.Start != nil {
		v, err := e.evalExpression(rng.Start, env)
		if err != nil {
			return nil, err
		}
		i, err := indexInt(v)
		if err != nil {
			return nil, err
		}
		if i < 0 {
			i += length
		}
		if step > 0 {
			if i < 0 {
				i = 0
			}
			if i > length {
				i = length
			}
		} else {
			if i < -1 {
				i = -1
			}
			if i > length-1 {
				i = length - 1
			}
		}
		start = i
	}
	if rng.End != nil {
		v, err := e.evalExpression(rng.End, env)
		if err != nil {
			return nil, err
		}
		i, err := indexInt(v)
		if err != nil {
			return nil, err
		}
		if !rng.Exclusive {
			if step > 0 {
				i++
			} else {
				i--
			}
		}
		if i < 0 {
			i += length
		}
		if step > 0 {
			if i < 0 {
				i = 0
			}
			if i > length {
				i = length
			}
		} else {
			if i < -1 {
				i = -1
			}
			if i > length-1 {
				i = length - 1
			}
		}
		stop = i
	}
	out := []int{}
	if step > 0 {
		for i := start; i < stop; i += step {
			out = append(out, i)
		}
	} else {
		for i := start; i > stop; i += step {
			out = append(out, i)
		}
	}
	return out, nil
}

func (e *Evaluator) sliceBounds(rng *ast.RangeExpression, length int, env *runtime.Environment) (int, int, error) {
	start := 0
	end := length
	if rng.Start != nil {
		value, err := e.evalExpression(rng.Start, env)
		if err != nil {
			return 0, 0, err
		}
		start, err = indexInt(value)
		if err != nil {
			return 0, 0, err
		}
	}
	if rng.End != nil {
		value, err := e.evalExpression(rng.End, env)
		if err != nil {
			return 0, 0, err
		}
		end, err = indexInt(value)
		if err != nil {
			return 0, 0, err
		}
		if !rng.Exclusive {
			end++
		}
	}
	if start < 0 {
		start = length + start
	}
	if end < 0 {
		end = length + end
	}
	if start < 0 {
		start = 0
	}
	if end < 0 {
		end = 0
	}
	if start > length {
		start = length
	}
	if end > length {
		end = length
	}
	if end < start {
		end = start
	}
	return start, end, nil
}

func (e *Evaluator) assignIndex(expr *ast.IndexExpression, evalValue func() (runtime.Value, error), env *runtime.Environment) error {
	left, err := e.evalExpression(expr.Left, env)
	if err != nil {
		return err
	}
	index, err := e.evalExpression(expr.Index, env)
	if err != nil {
		return err
	}
	newValue, err := evalValue()
	if err != nil {
		return err
	}
	switch value := left.(type) {
	case *runtime.List:
		if value.Frozen {
			return thrownError{value: runtime.Error{Class: "ImmutableError", Message: "cannot modify frozen list"}}
		}
		i, err := indexInt(index)
		if err != nil {
			return err
		}
		if i < 0 {
			i = value.Len() + i
		}
		if i < 0 || i >= value.Len() {
			return runtime.ClassifiedError{Class: "ValueError", Message: "list index out of range"}
		}
		if len(runtime.CollectionElementTypes(value)) > 0 && !collectionWriteMatches(value, 0, newValue) {
			return thrownError{value: runtime.Error{Class: "TypeError", Message: fmt.Sprintf("cannot assign %s to list<%s>", runtime.ElementValueName(newValue, runtime.CollectionElementTypes(value)[0]), runtime.ElementTagFor(newValue, runtime.CollectionElementTypes(value)[0]))}}
		}
		locked := e.lockProgramWrite()
		stored := value.SetAt(i, newValue)
		runtime.UnlockProgramWrite(locked)
		if !stored {
			return runtime.ClassifiedError{Class: "ValueError", Message: "list index out of range"}
		}
		return nil
	case runtime.Dict:
		if value.Frozen {
			return thrownError{value: runtime.Error{Class: "ImmutableError", Message: "cannot modify frozen dict"}}
		}
		if err := checkDictWriteTags(value, index, newValue); err != nil {
			return err
		}
		k, err := native.DictKeyChecked(index)
		if err != nil {
			return err
		}
		locked := e.lockProgramWrite()
		value.PutEntry(k, runtime.DictEntry{Key: index, Value: newValue})
		runtime.UnlockProgramWrite(locked)
		return nil
	case *runtime.Instance:
		if method, ok, err := e.lookupMethodFor(value.Class, "__setIndex", index, newValue); err != nil {
			return err
		} else if ok {
			bound := method
			bound.Env = bindMethodEnv(method, value)
			_, err = e.applyFunctionWithThis(bound, []runtime.Value{index, newValue}, value)
			return err
		}
		return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s does not support index assignment", left.TypeName())}
	default:
		return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s does not support index assignment", left.TypeName())}
	}
}

func (e *Evaluator) assignSelector(expr *ast.SelectorExpression, evalValue func(*ast.TypeRef) (runtime.Value, error), intLiteral bool, env *runtime.Environment) (runtime.Value, error) {
	object, err := e.evalExpression(expr.Object, env)
	if err != nil {
		return nil, err
	}
	newValue, err := evalValue(numericFieldTarget(object, expr.Name.Value))
	if err != nil {
		return nil, err
	}
	instance, ok := object.(*runtime.Instance)
	if ok {
		if instance.Frozen {
			return nil, thrownError{value: runtime.Error{Class: "ImmutableError", Message: "cannot modify frozen instance of " + instance.Class.Name}}
		}
		if instance.LockedFields[expr.Name.Value] {
			return nil, thrownError{value: runtime.Error{Class: "ImmutableError", Message: "cannot modify immutable field " + expr.Name.Value + " of " + instance.Class.Name}}
		}
		transformed, err := e.applyFieldDecorators(instance.Class, expr.Name.Value, newValue, env)
		if err != nil {
			return nil, err
		}
		newValue = transformed
		if instance.HasField(expr.Name.Value) {
			if intLiteral {
				newValue = literalFieldValue(instance, expr.Name.Value, newValue)
			}
			newValue = widenFieldValue(instance, expr.Name.Value, newValue)
			if err := checkFieldWrite(instance, expr.Name.Value, newValue); err != nil {
				return nil, err
			}
			locked := e.lockProgramWrite()
			instance.SetField(expr.Name.Value, newValue)
			runtime.UnlockProgramWrite(locked)
			return newValue, nil
		}
		if method, ok, err := e.lookupMethodFor(instance.Class, "__set", runtime.String{Value: expr.Name.Value}, newValue); err != nil {
			return nil, err
		} else if ok {
			_, err := e.applyFunctionWithThis(method, []runtime.Value{runtime.String{Value: expr.Name.Value}, newValue}, instance)
			return newValue, err
		}
		if err := staticViaInstanceError(instance.Class, expr.Name.Value, true); err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("%s has no field %s", instance.Class.Name, expr.Name.Value)
	}
	class, ok := object.(*runtime.Class)
	if ok {
		// Direct assignment to a static let / const member (immutable
		// const is enforced at the declaration site by the analyzer;
		// the runtime treats all StaticValues as writable so user
		// code that genuinely intends mutation through `static let`
		// works).
		for cur := class; cur != nil; cur = cur.Parent {
			if cur.HasStaticValue(expr.Name.Value) {
				transformed, err := e.applyStaticFieldDecorators(cur, expr.Name.Value, newValue)
				if err != nil {
					return nil, err
				}
				newValue = transformed
				if intLiteral {
					newValue = literalStaticValue(cur, expr.Name.Value, newValue)
				}
				newValue = widenStaticValue(cur, expr.Name.Value, newValue)
				if err := checkStaticWrite(cur, expr.Name.Value, newValue); err != nil {
					return nil, err
				}
				cur.SetStaticValue(expr.Name.Value, newValue)
				return newValue, nil
			}
		}
		if method, ok := lookupStaticMethod(class, "__setStatic"); ok {
			_, err := e.applyFunction(method, []runtime.Value{runtime.String{Value: expr.Name.Value}, newValue})
			return newValue, err
		}
		return nil, fmt.Errorf("unknown static member %s.%s", class.Name, expr.Name.Value)
	}
	if _, isType := object.(runtime.Type); isType {
		return nil, native.UnknownMethodError("Type", expr.Name.Value)
	}
	return nil, fmt.Errorf("%s does not support field assignment", object.TypeName())
}

// evalRangeBuiltin implements the top-level `range(start, end[, step])`
// shorthand, producing a list<int> inclusive of both endpoints. Negative
// steps are allowed when start > end. Step zero is rejected.
func (e *Evaluator) evalAssertCall(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	if e.AssertionsDisabled {
		return runtime.Null{}, nil
	}
	if len(call.Arguments) < 1 || len(call.Arguments) > 2 {
		return nil, fmt.Errorf("assert expects (condition) or (condition, message)")
	}
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			return nil, fmt.Errorf("assert does not accept named arguments")
		}
	}
	condValue, err := e.evalExpression(call.Arguments[0].Value, env)
	if err != nil {
		return nil, err
	}
	condBool, ok := condValue.(runtime.Bool)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: "assert condition must be bool, got " + condValue.TypeName()}
	}
	if condBool.Value {
		return runtime.Null{}, nil
	}
	message := "assertion failed: " + call.Arguments[0].Value.String()
	if len(call.Arguments) == 2 {
		msgValue, err := e.evalExpression(call.Arguments[1].Value, env)
		if err != nil {
			return nil, err
		}
		msgStr, ok := msgValue.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("AssertionError message must be string")
		}
		message = msgStr.Value
	}
	return nil, thrownError{value: e.withTrace(runtime.Error{Class: "AssertionError", Message: message, Parents: e.errorParentChain("AssertionError")})}
}

func (e *Evaluator) evalRangeBuiltin(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	return e.evalRangeLike(call, env, false)
}

// evalZRangeBuiltin is range with an exclusive end.
func (e *Evaluator) evalZRangeBuiltin(call *ast.CallExpression, env *runtime.Environment) (runtime.Value, error) {
	return e.evalRangeLike(call, env, true)
}

func (e *Evaluator) evalRangeLike(call *ast.CallExpression, env *runtime.Environment, exclusive bool) (runtime.Value, error) {
	args, err := e.evalCallArguments(call, env)
	if err != nil {
		return nil, err
	}
	name := "range"
	if exclusive {
		name = "zrange"
	}
	if len(args) < 1 || len(args) > 3 {
		return nil, fmt.Errorf("%s expects (n), (start, end), or (start, end, step)", name)
	}
	startBig := big.NewInt(0)
	endIdx := 0
	if len(args) >= 2 {
		s, ok := native.IntValueToBigInt(args[0])
		if !ok {
			return nil, fmt.Errorf("%s start must be int", name)
		}
		startBig = s
		endIdx = 1
	}
	endBig, ok := native.IntValueToBigInt(args[endIdx])
	if !ok {
		return nil, fmt.Errorf("%s end must be int", name)
	}
	step := big.NewInt(1)
	if len(args) == 3 {
		stepBig, ok := native.IntValueToBigInt(args[2])
		if !ok {
			return nil, fmt.Errorf("%s step must be int", name)
		}
		step = stepBig
	} else if startBig.Cmp(endBig) > 0 {
		step = big.NewInt(-1)
	}
	if step.Sign() == 0 {
		return nil, fmt.Errorf("%s step cannot be zero", name)
	}
	if err := native.CheckRangeList(name, startBig, endBig, step, exclusive); err != nil {
		return nil, err
	}
	rng := runtime.Range{Start: new(big.Int).Set(startBig), End: new(big.Int).Set(endBig), Exclusive: exclusive, Step: new(big.Int).Set(step)}
	return rangeToList(rng), nil
}

// tagCollectionWithTypeRef returns a copy of the given collection
// value with its ElementTypes field populated from the declared
// TypeRef. Non-collection values are returned unchanged. The tag
// covers list<T>, T[], set<T>, dict<K,V>. Untagged collections that
// flow through this path gain a fresh tag; already-tagged ones are
// rebound to the new annotation.
// checkTypedVariable validates a value bound to a typed variable, tagging declared collections.
func (e *Evaluator) checkTypedVariable(expected *ast.TypeRef, value runtime.Value, env *runtime.Environment) (runtime.Value, error) {
	if expected == nil {
		return value, nil
	}
	value = widenIntFor(expected, value)
	typeParams := e.declarationTypeParams()
	if bound := e.boundDeclaredCollection(expected, env, typeParams); bound != nil {
		return e.checkBoundTypedVariable(expected, bound, value)
	}
	if bound := e.boundDeclaredScalar(expected, env, typeParams); bound != nil {
		return e.checkBoundScalarVariable(expected, bound, value)
	}
	if !isCollectionTypeRef(expected) && expected.Operator == "" {
		if expected.Operator == "" && expected.Name == "any" {
			return value, nil
		}
		if runtime.TypeRefUsesTypeParameter(expected, typeParams) || matchValueToTypeRef(typeParams, value, expected) {
			return value, nil
		}
		declared, got := qualifyMismatch(expected, expected.String(), value, descriptiveTypeName(value))
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("type error: cannot assign %s to %s", got[0], declared)}
	}
	if !runtime.TypeRefUsesTypeParameter(expected, typeParams) {
		if matched, handled := runtime.CheckCollectionType(value, expected, func(value runtime.Value, ref *ast.TypeRef) bool {
			return matchValueToTypeRef(typeParams, value, ref)
		}); handled && matched {
			return value, nil
		}
	}
	if !matchValueToTypeRef(typeParams, value, expected) {
		suffix := collectionMismatchSuffix(value, expected)
		gotName := descriptiveTypeName(value)
		if suffix != "" {
			gotName = value.TypeName()
		}
		declared, got := qualifyMismatch(expected, expected.String(), value, gotName, suffix)
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("type error: cannot assign %s to %s%s", got[0], declared, got[1])}
	}
	if runtime.TypeRefUsesTypeParameter(expected, typeParams) {
		return value, nil
	}
	return tagCollectionWithTypeRef(value, expected), nil
}

// boundDeclaredCollection spells a declared collection type mentioning type parameters with the bindings in scope.
func (e *Evaluator) boundDeclaredCollection(expected *ast.TypeRef, env *runtime.Environment, typeParams map[string]bool) *ast.TypeRef {
	if env == nil || !isCollectionTypeRef(expected) || !runtime.TypeRefUsesTypeParameter(expected, typeParams) {
		return nil
	}
	bound := e.resolveTypeRef(substituteEnvBindings(expected, env), env)
	if runtime.TypeRefUsesTypeParameter(bound, typeParams) || !isCollectionTypeRef(bound) {
		return nil
	}
	return bound
}

// checkBoundTypedVariable checks and tags a collection against its declared type with the type parameters bound.
func (e *Evaluator) checkBoundTypedVariable(expected, bound *ast.TypeRef, value runtime.Value) (runtime.Value, error) {
	matched, handled := runtime.CheckCollectionType(value, bound, func(value runtime.Value, ref *ast.TypeRef) bool {
		return matchValueToTypeRef(nil, value, ref)
	})
	if !handled || matched {
		return value, nil
	}
	suffix := collectionMismatchSuffix(value, bound)
	gotName := descriptiveTypeName(value)
	if suffix != "" {
		gotName = value.TypeName()
	}
	declared, got := qualifyMismatch(bound, runtime.BoundTypeDisplay(expected.String(), typealias.Qualified(bound).String()), value, gotName, suffix)
	return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("type error: cannot assign %s to %s%s", got[0], declared, got[1])}
}

// parameterDeclaredType is nil for variadic parameters, whose binding holds the packed list.
func parameterDeclaredType(param ast.Parameter) *ast.TypeRef {
	if param.Variadic {
		return nil
	}
	return param.Type
}

func isCollectionTypeRef(ref *ast.TypeRef) bool {
	if ref.Operator != "" {
		return false
	}
	if ref.ListAlias {
		return true
	}
	if len(ref.Arguments) == 0 {
		return false
	}
	switch strings.ToLower(simpleTypeName(ref.Name)) {
	case "list", "set", "dict":
		return true
	}
	return false
}

// declarationTypeParams leaves type parameters unchecked, matching the VM; generic declarations are validated statically.
func (e *Evaluator) declarationTypeParams() map[string]bool {
	fn := e.currentFunction()
	if fn == nil {
		return nil
	}
	return functionTypeParameterSetOrNil(*fn)
}

func tagCollectionWithTypeRef(value runtime.Value, typ *ast.TypeRef) runtime.Value {
	if typ == nil || runtime.HasCollectionType(value) {
		return value
	}
	runtime.CheckCollectionType(value, typ, func(value runtime.Value, ref *ast.TypeRef) bool {
		return matchValueToTypeRef(nil, value, ref)
	})
	return value
}

func rangeToList(rng runtime.Range) *runtime.List {
	var elements []runtime.Value
	current := new(big.Int).Set(rng.Start)
	step := rng.Step
	for {
		cmp := current.Cmp(rng.End)
		if step.Sign() > 0 {
			if rng.Exclusive && cmp >= 0 {
				break
			}
			if !rng.Exclusive && cmp > 0 {
				break
			}
		} else {
			if rng.Exclusive && cmp <= 0 {
				break
			}
			if !rng.Exclusive && cmp < 0 {
				break
			}
		}
		elements = append(elements, runtime.Int{Value: new(big.Int).Set(current)})
		current.Add(current, step)
	}
	return &runtime.List{Elements: elements}
}

func (e *Evaluator) evalRangeExpression(expr *ast.RangeExpression, env *runtime.Environment) (runtime.Value, error) {
	start := big.NewInt(0)
	var startStr *runtime.String
	if expr.Start != nil {
		value, err := e.evalExpression(expr.Start, env)
		if err != nil {
			return nil, err
		}
		if s, ok := value.(runtime.String); ok && len([]rune(s.Value)) == 1 {
			startStr = &s
		} else {
			startBig, ok := native.IntValueToBigInt(value)
			if !ok {
				return nil, fmt.Errorf("range start must be int")
			}
			start = startBig
		}
	}
	if expr.End == nil {
		return nil, fmt.Errorf("open-ended ranges are not evaluated outside slices yet")
	}
	endValue, err := e.evalExpression(expr.End, env)
	if err != nil {
		return nil, err
	}
	if startStr != nil {
		if expr.Step != nil {
			if _, err := e.evalExpression(expr.Step, env); err != nil {
				return nil, err
			}
		}
		// Char range: 'a'..'z' produces an eager list<string> of single
		// character entries covering the inclusive codepoint span. The
		// `..<` exclusive form omits the last element. Step is fixed at +1.
		endStr, ok := endValue.(runtime.String)
		if !ok || len([]rune(endStr.Value)) != 1 {
			return nil, fmt.Errorf("char range end must be a single-character string")
		}
		startRune := []rune(startStr.Value)[0]
		endRune := []rune(endStr.Value)[0]
		var elements []runtime.Value
		if startRune <= endRune {
			for r := startRune; r <= endRune; r++ {
				if expr.Exclusive && r == endRune {
					break
				}
				elements = append(elements, runtime.String{Value: string(r)})
			}
		} else {
			for r := startRune; r >= endRune; r-- {
				if expr.Exclusive && r == endRune {
					break
				}
				elements = append(elements, runtime.String{Value: string(r)})
			}
		}
		return &runtime.List{Elements: elements}, nil
	}
	endBig, ok := native.IntValueToBigInt(endValue)
	if !ok {
		return nil, fmt.Errorf("range end must be int")
	}
	step := big.NewInt(1)
	if expr.Step != nil {
		stepValue, err := e.evalExpression(expr.Step, env)
		if err != nil {
			return nil, err
		}
		stepBig, ok := native.IntValueToBigInt(stepValue)
		if !ok {
			return nil, fmt.Errorf("range step must be int")
		}
		step = stepBig
	}
	if step.Sign() == 0 {
		return nil, fmt.Errorf("range step cannot be zero")
	}
	return runtime.Range{Start: new(big.Int).Set(start), End: new(big.Int).Set(endBig), Exclusive: expr.Exclusive, Step: new(big.Int).Set(step)}, nil
}

func (e *Evaluator) evalCallArguments(call *ast.CallExpression, env *runtime.Environment) ([]runtime.Value, error) {
	args := make([]runtime.Value, 0, len(call.Arguments))
	var taken []bool
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			return nil, errors.New(runtime.NamedArgsUnsupported)
		}
		value, err := e.evalCallArg(call, i, env, nil, &taken)
		if err != nil {
			return nil, err
		}
		if arg.Spread {
			list, ok := value.(*runtime.List)
			if !ok {
				return nil, fmt.Errorf("spread argument must be a list")
			}
			args = append(args, list.Items()...)
			continue
		}
		args = append(args, value)
	}
	e.branchLiterals = branchLiteralArgs{call: call, taken: taken}
	return args, nil
}

func nativeOnlyOverloads(overloads []runtime.Function) bool {
	for _, fn := range overloads {
		if fn.Native == nil {
			return false
		}
	}
	return len(overloads) > 0
}

func hasNamedCallArg(args []evaluatedCallArg) bool {
	for _, arg := range args {
		if arg.name != "" && !arg.fromSpread {
			return true
		}
	}
	return false
}

type evaluatedCallArg struct {
	name  string
	value runtime.Value
	// fromSpread: binder silently drops unknown names; explicit named args don't.
	fromSpread bool
}

func (e *Evaluator) evalDetailedCallArguments(call *ast.CallExpression, env *runtime.Environment) ([]evaluatedCallArg, error) {
	args := make([]evaluatedCallArg, 0, len(call.Arguments))
	for _, arg := range call.Arguments {
		value, err := e.evalExpression(arg.Value, env)
		if err != nil {
			return nil, err
		}
		if arg.Spread {
			switch value := value.(type) {
			case *runtime.List:
				for _, elem := range value.Items() {
					args = append(args, evaluatedCallArg{name: "", value: elem})
				}
			case runtime.Dict:
				expanded, err := dictSpreadCallArguments(value)
				if err != nil {
					return nil, err
				}
				args = append(args, expanded...)
			default:
				return nil, fmt.Errorf("spread argument must be a list or dict")
			}
			continue
		}
		name := ""
		if arg.Name != nil {
			name = arg.Name.Value
		}
		args = append(args, evaluatedCallArg{name: name, value: value})
	}
	return args, nil
}

func dictSpreadCallArguments(dict runtime.Dict) ([]evaluatedCallArg, error) {
	type namedArg struct {
		name  string
		value runtime.Value
	}
	named := make([]namedArg, 0, dict.Len())
	for _, entry := range dict.ForEachEntry {
		key, ok := entry.Key.(runtime.String)
		if !ok {
			return nil, fmt.Errorf("spread dict argument keys must be strings")
		}
		named = append(named, namedArg{name: key.Value, value: entry.Value})
	}
	sort.Slice(named, func(i, j int) bool { return named[i].name < named[j].name })
	args := make([]evaluatedCallArg, 0, len(named))
	for _, arg := range named {
		args = append(args, evaluatedCallArg{name: arg.name, value: arg.value, fromSpread: true})
	}
	return args, nil
}

func (e *Evaluator) applyOverloadedFunction(label string, overloads []runtime.Function, call *ast.CallExpression, env *runtime.Environment, this *runtime.Instance, expected *ast.TypeRef) (runtime.Value, error) {
	chosen, args, err := e.selectOverloadCall(label, overloads, nil, call, env, this, expected, false)
	if err != nil {
		return nil, err
	}
	return e.applyFunctionWithThis(chosen, args, this)
}

// applyOverloadedMethod is applyOverloadedFunction for methods, whose expected type only settles a tie the arguments leave; owner is the class of a static or parent call.
func (e *Evaluator) applyOverloadedMethod(label string, overloads []runtime.Function, owner *runtime.Class, call *ast.CallExpression, env *runtime.Environment, this *runtime.Instance, expected *ast.TypeRef) (runtime.Value, error) {
	chosen, args, err := e.selectOverloadCall(label, overloads, owner, call, env, this, expected, true)
	if err != nil {
		return nil, err
	}
	return e.applyFunctionWithThis(chosen, args, this)
}

//go:noinline
func (e *Evaluator) selectOverloadCall(label string, overloads []runtime.Function, owner *runtime.Class, call *ast.CallExpression, env *runtime.Environment, this *runtime.Instance, expected *ast.TypeRef, method bool) (runtime.Function, []runtime.Value, error) {
	filter := expected
	if method {
		filter = nil
	}
	// Build per-argument expected-type hints from overloads that match the outer
	// expected return type. If all candidate overloads agree on a parameter type
	// for a given position, propagate it when evaluating that argument so that
	// nested overloaded calls (e.g. use(make())) can resolve unambiguously.
	hints := e.overloadParamTypeHints(overloads, call.Arguments, filter, this)
	provided, err := e.evalDetailedCallArgumentsWithHints(call, env, hints)
	if err != nil {
		return runtime.Function{}, nil, err
	}
	if owner != nil && owner.DefinitionModule == e.currentModule && expected != nil && len(overloads) > 1 {
		provided = e.widenLiteralsForReturn(owner, overloads, call, provided, expected)
	}
	var namedLiterals []bool
	if method && len(overloads) > 1 && hasNamedCallArg(provided) {
		namedLiterals = e.writtenLiterals(call)
	}
	literalMask := e.callLiteralMask(call)
	// Re-stamp: argument evaluation can move currentLine off this call site, and selection errors are attributed to it.
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	var matches []runtime.Function
	var matchedArgs [][]runtime.Value
	var matchedDropped []int
	for _, pass := range runtime.OverloadPasses {
		for _, fn := range overloads {
			args, dropped, ok := bindEvaluatedFunctionCallArgumentsDetail(fn, provided)
			if !ok || !functionArgumentsFit(fn, args, pass.Widen) || e.returnFit(fn, filter) != pass.Fit {
				continue
			}
			matches = append(matches, fn)
			matchedArgs = append(matchedArgs, args)
			matchedDropped = append(matchedDropped, dropped)
		}
		if len(matches) > 0 {
			break
		}
	}
	// Explicit type args break ties only; single-candidate mismatches stay
	// with construct-site validation for the precise per-parameter error.
	if len(matches) > 1 && (len(call.TypeArguments) > 0 || slices.ContainsFunc(matches, func(fn runtime.Function) bool { return len(fn.TypeBindings) > 0 })) {
		kept := matches[:0]
		keptArgs := matchedArgs[:0]
		keptDropped := matchedDropped[:0]
		for i, fn := range matches {
			if functionArgumentsMatchWithCallTypeArgs(fn, matchedArgs[i], call.TypeArguments) {
				kept = append(kept, fn)
				keptArgs = append(keptArgs, matchedArgs[i])
				keptDropped = append(keptDropped, matchedDropped[i])
			}
		}
		if len(kept) > 0 {
			matches = kept
			matchedArgs = keptArgs
			matchedDropped = keptDropped
		}
	}
	typeLiterals := func() {
		if literalMask == nil {
			return
		}
		positional := make([]runtime.Value, len(provided))
		for i, arg := range provided {
			positional[i] = arg.value
		}
		if typed, converted, ok := e.overloadWithTypedLiterals(overloads, positional, literalMask, this, expected); ok {
			matches, matchedArgs, matchedDropped = []runtime.Function{typed}, [][]runtime.Value{converted}, []int{0}
		}
	}
	if len(matches) == 0 {
		typeLiterals()
	}
	if len(matches) == 0 {
		if len(overloads) == 1 {
			if args, _, ok := bindEvaluatedFunctionCallArgumentsDetail(overloads[0], provided); ok {
				if err := functionArgumentsMatchError(overloads[0], args, this); err != nil {
					return runtime.Function{}, nil, err
				}
			}
		}
		if nativeOnlyOverloads(overloads) && hasNamedCallArg(provided) {
			return runtime.Function{}, nil, errors.New(runtime.NamedArgsUnsupported)
		}
		return runtime.Function{}, nil, fmt.Errorf("no matching overload for %s", label)
	}
	if len(matches) > 1 {
		minDropped := matchedDropped[0]
		for _, d := range matchedDropped[1:] {
			if d < minDropped {
				minDropped = d
			}
		}
		kept := matches[:0]
		keptArgs := matchedArgs[:0]
		for i, fn := range matches {
			if matchedDropped[i] == minDropped {
				kept = append(kept, fn)
				keptArgs = append(keptArgs, matchedArgs[i])
			}
		}
		matches = kept
		matchedArgs = keptArgs
	}
	if pick := e.preferredOverload(matches, expected); pick >= 0 {
		matches, matchedArgs = matches[pick:pick+1], matchedArgs[pick:pick+1]
	} else if method && len(matches) > 1 {
		typeLiterals()
		if namedLiterals != nil {
			if typed, args, ok := e.overloadWithNamedLiterals(overloads, provided, namedLiterals, this, expected); ok {
				matches, matchedArgs = []runtime.Function{typed}, [][]runtime.Value{args}
			}
		}
	}
	if len(matches) > 1 {
		return runtime.Function{}, nil, fmt.Errorf("ambiguous overload for %s", label)
	}
	if this != nil && this.Class != nil {
		owner := matches[0].OwnerClass
		if owner == nil || owner == this.Class {
			if strings.EqualFold(label, this.Class.Name) {
				if err := e.applyAutoParentConstructor(this, matches[0]); err != nil {
					return runtime.Function{}, nil, err
				}
			}
		} else if strings.EqualFold(label, owner.Name) && strings.EqualFold(matches[0].Name, owner.Name) {
			// parent(...) into an ancestor constructor still runs that constructor's automatic parent.
			if err := e.applyAncestorAutoParent(this, owner, matches[0]); err != nil {
				return runtime.Function{}, nil, err
			}
		}
	}
	chosen := matches[0]
	if this != nil {
		if mask := literalMask; mask != nil {
			typeLiteralArgs(chosen, matchedArgs[0], mask, this)
		}
	}
	if len(call.TypeArguments) > 0 && len(chosen.TypeParameters) > 0 {
		merged := map[string]string{}
		for k, v := range chosen.TypeBindings {
			merged[k] = v
		}
		for i, t := range call.TypeArguments {
			if i >= len(chosen.TypeParameters) {
				break
			}
			if t == nil {
				continue
			}
			merged[chosen.TypeParameters[i]] = typeArgBinding(t)
		}
		chosen.TypeBindings = merged
	}
	// Re-stamp: argument evaluation above can move currentLine off this call site.
	if call.Token.Line > 0 {
		e.currentLine = call.Token.Line
	}
	return chosen, matchedArgs[0], nil
}

// overloadParamTypeHints returns a per-position expected TypeRef when every
// overload that could match the outer expected return type agrees on the
// parameter type at that position.  A nil entry means no consensus.
func (e *Evaluator) overloadParamTypeHints(overloads []runtime.Function, args []ast.CallArgument, expected *ast.TypeRef, receivers ...*runtime.Instance) []*ast.TypeRef {
	if len(args) == 0 {
		return nil
	}
	best := runtime.ReturnOpaque
	for _, fn := range overloads {
		best = max(best, e.returnFit(fn, expected))
	}
	var hints []*ast.TypeRef
	var also [][]*ast.TypeRef
	first := true
	for _, fn := range overloads {
		fit := e.returnFit(fn, expected)
		if fit == runtime.ReturnMisfit {
			continue
		}
		own := namedCallParamHints(fn.Parameters, args)
		if len(receivers) > 0 && receivers[0] != nil {
			bindings := receivers[0].TypeBindings
			if fn.DefaultOwnerName != "" {
				bindings = receiverTypeBindings(fn, receivers[0])
			} else if fn.OwnerClass != nil {
				bindings = runtime.DeclaringClassBindings(receivers[0], fn.OwnerClass)
			}
			for i, hint := range own {
				own[i], _ = runtime.SubstituteTypeBindings(hint, withoutShadowedTypeParams(bindings, fn.TypeParameters), parseBoundTypeRefOrNil)
			}
		}
		dropOpenHintsAfterSpread(fn, args, own)
		if fit != best {
			also = append(also, own)
			continue
		}
		if first {
			hints, first = own, false
			continue
		}
		for i, hint := range hints {
			if hint != nil && (own[i] == nil || own[i].String() != hint.String()) {
				hints[i] = nil
			}
		}
	}
	// A hint must not turn an int literal away from an overload that takes the int as it is.
	for _, own := range also {
		for i, hint := range hints {
			if hint != nil && runtime.IntWidensTo(hint) != "" && (own[i] == nil || runtime.IntWidensTo(own[i]) == "") {
				hints[i] = nil
			}
		}
	}
	return hints
}

func (e *Evaluator) evalDetailedCallArgumentsWithHints(call *ast.CallExpression, env *runtime.Environment, hints []*ast.TypeRef) ([]evaluatedCallArg, error) {
	args := make([]evaluatedCallArg, 0, len(call.Arguments))
	var taken []bool
	for i, arg := range call.Arguments {
		var hint *ast.TypeRef
		if hints != nil && i < len(hints) {
			hint = hints[i]
		}
		value, err := e.evalCallArg(call, i, env, hint, &taken)
		if err != nil {
			return nil, err
		}
		if arg.Spread {
			switch value := value.(type) {
			case *runtime.List:
				for _, elem := range value.Items() {
					args = append(args, evaluatedCallArg{name: "", value: elem})
				}
			case runtime.Dict:
				expanded, err := dictSpreadCallArguments(value)
				if err != nil {
					return nil, err
				}
				args = append(args, expanded...)
			default:
				return nil, fmt.Errorf("spread argument must be a list or dict")
			}
			continue
		}
		name := ""
		if arg.Name != nil {
			name = arg.Name.Value
		}
		args = append(args, evaluatedCallArg{name: name, value: value})
	}
	e.branchLiterals = branchLiteralArgs{call: call, taken: taken}
	return args, nil
}

func selectOverload(label string, overloads []runtime.Function, args []runtime.Value) (runtime.Function, error) {
	return selectOverloadBy(label, overloads, args, mostDerivedOverload)
}

func selectOverloadBy(label string, overloads []runtime.Function, args []runtime.Value, settle func([]runtime.Function) int) (runtime.Function, error) {
	var matches []runtime.Function
	// An overload taking the int as-is wins; widening to decimal or float is the fallback.
	for _, widen := range []bool{false, true} {
		for _, fn := range overloads {
			if !functionAcceptsPositionalArgs(fn, len(args)) {
				continue
			}
			bound := make([]runtime.Value, max(len(fn.CallParameters()), len(args)))
			copy(bound, args)
			if !functionArgumentsFit(fn, bound, widen) {
				continue
			}
			matches = append(matches, fn)
		}
		if len(matches) > 0 {
			break
		}
	}
	if len(matches) == 0 {
		return runtime.Function{}, fmt.Errorf("no matching overload for %s", label)
	}
	if len(matches) > 1 {
		if kept := slices.DeleteFunc(slices.Clone(matches), func(fn runtime.Function) bool {
			return !functionArgumentsMatchWithCallTypeArgs(fn, args, nil)
		}); len(kept) > 0 {
			matches = kept
		}
	}
	if pick := settle(matches); pick >= 0 {
		return matches[pick], nil
	}
	if len(matches) > 1 {
		return runtime.Function{}, fmt.Errorf("ambiguous overload for %s", label)
	}
	return matches[0], nil
}

func functionAcceptsPositionalArgs(fn runtime.Function, count int) bool {
	params := fn.CallParameters()
	if fn.Native != nil && fn.BridgeInvoke == nil && len(params) == 0 {
		return true
	}
	fixed := len(params)
	variadic := fixed > 0 && params[fixed-1].Variadic
	if variadic {
		fixed--
	}
	if count > len(params) && !variadic {
		return false
	}
	for i := count; i < fixed; i++ {
		if params[i].Default == nil {
			return false
		}
	}
	return true
}

func bindEvaluatedFunctionCallArguments(fn runtime.Function, provided []evaluatedCallArg) ([]runtime.Value, bool) {
	args, _, err := bindEvaluatedFunctionCallArgumentsErr(fn, provided)
	return args, err == nil
}

// bindEvaluatedFunctionCallArgumentsDetail also reports how many fromSpread
// args were silently dropped. Overload resolution prefers the overload
// that drops fewest so spread + overload disambiguates predictably.
func bindEvaluatedFunctionCallArgumentsDetail(fn runtime.Function, provided []evaluatedCallArg) ([]runtime.Value, int, bool) {
	args, dropped, err := bindEvaluatedFunctionCallArgumentsErr(fn, provided)
	return args, dropped, err == nil
}

// bindEvaluatedFunctionCallArgumentsErr orders a call's evaluated
// arguments through the shared binder, so the evaluator binds (and
// reports errors) identically to the compiler and the VM: named
// matching is case-insensitive and positional arguments may follow
// named ones, filling the next unassigned slot.
func bindEvaluatedFunctionCallArgumentsErr(fn runtime.Function, provided []evaluatedCallArg) ([]runtime.Value, int, error) {
	if fn.NativeKey != "" {
		values := make([]runtime.Value, len(provided))
		names := make([]string, len(provided))
		for i, arg := range provided {
			if arg.fromSpread && arg.name != "" {
				return nil, 0, fmt.Errorf("spread argument must be a list")
			}
			values[i], names[i] = arg.value, arg.name
		}
		args, err := native.BindNativeValueArgs(fn.NativeKey, values, names)
		return args, 0, err
	}
	if fn.PrimitiveMethod != "" {
		values := make([]runtime.Value, len(provided))
		names := make([]string, len(provided))
		for i, arg := range provided {
			if arg.fromSpread && arg.name != "" {
				return nil, 0, fmt.Errorf("spread argument must be a list")
			}
			values[i], names[i] = arg.value, arg.name
		}
		if !native.HasNames(names) {
			return values, 0, nil
		}
		sources, found, err := native.BindReceiverCall(fn.PrimitiveReceiver, fn.PrimitiveMethod, native.ArgNames(names, len(values)))
		if !found {
			return nil, 0, errors.New(runtime.NamedArgsUnsupported)
		}
		if err != nil {
			return nil, 0, err
		}
		return native.ApplyArgSources(sources, values), 0, nil
	}
	if fn.ReceiverFirst && len(provided) > 0 && provided[0].name == "" && !provided[0].fromSpread {
		rest := fn
		rest.ReceiverFirst = false
		args, dropped, err := bindEvaluatedFunctionCallArgumentsErr(rest, provided[1:])
		if err != nil {
			return nil, 0, err
		}
		return append([]runtime.Value{provided[0].value}, args...), dropped, nil
	}
	if fn.Native != nil && len(fn.Parameters) == 0 {
		args := make([]runtime.Value, 0, len(provided))
		for _, arg := range provided {
			if arg.name != "" {
				return nil, 0, fmt.Errorf("%s has no parameter %s", binding.DisplayName(fn.Name), arg.name)
			}
			args = append(args, arg.value)
		}
		return args, 0, nil
	}
	// Decorators are transparent to callers: named args bind to the original signature, invoked positionally on the wrapper.
	params := fn.CallParameters()
	paramNames := make([]string, len(params))
	hasDefault := make([]bool, len(params))
	known := map[string]bool{}
	for i, p := range params {
		if p.Name != nil {
			paramNames[i] = p.Name.Value
			known[strings.ToLower(p.Name.Value)] = true
		}
		hasDefault[i] = p.Default != nil
	}
	variadic := len(params) > 0 && params[len(params)-1].Variadic
	if variadic {
		// The variadic slot needs no caller-supplied value.
		hasDefault[len(hasDefault)-1] = true
	}
	dropped := 0
	filtered := make([]evaluatedCallArg, 0, len(provided))
	for _, arg := range provided {
		if arg.fromSpread && arg.name != "" && !known[strings.ToLower(arg.name)] {
			dropped++
			continue
		}
		filtered = append(filtered, arg)
	}
	provided = filtered
	sig := binding.Signature{
		FuncName:   fn.Name,
		Owner:      functionOwnerName(fn),
		ParamNames: paramNames,
		HasDefault: hasDefault,
		Variadic:   variadic,
	}
	bargs := make([]binding.Arg, len(provided))
	for i, arg := range provided {
		bargs[i].Name = arg.name
	}
	result, err := binding.Order(sig, bargs)
	if err != nil {
		return nil, 0, err
	}
	argsLen := len(params) + len(result.TailArgs)
	args := make([]runtime.Value, argsLen)
	for i, slot := range result.Slots {
		if slot != binding.DefaultSlot {
			args[i] = provided[slot].value
		}
	}
	for i, argIndex := range result.TailArgs {
		args[len(params)+i] = provided[argIndex].value
	}
	return args, dropped, nil
}

func functionArgumentsMatch(fn runtime.Function, args []runtime.Value) bool {
	return functionArgumentsFit(fn, args, true)
}

func functionArgumentsFit(fn runtime.Function, args []runtime.Value, widen bool) bool {
	fn.Parameters = fn.CallParameters()
	if fn.Native != nil && len(fn.Parameters) == 0 {
		return true
	}
	typeParams := functionTypeParameterSetOrNil(fn)
	isVariadic := len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic
	for i, arg := range args {
		if arg == nil {
			continue
		}
		paramIdx := i
		if isVariadic && i >= len(fn.Parameters) {
			paramIdx = len(fn.Parameters) - 1
		} else if i >= len(fn.Parameters) {
			return false
		}
		if !matchValueToTypeRef(typeParams, arg, runtime.CompleteSignatureNominals(fn.Parameters[paramIdx].Type, fn.Env)) && !(widen && intWidensFor(fn.Parameters[paramIdx].Type, arg)) {
			return false
		}
	}
	return true
}

// functionArgumentsMatchWithCallTypeArgs is functionArgumentsMatch with the
// call site's explicit type args substituted into bound params.
func functionArgumentsMatchWithCallTypeArgs(fn runtime.Function, args []runtime.Value, typeArgs []*ast.TypeRef) bool {
	fn.Parameters = fn.CallParameters()
	if (len(typeArgs) == 0 || len(fn.TypeParameters) == 0) && len(fn.TypeBindings) == 0 {
		return functionArgumentsMatch(fn, args)
	}
	inherited := map[string]string{}
	for k, v := range fn.TypeBindings {
		inherited[k] = v
	}
	for i, t := range typeArgs {
		if i >= len(fn.TypeParameters) {
			break
		}
		if t == nil {
			continue
		}
		inherited[fn.TypeParameters[i]] = typeArgBinding(t)
	}
	typeParams := functionTypeParameterSetOrNil(fn)
	isVariadic := len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic
	for i, arg := range args {
		if arg == nil {
			continue
		}
		paramIdx := i
		if isVariadic && i >= len(fn.Parameters) {
			paramIdx = len(fn.Parameters) - 1
		} else if i >= len(fn.Parameters) {
			return false
		}
		if !matchValueToTypeRefWith(typeParams, inherited, arg, fn.Parameters[paramIdx].Type) {
			return false
		}
	}
	return true
}

// functionArgumentsMatchError returns nil if all args match, or a descriptive error for the
// first mismatched argument. The receiver's reified bindings constrain
// class-level T params; explicit fn bindings win on collision.
// receiverTypeBindings is the receiver's bindings as seen by fn: an interface default sees its interface's parameters.
func receiverTypeBindings(fn runtime.Function, receiver *runtime.Instance) map[string]string {
	if fn.DefaultOwnerName != "" {
		return runtime.InterfaceBindings(receiver, fn.DefaultOwnerModule, fn.DefaultOwnerName, fn.ClassTypeParameters)
	}
	return receiver.BindingsIn(cmp.Or(fn.OwnerClass, fn.LexicalClass))
}

func functionCheckBindings(fn runtime.Function, receiver *runtime.Instance) map[string]string {
	inherited := fn.TypeBindings
	// Constructors validate at the construct site, not against the receiver.
	isConstructor := fn.OwnerClass != nil && fn.OwnerClass.Name == fn.Name
	if receiver == nil || isConstructor {
		return inherited
	}
	receiverBindings := receiverTypeBindings(fn, receiver)
	if len(receiverBindings) == 0 {
		return inherited
	}
	own := withoutShadowedTypeParams(receiverBindings, fn.TypeParameters)
	if len(inherited) == 0 {
		return own
	}
	merged := make(map[string]string, len(inherited)+len(own))
	for k, v := range own {
		merged[k] = v
	}
	for k, v := range inherited {
		merged[k] = v
	}
	return merged
}

func functionArgumentsMatchError(fn runtime.Function, args []runtime.Value, receiver *runtime.Instance) error {
	if fn.OriginalEnv != nil {
		// The declared signature is checked here, so errors name the decorated member, not its wrapper.
		fn.WrapperLabel = ""
	}
	fn.Parameters = fn.CallParameters()
	if fn.Native != nil && len(fn.Parameters) == 0 {
		return nil
	}
	typeParams := functionTypeParameterSetOrNil(fn)
	inherited := functionCheckBindings(fn, receiver)
	isVariadic := len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic
	for i, arg := range args {
		if arg == nil {
			continue
		}
		paramIdx := i
		if isVariadic && i >= len(fn.Parameters) {
			paramIdx = len(fn.Parameters) - 1
		} else if i >= len(fn.Parameters) {
			return fmt.Errorf("too many arguments for %s", fn.Name)
		}
		if err := parameterMismatchError(fn, fn.Parameters[paramIdx], arg, typeParams, inherited); err != nil {
			return err
		}
	}
	return nil
}

// functionDisplayName names a function in argument errors; methods report as Class.method, matching VM compiled names.
func functionDisplayName(fn runtime.Function) string {
	if fn.WrapperLabel != "" {
		return fn.WrapperLabel
	}
	if owner := functionOwnerName(fn); owner != "" {
		return owner + "." + fn.Name
	}
	return binding.DisplayName(fn.Name)
}

// functionOwnerName is the class a method is reported under, or "" for functions and constructors.
func functionOwnerName(fn runtime.Function) string {
	if owner := methodOwnerLabel(fn); owner != "" && fn.Name != "" && owner != fn.Name {
		return owner
	}
	return ""
}

// methodOwnerLabel is the class or enum a method is reported under.
func methodOwnerLabel(fn runtime.Function) string {
	if fn.OwnerClass != nil {
		return fn.OwnerClass.Name
	}
	return fn.OwnerEnum
}

func parameterMismatchError(fn runtime.Function, param ast.Parameter, arg runtime.Value, typeParams map[string]bool, inherited map[string]string) error {
	if matchValueToTypeRefWith(typeParams, inherited, arg, runtime.CompleteSignatureNominals(param.Type, fn.Env)) || intWidensFor(param.Type, arg) {
		return nil
	}
	if _, ok := widenBoundInt(param.Type, arg, inherited, nil); ok {
		return nil
	}
	expected, substituted := runtime.SubstituteTypeBindings(param.Type, inherited, boundTypeRefOrNil)
	paramTypeName := ""
	if expected != nil {
		paramTypeName = expected.String()
	}
	name := functionDisplayName(fn)
	suffix := collectionMismatchSuffix(arg, expected)
	gotName := descriptiveTypeName(arg)
	if suffix != "" {
		gotName = arg.TypeName()
	} else if expected != nil {
		canonical := expected.CanonicalName
		if canonical == "" && substituted {
			canonical = expected.Name
		}
		if canonical != "" {
			module, _ := runtime.SplitCanonicalTypeName(canonical)
			if declared, got, same := runtime.QualifySameNamedTypes(paramTypeName, module, arg); same {
				paramTypeName, gotName = declared, got
			}
		}
	}
	if expected != nil {
		var got []string
		paramTypeName, got = qualifyMismatch(expected, paramTypeName, arg, gotName, suffix)
		gotName, suffix = got[0], got[1]
	}
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s expects %s for parameter '%s', got %s%s", name, paramTypeName, param.Name.Value, gotName, suffix)}
}

func (e *Evaluator) evalFunctionCallArguments(fn runtime.Function, call *ast.CallExpression, env *runtime.Environment) ([]runtime.Value, error) {
	if len(fn.TypeBindings) > 0 {
		fn.Parameters = append([]ast.Parameter(nil), fn.Parameters...)
		for i := range fn.Parameters {
			fn.Parameters[i].Type, _ = runtime.SubstituteTypeBindings(fn.Parameters[i].Type, withoutShadowedTypeParams(fn.TypeBindings, fn.TypeParameters), parseBoundTypeRefOrNil)
		}
	}
	if fn.Bound != nil {
		hints := e.overloadParamTypeHints(fn.Bound.Overloads, call.Arguments, nil, fn.Bound.Instance)
		provided, err := e.evalDetailedCallArgumentsWithHints(call, env, hints)
		if err != nil {
			return nil, err
		}
		args, _, err := bindEvaluatedFunctionCallArgumentsErr(fn, provided)
		return args, err
	}
	hasNamed := false
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			hasNamed = true
			break
		}
	}
	if !hasNamed {
		return e.evalCallArgumentsWithHints(call, env, fn.Parameters)
	}
	hints := namedCallParamHints(fn.Parameters, call.Arguments)
	dropOpenHintsAfterSpread(fn, call.Arguments, hints)
	provided, err := e.evalDetailedCallArgumentsWithHints(call, env, hints)
	if err != nil {
		return nil, err
	}
	args, _, err := bindEvaluatedFunctionCallArgumentsErr(fn, provided)
	if err != nil {
		return nil, err
	}
	return args, nil
}

// namedCallParamHints maps each call argument (positional or named) to its parameter's declared type.
func namedCallParamHints(params []ast.Parameter, args []ast.CallArgument) []*ast.TypeRef {
	hints := make([]*ast.TypeRef, len(args))
	position := 0
	for i, arg := range args {
		if arg.Spread {
			// How many parameters a spread fills is not known yet.
			position = len(params)
			continue
		}
		var param *ast.Parameter
		if arg.Name != nil {
			for j := range params {
				if params[j].Name != nil && strings.EqualFold(params[j].Name.Value, arg.Name.Value) {
					param = &params[j]
					break
				}
			}
		} else if position < len(params) {
			param = &params[position]
			if !param.Variadic {
				position++
			}
		}
		if param != nil && param.Type != nil && !isAnyTypeRef(param.Type) {
			hints[i] = param.Type
		}
	}
	return hints
}

// dropOpenHintsAfterSpread clears the hints after a spread that name a type parameter with no type yet, which expect nothing.
func dropOpenHintsAfterSpread(fn runtime.Function, args []ast.CallArgument, hints []*ast.TypeRef) {
	spread := slices.IndexFunc(args, func(arg ast.CallArgument) bool { return arg.Spread })
	if spread < 0 {
		return
	}
	open := functionTypeParameterSetOrNil(fn)
	for i := spread + 1; i < len(hints); i++ {
		if runtime.TypeRefUsesTypeParameter(hints[i], open) {
			hints[i] = nil
		}
	}
}

func (e *Evaluator) evalCallArgumentsWithHints(call *ast.CallExpression, env *runtime.Environment, params []ast.Parameter) ([]runtime.Value, error) {
	args := make([]runtime.Value, 0, len(call.Arguments))
	var taken []bool
	paramIdx := 0
	for i, arg := range call.Arguments {
		var expected *ast.TypeRef
		if paramIdx < len(params) {
			p := params[paramIdx]
			if p.Type != nil && !isAnyTypeRef(p.Type) {
				expected = p.Type
			}
			if !arg.Spread {
				paramIdx++
			}
		}
		value, err := e.evalCallArg(call, i, env, expected, &taken)
		if err != nil {
			return nil, err
		}
		if arg.Spread {
			list, ok := value.(*runtime.List)
			if !ok {
				return nil, fmt.Errorf("spread argument must be a list")
			}
			args = append(args, list.Items()...)
			continue
		}
		args = append(args, value)
	}
	e.branchLiterals = branchLiteralArgs{call: call, taken: taken}
	return args, nil
}

func (e *Evaluator) applyFunction(fn runtime.Function, args []runtime.Value) (runtime.Value, error) {
	return e.applyFunctionWithThis(fn, args, nil)
}

// applyFunctionWithTypeArgs runs a generic function with type-parameter
// bindings pre-seeded from the call site's explicit `<TypeArgs>` clause.
// These bindings take strict priority over the per-call inference loop in
// applyFunctionWithThisSync: an `assertIs<int>(...)` call binds T to int
// regardless of what the argument's runtime type is, and the parameter
// type check then resolves T to int through the planted callEnv binding.
// When the call site has no explicit type arguments, falls through to the
// normal inference path.
// inferGenericBindingsFromTypeRef walks a parameter's TypeRef tree
// against the concrete arg value to discover bindings for any leaf
// type-parameter references. Mirrors VM.inferGenericBindingsFromSpec
// so the same nested-generic cases bind identically in both backends.
// Direct type-param leaves like `T` bind from arg.TypeName(); nested
// container shapes recurse into the inner spec against the container's
// first element/entry.
func (e *Evaluator) inferGenericBindingsFromTypeRef(spec *ast.TypeRef, value runtime.Value, typeParamSet map[string]bool, callEnv *runtime.Environment, this *runtime.Instance) {
	if spec == nil || spec.Operator != "" || value == nil {
		return
	}
	if _, isNull := value.(runtime.Null); isNull {
		return
	}
	if len(spec.Arguments) == 0 {
		if !typeParamSet[strings.ToLower(spec.Name)] {
			return
		}
		e.recordInferredBinding(spec.Name, runtime.ReifiedTypeName(value), callEnv, this)
		return
	}
	switch strings.ToLower(spec.Name) {
	case "list":
		list, ok := value.(*runtime.List)
		if !ok || len(spec.Arguments) == 0 {
			return
		}
		first, ok := list.At(0)
		if !ok {
			return
		}
		e.inferGenericBindingsFromTypeRef(spec.Arguments[0], first, typeParamSet, callEnv, this)
	case "set":
		set, ok := value.(runtime.Set)
		if !ok || set.Len() == 0 || len(spec.Arguments) == 0 {
			return
		}
		for _, entry := range set.All() {
			e.inferGenericBindingsFromTypeRef(spec.Arguments[0], entry.Value, typeParamSet, callEnv, this)
			break
		}
	case "dict":
		if len(spec.Arguments) != 2 {
			return
		}
		d, ok := value.(runtime.Dict)
		if !ok || d.Len() == 0 {
			return
		}
		d.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			e.inferGenericBindingsFromTypeRef(spec.Arguments[0], entry.Key, typeParamSet, callEnv, this)
			e.inferGenericBindingsFromTypeRef(spec.Arguments[1], entry.Value, typeParamSet, callEnv, this)
			return false
		})
	}
}

// recordInferredBinding stores a discovered (type-param-name, type-name)
// binding into the call environment and, for constructor calls, into
// the instance's TypeBindings so reflect.typeBindings can surface it.
// "skip if already bound" semantics match the legacy non-recursive
// code so explicit `<T=...>` args planted by the caller win.
func (e *Evaluator) recordInferredBinding(name, typeName string, callEnv *runtime.Environment, this *runtime.Instance) {
	if name == "" || typeName == "" {
		return
	}
	if _, already := callEnv.GetTypeBinding(name); !already {
		callEnv.DefineTypeBinding(name, typeName)
	}
	if this == nil || this.Class == nil {
		return
	}
	if _, alreadyBound := this.TypeBindings[name]; alreadyBound {
		return
	}
	for _, cp := range this.Class.TypeParameters {
		if strings.EqualFold(cp, name) {
			this.BindTypeParameter(name, typeName)
			return
		}
	}
}

// typeArgBinding spells a type argument as the VM binds it, with every `T[]` as `list<T>`.
func typeArgBinding(t *ast.TypeRef) string {
	return runtime.ExpandListAliasRef(t).String()
}

func (e *Evaluator) applyFunctionWithTypeArgs(fn runtime.Function, args []runtime.Value, typeArgs []*ast.TypeRef) (runtime.Value, error) {
	if len(typeArgs) == 0 || len(fn.TypeParameters) == 0 {
		return e.applyFunction(fn, args)
	}
	merged := map[string]string{}
	for k, v := range fn.TypeBindings {
		merged[k] = v
	}
	for i, t := range typeArgs {
		if i >= len(fn.TypeParameters) {
			break
		}
		if t == nil {
			continue
		}
		merged[fn.TypeParameters[i]] = typeArgBinding(t)
	}
	clone := fn
	clone.TypeBindings = merged
	return e.applyFunction(clone, args)
}

func (e *Evaluator) applyFunctionWithThis(fn runtime.Function, args []runtime.Value, this *runtime.Instance) (runtime.Value, error) {
	if fn.DecoratedReceiver != nil {
		this = fn.DecoratedReceiver
	}
	if fn.DecoratedAsync {
		return e.startDecoratedAsync(fn, args, this), nil
	}
	if fn.DecoratorOriginal && len(e.decoratorTypeBindings) > 0 {
		bindings := maps.Clone(e.decoratorTypeBindings)
		maps.Copy(bindings, fn.TypeBindings)
		fn.TypeBindings = bindings
	}
	if fn.OriginalEnv != nil && len(fn.TypeBindings) > 0 {
		previous := e.decoratorTypeBindings
		e.decoratorTypeBindings = fn.TypeBindings
		defer func() { e.decoratorTypeBindings = previous }()
	}
	if fn.IsGenerator {
		return e.lazyGenerator(fn, args, this), nil
	}
	// A bound method's Async is metadata; the selected method starts its own Task.
	if fn.Bound != nil {
		if e.isolation != nil {
			fn = e.isolation.adopt(fn)
		}
		return e.applyBoundMethod(fn.Bound, args)
	}
	if fn.Async && !fn.AsyncInline {
		return e.startAsyncFunction(fn, args, this), nil
	}
	if fn.ScopedInvoke != nil && e.parent != nil {
		return fn.ScopedInvoke(e.nativeScopeCaller(), args)
	}
	if fn.NativeKey != "" {
		return e.callNativeValue(fn.NativeKey, args, nil)
	}
	if fn.PrimitiveMethod != "" {
		return e.evalMethodCall(fn.PrimitiveReceiver, fn.PrimitiveMethod, args)
	}
	if fn.NativeFrom != nil {
		return fn.NativeFrom(e, this, args)
	}
	if fn.Native != nil {
		return fn.Native(this, args)
	}
	return e.applyFunctionWithThisSync(fn, args, this)
}

// startDecoratedAsync runs a decorated async function's whole wrapper call, async or not, as one Task.
func (e *Evaluator) startDecoratedAsync(fn runtime.Function, args []runtime.Value, this *runtime.Instance) *runtime.Task {
	if err := runtime.TakeTaskSlot(); err != nil {
		return runtime.NewCompletedTask(nil, err)
	}
	fn = inlineForm(fn)
	task := runtime.NewTask()
	child := e.childInScope()
	child.pendingEnumThis = e.enumThisForChild
	child.detachedCallback = true
	child.continueCallDepth(e.callBody.Spawn(e.callDepth, e.callDepthLimit()))
	child.enterTask()
	endThread := child.startDebugThread("async worker")
	runtime.AsyncEnter()
	go func() {
		defer endThread()
		defer runtime.AsyncLeave()
		value, err := runtime.RunAsTask(task, func() (runtime.Value, error) {
			result, err := runtime.CallRecovering(func() (runtime.Value, error) { return child.applyFunctionWithThis(fn, args, this) })
			if err != nil {
				return result, err
			}
			return awaitValue(result)
		})
		if isExitError(err) {
			err, value = runtime.AsyncExitError(err), runtime.Null{}
		}
		child.runDestructorSweep()
		child.callBody.End()
		runtime.ReturnTaskSlot()
		task.Complete(value, detached(err))
	}()
	return task
}

func (e *Evaluator) applyBoundMethod(bound *runtime.BoundMethod, args []runtime.Value) (runtime.Value, error) {
	// A lone overload reports argument errors in the method's own words, like a direct call.
	if len(bound.Overloads) == 1 {
		return e.applyFunctionWithThis(bound.Overloads[0], args, bound.Instance)
	}
	method, err := selectOverload(bound.Label, bound.Overloads, args)
	if err != nil {
		return nil, err
	}
	return e.applyFunctionWithThis(method, args, bound.Instance)
}

// applyEnumMethod invokes an enum instance method with `this` bound to the
// receiving variant. The variant flows through pendingEnumThis to the call-env
// setup (and into generator/async children) since `this` is not a *Instance.
func (e *Evaluator) applyEnumMethod(fn runtime.Function, args []runtime.Value, receiver runtime.EnumVariant) (runtime.Value, error) {
	fn = withEnumDefaultBindings(fn, receiver)
	e.pendingEnumThis = receiver
	// A generator or async body never consumes it here, so it must not leak into the next call.
	defer func() { e.pendingEnumThis = nil }()
	if fn.IsGenerator || fn.Async || fn.DecoratedAsync {
		// The generator/async child consumes pendingEnumThis at body start.
		e.enumThisForChild = receiver
		defer func() { e.enumThisForChild = nil }()
	}
	return e.applyFunctionWithThis(fn, args, nil)
}

func (e *Evaluator) applyFunctionWithThisSync(fn runtime.Function, args []runtime.Value, this *runtime.Instance) (runtime.Value, error) {
	if e.isolation != nil {
		fn = e.isolation.adopt(fn)
	}
	if fn.OwnerClass != nil && runtime.MethodPatchesActive() {
		if replacement, receiver, ok := e.methodPatchFor(fn, this); ok {
			return e.callValue(replacement, append([]runtime.Value{receiver}, args...))
		}
	}
	previousModule := e.currentModule
	e.currentModule = fn.DefinitionModule
	defer func() { e.currentModule = previousModule }()
	if fn.OriginalEnv != nil {
		prepared, err := e.prepareWrapperArguments(&fn, args, this)
		if err != nil {
			return nil, err
		}
		args = prepared
	}
	if fn.ReceiverBound {
		if wrapper, ok := fn.Env.Get("this"); ok && this != nil {
			if w, ok := wrapper.(*runtime.Instance); ok {
				e.boundWrapperCalls = append(e.boundWrapperCalls, boundWrapperCall{wrapper: w, receiver: this, originalEnv: fn.OriginalEnv})
				defer func() { e.boundWrapperCalls = e.boundWrapperCalls[:len(e.boundWrapperCalls)-1] }()
			}
		}
		this = nil
	}

	if fn.IsGenerator {
		return e.lazyGenerator(fn, args, this), nil
	}
	if fn.Bound != nil {
		return e.applyBoundMethod(fn.Bound, args)
	}
	if fn.ScopedInvoke != nil && e.parent != nil {
		return fn.ScopedInvoke(e.nativeScopeCaller(), args)
	}
	if fn.NativeKey != "" {
		return e.callNativeValue(fn.NativeKey, args, nil)
	}
	if fn.PrimitiveMethod != "" {
		return e.evalMethodCall(fn.PrimitiveReceiver, fn.PrimitiveMethod, args)
	}
	if fn.NativeFrom != nil {
		return fn.NativeFrom(e, this, args)
	}
	if fn.Native != nil {
		return fn.Native(this, args)
	}
	maxDepth := e.callDepthLimit()
	if e.callDepth >= maxDepth && e.callDepth-e.callBody.Ended() >= maxDepth {
		return nil, e.callDepthExceeded(maxDepth)
	}
	e.callDepth++
	defer func() {
		e.callDepth--
	}()
	if class := cmp.Or(fn.OwnerClass, fn.LexicalClass); class != nil {
		e.classStack = append(e.classStack, class)
		defer func() {
			e.classStack = e.classStack[:len(e.classStack)-1]
		}()
	}
	callEnv, err := e.prepareCallEnvironment(&fn, args, this)
	if err != nil {
		return nil, err
	}
	e.pushFunction(&fn, callEnv)
	defer e.popFunction()
	prepared, err := e.bindFunctionParameters(&fn, args, this, callEnv)
	if err != nil {
		return nil, err
	}
	if prepared != nil {
		return prepared, nil
	}
	e.pushDeferFrame()
	sig, err := e.evalBlock(fn.Body, callEnv)
	if err != nil {
		return nil, err
	}
	return e.completeFunctionSignal(&fn, this, callEnv, sig)
}

func (e *Evaluator) callDepthLimit() int {
	if e.maxCallDepth <= 0 {
		return DefaultMaxCallDepth
	}
	return e.maxCallDepth
}

// continueCallDepth makes child, started by e's current call, count on from it.
func (child *Evaluator) continueCallDepth(body *runtime.CallBody) {
	child.callBody, child.callDepth = body, body.Base()
}

//go:noinline
func (e *Evaluator) callDepthExceeded(maxDepth int) error {
	return thrownError{value: e.withTrace(runtime.Error{Class: "FatalError", Message: fmt.Sprintf("maximum call depth exceeded (%d)", maxDepth), Fatal: true})}
}

//go:noinline
func (e *Evaluator) prepareCallEnvironment(fnp *runtime.Function, args []runtime.Value, this *runtime.Instance) (*runtime.Environment, error) {
	fn := *fnp
	isVariadic := len(fn.Parameters) > 0 && fn.Parameters[len(fn.Parameters)-1].Variadic
	if !isVariadic && len(args) > len(fn.Parameters) {
		return nil, fmt.Errorf("%s expects at most %d arguments, got %d", functionDisplayName(fn), len(fn.Parameters), len(args))
	}
	// Arity is reported before argument types, matching the VM.
	for i, param := range fn.Parameters {
		if param.Variadic {
			break
		}
		if (i >= len(args) || args[i] == nil) && param.Default == nil {
			return nil, fmt.Errorf("%s missing argument %s", functionDisplayName(fn), param.Name.Value)
		}
	}
	// A decorator wrapper's own parameters bind here, after the public signature was checked above.
	if err := ownArgumentsMatchError(fnp, args, this); err != nil {
		return nil, err
	}
	callEnv := runtime.NewLocalEnclosedEnvironment(fn.Env)
	enumThis := e.pendingEnumThis
	e.pendingEnumThis = nil
	if this != nil {
		if err := callEnv.Define("this", this, false); err != nil {
			return nil, err
		}
	} else if enumThis != nil {
		if err := callEnv.Define("this", enumThis, false); err != nil {
			return nil, err
		}
	}
	// Plant the captured type bindings from the function's creation
	// site (the outer generic frame for a lambda or a generic-function
	// reference). Functions without TypeBindings (defined outside any
	// generic scope) skip this step.
	for name, typeName := range fn.TypeBindings {
		callEnv.DefineTypeBinding(name, typeName)
	}
	// Inherit class type bindings from receiver instance (lower priority - set first so
	// that inferred own-param bindings below can override if needed, but class params win
	// for methods since the instance binding was set at construction time).
	if this != nil {
		for name, typeName := range withoutShadowedTypeParams(receiverTypeBindings(fn, this), fn.TypeParameters) {
			callEnv.DefineTypeBinding(name, typeName)
		}
	}
	// Infer function type parameter bindings from params+args.
	if len(fn.TypeParameters) > 0 {
		typeParamSet := map[string]bool{}
		for _, p := range fn.TypeParameters {
			typeParamSet[strings.ToLower(p)] = true
		}
		// Only a constructor binds the instance; a raw instance stays raw across method calls.
		var constructed *runtime.Instance
		if this != nil && fn.OwnerClass != nil && fn.OwnerClass == this.Class && fn.Name == fn.OwnerClass.Name {
			constructed = this
		}
		for i, param := range fn.Parameters {
			if i >= len(args) || param.Type == nil {
				break
			}
			e.inferGenericBindingsFromTypeRef(param.Type, args[i], typeParamSet, callEnv, constructed)
		}
	}
	if err := e.checkTypeParamConstraints(fn, callEnv); err != nil {
		return nil, err
	}
	return callEnv, nil
}

//go:noinline
func (e *Evaluator) completeFunctionSignal(fnp *runtime.Function, this *runtime.Instance, callEnv *runtime.Environment, sig signal) (runtime.Value, error) {
	fn := *fnp
	var err error
	sig, err = e.runAndPopDefers(sig)
	if err != nil {
		return nil, err
	}
	if sig.exited {
		return nil, exitError{code: sig.exitCode}
	}
	if sig.kind == "break" || sig.kind == "continue" {
		return nil, fmt.Errorf("%s cannot leave a function body", sig.kind)
	}
	if sig.kind == "generatorClosed" {
		return runtime.Null{}, nil
	}
	if sig.kind == "debugCancelled" {
		return nil, ErrDebugEvaluationCancelled
	}
	if sig.kind == "throw" && sig.thrown != nil {
		return nil, thrownError{value: *sig.thrown}
	}
	result := runtime.Value(runtime.Null{})
	if sig.kind == "return" {
		result = sig.value
	}
	return e.finishFunctionResult(fn, this, callEnv, result)
}

//go:noinline
func (e *Evaluator) prepareWrapperArguments(fn *runtime.Function, args []runtime.Value, this *runtime.Instance) ([]runtime.Value, error) {
	signature := *fn
	signature.Parameters, signature.Env = fn.OriginalParameters, fn.OriginalEnv
	signature.OriginalEnv, signature.OriginalParameters, signature.OriginalReturnType = nil, nil, nil
	signature.Native, signature.NativeTyped, signature.NativeNamed, signature.NativeFrom = nil, nil, nil, nil
	signature.ScopedInvoke, signature.BridgeInvoke, signature.Bound = nil, nil, nil
	signature.Async, signature.IsGenerator, signature.ParameterOnly = false, false, true
	signature.WrapperLabel = ""
	signature.ReturnType = nil
	signature.ReceiverBound = false
	enumThis := e.pendingEnumThis
	e.pendingEnumThis = nil
	prepared, err := e.applyFunctionWithThisSync(signature, args, this)
	e.pendingEnumThis = enumThis
	if err != nil {
		return nil, err
	}
	return prepared.(*runtime.List).Elements, nil
}

//go:noinline
func ownArgumentsMatchError(fn *runtime.Function, args []runtime.Value, this *runtime.Instance) error {
	own := *fn
	own.OriginalEnv = nil
	return functionArgumentsMatchError(own, args, this)
}

//go:noinline
func (e *Evaluator) bindFunctionParameters(fnp *runtime.Function, args []runtime.Value, this *runtime.Instance, callEnv *runtime.Environment) (*runtime.List, error) {
	fn := *fnp
	var collectionArguments []runtime.CollectionBoundary
	var checkBindings map[string]string
	bindingsResolved := false
	widenBound := func(typ *ast.TypeRef, v runtime.Value) runtime.Value {
		switch v.(type) {
		case runtime.SmallInt, runtime.Int:
		default:
			return v
		}
		if !mayNameTypeParameter(typ) {
			return v
		}
		if !bindingsResolved {
			checkBindings, bindingsResolved = functionCheckBindings(fn, this), true
		}
		widened, _ := widenBoundInt(typ, v, checkBindings, nil)
		return widened
	}
	for i, param := range fn.Parameters {
		var value runtime.Value
		if param.Variadic {
			variadicElements := make([]runtime.Value, 0)
			if i < len(args) {
				// args may carry nil holes for unfilled default slots.
				for _, v := range args[i:] {
					if v != nil {
						variadicElements = append(variadicElements, widenBound(param.Type, widenIntFor(param.Type, v)))
					}
				}
			}
			value = &runtime.List{Elements: variadicElements}
		} else if i < len(args) && args[i] != nil {
			value = widenBound(param.Type, widenIntFor(param.Type, args[i]))
		} else if param.Default != nil {
			e.currentLine = param.Name.Token.Line
			evaluated, err := e.evalExpression(param.Default, callEnv)
			if err != nil {
				return nil, err
			}
			if err := parameterMismatchError(fn, param, evaluated, functionTypeParameterSetOrNil(fn), functionCheckBindings(fn, this)); err != nil {
				return nil, thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: runtime.DefaultMismatch(err.(runtime.ClassifiedError).Message, param.Type, functionTypeParameterSetOrNil(fn))})}
			}
			value = widenBound(param.Type, widenIntFor(param.Type, evaluated))
		} else {
			return nil, fmt.Errorf("%s missing argument %s", functionDisplayName(fn), param.Name.Value)
		}
		if param.Const {
			value = runtime.FreezeShallowCopy(value)
		}
		ref := param.Type
		if param.Variadic && ref != nil {
			ref = &ast.TypeRef{Name: "list", Arguments: []*ast.TypeRef{ref}}
		}
		if ref != nil && (isCollectionTypeRef(ref) || ref.Operator != "") {
			if boundary, ok := e.collectionBoundary(value, ref, callEnv, functionTypeParameterSetOrNil(fn)); ok {
				collectionArguments = append(collectionArguments, boundary)
			}
		}
		if err := callEnv.DefineTyped(param.Name.Value, value, false, parameterDeclaredType(param)); err != nil {
			return nil, err
		}
	}
	if matched, _ := runtime.CheckCollectionBoundaries(collectionArguments, func(value runtime.Value, ref *ast.TypeRef) bool { return matchValueToTypeRef(nil, value, ref) }); !matched {
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: "incompatible collection arguments"}
	}
	if fn.ParameterOnly {
		prepared := &runtime.List{}
		for _, param := range fn.Parameters {
			value, _ := callEnv.Get(param.Name.Value)
			if param.Variadic {
				prepared.Elements = append(prepared.Elements, value.(*runtime.List).Elements...)
			} else {
				prepared.Elements = append(prepared.Elements, value)
			}
		}
		return prepared, nil
	}
	return nil, nil
}

//go:noinline
func (e *Evaluator) finishFunctionResult(fn runtime.Function, this *runtime.Instance, callEnv *runtime.Environment, result runtime.Value) (runtime.Value, error) {
	if returnTypeChecked(fn) {
		result = widenIntFor(fn.ReturnType, result)
		if mayNameTypeParameter(fn.ReturnType) {
			result, _ = widenBoundInt(fn.ReturnType, result, functionCheckBindings(fn, this), nil)
		}
	}
	if returnTypeChecked(fn) && !matchValueToTypeRefWith(functionTypeParameterSetOrNil(fn), functionCheckBindings(fn, this), result, runtime.CompleteSignatureNominals(fn.ReturnType, fn.Env)) {
		name := fn.Name
		if name == "" {
			name = "<closure>"
		}
		if owner := methodOwnerLabel(fn); owner != "" && owner != fn.Name {
			name = owner + "." + fn.Name
		}
		expected, _ := runtime.SubstituteTypeBindings(fn.ReturnType, functionCheckBindings(fn, this), boundTypeRefOrNil)
		declared, got := qualifyMismatch(expected, expected.String(), result, descriptiveTypeName(result))
		return nil, thrownError{value: e.withTrace(runtime.Error{Class: "TypeError", Message: fmt.Sprintf("%s expects %s return, got %s", name, declared, got[0])})}
	}
	if fn.ReturnType != nil && (isCollectionTypeRef(fn.ReturnType) || fn.ReturnType.Operator != "") {
		e.bindCollection(result, fn.ReturnType, callEnv, functionTypeParameterSetOrNil(fn))
	}
	return result, nil
}

func (e *Evaluator) lazyGenerator(fn runtime.Function, args []runtime.Value, this *runtime.Instance) *runtime.Generator {
	enumThis := e.childEnumThis()
	// The generator body starts after this call returns, when its bound-wrapper frames are already popped.
	wrapperCalls := e.innermostWrapperCall()
	body := e.callBody.Spawn(e.callDepth, e.callDepthLimit())
	pipe := runtime.NewGeneratorPipe().ForBody(body)
	return pipe.Generator(func() {
		// Construct the child evaluator on the parent goroutine to keep
		// concurrent generator starts race-clean on package-level
		// native callbacks.
		child := e.childInScope()
		child.pendingEnumThis = enumThis
		child.detachedCallback = true
		child.boundWrapperCalls = wrapperCalls
		child.continueCallDepth(body)
		check := newYieldCheck(fn, this)
		runner := fn
		runner.IsGenerator = false
		// The annotation describes the generator object, not the body's completion value.
		runner.ReturnType = nil
		child.pushYieldPipe(pipe, check)
		endThread := child.startDebugThread("generator")
		go func() {
			reserveBodyStack(0)
			ended := false
			// An abandoned generator's body leaves by Goexit from its parked yield.
			defer func() {
				if !ended {
					endThread()
				}
			}()
			_, err := pipe.Run(func() (runtime.Value, error) {
				return runtime.CallRecovering(func() (runtime.Value, error) { return child.applyFunctionWithThisSync(runner, args, this) })
			})
			child.popYieldFrame()
			endThread()
			ended = true
			pipe.Finish(err)
		}()
	}, detached)
}

// reserveBodyStack grows a new goroutine's stack once, while it is empty.
//
//go:noinline
func reserveBodyStack(i int) byte {
	var frame [4608]byte
	return frame[i]
}

func (e *Evaluator) startAsyncFunction(fn runtime.Function, args []runtime.Value, this *runtime.Instance) *runtime.Task {
	if err := runtime.TakeTaskSlot(); err != nil {
		return runtime.NewCompletedTask(nil, err)
	}
	task := runtime.NewTask()
	// Build the child evaluator on the parent's goroutine; spawning it
	// inside the goroutine races with parallel async calls on writes to
	// package-level native callbacks (InstanceInvoker, ClassDeserializer).
	child := e.childInScope()
	child.pendingEnumThis = e.childEnumThis()
	child.detachedCallback = true
	child.continueCallDepth(e.callBody.Spawn(e.callDepth, e.callDepthLimit()))
	child.enterTask()
	endThread := child.startDebugThread("async worker")
	runtime.AsyncEnter()
	go func() {
		defer endThread()
		defer runtime.AsyncLeave()
		value, err := runtime.RunAsTask(task, func() (runtime.Value, error) {
			return runtime.CallRecovering(func() (runtime.Value, error) { return child.applyFunctionWithThisSync(fn, args, this) })
		})
		if isExitError(err) {
			err, value = runtime.AsyncExitError(err), runtime.Null{}
		}
		child.runDestructorSweep()
		child.callBody.End()
		runtime.ReturnTaskSlot()
		task.Complete(value, detached(err))
	}()
	return task
}

func awaitValue(value runtime.Value) (runtime.Value, error) {
	task, ok := value.(*runtime.Task)
	if !ok {
		if err := runtime.AwaitPlainValue(); err != nil {
			return nil, err
		}
		return value, nil
	}
	result := runtime.AwaitTask(task)
	if result.Err != nil {
		return nil, result.Err
	}
	if result.Value == nil {
		return runtime.Null{}, nil
	}
	return result.Value, nil
}

type boundWrapperCall struct {
	wrapper     *runtime.Instance
	receiver    *runtime.Instance
	originalEnv *runtime.Environment
}

// innermostWrapperCall is what a child evaluator inherits of boundWrapperCalls: only the innermost can be the one it runs in.
func (e *Evaluator) innermostWrapperCall() []boundWrapperCall {
	return slices.Clone(e.boundWrapperCalls[max(len(e.boundWrapperCalls)-1, 0):])
}

// forwardedReceiver gives a decorated method's original body the decorated call's receiver when a bound-method wrapper calls it.
func (e *Evaluator) forwardedReceiver(fn runtime.Function, this *runtime.Instance) *runtime.Instance {
	if !fn.DecoratorOriginal || len(e.boundWrapperCalls) == 0 {
		return this
	}
	top := e.boundWrapperCalls[len(e.boundWrapperCalls)-1]
	if top.wrapper != this || top.originalEnv == nil || top.originalEnv != fn.Env {
		return this
	}
	return top.receiver
}

func bindMethodEnv(method runtime.Function, this *runtime.Instance) *runtime.Environment {
	if method.ReceiverBound {
		return method.Env
	}
	bound := runtime.NewEnclosedEnvironment(method.Env)
	_ = bound.Define("this", this, false)
	return bound
}

func (e *Evaluator) pushFunction(fn *runtime.Function, env *runtime.Environment) {
	line := 0
	if fn != nil && fn.Body != nil {
		line = fn.Body.Token.Line
	}
	name := "<closure>"
	if fn != nil && fn.Name != "" {
		name = fn.Name
		// Qualify methods by declaring class or enum to match the VM registry.
		if owner := methodOwnerLabel(*fn); owner != "" {
			name = owner + "." + name
		}
	}
	if len(e.callStack) == 0 {
		e.topLevelLine = e.currentLine
	}
	path := e.currentDebugPath()
	if fn != nil && fn.DefinitionPath != "" {
		path = fn.DefinitionPath
	}
	e.callStack = append(e.callStack, evalFrame{name: name, line: line, callLine: e.currentLine, fn: fn, env: env, path: path})
}

func (e *Evaluator) popFunction() {
	if len(e.callStack) > 0 {
		e.currentLine = e.callStack[len(e.callStack)-1].callLine
		e.callStack[len(e.callStack)-1] = evalFrame{}
		e.callStack = e.callStack[:len(e.callStack)-1]
	}
}

func (e *Evaluator) currentFunction() *runtime.Function {
	if len(e.callStack) == 0 {
		return nil
	}
	return e.callStack[len(e.callStack)-1].fn
}

// captureFrames maps the eval call stack to contract frames: frame i displays the line where it called inward (callStack[i+1].callLine), innermost displays errorLine via CallLine 0.
func (e *Evaluator) captureFrames() ([]runtime.StackFrame, int, int, runtime.FrameSource) {
	n := len(e.callStack)
	frames := make([]runtime.StackFrame, 0, n)
	for i := n - 1; i >= 0; i-- {
		line := 0
		if i+1 < n {
			line = e.callStack[i+1].callLine
		}
		module, entry := e.frameModule(&e.callStack[i])
		frames = append(frames, runtime.StackFrame{Name: e.callStack[i].name, CallLine: line, FrameSource: runtime.FrameSource{Module: module, File: runtime.TraceSourcePath(frameFile(&e.callStack[i])), Entry: entry}})
	}
	topLevelLine := e.topLevelLine
	if n > 0 {
		topLevelLine = e.callStack[0].callLine
	} else {
		// No frames: the throw/fault happened at module top level; show its line.
		topLevelLine = e.currentLine
	}
	return runtime.CollapseFrames(frames), e.currentLine, topLevelLine, e.topLevelSource()
}

// topLevelSource locates the top-level code now running: the entry script or the body of a module being imported.
func (e *Evaluator) topLevelSource() runtime.FrameSource {
	file := runtime.TraceSourcePath(e.debugPath)
	if e.topModule == "" {
		return runtime.FrameSource{Module: e.entryModule, File: file, Entry: true}
	}
	return runtime.FrameSource{Module: e.topModule, File: file}
}

// frameFile is where the frame's code is declared; a frame's own path follows the caller when the code records none.
func frameFile(frame *evalFrame) string {
	if frame.fn != nil {
		return frame.fn.DefinitionPath
	}
	return frame.path
}

// frameModule names the module that declares the frame's code; the entry script runs as "" and reports its declared name.
func (e *Evaluator) frameModule(frame *evalFrame) (string, bool) {
	module := frame.module
	if module == "" && frame.fn != nil {
		module = frame.fn.DefinitionModule
		if module == "" && frame.fn.OwnerClass != nil {
			module = frame.fn.OwnerClass.DefinitionModule
		}
	}
	if module == "" {
		return e.entryModule, true
	}
	return module, false
}

func (e *Evaluator) withTrace(err runtime.Error) runtime.Error {
	if !err.HasStackTrace() {
		err.TraceFrames, err.ErrorLine, err.TopLevelLine, err.TopLevelSource = e.captureFrames()
	}
	return err
}

func (e *Evaluator) pushYieldFrame() {
	e.yieldFrames = append(e.yieldFrames, &yieldFrame{})
}

func (e *Evaluator) pushYieldPipe(pipe *runtime.GeneratorPipe, check *yieldCheck) {
	e.yieldFrames = append(e.yieldFrames, &yieldFrame{pipe: pipe, check: check})
}

func newYieldCheck(fn runtime.Function, this *runtime.Instance) *yieldCheck {
	elem := ast.GeneratorElementType(fn.ReturnType)
	if elem == nil {
		return nil
	}
	return &yieldCheck{name: functionDisplayName(fn), elem: elem, typeParams: functionTypeParameterSetOrNil(fn), bindings: functionCheckBindings(fn, this)}
}

func (e *Evaluator) currentYieldElem() *ast.TypeRef {
	if n := len(e.yieldFrames); n > 0 && e.yieldFrames[n-1].check != nil {
		return e.yieldFrames[n-1].check.elem
	}
	return nil
}

func (e *Evaluator) appendYield(value runtime.Value, env *runtime.Environment) (bool, error) {
	if len(e.yieldFrames) == 0 {
		return false, fmt.Errorf("yield can only be used inside a generator function")
	}
	index := len(e.yieldFrames) - 1
	frame := e.yieldFrames[index]
	if c := frame.check; c != nil && !matchValueToTypeRefWith(c.typeParams, c.bindings, value, c.elem) {
		shown, display := boundMismatchType(c.elem, c.bindings)
		declared, got := qualifyMismatch(shown, display, value, descriptiveTypeName(value))
		return false, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s expects %s yield, got %s", c.name, declared, got[0])}
	}
	if c := frame.check; c != nil && len(e.callStack) > 0 {
		e.bindCollection(value, c.elem, e.callStack[len(e.callStack)-1].env, c.typeParams)
	}

	if frame.pipe != nil {
		resumed, kept := frame.pipe.YieldKeeping(value, e.putAside(frame, env))
		e.takeBack(frame, kept)
		return !resumed, nil
	}
	frame.values = append(frame.values, value)
	return false, nil
}

// putAside takes what frame's body holds away from its goroutine for the wait at a yield in env.
func (e *Evaluator) putAside(frame *yieldFrame, env *runtime.Environment) any {
	held := frame.held
	if held == nil {
		held = &heldValues{}
	}
	frame.held = nil
	if fn := e.currentFunction(); fn != nil && runtime.GeneratorsCrowded() {
		held.calls = true
		held.scopes = env.PutAside(held.scopes)
		held.defers, e.deferFrames = e.deferFrames, nil
		held.env, fn.Env = fn.Env, nil
	}
	return held
}

func (e *Evaluator) takeBack(frame *yieldFrame, kept any) {
	held := kept.(*heldValues)
	frame.held = held
	if !held.calls {
		return
	}
	held.calls = false
	held.scopes = runtime.TakeBackScopes(held.scopes)
	e.deferFrames, held.defers = held.defers, nil
	e.currentFunction().Env, held.env = held.env, nil
}

func (e *Evaluator) popYieldFrame() []runtime.Value {
	if len(e.yieldFrames) == 0 {
		return nil
	}
	index := len(e.yieldFrames) - 1
	values := e.yieldFrames[index].values
	e.yieldFrames = e.yieldFrames[:index]
	return values
}

func (e *Evaluator) pushDeferFrame() {
	e.deferFrames = append(e.deferFrames, &deferFrame{})
}

func (e *Evaluator) registerDefer(expr ast.Expression, env *runtime.Environment, line int) {
	if len(e.deferFrames) == 0 {
		e.pushDeferFrame()
	}
	frame := e.deferFrames[len(e.deferFrames)-1]
	frame.calls = append(frame.calls, deferredCall{expr: expr, env: env, line: line})
}

func (e *Evaluator) runAndPopDefers(sig signal) (signal, error) {
	if len(e.deferFrames) == 0 {
		return sig, nil
	}
	frame := e.deferFrames[len(e.deferFrames)-1]
	e.deferFrames[len(e.deferFrames)-1] = nil
	e.deferFrames = e.deferFrames[:len(e.deferFrames)-1]
	defer clear(frame.calls)
	if fatalSignal(sig, nil) {
		return sig, nil
	}
	// Every defer runs: a sys.exit outranks errors, an in-flight throw outranks defer errors, else the first defer error wins.
	var first error
	for i := len(frame.calls) - 1; i >= 0; i-- {
		if line := frame.calls[i].line; line > 0 {
			e.currentLine = line
		}
		_, err := e.evalExpression(frame.calls[i].expr, frame.calls[i].env)
		if exit, ok := asExitError(err); ok {
			sig, first = signal{exited: true, exitCode: exit.code}, nil
			continue
		}
		if err == nil {
			continue
		}
		if errors.Is(err, ErrDebugEvaluationCancelled) || fatalSignal(signal{}, err) {
			return signal{}, err
		}
		if first != nil || sig.exited || (sig.kind == "throw" && sig.thrown != nil) {
			continue
		}
		var thrown thrownError
		if errors.As(err, &thrown) {
			first = err
			continue
		}
		// Stamp a native failure's trace here, while the deferring function's frame is still live.
		if line := frame.calls[i].line; line > 0 {
			e.currentLine = line
		}
		e.faultLine = 0
		first = thrownError{value: e.withTrace(runtime.NewRecoverableError(err))}
	}
	if first != nil {
		return signal{}, first
	}
	return sig, nil
}

func (e *Evaluator) evalIncrement(operand ast.Expression, operator string, prefix bool, tok token.Token, env *runtime.Environment) (runtime.Value, error) {
	if ident, ok := operand.(*ast.Identifier); ok {
		if current, ok := env.Get(ident.Value); ok {
			if small, ok := int64Operand(current); ok {
				delta := int64(1)
				if operator == "--" {
					delta = -1
				}
				if value, handled, err := evalSmallIntInfix("+", small, delta); handled && err == nil {
					if err := env.Assign(ident.Value, value); err != nil {
						return nil, err
					}
					if prefix {
						return value, nil
					}
					return current, nil
				}
			}
		}
	}
	lowering, err := ast.LowerIncrement(operand, operator, tok)
	if err != nil {
		return nil, err
	}
	scope := runtime.NewEnclosedEnvironment(env)
	for _, temp := range lowering.Temps {
		value, err := e.evalExpression(temp.Value, scope)
		if err != nil {
			return nil, err
		}
		if err := scope.Define(temp.Name, value, false); err != nil {
			return nil, err
		}
	}
	next, err := e.evalExpression(lowering.Assign, scope)
	if err != nil || prefix {
		return next, err
	}
	old, _ := scope.Get(lowering.Old)
	return old, nil
}

// exitError carries sys.exit up the Go stack until a statement turns it into an exit signal.
type exitError struct{ code int }

func (e exitError) Error() string    { return fmt.Sprintf("exited with code %d", e.code) }
func (e exitError) ExitCode() int    { return e.code }
func (e exitError) SysExitCode() int { return e.code }

func isExitError(err error) bool {
	_, ok := runtime.SysExitCode(err)
	return ok
}

// asExitError normalises a sys.exit from either backend to this evaluator's exitError.
func asExitError(err error) (exitError, bool) {
	code, ok := runtime.SysExitCode(err)
	return exitError{code: code}, ok
}

func selectorName(expr ast.Expression) (string, string, bool) {
	selector, ok := expr.(*ast.SelectorExpression)
	if !ok {
		return "", "", false
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok {
		return "", "", false
	}
	return ident.Value, selector.Name.Value, true
}

func (e *Evaluator) singlePrintableValue(call *ast.CallExpression, args []runtime.Value) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	return e.callerOf(call).display(args[0])
}

func singleIntValue(call *ast.CallExpression, args []runtime.Value) (int64, error) {
	if len(args) != 1 {
		return 0, fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	arg, ok := native.IntValueToBigInt(args[0])
	if !ok {
		return 0, fmt.Errorf("%s expects an integer argument", call.Callee.String())
	}
	if !arg.IsInt64() {
		return 0, fmt.Errorf("%s integer argument is out of int64 range", call.Callee.String())
	}
	return arg.Int64(), nil
}

func singleStringValue(call *ast.CallExpression, args []runtime.Value) (string, error) {
	if len(args) != 1 {
		return "", fmt.Errorf("%s expects exactly one argument", call.Callee.String())
	}
	arg, ok := args[0].(runtime.String)
	if !ok {
		return "", fmt.Errorf("%s expects a string argument", call.Callee.String())
	}
	return arg.Value, nil
}

func (e *Evaluator) evalPrefix(operator string, right runtime.Value) (runtime.Value, error) {
	if value, ok, err := e.evalPrefixOperatorMethod(operator, right); ok || err != nil {
		return value, err
	}
	switch operator {
	case "!":
		value, ok := right.(runtime.Bool)
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("! expects bool, got %s", right.TypeName())}
		}
		return runtime.Bool{Value: !value.Value}, nil
	case "-":
		switch value := right.(type) {
		case runtime.SmallInt:
			if value.Value == math.MinInt64 {
				return runtime.Int{Value: new(big.Int).Neg(big.NewInt(value.Value))}, nil
			}
			return runtime.SmallInt{Value: -value.Value}, nil
		case runtime.Int:
			return runtime.Int{Value: new(big.Int).Neg(value.Value)}, nil
		case runtime.Decimal:
			return runtime.Decimal{Value: new(big.Rat).Neg(value.Value)}, nil
		case runtime.Float:
			return runtime.Float{Value: -value.Value}, nil
		default:
			if result, handled, err := native.UnaryMinusValue(right); handled {
				if err != nil {
					return nil, err
				}
				return result, nil
			}
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("- expects numeric value, got %s", right.TypeName())}
		}
	case "~":
		value, ok := native.IntValueToBigInt(right)
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("~ expects int, got %s", right.TypeName())}
		}
		return runtime.Int{Value: new(big.Int).Not(value)}, nil
	default:
		return nil, fmt.Errorf("unsupported prefix operator %q", operator)
	}
}

func (e *Evaluator) evalPrefixOperatorMethod(operator string, right runtime.Value) (runtime.Value, bool, error) {
	instance, ok := right.(*runtime.Instance)
	if !ok {
		return nil, false, nil
	}
	name, ok := prefixOperatorMethodName(operator)
	if !ok {
		return nil, false, nil
	}
	method, ok, err := e.lookupMethodFor(instance.Class, name)
	if !ok || err != nil {
		return nil, ok, err
	}
	value, err := e.applyFunctionWithThis(method, nil, instance)
	if err != nil {
		return nil, true, err
	}
	return value, true, nil
}

func prefixOperatorMethodName(operator string) (string, bool) {
	switch operator {
	case "!":
		return "__not", true
	case "-":
		return "__neg", true
	case "~":
		return "__bitnot", true
	default:
		return "", false
	}
}

func (e *Evaluator) evalInfix(operator string, left runtime.Value, right runtime.Value) (runtime.Value, error) {
	if operator == "&&" || operator == "||" || operator == "xor" {
		return evalBoolInfix(operator, left, right)
	}
	if operator == "==" || operator == "!=" {
		equal, err := e.valuesEqual(left, right)
		if err != nil {
			return nil, err
		}
		if operator == "!=" {
			equal = !equal
		}
		return runtime.Bool{Value: equal}, nil
	}
	if operator == "is" || operator == "is not" {
		same := runtime.ValuesIdentical(left, right)
		if operator == "is not" {
			same = !same
		}
		return runtime.Bool{Value: same}, nil
	}
	if operator == "in" {
		return e.evalContains(left, right)
	}
	if value, ok, err := e.evalOperatorMethod(operator, left, right); ok || err != nil {
		return value, err
	}
	if left.TypeName() == "string" && right.TypeName() == "string" && operator == "+" {
		e.stringAppendMu.Lock()
		joined := e.stringAppend.Concat(left.(runtime.String).Value, right.(runtime.String).Value)
		e.stringAppendMu.Unlock()
		return runtime.String{Value: joined}, nil
	}
	if isComparison(operator) {
		return evalComparison(operator, left, right)
	}
	return evalNumericInfix(operator, left, right)
}

// evalContains implements `needle in container` membership: element for
// lists, key for dicts, member for sets, substring for strings, range
// membership, and `__contains` dispatch for user objects.
func (e *Evaluator) evalContains(needle, container runtime.Value) (runtime.Value, error) {
	switch c := container.(type) {
	case *runtime.List:
		for _, el := range c.Items() {
			eq, err := e.valuesEqual(needle, el)
			if err != nil {
				return nil, err
			}
			if eq {
				return runtime.Bool{Value: true}, nil
			}
		}
		return runtime.Bool{Value: false}, nil
	case runtime.Dict:
		_, ok := native.LookupDictEntry(c, needle)
		return runtime.Bool{Value: ok}, nil
	case runtime.Set:
		_, ok := c.Lookup(native.DictKey(needle))
		return runtime.Bool{Value: ok}, nil
	case runtime.String:
		s, ok := needle.(runtime.String)
		if !ok {
			return nil, runtime.ClassifiedError{Class: "TypeError", Message: "in: left operand must be a string when the right operand is a string"}
		}
		return runtime.Bool{Value: strings.Contains(c.Value, s.Value)}, nil
	case runtime.Range:
		n, ok := native.IntValueToBigInt(needle)
		if !ok {
			return runtime.Bool{Value: false}, nil
		}
		return runtime.Bool{Value: c.ContainsInt(n)}, nil
	case *runtime.Instance:
		if method, ok, err := e.lookupMethodFor(c.Class, "__contains", needle); err != nil {
			return nil, err
		} else if ok {
			bound := method
			bound.Env = bindMethodEnv(method, c)
			return e.applyFunctionWithThis(bound, []runtime.Value{needle}, c)
		}
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s does not support 'in' (define __contains)", c.TypeName())}
	default:
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("'in' requires a list, dict, set, string, range, or an object with __contains, got %s", container.TypeName())}
	}
}

func (e *Evaluator) evalOperatorMethod(operator string, left runtime.Value, right runtime.Value) (runtime.Value, bool, error) {
	if isComparison(operator) {
		return e.evalComparisonMethod(operator, left, right)
	}
	instance, ok := left.(*runtime.Instance)
	if !ok {
		return nil, false, nil
	}
	name, ok := operatorMethodName(operator)
	if !ok {
		return nil, false, nil
	}
	method, ok, err := e.lookupMethodFor(instance.Class, name, right)
	if !ok || err != nil {
		return nil, ok, err
	}
	value, err := e.applyFunctionWithThis(method, []runtime.Value{right}, instance)
	if err != nil {
		return nil, true, err
	}
	if isComparison(operator) {
		if _, ok := value.(runtime.Bool); !ok {
			return nil, true, fmt.Errorf("%s.%s must return bool", instance.Class.Name, name)
		}
	}
	return value, true, nil
}

// comparisonAttempt is one step in the ordering-dunder resolution
// chain shared (by construction) with the VM's compare: direct dunder,
// then negated inverse on the left, then swapped operands on the right.
type comparisonAttempt struct {
	name   string
	recv   runtime.Value
	arg    runtime.Value
	negate bool
}

func comparisonAttempts(operator string, left, right runtime.Value) []comparisonAttempt {
	switch operator {
	case "<":
		return []comparisonAttempt{{"__lt", left, right, false}, {"__gt", right, left, false}}
	case ">":
		return []comparisonAttempt{{"__gt", left, right, false}, {"__lt", right, left, false}}
	case "<=":
		return []comparisonAttempt{{"__lte", left, right, false}, {"__gt", left, right, true}, {"__lt", right, left, true}}
	case ">=":
		return []comparisonAttempt{{"__gte", left, right, false}, {"__lt", left, right, true}, {"__gt", right, left, true}}
	default:
		return nil
	}
}

func (e *Evaluator) evalComparisonMethod(operator string, left, right runtime.Value) (runtime.Value, bool, error) {
	// Dunder comparison needs an instance receiver on one side; skip
	// the attempt-list allocation for primitive comparisons.
	if _, ok := left.(*runtime.Instance); !ok {
		if _, ok := right.(*runtime.Instance); !ok {
			return nil, false, nil
		}
	}
	for _, at := range comparisonAttempts(operator, left, right) {
		instance, ok := at.recv.(*runtime.Instance)
		if !ok {
			continue
		}
		method, ok, err := e.lookupMethodFor(instance.Class, at.name, at.arg)
		if err != nil {
			return nil, true, err
		}
		if !ok {
			continue
		}
		value, err := e.applyFunctionWithThis(method, []runtime.Value{at.arg}, instance)
		if err != nil {
			return nil, true, err
		}
		result, ok := value.(runtime.Bool)
		if !ok {
			return nil, true, fmt.Errorf("%s.%s must return bool", instance.Class.Name, at.name)
		}
		if at.negate {
			result.Value = !result.Value
		}
		return result, true, nil
	}
	return nil, false, nil
}

func operatorMethodName(operator string) (string, bool) {
	switch operator {
	case "+":
		return "__add", true
	case "-":
		return "__sub", true
	case "*":
		return "__mul", true
	case "/":
		return "__div", true
	case "//":
		return "__intdiv", true
	case "%":
		return "__mod", true
	case "**":
		return "__pow", true
	case "<":
		return "__lt", true
	case "<=":
		return "__lte", true
	case ">":
		return "__gt", true
	case ">=":
		return "__gte", true
	case "&":
		return "__bitand", true
	case "|":
		return "__bitor", true
	case "^":
		return "__bitxor", true
	case "<<":
		return "__lshift", true
	case ">>":
		return "__rshift", true
	default:
		return "", false
	}
}

func (e *Evaluator) valuesEqual(left runtime.Value, right runtime.Value) (bool, error) {
	var guard runtime.EqualityGuard
	return e.valuesEqualIn(left, right, &guard, 0)
}

func (e *Evaluator) valuesEqualIn(left runtime.Value, right runtime.Value, guard *runtime.EqualityGuard, depth int) (bool, error) {
	if depth >= runtime.MaxValueDepth {
		return false, runtime.ErrValueTooDeep
	}
	// Equality with null never consults __eq: a user dunder typed for its own class must not receive null.
	if leftNull, rightNull := runtime.IsNull(left), runtime.IsNull(right); leftNull || rightNull {
		return leftNull && rightNull, nil
	}
	if ev, ok := left.(runtime.EnumVariant); ok {
		rv, ok := right.(runtime.EnumVariant)
		if !ok || !runtime.SameEnumDef(ev.Enum, rv.Enum) || ev.Variant != rv.Variant || len(ev.Fields) != len(rv.Fields) {
			return false, nil
		}
		for i, f := range ev.Fields {
			eq, err := e.valuesEqualIn(f, rv.Fields[i], guard, depth+1)
			if !eq || err != nil {
				return eq, err
			}
		}
		return true, nil
	}
	if instance, ok := left.(*runtime.Instance); ok {
		if method, ok, err := e.lookupMethodFor(instance.Class, "__eq", right); err != nil {
			return false, err
		} else if ok {
			value, err := e.applyFunctionWithThis(method, []runtime.Value{right}, instance)
			if err != nil {
				return false, err
			}
			result, ok := value.(runtime.Bool)
			if !ok {
				return false, fmt.Errorf("%s.__eq must return bool", instance.Class.Name)
			}
			return result.Value, nil
		}
		if runtime.SameReference(instance, right) {
			return true, nil
		}
		other, ok := right.(*runtime.Instance)
		if !ok || !runtime.SameClassDecl(other.Class, instance.Class) {
			return false, nil
		}
		if guard.Seen(instance, other, depth) {
			return true, nil
		}
		if instance.FieldCount() != other.FieldCount() {
			return false, nil
		}
		for name, leftField := range instance.Fields() {
			rightField, ok := other.GetField(name)
			if !ok {
				return false, nil
			}
			equal, err := e.valuesEqualIn(leftField, rightField, guard, depth+1)
			if err != nil {
				return false, err
			}
			if !equal {
				return false, nil
			}
		}
		return true, nil
	}
	// Container recursion routes back through valuesEqual so a nested instance compares exactly as it does at top level (structural, honoring __eq), not by identity.
	if runtime.SameReference(left, right) {
		return true, nil
	}
	switch left.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
		if guard.Seen(left, right, depth) {
			return true, nil
		}
	}
	switch leftValue := left.(type) {
	case *runtime.List:
		rightValue, ok := right.(*runtime.List)
		if !ok {
			return false, nil
		}
		leftItems, rightItems := leftValue.Items(), rightValue.Items()
		if len(leftItems) != len(rightItems) {
			return false, nil
		}
		for i, element := range leftItems {
			equal, err := e.valuesEqualIn(element, rightItems[i], guard, depth+1)
			if err != nil || !equal {
				return equal, err
			}
		}
		return true, nil
	case runtime.Dict:
		rightValue, ok := right.(runtime.Dict)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false, nil
		}
		equal := true
		var iterErr error
		leftValue.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
			other, ok := rightValue.GetEntry(key)
			if !ok {
				equal = false
				return false
			}
			keyEq, err := e.valuesEqualIn(entry.Key, other.Key, guard, depth+1)
			if err != nil {
				iterErr, equal = err, false
				return false
			}
			valEq, err := e.valuesEqualIn(entry.Value, other.Value, guard, depth+1)
			if err != nil {
				iterErr, equal = err, false
				return false
			}
			if !keyEq || !valEq {
				equal = false
				return false
			}
			return true
		})
		return equal, iterErr
	case runtime.Set:
		rightValue, ok := right.(runtime.Set)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false, nil
		}
		for key, entry := range leftValue.All() {
			other, ok := rightValue.Lookup(key)
			if !ok {
				return false, nil
			}
			equal, err := e.valuesEqualIn(entry.Value, other.Value, guard, depth+1)
			if err != nil || !equal {
				return equal, err
			}
		}
		return true, nil
	}
	return primitiveEqual(left, right), nil
}

func primitiveEqual(left runtime.Value, right runtime.Value) bool {
	if eq, both := runtime.NumericValuesEqual(left, right); both {
		return eq
	}
	switch leftValue := left.(type) {
	case *runtime.List:
		rightValue, ok := right.(*runtime.List)
		if !ok {
			return false
		}
		leftItems, rightItems := leftValue.Items(), rightValue.Items()
		if len(leftItems) != len(rightItems) {
			return false
		}
		for i, element := range leftItems {
			if !primitiveEqual(element, rightItems[i]) {
				return false
			}
		}
		return true
	case runtime.Dict:
		rightValue, ok := right.(runtime.Dict)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		equal := true
		leftValue.ForEachEntry(func(key string, entry runtime.DictEntry) bool {
			other, ok := rightValue.GetEntry(key)
			if !ok || !primitiveEqual(entry.Key, other.Key) || !primitiveEqual(entry.Value, other.Value) {
				equal = false
				return false
			}
			return true
		})
		return equal
	case runtime.Set:
		rightValue, ok := right.(runtime.Set)
		if !ok || leftValue.Len() != rightValue.Len() {
			return false
		}
		for key, entry := range leftValue.All() {
			other, ok := rightValue.Lookup(key)
			if !ok || !primitiveEqual(entry.Value, other.Value) {
				return false
			}
		}
		return true
	case *runtime.Instance:
		rightValue, ok := right.(*runtime.Instance)
		return ok && leftValue == rightValue
	}
	eq, _ := runtime.LeafValuesEqual(left, right)
	return eq
}

func evalBoolInfix(operator string, left runtime.Value, right runtime.Value) (runtime.Value, error) {
	l, ok := left.(runtime.Bool)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: "left operand must be bool"}
	}
	r, ok := right.(runtime.Bool)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: "right operand must be bool"}
	}
	switch operator {
	case "&&":
		return runtime.Bool{Value: l.Value && r.Value}, nil
	case "||":
		return runtime.Bool{Value: l.Value || r.Value}, nil
	case "xor":
		return runtime.Bool{Value: l.Value != r.Value}, nil
	default:
		return nil, fmt.Errorf("unsupported bool operator %q", operator)
	}
}

func evalNumericInfix(operator string, left runtime.Value, right runtime.Value) (runtime.Value, error) {
	// Promote SmallInt to Int so the rest of this dispatcher (and
	// the cascading per-type infix paths) only has to handle the
	// big.Int representation. SmallInt arrives here from native
	// integer sources (json parser, csv, etc.) that produce the
	// runtime's interface-inline int. The conversion allocates
	// O(1) big.Int per arithmetic step; the storage benefit of
	// SmallInt at parse-time pays for it as long as the loop body
	// doesn't run arithmetic on every value.
	// Literal ints evaluate as big Int; any operand pair that fits int64 takes the allocation-free path.
	if l, ok := int64Operand(left); ok {
		if r, ok := int64Operand(right); ok {
			if value, handled, err := evalSmallIntInfix(operator, l, r); handled {
				return value, err
			}
		}
	}
	if s, ok := left.(runtime.SmallInt); ok {
		left = runtime.NewInt64(s.Value)
	}
	if s, ok := right.(runtime.SmallInt); ok {
		right = runtime.NewInt64(s.Value)
	}
	if isBitwiseOperator(operator) {
		_, lInt := left.(runtime.Int)
		_, rInt := right.(runtime.Int)
		if !lInt || !rInt {
			return nil, native.UnsupportedOperandsError(operator, left.TypeName(), right.TypeName())
		}
	}
	switch l := left.(type) {
	case runtime.Int:
		switch r := right.(type) {
		case runtime.Int:
			return evalIntInfix(operator, l, r)
		case runtime.Decimal:
			return evalDecimalInfix(operator, intToDecimal(l), r)
		case runtime.Float:
			return evalFloatInfix(operator, intToFloatValue(l), r)
		}
	case runtime.Decimal:
		switch r := right.(type) {
		case runtime.Int:
			return evalDecimalInfix(operator, l, intToDecimal(r))
		case runtime.Decimal:
			return evalDecimalInfix(operator, l, r)
		case runtime.Float:
			return nil, decimalFloatArithError(operator, left, right)
		}
	case runtime.Float:
		switch r := right.(type) {
		case runtime.Float:
			return evalFloatInfix(operator, l, r)
		case runtime.Int:
			return evalFloatInfix(operator, l, intToFloatValue(r))
		case runtime.Decimal:
			return nil, decimalFloatArithError(operator, left, right)
		}
	}
	if result, handled, err := native.BinaryOperatorValue(operator, left, right); handled {
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	return nil, native.UnsupportedOperandsError(operator, left.TypeName(), right.TypeName())
}

func isBitwiseOperator(operator string) bool {
	switch operator {
	case "&", "|", "^", "<<", ">>":
		return true
	}
	return false
}

func intToFloatValue(v runtime.Int) runtime.Float {
	f, _ := runtime.NumericToFloat(v)
	return runtime.Float{Value: f}
}

// decimalFloatArithError reports the one remaining precision wall: arithmetic
// mixing decimal and float, which would silently lose decimal exactness.
func decimalFloatArithError(operator string, left, right runtime.Value) error {
	return runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("cannot mix decimal and float in %s (got %s and %s): cast one side - 'as float' drops decimal exactness, 'as decimal' adopts the float's imprecision", operator, left.TypeName(), right.TypeName())}
}

// evalSmallIntInfix is the allocation-free integer fast path, mirroring
// the VM's smallIntBinary exactly: floor // and %, overflow promotion
// to big Int. Operators it does not cover report handled=false and
// fall through to the big-Int dispatcher.
// castIsIdentity reports a cast to the primitive type the value already has, when no alias or generic binding renames that type here.
func castIsIdentity(value runtime.Value, typ *ast.TypeRef, env *runtime.Environment) bool {
	if typ == nil || typ.Operator != "" || typ.Nullable || typ.ListAlias || len(typ.Arguments) > 0 {
		return false
	}
	switch typ.Name {
	case "int":
		switch value.(type) {
		case runtime.SmallInt, runtime.Int:
		default:
			return false
		}
	case "string":
		if _, ok := value.(runtime.String); !ok {
			return false
		}
	case "bool":
		if _, ok := value.(runtime.Bool); !ok {
			return false
		}
	case "float":
		if _, ok := value.(runtime.Float); !ok {
			return false
		}
	default:
		return false
	}
	if _, aliased := env.GetTypeAlias(typ.Name); aliased {
		return false
	}
	_, bound := env.GetTypeBinding(typ.Name)
	return !bound
}

func int64Operand(v runtime.Value) (int64, bool) {
	switch n := v.(type) {
	case runtime.SmallInt:
		return n.Value, true
	case runtime.Int:
		if n.Value.IsInt64() {
			return n.Value.Int64(), true
		}
	}
	return 0, false
}

func evalSmallIntInfix(operator string, l int64, r int64) (runtime.Value, bool, error) {
	switch operator {
	case "+":
		result := l + r
		if (l^result)&(r^result) < 0 {
			return runtime.Int{Value: new(big.Int).Add(big.NewInt(l), big.NewInt(r))}, true, nil
		}
		return runtime.SmallInt{Value: result}, true, nil
	case "-":
		result := l - r
		if (l^r)&(l^result) < 0 {
			return runtime.Int{Value: new(big.Int).Sub(big.NewInt(l), big.NewInt(r))}, true, nil
		}
		return runtime.SmallInt{Value: result}, true, nil
	case "*":
		result, fits := runtime.MulInt64(l, r)
		if !fits {
			return runtime.Int{Value: new(big.Int).Mul(big.NewInt(l), big.NewInt(r))}, true, nil
		}
		return runtime.SmallInt{Value: result}, true, nil
	case "//":
		if r == 0 {
			return nil, true, fmt.Errorf("integer division by zero")
		}
		if l == math.MinInt64 && r == -1 {
			return runtime.Int{Value: new(big.Int).Neg(big.NewInt(l))}, true, nil
		}
		q := l / r
		rem := l - q*r
		if rem != 0 && ((l < 0) != (r < 0)) {
			q--
		}
		return runtime.SmallInt{Value: q}, true, nil
	case "%":
		if r == 0 {
			return nil, true, fmt.Errorf("modulo by zero")
		}
		m := l % r
		if m != 0 && ((l < 0) != (r < 0)) {
			m += r
		}
		return runtime.SmallInt{Value: m}, true, nil
	case "**":
		if r < 0 {
			return nil, true, fmt.Errorf("exponent must be a non-negative int64")
		}
		if err := native.CheckPowBits(big.NewInt(l), big.NewInt(r)); err != nil {
			return nil, true, err
		}
		result := new(big.Int).Exp(big.NewInt(l), big.NewInt(r), nil)
		if result.IsInt64() {
			return runtime.SmallInt{Value: result.Int64()}, true, nil
		}
		return runtime.Int{Value: result}, true, nil
	}
	return nil, false, nil
}

func evalIntInfix(operator string, left runtime.Int, right runtime.Int) (runtime.Value, error) {
	switch operator {
	case "+":
		return runtime.Int{Value: new(big.Int).Add(left.Value, right.Value)}, nil
	case "-":
		return runtime.Int{Value: new(big.Int).Sub(left.Value, right.Value)}, nil
	case "*":
		return runtime.Int{Value: new(big.Int).Mul(left.Value, right.Value)}, nil
	case "//":
		if right.Value.Sign() == 0 {
			return nil, fmt.Errorf("integer division by zero")
		}
		quotient, _ := intFloorDivMod(left.Value, right.Value)
		return runtime.Int{Value: quotient}, nil
	case "%":
		if right.Value.Sign() == 0 {
			return nil, fmt.Errorf("modulo by zero")
		}
		_, remainder := intFloorDivMod(left.Value, right.Value)
		return runtime.Int{Value: remainder}, nil
	case "/":
		return evalDecimalInfix("/", intToDecimal(left), intToDecimal(right))
	case "**":
		if !right.Value.IsInt64() || right.Value.Sign() < 0 {
			return nil, fmt.Errorf("exponent must be a non-negative int64")
		}
		if err := native.CheckPowBits(left.Value, right.Value); err != nil {
			return nil, err
		}
		return runtime.Int{Value: new(big.Int).Exp(left.Value, big.NewInt(right.Value.Int64()), nil)}, nil
	case "&":
		return runtime.Int{Value: new(big.Int).And(left.Value, right.Value)}, nil
	case "|":
		return runtime.Int{Value: new(big.Int).Or(left.Value, right.Value)}, nil
	case "^":
		return runtime.Int{Value: new(big.Int).Xor(left.Value, right.Value)}, nil
	case "<<":
		if !right.Value.IsUint64() {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("shift amount must be a non-negative int, got %s", right.Value.String())}
		}
		if err := native.CheckShiftBits(left.Value, right.Value); err != nil {
			return nil, err
		}
		return runtime.Int{Value: new(big.Int).Lsh(left.Value, uint(right.Value.Uint64()))}, nil
	case ">>":
		if !right.Value.IsUint64() {
			return nil, runtime.ClassifiedError{Class: "ValueError", Message: fmt.Sprintf("shift amount must be a non-negative int, got %s", right.Value.String())}
		}
		return runtime.Int{Value: new(big.Int).Rsh(left.Value, uint(right.Value.Uint64()))}, nil
	default:
		return nil, fmt.Errorf("unsupported int operator %q", operator)
	}
}

func evalDecimalInfix(operator string, left runtime.Decimal, right runtime.Decimal) (runtime.Value, error) {
	switch operator {
	case "+":
		return runtime.Decimal{Value: new(big.Rat).Add(left.Value, right.Value)}, nil
	case "-":
		return runtime.Decimal{Value: new(big.Rat).Sub(left.Value, right.Value)}, nil
	case "*":
		return runtime.Decimal{Value: new(big.Rat).Mul(left.Value, right.Value)}, nil
	case "/":
		if right.Value.Sign() == 0 {
			return nil, fmt.Errorf("decimal division by zero")
		}
		return runtime.Decimal{Value: new(big.Rat).Quo(left.Value, right.Value)}, nil
	case "//":
		/* Floor division: divide, then floor. Floor toward negative
		 * infinity, not toward zero (`-7 // 2 = -4`, not -3) so the
		 * sign of a non-zero remainder matches the divisor. Mirrors
		 * Python `//` and Geblang's int//int behaviour. The result
		 * is a Decimal with an integer numerator. */
		if right.Value.Sign() == 0 {
			return nil, fmt.Errorf("decimal integer division by zero")
		}
		q := new(big.Rat).Quo(left.Value, right.Value)
		num := new(big.Int).Set(q.Num())
		den := q.Denom()
		floored, _ := new(big.Int).QuoRem(num, den, new(big.Int))
		if q.Sign() < 0 && new(big.Int).Mul(floored, den).Cmp(num) != 0 {
			floored.Sub(floored, big.NewInt(1))
		}
		return runtime.Decimal{Value: new(big.Rat).SetInt(floored)}, nil
	case "%":
		if right.Value.Sign() == 0 {
			return nil, fmt.Errorf("decimal modulo by zero")
		}
		q := new(big.Rat).Quo(left.Value, right.Value)
		num := new(big.Int).Set(q.Num())
		den := q.Denom()
		floored, _ := new(big.Int).QuoRem(num, den, new(big.Int))
		if q.Sign() < 0 && new(big.Int).Mul(floored, den).Cmp(num) != 0 {
			floored.Sub(floored, big.NewInt(1))
		}
		floorRat := new(big.Rat).SetInt(floored)
		product := new(big.Rat).Mul(floorRat, right.Value)
		return runtime.Decimal{Value: new(big.Rat).Sub(left.Value, product)}, nil
	case "**":
		value, err := native.DecimalPow(left.Value, right.Value)
		if err != nil {
			return nil, err
		}
		return runtime.Decimal{Value: value}, nil
	default:
		return nil, fmt.Errorf("unsupported decimal operator %q", operator)
	}
}

func evalFloatInfix(operator string, left runtime.Float, right runtime.Float) (runtime.Value, error) {
	switch operator {
	case "+":
		return runtime.Float{Value: left.Value + right.Value}, nil
	case "-":
		return runtime.Float{Value: left.Value - right.Value}, nil
	case "*":
		return runtime.Float{Value: left.Value * right.Value}, nil
	case "/":
		return runtime.Float{Value: left.Value / right.Value}, nil
	case "//":
		if right.Value == 0 {
			return nil, fmt.Errorf("float division by zero")
		}
		return runtime.Float{Value: math.Floor(left.Value / right.Value)}, nil
	case "%":
		if right.Value == 0 {
			return nil, fmt.Errorf("float modulo by zero")
		}
		return runtime.Float{Value: left.Value - math.Floor(left.Value/right.Value)*right.Value}, nil
	case "**":
		return runtime.Float{Value: math.Pow(left.Value, right.Value)}, nil
	default:
		return nil, fmt.Errorf("unsupported float operator %q", operator)
	}
}

func evalComparison(operator string, left runtime.Value, right runtime.Value) (runtime.Value, error) {
	if result, handled, err := native.BinaryOperatorValue(operator, left, right); handled {
		if err != nil {
			return nil, err
		}
		return result, nil
	}
	cmp, err := compareValues(left, right)
	if err != nil {
		return nil, err
	}
	switch operator {
	case "<":
		return runtime.Bool{Value: cmp < 0}, nil
	case "<=":
		return runtime.Bool{Value: cmp <= 0}, nil
	case ">":
		return runtime.Bool{Value: cmp > 0}, nil
	case ">=":
		return runtime.Bool{Value: cmp >= 0}, nil
	default:
		return nil, fmt.Errorf("unsupported comparison operator %q", operator)
	}
}

func (e *Evaluator) callValue(fn runtime.Value, args []runtime.Value) (runtime.Value, error) {
	if e.hofCallLine != 0 {
		// Stamp the callback frame with the HOF call site; reset for the body so an inner callback does not inherit it, restore for the next element.
		e.currentLine = e.hofCallLine
		saved := e.hofCallLine
		e.hofCallLine = 0
		defer func() { e.hofCallLine = saved }()
	}
	switch f := fn.(type) {
	case runtime.Function:
		return e.applyFunction(f, args)
	case runtime.OverloadedFunction:
		chosen, err := selectOverload(f.Name, f.Overloads, args)
		if err != nil {
			return nil, err
		}
		return e.applyFunction(chosen, args)
	case runtime.DecoratorTarget:
		if f.Callable != nil {
			return e.callValue(f.Callable, args)
		}
		return nil, fmt.Errorf("reflect target is not callable")
	case *runtime.Instance:
		method, ok, err := e.lookupMethodFor(f.Class, "__invoke", args...)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, fmt.Errorf("value is not callable")
		}
		return e.applyFunctionWithThis(method, args, f)
	default:
		return nil, fmt.Errorf("value is not callable")
	}
}

func (e *Evaluator) compareValues(left runtime.Value, right runtime.Value) (int, error) {
	return compareValues(left, right)
}

// compareForOrdering orders two values for sorting and min/max-style operations: instances through their ordering dunders, as the < operator would, anything else by the shared value ordering.
func (e *Evaluator) compareForOrdering(left runtime.Value, right runtime.Value) (int, error) {
	_, leftInstance := left.(*runtime.Instance)
	_, rightInstance := right.(*runtime.Instance)
	if !leftInstance && !rightInstance {
		return compareValues(left, right)
	}
	for _, pair := range [][2]runtime.Value{{left, right}, {right, left}} {
		value, handled, err := e.evalComparisonMethod("<", pair[0], pair[1])
		if err != nil {
			return 0, err
		}
		if !handled {
			return 0, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("cannot compare %s and %s", left.TypeName(), right.TypeName())}
		}
		if b, ok := value.(runtime.Bool); ok && b.Value {
			if pair[0] == left {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, nil
}

func compareValues(left runtime.Value, right runtime.Value) (int, error) {
	// Delegate to the shared kernel so ordering matches the bytecode VM exactly
	// (one source of truth for numeric/string comparison across backends).
	return native.NumericCompare(left, right)
}

func intToDecimal(value runtime.Int) runtime.Decimal {
	return runtime.Decimal{Value: new(big.Rat).SetInt(value.Value)}
}

func intFloorDivMod(left *big.Int, right *big.Int) (*big.Int, *big.Int) {
	quotient := new(big.Int)
	remainder := new(big.Int)
	quotient.QuoRem(left, right, remainder)
	if remainder.Sign() != 0 && ((left.Sign() < 0) != (right.Sign() < 0)) {
		quotient.Sub(quotient, big.NewInt(1))
		remainder.Add(remainder, right)
	}
	return quotient, remainder
}

func isComparison(operator string) bool {
	return operator == "<" || operator == "<=" || operator == ">" || operator == ">="
}

func indexInt(value runtime.Value) (int, error) {
	if small, ok := value.(runtime.SmallInt); ok {
		return int(small.Value), nil
	}
	intValue, ok := value.(runtime.Int)
	if !ok {
		return 0, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("index must be int, got %s", value.TypeName())}
	}
	if !intValue.Value.IsInt64() {
		return 0, runtime.ClassifiedError{Class: "ValueError", Message: "index is out of range"}
	}
	return int(intValue.Value.Int64()), nil
}

func listElement(value *runtime.List, i int) (runtime.Value, error) {
	if i < 0 {
		i = value.Len() + i
	}
	element, ok := value.At(i)
	if !ok {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "list index out of range"}
	}
	return element, nil
}

func stringElement(value runtime.String, i int) (runtime.Value, error) {
	ri := runtime.StringRuneInfo(value.Value)
	n := ri.RuneCount(value.Value)
	if i < 0 {
		i = n + i
	}
	if i < 0 || i >= n {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "string index out of range"}
	}
	return ri.RuneValueAt(value.Value, i), nil
}

func bytesElement(value runtime.Bytes, i int) (runtime.Value, error) {
	if i < 0 {
		i = len(value.Value) + i
	}
	if i < 0 || i >= len(value.Value) {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "bytes index out of range"}
	}
	return runtime.NewInt64(int64(value.Value[i])), nil
}

// evalCatalogNamedArguments binds a named-argument call on a primitive or Go-backed class receiver by its catalog signature; bound is false when there is nothing to bind.
func (e *Evaluator) evalCatalogNamedArguments(receiver runtime.Value, name string, call *ast.CallExpression, env *runtime.Environment) (args []runtime.Value, bound bool, err error) {
	hasNamed := false
	for _, arg := range call.Arguments {
		if arg.Spread || arg.Hole {
			return nil, false, nil
		}
		hasNamed = hasNamed || arg.Name != nil
	}
	if !hasNamed {
		return nil, false, nil
	}
	names := make([]string, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			names[i] = arg.Name.Value
		}
	}
	sources, found, bindErr := native.BindReceiverCall(receiver, name, native.ArgNames(names, len(names)))
	if !found {
		return nil, false, nil
	}
	values := make([]runtime.Value, len(call.Arguments))
	for i, arg := range call.Arguments {
		if values[i], err = e.evalExpression(arg.Value, env); err != nil {
			return nil, true, err
		}
	}
	if bindErr != nil {
		return nil, true, bindErr
	}
	return native.ApplyArgSources(sources, values), true, nil
}

// instanceofTarget evaluates `left instanceof typeName`; match type patterns share it.
func (e *Evaluator) instanceofTarget(left runtime.Value, typeName string, env *runtime.Environment) (runtime.Value, error) {
	if result, decided := instanceofDecided(left, &typeName); decided {
		return result, nil
	}
	typeName = typealias.ExpandString(typeName, e.typeAliasLookup(env))
	if result, decided := instanceofDecided(left, &typeName); decided {
		return result, nil
	}
	if bound, ok := env.GetTypeBinding(typeName); ok && bound != "" {
		if matched, handled := runtime.InstanceofBinding(left, bound); handled {
			return runtime.Bool{Value: matched}, nil
		}
		return runtime.Bool{Value: e.instanceofCanonical(left, bound)}, nil
	}
	if strings.ContainsAny(typeName, "<|&[") {
		if ref, ok := parsedBoundTypeRef(typeName); ok {
			bindings := map[string]string{}
			collectEnvBindings(ref, env, bindings)
			if len(bindings) > 0 {
				canonical := typealias.Qualified(e.resolveTypeRef(substituteEnvBindings(ref, env), env)).String()
				return runtime.Bool{Value: e.instanceofCanonical(left, canonical)}, nil
			}
		}
		if matched, handled := e.nominalCollectionInstanceof(left, typeName, env); handled {
			return runtime.Bool{Value: matched}, nil
		}
		if base, args, isGeneric := splitGenericTypeName(typeName); isGeneric {
			resolvedAny := false
			if ref, ok := parsedBoundTypeRef(base); ok {
				if canonical := e.resolveTypeRef(ref, env).CanonicalName; canonical != "" && !strings.EqualFold(simpleTypeName(canonical), simpleTypeName(base)) {
					base, resolvedAny = canonical, true
				}
			}
			for i, arg := range args {
				if ref, ok := parsedBoundTypeRef(arg); ok {
					qualified := typealias.Qualified(e.resolveTypeRef(ref, env)).String()
					resolvedAny = resolvedAny || qualified != arg
					args[i] = qualified
				}
			}
			if module, name, ok := e.typeIdentity(base, env); ok {
				if matched, handled := matchesParameterized(left, module, name, args); handled {
					return runtime.Bool{Value: matched}, nil
				}
			}
			if resolvedAny {
				typeName = base + "<" + strings.Join(args, ",") + ">"
			}
		}
	}
	if unbound, ok := e.unboundClassTypeParamTarget(typeName, env); ok {
		switch unbound {
		case "any":
			return runtime.Bool{Value: !runtime.IsNull(left)}, nil
		case "?any":
			return runtime.Bool{Value: true}, nil
		}
		typeName = unbound
	}
	if result, decided := instanceofDecided(left, &typeName); decided {
		return result, nil
	}
	typeName = runtime.ExpandListAliasTypeName(typeName)
	if result, handled := e.instanceofExact(left, typeName, env); handled {
		return runtime.Bool{Value: result}, nil
	}
	return runtime.Bool{Value: e.valueMatchesType(left, typeName)}, nil
}

// nominalCollectionInstanceof decides a union or intersection arm by arm, and a collection of class elements by module identity.
func (e *Evaluator) nominalCollectionInstanceof(value runtime.Value, typeName string, env *runtime.Environment) (bool, bool) {
	ref, ok := parsedBoundTypeRef(typeName)
	if !ok {
		return false, false
	}
	if ref.Operator != "" && !ref.Nullable {
		arms, union := splitTopLevelUnion(typeName)
		if !union {
			if arms, ok = runtime.SplitTopLevelIntersection(typeName); !ok {
				return false, false
			}
		}
		for _, arm := range arms {
			result, err := e.instanceofTarget(value, arm, env)
			if err != nil {
				return false, false
			}
			if matched, _ := result.(runtime.Bool); matched.Value == union {
				return union, true
			}
		}
		return !union, true
	}
	if !runtime.NominalCollectionTarget(ref) {
		return false, false
	}
	pinned, ok := runtime.PinNominalLeaves(ref, func(name string) (string, bool) {
		canonical := e.resolveTypeRef(&ast.TypeRef{Name: name}, env).CanonicalName
		return canonical, canonical != ""
	})
	if !ok {
		return false, false
	}
	return runtime.CollectionInstanceof(value, pinned, evalSignatureCheck), true
}

// instanceofCanonical decides instanceof against a target spelled with bound type arguments, reading each class name module-canonically as the VM does.
func (e *Evaluator) instanceofCanonical(value runtime.Value, target string) bool {
	target, result, decided := runtime.InstanceofNullable(value, target)
	if decided {
		return result
	}
	target = runtime.ExpandListAliasTypeName(target)
	if arms, ok := splitTopLevelUnion(target); ok {
		for _, arm := range arms {
			if e.instanceofCanonical(value, arm) {
				return true
			}
		}
		return false
	}
	if members, ok := runtime.SplitTopLevelIntersection(target); ok {
		for _, member := range members {
			if !e.instanceofCanonical(value, member) {
				return false
			}
		}
		return true
	}
	if matched, handled := runtime.InstanceofBinding(value, target); handled {
		return matched
	}
	if ref, ok := parsedBoundTypeRef(target); ok && runtime.NominalCollectionTarget(ref) {
		return runtime.CollectionInstanceof(value, runtime.CanonicalBindingRef(ref), evalSignatureCheck)
	}
	base, args, isGeneric := splitGenericTypeName(target)
	if isGeneric && !runtime.IsBuiltinTypeName(base) {
		module, name := runtime.SplitCanonicalTypeName(base)
		if matched, handled := matchesParameterized(value, module, name, args); handled {
			return matched
		}
	}
	if !isGeneric && canonicalNominalArg(target) && !runtime.IsLanguageTypeName(target) {
		if module, _ := runtime.SplitCanonicalTypeName(target); !native.IsNativeModule(module) {
			return false
		}
	}
	if !isGeneric || len(runtime.CollectionElementTypes(value)) >= len(args) || !slices.ContainsFunc(args, canonicalNominalArg) {
		return e.valueMatchesType(value, target)
	}
	element := func(v runtime.Value, want string) bool {
		if canonicalNominalArg(want) {
			return e.instanceofCanonical(v, want)
		}
		return valueMatchesTarget(v, want)
	}
	switch v := value.(type) {
	case *runtime.List:
		if base != "list" || len(args) != 1 {
			return false
		}
		for _, elem := range v.Items() {
			if !element(elem, args[0]) {
				return false
			}
		}
		return true
	case runtime.Set:
		if base != "set" || len(args) != 1 {
			return false
		}
		for _, entry := range v.All() {
			if !element(entry.Value, args[0]) {
				return false
			}
		}
		return true
	case runtime.Dict:
		if base != "dict" || len(args) != 2 {
			return false
		}
		matched := true
		v.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
			matched = element(entry.Key, args[0]) && element(entry.Value, args[1])
			return matched
		})
		return matched
	}
	return e.valueMatchesType(value, target)
}

// canonicalNominalArg reports a type argument naming a class, or a parameterized type, which instanceofCanonical decides itself.
func canonicalNominalArg(arg string) bool {
	arg = strings.TrimPrefix(strings.TrimSpace(arg), "?")
	return strings.Contains(arg, "<") || (arg != "" && !runtime.IsBuiltinTypeName(arg) && !strings.ContainsAny(arg, "|&["))
}
