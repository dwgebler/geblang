package bytecode

import (
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

type VM struct {
	chunk      Chunk
	stdout     io.Writer
	stderr     io.Writer
	stack      []runtime.VMValue
	globals    []runtime.VMValue
	curGlobals []runtime.VMValue // always aliases globals; future: per-module slice on cross-module frames
	// globalsMu guards bulk operations on the globals slice used by the
	// wrap-bridge: setGlobal writes and the snapshot-in / per-slot
	// write-back done when a wrapped callable fires on a different
	// goroutine than the parent. Per-instruction OpGetGlobal stays
	// lock-free; the bridge boundary is the only race surface the
	// detector flags.
	globalsMu sync.Mutex
	// decoratorMu guards decorator-map writes against workers copying this VM's live decorator state.
	decoratorMu sync.Mutex
	// pendingDecorations holds top-level functions whose source-order decorators have not run yet.
	pendingDecorations map[int64]bool
	// decoratorSnapshot caches the live decorator state handed to workers; any decorator-map write clears it.
	decoratorSnapshot *FunctionDecoratorState
	// ifaceSnapshot caches the interface-default tables handed to workers; decoratorMu guards it with the tables.
	ifaceSnapshot *InterfaceFallbackState
	// dirtyGlobals tracks which global slots a sub-VM has written so the
	// wrap-bridge write-back can copy only the touched slots back to the
	// parent rather than slicecopying the entire backing array (which
	// races the parent's lock-free OpGetGlobal on unrelated slots).
	dirtyGlobals []bool
	// dirtySlots lists the slots set in dirtyGlobals, so write-back and reset
	// touch only the written slots instead of scanning every global.
	dirtySlots []int
	// persistGlobals makes the lock-free setGlobal fast path record dirty slots so a loader worker's module-global writes can be written back (cross-module module-global persistence).
	persistGlobals bool
	globalsOwner   *VM
	// activation changes when a VM's call ends or it is reset, so a late write-back can tell its target has moved on.
	activation      atomic.Uint64
	writeBackChain  []globalsTarget
	isolatedGlobals bool
	// retired is where late callbacks of this finished worker keep module state; guarded by globalsMu.
	retired *writeBackTargets
	// Cached bound-method closures re-registered every reset; taking the bound method per call allocates.
	instanceInvokerFn   native.InstanceInvokerFunc
	classDeserializerFn native.ClassDeserializerFunc
	signatureFits       runtime.SignatureCheck
	intWidenTargets     map[string]string
	// classFieldsCache memoises conversion field metadata per "module.Class"; chunks are immutable once loaded.
	classFieldsCache map[string][]native.ClassFieldInfo
	conversionTypes  map[string]conversionType
	// rowMapMu serializes db row-mapper metadata reads, which arrive from any goroutine running a db call.
	rowMapMu    sync.Mutex
	rowMapCache sync.Map
	// bridgeActive is set once a wrap-bridge worker is, or could become,
	// alive against this VM's globals. While false, setGlobalVM /
	// setGlobal can write without taking globalsMu because no concurrent
	// reader/writer of vm.globals exists. Set monotonically: once true,
	// stays true for the VM's lifetime. The single-goroutine hot path
	// (numeric_loop) never bridges, so it stays lock-free.
	bridgeActive atomic.Bool
	// escapedRefs counts vm-capturing closures handed out during a run
	// (method wrappers, stateful-native bridges, lazy generators). A
	// wrapper VM is only recycled when none escaped.
	escapedRefs atomic.Int32
	// globalsStamp names the exact globals contents (0 = unknown, reset by every write) so a pooled VM holding the same stamp can skip recopying them.
	globalsStamp uint64
	// callMapsShared marks decoratedFuncs/decoratedClasses/rawFunctionCalls/interface maps as possibly aliased by another VM.
	callMapsShared atomic.Bool
	// constantsExtra holds wrapper-call values addressed as constants at
	// indices >= len(chunk.Constants), so the constant pool stays shared.
	constantsExtra []runtime.Value
	// wrapperArgPrefix counts the leading constants that are a wrapper call's arguments.
	wrapperArgPrefix int
	// wrapperBase is the module code a wrapper VM's shared instructions extend.
	wrapperBase []Instruction
	// wrapperTail is this call's sequence, run by OpWrapperTail so the instructions stay shared.
	wrapperTail []Instruction
	// isolationScope is the isolated request this VM runs inside, whose private module state it reads and writes.
	isolationScope *IsolationScope
	// requestCopy marks a VM that only holds a request's copy of a module's globals and never runs.
	requestCopy bool
	localsStack []runtime.VMValue
	// High-water marks of stack, localsStack and frames since the last
	// resetForReuse: slots above them were never written, so a pooled VM's
	// reset clears only up to them instead of each slice's whole capacity.
	stackHigh      int
	localsHigh     int
	framesHigh     int
	currentFrameBP int
	frames         []callFrame
	maxCallDepth   atomic.Int64
	// depthBase counts the frames of the suspended VMs whose synchronous call this run continues; atomic because a closure bridged from another goroutine reads it.
	depthBase         atomic.Int64
	defers            [][]deferredAction
	exceptionHandlers []exceptionHandler
	pendingThrow      *runtime.Error
	// pendingExit marks pendingThrow as a sys.exit unwinding through a finally or with cleanup.
	pendingExit     bool
	pendingExitCode int
	curMod          *ModuleContext
	moduleLoader    ModuleLoader
	moduleName      string
	// holdsLoadLock marks a VM running a module body under the loader's load lock on this goroutine.
	holdsLoadLock bool
	// methodPatchPushed marks that a test.patch replacement left its result where the callee's frame would have returned it.
	methodPatchPushed bool
	// reentry* implement goid-free same-call-chain re-entry detection for the module loader: reentryHost links a borrowed worker to the worker that borrowed it (nil for roots), reentryActive marks a worker borrowed and executing for a module, reentryDepth balances nested reuse before release.
	reentryHost   *VM
	reentryActive bool
	reentryDepth  int
	reentrySaved  []forwardState
	// profileTick is the profiling tick this VM last sampled at; profileParent is the worker that invoked this one on the same goroutine (the reentry host, or a method wrapper's invoker), read only by the profiler.
	profileTick     uint64
	profileRootTick uint64
	profileParent   *VM
	modulePaths     []string
	statefulNative  StatefulNativeCaller
	classIndex      map[string]int
	natives         *native.Registry
	// nil entries fall through to evalNativeCall (statefuls / errors.is).
	nativeCache       []native.Function
	nativeCacheGen    uint64
	syncMode          bool // when true, async functions are called synchronously
	decoratedFuncs    map[int64]runtime.Value
	decoratedClasses  map[int64]runtime.Value
	decoratorsApplied bool
	// classDeclTracking enables the declared-before-use class check on VMs that can observe a module top level still running.
	classDeclTracking bool
	// decoratingClasses holds classes whose decorators are running; the class name binds only afterwards, as on the evaluator.
	decoratingClasses    map[int64]bool
	applyingDecorators   bool
	rawFunctionCalls     map[int64]bool
	methodReceiverFuncs  map[int64]bool
	interfaceFallbacks   map[int64]map[string]crossModuleDefault
	interfaceExtraFields map[int64][]extraField
	constructPlans       []*constructPlan
	constructPlansLoader ModuleLoader
	constructPlansModule string
	forwardThis          runtime.Value
	forwardOwner         receiverOwner
	generatorExecution   bool
	generatorPipe        *runtime.GeneratorPipe
	generatorRoot        bool
	generatorOwner       *VM
	openGenerators       []openGenerator
	unwindLine           int32
	exitLine             int32
	typeSpecCache        map[string]vmTypeSpec
	nominalIDs           map[string]nominalID
	canonicalNames       bool
	identityTags         map[string][]string
	canonicalTypeCache   map[typeAliasKey]string
	castTypeRefs         map[string]*ast.TypeRef
	castUnqualified      map[*ast.TypeRef]bool
	signatureTypeRefs    map[signatureRefKey]*ast.TypeRef
	collectionTypeRefs   map[typeAliasKey]*ast.TypeRef
	instanceofTargets    map[typeAliasKey]*ast.TypeRef
	typeAliasCache       map[typeAliasKey]typeAliasEntry
	typeAssertSpecs      typeAssertTable
	callArgsFree         [][]runtime.Value
	// pendingTypeBindings carries an inherited type-binding map from a
	// closure callsite into the next startFunctionWithValidation call.
	// startFunctionWithBindings sets it; startFunctionWithValidation
	// reads it during arg validation and again when planting the
	// frame's type bindings, then leaves it for the caller to clear.
	pendingTypeBindings map[string]string
	// pendingCallTypeArgs carries positional explicit `<TypeArgs>` from
	// OpPlantCallTypeArgs into the immediately following OpMethodCall,
	// which consumes (or drops) them at entry.
	pendingCallTypeArgs []string
	pendingLiteralArgs  []bool
	typeArgHandoff      []string
	// literalHandoff carries a cross-module call's int-literal mask to the callee's home VM (see AdoptLiteralArgs).
	literalHandoff []bool
	// staticLabelHandoff names the class an inherited static was called on, for the declaring module's overload errors.
	staticLabelHandoff string
	pendingStaticLabel string
	fieldTypes         map[fieldTypeKey]*fieldTypeList
	fieldTypesClass    *runtime.Class
	fieldTypesFields   *fieldTypeList
	// destructibleInstances tracks instances of classes that declare
	// `func ~ClassName()`. The sweep in Cleanup() invokes their
	// destructors in reverse-creation order. `del x` removes the
	// corresponding entry and fires the destructor immediately.
	destructibleInstances []*runtime.Instance
	// destructMu, when non-nil, guards destructibleInstances so a caller==nil cross-module adoption from another goroutine is race-free; nil (lock-free) on transient worker VMs.
	destructMu *sync.Mutex
	// nameLowerCache memoises strings.ToLower(name) by chunk-constant
	// index. Method names recur every call in a tight loop and the
	// dispatch path needs the lowercased form to look up entries in
	// the ClassInfo.Methods map (which the compiler stores
	// case-insensitively). Hit on a 500k-call benchmark: ~6% wall.
	nameLowerCache []string
	// classInfoNameCache memoises classInfo by the runtime
	// instance.Class.Name. The map lookup itself is small, but the
	// `strings.ToLower(name)` inside vm.classInfo runs once per call
	// in the dispatch loop - cache the resolved ClassInfo so the
	// hot path is a single direct read.
	classInfoNameCache map[string]*ClassInfo
	// fieldDecoratorFree caches classes whose whole local chain declares no field decorators.
	fieldDecoratorFree map[string]bool
	typeRefSpecs       map[*ast.TypeRef]vmTypeSpec
	reflectFieldsCache map[string]*runtime.List
	strAppend          runtime.StringAppender
	// methodLookupCache is a single-slot cache for the most-recent
	// `lookupMethodLower` result. A tight loop calling one method on
	// one class - the class_dispatch benchmark's
	// `Counter.step` x 50k - hits this on every call after the first
	// and skips the `classInfo.Methods` map access entirely. The
	// cache uses pointer-equality on the indices slice to detect
	// hits without copying.
	methodLookupClass    string
	methodLookupName     string
	methodLookupIndices  []int64
	methodLookupValid    bool
	methodSites          *methodSiteCache
	leanSites            *leanSiteCache
	primitiveSites       *primitiveSiteCache
	guardSites           *guardSiteCache
	fieldWriteSites      *fieldWriteSiteCache
	fieldReadSites       *fieldReadSiteCache
	instanceofMemo       instanceofMemo
	hostedMethods        *hostedMethodCache
	fieldLookupClass     *runtime.Class
	fieldLookupName      string
	fieldLookupOnClass   bool
	fieldLookupHasGetMag bool
	fieldLookupHasSetMag bool
	fieldLookupValid     bool
	// Re-entry knobs used by callBytecodeInline to host a nested
	// function invocation on the same VM without rebuilding the chunk.
	runEntryIP         int
	runInlineExitDepth int // -1 = top-level (exit on OpReturn with frames==0); >=0 = inline (exit when frames drops to this)
	// traceFrameBaseline is the first frame index a stack-trace snapshot may include; set only by cross-module worker re-entry runs so an outer suspended run's frames on the same shared worker don't leak, unlike native-callback inline runs whose caller frames belong to the same chain.
	traceFrameBaseline int
	// nativeCallLine is the source line of the native call currently dispatching, so a VM re-entry from a native (the test runner) can attribute the top-level frame to that call site.
	nativeCallLine int
	// hofCallLine is the call-site line of the primitive HOF currently dispatching, stamped onto the inline callback frame so the caller frame's trace line is the HOF call site, not line 0.
	hofCallLine int
	// runHandlerBaseline is the exception-handler count owned by enclosing executions; a nested direct run (incl. a shared-worker re-entry) must not unwind into handlers below it - a throw with none above propagates out.
	runHandlerBaseline int
	// runDeferBaseline is the deferred-group count owned by enclosing executions; an uncaught throw propagating out of this run runs its own frames' defers down to here, not the enclosing run's.
	runDeferBaseline   int
	runSuppressCleanup bool
	// boundArgs is nil while a bound call is using it, so a nested call allocates its own.
	boundArgs []runtime.Value
	// Tracks whether Run() is currently executing the dispatch loop on
	// this goroutine. callBytecodeInline relies on this being true so
	// that native callbacks fired from a different goroutine (e.g. a
	// stateful native module's async hook) take the runWrapper path
	// instead of mutating shared state.
	inDispatchLoop bool
	// False when chunk has no decorators/async/generators; lets
	// vm.call skip the three per-call probes for those features.
	requiresCallSitePolymorphism bool
	// frameLabels renames a function while it runs as an interface default for another module's implementer.
	frameLabels map[string]string
	// adoptedStamp names the contents globals were last adopted from, kept while this VM writes them.
	adoptedStamp uint64
	leases       []moduleLease
	importSites  *importSiteCache
	leaseSites   *leaseSiteCache
	memberSites  *importMemberCache
	// traceHost is the suspended caller VM whose frames continue this run's trace, entered from it at traceHostLine.
	traceHost        *VM
	traceHostLine    int
	traceHostOwned   bool
	pendingTraceHost *VM
	// wrapperDepth and linkedChildren count runs suspended on this VM, so a loader call naming it may come from one of them.
	wrapperDepth   atomic.Int32
	linkedChildren int
	// directEntryLine is the caller's line for the next direct run entered without a call instruction.
	directEntryLine int
	// inPlaceEntry marks the next direct run as entered on its own caller, whose frames are its trace's callers.
	inPlaceEntry bool
	// inlineFault is the trace head of the last fault out of runInline, which already holds this VM's callers.
	inlineFault *runtime.StackFrame
	// traceRoot marks the program's entry VM, whose frames end every complete trace.
	traceRoot bool
	// detachedID names the task or generator body this VM runs, for rethrow tracking.
	detachedID uint64
	// runBody is the body of the VM whose call entered the current run, read without walking other goroutines' VMs.
	runBody uint64
	// callSiteLine is the line of the call opcode currently dispatching, read by a worker entered from it.
	callSiteLine int
	// traceHostDecorated names the decorated call whose wrapper this run entered from traceHost.
	traceHostDecorated string
	// decoratedCall names the decorated call whose wrapper the next callable dispatch here enters.
	decoratedCall string
	exportSites   *exportReadCache
	castSites     *castSiteCache
	// importsPending counts the leading imports still to run before importsLoaded fires.
	importsPending int
	importsLoaded  func()
}

// scopedHandlerLoader runs a cross-module isolated handler with an explicit native caller for its request scope.
type scopedHandlerLoader interface {
	CallModuleHandlerIsolatedScoped(fn runtime.Value, module string, args []runtime.Value, caller *VM, native StatefulNativeCaller) (runtime.Value, error)
}

// heldLockModuleLoader loads a nested import for a VM already running under the loader's load lock, skipping the owner lookup.
type heldLockModuleLoader interface {
	LoadModuleHeld(canonical string, alias string) (*runtime.Module, error)
}

type ModuleLoader interface {
	LoadModule(canonical string, alias string) (*runtime.Module, error)
	CallModuleFunction(function runtime.BytecodeFunction, args []runtime.Value, caller *VM) (runtime.Value, error)
	CallModuleClosure(closure runtime.BytecodeClosure, args []runtime.Value, caller *VM) (runtime.Value, error)
	// CallModuleHandlerIsolated runs a cross-module server handler (function or closure) on its home module's VM with per-request isolation, the same isolation a same-module handler gets, so handler state is not shared across requests.
	CallModuleHandlerIsolated(fn runtime.Value, module string, args []runtime.Value, caller *VM) (runtime.Value, error)
	// ConstructModuleClass constructs class in its home chunk. typeArgs
	// carries the call site's positional explicit `<TypeArgs>` (nil when
	// none); the home VM zips them against the class's type parameters.
	ConstructModuleClass(class runtime.BytecodeClass, args []runtime.Value, typeArgs []string, caller *VM) (runtime.Value, error)
	// ModuleChunk returns a loaded module's chunk, so a caller can read a cross-module parent's class metadata.
	ModuleChunk(module string) (*Chunk, bool)
	// RunModuleTestClass runs test.run for a class on its home module's VM, where its class index is valid.
	RunModuleTestClass(class runtime.BytecodeClass, tagFilter []string, methodFilter []string, nameFilter []string, caller *VM) (runtime.Value, error)
	// ConstructModuleClassNamed selects the constructor overload and orders named/positional args in the class's home chunk (names[i] pairs with args[i], "" for positional).
	ConstructModuleClassNamed(class runtime.BytecodeClass, args []runtime.Value, names []string, typeArgs []string, caller *VM) (runtime.Value, error)
	// CallModuleOverloaded selects a positional overload of an exported overload set in its home chunk and calls it; displayName is the call-site-qualified name for selection errors.
	CallModuleOverloaded(module string, indices []int64, displayName string, args []runtime.Value, caller *VM) (runtime.Value, error)
	// CallModuleOverloadedNamed orders named/positional args and selects a matching overload of an exported overload set in its home chunk, then calls it.
	CallModuleOverloadedNamed(module string, indices []int64, displayName string, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	CallModuleStaticMethod(class runtime.BytecodeClass, methodName string, args []runtime.Value, caller *VM) (runtime.Value, error)
	CallModuleMethod(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, caller *VM) (runtime.Value, error)
	// CallModuleMethodFrom is CallModuleMethod for a data-only method wrapper (no caller), naming the invoking worker for the profiler only.
	CallModuleMethodFrom(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, invoker *VM) (runtime.Value, error)
	// CallModuleMethodNamed dispatches a cross-module instance method with named-argument metadata, binding names in the home chunk so declared defaults engage.
	CallModuleMethodNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// CallModuleMethodValue dispatches a bound method/static value pinned to funcIndex (first overload) on its home worker; instance is the receiver, nil for a static. Applies the decorator wrapper with the receiver bound.
	CallModuleMethodValue(module string, funcIndex int64, instance *runtime.Instance, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// CallModuleMethodValueAs is CallModuleMethodValue labelling the function's frames and errors with receiverClass (an inherited interface default).
	CallModuleMethodValueAs(module string, funcIndex int64, receiverClass string, instance *runtime.Instance, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// ResolveMethodValue finds className's method or inherited interface default in its home module, following parents across modules.
	ResolveMethodValue(module, className, name string, caller *VM) (runtime.BytecodeFunction, bool)
	// CallModuleDestructor fires a cross-module instance's `func ~Class()` in its home chunk on a home worker; caller adopts any destructibles the destructor builds (re-drain).
	CallModuleDestructor(module string, className string, instance *runtime.Instance, caller *VM) error
	// ModuleMethodParamNames exposes a cross-module method's declared
	// parameter names so dict spread can order named args at the call site.
	ModuleMethodParamNames(module string, className string, methodName string) ([]string, error)
	// ModuleOwnMethodInfos returns the overloads of a method a class in another module declares itself, without its parents'.
	ModuleOwnMethodInfos(module string, className string, methodName string) ([]FunctionInfo, error)
	// ModuleFunctionParamNames exposes a cross-module free function's declared parameter names so named args can be ordered at the call site.
	ModuleFunctionParamNames(module string, index int64) ([]string, error)
	// OrderModuleFunctionNamedArgs binds named args to a cross-module function's parameters in its home chunk, filling the declared default of any skipped parameter (a default is a home-chunk constant).
	OrderModuleFunctionNamedArgs(module string, index int64, paramOffset int, args []runtime.Value, names []string, caller *VM) ([]runtime.Value, error)
	// ModuleFunctionInfo exposes a cross-module function's declaration, whose index refers to its home chunk.
	ModuleFunctionInfo(module string, index int64) (FunctionInfo, error)
	// DecoratedLocation reports where the value a decorator put in place of the declaration at line:column of module was defined.
	DecoratedLocation(module string, line, column int64, caller *VM) (string, int64, int64, bool)
	// CallModuleStaticMethodNamed calls a static method of a class in another module, binding named arguments against its home signature.
	CallModuleStaticMethodNamed(class runtime.BytecodeClass, methodName string, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// ApplyModuleFieldDecorators runs a field's write-barrier decorators in the home module of className, for an assignment made elsewhere.
	ApplyModuleFieldDecorators(module string, className string, field string, value runtime.Value, caller *VM) (runtime.Value, error)
	// ModuleConstructorParamNames exposes the union of a cross-module class's constructor parameter names so dict spread can drop unknown keys before construction.
	ModuleConstructorParamNames(module string, className string) ([]string, error)
	// CallParentInModule invokes the parent class's constructor or
	// method on the supplied instance inside the parent module's chunk.
	// className is looked up in the target chunk regardless of
	// instance.Class.Name, which is necessary because instance is a
	// subclass declared in another chunk.
	CallInheritedConstructorInModule(module string, className string, instance *runtime.Instance, caller *VM) error
	CallParentInModule(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, caller *VM) (runtime.Value, error)
	// MethodOverloadApplies reports whether a method (or static method) visible on className in module, including overloads it inherits across further modules, accepts args without literal conversion.
	MethodOverloadApplies(module string, className string, methodName string, static bool, args []runtime.Value, widen bool) bool
	// CallModuleReceiverOverloaded selects one of a module's receiver-taking overloads (interface defaults, enum methods) for args in its home chunk and calls it on receiver, naming label in frames and errors.
	CallModuleReceiverOverloaded(module string, indices []int64, label, name string, receiver runtime.Value, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// CallModuleOverloadedSpread selects and runs one of a module's overloads indices for a spread call, in its home chunk.
	CallModuleOverloadedSpread(module string, indices []int64, name string, args []runtime.Value, names []string, fromSpread []bool, caller *VM) (runtime.Value, error)
	// CallParentInModuleNamed is CallParentInModule with named-argument metadata, bound against the parent's signature in its home chunk.
	CallParentInModuleNamed(module string, className string, methodName string, instance *runtime.Instance, args []runtime.Value, names []string, caller *VM) (runtime.Value, error)
	// ImmutableFieldsForModuleClass returns the set-once `@immutable`
	// field names declared on a class in another module, so a subclass
	// can lock them after its cross-module parent constructor runs.
	ImmutableFieldsForModuleClass(module string, className string) []string
	// FindClassByName looks up a class by its bare (unqualified) name
	// across every loaded module. Returns nil when nothing matches.
	// Used by reflect.class so framework code can resolve a user
	// class regardless of which module declared it.
	FindClassByName(name string) (runtime.Value, bool)
	// ClassValueInModule resolves a class by name within one specific module (module-exact, unlike FindClassByName).
	ClassValueInModule(module, className string) (runtime.Value, bool)
	// RuntimeClassFor builds + caches the runtime.Class for a class in another module so a cross-module subclass's parent chain is reachable by pointer.
	RuntimeClassFor(module string, className string) (*runtime.Class, bool)
	// PersistModuleGlobals writes a worker's dirty module-global slots back to its module record (used when a generator worker finishes outside the normal acquire/release cycle).
	PersistModuleGlobals(vm *VM)
	// RefreshModuleGlobals reloads a worker's globals from its module's live state.
	RefreshModuleGlobals(vm *VM)
	// FindFunctionByName looks up a function by its bare name
	// across every loaded module. Returns nil when nothing matches.
	FindFunctionByName(name string) (runtime.Value, bool)
	// DeserializeModuleClass runs json.parseAs / xml.parseAs style
	// deserialization for a class declared in another chunk. The
	// loader resolves the right chunk by class.Module and dispatches
	// to a VM bound to it. Used when a stdlib module receives a
	// class value originating from the user's main program.
	DeserializeModuleClass(class runtime.BytecodeClass, value runtime.Value, typeArgs []string, budget *runtime.ExponentBudget) (runtime.Value, error)
	// RowMapFieldsForModuleClass computes db row-mapping metadata for a class on an exclusive VM bound to its chunk.
	RowMapFieldsForModuleClass(class runtime.BytecodeClass) ([]native.RowMapField, error)
	// ConstructorsForModuleClass returns `reflect.constructors(class)`
	// for a class declared in another chunk. The loader dispatches to
	// a VM bound to the right chunk so the metadata reflects the
	// originating class's actual constructor list rather than the
	// caller chunk's stale view.
	ConstructorsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error)
	FieldsForModuleClass(class runtime.BytecodeClass) (runtime.Value, error)
	LookupModuleInterface(module, name string) (InterfaceInfo, bool)
	ListAllClasses() []runtime.Value
	// ModuleClassDescendsFrom reports whether className in module is or
	// descends from a class with simple name targetSimpleName, recursing
	// across further module boundaries (cross-module instanceof).
	ModuleClassDescendsFrom(module, className, targetSimpleName string) bool
	// StaticValueForModuleClass resolves a static const/let declared on
	// className in module or an ancestor, recursing across further module
	// boundaries. found=false when no such static value exists.
	StaticValueForModuleClass(module, className, name string) (runtime.Value, bool)
	// CallModuleStaticMethodByName resolves and calls a static method on
	// className in module or an ancestor, recursing across further module
	// boundaries. found=false when no such static method exists.
	CallModuleStaticMethodByName(module, className, methodName string, args []runtime.Value) (runtime.Value, bool, error)
	// StaticMethodValueForModuleClass builds a callable value for a static method on className in module or an ancestor, for `Class.staticMethod` used as a value.
	StaticMethodValueForModuleClass(module, className, name string) (runtime.Value, bool)
	// MethodFirstOverload resolves the declaring module + function index of the first overload of instance method `name` on className in module or an ancestor.
	MethodFirstOverload(module, className, name string) (string, int64, bool)
	// UnimplementedAbstractMethods returns the @abstract methods declared
	// on className in module or an ancestor with no concrete override in
	// the cross-module chain, keyed by method name to declaring class.
	UnimplementedAbstractMethods(module, className string) map[string]string
}

type StatefulNativeCaller interface {
	CallBuiltin(module, name string, args []runtime.Value, argNames []string) (runtime.Value, error)
}

// hostedStatefulNative receives the calling VM so callbacks it runs synchronously join that VM's request.
type hostedStatefulNative interface {
	CallBuiltinHosted(host any, module, name string, args []runtime.Value, argNames []string) (runtime.Value, error)
}

func (vm *VM) callStatefulBuiltin(module, name string, args []runtime.Value, argNames []string) (runtime.Value, error) {
	if hosted, ok := vm.statefulNative.(hostedStatefulNative); ok {
		return hosted.CallBuiltinHosted(vm, module, name, args, argNames)
	}
	return vm.statefulNative.CallBuiltin(module, name, args, argNames)
}

// nativeObjectMethodCaller routes NativeObject methods to the stateful
// native, which owns the underlying handle state.
type nativeObjectMethodCaller interface {
	NativeObjectMethod(obj runtime.NativeObject, name string, args []runtime.Value) (runtime.Value, error)
}

type nativeMemberValuer interface {
	NativeMemberValue(canonical, name string) (runtime.Value, bool)
}

type nativeDirNamer interface {
	NativeModuleDirNames(canonical string) []string
}

type nativeClassConstructor interface {
	ConstructNativeClass(class *runtime.Class, args []runtime.Value) (runtime.Value, error)
}

type directPrintStatefulNative interface {
	HandleDirectPrint() bool
}

type FunctionDecoratorState struct {
	decorated           map[int64]runtime.Value
	decoratedClasses    map[int64]runtime.Value
	applied             bool
	methodReceiverFuncs map[int64]bool
	pending             map[int64]bool
}

const DefaultMaxCallDepth = 10000

type callFrame struct {
	collectionParamsBound bool
	parameterOnly         bool
	returnIP              int
	basePointer           int
	localCount            int
	returnOverride        runtime.Value
	typeBindings          map[string]string
	generator             *runtime.GeneratorPipe
	functionName          string
	meta                  *frameMeta
	returnBindings        map[string]string
	callLine              int // callLine is the frame's entry call site; stable across tail reuse.
	// tailRepeat/tailCallLine track self-tail-call frame reuse for the [xN] trace collapse.
	tailRepeat   int
	tailCallLine int
	// tailTotal is tailRepeat summed over this frame and every frame below it.
	tailTotal    int
	negateReturn bool
	// ownBridgedReturn unwraps a returned bridge wrapper of this module, as a loader-run method value would.
	ownBridgedReturn bool
	isImmutableClass bool
	// Set-once `@immutable` fields this constructor frame locks on its instance
	// when it returns.
	immutableFieldsToLock []string
	lockInstance          *runtime.Instance
	// constraintInstance is a constructed generic instance whose class-level type-parameter constraints are checked when the constructor returns.
	constraintInstance *runtime.Instance
	// isDestructibleConstructor is true when this frame is a class
	// constructor for a class that declares a `~ClassName()`
	// destructor. OpReturn registers the constructed instance in
	// vm.destructibleInstances so the exit-time sweep finds it.
	isDestructibleConstructor bool
	// shared is true when this frame inherits its parent's locals slice
	// (a nested function statement that references the outer function's
	// locals by absolute slot number). When false, the frame owns a
	// fresh locals slice that is recycled on return.
	shared bool
}

type deferredCallKind int8

const (
	deferKindPrint deferredCallKind = iota
	deferKindPrintln
	deferKindNative
	deferKindFunc
	deferKindMethod
	deferKindCallable
)

type deferredAction struct {
	kind     deferredCallKind
	value    runtime.Value   // for print/println
	name     string          // for native: "module.func"; for method: method name
	funcIdx  int64           // for func
	receiver runtime.Value   // for method
	args     []runtime.Value // for native/func/method
	// spreadMask, when set, parallels args: a true entry is a frozen spread list reference whose current elements are expanded in place at fire time.
	spreadMask []bool
	// names parallels args when the deferred call was emitted by an
	// OpDefer*Named opcode. Empty entries mark positional args;
	// non-empty entries name the corresponding argument so the
	// deferred-dispatch path can reorder against the callee's
	// signature when the queue runs. nil when the defer used the
	// positional-only opcode.
	names []string
	// line is the defer statement's source line; trace frames for a throwing deferred call show it as the caller's call site.
	line int
	// callee is the deferred callable's source text, for a not-callable error when it fires.
	callee string
}

type exceptionHandler struct {
	handlerIP        int
	frameDepth       int
	stackDepth       int
	localsStackDepth int
}

type iteratorValue struct {
	list      *runtime.List
	limit     int
	values    []runtime.Value
	index     int
	rangeIter *rangeIterator
	generator *runtime.Generator
	consumer  *VM
	// userIter holds a user-defined iterator instance returned by
	// the source's __iter() method (or the source itself when it
	// already implements __next/__done). next() calls
	// userIterDone()/userIterNext() per step.
	userIter *runtime.Instance
}

func (v *iteratorValue) TypeName() string { return "iterator" }
func (v *iteratorValue) Inspect() string  { return "<iterator>" }

type rangeIterator struct {
	current   *big.Int
	end       *big.Int
	step      *big.Int
	exclusive bool
	// small is set when start, end and step all fit in int64: the loop then
	// counts in cur/endSmall/stepSmall and yields SmallInt values, with no
	// big.Int allocation per iteration.
	small     bool
	done      bool
	cur       int64
	endSmall  int64
	stepSmall int64
}

type ExitError struct {
	Code int
	// Destructor names the class whose destructor called sys.exit during the exit sweep.
	Destructor string
}

func (e ExitError) Error() string {
	return fmt.Sprintf("exited with code %d", e.Code)
}

// ExitCode lets exit-aware callers (e.g. signal handlers) recover the
// code across package boundaries without importing this package.
func (e ExitError) ExitCode() int { return e.Code }

func (e ExitError) SysExitCode() int { return e.Code }

type recoverableNativeError struct {
	err error
}

func (e recoverableNativeError) Error() string {
	return e.err.Error()
}

func (e recoverableNativeError) Unwrap() error {
	return e.err
}

// vmTypedError is a catchable typed exception from a primitive or native method.
type vmTypedError struct {
	class   string
	message string
	fields  map[string]runtime.Value
}

func (e vmTypedError) Error() string { return e.class + ": " + e.message }

// asVMTypedError also accepts a native runtime.TypedError; an already-thrown error keeps its frames instead.
func asVMTypedError(err error) (vmTypedError, bool) {
	var typed vmTypedError
	if errors.As(err, &typed) {
		return typed, true
	}
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return vmTypedError{}, false
	}
	var nativeErr runtime.TypedError
	if errors.As(err, &nativeErr) {
		return vmTypedError{class: nativeErr.ErrorClass(), message: nativeErr.Error(), fields: runtime.NewRecoverableError(err).Fields}, true
	}
	return vmTypedError{}, false
}

// vmThrownError carries a runtime.Error across a VM boundary without collapsing it to a plain string.
type vmThrownError struct {
	err runtime.Error
}

// Rendered canonically so a thrown error escaping via Go error paths prints the same as top-level uncaught.
func (e vmThrownError) Error() string {
	u := runtime.UncaughtError{
		Class:          e.err.Class,
		Message:        e.err.Message,
		ErrorLine:      e.err.ErrorLine,
		Frames:         runtime.CollapseFrames(e.err.TraceFrames),
		TopLevelLine:   e.err.TopLevelLine,
		TopLevelSource: e.err.TopLevelSource,
	}
	return u.Render()
}

// ErrorClass exposes the carried Geblang error class so a typed throw
// (e.g. TestSkip) survives the native-to-script boundary via runtime.TypedError.
func (e vmThrownError) ErrorClass() string { return e.err.Class }

func (e vmThrownError) Thrown() runtime.Error { return e.err }

// vmFatalError marks a fault that try/catch must never intercept (VM
// bytecode corruption, stack overflow). Run() routes ordinary runtime
// faults to the active handler but lets a vmFatalError terminate.
type vmFatalError struct {
	err error
}

func (e vmFatalError) Error() string { return e.err.Error() }
func (e vmFatalError) Unwrap() error { return e.err }

type vmTypeSpec struct {
	argTags []string
	// ref is the parsed collection type, or the signature for a callable spec.
	ref       *ast.TypeRef
	raw       string
	base      string
	baseLower string
	nullable  bool
	kind      vmTypeKind
	args      []vmTypeSpec
}

func (spec vmTypeSpec) collectionType() *ast.TypeRef {
	if spec.kind == vmTypeCallable {
		return nil
	}
	return spec.ref
}

func (spec vmTypeSpec) signatureType() *ast.TypeRef {
	if spec.kind != vmTypeCallable {
		return nil
	}
	return spec.ref
}

type vmTypeKind int8

const (
	vmTypeOther vmTypeKind = iota
	vmTypeAny
	vmTypeInt
	vmTypeString
	vmTypeBool
	vmTypeFloat
	vmTypeDecimal
	vmTypeList
	vmTypeSet
	vmTypeDict
	vmTypeCallable
	vmTypeGenerator
	vmTypeIterable
	// vmTypeUnion holds a `T | U | ...` shape: spec.args carries the
	// branches; a value matches when any branch matches.
	vmTypeUnion
	// vmTypeIntersection holds a `T & U & ...` shape: spec.args carries
	// the branches; a value matches only when every branch matches.
	vmTypeIntersection
)

// invokeInstanceMethod implements native.InstanceInvoker for the
// bytecode VM. Returns (result, true, nil) when the method exists
// and was called, (nil, false, nil) when the class has no such
// method, (nil, false, err) on call error.
// hasInstanceMethod reports whether the instance's class defines method
// (native or bytecode). Used to detect subscript dunders (__index, __setIndex).
func (vm *VM) hasInstanceMethod(instance *runtime.Instance, name string) bool {
	if instance == nil || instance.Class == nil {
		return false
	}
	if m := instance.Class.Methods[strings.ToLower(name)]; len(m) > 0 {
		return true
	}
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
		if _, ok := vm.lookupMethod(classInfo, name); ok {
			return true
		}
	}
	if _, ok := vm.lookupInterfaceFallback(instance.Class.Name, strings.ToLower(name)); ok {
		return true
	}
	return false
}

func (vm *VM) invokeInstanceMethod(instance *runtime.Instance, method string, args []runtime.Value) (runtime.Value, bool, error) {
	if instance == nil || instance.Class == nil {
		return nil, false, nil
	}
	if instance.Class.Module != vm.moduleName || !vm.hasInstanceMethod(instance, method) {
		result, handled, err := vm.callForeignDunder(instance, method, args)
		if err != nil {
			return nil, false, err
		}
		return result, handled, nil
	}
	result, err := vm.CallMethod(instance, method, args)
	if err != nil {
		return nil, false, err
	}
	return result, true, nil
}

// callForeignDunder runs a dunder whose body lives in another module's chunk: on a foreign-class instance, or inherited by a local class from a cross-module ancestor or interface default.
func (vm *VM) callForeignDunder(instance *runtime.Instance, name string, args []runtime.Value) (runtime.Value, bool, error) {
	if instance == nil || instance.Class == nil {
		return nil, false, nil
	}
	if instance.Class.Module != vm.moduleName {
		methods := instance.Class.Methods[strings.ToLower(name)]
		if len(methods) == 0 {
			// The class value lists only its own methods; one inherited inside the foreign chunk resolves through the loader.
			if !vm.hasForeignMagic(instance, name) {
				return nil, false, nil
			}
		} else if methods[0].Native != nil {
			result, err := vm.callNativeMethod(methods[0], instance, args)
			return result, true, bridgedError(err)
		}
		if vm.moduleLoader == nil {
			return nil, false, nil
		}
		result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, name, instance, vm.wrapStatefulNativeArgs("", "", args), vm)
		return result, true, bridgedError(err)
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return nil, false, nil
	}
	if result, handled, err := vm.callInterfaceDefaultValue(instance, name, args); handled {
		return result, true, bridgedError(err)
	}
	module, parentClass, ok := vm.crossModuleBoundary(classInfo)
	if !ok || vm.moduleLoader == nil {
		return nil, false, nil
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return nil, true, err
	}
	result, err := vm.moduleLoader.CallParentInModule(module, parentClass, name, instance, args, vm)
	var notFound *runtime.MethodNotFoundError
	if errors.As(err, &notFound) {
		return nil, false, nil
	}
	return result, true, bridgedError(err)
}

// pushForeignDunder pushes callForeignDunder's result; handled is false when no foreign implementation exists.
func (vm *VM) pushForeignDunder(instruction Instruction, ip int, instance *runtime.Instance, name string, args []runtime.Value) (int, bool, error) {
	saved := vm.atImplicitCall(instruction.Line)
	result, handled, err := vm.callForeignDunder(instance, name, args)
	vm.callSiteLine = saved
	if err != nil {
		nextIP, perr := vm.propagateModuleError(instruction, ip, err)
		return nextIP, true, perr
	}
	if !handled {
		return ip, false, nil
	}
	vm.push(result)
	return ip, true, nil
}

// displayStringAt is displayString with line as the call site an instance's __string run links its trace to.
func (vm *VM) displayStringAt(line int32, value runtime.Value) (string, error) {
	switch value.(type) {
	case *runtime.Instance, runtime.EnumVariant:
	default:
		return vm.displayString(value)
	}
	saved := vm.atImplicitCall(line)
	text, err := vm.displayString(value)
	vm.callSiteLine = saved
	return text, err
}

// atImplicitCall stamps line as the call site of a dunder the VM calls implicitly, returning the line it replaces.
func (vm *VM) atImplicitCall(line int32) int {
	saved := vm.callSiteLine
	vm.callSiteLine = int(line)
	return saved
}

// execDisplayOp runs OpDisplayString, OpPrint and OpPrintln.
func (vm *VM) execDisplayOp(instruction Instruction) error {
	value, err := vm.pop()
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	if instruction.Op == OpPrint && len(instruction.Operands) == 1 {
		if _, isString := value.(runtime.String); !isString {
			return vm.runtimeError(instruction, "%s", vm.constantValue(instruction.Operands[0]).(runtime.String).Value)
		}
	}
	text, err := vm.displayStringAt(instruction.Line, value)
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	if instruction.Op == OpDisplayString {
		vm.push(runtime.String{Value: text})
		return nil
	}
	name := "print"
	if instruction.Op == OpPrintln {
		name = "println"
	}
	if vm.shouldRouteDirectPrint() {
		if _, err := vm.statefulNativeCall("io", name, []runtime.Value{runtime.String{Value: text}}, nil); err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		return nil
	}
	if instruction.Op == OpPrintln {
		_, err = fmt.Fprintln(vm.stdout, text)
	} else {
		_, err = fmt.Fprint(vm.stdout, text)
	}
	return err
}

// displayString renders a value for println/print via __string when defined, else Inspect.
func (vm *VM) displayString(value runtime.Value) (string, error) {
	if text, ok := native.DateTimeText(value); ok {
		return text, nil
	}
	if instance, ok := value.(*runtime.Instance); ok {
		if result, handled, err := vm.invokeInstanceMethod(instance, "__string", nil); err != nil {
			return "", err
		} else if handled {
			if err := checkCastDunderReturn("string", result); err != nil {
				return "", runtime.ClassifiedError{Class: "TypeError", Message: err.Error()}
			}
			return result.(runtime.String).Value, nil
		}
	}
	if variant, ok := value.(runtime.EnumVariant); ok {
		if result, handled, err := vm.enumDunder(variant, "__string"); err != nil {
			return "", err
		} else if handled {
			if err := checkCastDunderReturn("string", result); err != nil {
				return "", runtime.ClassifiedError{Class: "TypeError", Message: err.Error()}
			}
			return result.(runtime.String).Value, nil
		}
	}
	return value.Inspect(), nil
}

// entryChunkAdopter is a loader that learns the entry chunk from the VM running it when the embedder registered none.
type entryChunkAdopter interface {
	AdoptEntryChunk(chunk Chunk)
}

func (vm *VM) Run() (err error) {
	if adopter, ok := vm.moduleLoader.(entryChunkAdopter); ok && vm.moduleName == "" {
		adopter.AdoptEntryChunk(vm.chunk)
	}
	if !vm.runSuppressCleanup {
		// Mirror the evaluator's behaviour: after a script finishes
		// (success, exit, or runtime error) drain the destructor
		// registry so end-of-lifetime cleanup is deterministic.
		defer func() {
			sweepExit, sweepExited := vm.sweepDestructors(true)
			// Closing handles the program leaked is best effort; it never changes the result.
			_ = vm.Cleanup()
			var mainExit ExitError
			if sweepExited && (err == nil || errors.As(err, &mainExit) && mainExit.Code == 0) {
				err = sweepExit
			}
		}()
		if !vm.decoratorsApplied && !vm.applyingDecorators {
			vm.decoratorMu.Lock()
			vm.classDeclTracking = true
			vm.decoratorMu.Unlock()
			if err := vm.applyCallableDecorators(true); err != nil {
				return err
			}
		}
	}
	inlineExitDepth := vm.runInlineExitDepth
	oldInDispatch := vm.inDispatchLoop
	vm.inDispatchLoop = true
	defer func() {
		vm.inDispatchLoop = oldInDispatch
		if !oldInDispatch && len(vm.leases) > 0 {
			vm.releaseLeases()
		}
	}()
	// Hoist instructions so the dispatch loop reads from a stable pointer.
	instructions := vm.curMod.Chunk.Instructions
	// A runtime fault returned by the dispatch loop is routed to the
	// nearest active try/catch (parity with the evaluator); fatal and
	// unhandled faults terminate. On a catch, the loop re-enters at the
	// handler IP via runEntryIP.
	for {
		loopErr := vm.dispatchLoop(instructions, inlineExitDepth)
		if loopErr == nil {
			return nil
		}
		if loopErr == errWrapperEntry {
			entry, err := vm.enterWrapperCall(len(instructions) - 2)
			if err == nil {
				vm.runEntryIP = entry
				continue
			}
			loopErr = err
		}
		var exit ExitError
		if errors.As(loopErr, &exit) {
			var caught bool
			var cleanupIP int
			if loopErr, caught, cleanupIP = vm.unwindForExit(exit); cleanupIP >= 0 {
				vm.runEntryIP = cleanupIP
				continue
			}
			if !caught {
				return loopErr
			}
		}
		resumeIP, fatal, routeErr := vm.routeRuntimeFault(loopErr)
		if routeErr != nil {
			return routeErr
		}
		if fatal {
			return loopErr
		}
		vm.runEntryIP = resumeIP
	}
}

// dispatchLoop runs bytecode from runEntryIP to completion or to the
// first returned fault. Run() wraps it so a fault can be routed to a
// try/catch instead of terminating the VM.
func (vm *VM) dispatchLoop(instructions []Instruction, inlineExitDepth int) error {
	for ip := vm.runEntryIP; ip < len(instructions); ip++ {
		instruction := &instructions[ip]
		switch instruction.Op {
		case OpNoop:
		case OpConstant:
			index := instruction.Operands[0]
			if index < 0 || int(index) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "constant index out of range")
			}
			value := vm.constantValue(index)
			switch x := value.(type) {
			case runtime.DecoratorTarget:
				// Compiler reflection constants belong to the chunk that loads them.
				x.Module = vm.moduleName
				if x.Function != nil {
					metadata := *x.Function
					metadata.Module = vm.moduleName
					x.Function = &metadata
				}
				if x.Class != nil {
					metadata := *x.Class
					metadata.Module = vm.moduleName
					x.Class = &metadata
				}
				vm.push(x)
			case runtime.SmallInt:
				vm.pushVM(runtime.VMValueSmallInt(x.Value))
			case runtime.Bool:
				vm.pushVM(runtime.VMValueBool(x.Value))
			case runtime.Null:
				vm.pushVM(runtime.VMValueNull)
			case runtime.BytecodeClass:
				if dec, exists := vm.decoratedClasses[x.Index]; exists {
					vm.push(dec)
				} else if x.Module == "" && vm.moduleName != "" && !vm.isWrapperArgConstant(index) {
					// Class-as-value constants bake an empty module; stamp the running one so a sub-module (bundle/import) resolves it to this chunk.
					x.Module = vm.moduleName
					vm.push(x)
				} else {
					vm.push(value)
				}
			default:
				vm.push(value)
			}
		case OpAdd:
			if n := len(vm.stack); n >= 2 && vm.stack[n-2].Kind == runtime.VMKindSmallInt && vm.stack[n-1].Kind == runtime.VMKindSmallInt {
				l, r := vm.stack[n-2].I64, vm.stack[n-1].I64
				if sum := l + r; (l^sum)&(r^sum) >= 0 {
					vm.stack[n-2].I64 = sum
					vm.stack = vm.stack[:n-1]
					continue
				}
			}
			nextIP, err := vm.add(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpAppendStringConst, OpAppendGlobalStringConst:
			slot := instruction.Operands[0]
			constIdx := instruction.Operands[1]
			if constIdx < 0 || int(constIdx) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "constant index out of range")
			}
			litVal, ok := vm.constantValue(constIdx).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "literal must be string")
			}
			var target []runtime.VMValue
			var offset int
			isGlobal := instruction.Op == OpAppendGlobalStringConst
			if !isGlobal {
				target = vm.localsStack
				offset = vm.currentFrameBP
			} else {
				target = vm.curGlobals
				vm.globalsStamp = 0
			}
			idx := int(slot) + offset
			if idx >= len(target) {
				return vm.runtimeError(*instruction, "slot out of range")
			}
			cur := target[idx]
			if cur.Kind == runtime.VMKindBoxed && !(isGlobal && vm.bridgeActive.Load()) {
				if isGlobal {
					vm.markGlobalWritten(idx)
				}
				if acc, ok := cur.Boxed.(*runtime.StringAccumulator); ok {
					acc.B.WriteString(litVal.Value)
					materialised := runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: acc.Materialize()}
					target[idx] = materialised
					vm.pushVM(materialised)
					continue
				}
				if l, lok := cur.Boxed.(runtime.String); lok {
					next := runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: vm.strAppend.Concat(l.Value, litVal.Value)}}
					target[idx] = next
					vm.pushVM(next)
					continue
				}
			}
			nextIP, err := vm.appendStringConstSlow(*instruction, ip, litVal, instruction.Op == OpAppendStringConst, true)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpAppendStringConstStmt, OpAppendGlobalStringConstStmt:
			slot := instruction.Operands[0]
			constIdx := instruction.Operands[1]
			if constIdx < 0 || int(constIdx) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "constant index out of range")
			}
			litVal, ok := vm.constantValue(constIdx).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "literal must be string")
			}
			var target []runtime.VMValue
			var offset int
			isGlobal := instruction.Op == OpAppendGlobalStringConstStmt
			if !isGlobal {
				target = vm.localsStack
				offset = vm.currentFrameBP
			} else {
				target = vm.curGlobals
				vm.globalsStamp = 0
			}
			idx := int(slot) + offset
			if idx >= len(target) {
				return vm.runtimeError(*instruction, "slot out of range")
			}
			cur := target[idx]
			if cur.Kind == runtime.VMKindBoxed && !(isGlobal && vm.bridgeActive.Load()) {
				if isGlobal {
					vm.markGlobalWritten(idx)
				}
				if acc, ok := cur.Boxed.(*runtime.StringAccumulator); ok {
					acc.B.WriteString(litVal.Value)
					continue
				}
				if l, lok := cur.Boxed.(runtime.String); lok {
					if l.Value == "" {
						target[idx] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: litVal.Value}}
						continue
					}
					sb := &strings.Builder{}
					sb.Grow(len(l.Value) + len(litVal.Value) + 256)
					sb.WriteString(l.Value)
					sb.WriteString(litVal.Value)
					target[idx] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: &runtime.StringAccumulator{B: sb}}
					continue
				}
			}
			nextIP, err := vm.appendStringConstSlow(*instruction, ip, litVal, instruction.Op == OpAppendStringConstStmt, false)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpAddStringConst:
			n := len(vm.stack)
			if n < 1 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			constIdx := instruction.Operands[0]
			if constIdx < 0 || int(constIdx) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "constant index out of range")
			}
			litVal, ok := vm.constantValue(constIdx).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "OpAddStringConst literal must be string")
			}
			leftVM := vm.stack[n-1]
			if leftVM.Kind == runtime.VMKindBoxed {
				if l, lok := leftVM.Boxed.(runtime.String); lok {
					vm.stack[n-1] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: vm.strAppend.Concat(l.Value, litVal.Value)}}
					continue
				}
			}
			// Defer to generic OpAdd if the static-type proof missed.
			vm.pushVM(runtime.VMValueFromValue(litVal))
			nextIP, err := vm.add(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpAddString:
			n := len(vm.stack)
			if n < 2 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			leftVM := vm.stack[n-2]
			rightVM := vm.stack[n-1]
			if leftVM.Kind == runtime.VMKindBoxed && rightVM.Kind == runtime.VMKindBoxed {
				if l, lok := leftVM.Boxed.(runtime.String); lok {
					if r, rok := rightVM.Boxed.(runtime.String); rok {
						vm.stack[n-2] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: vm.strAppend.Concat(l.Value, r.Value)}}
						vm.stack[n-1].Boxed = nil
						vm.stack = vm.stack[:n-1]
						continue
					}
				}
			}
			// Untyped local can carry a non-string at runtime; defer to vm.add.
			nextIP, err := vm.add(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpSub, OpMul, OpDiv, OpIntDiv, OpMod, OpPow:
			nextIP, err := vm.binaryNumeric(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpAddInt, OpSubInt, OpMulInt, OpModInt:
			n := len(vm.stack)
			if n < 2 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			leftVM := vm.stack[n-2]
			rightVM := vm.stack[n-1]
			if leftVM.Kind == runtime.VMKindSmallInt && rightVM.Kind == runtime.VMKindSmallInt {
				li := leftVM.I64
				ri := rightVM.I64
				var result runtime.VMValue
				switch instruction.Op {
				case OpAddInt:
					v := li + ri
					if (li^v)&(ri^v) < 0 {
						result = runtime.VMValueFromValue(runtime.Int{Value: new(big.Int).Add(big.NewInt(li), big.NewInt(ri))})
					} else {
						result = runtime.VMValueSmallInt(v)
					}
				case OpSubInt:
					v := li - ri
					if (li^ri)&(li^v) < 0 {
						result = runtime.VMValueFromValue(runtime.Int{Value: new(big.Int).Sub(big.NewInt(li), big.NewInt(ri))})
					} else {
						result = runtime.VMValueSmallInt(v)
					}
				case OpMulInt:
					v, fits := runtime.MulInt64(li, ri)
					if !fits {
						result = runtime.VMValueFromValue(runtime.Int{Value: new(big.Int).Mul(big.NewInt(li), big.NewInt(ri))})
					} else {
						result = runtime.VMValueSmallInt(v)
					}
				case OpModInt:
					if ri == 0 {
						return vm.runtimeError(*instruction, "modulo by zero")
					}
					v := li % ri
					if v != 0 && (li < 0) != (ri < 0) {
						v += ri
					}
					result = runtime.VMValueSmallInt(v)
				}
				vm.stack[n-2] = result
				vm.stack = vm.stack[:n-1] // small-int operands hold no reference
				continue
			}
			// Fallback: materialise both operands as runtime.Value, drop
			// them from the stack, and route through generic arithmetic.
			left := leftVM.ToValue()
			right := rightVM.ToValue()
			vm.truncateStack(n - 2)
			genericOp := *instruction
			genericOp.Op = genericArithOp(instruction.Op)
			if genericOp.Op == OpAdd {
				nextIP, err := vm.addValues(genericOp, ip, left, right)
				if err != nil {
					return err
				}
				ip = nextIP
				continue
			}
			if nextIP, handled, err := vm.callBinaryOperatorMethod(genericOp, ip, left, right); handled || err != nil {
				if err != nil {
					return err
				}
				ip = nextIP
			} else if err := vm.binaryNumericValues(genericOp, left, right); err != nil {
				return err
			}
			continue
		case OpLessInt, OpGreaterInt, OpLessEqualInt, OpGreaterEqualInt, OpEqualInt:
			n := len(vm.stack)
			if n < 2 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			leftVM := vm.stack[n-2]
			rightVM := vm.stack[n-1]
			if leftVM.Kind == runtime.VMKindSmallInt && rightVM.Kind == runtime.VMKindSmallInt {
				li := leftVM.I64
				ri := rightVM.I64
				var result bool
				switch instruction.Op {
				case OpLessInt:
					result = li < ri
				case OpGreaterInt:
					result = li > ri
				case OpLessEqualInt:
					result = li <= ri
				case OpGreaterEqualInt:
					result = li >= ri
				case OpEqualInt:
					result = li == ri
				}
				vm.stack[n-2] = runtime.VMValueBool(result)
				vm.stack = vm.stack[:n-1] // small-int operands hold no reference
				continue
			}
			// Fallback for non-SmallInt int values (runtime.Int after overflow):
			// vm.equal/vm.compare pop from stack themselves and re-push the
			// bool result, so leave both operands on the stack here.
			genericOp := *instruction
			switch instruction.Op {
			case OpLessInt:
				genericOp.Op = OpLess
			case OpGreaterInt:
				genericOp.Op = OpGreater
			case OpLessEqualInt:
				genericOp.Op = OpLessEqual
			case OpGreaterEqualInt:
				genericOp.Op = OpGreaterEqual
			case OpEqualInt:
				genericOp.Op = OpEqual
			}
			if instruction.Op == OpEqualInt {
				nextIP, err := vm.equal(genericOp, ip)
				if err != nil {
					return err
				}
				ip = nextIP
			} else {
				nextIP, err := vm.compare(genericOp, ip)
				if err != nil {
					return err
				}
				ip = nextIP
			}
			continue
		case OpIncLocalInt, OpDecLocalInt:
			slot := instruction.Operands[0]
			idx := vm.currentFrameBP + int(slot)
			if idx < len(vm.localsStack) {
				cur := vm.localsStack[idx]
				if cur.Kind == runtime.VMKindSmallInt {
					delta := int64(1)
					if instruction.Op == OpDecLocalInt {
						delta = -1
					}
					nv := cur.I64 + delta
					if (cur.I64^nv)&(delta^nv) >= 0 {
						vm.localsStack[idx] = runtime.VMValueSmallInt(nv)
						if !instruction.Discard {
							vm.pushVM(cur)
						}
						continue
					}
				}
			}
			if err := vm.updateIntSlot(*instruction); err != nil {
				return err
			}
		case OpIncGlobalInt, OpDecGlobalInt:
			slot := instruction.Operands[0]
			if slot >= 0 && int(slot) < len(vm.curGlobals) && !vm.bridgeActive.Load() {
				cur := vm.curGlobals[slot]
				if cur.Kind == runtime.VMKindSmallInt {
					delta := int64(1)
					if instruction.Op == OpDecGlobalInt {
						delta = -1
					}
					nv := cur.I64 + delta
					if (cur.I64^nv)&(delta^nv) >= 0 {
						vm.curGlobals[slot] = runtime.VMValueSmallInt(nv)
						vm.globalsStamp = 0
						vm.markGlobalWritten(int(slot))
						if !instruction.Discard {
							vm.pushVM(cur)
						}
						continue
					}
				}
			}
			if err := vm.updateIntSlot(*instruction); err != nil {
				return err
			}
		case OpAppendLocalList, OpAppendGlobalList:
			if err := vm.appendListSlot(*instruction); err != nil {
				var typed vmTypedError
				if errors.As(err, &typed) {
					nextIP, throwErr := vm.throwTypedError(*instruction, ip, typed)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
					continue
				}
				return err
			}
		case OpJumpIfNotLessInt, OpJumpIfNotLessEqualInt, OpJumpIfNotGreaterInt,
			OpJumpIfNotGreaterEqualInt, OpJumpIfNotEqualInt, OpJumpIfEqualInt:
			n := len(vm.stack)
			if n < 2 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			lvm := vm.stack[n-2]
			rvm := vm.stack[n-1]
			if lvm.Kind == runtime.VMKindSmallInt && rvm.Kind == runtime.VMKindSmallInt {
				li := lvm.I64
				ri := rvm.I64
				vm.stack = vm.stack[:n-2] // small-int operands hold no reference
				var jump bool
				switch instruction.Op {
				case OpJumpIfNotLessInt:
					jump = !(li < ri)
				case OpJumpIfNotLessEqualInt:
					jump = !(li <= ri)
				case OpJumpIfNotGreaterInt:
					jump = !(li > ri)
				case OpJumpIfNotGreaterEqualInt:
					jump = !(li >= ri)
				case OpJumpIfNotEqualInt:
					jump = !(li == ri)
				case OpJumpIfEqualInt:
					jump = li == ri
				}
				if jump {
					ip = int(instruction.Operands[0]) - 1
				}
				continue
			}
			nextIP, err := vm.compareJumpIntFallback(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpLocalAddIntConst, OpLocalSubIntConst:
			idx := vm.currentFrameBP + int(instruction.Operands[0])
			if idx < len(vm.localsStack) {
				lv := vm.localsStack[idx]
				if lv.Kind == runtime.VMKindSmallInt {
					li := lv.I64
					ri := instruction.Operands[1]
					var v int64
					var fits bool
					if instruction.Op == OpLocalAddIntConst {
						v = li + ri
						fits = (li^v)&(ri^v) >= 0
					} else {
						v = li - ri
						fits = (li^ri)&(li^v) >= 0
					}
					if fits {
						vm.pushVM(runtime.VMValueSmallInt(v))
						continue
					}
				}
			}
			if err := vm.localIntConstSlow(*instruction); err != nil {
				return err
			}
		case OpJumpIfLocalCmpIntConst:
			idx := vm.currentFrameBP + int(instruction.Operands[1])
			if idx < len(vm.localsStack) {
				lv := vm.localsStack[idx]
				if lv.Kind == runtime.VMKindSmallInt {
					li := lv.I64
					ri := instruction.Operands[2]
					var jump bool
					switch Op(instruction.Operands[3]) {
					case OpJumpIfNotLessInt:
						jump = !(li < ri)
					case OpJumpIfNotLessEqualInt:
						jump = !(li <= ri)
					case OpJumpIfNotGreaterInt:
						jump = !(li > ri)
					case OpJumpIfNotGreaterEqualInt:
						jump = !(li >= ri)
					case OpJumpIfNotEqualInt:
						jump = !(li == ri)
					case OpJumpIfEqualInt:
						jump = li == ri
					}
					if jump {
						ip = int(instruction.Operands[0]) - 1
					}
					continue
				}
			}
			nextIP, err := vm.localCmpIntConstSlow(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpJumpIfLocalCmpIntGlobal:
			idx := vm.currentFrameBP + int(instruction.Operands[1])
			gslot := int(instruction.Operands[2])
			if idx < len(vm.localsStack) && gslot < len(vm.curGlobals) {
				lv := vm.localsStack[idx]
				gv := vm.curGlobals[gslot]
				if lv.Kind == runtime.VMKindSmallInt && gv.Kind == runtime.VMKindSmallInt {
					if !intCompareHolds(Op(instruction.Operands[3]), lv.I64, gv.I64) {
						ip = int(instruction.Operands[0]) - 1
					}
					continue
				}
			}
			nextIP, err := vm.localCmpIntGlobalSlow(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpJumpIfModNotZero, OpJumpIfModZero:
			if len(instruction.Operands) != 3 {
				return vm.fatalError(*instruction, "mod-jump instruction has invalid operands")
			}
			slot := int(instruction.Operands[1])
			idx := vm.currentFrameBP + slot
			if idx < 0 || idx >= len(vm.localsStack) {
				return vm.runtimeError(*instruction, "local slot out of range")
			}
			lv := vm.localsStack[idx]
			if lv.Kind != runtime.VMKindSmallInt {
				nextIP, err := vm.modJumpFallback(*instruction, ip)
				if err != nil {
					return err
				}
				ip = nextIP
				continue
			}
			ri := instruction.Operands[2]
			if ri == 0 {
				return vm.runtimeError(*instruction, "modulo by zero")
			}
			v := lv.I64 % ri
			if v != 0 && (lv.I64 < 0) != (ri < 0) {
				v += ri
			}
			isZero := v == 0
			jump := isZero
			if instruction.Op == OpJumpIfModNotZero {
				jump = !isZero
			}
			if jump {
				ip = int(instruction.Operands[0]) - 1
			}
			continue
		case OpAddLocalIntLocal, OpSubLocalIntLocal, OpAddLocalIntConst, OpSubLocalIntConst,
			OpAddLocalIntGlobal, OpSubLocalIntGlobal,
			OpAddGlobalIntGlobal, OpSubGlobalIntGlobal, OpAddGlobalIntConst, OpSubGlobalIntConst,
			OpAddGlobalIntLocal, OpSubGlobalIntLocal:
			dst := instruction.Operands[0]
			rhsOp := instruction.Operands[1]
			dstIsGlobal := false
			var lv runtime.VMValue
			var lerr error
			switch instruction.Op {
			case OpAddGlobalIntGlobal, OpSubGlobalIntGlobal, OpAddGlobalIntConst, OpSubGlobalIntConst,
				OpAddGlobalIntLocal, OpSubGlobalIntLocal:
				lv, lerr = vm.getGlobalVM(dst)
				dstIsGlobal = true
			default:
				lv, lerr = vm.getLocalVM(dst)
			}
			if lerr != nil {
				return vm.runtimeError(*instruction, "%s", lerr.Error())
			}
			var rv runtime.VMValue
			var rerr error
			isConst := false
			switch instruction.Op {
			case OpAddLocalIntConst, OpSubLocalIntConst, OpAddGlobalIntConst, OpSubGlobalIntConst:
				isConst = true
			case OpAddLocalIntLocal, OpSubLocalIntLocal, OpAddGlobalIntLocal, OpSubGlobalIntLocal:
				rv, rerr = vm.getLocalVM(rhsOp)
			case OpAddLocalIntGlobal, OpSubLocalIntGlobal, OpAddGlobalIntGlobal, OpSubGlobalIntGlobal:
				rv, rerr = vm.getGlobalVM(rhsOp)
			}
			if rerr != nil {
				return vm.runtimeError(*instruction, "%s", rerr.Error())
			}
			subtract := false
			switch instruction.Op {
			case OpSubLocalIntLocal, OpSubLocalIntConst, OpSubGlobalIntGlobal, OpSubGlobalIntConst,
				OpSubLocalIntGlobal, OpSubGlobalIntLocal:
				subtract = true
			}
			if lv.Kind == runtime.VMKindSmallInt {
				var bv int64
				bOK := true
				if isConst {
					bv = rhsOp
				} else if rv.Kind == runtime.VMKindSmallInt {
					bv = rv.I64
				} else {
					bOK = false
				}
				if bOK {
					var v int64
					var overflow bool
					if subtract {
						v = lv.I64 - bv
						overflow = (lv.I64^bv)&(lv.I64^v) < 0
					} else {
						v = lv.I64 + bv
						overflow = (lv.I64^v)&(bv^v) < 0
					}
					var result runtime.VMValue
					if overflow {
						res := new(big.Int)
						if subtract {
							res.Sub(big.NewInt(lv.I64), big.NewInt(bv))
						} else {
							res.Add(big.NewInt(lv.I64), big.NewInt(bv))
						}
						result = runtime.VMValueFromValue(runtime.Int{Value: res})
					} else {
						result = runtime.VMValueSmallInt(v)
					}
					var storeErr error
					if dstIsGlobal {
						storeErr = vm.setGlobalVM(dst, result)
					} else {
						storeErr = vm.setLocalVM(dst, result)
					}
					if storeErr != nil {
						return vm.runtimeError(*instruction, "%s", storeErr.Error())
					}
					if !instruction.Discard {
						vm.pushVM(result)
					}
					continue
				}
			}
			if err := vm.intSelfArith(*instruction); err != nil {
				return err
			}
		case OpEqual:
			nextIP, err := vm.equal(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpLess, OpGreater, OpLessEqual, OpGreaterEqual:
			nextIP, err := vm.compare(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpNot:
			nextIP, err := vm.not(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpBoolXor:
			if err := vm.boolXor(*instruction); err != nil {
				return err
			}
		case OpNegate:
			nextIP, err := vm.negate(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpDefineGlobal:
			slot := instruction.Operands[0]
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if enum, ok := value.(*runtime.EnumDef); ok {
				vm.bindEnum(enum)
				if len(enum.Implements) > 0 {
					if _, err := vm.checkedEnumRemoteDefaults(enum); err != nil {
						return vm.runtimeError(*instruction, "%s", err.Error())
					}
				}
			}
			if err := vm.setGlobal(slot, value); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpGetGlobal:
			slot := instruction.Operands[0]
			if int(slot) < len(vm.curGlobals) {
				value := vm.curGlobals[slot]
				if value.Kind != runtime.VMKindBoxed && value.Kind != runtime.VMKindUnset {
					vm.pushVM(value)
					continue
				}
			}
			value, err := vm.getGlobalVM(slot)
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.pushVM(value)
		case OpSetGlobal:
			slot := instruction.Operands[0]
			value, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if int(slot) < len(vm.curGlobals) && !vm.bridgeActive.Load() {
				cur := vm.curGlobals[slot]
				if cur.Kind != runtime.VMKindBoxed {
					vm.curGlobals[slot] = value
					vm.globalsStamp = 0
					vm.markGlobalWritten(int(slot))
					if !instruction.Discard {
						vm.pushVM(value)
					}
					continue
				}
			}
			if err := vm.setGlobalVM(slot, value); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if !instruction.Discard {
				vm.pushVM(value)
			}
		case OpDefineLocal:
			slot := instruction.Operands[0]
			value, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if len(instruction.Operands) == 3 {
				rebound, rebindErr := vm.rebindDeletedLocal(*instruction, value)
				if rebindErr != nil {
					nextIP, err := vm.throwRecoverableError(*instruction, ip, rebindErr)
					if err != nil {
						return err
					}
					ip = nextIP
					continue
				}
				value = rebound
			}
			// Fresh binding: replace the slot rather than writing into a cell a
			// prior iteration boxed, so a re-run `let` captures a distinct value.
			if err := vm.defineLocalVM(slot, value); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpGetLocal:
			slot := instruction.Operands[0]
			idx := vm.currentFrameBP + int(slot)
			if idx < len(vm.localsStack) {
				value := vm.localsStack[idx]
				if value.Kind != runtime.VMKindBoxed && value.Kind != runtime.VMKindUnset {
					vm.pushVM(value)
					continue
				}
			}
			value, err := vm.getLocalVM(slot)
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.pushVM(value)
		case OpSetLocal:
			slot := instruction.Operands[0]
			value, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			idx := vm.currentFrameBP + int(slot)
			if idx < len(vm.localsStack) {
				cur := vm.localsStack[idx]
				if cur.Kind != runtime.VMKindBoxed {
					vm.localsStack[idx] = value
					if !instruction.Discard {
						vm.pushVM(value)
					}
					continue
				}
			}
			if err := vm.setLocalVM(slot, value); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if !instruction.Discard {
				vm.pushVM(value)
			}
		case OpBuildList:
			count := instruction.Operands[0]
			if count < 0 {
				return vm.runtimeError(*instruction, "list element count out of range")
			}
			elements := make([]runtime.Value, int(count))
			for i := int(count) - 1; i >= 0; i-- {
				value, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				elements[i] = value
			}
			vm.push(&runtime.List{Elements: elements})
		case OpBuildDict:
			count := instruction.Operands[0]
			if count < 0 {
				return vm.runtimeError(*instruction, "dict entry count out of range")
			}
			base := len(vm.stack) - int(2*count)
			if base < 0 {
				return vm.runtimeError(*instruction, "stack underflow")
			}
			d := runtime.NewDictHint(int(count))
			for i := base; i < len(vm.stack); i += 2 {
				key := vm.stack[i].ToValue()
				k, err := native.DictKeyChecked(key)
				if err != nil {
					return vm.callPropagate(*instruction, err)
				}
				d.PutEntry(k, runtime.DictEntry{Key: key, Value: vm.stack[i+1].ToValue()})
			}
			vm.truncateStack(base)
			vm.push(d)
		case OpBuildDictConstKeys:
			if err := vm.buildDictConstKeys(instruction); err != nil {
				return err
			}
		case OpBuildSet:
			count := instruction.Operands[0]
			if count < 0 {
				return vm.runtimeError(*instruction, "set element count out of range")
			}
			elements := make(map[string]runtime.SetEntry, int(count))
			for i := int64(0); i < count; i++ {
				value, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				k, err := native.DictKeyChecked(value)
				if err != nil {
					return vm.callPropagate(*instruction, err)
				}
				elements[k] = runtime.SetEntry{Value: value}
			}
			vm.push(runtime.NewSet(elements))
		case OpIndex:
			if err := vm.index(*instruction); err != nil {
				return err
			}
		case OpContains:
			container, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			needle, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			result, err := vm.contains(needle, container)
			if err != nil {
				return vm.callPropagate(*instruction, err)
			}
			vm.push(result)
		case OpSetIndex:
			nextIP, err := vm.setIndex(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpSlice:
			if err := vm.slice(*instruction); err != nil {
				return err
			}
		case OpIterInit:
			if err := vm.iterInit(*instruction); err != nil {
				return err
			}
		case OpCheckIterable:
			if err := vm.checkIterable(*instruction); err != nil {
				return err
			}
		case OpForRangeIter:
			if err := vm.forRangeIter(*instruction); err != nil {
				return err
			}
		case OpIterNext:
			hasNext, err := vm.iterNext(*instruction)
			if err != nil {
				// A foreign-class __done / __next that threw returns a
				// wrappedError carrying the original vmThrownError; route
				// it to a try / catch via pendingThrow so the user's
				// catch fires. Non-thrown errors bubble out unchanged.
				var thrown vmThrownError
				if errors.As(err, &thrown) {
					captured := thrown.err
					vm.pendingThrow = &captured
					nextIP, perr := vm.jumpToExceptionHandler(*instruction, ip)
					if perr != nil {
						return perr
					}
					ip = nextIP
					continue
				}
				return err
			}
			if !hasNext {
				ip = int(instruction.Operands[0]) - 1
			}
		case OpIterClose:
			if err := vm.iterClose(*instruction); err != nil {
				return err
			}
		case OpTypeAssert:
			if err := vm.typeAssert(*instruction); err != nil {
				return err
			}
		case OpShallowFreeze:
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			locked := vm.lockProgramWrite()
			frozen := runtime.ShallowFreeze(value)
			runtime.UnlockProgramWrite(locked)
			vm.push(frozen)
		case OpMatchListShape:
			if len(instruction.Operands) != 1 {
				return vm.fatalError(*instruction, "match-list-shape instruction has invalid operands")
			}
			expected := instruction.Operands[0]
			vmv, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			ok := false
			if vmv.Kind == runtime.VMKindBoxed {
				if list, isList := vmv.Boxed.(*runtime.List); isList && int64(list.Len()) == expected {
					ok = true
				}
			}
			vm.pushVM(runtime.VMValueBool(ok))
		case OpUnpackList:
			if err := vm.unpackList(*instruction); err != nil {
				return err
			}
		case OpBuildRange:
			if err := vm.buildRange(*instruction); err != nil {
				return err
			}
		case OpExit:
			code, err := vm.popExitCode(*instruction)
			if err != nil {
				return err
			}
			vm.exitLine = instruction.Line
			return ExitError{Code: code}
		case OpCall:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.call(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpTailCall:
			nextIP, err := vm.tailCall(*instruction)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpRange:
			if err := vm.execRange(*instruction, false); err != nil {
				return err
			}
		case OpZRange:
			if err := vm.execRange(*instruction, true); err != nil {
				return err
			}
		case OpTypeOf:
			vmv, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			switch vmv.Kind {
			case runtime.VMKindSmallInt:
				vm.pushVM(runtime.VMValueFromValue(runtime.Type{Name: "int"}))
			case runtime.VMKindBool:
				vm.pushVM(runtime.VMValueFromValue(runtime.Type{Name: "bool"}))
			case runtime.VMKindFloat:
				vm.pushVM(runtime.VMValueFromValue(runtime.Type{Name: "float"}))
			case runtime.VMKindNull, runtime.VMKindUnset:
				vm.pushVM(runtime.VMValueFromValue(runtime.Type{Name: "null"}))
			default:
				value := vmv.ToValue()
				switch v := value.(type) {
				case *runtime.Class:
					vm.push(runtime.Type{Name: v.Name})
				case runtime.BytecodeClass:
					vm.push(runtime.Type{Name: v.Name})
				case runtime.BoundClass:
					vm.push(runtime.Type{Name: runtime.ClassValueName(v.Class)})
				case *runtime.Interface:
					if len(instruction.Operands) > 0 && instruction.Operands[0] == typeOfNamedType {
						vm.push(runtime.Type{Name: v.Name})
					} else {
						vm.push(runtime.Type{Name: v.TypeName()})
					}
				default:
					vm.push(runtime.Type{Name: value.TypeName()})
				}
			}
		case OpDir:
			vmv, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.push(vm.vmDirValue(vmv.ToValue()))
		case OpDump:
			vmv, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.push(runtime.String{Value: native.DumpValue(vmv.ToValue())})
		case OpSelect:
			nextIP, err := vm.executeSelect(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpInstanceOf:
			if err := vm.instanceOf(*instruction); err != nil {
				return err
			}
		case OpInstanceOfLocal:
			if err := vm.instanceOfLocal(instruction); err != nil {
				return err
			}
		case OpCast:
			if code := instruction.Operands[1]; code > 0 && code < int64(len(castCodeKinds)) {
				if n := len(vm.stack); n > 0 && vm.stack[n-1].Kind == castCodeKinds[code] && (len(vm.frames) == 0 || len(vm.frames[len(vm.frames)-1].typeBindings) == 0) {
					continue
				}
			}
			nextIP, err := vm.cast(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpMethodCall:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.methodCall(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpPrimMethod:
			nextIP, err := vm.primMethod(instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpPrimMethodGlobal, OpPrimMethodLocal:
			nextIP, err := vm.primMethodSlot(instruction, ip, instruction.Op == OpPrimMethodGlobal)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallResolvedMethod:
			nextIP, err := vm.callResolvedMethod(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallGuardedMethod:
			nextIP, err := vm.callGuardedMethod(instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallImported:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callImported(instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpGetImportedMember:
			nextIP, err := vm.getImportedMember(instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallImportedStatic:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callImportedStatic(instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallResolvedStatic:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callResolvedStatic(instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpMethodCallSpread:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.methodCallSpread(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpWithEnter:
			nextIP, err := vm.withEnter(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpWithExit:
			nextIP, err := vm.withExit(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpDel:
			if err := vm.execDel(*instruction); err != nil {
				return err
			}
		case OpMethodCallNamed:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.methodCallNamed(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpNativeCall:
			if err := vm.nativeCall(*instruction); err != nil {
				var recoverable recoverableNativeError
				if errors.As(err, &recoverable) {
					nextIP, throwErr := vm.throwRecoverableError(*instruction, ip, recoverable.err)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
					continue
				}
				return err
			}
		case OpNativeCallSpread:
			if err := vm.nativeCallSpread(*instruction); err != nil {
				var recoverable recoverableNativeError
				if errors.As(err, &recoverable) {
					nextIP, throwErr := vm.throwRecoverableError(*instruction, ip, recoverable.err)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
					continue
				}
				return err
			}
		case OpNativeCallNamed:
			if err := vm.nativeCallNamed(*instruction); err != nil {
				var recoverable recoverableNativeError
				if errors.As(err, &recoverable) {
					nextIP, throwErr := vm.throwRecoverableError(*instruction, ip, recoverable.err)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
					continue
				}
				return err
			}
		case OpDefineClass:
			if len(instruction.Operands) != 1 {
				return vm.fatalError(*instruction, "define class instruction has invalid operands")
			}
			classIndex := instruction.Operands[0]
			if classIndex >= 0 && int(classIndex) < len(vm.curMod.Chunk.Classes) {
				classInfo := &vm.curMod.Chunk.Classes[classIndex]
				if err := vm.bindClassStaticCollections(*instruction, &*classInfo); err != nil {
					return err
				}
				if err := vm.checkCrossModuleLinkKinds(*instruction, &*classInfo); err != nil {
					return err
				}
				if err := vm.resolveCrossModuleInterfaceMembers(*instruction, classIndex, &*classInfo); err != nil {
					return err
				}
				if classInfo.DeclMarker > 0 {
					if err := vm.setGlobal(classInfo.DeclMarker-1, runtime.Bool{Value: true}); err != nil {
						return vm.runtimeError(*instruction, "%s", err.Error())
					}
				}
			}
		case OpDecorateFunction:
			if err := vm.decorateInSourceOrder(instruction.Operands[0]); err != nil {
				return err
			}
		case OpDecorateClass:
			if err := vm.decorateClass(instruction.Operands[0]); err != nil {
				return err
			}
		case OpCheckClassDeclared:
			if err := vm.classDeclaredError(instruction.Operands[0]); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpConstructClass:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.constructClass(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpGetField:
			nextIP, err := vm.getField(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpSetField:
			nextIP, err := vm.setField(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallParentConstructor:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callParentConstructor(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallParentMethod:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callParentMethod(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallParentConstructorNamed, OpCallParentMethodNamed:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callParentNamed(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpGetStaticValue:
			nextIP, err := vm.getStaticValue(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpSetStaticValue:
			nextIP, err := vm.setStaticValue(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallStaticMethod:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callStaticMethod(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCallStaticMethodSpread:
			vm.callSiteLine = int(instruction.Line)
			nextIP, err := vm.callStaticMethodSpread(*instruction, ip)
			vm.callSiteLine = 0
			if err != nil {
				return err
			}
			ip = nextIP
		case OpIdentical:
			if err := vm.identical(*instruction); err != nil {
				return err
			}
		case OpImportModule:
			if err := vm.importModule(*instruction); err != nil {
				return err
			}
		case OpLoadModuleValue:
			canonical, err := vm.constantStringAt(*instruction, instruction.Operands[0], "module name must be string")
			if err != nil {
				return err
			}
			if module, ok := vm.moduleValue(canonical); ok {
				vm.push(module)
				break
			}
			vm.push(runtime.Null{})
		case OpImportFrom:
			if err := vm.importFrom(*instruction); err != nil {
				return err
			}
		case OpNativeValue:
			if len(instruction.Operands) != 2 {
				return vm.fatalError(*instruction, "native value instruction has invalid operands")
			}
			canonical, err := vm.constantStringAt(*instruction, instruction.Operands[0], "native value module must be string")
			if err != nil {
				return err
			}
			name, err := vm.constantStringAt(*instruction, instruction.Operands[1], "native value name must be string")
			if err != nil {
				return err
			}
			v, ok := vm.nativeMemberValue(canonical, name)
			if !ok {
				return vm.runtimeError(*instruction, "module %s has no export %s%s", canonical, name, vm.shadowNote(canonical))
			}
			vm.push(v)
		case OpJumpIfArgPresent:
			pending, err := vm.argSlotPending(instruction.Operands[1])
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if !pending {
				ip = int(instruction.Operands[0]) - 1
			}
		case OpStoreDefaultArg, OpCheckFieldDefault:
			var err error
			if instruction.Op == OpStoreDefaultArg {
				err = vm.storeDefaultArg(*instruction)
			} else {
				err = vm.checkFieldDefault(*instruction)
			}
			if err != nil {
				var typed vmTypedError
				if errors.As(err, &typed) {
					nextIP, throwErr := vm.throwTypedError(*instruction, ip, typed)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
					continue
				}
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpFreezeLocal:
			slot := instruction.Operands[0]
			cur, err := vm.getLocalVM(slot)
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			frozen := runtime.FreezeShallowCopy(cur.ToValue())
			if err := vm.setLocalVM(slot, runtime.VMValueFromValue(frozen)); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpCheckUnpackLen:
			v, err := vm.getLocal(instruction.Operands[0])
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			expected := int(instruction.Operands[1])
			list, ok := v.(*runtime.List)
			if !ok {
				return vm.runtimeError(*instruction, "cannot list-destructure %s", v.TypeName())
			}
			if n := list.Len(); n < expected {
				return vm.runtimeError(*instruction, "list has %d elements, destructuring expects %d", n, expected)
			}
		case OpCheckInvokable:
			nextIP, err := vm.checkInvokable(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCheckUnpackDict:
			v, err := vm.getLocal(instruction.Operands[0])
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if _, ok := v.(runtime.Dict); !ok {
				return vm.runtimeError(*instruction, "cannot dict-destructure %s", v.TypeName())
			}
		case OpFormatSpec:
			spec, err := vm.popString(*instruction, "format spec must be string")
			if err != nil {
				return err
			}
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			out, ferr := native.FormatValueWithSpec(value, spec)
			if ferr != nil {
				var typed runtime.TypedError
				if errors.As(ferr, &typed) {
					return vm.callPropagate(*instruction, ferr)
				}
				return vm.runtimeError(*instruction, "%s", ferr.Error())
			}
			vm.push(runtime.String{Value: out})
		case OpMakeClosure:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "make closure instruction has invalid operands")
			}
			funcIndex := instruction.Operands[0]
			upvalueCount := instruction.Operands[1]
			if funcIndex < 0 || int(funcIndex) >= len(vm.curMod.Chunk.Functions) {
				return vm.runtimeError(*instruction, "closure function index out of range")
			}
			if int64(len(instruction.Operands))-2 != upvalueCount {
				return vm.runtimeError(*instruction, "closure upvalue count mismatch")
			}
			upvalues := make([]runtime.Value, upvalueCount)
			for i := int64(0); i < upvalueCount; i++ {
				outerSlot := instruction.Operands[2+i]
				if outerSlot < 0 {
					return vm.runtimeError(*instruction, "closure upvalue slot out of range")
				}
				outerIdx := vm.currentFrameBP + int(outerSlot)
				if outerIdx >= len(vm.localsStack) {
					return vm.runtimeError(*instruction, "closure upvalue slot out of range")
				}
				slot := vm.localsStack[outerIdx]
				var cell *runtime.BytecodeCell
				if slot.Kind == runtime.VMKindBoxed {
					if c, ok := slot.Boxed.(*runtime.BytecodeCell); ok {
						cell = c
					}
				}
				if cell == nil {
					captured := slot.ToValue()
					if acc, ok := captured.(*runtime.StringAccumulator); ok {
						captured = acc.Materialize()
					}
					cell = &runtime.BytecodeCell{Value: captured}
					vm.localsStack[outerIdx] = runtime.VMValueFromValue(cell)
				}
				upvalues[i] = cell
			}
			fn := vm.curMod.Chunk.Functions[funcIndex]
			// Capture enclosing generic frame's type bindings for T-typed params and instanceof T in the closure.
			var capturedBindings map[string]string
			if len(vm.frames) > 0 {
				if outer := vm.frames[len(vm.frames)-1].typeBindings; len(outer) > 0 {
					capturedBindings = make(map[string]string, len(outer))
					for k, v := range outer {
						capturedBindings[k] = v
					}
				}
			}
			if fn.SourceOrderDecorated && upvalueCount == 0 {
				if len(vm.pendingDecorations) > 0 && vm.pendingDecorations[funcIndex] {
					vm.push(vm.bytecodeFunctionValue(funcIndex, true))
					continue
				}
				if decorated, ok := vm.decoratedFuncs[funcIndex]; ok {
					vm.push(decorated)
					continue
				}
			}
			var identity *runtime.FunctionIdentity
			if upvalueCount == 0 && fn.Name == "<closure>" {
				identity = runtime.NewFunctionIdentity()
			}
			vm.push(runtime.BytecodeClosure{
				FunctionIndex: funcIndex,
				Name:          fn.Name,
				Module:        vm.moduleName,
				Upvalues:      upvalues,
				TypeBindings:  capturedBindings,
				Identity:      identity,
			})
		case OpBindFunction:
			if err := vm.bindNestedFunction(*instruction); err != nil {
				return err
			}
		case OpMakeOverloaded:
			if len(instruction.Operands) == 0 {
				return vm.fatalError(*instruction, "make overloaded instruction has no operands")
			}
			for _, idx := range instruction.Operands {
				if idx < 0 || int(idx) >= len(vm.curMod.Chunk.Functions) {
					return vm.runtimeError(*instruction, "overloaded function index out of range")
				}
			}
			vm.push(vm.overloadedValue(instruction.Operands))
		case OpMakeError:
			if err := vm.makeError(*instruction); err != nil {
				return err
			}
		case OpPushExceptionHandler:
			if len(instruction.Operands) != 1 {
				return vm.fatalError(*instruction, "exception handler instruction has invalid operands")
			}
			vm.exceptionHandlers = append(vm.exceptionHandlers, exceptionHandler{
				handlerIP:        int(instruction.Operands[0]),
				frameDepth:       len(vm.frames),
				stackDepth:       len(vm.stack),
				localsStackDepth: len(vm.localsStack),
			})
		case OpPopExceptionHandler:
			if len(vm.exceptionHandlers) == 0 {
				return vm.runtimeError(*instruction, "exception handler stack is empty")
			}
			vm.exceptionHandlers = vm.exceptionHandlers[:len(vm.exceptionHandlers)-1]
		case OpThrow:
			nextIP, err := vm.throw(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpCatch:
			nextIP, err := vm.catchException(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpRethrow:
			nextIP, err := vm.rethrow(*instruction, ip)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpRuntimeError:
			message, err := vm.popString(*instruction, "runtime error message must be string")
			if err != nil {
				return err
			}
			return vm.runtimeError(*instruction, "%s", message)
		case OpMatchError:
			if len(instruction.Operands) != 1 || int(instruction.Operands[0]) >= vm.constantsLen() {
				return vm.fatalError(*instruction, "match error instruction has invalid operands")
			}
			hint, ok := vm.constantValue(instruction.Operands[0]).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "match error hint must be string")
			}
			matchValue, popErr := vm.pop()
			if popErr != nil {
				return vm.runtimeError(*instruction, "%s", popErr.Error())
			}
			msg := fmt.Sprintf("%s; got %s (type: %s)", hint.Value, matchValue.Inspect(), matchValue.TypeName())
			matchErrValue := vm.withErrorStackTrace(runtime.Error{Class: "MatchError", Message: msg}, int(instruction.Line))
			vm.pendingThrow = &matchErrValue
			nextMatchIP, throwErr := vm.jumpToExceptionHandler(*instruction, ip)
			if throwErr != nil {
				return throwErr
			}
			ip = nextMatchIP
		case OpDeferPrint:
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			action := deferredAction{kind: deferKindPrint, value: value, line: int(instruction.Line)}
			if len(instruction.Operands) == 1 {
				action.name = vm.constantValue(instruction.Operands[0]).(runtime.String).Value
			}
			vm.addDefer(action)
		case OpDeferPrintln:
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindPrintln, value: value, line: int(instruction.Line)})
		case OpDeferNativeCall:
			if len(instruction.Operands) != 2 {
				return vm.fatalError(*instruction, "defer native call instruction has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := instruction.Operands[1]
			if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "defer native call name out of range")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer native call name must be string")
			}
			args := make([]runtime.Value, argc)
			for i := int(argc) - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			vm.addDefer(deferredAction{kind: deferKindNative, name: nameConst.Value, args: args, line: int(instruction.Line)})
		case OpDeferFuncCall:
			if len(instruction.Operands) != 2 {
				return vm.fatalError(*instruction, "defer func call instruction has invalid operands")
			}
			funcIdx := instruction.Operands[0]
			argc := instruction.Operands[1]
			if funcIdx < 0 || int(funcIdx) >= len(vm.curMod.Chunk.Functions) {
				return vm.runtimeError(*instruction, "defer func call function index out of range")
			}
			args := make([]runtime.Value, argc)
			for i := int(argc) - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			vm.addDefer(deferredAction{kind: deferKindFunc, funcIdx: funcIdx, args: args, line: int(instruction.Line)})
		case OpDeferMethodCall:
			if len(instruction.Operands) != 2 {
				return vm.fatalError(*instruction, "defer method call instruction has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := instruction.Operands[1]
			if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "defer method call name out of range")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer method call name must be string")
			}
			args := make([]runtime.Value, argc)
			for i := int(argc) - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			receiver, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindMethod, name: nameConst.Value, receiver: receiver, args: args, line: int(instruction.Line)})
		case OpDeferCallableCall:
			if len(instruction.Operands) != 1 {
				return vm.fatalError(*instruction, "defer callable call instruction has invalid operands")
			}
			argc := instruction.Operands[0]
			args := make([]runtime.Value, argc)
			for i := int(argc) - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			callable, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindCallable, value: callable, args: args, line: int(instruction.Line), callee: vm.calleeText(*instruction)})
		case OpDeferNativeCallNamed:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "defer named native call has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "defer named native call argument metadata mismatch")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer named native call name must be string")
			}
			args := make([]runtime.Value, argc)
			for i := argc - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			names, err := vm.readArgNames(*instruction, instruction.Operands[2:])
			if err != nil {
				return err
			}
			vm.addDefer(deferredAction{kind: deferKindNative, name: nameConst.Value, args: args, names: names, line: int(instruction.Line)})
		case OpDeferMethodCallNamed:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "defer named method call has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "defer named method call argument metadata mismatch")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer named method call name must be string")
			}
			args := make([]runtime.Value, argc)
			for i := argc - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			names, err := vm.readArgNames(*instruction, instruction.Operands[2:])
			if err != nil {
				return err
			}
			receiver, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindMethod, name: nameConst.Value, receiver: receiver, args: args, names: names, line: int(instruction.Line)})
		case OpDeferCallableCallNamed:
			if len(instruction.Operands) < 1 {
				return vm.fatalError(*instruction, "defer named callable call has invalid operands")
			}
			argc := int(instruction.Operands[0])
			if len(instruction.Operands) != 1+argc {
				return vm.runtimeError(*instruction, "defer named callable call argument metadata mismatch")
			}
			args := make([]runtime.Value, argc)
			for i := argc - 1; i >= 0; i-- {
				v, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				args[i] = v
			}
			names, err := vm.readArgNames(*instruction, instruction.Operands[1:])
			if err != nil {
				return err
			}
			callable, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindCallable, value: callable, args: args, names: names, line: int(instruction.Line), callee: vm.calleeText(*instruction)})
		case OpDeferFuncCallSpread:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "defer func call-spread instruction has invalid operands")
			}
			funcIdx := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if funcIdx < 0 || int(funcIdx) >= len(vm.curMod.Chunk.Functions) {
				return vm.runtimeError(*instruction, "defer func call function index out of range")
			}
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "defer func call-spread argument metadata mismatch")
			}
			args, names, mask, err := vm.collectDeferSpreadArgs(*instruction, instruction.Operands[2:])
			if err != nil {
				return err
			}
			vm.addDefer(deferredAction{kind: deferKindFunc, funcIdx: funcIdx, args: args, names: names, spreadMask: mask, line: int(instruction.Line)})
		case OpDeferMethodCallSpread:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "defer method call-spread instruction has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "defer method call name out of range")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer method call name must be string")
			}
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "defer method call-spread argument metadata mismatch")
			}
			args, names, mask, err := vm.collectDeferSpreadArgs(*instruction, instruction.Operands[2:])
			if err != nil {
				return err
			}
			receiver, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindMethod, name: nameConst.Value, receiver: receiver, args: args, names: names, spreadMask: mask, line: int(instruction.Line)})
		case OpDeferNativeCallSpread:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "defer native call-spread instruction has invalid operands")
			}
			nameIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if nameIndex < 0 || int(nameIndex) >= vm.constantsLen() {
				return vm.runtimeError(*instruction, "defer native call name out of range")
			}
			nameConst, ok := vm.constantValue(nameIndex).(runtime.String)
			if !ok {
				return vm.runtimeError(*instruction, "defer native call name must be string")
			}
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "defer native call-spread argument metadata mismatch")
			}
			args, names, mask, err := vm.collectDeferSpreadArgs(*instruction, instruction.Operands[2:])
			if err != nil {
				return err
			}
			vm.addDefer(deferredAction{kind: deferKindNative, name: nameConst.Value, args: args, names: names, spreadMask: mask, line: int(instruction.Line)})
		case OpDeferCallableCallSpread:
			if len(instruction.Operands) < 1 {
				return vm.fatalError(*instruction, "defer callable call-spread instruction has invalid operands")
			}
			argc := int(instruction.Operands[0])
			if len(instruction.Operands) != 1+argc {
				return vm.runtimeError(*instruction, "defer callable call-spread argument metadata mismatch")
			}
			args, names, mask, err := vm.collectDeferSpreadArgs(*instruction, instruction.Operands[1:])
			if err != nil {
				return err
			}
			callable, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			vm.addDefer(deferredAction{kind: deferKindCallable, value: callable, args: args, names: names, spreadMask: mask, line: int(instruction.Line), callee: vm.calleeText(*instruction)})
		case OpJump:
			target := int(instruction.Operands[0])
			if target <= ip && profiling.Active.Load() {
				vm.profileSample(int(instruction.Line), false)
			}
			ip = target - 1
		case OpJumpIfFalse:
			value, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			b, ok := value.AsBool()
			if !ok {
				return vm.typedFault(*instruction, "TypeError", fmt.Sprintf("condition must be bool, got %s", value.ToValue().TypeName()))
			}
			if !b {
				ip = int(instruction.Operands[0]) - 1
			}
		case OpPop:
			if _, err := vm.popVM(); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
		case OpDup:
			if len(vm.stack) == 0 {
				return vm.fatalError(*instruction, "stack underflow")
			}
			vm.pushVM(vm.stack[len(vm.stack)-1])
		case OpBindCollectionParams, OpReturn:
			if instruction.Op == OpBindCollectionParams {
				if !vm.frames[len(vm.frames)-1].collectionParamsBound {
					if err := vm.bindCollectionParameters(*instruction); err != nil {
						nextIP, thrown := vm.throwTyped(*instruction, ip, "TypeError", err.Error())
						if thrown != nil {
							return thrown
						}
						ip = nextIP
						continue
					}
				}
				if !vm.frames[len(vm.frames)-1].parameterOnly {
					continue
				}
				function := vm.curMod.Chunk.Functions[instruction.Operands[0]]
				prepared := &runtime.List{}
				for i, slot := range function.ParamSlots {
					value, err := vm.getLocal(slot)
					if err != nil {
						return err
					}
					if function.Variadic && i == len(function.ParamSlots)-1 {
						prepared.Elements = append(prepared.Elements, value.(*runtime.List).Elements...)
					} else {
						prepared.Elements = append(prepared.Elements, value)
					}
				}
				vm.push(prepared)
			}
			if len(vm.frames) == 0 {
				if err := vm.runDefers(*instruction); err != nil {
					return err
				}
				return nil
			}
			valueVM, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			// Deferred-action lists are empty for most frames; popping the
			// level inline skips the call (and its instruction copy).
			if n := len(vm.defers); n > 0 && len(vm.defers[n-1]) == 0 {
				vm.defers = vm.defers[:n-1]
			} else if err := vm.runDefers(*instruction); err != nil {
				// Restore the emptied slot so unwinding this still-live frame does not consume the caller's defers.
				vm.defers = vm.defers[:len(vm.defers)+1]
				return err
			}
			// Read out the frame fields we need without copying the whole
			// struct, then clear references in the slot before shrinking so
			// the popped slot doesn't pin a defunct locals snapshot or
			// generator channel.
			frameIdx := len(vm.frames) - 1
			slot := &vm.frames[frameIdx]
			if slot.meta != nil && slot.meta.returnWiden != "" {
				valueVM = widenVMValue(valueVM, slot.meta.returnWiden)
			}
			if meta := slot.meta; meta != nil && meta.returnSpec != nil && !(meta.returnSpec.kind == vmTypeInt && valueVM.Kind == runtime.VMKindSmallInt) && (!vm.matchVMValueToTypeSpecWith(meta.typeParams, slot.returnCheckBindings(), valueVM, *meta.returnSpec) || !vm.bindVMCollection(valueVM, *meta.returnSpec, meta.typeParams, slot.typeBindings)) && !vm.widenBoundReturn(&valueVM, meta, slot) {
				result := valueVM.ToValue()
				bindings := slot.returnCheckBindings()
				declared, got := vm.qualifyBoundMismatch(vm.boundReturnTypeName(meta.returnSpec.raw, bindings), runtime.CanonicalBindingNames(bindings), result, vm.descriptiveRuntimeTypeName(result))
				return vm.typedFault(*instruction, "TypeError", fmt.Sprintf("%s expects %s return, got %s", slot.functionName, declared, got[0]))
			}
			returnIP := slot.returnIP
			returnOverride := slot.returnOverride
			isImmutableClass := slot.isImmutableClass
			immutableFieldsToLock := slot.immutableFieldsToLock
			lockInstance := slot.lockInstance
			constraintInstance := slot.constraintInstance
			isDestructibleConstructor := slot.isDestructibleConstructor
			negateReturn := slot.negateReturn
			if slot.ownBridgedReturn && valueVM.Kind == runtime.VMKindBoxed {
				valueVM = runtime.VMValueFromValue(vm.OwnBridgedValue(valueVM.Boxed))
			}
			vm.popLocalsStackFrame(slot)
			*slot = callFrame{}
			vm.frames = vm.frames[:frameIdx]
			if constraintInstance != nil {
				if err := vm.checkInstanceClassConstraints(*instruction, constraintInstance); err != nil {
					return err
				}
			}
			// Hot path: a regular return - no override, no error-class
			// reification, no negate, no immutable freeze/field-lock, not a
			// destructor-bearing constructor. Push the VMValue
			// straight back without converting through runtime.Value.
			if returnOverride == nil && !isImmutableClass && immutableFieldsToLock == nil && !negateReturn && !isDestructibleConstructor {
				vm.pushVM(valueVM)
				if inlineExitDepth >= 0 && len(vm.frames) <= inlineExitDepth {
					return nil
				}
				ip = returnIP
				continue
			}
			value := valueVM.ToValue()
			if returnOverride != nil {
				value = returnOverride
			}
			if isDestructibleConstructor {
				if inst, ok := value.(*runtime.Instance); ok {
					vm.trackDestructible(inst)
				}
			}
			if isImmutableClass {
				if inst, ok := value.(*runtime.Instance); ok {
					inst.Frozen = true
				}
			}
			if len(immutableFieldsToLock) > 0 && lockInstance != nil {
				for _, f := range immutableFieldsToLock {
					lockInstance.LockField(f)
				}
			}
			if negateReturn {
				boolValue, ok := value.(runtime.Bool)
				if !ok {
					return vm.runtimeError(*instruction, "comparison operator method must return bool")
				}
				value = runtime.Bool{Value: !boolValue.Value}
			}
			vm.push(value)
			if inlineExitDepth >= 0 && len(vm.frames) <= inlineExitDepth {
				return nil
			}
			ip = returnIP
		case OpYield:
			valueVM, err := vm.popVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if len(vm.frames) == 0 || vm.frames[len(vm.frames)-1].generator == nil {
				return vm.runtimeError(*instruction, "yield can only be used inside a generator function")
			}
			frame := &vm.frames[len(vm.frames)-1]
			if meta := frame.meta; meta != nil && meta.yieldSpec != nil && !(meta.yieldSpec.kind == vmTypeInt && valueVM.Kind == runtime.VMKindSmallInt) && (!vm.matchVMValueToTypeSpecWith(meta.typeParams, frame.returnCheckBindings(), valueVM, *meta.yieldSpec) || !vm.bindVMCollection(valueVM, *meta.yieldSpec, meta.typeParams, frame.typeBindings)) {
				yielded := valueVM.ToValue()
				declared, got := vm.qualifyMismatch(vm.expandTypeAliases(meta.yieldSpec.raw), vm.moduleName, yielded, vm.descriptiveRuntimeTypeName(yielded))
				if bindings := frame.returnCheckBindings(); len(bindings) > 0 {
					written := vm.expandTypeAliases(meta.yieldSpec.raw)
					if bound := vm.boundReturnTypeName(written, bindings); bound != written {
						declared, got = vm.qualifyBoundMismatch(runtime.BoundTypeDisplay(written, bound), runtime.CanonicalBindingNames(bindings), yielded, vm.descriptiveRuntimeTypeName(yielded))
					}
				}
				return vm.typedFault(*instruction, "TypeError", fmt.Sprintf("%s expects %s yield, got %s", frame.functionName, declared, got[0]))
			}
			root := vm.generatorGlobalsRoot(frame.generator)
			if root != nil {
				vm.syncGeneratorGlobalsOut(root)
			}
			resumed := frame.generator.Yield(valueVM.ToValue())
			if root != nil {
				vm.syncGeneratorGlobalsIn(root, resumed)
			}
			vm.pushVM(runtime.VMValueBool(!resumed))
		case OpBitAnd, OpBitOr, OpBitXor, OpLShift, OpRShift:
			nextIP, err := vm.bitwiseInfix(*instruction, ip)
			if err != nil {
				return err
			}
			if nextIP >= 0 {
				ip = nextIP
			}
		case OpBitNot:
			nextIP, err := vm.bitwiseNot(*instruction, ip)
			if err != nil {
				return err
			}
			if nextIP >= 0 {
				ip = nextIP
			}
		case OpNullCoalesce:
			top, err := vm.peekVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if top.Kind != runtime.VMKindNull && top.Kind != runtime.VMKindUnset {
				ip = int(instruction.Operands[0]) - 1
			} else {
				if _, err := vm.popVM(); err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
			}
		case OpOptionalChain:
			top, err := vm.peekVM()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if top.Kind == runtime.VMKindNull || top.Kind == runtime.VMKindUnset {
				ip = int(instruction.Operands[0]) - 1
			}
		case OpCallSpread:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "call-spread instruction has invalid operands")
			}
			funcIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if funcIndex < 0 || int(funcIndex) >= len(vm.curMod.Chunk.Functions) {
				return vm.runtimeError(*instruction, "function index out of range")
			}
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "call-spread argument metadata mismatch")
			}
			args, names, fromSpread, hasNamed, err := vm.collectSpreadCallArgs(*instruction, instruction.Operands[2:], true)
			if err != nil {
				return err
			}
			fn := vm.curMod.Chunk.Functions[funcIndex]
			if hasNamed {
				fa, fnames := dropUnknownSpreadNames(args, names, fromSpread, fn.ParamNames)
				args, err = vm.orderRuntimeArguments(*instruction, &fn, fa, fnames, 0)
				if err != nil {
					return err
				}
			}
			nextIP, err := vm.startFunction(*instruction, ip, &vm.curMod.Chunk.Functions[funcIndex], args, nil)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpConstructClassSpread:
			if len(instruction.Operands) < 2 {
				return vm.fatalError(*instruction, "construct-class-spread instruction has invalid operands")
			}
			classIndex := instruction.Operands[0]
			argc := int(instruction.Operands[1])
			if classIndex < 0 || int(classIndex) >= len(vm.curMod.Chunk.Classes) {
				return vm.runtimeError(*instruction, "class index out of range")
			}
			if err := vm.classDeclaredError(classIndex); err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if len(instruction.Operands) != 2+argc {
				return vm.runtimeError(*instruction, "construct-class-spread argument metadata mismatch")
			}
			args, names, fromSpread, hasNamed, err := vm.collectSpreadCallArgs(*instruction, instruction.Operands[2:], true)
			if err != nil {
				return err
			}
			if classInfo := vm.curMod.Chunk.Classes[classIndex]; hasNamed && len(classInfo.ConstructorIndices) > 1 {
				if _, args, err = vm.selectSpreadOverload(*instruction, plainOverload(classInfo.Name), classInfo.ConstructorIndices, args, names, fromSpread, 1); err != nil {
					return err
				}
			} else if hasNamed && len(classInfo.ConstructorIndices) == 0 && vm.classExtendsBuiltinError(&classInfo) {
				if err := runtime.ErrorMessageNames(classInfo.Name, names); err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
			} else if hasNamed {
				if len(classInfo.ConstructorIndices) != 1 {
					return vm.runtimeError(*instruction, "cannot use named arguments with spread without a single constructor on %s", classInfo.Name)
				}
				ctor := vm.curMod.Chunk.Functions[classInfo.ConstructorIndices[0]]
				ctorParams := ctor.ParamNames
				if len(ctorParams) > 0 {
					ctorParams = ctorParams[1:] // skip the receiver slot
				}
				fa, fnames := dropUnknownSpreadNames(args, names, fromSpread, ctorParams)
				args, err = vm.orderRuntimeArguments(*instruction, &ctor, fa, fnames, 1)
				if err != nil {
					return err
				}
			}
			nextIP, err := vm.constructClassWithArgs(*instruction, ip, classIndex, args, false)
			if err != nil {
				return err
			}
			ip = nextIP
		case OpListConcat:
			n := int(instruction.Operands[0])
			if len(instruction.Operands) != 1+n {
				return vm.fatalError(*instruction, "list-concat instruction has invalid operands")
			}
			segments := make([]*runtime.List, n)
			for i := n - 1; i >= 0; i-- {
				val, err := vm.pop()
				if err != nil {
					return vm.runtimeError(*instruction, "%s", err.Error())
				}
				list, ok := val.(*runtime.List)
				if !ok {
					return vm.runtimeError(atDeferLine(*instruction, int(instruction.Operands[1+i])), "spread element must be a list")
				}
				segments[i] = list
			}
			total := 0
			for _, seg := range segments {
				total += seg.Len()
			}
			result := make([]runtime.Value, 0, total)
			for _, seg := range segments {
				result = append(result, seg.Items()...)
			}
			vm.push(&runtime.List{Elements: result})
		case OpDictSpread:
			if err := vm.dictSpread(*instruction); err != nil {
				return err
			}
		case OpSetSpread:
			if err := vm.setSpread(*instruction); err != nil {
				return err
			}
		case OpAwait:
			value, err := vm.pop()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if task, ok := value.(*runtime.Task); ok {
				result := runtime.AwaitTask(task)
				if result.Err != nil {
					nextIP, throwErr := vm.throwRecoverableError(*instruction, ip, result.Err)
					if throwErr != nil {
						return throwErr
					}
					ip = nextIP
				} else if result.Value == nil {
					vm.push(runtime.Null{})
				} else {
					vm.push(result.Value)
				}
			} else if cancelErr := runtime.AwaitPlainValue(); cancelErr != nil {
				nextIP, throwErr := vm.throwRecoverableError(*instruction, ip, cancelErr)
				if throwErr != nil {
					return throwErr
				}
				ip = nextIP
			} else {
				vm.push(value)
			}
		case OpSetTypeBindings:
			// Operands: [count, paramName1Idx, typeName1Idx, paramName2Idx, typeName2Idx, ...]
			// Peeks at the top of stack; if it is an instance, sets TypeBindings from the
			// declaration annotation, overriding any bindings inferred from constructor args.
			if len(instruction.Operands) < 1 {
				return vm.runtimeError(*instruction, "OpSetTypeBindings: missing operands")
			}
			count := int(instruction.Operands[0])
			if len(instruction.Operands) < 1+count*2 {
				return vm.runtimeError(*instruction, "OpSetTypeBindings: operand count mismatch")
			}
			top, err := vm.peek()
			if err != nil {
				return vm.runtimeError(*instruction, "%s", err.Error())
			}
			if instance, ok := top.(*runtime.Instance); ok {
				for j := 0; j < count; j++ {
					pIdx := instruction.Operands[1+j*2]
					tIdx := instruction.Operands[2+j*2]
					if int(pIdx) >= vm.constantsLen() || int(tIdx) >= vm.constantsLen() {
						return vm.runtimeError(*instruction, "OpSetTypeBindings: constant index out of range")
					}
					paramName, pOK := vm.constantValue(pIdx).(runtime.String)
					typeName, tOK := vm.constantValue(tIdx).(runtime.String)
					if !pOK || !tOK {
						return vm.runtimeError(*instruction, "OpSetTypeBindings: constants must be strings")
					}
					resolved, bound := vm.resolveBoundFrameTypeName(typeName.Value)
					if !bound {
						continue
					}
					if instance.TypeBindings == nil {
						instance.TypeBindings = map[string]string{}
					}
					instance.TypeBindings[paramName.Value] = resolved
				}
				runtime.ResolveInheritedTypeBindings(instance)
				for name, value := range instance.Fields() {
					if !runtime.IsNull(value) {
						if msg, ok := vm.checkFieldWrite(instance, name, &value); !ok {
							return vm.typedFault(*instruction, "TypeError", msg)
						}
					}
				}
			}
		case OpPlantCallTypeBindings:
			// Stages explicit `<TypeArgs>` from a generic function call's
			// `name<T>(args)` syntax into vm.pendingTypeBindings; the next
			// OpCall sees these alongside any closure-inherited bindings
			// and seeds inferTypeBindingsFromLocals with them, giving
			// explicit args strict priority over arg-inferred bindings.
			// Operands match OpSetTypeBindings: [count, pName1Idx,
			// tName1Idx, pName2Idx, tName2Idx, ...].
			if len(instruction.Operands) < 1 {
				return vm.runtimeError(*instruction, "OpPlantCallTypeBindings: missing operands")
			}
			count := int(instruction.Operands[0])
			// A negative count marks a host wrapper's bindings, already canonical in the caller's module.
			canonical := count < 0
			if canonical {
				count = -count
			}
			if len(instruction.Operands) < 1+count*2 {
				return vm.runtimeError(*instruction, "OpPlantCallTypeBindings: operand count mismatch")
			}
			if count > 0 && vm.pendingTypeBindings == nil {
				vm.pendingTypeBindings = map[string]string{}
			}
			for j := 0; j < count; j++ {
				pIdx := instruction.Operands[1+j*2]
				tIdx := instruction.Operands[2+j*2]
				if int(pIdx) >= vm.constantsLen() || int(tIdx) >= vm.constantsLen() {
					return vm.runtimeError(*instruction, "OpPlantCallTypeBindings: constant index out of range")
				}
				paramName, pOK := vm.constantValue(pIdx).(runtime.String)
				typeName, tOK := vm.constantValue(tIdx).(runtime.String)
				if !pOK || !tOK {
					return vm.runtimeError(*instruction, "OpPlantCallTypeBindings: constants must be strings")
				}
				if canonical {
					vm.pendingTypeBindings[paramName.Value] = typeName.Value
				} else if resolved, bound := vm.resolveBoundFrameTypeName(typeName.Value); bound {
					vm.pendingTypeBindings[paramName.Value] = resolved
				}
			}
		case OpPlantIntLiteralArgs:
			vm.pendingLiteralArgs = intLiteralMask(instruction.Operands[1:])
		case OpCheckInterfaceParent:
			if err := vm.checkInterfaceParent(*instruction); err != nil {
				return err
			}
		case OpPlantBranchLiteralArgs:
			vm.pendingLiteralArgs = vm.branchLiteralMask(instruction.Operands)
		case OpPlantCallTypeArgs:
			if len(instruction.Operands) < 1 {
				return vm.runtimeError(*instruction, "OpPlantCallTypeArgs: missing operands")
			}
			count := int(instruction.Operands[0])
			if len(instruction.Operands) < 1+count {
				return vm.runtimeError(*instruction, "OpPlantCallTypeArgs: operand count mismatch")
			}
			names := make([]string, 0, count)
			for j := 0; j < count; j++ {
				tIdx := instruction.Operands[1+j]
				if int(tIdx) >= vm.constantsLen() {
					return vm.runtimeError(*instruction, "OpPlantCallTypeArgs: constant index out of range")
				}
				typeName, ok := vm.constantValue(tIdx).(runtime.String)
				if !ok {
					return vm.runtimeError(*instruction, "OpPlantCallTypeArgs: constants must be strings")
				}
				names = append(names, vm.resolveFrameTypeName(typeName.Value))
			}
			vm.pendingCallTypeArgs = names
		default:
			// Rare opcodes stay out of the switch: adding hot-loop cases shifts code layout.
			if err := vm.execRareOp(*instruction); err != nil {
				return err
			}
		}
	}
	return nil
}

func (vm *VM) boolXor(instruction Instruction) error {
	right, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	l, ok := left.(runtime.Bool)
	if !ok {
		return vm.typedFault(instruction, "TypeError", "left operand must be bool")
	}
	r, ok := right.(runtime.Bool)
	if !ok {
		return vm.typedFault(instruction, "TypeError", "right operand must be bool")
	}
	vm.push(runtime.Bool{Value: l.Value != r.Value})
	return nil
}

func (vm *VM) not(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if nextIP, handled, err := vm.callPrefixOperatorMethod(instruction, ip, value); handled || err != nil {
		return nextIP, err
	}
	boolValue, ok := value.(runtime.Bool)
	if !ok {
		return 0, vm.typedFault(instruction, "TypeError", fmt.Sprintf("! expects bool, got %s", value.TypeName()))
	}
	vm.push(runtime.Bool{Value: !boolValue.Value})
	return ip, nil
}

func (vm *VM) negate(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if nextIP, handled, err := vm.callPrefixOperatorMethod(instruction, ip, value); handled || err != nil {
		return nextIP, err
	}
	switch value := value.(type) {
	case runtime.SmallInt:
		if value.Value == math.MinInt64 {
			vm.push(runtime.Int{Value: new(big.Int).Neg(big.NewInt(value.Value))})
		} else {
			vm.push(runtime.SmallInt{Value: -value.Value})
		}
	case runtime.Int:
		vm.push(runtime.Int{Value: new(big.Int).Neg(value.Value)})
	case runtime.Decimal:
		vm.push(runtime.Decimal{Value: new(big.Rat).Neg(value.Value)})
	case runtime.Float:
		vm.push(runtime.Float{Value: -value.Value})
	default:
		if result, handled, err := native.UnaryMinusValue(value); handled {
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			}
			vm.push(result)
			return ip, nil
		}
		return 0, vm.typedFault(instruction, "TypeError", fmt.Sprintf("- expects numeric value, got %s", value.TypeName()))
	}
	return ip, nil
}

func (vm *VM) callPrefixOperatorMethod(instruction Instruction, ip int, value runtime.Value) (int, bool, error) {
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return ip, false, nil
	}
	methodName, ok := prefixOperatorMethodName(instruction.Op)
	if !ok {
		return ip, false, nil
	}
	if instance.Class.Module != vm.moduleName {
		if vm.moduleLoader == nil {
			return 0, true, vm.runtimeError(instruction, "bytecode module loader is not configured")
		}
		saved := vm.atImplicitCall(instruction.Line)
		result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, methodName, instance, nil, vm)
		vm.callSiteLine = saved
		if err != nil {
			nextIP, perr := vm.propagateModuleError(instruction, ip, err)
			return nextIP, true, perr
		}
		vm.push(result)
		return ip, true, nil
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return 0, true, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
	}
	indices, ok := vm.lookupMethod(classInfo, methodName)
	if !ok {
		return vm.pushForeignDunder(instruction, ip, instance, methodName, nil)
	}
	functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(methodName), indices, nil, 1)
	if err != nil {
		return 0, true, err
	}
	nextIP, err := vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance}, nil)
	return nextIP, true, err
}

func prefixOperatorMethodName(op Op) (string, bool) {
	switch op {
	case OpNot:
		return "__not", true
	case OpNegate:
		return "__neg", true
	default:
		return "", false
	}
}

func (vm *VM) compare(instruction Instruction, ip int) (int, error) {
	right, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	switch instruction.Op {
	case OpLess, OpGreater, OpLessEqual, OpGreaterEqual:
		// Resolution chain mirrors the evaluator's comparisonAttempts:
		// direct dunder, negated inverse on the left, swapped on the right.
		type attempt struct {
			name   string
			recv   runtime.Value
			arg    runtime.Value
			negate bool
		}
		var attempts []attempt
		switch instruction.Op {
		case OpLess:
			attempts = []attempt{{"__lt", left, right, false}, {"__gt", right, left, false}}
		case OpGreater:
			attempts = []attempt{{"__gt", left, right, false}, {"__lt", right, left, false}}
		case OpLessEqual:
			attempts = []attempt{{"__lte", left, right, false}, {"__gt", left, right, true}, {"__lt", right, left, true}}
		case OpGreaterEqual:
			attempts = []attempt{{"__gte", left, right, false}, {"__lt", left, right, true}, {"__gt", right, left, true}}
		}
		for _, at := range attempts {
			instance, ok := at.recv.(*runtime.Instance)
			if !ok {
				continue
			}
			var indices []int64
			if instance.Class.Module == vm.moduleName {
				classInfo, ok := vm.classInfo(instance.Class.Name)
				if !ok {
					return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
				}
				indices, _ = vm.lookupMethod(classInfo, at.name)
			}
			if len(indices) == 0 {
				saved := vm.atImplicitCall(instruction.Line)
				result, handled, err := vm.callForeignDunder(instance, at.name, []runtime.Value{at.arg})
				vm.callSiteLine = saved
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				if !handled {
					continue
				}
				if b, isBool := result.(runtime.Bool); isBool && at.negate {
					result = runtime.Bool{Value: !b.Value}
				}
				vm.push(result)
				return ip, nil
			}
			functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(at.name), indices, []runtime.Value{at.arg}, 1)
			if err != nil {
				return 0, err
			}
			nextIP, err := vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance, at.arg}, nil)
			if err != nil {
				return 0, err
			}
			if at.negate {
				vm.frames[len(vm.frames)-1].negateReturn = true
			}
			return nextIP, nil
		}
		opSymbol := map[Op]string{OpLess: "<", OpGreater: ">", OpLessEqual: "<=", OpGreaterEqual: ">="}[instruction.Op]
		if result, handled, err := native.BinaryOperatorValue(opSymbol, left, right); handled {
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			}
			vm.push(result)
			return ip, nil
		}
		cmp, err := native.NumericCompare(left, right)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		switch instruction.Op {
		case OpLess:
			vm.push(runtime.Bool{Value: cmp < 0})
		case OpGreater:
			vm.push(runtime.Bool{Value: cmp > 0})
		case OpLessEqual:
			vm.push(runtime.Bool{Value: cmp <= 0})
		case OpGreaterEqual:
			vm.push(runtime.Bool{Value: cmp >= 0})
		}
		return ip, nil
	default:
		return 0, vm.runtimeError(instruction, "unknown comparison opcode")
	}
}

func (vm *VM) equal(instruction Instruction, ip int) (int, error) {
	right, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if leftNull, rightNull := runtime.IsNull(left), runtime.IsNull(right); leftNull || rightNull {
		vm.push(runtime.Bool{Value: leftNull && rightNull})
		return ip, nil
	}
	if instance, ok := left.(*runtime.Instance); ok {
		if instance.Class.Module != vm.moduleName {
			if !vm.instanceHasMethod(instance.Class, "__eq") {
				eq, err := vm.deepEqual(left, right)
				if err != nil {
					return vm.propagateModuleError(instruction, ip, err)
				}
				vm.push(runtime.Bool{Value: eq})
				return ip, nil
			}
			if vm.moduleLoader == nil {
				return 0, vm.runtimeError(instruction, "bytecode module loader is not configured")
			}
			saved := vm.atImplicitCall(instruction.Line)
			result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, "__eq", instance, vm.wrapStatefulNativeArgs("", "", []runtime.Value{right}), vm)
			vm.callSiteLine = saved
			if err != nil {
				return vm.propagateModuleError(instruction, ip, err)
			}
			vm.push(result)
			return ip, nil
		}
		classInfo, ok := vm.classInfo(instance.Class.Name)
		if !ok {
			return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
		}
		if indices, ok := vm.lookupMethod(classInfo, "__eq"); ok {
			functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__eq"), indices, []runtime.Value{right}, 1)
			if err != nil {
				return 0, err
			}
			return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance, right}, nil)
		}
		if nextIP, handled, err := vm.pushForeignDunder(instruction, ip, instance, "__eq", []runtime.Value{right}); handled {
			return nextIP, err
		}
	}
	eq, err := vm.deepEqual(left, right)
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	vm.push(runtime.Bool{Value: eq})
	return ip, nil
}

// deepEqual is the == operator's structural comparison: it recurses through containers and instance fields, dispatching a user __eq at every nesting depth so a nested instance compares exactly as it does at top level.
func (vm *VM) deepEqual(left runtime.Value, right runtime.Value) (bool, error) {
	var guard runtime.EqualityGuard
	return vm.deepEqualIn(left, right, &guard, 0)
}

func (vm *VM) deepEqualIn(left runtime.Value, right runtime.Value, guard *runtime.EqualityGuard, depth int) (bool, error) {
	if depth >= runtime.MaxValueDepth {
		return false, runtime.ErrValueTooDeep
	}
	if leftNull, rightNull := runtime.IsNull(left), runtime.IsNull(right); leftNull || rightNull {
		return leftNull && rightNull, nil
	}
	if eq, both := runtime.NumericValuesEqual(left, right); both {
		return eq, nil
	}
	if _, isInstance := left.(*runtime.Instance); !isInstance && runtime.SameReference(left, right) {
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
			eq, err := vm.deepEqualIn(element, rightItems[i], guard, depth+1)
			if err != nil || !eq {
				return eq, err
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
			keyEq, err := vm.deepEqualIn(entry.Key, other.Key, guard, depth+1)
			if err != nil {
				iterErr, equal = err, false
				return false
			}
			valEq, err := vm.deepEqualIn(entry.Value, other.Value, guard, depth+1)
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
			eq, err := vm.deepEqualIn(entry.Value, other.Value, guard, depth+1)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	case runtime.EnumVariant:
		rightValue, ok := right.(runtime.EnumVariant)
		if !ok || !runtime.SameEnumDef(leftValue.Enum, rightValue.Enum) || leftValue.Variant != rightValue.Variant || len(leftValue.Fields) != len(rightValue.Fields) {
			return false, nil
		}
		for i, field := range leftValue.Fields {
			eq, err := vm.deepEqualIn(field, rightValue.Fields[i], guard, depth+1)
			if err != nil || !eq {
				return eq, err
			}
		}
		return true, nil
	case *runtime.Instance:
		return vm.instanceDeepEqual(leftValue, right, guard, depth)
	}
	return primitiveEqual(left, right), nil
}

// instanceDeepEqual dispatches a user __eq if the class declares one, else compares fields structurally.
func (vm *VM) instanceDeepEqual(instance *runtime.Instance, right runtime.Value, guard *runtime.EqualityGuard, depth int) (bool, error) {
	if result, handled, err := vm.invokeInstanceMethod(instance, "__eq", []runtime.Value{right}); err != nil {
		return false, err
	} else if handled {
		boolResult, ok := result.(runtime.Bool)
		if !ok {
			return false, fmt.Errorf("%s.__eq must return bool", instance.Class.Name)
		}
		return boolResult.Value, nil
	}
	if runtime.SameReference(instance, right) {
		return true, nil
	}
	other, ok := right.(*runtime.Instance)
	if !ok || !runtime.SameClassDecl(instance.Class, other.Class) || instance.FieldCount() != other.FieldCount() {
		return false, nil
	}
	if guard.Seen(instance, other, depth) {
		return true, nil
	}
	for name, value := range instance.Fields() {
		otherValue, ok := other.GetField(name)
		if !ok {
			return false, nil
		}
		eq, err := vm.deepEqualIn(value, otherValue, guard, depth+1)
		if err != nil || !eq {
			return eq, err
		}
	}
	return true, nil
}

func (vm *VM) identical(instruction Instruction) error {
	right, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	vm.push(runtime.Bool{Value: runtime.ValuesIdentical(left, right)})
	return nil
}

// pushBuiltinError constructs a built-in error class called as a value, with the same message rules as calling it by name.
func (vm *VM) pushBuiltinError(instruction Instruction, ip int, class string, args []runtime.Value, names []string) (int, error) {
	value, err := builtinErrorValue(class, args, names)
	if err != nil {
		return 0, vm.runtimeError(instruction, "%s", err.Error())
	}
	vm.push(value)
	return ip, nil
}

func builtinErrorValue(class string, args []runtime.Value, names []string) (runtime.Value, error) {
	if err := runtime.ErrorMessageNames(class, names); err != nil {
		return nil, err
	}
	message, _, err := runtime.ErrorMessageArg(class, args)
	if err != nil {
		return nil, err
	}
	return runtime.Error{Class: class, Message: message.Value}, nil
}

func (vm *VM) makeError(instruction Instruction) error {
	if len(instruction.Operands) < 2 {
		return vm.fatalError(instruction, "make error instruction has invalid operands")
	}
	class, err := vm.constantStringAt(instruction, instruction.Operands[0], "error class must be string")
	if err != nil {
		return err
	}
	argc := int(instruction.Operands[1])
	if len(instruction.Operands) > 2 {
		if len(instruction.Operands) != 2+argc {
			return vm.fatalError(instruction, "make error instruction argument metadata mismatch")
		}
		args, names, _, _, err := vm.collectSpreadCallArgs(instruction, instruction.Operands[2:], true)
		if err != nil {
			return err
		}
		if err := runtime.ErrorMessageNames(class, names); err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		message, _, err := runtime.ErrorMessageArg(class, args)
		if err != nil {
			return vm.runtimeError(instruction, "%s", err.Error())
		}
		vm.push(runtime.Error{Class: class, Message: message.Value})
		return nil
	}
	if argc > 1 {
		return vm.runtimeError(instruction, "%s expects zero or one argument", class)
	}
	message := ""
	if argc == 1 {
		value, err := vm.pop()
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		stringValue, ok := value.(runtime.String)
		if !ok {
			return vm.runtimeError(instruction, "%s message must be string", class)
		}
		message = stringValue.Value
	}
	vm.push(runtime.Error{Class: class, Message: message})
	return nil
}

func (vm *VM) importFrom(instruction Instruction) error {
	if len(instruction.Operands) < 3 {
		return vm.fatalError(instruction, "import-from instruction has invalid operands")
	}
	canonical, err := vm.constantStringAt(instruction, instruction.Operands[0], "module name must be string")
	if err != nil {
		return err
	}
	isNative := instruction.Operands[1] != 0
	count := int(instruction.Operands[2])
	if len(instruction.Operands) != 3+2*count {
		return vm.runtimeError(instruction, "import-from instruction operand count mismatch")
	}
	var module *runtime.Module
	if !isNative {
		if vm.moduleLoader == nil {
			return vm.runtimeError(instruction, "bytecode module loader is not configured")
		}
		loaded, err := vm.moduleLoader.LoadModule(canonical, "")
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		module = loaded
	}
	for i := 0; i < count; i++ {
		nameIdx := instruction.Operands[3+2*i]
		slot := instruction.Operands[3+2*i+1]
		name, err := vm.constantStringAt(instruction, nameIdx, "import-from name must be string")
		if err != nil {
			return err
		}
		var value runtime.Value
		if isNative {
			v, ok := vm.nativeMemberValue(canonical, name)
			if !ok && native.IsObjectType(canonical, name) {
				continue
			}
			if !ok {
				return vm.runtimeError(instruction, "from %s import %s: %s is not exported%s", canonical, name, name, vm.shadowNote(canonical))
			}
			value = v
		} else {
			v, ok := module.Exports[name]
			if !ok {
				if _, isAlias := module.TypeAliases[name]; isAlias {
					continue
				}
				if fallback, found := vm.nativeFallbackMember(module, name); found {
					if err := vm.setGlobal(slot, fallback); err != nil {
						return err
					}
					continue
				}
				if native.IsObjectType(canonical, name) {
					continue
				}
				return vm.runtimeError(instruction, "from %s import %s: %s is not exported%s", canonical, name, name, vm.shadowNote(canonical))
			}
			value = v
			if varSlot, isVar := module.Vars[name]; isVar {
				current, _ := vm.moduleExport(module, name)
				if current == nil {
					current = v
				}
				value = &runtime.ImportedVar{Module: module.Canonical, Name: name, Slot: varSlot, Env: module.Env, Initial: current}
			}
		}
		if err := vm.setGlobal(slot, value); err != nil {
			return err
		}
	}
	vm.noteImportRan()
	return nil
}

// nativeMemberValue resolves canonical.name on a native module as a value: a registry function locally, anything else through the stateful native.
func (vm *VM) nativeMemberValue(canonical, name string) (runtime.Value, bool) {
	if fn := vm.natives.LookupKey(native.Key(canonical, name)); fn != nil {
		return runtime.Function{
			Name:      canonical + "." + name,
			NativeKey: canonical + "." + name,
			Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				return fn(args)
			},
		}, true
	}
	if iface := native.ModuleInterfaces(canonical)[name]; iface != nil {
		return iface, true
	}
	if members, ok := vm.statefulNative.(nativeMemberValuer); ok {
		return members.NativeMemberValue(canonical, name)
	}
	if caller := vm.statefulNative; caller != nil {
		return runtime.Function{
			Name:      canonical + "." + name,
			NativeKey: canonical + "." + name,
			Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
				result, err := caller.CallBuiltin(canonical, name, args, nil)
				return result, bridgedError(err)
			},
		}, true
	}
	return nil, false
}

// builtinValue wraps a registry native as a callable value, matching the evaluator's nativeBuiltinValue.
func (vm *VM) builtinValue(canonical, name string) (runtime.Value, bool) {
	fn := vm.natives.LookupKey(native.Key(canonical, name))
	if fn == nil {
		return nil, false
	}
	return runtime.Function{
		Name: canonical + "." + name,
		Native: func(_ *runtime.Instance, args []runtime.Value) (runtime.Value, error) {
			return fn(args)
		},
	}, true
}

func (vm *VM) importModule(instruction Instruction) error {
	if len(instruction.Operands) != 3 {
		return vm.fatalError(instruction, "import module instruction has invalid operands")
	}
	if vm.moduleLoader == nil {
		return vm.runtimeError(instruction, "bytecode module loader is not configured")
	}
	canonical, err := vm.constantStringAt(instruction, instruction.Operands[0], "module name must be string")
	if err != nil {
		return err
	}
	alias, err := vm.constantStringAt(instruction, instruction.Operands[1], "module alias must be string")
	if err != nil {
		return err
	}
	var module *runtime.Module
	if scoped, ok := vm.moduleLoader.(scopedImportLoader); ok {
		module, err = scoped.LoadModuleIn(canonical, alias, vm, vm.holdsLoadLock)
	} else if held, ok := vm.moduleLoader.(heldLockModuleLoader); ok && vm.holdsLoadLock {
		module, err = held.LoadModuleHeld(canonical, alias)
	} else {
		module, err = vm.moduleLoader.LoadModule(canonical, alias)
	}
	if err != nil {
		var thrown vmThrownError
		if errors.As(err, &thrown) {
			return vmThrownError{err: vm.mergeBoundaryFrames(thrown.err, int(instruction.Line))}
		}
		return vm.callPropagate(instruction, err)
	}
	if err := vm.setGlobal(instruction.Operands[2], module.BoundAs(alias)); err != nil {
		return err
	}
	vm.noteImportRan()
	return nil
}

// OnImportsLoaded calls done once the leading import statements of vm's chunk have all run on vm.
func (vm *VM) OnImportsLoaded(done func()) {
	pending := 0
	for _, instruction := range vm.chunk.Instructions {
		if instruction.Op != OpImportModule && instruction.Op != OpImportFrom {
			break
		}
		pending++
	}
	if pending == 0 {
		done()
		return
	}
	vm.importsPending, vm.importsLoaded = pending, done
}

func (vm *VM) noteImportRan() {
	if vm.importsPending == 0 {
		return
	}
	if vm.importsPending--; vm.importsPending == 0 {
		done := vm.importsLoaded
		vm.importsLoaded = nil
		done()
	}
}

func (vm *VM) throw(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if marker, ok := value.(exitMarker); ok {
		return 0, ExitError{Code: marker.code}
	}
	errValue, ok := runtime.AsError(value)
	if !ok {
		return 0, vm.runtimeError(instruction, "throw expects Error, got %s", value.TypeName())
	}
	if errValue.HasStackTrace() && !errValue.TraceSealed() {
		frames, top, linked, _ := vm.snapshotTrace()
		body := vm.traceBody()
		errValue.SealOnRethrow(body, linked || top != 0 || (len(frames) == 0 && body == 0 && vm.traceHost == nil))
	}
	errValue = vm.withErrorStackTrace(errValue, int(instruction.Line))
	vm.pendingThrow = &errValue
	return vm.jumpToExceptionHandler(instruction, ip)
}

func (vm *VM) traceBody() uint64 {
	if vm.detachedID != 0 {
		return vm.detachedID
	}
	return vm.runBody
}

func (vm *VM) throwRecoverableError(instruction Instruction, ip int, err error) (int, error) {
	if code, ok := runtime.SysExitCode(err); ok {
		vm.exitLine = instruction.Line
		return 0, ExitError{Code: code}
	}
	// A vmThrownError carries an original typed throw from another VM; rethrow so catch matches.
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		captured := vm.withBridgedCallerFrames(err, thrown.err, int(instruction.Line))
		vm.pendingThrow = &captured
		return vm.jumpToExceptionHandler(instruction, ip)
	}
	// A cross-module fault surfaced through a native call (json.parseAs -> __deserialize) arrives as *vmRuntimeError; rethrow with its clean message, not the rendered blob.
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		captured := vm.withBridgedCallerFrames(err, rt.toRuntimeError(), int(instruction.Line))
		vm.pendingThrow = &captured
		return vm.jumpToExceptionHandler(instruction, ip)
	}
	errValue := vm.withErrorStackTrace(runtime.NewRecoverableError(err), int(instruction.Line))
	vm.pendingThrow = &errValue
	return vm.jumpToExceptionHandler(instruction, ip)
}

// fatalError wraps a fault as non-catchable so Run() lets it terminate
// the VM rather than routing it to a try/catch. Used for bytecode
// corruption and other conditions where continuing is meaningless.
func (vm *VM) fatalError(instruction Instruction, format string, args ...any) error {
	return vmFatalError{err: vm.runtimeError(instruction, format, args...)}
}

// routeRuntimeFault decides the fate of an error the dispatch loop
// returned. A fatal fault or one with no active handler terminates
// (fatal=true). Otherwise the fault is converted to a catchable
// runtime.Error, installed as the pending throw, and control unwinds to
// the nearest handler; the returned IP is where dispatch resumes. This
// is what makes implicit runtime faults (division by zero, bad index,
// conversion failures) catchable on the VM, matching the evaluator.
func (vm *VM) routeRuntimeFault(loopErr error) (resumeIP int, fatal bool, routeErr error) {
	value, isFatal := vm.faultToRuntimeError(loopErr)
	if isFatal {
		return 0, true, nil
	}
	vm.unwindLine = int32(value.ErrorLine)
	defer func() { vm.unwindLine = 0 }()
	if len(vm.exceptionHandlers) == 0 {
		if err := vm.runUncaughtCleanup(Instruction{}); err != nil {
			return 0, false, err
		}
		return 0, true, nil
	}
	vm.pendingThrow = &value
	nextIP, err := vm.jumpToExceptionHandler(Instruction{}, 0)
	if err != nil {
		return 0, false, err
	}
	return nextIP + 1, false, nil
}

// faultToRuntimeError converts a dispatch-loop error into a catchable
// runtime.Error, reporting whether it is fatal (non-catchable).
func (vm *VM) faultToRuntimeError(loopErr error) (runtime.Error, bool) {
	var thrown vmThrownError
	if errors.As(loopErr, &thrown) {
		return thrown.err, thrown.err.IsFatal()
	}
	var fatalErr vmFatalError
	if errors.As(loopErr, &fatalErr) {
		return runtime.Error{}, true
	}
	var rt *vmRuntimeError
	if errors.As(loopErr, &rt) {
		return rt.toRuntimeError(), false
	}
	full := loopErr.Error()
	msg := cleanRuntimeFaultMessage(full)
	// Preserve the stack trace the dispatch error already carries so a
	// caught runtime fault exposes errors.stackTrace like the evaluator.
	trace := ""
	if idx := strings.Index(full, "\n"); idx >= 0 {
		trace = full[idx+1:]
	}
	return runtime.Error{Class: "RuntimeError", Message: msg, Parents: []string{"RuntimeError", "Error"}, StackTrace: trace}, false
}

func cleanRuntimeFaultMessage(s string) string {
	if idx := strings.Index(s, "\n"); idx >= 0 {
		s = s[:idx]
	}
	return s
}

// boundaryFaultToError extracts the clean catchable runtime.Error from a sub-VM boundary fault (typed throw or non-typed *vmRuntimeError) so a boundary handler re-raises the clean error instead of the rendered "uncaught ..." blob.
func boundaryFaultToError(err error) (runtime.Error, bool) {
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return thrown.err, true
	}
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		return rt.toRuntimeError(), true
	}
	return runtime.Error{}, false
}

func (vm *VM) withErrorStackTrace(err runtime.Error, line int) runtime.Error {
	if !err.HasStackTrace() {
		frames, topLevel, linked, topSource := vm.snapshotTrace()
		if len(frames) == 0 && topLevel == 0 {
			// Top-level throw: show the failing instruction's line.
			topLevel, topSource = line, vm.traceSource()
		}
		err.CallerLinked = linked
		err.TraceFrames = frames
		err.ErrorLine = line
		err.TopLevelLine, err.TopLevelSource = topLevel, topSource
	}
	return err
}

// unwindForExit runs defers frame by frame for sys.exit until a try/finally or with cleanup takes the exit (cleanupIP >= 0); caught reports a deferred throw a live try can handle.
func (vm *VM) unwindForExit(exit ExitError) (result error, caught bool, cleanupIP int) {
	vm.unwindLine = vm.exitLine
	defer func() { vm.unwindLine = 0 }()
	result = exit
	deferFloor, frameFloor := vm.runDeferBaseline, 0
	if vm.runInlineExitDepth >= 0 {
		// An inline run entered from a deferred action sits on a caller frame whose own slot is already being run.
		frameFloor = vm.runInlineExitDepth
		deferFloor = max(deferFloor, frameFloor+1)
	}
	for {
		stop := deferFloor
		if len(vm.exceptionHandlers) > vm.runHandlerBaseline {
			stop = max(stop, vm.exceptionHandlers[len(vm.exceptionHandlers)-1].frameDepth+1)
		}
		if len(vm.defers) <= stop {
			break
		}
		derr := vm.runUnwindDefers(Instruction{})
		for len(vm.frames) > frameFloor && len(vm.frames) >= len(vm.defers) {
			idx := len(vm.frames) - 1
			slot := &vm.frames[idx]
			vm.unwindLine = int32(slot.callLine)
			vm.popLocalsStackFrame(slot)
			*slot = callFrame{}
			vm.frames = vm.frames[:idx]
		}
		if derr == nil {
			continue
		}
		result = derr
		var next ExitError
		if errors.As(derr, &next) {
			continue
		}
		for len(vm.exceptionHandlers) > vm.runHandlerBaseline && vm.exceptionHandlers[len(vm.exceptionHandlers)-1].frameDepth > len(vm.frames) {
			vm.exceptionHandlers = vm.exceptionHandlers[:len(vm.exceptionHandlers)-1]
		}
		if len(vm.exceptionHandlers) > vm.runHandlerBaseline {
			return derr, true, -1
		}
	}
	var final ExitError
	if !errors.As(result, &final) || len(vm.exceptionHandlers) <= vm.runHandlerBaseline {
		return result, false, -1
	}
	handler := vm.exceptionHandlers[len(vm.exceptionHandlers)-1]
	vm.exceptionHandlers = vm.exceptionHandlers[:len(vm.exceptionHandlers)-1]
	for len(vm.frames) > handler.frameDepth && len(vm.frames) > frameFloor {
		idx := len(vm.frames) - 1
		slot := &vm.frames[idx]
		vm.unwindLine = int32(slot.callLine)
		vm.popLocalsStackFrame(slot)
		*slot = callFrame{}
		vm.frames = vm.frames[:idx]
	}
	vm.pendingThrow = &runtime.Error{Class: "Error", Message: final.Error(), Fatal: true}
	vm.pendingExit, vm.pendingExitCode = true, final.Code
	vm.restoreHandlerDepths(handler)
	return nil, false, handler.handlerIP
}

// takePendingExit ends a sys.exit's pass through a cleanup handler.
func (vm *VM) takePendingExit() ExitError {
	code := vm.pendingExitCode
	vm.pendingThrow, vm.pendingExit, vm.pendingExitCode = nil, false, 0
	return ExitError{Code: code}
}

// exitMarker holds a sys.exit in a finally or with cleanup's saved slot so the cleanup's closing throw resumes the exit.
type exitMarker struct{ code int }

func (exitMarker) TypeName() string  { return "exit" }
func (m exitMarker) Inspect() string { return fmt.Sprintf("exit(%d)", m.code) }

func (vm *VM) throwTyped(instruction Instruction, ip int, class, message string) (int, error) {
	errValue := vm.withErrorStackTrace(runtime.Error{Class: class, Message: message}, int(instruction.Line))
	vm.pendingThrow = &errValue
	return vm.jumpToExceptionHandler(instruction, ip)
}

func (vm *VM) throwTypedError(instruction Instruction, ip int, typed vmTypedError) (int, error) {
	errValue := vm.withErrorStackTrace(runtime.Error{Class: typed.class, Message: typed.message, Fields: typed.fields}, int(instruction.Line))
	vm.pendingThrow = &errValue
	return vm.jumpToExceptionHandler(instruction, ip)
}

func (vm *VM) rethrow(instruction Instruction, ip int) (int, error) {
	if vm.pendingThrow == nil {
		return ip, nil
	}
	if vm.pendingExit {
		return 0, vm.takePendingExit()
	}
	return vm.jumpToExceptionHandler(instruction, ip)
}

func (vm *VM) jumpToExceptionHandler(instruction Instruction, ip int) (int, error) {
	if !vm.pendingExit && vm.pendingThrow.IsFatal() {
		// A FatalError skips every catch, finally, with cleanup and deferred call.
		return 0, vm.uncaughtThrowError(instruction, *vm.pendingThrow)
	}
	if len(vm.exceptionHandlers) <= vm.runHandlerBaseline {
		if derr := vm.runUncaughtCleanup(instruction); derr != nil {
			return 0, derr
		}
		return 0, vm.uncaughtThrowError(instruction, *vm.pendingThrow)
	}
	handler := vm.exceptionHandlers[len(vm.exceptionHandlers)-1]
	vm.exceptionHandlers = vm.exceptionHandlers[:len(vm.exceptionHandlers)-1]
	track := len(vm.openGenerators) > 0
	savedLine := vm.unwindLine
	if track && instruction.Line != 0 {
		vm.unwindLine = instruction.Line
	}
	for len(vm.frames) > handler.frameDepth {
		if err := vm.runUnwindDefers(instruction); err != nil && !vm.adoptCleanupFault(err) {
			vm.unwindLine = savedLine
			return 0, err
		}
		idx := len(vm.frames) - 1
		slot := &vm.frames[idx]
		if track {
			vm.unwindLine = int32(slot.callLine)
		}
		vm.popLocalsStackFrame(slot)
		*slot = callFrame{}
		vm.frames = vm.frames[:idx]
	}
	vm.restoreHandlerDepths(handler)
	vm.unwindLine = savedLine
	return handler.handlerIP - 1, nil
}

// runUncaughtCleanup runs this run's defers before an uncaught error leaves it; vm.frames stay for the trace.
func (vm *VM) runUncaughtCleanup(instruction Instruction) error {
	for len(vm.defers) > vm.runDeferBaseline {
		if derr := vm.runUnwindDefers(instruction); derr != nil {
			return derr
		}
	}
	return nil
}

func (vm *VM) restoreHandlerDepths(handler exceptionHandler) {
	if len(vm.openGenerators) > 0 {
		if err := vm.closeOpenGenerators(math.MaxInt, len(vm.exceptionHandlers), 0); err != nil {
			vm.adoptCleanupFault(err)
		}
	}
	if len(vm.stack) > handler.stackDepth {
		vm.truncateStack(handler.stackDepth)
	}
	if len(vm.localsStack) > handler.localsStackDepth {
		clear(vm.localsStack[handler.localsStackDepth:])
		vm.localsStack = vm.localsStack[:handler.localsStackDepth]
	}
	if len(vm.frames) > 0 {
		vm.currentFrameBP = vm.frames[len(vm.frames)-1].basePointer
	} else {
		vm.currentFrameBP = 0
	}
}

func (vm *VM) catchException(instruction Instruction, ip int) (int, error) {
	if len(instruction.Operands) != 3 {
		return 0, vm.fatalError(instruction, "catch instruction has invalid operands")
	}
	if vm.pendingThrow == nil {
		return ip, nil
	}
	nextIP := int(instruction.Operands[0])
	typeIndex := instruction.Operands[1]
	slot := instruction.Operands[2]
	if vm.pendingExit && typeIndex < 0 && slot >= 0 {
		marker := exitMarker{code: vm.takePendingExit().Code}
		if err := vm.setLocal(slot, marker); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		return ip, nil
	}
	// Fatal errors are never caught, not even by catch(any); skip this
	// clause so the pending throw propagates to the top.
	if vm.pendingThrow.IsFatal() {
		return nextIP - 1, nil
	}
	if typeIndex >= 0 {
		target, err := vm.constantStringAt(instruction, typeIndex, "catch type must be string")
		if err != nil {
			return 0, err
		}
		if !vm.catchTypeMatches(instruction, *vm.pendingThrow, target) {
			return nextIP - 1, nil
		}
	}
	caught := *vm.pendingThrow
	vm.pendingThrow = nil
	caught.SealOnCatch(vm.traceBody())
	if slot >= 0 {
		if err := vm.setLocal(slot, runtime.ErrorObject(caught)); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
	}
	return ip, nil
}

func (vm *VM) catchTypeMatches(instruction Instruction, thrown runtime.Error, target string) bool {
	if arms, ok := vmSplitTopLevelUnion(target); ok {
		for _, arm := range arms {
			if vm.catchTypeMatches(instruction, thrown, arm) {
				return true
			}
		}
		return false
	}
	if members, ok := runtime.SplitTopLevelIntersection(target); ok {
		for _, member := range members {
			if !vm.catchTypeMatches(instruction, thrown, member) {
				return false
			}
		}
		return true
	}
	base := strings.TrimPrefix(target, "?")
	if name, _, ok := vmSplitGenericTypeName(base); ok {
		base = name
	}
	if base == "any" || vm.errorValueMatches(thrown, base) {
		return true
	}
	// Only user error instances can implement an interface.
	if thrown.Object == nil {
		return false
	}
	depth := len(vm.stack)
	vm.push(runtime.ErrorObject(thrown))
	vm.push(runtime.String{Value: target})
	if err := vm.instanceOf(Instruction{Op: OpInstanceOf, Line: instruction.Line, Column: instruction.Column}); err != nil {
		vm.stack = vm.stack[:depth]
		return false
	}
	result, err := vm.pop()
	matched, ok := result.(runtime.Bool)
	return err == nil && ok && matched.Value
}

func (vm *VM) binaryNumeric(instruction Instruction, ip int) (int, error) {
	right, err := vm.popVM()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.popVM()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if left.Kind == runtime.VMKindSmallInt && right.Kind == runtime.VMKindSmallInt {
		if err := vm.smallIntBinary(instruction, left.I64, right.I64); err != nil {
			return 0, err
		}
		return ip, nil
	}
	if left.Kind == runtime.VMKindFloat && right.Kind == runtime.VMKindFloat {
		l, _ := left.AsFloat()
		r, _ := right.AsFloat()
		if err := vm.floatBinary(instruction, runtime.Float{Value: l}, runtime.Float{Value: r}); err != nil {
			return 0, err
		}
		return ip, nil
	}
	leftV := left.ToValue()
	rightV := right.ToValue()
	if nextIP, handled, err := vm.callBinaryOperatorMethod(instruction, ip, leftV, rightV); handled || err != nil {
		return nextIP, err
	}
	if err := vm.binaryNumericValues(instruction, leftV, rightV); err != nil {
		return 0, err
	}
	return ip, nil
}

func (vm *VM) binaryNumericValues(instruction Instruction, left runtime.Value, right runtime.Value) error {
	// Fast path: both SmallInt - zero allocation for common integer arithmetic.
	if l, ok := left.(runtime.SmallInt); ok {
		if r, ok := right.(runtime.SmallInt); ok {
			return vm.smallIntBinary(instruction, l.Value, r.Value)
		}
		if r, ok := right.(runtime.Int); ok {
			return vm.intBinary(instruction, runtime.Int{Value: big.NewInt(l.Value)}, r)
		}
		if r, ok := right.(runtime.Decimal); ok {
			return vm.decimalBinary(instruction, native.SmallIntToDecimal(l), r)
		}
		if r, ok := right.(runtime.Float); ok {
			return vm.floatBinary(instruction, intToFloatVal(left), r)
		}
	}
	if l, ok := left.(runtime.Decimal); ok {
		if r, ok := right.(runtime.SmallInt); ok {
			return vm.decimalBinary(instruction, l, native.SmallIntToDecimal(r))
		}
		switch r := right.(type) {
		case runtime.Int:
			return vm.decimalBinary(instruction, l, native.IntToDecimal(r))
		case runtime.Decimal:
			return vm.decimalBinary(instruction, l, r)
		case runtime.Float:
			return vm.decimalFloatArithError(instruction, left, right)
		}
	}
	if l, ok := left.(runtime.Int); ok {
		if r, ok := right.(runtime.SmallInt); ok {
			return vm.intBinary(instruction, l, runtime.Int{Value: big.NewInt(r.Value)})
		}
		switch r := right.(type) {
		case runtime.Decimal:
			return vm.decimalBinary(instruction, native.IntToDecimal(l), r)
		case runtime.Int:
			return vm.intBinary(instruction, l, r)
		case runtime.Float:
			return vm.floatBinary(instruction, intToFloatVal(left), r)
		}
	}
	if l, ok := left.(runtime.Float); ok {
		switch r := right.(type) {
		case runtime.Float:
			return vm.floatBinary(instruction, l, r)
		case runtime.SmallInt, runtime.Int:
			return vm.floatBinary(instruction, l, intToFloatVal(right))
		case runtime.Decimal:
			return vm.decimalFloatArithError(instruction, left, right)
		}
	}
	if isNumericValue(left) && isNumericValue(right) {
		return vm.decimalFloatArithError(instruction, left, right)
	}
	if result, handled, err := native.BinaryOperatorValue(binaryOpSymbol(instruction.Op), left, right); handled {
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		vm.push(result)
		return nil
	}
	return vm.callPropagate(instruction, native.UnsupportedOperandsError(binaryOpSymbol(instruction.Op), left.TypeName(), right.TypeName()))
}

func intToFloatVal(v runtime.Value) runtime.Float {
	f, _ := runtime.NumericToFloat(v)
	return runtime.Float{Value: f}
}

// decimalFloatArithError reports the precision wall: arithmetic mixing decimal
// and float, which would silently lose decimal exactness. Comparisons are fine.
func (vm *VM) decimalFloatArithError(instruction Instruction, left, right runtime.Value) error {
	return vm.typedFault(instruction, "TypeError", fmt.Sprintf("cannot mix decimal and float in %s (got %s and %s): cast one side - 'as float' drops decimal exactness, 'as decimal' adopts the float's imprecision", binaryOpSymbol(instruction.Op), left.TypeName(), right.TypeName()))
}

// compareJumpIntFallback handles the fused integer compare-and-branch opcodes
// for non-SmallInt operands (e.g., runtime.Int after overflow). The SmallInt
// fast path is inlined directly into the Run() dispatch.
func (vm *VM) compareJumpIntFallback(instruction Instruction, ip int) (int, error) {
	var cmpOp Op
	jumpIfTrue := false
	switch instruction.Op {
	case OpJumpIfNotLessInt:
		cmpOp = OpLess
	case OpJumpIfNotLessEqualInt:
		cmpOp = OpLessEqual
	case OpJumpIfNotGreaterInt:
		cmpOp = OpGreater
	case OpJumpIfNotGreaterEqualInt:
		cmpOp = OpGreaterEqual
	case OpJumpIfNotEqualInt:
		cmpOp = OpEqual
	case OpJumpIfEqualInt:
		cmpOp = OpEqual
		jumpIfTrue = true
	}
	genericOp := instruction
	genericOp.Op = cmpOp
	var nextIP int
	var err error
	if cmpOp == OpEqual {
		nextIP, err = vm.equal(genericOp, ip)
	} else {
		nextIP, err = vm.compare(genericOp, ip)
	}
	if err != nil {
		return ip, err
	}
	value, err := vm.pop()
	if err != nil {
		return ip, vm.callPropagate(instruction, err)
	}
	b, ok := value.(runtime.Bool)
	if !ok {
		return ip, vm.runtimeError(instruction, "compare result must be bool")
	}
	shouldJump := b.Value
	if !jumpIfTrue {
		shouldJump = !b.Value
	}
	if shouldJump {
		return int(instruction.Operands[0]) - 1, nil
	}
	return nextIP, nil
}

// appendStringConstSlow reads and writes a local through its closure cell, which the inline path does not unwrap.
func (vm *VM) appendStringConstSlow(instruction Instruction, ip int, lit runtime.String, isLocal bool, push bool) (int, error) {
	slot := instruction.Operands[0]
	var cur runtime.VMValue
	if isLocal {
		value, err := vm.getLocalVM(slot)
		if err != nil {
			return ip, vm.runtimeError(instruction, "%s", err.Error())
		}
		cur = value
	} else {
		value, err := vm.getGlobalVM(slot)
		if err != nil {
			return ip, vm.runtimeError(instruction, "%s", err.Error())
		}
		cur = value
	}
	vm.pushVM(cur)
	vm.pushVM(runtime.VMValueFromValue(lit))
	nextIP, err := vm.add(instruction, ip)
	if err != nil {
		return ip, err
	}
	result, err := vm.popVM()
	if err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	if isLocal {
		if err := vm.setLocalVM(slot, result); err != nil {
			return ip, vm.runtimeError(instruction, "%s", err.Error())
		}
	} else if err := vm.setGlobalVM(slot, result); err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	if push {
		vm.pushVM(result)
	}
	return nextIP, nil
}

// localIntConstSlow covers a captured or big-int local and a result outside 64 bits.
func (vm *VM) localIntConstSlow(instruction Instruction) error {
	value, err := vm.getLocalVM(instruction.Operands[0])
	if err != nil {
		return vm.runtimeError(instruction, "%s", err.Error())
	}
	generic := instruction
	generic.Op = OpAdd
	if instruction.Op == OpLocalSubIntConst {
		generic.Op = OpSub
	}
	return vm.binaryNumericValues(generic, value.ToValue(), runtime.SmallInt{Value: instruction.Operands[1]})
}

func (vm *VM) localCmpIntGlobalSlow(instruction Instruction, ip int) (int, error) {
	local, err := vm.getLocalVM(instruction.Operands[1])
	if err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	global, err := vm.getGlobalVM(instruction.Operands[2])
	if err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	vm.pushVM(local)
	vm.pushVM(global)
	generic := instruction
	generic.Op = Op(instruction.Operands[3])
	return vm.compareJumpIntFallback(generic, ip)
}

// intCompareHolds reports whether a compare-and-jump op would fall through (not jump) for l and r.
func intCompareHolds(op Op, l, r int64) bool {
	switch op {
	case OpJumpIfNotLessInt:
		return l < r
	case OpJumpIfNotLessEqualInt:
		return l <= r
	case OpJumpIfNotGreaterInt:
		return l > r
	case OpJumpIfNotGreaterEqualInt:
		return l >= r
	case OpJumpIfNotEqualInt:
		return l == r
	case OpJumpIfEqualInt:
		return l != r
	}
	return true
}

func (vm *VM) localCmpIntConstSlow(instruction Instruction, ip int) (int, error) {
	value, err := vm.getLocalVM(instruction.Operands[1])
	if err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	vm.pushVM(value)
	vm.pushVM(runtime.VMValueSmallInt(instruction.Operands[2]))
	generic := instruction
	generic.Op = Op(instruction.Operands[3])
	return vm.compareJumpIntFallback(generic, ip)
}

// modJumpFallback covers a captured or big-int local, which the inline path cannot read.
func (vm *VM) modJumpFallback(instruction Instruction, ip int) (int, error) {
	value, err := vm.getLocalVM(instruction.Operands[1])
	if err != nil {
		return ip, vm.runtimeError(instruction, "%s", err.Error())
	}
	modOp := instruction
	modOp.Op = OpMod
	if err := vm.binaryNumericValues(modOp, value.ToValue(), runtime.SmallInt{Value: instruction.Operands[2]}); err != nil {
		return ip, err
	}
	result, err := vm.pop()
	if err != nil {
		return ip, vm.callPropagate(instruction, err)
	}
	var isZero bool
	switch r := result.(type) {
	case runtime.SmallInt:
		isZero = r.Value == 0
	case runtime.Int:
		isZero = r.Value.Sign() == 0
	default:
		return ip, vm.runtimeError(instruction, "modulo result must be int")
	}
	if isZero == (instruction.Op == OpJumpIfModZero) {
		return int(instruction.Operands[0]) - 1, nil
	}
	return ip, nil
}

// intSelfArith handles the fused self-update integer arithmetic opcodes
// (OpAdd/SubLocalIntLocal, OpAdd/SubLocalIntConst, and Global mirrors). The
// opcode reads the destination slot, applies the right-hand operand, stores
// the result back, and pushes it onto the stack.
func (vm *VM) intSelfArith(instruction Instruction) error {
	if len(instruction.Operands) != 2 {
		return vm.fatalError(instruction, "int self-arith has invalid operands")
	}
	dst := instruction.Operands[0]
	rhsOperand := instruction.Operands[1]
	var lhs runtime.Value
	var err error
	isGlobal := false
	switch instruction.Op {
	case OpAddLocalIntLocal, OpSubLocalIntLocal, OpAddLocalIntConst, OpSubLocalIntConst,
		OpAddLocalIntGlobal, OpSubLocalIntGlobal:
		lhs, err = vm.getLocal(dst)
	case OpAddGlobalIntGlobal, OpSubGlobalIntGlobal, OpAddGlobalIntConst, OpSubGlobalIntConst,
		OpAddGlobalIntLocal, OpSubGlobalIntLocal:
		lhs, err = vm.getGlobal(dst)
		isGlobal = true
	default:
		return vm.runtimeError(instruction, "unknown int self-arith opcode")
	}
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	var rhs runtime.Value
	switch instruction.Op {
	case OpAddLocalIntLocal, OpSubLocalIntLocal,
		OpAddGlobalIntLocal, OpSubGlobalIntLocal:
		rhs, err = vm.getLocal(rhsOperand)
	case OpAddGlobalIntGlobal, OpSubGlobalIntGlobal,
		OpAddLocalIntGlobal, OpSubLocalIntGlobal:
		rhs, err = vm.getGlobal(rhsOperand)
	default:
		rhs = runtime.SmallInt{Value: rhsOperand}
	}
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	subtract := false
	switch instruction.Op {
	case OpSubLocalIntLocal, OpSubLocalIntConst, OpSubGlobalIntGlobal, OpSubGlobalIntConst,
		OpSubGlobalIntLocal, OpSubLocalIntGlobal:
		subtract = true
	}
	result, err := addOrSubInt(lhs, rhs, subtract)
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	if isGlobal {
		if err := vm.setGlobal(dst, result); err != nil {
			return vm.callPropagate(instruction, err)
		}
	} else {
		if err := vm.setLocal(dst, result); err != nil {
			return vm.callPropagate(instruction, err)
		}
	}
	if !instruction.Discard {
		vm.push(result)
	}
	return nil
}

// addOrSubInt computes a+b or a-b with SmallInt fast path and big.Int overflow
// fallback. Returns an error if either operand is not an integer.
func addOrSubInt(a, b runtime.Value, subtract bool) (runtime.Value, error) {
	al, aOK := a.(runtime.SmallInt)
	bl, bOK := b.(runtime.SmallInt)
	if aOK && bOK {
		if subtract {
			v := al.Value - bl.Value
			if (al.Value^bl.Value)&(al.Value^v) < 0 {
				return runtime.Int{Value: new(big.Int).Sub(big.NewInt(al.Value), big.NewInt(bl.Value))}, nil
			}
			return runtime.SmallInt{Value: v}, nil
		}
		v := al.Value + bl.Value
		if (al.Value^v)&(bl.Value^v) < 0 {
			return runtime.Int{Value: new(big.Int).Add(big.NewInt(al.Value), big.NewInt(bl.Value))}, nil
		}
		return runtime.SmallInt{Value: v}, nil
	}
	// Slow path: promote both operands to big.Int.
	aBig, aok := intToBigInt(a)
	bBig, bok := intToBigInt(b)
	if !aok || !bok {
		op := "+"
		if subtract {
			op = "-"
		}
		return nil, native.UnsupportedOperandsError(op, a.TypeName(), b.TypeName())
	}
	result := new(big.Int)
	if subtract {
		result.Sub(aBig, bBig)
	} else {
		result.Add(aBig, bBig)
	}
	if result.IsInt64() {
		return runtime.SmallInt{Value: result.Int64()}, nil
	}
	return runtime.Int{Value: result}, nil
}

func intToBigInt(v runtime.Value) (*big.Int, bool) {
	switch x := v.(type) {
	case runtime.SmallInt:
		return big.NewInt(x.Value), true
	case runtime.Int:
		return x.Value, true
	}
	return nil, false
}

func (vm *VM) updateIntSlot(instruction Instruction) error {
	if len(instruction.Operands) != 1 {
		return vm.fatalError(instruction, "integer slot update has invalid operands")
	}
	slot := instruction.Operands[0]
	var old runtime.VMValue
	var err error
	switch instruction.Op {
	case OpIncLocalInt, OpDecLocalInt:
		old, err = vm.getLocalVM(slot)
	case OpIncGlobalInt, OpDecGlobalInt:
		old, err = vm.getGlobalVM(slot)
	default:
		return vm.runtimeError(instruction, "unknown integer slot update opcode")
	}
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	delta := int64(1)
	if instruction.Op == OpDecLocalInt || instruction.Op == OpDecGlobalInt {
		delta = -1
	}
	var next runtime.VMValue
	if old.Kind == runtime.VMKindSmallInt {
		nv := old.I64 + delta
		if (old.I64^nv)&(delta^nv) < 0 {
			next = runtime.VMValueFromValue(runtime.Int{Value: new(big.Int).Add(big.NewInt(old.I64), big.NewInt(delta))})
		} else {
			next = runtime.VMValueSmallInt(nv)
		}
	} else {
		nextVal, err := updatedIntValue(instruction, old.ToValue())
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		next = runtime.VMValueFromValue(nextVal)
	}
	switch instruction.Op {
	case OpIncLocalInt, OpDecLocalInt:
		if err := vm.setLocalVM(slot, next); err != nil {
			return vm.callPropagate(instruction, err)
		}
	case OpIncGlobalInt, OpDecGlobalInt:
		if err := vm.setGlobalVM(slot, next); err != nil {
			return vm.callPropagate(instruction, err)
		}
	}
	if !instruction.Discard {
		vm.pushVM(old)
	}
	return nil
}

func updatedIntValue(instruction Instruction, old runtime.Value) (runtime.Value, error) {
	delta := int64(1)
	if instruction.Op == OpDecLocalInt || instruction.Op == OpDecGlobalInt {
		delta = -1
	}
	switch value := old.(type) {
	case runtime.SmallInt:
		next := value.Value + delta
		if (value.Value^next)&(delta^next) < 0 {
			return runtime.Int{Value: new(big.Int).Add(big.NewInt(value.Value), big.NewInt(delta))}, nil
		}
		return runtime.SmallInt{Value: next}, nil
	case runtime.Int:
		return runtime.Int{Value: new(big.Int).Add(value.Value, big.NewInt(delta))}, nil
	default:
		return nil, native.UnsupportedOperandsError(binaryOpSymbol(instruction.Op), old.TypeName(), "int")
	}
}

func (vm *VM) appendListSlot(instruction Instruction) error {
	if len(instruction.Operands) != 1 {
		return vm.fatalError(instruction, "list append slot update has invalid operands")
	}
	value, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	slot := instruction.Operands[0]
	var current runtime.Value
	switch instruction.Op {
	case OpAppendLocalList:
		current, err = vm.getLocal(slot)
	case OpAppendGlobalList:
		current, err = vm.getGlobal(slot)
	default:
		return vm.runtimeError(instruction, "unknown list append slot update opcode")
	}
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	list, ok := current.(*runtime.List)
	if !ok {
		return vm.runtimeError(instruction, "list append requires list, got %s", current.TypeName())
	}
	if list.Frozen {
		return vmTypedError{class: "ImmutableError", message: "cannot modify frozen list"}
	}
	if len(runtime.CollectionElementTypes(list)) > 0 && !vm.collectionWriteMatches(list, 0, value) {
		return vmTypedError{class: "TypeError", message: fmt.Sprintf("cannot push %s to list<%s>", runtime.ElementValueNameWith(value, runtime.CollectionElementTypes(list)[0], vm.callableShapes), runtime.ElementTagFor(value, runtime.CollectionElementTypes(list)[0]))}
	}
	locked := vm.lockProgramWrite()
	if runtime.AsyncActive() {
		list.Append(value)
	} else {
		list.Elements = append(list.Elements, value)
	}
	runtime.UnlockProgramWrite(locked)
	switch instruction.Op {
	case OpAppendLocalList:
		if err := vm.setLocal(slot, list); err != nil {
			return vm.callPropagate(instruction, err)
		}
	case OpAppendGlobalList:
		if vm.slotHoldsImportedVar(slot) {
			break
		}
		if err := vm.setGlobal(slot, list); err != nil {
			return vm.callPropagate(instruction, err)
		}
	}
	if !instruction.Discard {
		vm.push(list)
	}
	return nil
}

// smallIntBinary performs arithmetic on two int64 values, promoting to big.Int on overflow.
func (vm *VM) smallIntBinary(instruction Instruction, l int64, r int64) error {
	switch instruction.Op {
	case OpAdd:
		result := l + r
		// Overflow: same-sign operands produce opposite-sign result.
		if (l^result)&(r^result) < 0 {
			vm.push(runtime.Int{Value: new(big.Int).Add(big.NewInt(l), big.NewInt(r))})
		} else {
			vm.push(runtime.SmallInt{Value: result})
		}
	case OpSub:
		result := l - r
		// Overflow: different-sign operands produce opposite sign from l.
		if (l^r)&(l^result) < 0 {
			vm.push(runtime.Int{Value: new(big.Int).Sub(big.NewInt(l), big.NewInt(r))})
		} else {
			vm.push(runtime.SmallInt{Value: result})
		}
	case OpMul:
		result, fits := runtime.MulInt64(l, r)
		if !fits {
			vm.push(runtime.Int{Value: new(big.Int).Mul(big.NewInt(l), big.NewInt(r))})
		} else {
			vm.push(runtime.SmallInt{Value: result})
		}
	case OpDiv:
		return vm.decimalBinary(instruction, native.SmallIntToDecimal(runtime.SmallInt{Value: l}), native.SmallIntToDecimal(runtime.SmallInt{Value: r}))
	case OpIntDiv:
		if r == 0 {
			return vm.runtimeError(instruction, "integer division by zero")
		}
		// math.MinInt64 / -1 is the only overflow case for int64 division.
		if l == math.MinInt64 && r == -1 {
			vm.push(runtime.Int{Value: new(big.Int).Neg(big.NewInt(l))})
		} else {
			q := l / r
			rem := l - q*r
			if rem != 0 && ((l < 0) != (r < 0)) {
				q--
			}
			vm.push(runtime.SmallInt{Value: q})
		}
	case OpMod:
		if r == 0 {
			return vm.runtimeError(instruction, "modulo by zero")
		}
		m := l % r
		if m != 0 && ((l < 0) != (r < 0)) {
			m += r
		}
		vm.push(runtime.SmallInt{Value: m})
	case OpPow:
		if r < 0 {
			return vm.runtimeError(instruction, "exponent must be a non-negative int64")
		}
		if err := native.CheckPowBits(big.NewInt(l), big.NewInt(r)); err != nil {
			return vm.callPropagate(instruction, err)
		}
		result := new(big.Int).Exp(big.NewInt(l), big.NewInt(r), nil)
		if result.IsInt64() {
			vm.push(runtime.SmallInt{Value: result.Int64()})
		} else {
			vm.push(runtime.Int{Value: result})
		}
	default:
		return vm.runtimeError(instruction, "unsupported operator %s for int values", binaryOpSymbol(instruction.Op))
	}
	return nil
}

func isNumericValue(value runtime.Value) bool {
	switch value.(type) {
	case runtime.SmallInt, runtime.Int, runtime.Decimal, runtime.Float:
		return true
	default:
		return false
	}
}

// genericArithOp maps a specialised arithmetic opcode to the generic one it stands for.
func genericArithOp(op Op) Op {
	switch op {
	case OpAddInt, OpAddString, OpAddStringConst, OpAppendStringConst, OpAppendGlobalStringConst, OpAppendStringConstStmt, OpAppendGlobalStringConstStmt,
		OpAddLocalIntLocal, OpAddLocalIntConst, OpAddGlobalIntGlobal, OpAddGlobalIntConst, OpAddGlobalIntLocal, OpAddLocalIntGlobal,
		OpLocalAddIntConst, OpIncLocalInt, OpIncGlobalInt:
		return OpAdd
	case OpSubInt, OpSubLocalIntLocal, OpSubLocalIntConst, OpSubGlobalIntGlobal, OpSubGlobalIntConst, OpSubGlobalIntLocal, OpSubLocalIntGlobal,
		OpLocalSubIntConst, OpDecLocalInt, OpDecGlobalInt:
		return OpSub
	case OpMulInt:
		return OpMul
	case OpModInt, OpJumpIfModNotZero, OpJumpIfModZero:
		return OpMod
	}
	return op
}

func binaryOpSymbol(op Op) string {
	switch genericArithOp(op) {
	case OpAdd:
		return "+"
	case OpSub:
		return "-"
	case OpMul:
		return "*"
	case OpDiv:
		return "/"
	case OpIntDiv:
		return "//"
	case OpMod:
		return "%"
	case OpPow:
		return "**"
	case OpBitAnd:
		return "&"
	case OpBitOr:
		return "|"
	case OpBitXor:
		return "^"
	case OpLShift:
		return "<<"
	case OpRShift:
		return ">>"
	default:
		return fmt.Sprintf("opcode %d", op)
	}
}

func (vm *VM) callBinaryOperatorMethod(instruction Instruction, ip int, left runtime.Value, right runtime.Value) (int, bool, error) {
	instance, ok := left.(*runtime.Instance)
	if !ok {
		return ip, false, nil
	}
	methodName, ok := binaryOperatorMethodName(instruction.Op)
	if !ok {
		return ip, false, nil
	}
	if instance.Class.Module != vm.moduleName {
		if !vm.instanceHasMethod(instance.Class, methodName) {
			return ip, false, nil
		}
		if vm.moduleLoader == nil {
			return 0, true, vm.runtimeError(instruction, "bytecode module loader is not configured")
		}
		saved := vm.atImplicitCall(instruction.Line)
		result, err := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, methodName, instance, vm.wrapStatefulNativeArgs("", "", []runtime.Value{right}), vm)
		vm.callSiteLine = saved
		if err != nil {
			nextIP, perr := vm.propagateModuleError(instruction, ip, err)
			return nextIP, true, perr
		}
		vm.push(result)
		return ip, true, nil
	}
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		return 0, true, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
	}
	indices, ok := vm.lookupMethod(classInfo, methodName)
	if !ok {
		return vm.pushForeignDunder(instruction, ip, instance, methodName, []runtime.Value{right})
	}
	functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(methodName), indices, []runtime.Value{right}, 1)
	if err != nil {
		return 0, true, err
	}
	nextIP, err := vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance, right}, nil)
	return nextIP, true, err
}

func binaryOperatorMethodName(op Op) (string, bool) {
	switch genericArithOp(op) {
	case OpAdd:
		return "__add", true
	case OpSub:
		return "__sub", true
	case OpMul:
		return "__mul", true
	case OpDiv:
		return "__div", true
	case OpIntDiv:
		return "__intdiv", true
	case OpMod:
		return "__mod", true
	case OpPow:
		return "__pow", true
	default:
		return "", false
	}
}

func (vm *VM) intBinary(instruction Instruction, l runtime.Int, r runtime.Int) error {
	switch instruction.Op {
	case OpAdd:
		vm.push(runtime.Int{Value: new(big.Int).Add(l.Value, r.Value)})
	case OpSub:
		vm.push(runtime.Int{Value: new(big.Int).Sub(l.Value, r.Value)})
	case OpMul:
		vm.push(runtime.Int{Value: new(big.Int).Mul(l.Value, r.Value)})
	case OpDiv:
		return vm.decimalBinary(instruction, native.IntToDecimal(l), native.IntToDecimal(r))
	case OpIntDiv:
		if r.Value.Sign() == 0 {
			return vm.runtimeError(instruction, "integer division by zero")
		}
		quotient, _ := intFloorDivMod(l.Value, r.Value)
		vm.push(runtime.Int{Value: quotient})
	case OpMod:
		if r.Value.Sign() == 0 {
			return vm.runtimeError(instruction, "modulo by zero")
		}
		_, remainder := intFloorDivMod(l.Value, r.Value)
		vm.push(runtime.Int{Value: remainder})
	case OpPow:
		if !r.Value.IsInt64() || r.Value.Sign() < 0 {
			return vm.runtimeError(instruction, "exponent must be a non-negative int64")
		}
		if err := native.CheckPowBits(l.Value, r.Value); err != nil {
			return vm.callPropagate(instruction, err)
		}
		vm.push(runtime.Int{Value: new(big.Int).Exp(l.Value, big.NewInt(r.Value.Int64()), nil)})
	default:
		return vm.runtimeError(instruction, "unsupported operator %s for int values", binaryOpSymbol(instruction.Op))
	}
	return nil
}

func (vm *VM) decimalBinary(instruction Instruction, l runtime.Decimal, r runtime.Decimal) error {
	switch instruction.Op {
	case OpAdd:
		vm.push(runtime.Decimal{Value: new(big.Rat).Add(l.Value, r.Value)})
	case OpSub:
		vm.push(runtime.Decimal{Value: new(big.Rat).Sub(l.Value, r.Value)})
	case OpMul:
		vm.push(runtime.Decimal{Value: new(big.Rat).Mul(l.Value, r.Value)})
	case OpDiv:
		if r.Value.Sign() == 0 {
			return vm.runtimeError(instruction, "decimal division by zero")
		}
		vm.push(runtime.Decimal{Value: new(big.Rat).Quo(l.Value, r.Value)})
	case OpIntDiv:
		if r.Value.Sign() == 0 {
			return vm.runtimeError(instruction, "decimal integer division by zero")
		}
		quotient := new(big.Rat).Quo(l.Value, r.Value)
		/* Same-kind result: decimal // decimal stays a decimal
		 * (with an integer numerator). Returning Int here would
		 * silently collapse arbitrary-precision values. */
		vm.push(runtime.Decimal{Value: new(big.Rat).SetInt(ratFloorInt(quotient))})
	case OpMod:
		if r.Value.Sign() == 0 {
			return vm.runtimeError(instruction, "decimal modulo by zero")
		}
		quotient := new(big.Rat).Quo(l.Value, r.Value)
		floor := new(big.Rat).SetInt(ratFloorInt(quotient))
		product := new(big.Rat).Mul(floor, r.Value)
		vm.push(runtime.Decimal{Value: new(big.Rat).Sub(l.Value, product)})
	case OpPow:
		value, err := native.DecimalPow(l.Value, r.Value)
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		vm.push(runtime.Decimal{Value: value})
	default:
		return vm.runtimeError(instruction, "unsupported operator %s for decimal values", binaryOpSymbol(instruction.Op))
	}
	return nil
}

func (vm *VM) floatBinary(instruction Instruction, l runtime.Float, r runtime.Float) error {
	switch instruction.Op {
	case OpAdd:
		vm.push(runtime.Float{Value: l.Value + r.Value})
	case OpSub:
		vm.push(runtime.Float{Value: l.Value - r.Value})
	case OpMul:
		vm.push(runtime.Float{Value: l.Value * r.Value})
	case OpDiv:
		vm.push(runtime.Float{Value: l.Value / r.Value})
	case OpIntDiv:
		if r.Value == 0 {
			return vm.runtimeError(instruction, "float division by zero")
		}
		vm.push(runtime.Float{Value: math.Floor(l.Value / r.Value)})
	case OpMod:
		if r.Value == 0 {
			return vm.runtimeError(instruction, "float modulo by zero")
		}
		/* Floor modulo: sign of the remainder follows the divisor.
		 * Consistent with Geblang's int and decimal modulo, and
		 * with Python's `%` for floats. (Go's `math.Mod` is
		 * truncated modulo, which we deliberately don't expose.) */
		vm.push(runtime.Float{Value: l.Value - math.Floor(l.Value/r.Value)*r.Value})
	case OpPow:
		vm.push(runtime.Float{Value: math.Pow(l.Value, r.Value)})
	default:
		return vm.runtimeError(instruction, "unsupported operator %s for float values", binaryOpSymbol(instruction.Op))
	}
	return nil
}

func ratFloorInt(value *big.Rat) *big.Int {
	quotient := new(big.Int).Quo(value.Num(), value.Denom())
	if value.Sign() < 0 && new(big.Int).Rem(value.Num(), value.Denom()).Sign() != 0 {
		quotient.Sub(quotient, big.NewInt(1))
	}
	return quotient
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

func (vm *VM) add(instruction Instruction, ip int) (int, error) {
	right, err := vm.popVM()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.popVM()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if left.Kind == runtime.VMKindSmallInt && right.Kind == runtime.VMKindSmallInt {
		result := left.I64 + right.I64
		if (left.I64^result)&(right.I64^result) >= 0 {
			vm.pushVM(runtime.VMValueSmallInt(result))
			return ip, nil
		}
		vm.pushVM(runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.Int{Value: new(big.Int).Add(big.NewInt(left.I64), big.NewInt(right.I64))}})
		return ip, nil
	}
	if left.Kind == runtime.VMKindFloat && right.Kind == runtime.VMKindFloat {
		l, _ := left.AsFloat()
		r, _ := right.AsFloat()
		vm.pushVM(runtime.VMValueFloat(l + r))
		return ip, nil
	}
	return vm.addValues(instruction, ip, left.ToValue(), right.ToValue())
}

// addValues is `+` on materialised operands; a specialised add opcode lands here when its static proof missed.
func (vm *VM) addValues(instruction Instruction, ip int, leftV, rightV runtime.Value) (int, error) {
	instruction.Op = OpAdd
	if l, ok := leftV.(runtime.String); ok {
		if r, ok := rightV.(runtime.String); ok {
			vm.push(runtime.String{Value: vm.strAppend.Concat(l.Value, r.Value)})
			return ip, nil
		}
	}
	if nextIP, handled, err := vm.callBinaryOperatorMethod(instruction, ip, leftV, rightV); handled || err != nil {
		return nextIP, err
	}
	if _, ok := leftV.(runtime.String); ok {
		return 0, vm.callPropagate(instruction, native.UnsupportedOperandsError("+", leftV.TypeName(), rightV.TypeName()))
	}
	if err := vm.binaryNumericValues(instruction, leftV, rightV); err != nil {
		return 0, err
	}
	return ip, nil
}

// contains implements `needle in container` for the OpContains opcode.
func (vm *VM) contains(needle, container runtime.Value) (runtime.Value, error) {
	switch c := container.(type) {
	case *runtime.List:
		for _, el := range c.Items() {
			eq, err := vm.deepEqual(needle, el)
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
		_, ok := c.Lookup(dictKeyFor(needle))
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
		if result, handled, err := vm.invokeInstanceMethod(c, "__contains", []runtime.Value{needle}); err != nil || handled {
			return result, err
		}
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("%s does not support 'in' (define __contains)", c.TypeName())}
	default:
		return nil, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("'in' requires a list, dict, set, string, range, or an object with __contains, got %s", container.TypeName())}
	}
}

func (vm *VM) index(instruction Instruction) error {
	index, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	switch value := left.(type) {
	case *runtime.List:
		i, err := indexInt(index)
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		if runtime.AsyncActive() {
			if i < 0 {
				i += value.Len()
			}
			element, ok := value.At(i)
			if !ok {
				return vm.typedFault(instruction, "ValueError", "list index out of range")
			}
			vm.push(element)
			break
		}
		if i < 0 {
			i = len(value.Elements) + i
		}
		if i < 0 || i >= len(value.Elements) {
			return vm.typedFault(instruction, "ValueError", "list index out of range")
		}
		vm.push(value.Elements[i])
	case runtime.String:
		i, err := indexInt(index)
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		ri := runtime.StringRuneInfo(value.Value)
		n := ri.RuneCount(value.Value)
		if i < 0 {
			i = n + i
		}
		if i < 0 || i >= n {
			return vm.typedFault(instruction, "ValueError", "string index out of range")
		}
		vm.push(ri.RuneValueAt(value.Value, i))
	case runtime.Bytes:
		i, err := indexInt(index)
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		if i < 0 {
			i = len(value.Value) + i
		}
		if i < 0 || i >= len(value.Value) {
			return vm.typedFault(instruction, "ValueError", "bytes index out of range")
		}
		vm.push(runtime.NewInt64(int64(value.Value[i])))
	case runtime.Dict:
		entry, ok := native.LookupDictEntry(value, index)
		if !ok {
			vm.push(runtime.Null{})
			return nil
		}
		vm.push(entry.Value)
	case *runtime.Instance:
		saved := vm.atImplicitCall(instruction.Line)
		result, handled, err := vm.invokeInstanceMethod(value, "__index", []runtime.Value{index})
		vm.callSiteLine = saved
		if err != nil {
			return vm.callPropagate(instruction, err)
		} else if handled {
			vm.push(result)
			return nil
		}
		return vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s is not indexable", left.TypeName()))
	default:
		return vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s is not indexable", left.TypeName()))
	}
	return nil
}

func (vm *VM) setIndex(instruction Instruction, ip int) (int, error) {
	newValue, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	index, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	switch value := left.(type) {
	case *runtime.List:
		if value.Frozen {
			return vm.throwTyped(instruction, ip, "ImmutableError", "cannot modify frozen list")
		}
		i, err := indexInt(index)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		if i < 0 {
			i = value.Len() + i
		}
		if i < 0 || i >= value.Len() {
			return 0, vm.typedFault(instruction, "ValueError", "list index out of range")
		}
		if len(runtime.CollectionElementTypes(value)) > 0 && !vm.collectionWriteMatches(value, 0, newValue) {
			return vm.throwTyped(instruction, ip, "TypeError", fmt.Sprintf("cannot assign %s to list<%s>", runtime.ElementValueNameWith(newValue, runtime.CollectionElementTypes(value)[0], vm.callableShapes), runtime.ElementTagFor(newValue, runtime.CollectionElementTypes(value)[0])))
		}
		locked := vm.lockProgramWrite()
		stored := true
		if runtime.AsyncActive() {
			stored = value.SetAt(i, newValue)
		} else {
			value.Elements[i] = newValue
		}
		runtime.UnlockProgramWrite(locked)
		if !stored {
			return 0, vm.typedFault(instruction, "ValueError", "list index out of range")
		}
	case runtime.Dict:
		if value.Frozen {
			return vm.throwTyped(instruction, ip, "ImmutableError", "cannot modify frozen dict")
		}
		if err := vm.vmCheckDictWriteTags(value, index, newValue); err != nil {
			if typed, ok := err.(vmTypedError); ok {
				return vm.throwTypedError(instruction, ip, typed)
			}
			return 0, vm.callPropagate(instruction, err)
		}
		key, err := storeKeyFor(index)
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		locked := vm.lockProgramWrite()
		value.PutEntry(key, runtime.DictEntry{Key: index, Value: newValue})
		runtime.UnlockProgramWrite(locked)
	case *runtime.Instance:
		saved := vm.atImplicitCall(instruction.Line)
		_, handled, err := vm.invokeInstanceMethod(value, "__setIndex", []runtime.Value{index, newValue})
		vm.callSiteLine = saved
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		} else if handled {
			vm.push(newValue)
			return ip, nil
		}
		return 0, vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s does not support index assignment", left.TypeName()))
	default:
		return 0, vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s does not support index assignment", left.TypeName()))
	}
	vm.push(newValue)
	return ip, nil
}

func (vm *VM) slice(instruction Instruction) error {
	stepValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	endValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	startValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	exclusive := instruction.Operands[0] != 0
	switch value := left.(type) {
	case *runtime.List:
		items := value.Items()
		indices, err := sliceIndices(startValue, endValue, stepValue, exclusive, len(items))
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		elements := make([]runtime.Value, len(indices))
		for i, idx := range indices {
			elements[i] = items[idx]
		}
		vm.push(&runtime.List{Elements: elements})
	case runtime.String:
		runes := []rune(value.Value)
		indices, err := sliceIndices(startValue, endValue, stepValue, exclusive, len(runes))
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		out := make([]rune, len(indices))
		for i, idx := range indices {
			out[i] = runes[idx]
		}
		vm.push(runtime.String{Value: string(out)})
	case runtime.Bytes:
		indices, err := sliceIndices(startValue, endValue, stepValue, exclusive, len(value.Value))
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		out := make([]byte, len(indices))
		for i, idx := range indices {
			out[i] = value.Value[idx]
		}
		vm.push(runtime.Bytes{Value: out})
	default:
		return vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s is not sliceable", left.TypeName()))
	}
	return nil
}

// sliceIndices computes the list of original indices a slice expression
// produces. Honours Python-style step (including negative) when stepValue
// is non-null; otherwise falls back to sliceBounds for the common
// contiguous case. Returns the indices in iteration order.
func sliceIndices(startValue runtime.Value, endValue runtime.Value, stepValue runtime.Value, exclusive bool, length int) ([]int, error) {
	step := 1
	if _, ok := stepValue.(runtime.Null); !ok {
		s, err := indexInt(stepValue)
		if err != nil {
			return nil, err
		}
		step = s
	}
	if step == 0 {
		return nil, runtime.ClassifiedError{Class: "ValueError", Message: "slice step cannot be zero"}
	}
	if step == 1 {
		start, end, err := sliceBounds(startValue, endValue, exclusive, length)
		if err != nil {
			return nil, err
		}
		out := make([]int, 0, end-start)
		for i := start; i < end; i++ {
			out = append(out, i)
		}
		return out, nil
	}
	// Python-style start/stop defaults depend on step's sign.
	var start, stop int
	if step > 0 {
		start = 0
		stop = length
	} else {
		start = length - 1
		stop = -1
	}
	if _, ok := startValue.(runtime.Null); !ok {
		i, err := indexInt(startValue)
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
	if _, ok := endValue.(runtime.Null); !ok {
		i, err := indexInt(endValue)
		if err != nil {
			return nil, err
		}
		if !exclusive {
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

func sliceBounds(startValue runtime.Value, endValue runtime.Value, exclusive bool, length int) (int, int, error) {
	start := 0
	if _, ok := startValue.(runtime.Null); !ok {
		i, err := indexInt(startValue)
		if err != nil {
			return 0, 0, err
		}
		start = i
	}
	end := length
	if _, ok := endValue.(runtime.Null); !ok {
		i, err := indexInt(endValue)
		if err != nil {
			return 0, 0, err
		}
		end = i
		if !exclusive {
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

func (vm *VM) checkIterable(instruction Instruction) error {
	if len(vm.stack) == 0 {
		return vm.fatalError(instruction, "stack underflow")
	}
	value := vm.stack[len(vm.stack)-1].ToValue()
	if vm.forInAccepts(value) {
		return nil
	}
	return vm.typedFault(instruction, "TypeError", fmt.Sprintf("%s is not iterable", vm.descriptiveRuntimeTypeName(value)))
}

func (vm *VM) iterInit(instruction Instruction) error {
	value, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	iter, err := vm.iteratorFor(instruction, value)
	if err != nil {
		return err
	}
	if iter.generator != nil {
		vm.openGenerators = append(vm.openGenerators, openGenerator{gen: iter.generator, depth: len(vm.defers), handlers: len(vm.exceptionHandlers), frames: len(vm.frames)})
	}
	vm.push(iter)
	return nil
}

// openGenerator is a generator a for-in loop is walking; unwinding out of the loop closes it like the evaluator does.
type openGenerator struct {
	gen      *runtime.Generator
	depth    int
	handlers int
	frames   int
}

// closeOpenGenerators closes, innermost first, the loop generators registered at defer depth >= depth or under more than handlers try handlers.
func (vm *VM) closeOpenGenerators(depth, handlers int, line int32) error {
	if vm.unwindLine != 0 {
		line = vm.unwindLine
	}
	var result error
	for len(vm.openGenerators) > 0 {
		top := vm.openGenerators[len(vm.openGenerators)-1]
		if top.depth < depth && top.handlers <= handlers {
			break
		}
		vm.openGenerators[len(vm.openGenerators)-1] = openGenerator{}
		vm.openGenerators = vm.openGenerators[:len(vm.openGenerators)-1]
		if err := top.gen.Close(); err != nil {
			result = vm.closeFault(err, top.frames, line)
		}
	}
	return result
}

// closeFault turns a closed generator's cleanup error into this VM's exit, or a throw traced from the loop's own frame.
func (vm *VM) closeFault(err error, frames int, line int32) error {
	if code, ok := runtime.SysExitCode(err); ok {
		return ExitError{Code: code}
	}
	if frames < len(vm.frames) {
		line = int32(vm.frames[frames].callLine)
		saved := vm.frames
		vm.frames = vm.frames[:frames]
		defer func() { vm.frames = saved }()
	}
	return vm.raiseIteratorFault(Instruction{Line: line}, err)
}

// adoptCleanupFault makes an error or exit raised by cleanup during unwinding the pending throw, as a finally block's would be; false means it is fatal.
func (vm *VM) adoptCleanupFault(err error) bool {
	var exit ExitError
	if errors.As(err, &exit) {
		vm.pendingThrow = &runtime.Error{Class: "Error", Message: exit.Error(), Fatal: true}
		vm.pendingExit, vm.pendingExitCode = true, exit.Code
		return true
	}
	value, fatal := vm.faultToRuntimeError(err)
	if fatal {
		return false
	}
	vm.pendingThrow = &value
	vm.pendingExit, vm.pendingExitCode = false, 0
	return true
}

// iteratorFor turns any iterable value into an iteratorValue. List /
// Generator / Range take the existing fast paths; user-class
// instances dispatch __iter() (or use __next/__done directly when
// __iter is absent) and the result is itself fed back into this
// function so a Stream-style class can return a Generator, another
// Instance, a List, etc.
func (vm *VM) iteratorFor(instruction Instruction, value runtime.Value) (*iteratorValue, error) {
	switch v := value.(type) {
	case *runtime.List:
		return &iteratorValue{list: v, limit: v.Len()}, nil
	case *runtime.Generator:
		return &iteratorValue{generator: v, consumer: vm}, nil
	case runtime.Range:
		return newRangeIterator(v), nil
	case runtime.Dict:
		return &iteratorValue{values: runtime.DictPairs(v)}, nil
	case runtime.Set:
		return &iteratorValue{values: orderedSetValues(v)}, nil
	case runtime.String:
		return &iteratorValue{values: runtime.StringChars(v)}, nil
	case *runtime.Instance:
		return vm.userInstanceIterator(instruction, v)
	}
	return nil, vm.runtimeError(instruction, "%s is not iterable", value.TypeName())
}

// userInstanceIterator resolves the iterator for a *runtime.Instance.
// Calls obj.__iter() when defined and recursively iteratorFor's the
// result. Falls back to the instance-as-iterator path when only
// __next is defined.
func (vm *VM) userInstanceIterator(instruction Instruction, instance *runtime.Instance) (*iteratorValue, error) {
	if instance == nil || instance.Class == nil {
		return nil, vm.runtimeError(instruction, "cannot iterate uninitialised instance")
	}
	hasIter, hasNext := vm.instanceIteratorHooks(instance)
	if hasIter {
		saved := vm.atImplicitCall(instruction.Line)
		result, err := vm.CallMethod(instance, "__iter", nil)
		vm.callSiteLine = saved
		if err != nil {
			if _, fault := boundaryFaultToError(err); fault || isExitError(err) {
				return nil, vm.callPropagate(instruction, err)
			}
			return nil, vm.runtimeError(instruction, "%s.__iter: %s", instance.Class.Name, err.Error())
		}
		// If __iter returns the same instance and the instance is its
		// own iterator (has __next/__done), break the recursion.
		if inst, ok := result.(*runtime.Instance); ok && inst == instance {
			if hasNext {
				return &iteratorValue{userIter: instance}, nil
			}
		}
		return vm.iteratorFor(instruction, result)
	}
	if hasNext {
		return &iteratorValue{userIter: instance}, nil
	}
	return nil, vm.runtimeError(instruction, "%s is not iterable: define __iter() or __next()/__done()", instance.Class.Name)
}

// instanceIteratorHooks reports whether an instance's class exposes
// __iter and __next. Falls back to the runtime.Class method table for
// instances whose ClassInfo lives in a different chunk (e.g. a class
// defined in an imported stdlib module).
func (vm *VM) instanceIteratorHooks(instance *runtime.Instance) (hasIter, hasNext bool) {
	if instance.Class == nil {
		return false, false
	}
	if classInfo, ok := vm.classInfo(instance.Class.Name); ok {
		_, hasIter = vm.lookupMethod(classInfo, "__iter")
		_, hasNext = vm.lookupMethod(classInfo, "__next")
		// A dunder from a cross-module ancestor or interface default is invisible to this-chunk lookupMethod.
		hasIter = hasIter || vm.instanceHasMethod(instance.Class, "__iter")
		hasNext = hasNext || vm.instanceHasMethod(instance.Class, "__next")
		return hasIter, hasNext
	}
	return vm.instanceHasMethod(instance.Class, "__iter"), vm.instanceHasMethod(instance.Class, "__next")
}

func (vm *VM) iterNext(instruction Instruction) (bool, error) {
	if len(instruction.Operands) != 3 {
		return false, vm.fatalError(instruction, "iterator instruction has invalid operands")
	}
	iterSlot := instruction.Operands[1]
	valueSlot := instruction.Operands[2]
	value, err := vm.getLocal(iterSlot)
	if err != nil {
		return false, vm.callPropagate(instruction, err)
	}
	iter, ok := value.(*iteratorValue)
	if !ok {
		return false, vm.runtimeError(instruction, "local is not an iterator")
	}
	if iter.userIter != nil {
		next, ok, err := vm.advanceUserIterator(instruction, iter.userIter)
		if err != nil {
			var bridged bridgedCallError
			if errors.As(err, &bridged) {
				return false, vm.callPropagate(instruction, err)
			}
			return false, err
		}
		if !ok {
			return false, nil
		}
		if err := vm.setLocal(valueSlot, next); err != nil {
			return false, vm.callPropagate(instruction, err)
		}
		return true, nil
	}
	saved := vm.hofCallLine
	vm.hofCallLine = int(instruction.Line)
	next, ok, err := iter.next()
	vm.hofCallLine = saved
	if err != nil {
		return false, vm.raiseIteratorFault(instruction, err)
	}
	if !ok {
		return false, nil
	}
	if err := vm.setLocal(valueSlot, next); err != nil {
		return false, vm.callPropagate(instruction, err)
	}
	return true, nil
}

// raiseIteratorFault re-raises an iterator/generator error without
// flattening it to a string, so a typed throw inside a generator body
// keeps its class for catch dispatch in the consuming loop.
func (vm *VM) raiseIteratorFault(instruction Instruction, err error) error {
	// A fault from the generator's worker VM renders as a whole uncaught report through Error(); keep its own message and frames.
	if fault, ok := boundaryFaultToError(err); ok {
		return vm.uncaughtThrowError(instruction, vm.withBridgedCallerFrames(err, fault, int(instruction.Line)))
	}
	return vm.callPropagate(instruction, err)
}

// advanceUserIterator drives one step of a user-defined iterator
// (Instance with __next()/__done() methods). Returns (value, true)
// for an item, (nil, false) when the iterator reports done.
//
// CallMethod errors are returned unchanged so the OpIterNext
// dispatch site can detect a wrapped vmThrownError (from a method
// defined in another module) and forward it to the calling VM's
// pendingThrow via propagateModuleError. Wrapping with runtimeError
// here would collapse the chain to a string and silently bypass any
// try / catch the user code had installed.
func (vm *VM) advanceUserIterator(instruction Instruction, iter *runtime.Instance) (runtime.Value, bool, error) {
	if iter == nil || iter.Class == nil {
		return nil, false, vm.runtimeError(instruction, "user iterator has no class")
	}
	isForeign := iter.Class.Module != vm.moduleName
	hasDone, hasNext := vm.userIteratorMethodPresence(iter, isForeign)
	if !hasDone && !hasNext {
		return nil, false, vm.runtimeError(instruction, "%s is not an iterator", iter.Class.Name)
	}
	saved := vm.atImplicitCall(instruction.Line)
	defer func() { vm.callSiteLine = saved }()
	if hasDone {
		doneResult, err := vm.CallMethod(iter, "__done", nil)
		if err != nil {
			return nil, false, err
		}
		doneBool, ok := doneResult.(runtime.Bool)
		if !ok {
			return nil, false, vm.runtimeError(instruction, "%s.__done must return bool, got %s", iter.Class.Name, doneResult.TypeName())
		}
		if doneBool.Value {
			return nil, false, nil
		}
	}
	if !hasNext {
		return nil, false, vm.runtimeError(instruction, "%s is not an iterator: define __next()", iter.Class.Name)
	}
	value, err := vm.CallMethod(iter, "__next", nil)
	if err != nil {
		return nil, false, err
	}
	return value, true, nil
}

// userIteratorMethodPresence reports whether the iterator instance
// exposes __done / __next. Foreign classes are checked via the
// trampoline table on iter.Class.Methods (the module loader
// populates it when the class is imported); local classes go
// through the running chunk's classInfo so overload selection and
// inheritance work the same way they do for direct method calls.
func (vm *VM) userIteratorMethodPresence(iter *runtime.Instance, isForeign bool) (bool, bool) {
	if isForeign {
		return vm.instanceHasMethod(iter.Class, "__done"), vm.instanceHasMethod(iter.Class, "__next")
	}
	classInfo, ok := vm.classInfo(iter.Class.Name)
	if !ok {
		return false, false
	}
	_, hasDone := vm.lookupMethod(classInfo, "__done")
	_, hasNext := vm.lookupMethod(classInfo, "__next")
	// A dunder from a cross-module ancestor or interface default is invisible to this-chunk lookupMethod.
	hasDone = hasDone || vm.instanceHasMethod(iter.Class, "__done")
	hasNext = hasNext || vm.instanceHasMethod(iter.Class, "__next")
	return hasDone, hasNext
}

// callContextDunder invokes the first present of names (a context-manager __enter/__exit pair) on instance, resolving same-chunk, cross-module-direct, and cross-module-inherited. called reports whether a dunder ran; a probe miss for a name is absence, while a fault inside a found body propagates via err.
func (vm *VM) callContextDunder(instance *runtime.Instance, names [2]string) (result runtime.Value, called bool, err error) {
	classInfo, ok := vm.classInfo(instance.Class.Name)
	if !ok {
		if vm.moduleLoader == nil || instance.Class.Module == vm.moduleName {
			return nil, false, nil
		}
		for _, name := range names {
			r, cerr := vm.moduleLoader.CallModuleMethod(instance.Class.Module, instance.Class.Name, name, instance, nil, vm)
			var notFound *runtime.MethodNotFoundError
			if errors.As(cerr, &notFound) {
				continue
			}
			return r, cerr == nil, cerr
		}
		return nil, false, nil
	}
	if indices, name, found := vm.lookupDunder(classInfo, names[0], names[1]); found && len(indices) > 0 {
		r, cerr := vm.CallMethod(instance, name, nil)
		return r, cerr == nil, cerr
	}
	for _, name := range names {
		if r, handled, cerr := vm.callInterfaceDefaultValue(instance, name, nil); handled {
			return r, cerr == nil, cerr
		}
	}
	// A dunder may be inherited from a cross-module ancestor, which lookupDunder (this chunk only) misses; resolve via CallMethod and treat not-found as absence.
	if _, _, mok := vm.crossModuleBoundary(classInfo); mok {
		for _, name := range names {
			r, cerr := vm.CallMethod(instance, name, nil)
			var notFound *runtime.MethodNotFoundError
			if errors.As(cerr, &notFound) {
				continue
			}
			return r, cerr == nil, cerr
		}
	}
	return nil, false, nil
}

// withEnter runs the resource's __enter__ and pushes its result, or pushes the resource itself when there is no context manager.
func (vm *VM) withEnter(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		vm.push(value)
		return ip, nil
	}
	result, called, err := vm.callContextDunder(instance, [2]string{"__enter", "__enter__"})
	if err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	if called {
		vm.push(result)
	} else {
		vm.push(value)
	}
	return ip, nil
}

// withExit runs the resource's __exit__ when present; otherwise a no-op (destructors are end-of-lifetime hooks, not block-scoped cleanup).
func (vm *VM) withExit(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	instance, ok := value.(*runtime.Instance)
	if !ok {
		return ip, nil
	}
	if _, _, err := vm.callContextDunder(instance, [2]string{"__exit", "__exit__"}); err != nil {
		return vm.propagateModuleError(instruction, ip, err)
	}
	return ip, nil
}

// execDel implements OpDel. Looks up the binding, fires the
// destructor if the value is a class instance whose class
// declares one and hasn't already been destroyed, unregisters
// the instance from the destructible-instance list, and clears
// the slot to Null{}.
func (vm *VM) execDel(instruction Instruction) error {
	if len(instruction.Operands) != 2 {
		return vm.fatalError(instruction, "del instruction has invalid operands")
	}
	slot := instruction.Operands[0]
	kind := instruction.Operands[1]
	var value runtime.Value
	switch kind {
	case 0:
		v, err := vm.getLocal(slot)
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		value = v
	case 1:
		if slot < 0 {
			return vm.runtimeError(instruction, "del: global slot out of range")
		}
		if int(slot) >= len(vm.curGlobals) {
			if err := ensureSlot(&vm.globals, slot, "global"); err != nil {
				return vm.callPropagate(instruction, err)
			}
			vm.curGlobals = vm.globals
		}
		value = settledGlobal(vm.curGlobals[slot]).ToValue()
	default:
		return vm.runtimeError(instruction, "del: unknown binding kind %d", kind)
	}
	if instance, ok := value.(*runtime.Instance); ok && instance != nil && !instance.Destroyed && instance.Class != nil {
		if instance.Class.Module != vm.moduleName && vm.moduleLoader != nil {
			instance.Destroyed = true
			vm.removeDestructible(instance)
			if err := vm.moduleLoader.CallModuleDestructor(instance.Class.Module, instance.Class.Name, instance, vm); err != nil {
				if fault, ok := boundaryFaultToError(err); ok {
					return vm.uncaughtThrowError(instruction, vm.mergeBoundaryFrames(fault, int(instruction.Line)))
				}
				if isExitError(err) {
					return err
				}
				return vm.runtimeError(instruction, "del: destructor: %s", err.Error())
			}
		} else if classInfo, ok := vm.classInfo(instance.Class.Name); ok && classInfo.DestructorIndex >= 0 {
			instance.Destroyed = true
			vm.removeDestructible(instance)
			// Run inline on the host VM so the destructor's static-field writes persist; the wrapper path keeps static writes call-local.
			if _, err := vm.CallDestructor(classInfo.DestructorIndex, instance, true); err != nil {
				if fault, ok := boundaryFaultToError(err); ok {
					return vm.uncaughtThrowError(instruction, vm.mergeBoundaryFrames(fault, int(instruction.Line)))
				}
				if isExitError(err) {
					return err
				}
				return vm.runtimeError(instruction, "del: destructor: %s", err.Error())
			}
		}
	}
	switch kind {
	case 0:
		idx := vm.currentFrameBP + int(slot)
		if cell, ok := vm.localsStack[idx].Boxed.(*runtime.BytecodeCell); ok && vm.localsStack[idx].Kind == runtime.VMKindBoxed {
			vm.writeCell(cell, nil)
		} else {
			vm.localsStack[idx] = runtime.VMValue{}
		}
	case 1:
		if err := vm.setGlobalVM(slot, runtime.VMValueNull); err != nil {
			return err
		}
	}
	return nil
}

func (vm *VM) iterClose(instruction Instruction) error {
	if len(instruction.Operands) != 1 {
		return vm.fatalError(instruction, "iterator close instruction has invalid operands")
	}
	value, err := vm.getLocal(instruction.Operands[0])
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	iter, ok := value.(*iteratorValue)
	if !ok || iter.generator == nil {
		return nil
	}
	for i := len(vm.openGenerators) - 1; i >= 0; i-- {
		if vm.openGenerators[i].gen == iter.generator {
			vm.openGenerators = slices.Delete(vm.openGenerators, i, i+1)
			break
		}
	}
	if err := iter.generator.Close(); err != nil {
		if code, ok := runtime.SysExitCode(err); ok {
			return ExitError{Code: code}
		}
		return vm.raiseIteratorFault(instruction, err)
	}
	return nil
}

// typeAssert checks the top-of-stack value against the type string stored in the constant pool
// at operand[0]. Leaves the value on the stack. Throws a runtime error on mismatch.
func (vm *VM) typeAssert(instruction Instruction) error {
	if len(instruction.Operands) == 0 || len(instruction.Operands) > 2 {
		return vm.fatalError(instruction, "type assert instruction has invalid operands")
	}
	constIdx := instruction.Operands[0]
	prepared := vm.typeAssertSpecs.at(constIdx)
	if prepared != nil && len(vm.stack) > 0 && scalarSpecMatchesVMValue(*prepared, vm.stack[len(vm.stack)-1]) {
		return nil
	}
	if constIdx < 0 || int(constIdx) >= vm.constantsLen() {
		return vm.runtimeError(instruction, "type assert: constant index out of range")
	}
	typeStr, ok := vm.constantValue(constIdx).(runtime.String)
	if !ok {
		return vm.runtimeError(instruction, "type assert: expected string constant")
	}
	value, err := vm.peek()
	if err != nil {
		return vm.runtimeError(instruction, "type assert: %s", err.Error())
	}
	var spec vmTypeSpec
	if prepared != nil {
		spec = *prepared
	} else {
		spec = vm.typeSpec(typeStr.Value)
	}
	if widened, ok := vm.widenIntTo(value, typeStr.Value); ok {
		vm.stack[len(vm.stack)-1] = runtime.VMValueFromValue(widened)
		return nil
	}
	typeParams := vm.declarationTypeParams()
	if (spec.kind == vmTypeList || spec.kind == vmTypeDict || spec.kind == vmTypeSet) && !specMentionsTypeParam(spec, typeParams) && vm.bindCollection(value, spec, typeParams, nil) {
		return nil
	}
	if !vm.matchValueToTypeSpec(typeParams, value, spec) {
		declared := vm.expandTypeAliases(typeStr.Value)
		suffix := vm.collectionMismatchSuffixStr(value, declared)
		if len(instruction.Operands) == 2 {
			if display, ok := vm.constantValue(instruction.Operands[1]).(runtime.String); ok {
				declared = display.Value
			}
		}
		gotName := vm.descriptiveRuntimeTypeName(value)
		if suffix != "" {
			gotName = value.TypeName()
		}
		declared, got := vm.qualifyMismatch(declared, vm.moduleName, value, gotName, suffix)
		return vm.typedFault(instruction, "TypeError", fmt.Sprintf("type error: cannot assign %s to %s%s", got[0], declared, got[1]))
	}
	if len(typeParams) > 0 && specMentionsTypeParam(spec, typeParams) {
		return vm.checkBoundDeclaration(instruction, value, spec, typeParams)
	}
	if tagged, ok := vm.tagCollectionWithSpec(value, spec); ok {
		if _, err := vm.pop(); err != nil {
			return vm.callPropagate(instruction, err)
		}
		vm.push(tagged)
	}
	return nil
}

// checkBoundDeclaration checks a declaration naming type parameters against the frame's bindings.
func (vm *VM) checkBoundDeclaration(instruction Instruction, value runtime.Value, spec vmTypeSpec, typeParams map[string]bool) error {
	bindings := vm.frames[len(vm.frames)-1].typeBindings
	if len(bindings) == 0 {
		return nil
	}
	if !specHasCollection(spec) {
		if widened, ok := vm.widenBoundInt(value, spec.raw, bindings); ok {
			vm.stack[len(vm.stack)-1] = runtime.VMValueFromValue(widened)
			return nil
		}
		if vm.matchValueToTypeSpecWith(typeParams, bindings, value, spec) {
			return nil
		}
		if _, ok := vm.boundCollectionText(spec.raw, typeParams, bindings); !ok {
			return nil
		}
	} else if vm.bindCollection(value, spec, typeParams, bindings) {
		return nil
	}
	bound, _ := vm.boundCollectionText(spec.raw, typeParams, bindings)
	declared := vm.expandTypeAliases(spec.raw)
	if len(instruction.Operands) == 2 {
		if display, ok := vm.constantValue(instruction.Operands[1]).(runtime.String); ok {
			declared = display.Value
		}
	}
	var suffix string
	vm.matchCanonical(func() bool {
		suffix = vm.collectionMismatchSuffixStr(value, bound)
		return true
	})
	gotName := vm.descriptiveRuntimeTypeName(value)
	if suffix != "" {
		gotName = value.TypeName()
	}
	shown, got := vm.qualifyBoundMismatch(runtime.BoundTypeDisplay(declared, bound), runtime.CanonicalBindingNames(bindings), value, gotName, suffix)
	return vm.typedFault(instruction, "TypeError", fmt.Sprintf("type error: cannot assign %s to %s%s", got[0], shown, got[1]))
}

func scalarSpecMatchesVMValue(spec vmTypeSpec, value runtime.VMValue) bool {
	switch spec.kind {
	case vmTypeInt:
		return value.Kind == runtime.VMKindSmallInt
	case vmTypeBool:
		return value.Kind == runtime.VMKindBool
	case vmTypeFloat:
		return value.Kind == runtime.VMKindFloat
	case vmTypeString:
		_, ok := value.Boxed.(runtime.String)
		return value.Kind == runtime.VMKindBoxed && ok
	}
	return false
}

// declarationTypeParams leaves type parameters unchecked; the compiler validates generic declarations.
func (vm *VM) declarationTypeParams() map[string]bool {
	if len(vm.frames) == 0 {
		return nil
	}
	if meta := vm.frames[len(vm.frames)-1].meta; meta != nil {
		return meta.typeParams
	}
	return nil
}

func (vm *VM) buildDictConstKeys(instruction *Instruction) error {
	ops := instruction.Operands
	count := int(ops[0])
	if count < 0 || len(ops) != 1+2*count {
		return vm.runtimeError(*instruction, "dict entry count out of range")
	}
	base := len(vm.stack) - count
	if base < 0 {
		return vm.runtimeError(*instruction, "stack underflow")
	}
	d := runtime.NewDictHint(count)
	for i := 0; i < count; i++ {
		internal, ok := vm.constantValue(ops[2+2*i]).(runtime.String)
		if !ok {
			return vm.runtimeError(*instruction, "dict key constant must be string")
		}
		d.AppendDistinctEntry(internal.Value, runtime.DictEntry{Key: vm.constantValue(ops[1+2*i]), Value: vm.stack[base+i].ToValue()})
	}
	vm.truncateStack(base)
	vm.push(d)
	return nil
}

func (vm *VM) tagCollectionWithSpec(value runtime.Value, spec vmTypeSpec) (runtime.Value, bool) {
	return value, vm.bindCollection(value, spec, nil, nil)
}

// execRange implements OpRange: pops 2 or 3 integer values and pushes a
// list<int> covering the inclusive range. With 3 args the step is
// explicit; with 2 args the step defaults to +1 (or -1 when start > end).
func (vm *VM) executeSelect(instruction Instruction, ip int) (int, error) {
	ops := instruction.Operands
	if len(ops) < 2 {
		return 0, vm.runtimeError(instruction, "select: invalid operands")
	}
	numCases := int(ops[0])
	hasDefault := ops[1] == 1
	expected := 2 + numCases*3
	if hasDefault {
		expected++
	}
	if len(ops) != expected {
		return 0, vm.runtimeError(instruction, "select: operand count mismatch")
	}
	kinds := make([]string, numCases)
	bodyOffsets := make([]int, numCases)
	bindingSlots := make([]int64, numCases)
	for i := 0; i < numCases; i++ {
		base := 2 + i*3
		if ops[base] == 1 {
			kinds[i] = "send"
		} else {
			kinds[i] = "recv"
		}
		bodyOffsets[i] = int(ops[base+1])
		bindingSlots[i] = ops[base+2]
	}
	defaultOffset := -1
	if hasDefault {
		defaultOffset = int(ops[expected-1])
	}
	handles := make([]*native.ChannelHandle, numCases)
	sendValues := make([]runtime.Value, numCases)
	// Stack layout (top to bottom): for the LAST case first - handle (and
	// value if send). Pop in reverse order to keep parallel arrays.
	for i := numCases - 1; i >= 0; i-- {
		if kinds[i] == "send" {
			v, err := vm.pop()
			if err != nil {
				return 0, vm.callPropagate(instruction, err)
			}
			sendValues[i] = v
		}
		hVal, err := vm.pop()
		if err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		h, ok := native.ChannelHandleFromValue(hVal)
		if !ok {
			return 0, vm.runtimeError(instruction, "select case channel handle is invalid")
		}
		handles[i] = h
	}
	chosen, recvValue, err := native.SelectChannels(handles, kinds, sendValues, hasDefault)
	if errors.Is(err, runtime.ErrTaskCancelled) {
		return vm.throwTyped(instruction, ip, "CancelledError", err.Error())
	}
	if err != nil {
		return vm.throwTyped(instruction, ip, "RuntimeError", "select: "+err.Error())
	}
	if chosen == -1 {
		return defaultOffset - 1, nil
	}
	if kinds[chosen] == "recv" && bindingSlots[chosen] >= 0 {
		if err := vm.setLocal(bindingSlots[chosen], recvValue); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
	}
	return bodyOffsets[chosen] - 1, nil
}

func (vm *VM) execRange(instruction Instruction, exclusive bool) error {
	if len(instruction.Operands) != 1 {
		return vm.runtimeError(instruction, "range expects argument count operand")
	}
	argc := int(instruction.Operands[0])
	if argc < 1 || argc > 3 {
		name := "range"
		if exclusive {
			name = "zrange"
		}
		return vm.runtimeError(instruction, "%s expects (n), (start, end), or (start, end, step)", name)
	}
	var step *big.Int
	if argc == 3 {
		stepVal, err := vm.pop()
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		s, ok := native.IntValueToBigInt(stepVal)
		if !ok {
			return vm.runtimeError(instruction, "range step must be int")
		}
		step = s
	}
	endVal, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	endBig, ok := native.IntValueToBigInt(endVal)
	if !ok {
		return vm.runtimeError(instruction, "range end must be int")
	}
	// One-arg range(n) and zrange(n) start at 0; otherwise the start is on the stack.
	startBig := big.NewInt(0)
	if argc >= 2 {
		startVal, err := vm.pop()
		if err != nil {
			return vm.callPropagate(instruction, err)
		}
		s, ok := native.IntValueToBigInt(startVal)
		if !ok {
			return vm.runtimeError(instruction, "range start must be int")
		}
		startBig = s
	}
	if step == nil {
		if startBig.Cmp(endBig) > 0 {
			step = big.NewInt(-1)
		} else {
			step = big.NewInt(1)
		}
	}
	if step.Sign() == 0 {
		return vm.runtimeError(instruction, "range step cannot be zero")
	}
	name := "range"
	if exclusive {
		name = "zrange"
	}
	if err := native.CheckRangeList(name, startBig, endBig, step, exclusive); err != nil {
		return vm.callPropagate(instruction, err)
	}
	var elements []runtime.Value
	current := new(big.Int).Set(startBig)
	for {
		cmp := current.Cmp(endBig)
		if step.Sign() > 0 {
			if (exclusive && cmp >= 0) || (!exclusive && cmp > 0) {
				break
			}
		} else {
			if (exclusive && cmp <= 0) || (!exclusive && cmp < 0) {
				break
			}
		}
		elements = append(elements, runtime.Int{Value: new(big.Int).Set(current)})
		current.Add(current, step)
	}
	vm.push(&runtime.List{Elements: elements})
	return nil
}

// forRangeIter starts a for-in loop over a range literal. Int bounds that
// fit in 64 bits (and an omitted or nonzero int step) go straight to a
// counting iterator; anything else (big ints, char ranges, a zero step, a
// type error) builds the Range and its iterator as OpBuildRange and
// OpIterInit do.
func (vm *VM) forRangeIter(instruction Instruction) error {
	n := len(vm.stack)
	if n >= 3 {
		start, startOK := smallRangeBound(vm.stack[n-3].ToValue())
		end, endOK := vm.stack[n-2].ToValue().(runtime.SmallInt)
		step, stepOK := smallRangeBound(vm.stack[n-1].ToValue())
		if startOK && endOK && stepOK && step != 0 {
			vm.truncateStack(n - 3)
			// One allocation: the iterator and its range state together.
			holder := &struct {
				iter  iteratorValue
				state rangeIterator
			}{state: rangeIterator{small: true, cur: start, endSmall: end.Value, stepSmall: step, exclusive: instruction.Operands[0] != 0}}
			holder.iter.rangeIter = &holder.state
			vm.push(&holder.iter)
			return nil
		}
	}
	if err := vm.buildRange(instruction); err != nil {
		return err
	}
	return vm.iterInit(instruction)
}

func smallRangeBound(value runtime.Value) (int64, bool) {
	switch v := value.(type) {
	case runtime.SmallInt:
		return v.Value, true
	}
	return 0, false
}

func newRangeIterator(value runtime.Range) *iteratorValue {
	if value.Start.IsInt64() && value.End.IsInt64() && value.Step.IsInt64() && value.Step.Sign() != 0 {
		return &iteratorValue{rangeIter: &rangeIterator{
			small:     true,
			cur:       value.Start.Int64(),
			endSmall:  value.End.Int64(),
			stepSmall: value.Step.Int64(),
			exclusive: value.Exclusive,
		}}
	}
	return &iteratorValue{rangeIter: &rangeIterator{
		current:   new(big.Int).Set(value.Start),
		end:       new(big.Int).Set(value.End),
		step:      new(big.Int).Set(value.Step),
		exclusive: value.Exclusive,
	}}
}

func (iter *iteratorValue) next() (runtime.Value, bool, error) {
	if iter.list != nil {
		if runtime.AsyncActive() {
			value, ok := iter.list.At(iter.index)
			if !ok || iter.index >= iter.limit {
				return nil, false, nil
			}
			iter.index++
			return value, true, nil
		}
		if iter.index >= iter.limit || iter.index >= len(iter.list.Elements) {
			return nil, false, nil
		}
		value := iter.list.Elements[iter.index]
		iter.index++
		return value, true, nil
	}
	if iter.generator != nil {
		return iter.generator.NextFor(iter.consumer)
	}
	if iter.rangeIter != nil {
		value, ok := iter.rangeIter.next()
		return value, ok, nil
	}
	if iter.userIter != nil {
		return nil, false, errUserIterPlaceholder
	}
	if iter.index >= len(iter.values) {
		return nil, false, nil
	}
	value := iter.values[iter.index]
	iter.index++
	return value, true, nil
}

// errUserIterPlaceholder signals that the iterator backs a user
// *Instance and must be driven via the VM (which holds the call
// dispatcher). Callers that observe this error read userIter and
// dispatch __done()/__next() themselves.
var errUserIterPlaceholder = errors.New("user iterator must be advanced via VM")

func (iter *rangeIterator) next() (runtime.Value, bool) {
	if iter.small {
		return iter.nextSmall()
	}
	if !rangeContains(iter.current, iter.end, iter.step, iter.exclusive) {
		return nil, false
	}
	value := runtime.Int{Value: new(big.Int).Set(iter.current)}
	iter.current.Add(iter.current, iter.step)
	return value, true
}

// nextSmall is next for a range whose bounds fit in int64. It stops instead
// of wrapping if the next value would overflow.
func (iter *rangeIterator) nextSmall() (runtime.Value, bool) {
	if iter.done {
		return nil, false
	}
	cur, end, step := iter.cur, iter.endSmall, iter.stepSmall
	var inRange bool
	switch {
	case step > 0 && iter.exclusive:
		inRange = cur < end
	case step > 0:
		inRange = cur <= end
	case iter.exclusive:
		inRange = cur > end
	default:
		inRange = cur >= end
	}
	if !inRange {
		iter.done = true
		return nil, false
	}
	next := cur + step
	if (step > 0 && next < cur) || (step < 0 && next > cur) {
		iter.done = true
	} else {
		iter.cur = next
	}
	return runtime.SmallInt{Value: cur}, true
}

func rangeContains(current *big.Int, end *big.Int, step *big.Int, exclusive bool) bool {
	cmp := current.Cmp(end)
	if step.Sign() > 0 {
		if exclusive {
			return cmp < 0
		}
		return cmp <= 0
	}
	if exclusive {
		return cmp > 0
	}
	return cmp >= 0
}

func (vm *VM) unpackList(instruction Instruction) error {
	if len(instruction.Operands) < 3 {
		return vm.fatalError(instruction, "unpack instruction has invalid operands")
	}
	value, err := vm.getLocal(instruction.Operands[0])
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	targets := instruction.Operands[2:]
	list, ok := value.(*runtime.List)
	var items []runtime.Value
	if ok {
		items = list.Items()
	}
	if !ok || len(items) != len(targets) {
		kind := "loop"
		if instruction.Operands[1] == 1 {
			kind = "comprehension"
		}
		return vm.runtimeError(instruction, "cannot destructure %s into %d %s variables", value.TypeName(), len(targets), kind)
	}
	for i, slot := range targets {
		if err := vm.setLocal(slot, items[i]); err != nil {
			return vm.callPropagate(instruction, err)
		}
	}
	return nil
}

func (vm *VM) buildRange(instruction Instruction) error {
	stepValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	endValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	startValue, err := vm.pop()
	if err != nil {
		return vm.callPropagate(instruction, err)
	}
	// Char-range fast path: 'a'..'z' (single-character string operands)
	// builds an eager list<string> of single-character entries rather
	// than a Range value. Step is ignored - char ranges always step by 1.
	if startStr, ok := startValue.(runtime.String); ok && len([]rune(startStr.Value)) == 1 {
		endStr, ok := endValue.(runtime.String)
		if !ok || len([]rune(endStr.Value)) != 1 {
			return vm.runtimeError(instruction, "char range end must be a single-character string")
		}
		exclusive := instruction.Operands[0] != 0
		startRune := []rune(startStr.Value)[0]
		endRune := []rune(endStr.Value)[0]
		var elements []runtime.Value
		if startRune <= endRune {
			for r := startRune; r <= endRune; r++ {
				if exclusive && r == endRune {
					break
				}
				elements = append(elements, runtime.String{Value: string(r)})
			}
		} else {
			for r := startRune; r >= endRune; r-- {
				if exclusive && r == endRune {
					break
				}
				elements = append(elements, runtime.String{Value: string(r)})
			}
		}
		vm.push(&runtime.List{Elements: elements})
		return nil
	}
	start, ok := native.IntValueToBigInt(startValue)
	if !ok {
		return vm.runtimeError(instruction, "range start must be int")
	}
	var endBig *big.Int
	switch ev := endValue.(type) {
	case runtime.SmallInt:
		endBig = big.NewInt(ev.Value)
	case runtime.Int:
		endBig = ev.Value
	default:
		return vm.runtimeError(instruction, "range end must be int")
	}
	step, ok := native.IntValueToBigInt(stepValue)
	if !ok {
		return vm.runtimeError(instruction, "range step must be int")
	}
	if step.Sign() == 0 {
		return vm.runtimeError(instruction, "range step cannot be zero")
	}
	vm.push(runtime.Range{
		Start:     new(big.Int).Set(start),
		End:       new(big.Int).Set(endBig),
		Exclusive: instruction.Operands[0] != 0,
		Step:      new(big.Int).Set(step),
	})
	return nil
}

func (vm *VM) popExitCode(instruction Instruction) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	return vm.exitCode(instruction, value)
}

func (vm *VM) exitCode(instruction Instruction, value runtime.Value) (int, error) {
	switch v := value.(type) {
	case runtime.SmallInt:
		return int(v.Value), nil
	case runtime.Int:
		if !v.Value.IsInt64() {
			return 0, vm.runtimeError(instruction, "exit code is out of range")
		}
		return int(v.Value.Int64()), nil
	}
	return 0, vm.runtimeError(instruction, "sys.exit expects int")
}

func (vm *VM) addDefer(action deferredAction) {
	current := len(vm.defers) - 1
	vm.defers[current] = append(vm.defers[current], action)
}

// expandDeferSpread reads the frozen spread reference's CURRENT elements (fire time, not registration time) so an in-place mutation after defer is visible, matching the evaluator.
// mergeBoundaryFrames splices this VM's frames onto an error thrown in a sub-VM (defer wrapper, module hop), whose trace stops at the boundary; boundaryLine is the call site in this VM.
func (vm *VM) mergeBoundaryFrames(thrown runtime.Error, boundaryLine int) runtime.Error {
	if thrown.CallerLinked || thrown.TraceSealed() {
		return thrown
	}
	if len(thrown.TraceFrames) > 0 && vm.inlineFault == &thrown.TraceFrames[0] {
		vm.inlineFault = nil
		caller := len(thrown.TraceFrames) - vm.contractFrameCount(len(vm.frames))
		if caller == 0 && thrown.ErrorLine == 0 {
			thrown.ErrorLine = boundaryLine
		} else if caller == len(thrown.TraceFrames) && thrown.TopLevelLine == 0 {
			thrown.TopLevelLine, thrown.TopLevelSource = boundaryLine, vm.traceSource()
		} else if caller > 0 && caller < len(thrown.TraceFrames) && thrown.TraceFrames[caller].CallLine == 0 {
			thrown.TraceFrames[caller].CallLine = boundaryLine
		}
		return thrown
	}
	outer, outerTop, linked, outerSource := vm.snapshotTrace()
	thrown.CallerLinked = linked
	if len(outer) > 0 {
		if len(thrown.TraceFrames) > 0 {
			outer[0].CallLine = boundaryLine
		} else if thrown.ErrorLine == 0 {
			// Raised entering a frameless run: the boundary call is where it failed.
			thrown.ErrorLine = boundaryLine
		}
		thrown.AppendOuterFrames(outer)
		thrown.TopLevelLine, thrown.TopLevelSource = outerTop, outerSource
	} else if thrown.TopLevelLine == 0 {
		thrown.TopLevelLine, thrown.TopLevelSource = boundaryLine, vm.traceSource()
	}
	return thrown
}

// wrapDeferError re-raises a deferred call's typed throw or runtime fault with its clean message (catch class and trace survive); only a non-fault Go error gets the deferred-context wrap.
func (vm *VM) wrapDeferError(instruction Instruction, deferLine int, err error, format string, args ...any) error {
	if code, ok := runtime.SysExitCode(err); ok {
		return ExitError{Code: code}
	}
	if fault, ok := boundaryFaultToError(err); ok {
		return vm.uncaughtThrowError(instruction, vm.mergeBoundaryFrames(fault, deferLine))
	}
	return vm.runtimeError(atDeferLine(instruction, deferLine), format, args...)
}

// constructDeferred builds a deferred `ClassName(...)`, binding named and dict-spread arguments like a direct construction.
func (vm *VM) constructDeferred(instruction Instruction, action deferredAction, class runtime.BytecodeClass) (runtime.Value, error) {
	spread := deferredSpreadArgs{args: action.args, names: action.names}
	if action.spreadMask != nil {
		var err error
		if spread, err = expandDeferredSpreadArgs(action, true); err != nil {
			return nil, err
		}
	}
	named := slices.ContainsFunc(spread.names, func(n string) bool { return n != "" })
	if class.Module != vm.moduleName && vm.moduleLoader != nil {
		if !named {
			return vm.moduleLoader.ConstructModuleClass(class, spread.args, nil, vm)
		}
		args, names := spread.args, spread.names
		if slices.Contains(spread.fromSpread, true) {
			if params, err := vm.moduleLoader.ModuleConstructorParamNames(class.Module, class.Name); err == nil {
				args, names = dropUnknownSpreadNames(args, names, spread.fromSpread, params)
			}
		}
		return vm.moduleLoader.ConstructModuleClassNamed(class, args, names, nil, vm)
	}
	if !named {
		return vm.ConstructClassWithTypeArgs(class.Index, spread.args, nil)
	}
	ctors := vm.curMod.Chunk.Classes[class.Index].ConstructorIndices
	if len(ctors) > 1 && slices.Contains(spread.fromSpread, true) {
		_, ordered, err := vm.selectSpreadOverload(instruction, plainOverload(class.Name), ctors, spread.args, spread.names, spread.fromSpread, 1)
		if err != nil {
			return nil, err
		}
		return vm.ConstructClassWithTypeArgs(class.Index, ordered, nil)
	}
	args, names := spread.args, spread.names
	if len(ctors) == 1 && slices.Contains(spread.fromSpread, true) {
		params := vm.curMod.Chunk.Functions[ctors[0]].ParamNames
		if len(params) > 0 {
			params = params[1:]
		}
		args, names = dropUnknownSpreadNames(args, names, spread.fromSpread, params)
	}
	return vm.ConstructClassFastNamed(class.Index, args, names, nil)
}

// deferNativeError raises a deferred native call's failure with its classified error type, as the same call made directly would.
func (vm *VM) deferNativeError(instruction Instruction, deferLine int, err error) error {
	if code, ok := runtime.SysExitCode(err); ok {
		return ExitError{Code: code}
	}
	if fault, ok := boundaryFaultToError(err); ok {
		return vm.uncaughtThrowError(instruction, vm.mergeBoundaryFrames(fault, deferLine))
	}
	return vm.uncaughtThrowError(atDeferLine(instruction, deferLine), runtime.NewRecoverableError(err))
}

// atDeferLine reports a deferred call's own failure at its defer statement rather than the function exit.
func atDeferLine(instruction Instruction, deferLine int) Instruction {
	if deferLine > 0 {
		instruction.Line = int32(deferLine)
	}
	return instruction
}

// hofCallLine != 0 only while a native HOF dispatches a separate-VM callback, whose uncaught throw drops the host caller frames; splice them back on.
func (vm *VM) stitchHofCallbackError(err error) error {
	if err == nil || vm.hofCallLine == 0 {
		return err
	}
	if fault, ok := boundaryFaultToError(err); ok {
		return vm.uncaughtThrowError(Instruction{Line: int32(vm.hofCallLine)}, vm.mergeBoundaryFrames(fault, vm.hofCallLine))
	}
	return err
}

func (vm *VM) runDefers(instruction Instruction) error {
	return vm.runFrameDefers(instruction, false)
}

// runUnwindDefers runs the top frame's defers while an error or exit leaves it; their own errors yield to it.
func (vm *VM) runUnwindDefers(instruction Instruction) error {
	return vm.runFrameDefers(instruction, true)
}

// runFrameDefers runs every deferred action; a sys.exit outranks errors, otherwise the first error wins.
func (vm *VM) runFrameDefers(instruction Instruction, unwinding bool) error {
	if len(vm.defers) == 0 {
		return nil
	}
	current := len(vm.defers) - 1
	var exit, first error
	if len(vm.openGenerators) > 0 {
		if err := vm.closeOpenGenerators(current+1, math.MaxInt, instruction.Line); err != nil {
			var ex ExitError
			if errors.As(err, &ex) {
				exit = err
			} else {
				first = err
			}
		}
	}
	actions := vm.defers[current]
	defer clear(actions)
	// A call made by a deferred action re-extends vm.defers over this slot; it must not see these actions again.
	vm.defers[current] = actions[:0]
	vm.defers = vm.defers[:current]
	for i := len(actions) - 1; i >= 0; i-- {
		err := vm.runDeferredAction(instruction, actions[i])
		if err == nil {
			continue
		}
		var ex ExitError
		if errors.As(err, &ex) {
			exit, first = err, nil
			continue
		}
		if _, fatal := vm.faultToRuntimeError(err); fatal {
			return err
		}
		if first == nil && exit == nil && !unwinding {
			first = err
		}
	}
	if first != nil {
		return first
	}
	return exit
}

func (vm *VM) runDeferredAction(instruction Instruction, action deferredAction) error {
	switch action.kind {
	case deferKindPrint:
		if _, isString := action.value.(runtime.String); action.name != "" && !isString {
			return vm.deferNativeError(instruction, action.line, errors.New(action.name))
		}
		text, err := vm.displayStringAt(int32(action.line), action.value)
		if err != nil {
			return vm.wrapDeferError(instruction, action.line, err, "deferred print: %v", err)
		}
		if vm.shouldRouteDirectPrint() {
			if _, err := vm.statefulNativeCall("io", "print", []runtime.Value{runtime.String{Value: text}}, nil); err != nil {
				return vm.runtimeError(instruction, "deferred print: %v", err)
			}
			return nil
		}
		if _, err := fmt.Fprint(vm.stdout, text); err != nil {
			return err
		}
	case deferKindPrintln:
		text, err := vm.displayStringAt(int32(action.line), action.value)
		if err != nil {
			return vm.wrapDeferError(instruction, action.line, err, "deferred println: %v", err)
		}
		if vm.shouldRouteDirectPrint() {
			if _, err := vm.statefulNativeCall("io", "println", []runtime.Value{runtime.String{Value: text}}, nil); err != nil {
				return vm.runtimeError(instruction, "deferred println: %v", err)
			}
			return nil
		}
		if _, err := fmt.Fprintln(vm.stdout, text); err != nil {
			return err
		}
	case deferKindNative:
		args := action.args
		if action.spreadMask != nil {
			spread, err := expandDeferredSpreadArgs(action, false)
			if err != nil {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%v", err)
			}
			if spread.hasNamed {
				// The evaluator rejects named args mixed with spread on natives.
				return vm.deferNativeError(instruction, action.line, errors.New(runtime.NamedArgsUnsupported))
			}
			args = spread.args
		}
		if action.name == "sys.exit" && len(args) == 1 && len(action.names) == 0 {
			code, err := vm.exitCode(atDeferLine(instruction, action.line), args[0])
			if err != nil {
				return err
			}
			return ExitError{Code: code}
		}
		if len(action.names) > 0 && action.spreadMask == nil {
			if _, err := vm.evalNativeCallWithNames(action.name, args, action.names); err != nil {
				return vm.deferNativeError(instruction, action.line, err)
			}
		} else if _, err := vm.evalNativeCall(action.name, args); err != nil {
			return vm.deferNativeError(instruction, action.line, err)
		}
	case deferKindFunc:
		args := action.args
		if action.spreadMask != nil {
			spread, err := expandDeferredSpreadArgs(action, true)
			if err != nil {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%v", err)
			}
			args = spread.args
			if spread.hasNamed {
				fn := vm.curMod.Chunk.Functions[action.funcIdx]
				fa, fnames := dropUnknownSpreadNames(spread.args, spread.names, spread.fromSpread, fn.ParamNames)
				ordered, oerr := vm.orderRuntimeArguments(instruction, &fn, fa, fnames, 0)
				if oerr != nil {
					return oerr
				}
				args = ordered
			}
		}
		// A nested function that shares its parent's frame resolves outer locals against currentFrameBP, so it must run inline on the still-live parent frame, not through CallFunction's wrapper VM.
		deferFn := &vm.curMod.Chunk.Functions[action.funcIdx]
		if deferFn.SharesParentFrame && !deferFn.IsGenerator && !deferFn.Async {
			if _, err := vm.callBytecodeInline(action.funcIdx, args); err != nil {
				return vm.wrapDeferError(instruction, action.line, err, "deferred call: %v", err)
			}
		} else if _, err := vm.CallFunction(action.funcIdx, args); err != nil {
			return vm.wrapDeferError(instruction, action.line, err, "deferred call: %v", err)
		}
	case deferKindMethod:
		args := action.args
		names := action.names
		if action.spreadMask != nil {
			spread, err := expandDeferredSpreadArgs(action, true)
			if err != nil {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%v", err)
			}
			if slices.Contains(spread.fromSpread, true) && vm.takesListSpreadOnly(action.receiver, action.name) {
				return vm.runtimeError(atDeferLine(instruction, action.line), "spread argument must be a list")
			}
			args, names = spread.args, nil
			if spread.hasNamed {
				args, names = vm.dropUnknownFor(instruction, action.receiver, action.name, spread)
			}
		}
		if ordered, ok, err := bindCatalogNamedArgs(action.receiver, action.name, args, names); ok {
			if err == nil {
				if instance, isInstance := action.receiver.(*runtime.Instance); isInstance {
					_, err = vm.CallMethod(instance, action.name, ordered)
				} else {
					_, err = vm.callDeferredValueMethod(instruction, action.receiver, action.name, ordered)
				}
			}
			if err != nil {
				return vm.wrapDeferError(instruction, action.line, err, "deferred method call %s: %v", action.name, err)
			}
		} else if instance, ok := action.receiver.(*runtime.Instance); ok {
			if native.HasNames(names) && vm.inheritsBuiltinErrorMethod(instance, action.name) {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%s", runtime.NamedArgsUnsupported)
			}
			if len(names) > 0 {
				if _, err := vm.callInstanceMethodNamed(instruction, instance, action.name, args, names); err != nil {
					return vm.wrapDeferError(instruction, action.line, err, "deferred method call %s: %v", action.name, err)
				}
				return nil
			}
			if _, err := vm.CallMethod(instance, action.name, args); err != nil {
				return vm.wrapDeferError(instruction, action.line, err, "deferred method call %s: %v", action.name, err)
			}
		} else if _, isErr := action.receiver.(runtime.Error); isErr && native.HasNames(names) {
			return vm.runtimeError(atDeferLine(instruction, action.line), "%s", runtime.NamedArgsUnsupported)
		} else if _, err := vm.callDeferredValueMethod(instruction, action.receiver, action.name, args); err != nil {
			return vm.wrapDeferError(instruction, action.line, err, "deferred method call %s: %v", action.name, err)
		}
	case deferKindCallable:
		if vm.notInvokable(action.value) {
			return vm.runtimeError(atDeferLine(instruction, action.line), "%s is not callable", calleeOrValue(action.callee))
		}
		if class, ok := action.value.(runtime.BytecodeClass); ok {
			if _, err := vm.constructDeferred(instruction, action, class); err != nil {
				return vm.wrapDeferError(instruction, action.line, err, "deferred construction: %v", err)
			}
			return nil
		}
		args := action.args
		names := action.names
		if fn, isFn := action.value.(runtime.Function); isFn && fn.NativeKey != "" {
			if action.spreadMask != nil {
				spread, err := expandDeferredSpreadArgs(action, true)
				if err != nil {
					return vm.runtimeError(atDeferLine(instruction, action.line), "%v", err)
				}
				for i, f := range spread.fromSpread {
					if f && spread.names[i] != "" {
						return vm.runtimeError(atDeferLine(instruction, action.line), "spread argument must be a list")
					}
				}
				args, names = spread.args, spread.names
			}
			ordered, err := native.BindNativeValueArgs(fn.NativeKey, args, names)
			if err == nil {
				_, err = vm.evalNativeCallWithNames(fn.NativeKey, ordered, nil)
			}
			if err != nil {
				return vm.deferNativeError(instruction, action.line, err)
			}
			return nil
		}
		if action.spreadMask != nil {
			spread, err := expandDeferredSpreadArgs(action, true)
			if err != nil {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%v", err)
			}
			if fn, isFn := action.value.(runtime.Function); isFn && fn.PrimitiveMethod != "" && slices.Contains(spread.fromSpread, true) {
				return vm.runtimeError(atDeferLine(instruction, action.line), "spread argument must be a list")
			}
			args, names = spread.args, nil
			if set, ok := action.value.(runtime.OverloadedFunction); ok && spread.hasNamed && len(set.Callables) == 0 && len(set.Indices) > 0 {
				if _, err := vm.callOverloadedSpread(set, spread.args, spread.names, spread.fromSpread); err != nil {
					return vm.wrapDeferError(instruction, action.line, err, "deferred callable call: %v", err)
				}
				return nil
			}
			if spread.hasNamed {
				args, names = vm.dropUnknownFor(instruction, action.value, "", spread)
			}
		}
		if fn, isFn := action.value.(runtime.Function); isFn && fn.PrimitiveMethod != "" && native.HasNames(names) {
			ordered, found, err := bindCatalogNamedArgs(fn.PrimitiveReceiver, fn.PrimitiveMethod, args, names)
			if !found {
				err = errors.New(runtime.NamedArgsUnsupported)
			}
			if err != nil {
				return vm.runtimeError(atDeferLine(instruction, action.line), "%s", err.Error())
			}
			args, names = ordered, nil
		}
		if fn, isFn := action.value.(runtime.Function); isFn && len(names) > 0 && fn.NativeNamed != nil {
			if _, err := vm.callNamedAt(action.line, fn, args, names); err != nil {
				return vm.wrapDeferError(instruction, action.line, err, "deferred callable call: %v", err)
			}
			return nil
		}
		if len(names) > 0 {
			reordered, err := vm.reorderCallableNamedArgs(instruction, action.value, args, names)
			if err != nil {
				return vm.runtimeError(instruction, "deferred callable call: %v", err)
			}
			args = reordered
		}
		savedHofLine := vm.hofCallLine
		vm.hofCallLine = action.line
		_, err := vm.callCallable(action.value, args)
		vm.hofCallLine = savedHofLine
		if err != nil {
			if fault, ok := boundaryFaultToError(err); ok {
				return vm.uncaughtThrowError(instruction, fault)
			}
			return vm.wrapDeferError(instruction, action.line, err, "deferred callable call: %v", err)
		}
	default:
		return vm.runtimeError(instruction, "unknown deferred action kind")
	}
	return nil
}

func (vm *VM) Exports() (map[string]runtime.Value, error) {
	exports := map[string]runtime.Value{}
	for _, export := range vm.chunk.Exports {
		if len(export.OverloadIndices) > 0 {
			ov := vm.overloadedValue(export.OverloadIndices)
			ov.Name = export.Name
			ov.Module = vm.moduleName
			ov.Indices = append([]int64(nil), export.OverloadIndices...)
			exports[export.Name] = ov
			continue
		}
		if export.FunctionIndex >= 0 {
			function := runtime.BytecodeFunction{Name: export.Name, Index: export.FunctionIndex, Module: vm.moduleName}
			if int(export.FunctionIndex) < len(vm.chunk.Functions) {
				info := vm.chunk.Functions[export.FunctionIndex]
				function.Doc = info.Doc
				function.TypeParameters = append([]string(nil), info.TypeParameters...)
				function.Parameters = parameterMetadataFromFunctionInfo(info, 0)
				function.ReturnType = info.ReturnType
				function.DeclaredReturnType = info.reflectedReturnType()
				function.Async = info.Async
				function.Variadic = info.Variadic
				function.Decorators = append([]runtime.DecoratorMetadata(nil), info.Decorators...)
				function.DefLine = info.DefLine
				function.DefColumn = info.DefColumn
			}
			exports[export.Name] = function
			continue
		}
		if export.ClassIndex >= 0 {
			decorators := []runtime.DecoratorMetadata(nil)
			methodDecorators := map[string][]runtime.DecoratorMetadata(nil)
			staticDecorators := map[string][]runtime.DecoratorMetadata(nil)
			methodMetadata := map[string][]runtime.FunctionMetadata(nil)
			staticMetadata := map[string][]runtime.FunctionMetadata(nil)
			if int(export.ClassIndex) < len(vm.chunk.Classes) {
				classInfo := vm.chunk.Classes[export.ClassIndex]
				decorators = classInfo.ReflectionDecorators()
				methodDecorators = classInfo.MethodDecorators
				staticDecorators = classInfo.StaticDecorators
				methodMetadata = vm.classFunctionMetadata(classInfo.Methods, "method", 1)
				staticMetadata = vm.classFunctionMetadata(classInfo.StaticMethods, "staticMethod", 0)
			}
			if dec, exists := vm.decoratedClasses[export.ClassIndex]; exists {
				exports[export.Name] = dec
				continue
			}
			classValue := runtime.BytecodeClass{Name: export.Name, Index: export.ClassIndex, Decorators: decorators, MethodDecorators: methodDecorators, StaticDecorators: staticDecorators, MethodMetadata: methodMetadata, StaticMetadata: staticMetadata}
			if int(export.ClassIndex) < len(vm.chunk.Classes) {
				classInfo := vm.chunk.Classes[export.ClassIndex]
				classValue.Module = vm.moduleName
				classValue.Doc = classInfo.Doc
				classValue.Parent = classInfo.ParentName
				classValue.Fields = append([]string(nil), classInfo.FieldNames...)
				classValue.Interfaces = append([]string(nil), classInfo.Implements...)
				classValue.ConstructorMetadata = vm.constructorFunctionMetadata(classInfo.ConstructorIndices)
				classValue.DefLine = classInfo.DefLine
				classValue.DefColumn = classInfo.DefColumn
				sort.Strings(classValue.Fields)
				sort.Strings(classValue.Interfaces)
			}
			exports[export.Name] = classValue
			continue
		}
		if export.InterfaceIndex >= 0 {
			exports[export.Name] = vm.buildRuntimeInterface(export.Name, map[string]bool{})
			continue
		}
		value, err := vm.getGlobal(export.Slot)
		if err != nil {
			return nil, fmt.Errorf("export %s: %w", export.Name, err)
		}
		// Stamp an exported enum's home module so a foreign VM routes its
		// method calls back to this chunk's function table.
		if enumDef, ok := value.(*runtime.EnumDef); ok && enumDef.Module == "" {
			enumDef.Module = vm.moduleName
		}
		exports[export.Name] = value
	}
	return exports, nil
}

// lowerConstantName returns the lowercased form of a String constant
// at the given index, memoised in nameLowerCache so the lookup amortises
// to a slice read on the hot method-dispatch path.
func (vm *VM) constantsLen() int {
	return len(vm.curMod.Chunk.Constants) + len(vm.constantsExtra)
}

// isWrapperArgConstant reports a constant that is a runtime argument handed to a wrapper call, not a compiled literal.
func (vm *VM) isWrapperArgConstant(index int64) bool {
	return int(index) >= len(vm.curMod.Chunk.Constants) || int(index) < vm.wrapperArgPrefix
}

func (vm *VM) constantValue(index int64) runtime.Value {
	if base := vm.curMod.Chunk.Constants; int(index) < len(base) {
		return base[index]
	}
	return vm.constantsExtra[int(index)-len(vm.curMod.Chunk.Constants)]
}

func sameInstructionBase(a, b []Instruction) bool {
	return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0])
}

func (vm *VM) lowerConstantName(index int64, original string) string {
	if index < 0 {
		return strings.ToLower(original)
	}
	if int(index) >= len(vm.curMod.Chunk.Constants) {
		// Extras-tail constant (wrapper call argument): not cacheable.
		return strings.ToLower(original)
	}
	if int(index) < len(vm.nameLowerCache) {
		if lowered := vm.nameLowerCache[index]; lowered != "" {
			return lowered
		}
	} else {
		// Grow cache to match constants pool size.
		grown := make([]string, len(vm.curMod.Chunk.Constants))
		copy(grown, vm.nameLowerCache)
		vm.nameLowerCache = grown
	}
	lowered := strings.ToLower(original)
	if lowered == "" {
		lowered = original // preserve the "not cached" sentinel for empty original
	}
	vm.nameLowerCache[index] = lowered
	return lowered
}

// cloneContainerDefault returns a fresh copy of a mutable container
// value used as a function-parameter default. Sharing the same dict
// or set across calls would let one call's mutations leak into a
// later call (the Python "mutable default argument" trap). Empty
// containers (the common case for `dict opts = {}` / `list xs = []` /
// `set s = set()`) clone in constant time; non-container values are
// returned as-is. Lists are technically immutable in Geblang (push
// returns a new list), but the clone is cheap and defensive.
func cloneContainerDefault(v runtime.Value) runtime.Value {
	switch val := v.(type) {
	case runtime.Dict:
		cloned := make(map[string]runtime.DictEntry, val.Len())
		order := make([]string, 0, val.Len())
		val.ForEachEntry(func(k string, entry runtime.DictEntry) bool {
			cloned[k] = entry
			order = append(order, k)
			return true
		})
		return runtime.DictFromEntries(cloned, &order)
	case runtime.Set:
		cloned := make(map[string]runtime.SetEntry, val.Len())
		for k, entry := range val.All() {
			cloned[k] = entry
		}
		return runtime.NewSet(cloned)
	case *runtime.List:
		items := val.Items()
		if len(items) == 0 {
			return &runtime.List{Elements: nil}
		}
		cloned := make([]runtime.Value, len(items))
		copy(cloned, items)
		return &runtime.List{Elements: cloned}
	}
	return v
}

// stripModulePrefix returns the trailing identifier of a possibly
// qualified type name. "mod.Sub" -> "Sub"; "Sub" -> "Sub". Matches
// `simpleTypeName` in the evaluator.
func stripModulePrefix(typeName string) string {
	head := typeName
	// A dot inside type arguments or a signature (`box.Box<goods.Order>`, `func(zoo.Dog)`) qualifies that part, not the base.
	if open := strings.IndexAny(typeName, "<("); open >= 0 {
		head = typeName[:open]
	}
	if dot := strings.LastIndexByte(head, '.'); dot >= 0 {
		return typeName[dot+1:]
	}
	return typeName
}

// dictKeyFor is a fast-path wrapper around native.DictKey for the
// dict / set hot paths. User code keys dicts overwhelmingly by
// string or small integer; both build their canonical key string
// without any allocation beyond the result, while
// `native.DictKey` dispatches through a type switch that also
// handles composite keys recursively. This helper inlines those
// two common cases and falls through to the canonical
// implementation for everything else; the Go compiler can inline
// the wrapper itself when the call site has a known key shape.
func dictKeyFor(value runtime.Value) string {
	switch v := value.(type) {
	case runtime.String:
		return runtime.DictStringKeyPrefix + v.Value
	case runtime.SmallInt:
		return "i" + strconv.FormatInt(v.Value, 10)
	}
	return native.DictKey(value)
}

// storeKeyFor is dictKeyFor for writes, rejecting a key that contains itself.
func storeKeyFor(value runtime.Value) (string, error) {
	switch v := value.(type) {
	case runtime.String:
		return runtime.DictStringKeyPrefix + v.Value, nil
	case runtime.SmallInt:
		return "i" + strconv.FormatInt(v.Value, 10), nil
	}
	return native.DictKeyChecked(value)
}

// errorParentChain records an error class's ancestors, immediate parent first, so catch and instanceof resolve without the declaring chunks.
func (vm *VM) errorParentChain(classInfo *ClassInfo) []string {
	parents, _, _ := vm.errorAncestry(classInfo)
	return parents
}

// errorAncestry walks classInfo's ancestors across modules; settled is false when an ancestor's module could not be resolved.
func (vm *VM) errorAncestry(classInfo *ClassInfo) (parents []string, isError bool, settled bool) {
	chunk := &vm.curMod.Chunk
	// The depth bound stops a malformed cyclic chain.
	for current, depth := classInfo, 0; current.ParentName != "" && depth < 256; depth++ {
		parents = append(parents, current.ParentName)
		if current.ParentIndex >= 0 && int(current.ParentIndex) < len(chunk.Classes) {
			current = &chunk.Classes[current.ParentIndex]
			continue
		}
		if isBuiltinErrorClass(current.ParentName) {
			for next := runtime.BuiltinErrorParent(current.ParentName); next != ""; next = runtime.BuiltinErrorParent(next) {
				parents = append(parents, next)
			}
			return parents, true, true
		}
		module, name, ok := splitQualifiedClassName(current.ParentName)
		if !ok {
			return parents, false, true
		}
		info, foreign, found := vm.foreignClassInfo(module, name)
		if !found {
			return parents, false, false
		}
		current, chunk = info, foreign
	}
	return parents, false, true
}

// foreignClassInfo returns module's declaration of class and the chunk its indices refer to, loading the module if needed.
func (vm *VM) foreignClassInfo(module, class string) (*ClassInfo, *Chunk, bool) {
	if vm.moduleLoader == nil {
		return nil, nil, false
	}
	// The entry script (module "") is never loadable; its chunk is registered with the loader directly.
	if module != "" {
		if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
			return nil, nil, false
		}
	}
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok || chunk == nil {
		return nil, nil, false
	}
	for i := range chunk.Classes {
		if chunk.Classes[i].Name == class {
			return &chunk.Classes[i], chunk, true
		}
	}
	return nil, nil, false
}

func (vm *VM) popString(instruction Instruction, message string) (string, error) {
	value, err := vm.pop()
	if err != nil {
		return "", vm.callPropagate(instruction, err)
	}
	stringValue, ok := value.(runtime.String)
	if !ok {
		return "", vm.runtimeError(instruction, "%s", message)
	}
	return stringValue.Value, nil
}

func (vm *VM) constantString(instruction Instruction, message string) (string, error) {
	if len(instruction.Operands) < 1 {
		return "", vm.runtimeError(instruction, "instruction missing constant operand")
	}
	return vm.constantStringAt(instruction, instruction.Operands[0], message)
}

func (vm *VM) constantStringAt(instruction Instruction, index int64, message string) (string, error) {
	if index < 0 || int(index) >= vm.constantsLen() {
		return "", vm.runtimeError(instruction, "constant index out of range")
	}
	stringValue, ok := vm.constantValue(index).(runtime.String)
	if !ok {
		return "", vm.runtimeError(instruction, "%s", message)
	}
	return stringValue.Value, nil
}

func indexInt(value runtime.Value) (int, error) {
	switch v := value.(type) {
	case runtime.SmallInt:
		return int(v.Value), nil
	case runtime.Int:
		if !v.Value.IsInt64() {
			return 0, runtime.ClassifiedError{Class: "ValueError", Message: "index is out of range"}
		}
		return int(v.Value.Int64()), nil
	}
	return 0, runtime.ClassifiedError{Class: "TypeError", Message: fmt.Sprintf("index must be int, got %s", value.TypeName())}
}

// push wraps a runtime.Value into a VMValue and appends it to the stack.
// Hot opcode handlers that already produce VMValue should call pushVM
// directly to skip the conversion.
func (vm *VM) push(value runtime.Value) {
	vm.stack = append(vm.stack, runtime.VMValueFromValue(value))
	if len(vm.stack) > vm.stackHigh {
		vm.stackHigh = len(vm.stack)
	}
}

// pushVM pushes a pre-converted VMValue. Used by the hot integer/bool
// opcode fast paths to avoid round-tripping through the runtime.Value
// interface.
func (vm *VM) pushVM(value runtime.VMValue) {
	vm.stack = append(vm.stack, value)
	if len(vm.stack) > vm.stackHigh {
		vm.stackHigh = len(vm.stack)
	}
}

func (vm *VM) truncateStack(n int) {
	if n == len(vm.stack)-1 {
		if vm.stack[n].Boxed != nil {
			vm.stack[n].Boxed = nil
		}
		vm.stack = vm.stack[:n]
		return
	}
	vm.truncateStackRange(n)
}

func (vm *VM) truncateStackRange(n int) {
	releaseBoxed(vm.stack[n:])
	vm.stack = vm.stack[:n]
}

// releaseBoxed drops dead references field-wise: clear() on a pointerful slice costs a bulk barrier per call.
func releaseBoxed(values []runtime.VMValue) {
	for i := range values {
		if values[i].Boxed != nil {
			values[i].Boxed = nil
		}
	}
}

func (vm *VM) pop() (runtime.Value, error) {
	if len(vm.stack) == 0 {
		return nil, fmt.Errorf("stack underflow")
	}
	value := vm.stack[len(vm.stack)-1]
	vm.truncateStack(len(vm.stack) - 1)
	return value.ToValue(), nil
}

// popVM returns the top VMValue without converting to runtime.Value.
func (vm *VM) popVM() (runtime.VMValue, error) {
	if len(vm.stack) == 0 {
		return runtime.VMValueNull, fmt.Errorf("stack underflow")
	}
	value := vm.stack[len(vm.stack)-1]
	vm.truncateStack(len(vm.stack) - 1)
	return value, nil
}

func (vm *VM) peek() (runtime.Value, error) {
	if len(vm.stack) == 0 {
		return nil, fmt.Errorf("stack underflow")
	}
	return vm.stack[len(vm.stack)-1].ToValue(), nil
}

// peekVM returns the top VMValue without converting to runtime.Value.
// Use when the caller only needs Kind/AsBool/I64 access and would
// otherwise pay an interface boxing in peek().
func (vm *VM) peekVM() (runtime.VMValue, error) {
	if len(vm.stack) == 0 {
		return runtime.VMValueNull, fmt.Errorf("stack underflow")
	}
	return vm.stack[len(vm.stack)-1], nil
}

func bitwiseMagicName(op Op) (string, bool) {
	switch op {
	case OpBitAnd:
		return "__bitand", true
	case OpBitOr:
		return "__bitor", true
	case OpBitXor:
		return "__bitxor", true
	case OpLShift:
		return "__lshift", true
	case OpRShift:
		return "__rshift", true
	}
	return "", false
}

func (vm *VM) bitwiseInfix(instruction Instruction, ip int) (int, error) {
	right, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	left, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if instance, ok := left.(*runtime.Instance); ok {
		if methodName, ok := bitwiseMagicName(instruction.Op); ok {
			if instance.Class.Module == vm.moduleName {
				classInfo, ok := vm.classInfo(instance.Class.Name)
				if !ok {
					return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
				}
				if indices, ok := vm.lookupMethod(classInfo, methodName); ok {
					functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload(methodName), indices, []runtime.Value{right}, 1)
					if err != nil {
						return 0, err
					}
					return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance, right}, nil)
				}
			}
			if nextIP, handled, err := vm.pushForeignDunder(instruction, ip, instance, methodName, []runtime.Value{right}); handled {
				return nextIP, err
			}
		}
	}
	lb, lok := native.IntValueToBigInt(left)
	rb, rok := native.IntValueToBigInt(right)
	if !lok || !rok {
		return 0, vm.callPropagate(instruction, native.UnsupportedOperandsError(binaryOpSymbol(instruction.Op), left.TypeName(), right.TypeName()))
	}
	var result *big.Int
	switch instruction.Op {
	case OpBitAnd:
		result = new(big.Int).And(lb, rb)
	case OpBitOr:
		result = new(big.Int).Or(lb, rb)
	case OpBitXor:
		result = new(big.Int).Xor(lb, rb)
	case OpLShift:
		if !rb.IsUint64() {
			return 0, vm.typedFault(instruction, "ValueError", fmt.Sprintf("shift amount must be a non-negative int, got %s", rb.String()))
		}
		if err := native.CheckShiftBits(lb, rb); err != nil {
			return 0, vm.callPropagate(instruction, err)
		}
		result = new(big.Int).Lsh(lb, uint(rb.Uint64()))
	case OpRShift:
		if !rb.IsUint64() {
			return 0, vm.typedFault(instruction, "ValueError", fmt.Sprintf("shift amount must be a non-negative int, got %s", rb.String()))
		}
		result = new(big.Int).Rsh(lb, uint(rb.Uint64()))
	}
	if result.IsInt64() {
		vm.push(runtime.SmallInt{Value: result.Int64()})
	} else {
		vm.push(runtime.Int{Value: result})
	}
	return -1, nil
}

func (vm *VM) bitwiseNot(instruction Instruction, ip int) (int, error) {
	value, err := vm.pop()
	if err != nil {
		return 0, vm.callPropagate(instruction, err)
	}
	if instance, ok := value.(*runtime.Instance); ok {
		if instance.Class.Module == vm.moduleName {
			classInfo, ok := vm.classInfo(instance.Class.Name)
			if !ok {
				return 0, vm.runtimeError(instruction, "unknown class %s", instance.Class.Name)
			}
			if indices, ok := vm.lookupMethod(classInfo, "__bitnot"); ok {
				functionIndex, err := vm.selectRuntimeFunction(instruction, plainOverload("__bitnot"), indices, nil, 1)
				if err != nil {
					return 0, err
				}
				return vm.startPrevalidatedFunction(instruction, ip, &vm.curMod.Chunk.Functions[functionIndex], []runtime.Value{instance}, nil)
			}
		}
		if nextIP, handled, err := vm.pushForeignDunder(instruction, ip, instance, "__bitnot", nil); handled {
			return nextIP, err
		}
	}
	intVal, ok := native.IntValueToBigInt(value)
	if !ok {
		return 0, vm.typedFault(instruction, "TypeError", fmt.Sprintf("~ expects int, got %s", value.TypeName()))
	}
	result := new(big.Int).Not(intVal)
	if result.IsInt64() {
		vm.push(runtime.SmallInt{Value: result.Int64()})
	} else {
		vm.push(runtime.Int{Value: result})
	}
	return -1, nil
}

func (vm *VM) setGlobal(slot int64, value runtime.Value) error {
	return vm.setGlobalVM(slot, runtime.VMValueFromValue(value))
}

func (vm *VM) setGlobalVM(slot int64, value runtime.VMValue) error {
	if int(slot) >= len(vm.curGlobals) {
		vm.globalsStamp = 0
		if err := ensureSlot(&vm.globals, slot, "global"); err != nil {
			return err
		}
		vm.curGlobals = vm.globals
	}
	// Fast path: no wrap-bridge worker can be touching this VM's globals.
	if !vm.bridgeActive.Load() {
		vm.curGlobals[slot] = value
		vm.globalsStamp = 0
		vm.markGlobalWritten(int(slot))
		return nil
	}
	vm.globalsMu.Lock()
	vm.curGlobals[slot] = value
	vm.globalsStamp = 0
	vm.markGlobalDirtyLocked(int(slot))
	vm.globalsMu.Unlock()
	return nil
}

// markGlobalWritten records a lock-free global write for loader write-back.
func (vm *VM) markGlobalWritten(slot int) {
	if vm.persistGlobals {
		vm.markGlobalDirtyLocked(slot)
	}
}

// markGlobalDirtyLocked records that slot has been written and grows the
// dirty-bitset alongside vm.globals if a previous ensureSlot grew the
// globals slice beyond the bitset's capacity. Caller holds globalsMu.
func (vm *VM) markGlobalDirtyLocked(slot int) {
	if slot < 0 {
		return
	}
	if slot >= len(vm.dirtyGlobals) {
		size := len(vm.globals)
		if size <= slot {
			size = slot + 1
		}
		grown := make([]bool, size)
		copy(grown, vm.dirtyGlobals)
		vm.dirtyGlobals = grown
	}
	vm.markDirtySlot(slot)
}

// markDirtySlot sets slot in dirtyGlobals (which must be long enough) and
// records it in dirtySlots the first time.
func (vm *VM) markDirtySlot(slot int) {
	if !vm.dirtyGlobals[slot] {
		vm.dirtyGlobals[slot] = true
		vm.dirtySlots = append(vm.dirtySlots, slot)
	}
}

func (vm *VM) getGlobal(slot int64) (runtime.Value, error) {
	if int(slot) >= len(vm.curGlobals) {
		vm.globalsStamp = 0
		if err := ensureSlot(&vm.globals, slot, "global"); err != nil {
			return nil, err
		}
		vm.curGlobals = vm.globals
	}
	value := vm.curGlobals[slot]
	if value.Kind == runtime.VMKindUnset {
		return nil, vm.undefinedGlobalError(slot)
	}
	if value.Kind == runtime.VMKindBoxed {
		switch boxed := value.Boxed.(type) {
		case *runtime.StringAccumulator:
			s := boxed.Materialize()
			vm.curGlobals[slot] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: s}
			vm.globalsStamp = 0
			return s, nil
		case *runtime.ImportedVar:
			return vm.importedVarValue(boxed), nil
		case *runtime.LazyCopy:
			vm.settleGlobal(slot, boxed)
			return vm.getGlobal(slot)
		}
	}
	return value.ToValue(), nil
}

// settleGlobal replaces a deferred global with the request's copy unless the slot changed meanwhile.
func (vm *VM) settleGlobal(slot int64, lazy *runtime.LazyCopy) {
	value := runtime.VMValueFromValue(lazy.Settle())
	if !vm.bridgeActive.Load() {
		vm.curGlobals[slot] = value
		return
	}
	vm.globalsMu.Lock()
	if int(slot) < len(vm.curGlobals) {
		if cur, ok := vm.curGlobals[slot].Boxed.(*runtime.LazyCopy); ok && cur == lazy {
			vm.curGlobals[slot] = value
		}
	}
	vm.globalsMu.Unlock()
}

func (vm *VM) getGlobalVM(slot int64) (runtime.VMValue, error) {
	if int(slot) >= len(vm.curGlobals) {
		vm.globalsStamp = 0
		if err := ensureSlot(&vm.globals, slot, "global"); err != nil {
			return runtime.VMValueNull, err
		}
		vm.curGlobals = vm.globals
	}
	value := vm.curGlobals[slot]
	if value.Kind == runtime.VMKindUnset {
		return runtime.VMValueNull, vm.undefinedGlobalError(slot)
	}
	if value.Kind == runtime.VMKindBoxed {
		switch boxed := value.Boxed.(type) {
		case *runtime.StringAccumulator:
			materialized := runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: boxed.Materialize()}
			vm.curGlobals[slot] = materialized
			vm.globalsStamp = 0
			return materialized, nil
		case *runtime.ImportedVar:
			return runtime.VMValueFromValue(vm.importedVarValue(boxed)), nil
		case *runtime.LazyCopy:
			vm.settleGlobal(slot, boxed)
			return vm.getGlobalVM(slot)
		}
	}
	return value, nil
}

func (vm *VM) writeCell(cell *runtime.BytecodeCell, value runtime.Value) {
	locked := vm.lockProgramWrite()
	cell.Value = value
	runtime.UnlockProgramWrite(locked)
}

func (vm *VM) setLocal(slot int64, value runtime.Value) error {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		if err := vm.ensureLocalSlot(slot); err != nil {
			return err
		}
	}
	cur := vm.localsStack[idx]
	if cur.Kind == runtime.VMKindBoxed {
		if cell, ok := cur.Boxed.(*runtime.BytecodeCell); ok {
			if _, replacingCell := value.(*runtime.BytecodeCell); !replacingCell {
				vm.writeCell(cell, value)
				return nil
			}
		}
	}
	vm.localsStack[idx] = runtime.VMValueFromValue(value)
	return nil
}

func (vm *VM) setLocalVM(slot int64, value runtime.VMValue) error {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		if err := vm.ensureLocalSlot(slot); err != nil {
			return err
		}
	}
	cur := vm.localsStack[idx]
	if cur.Kind == runtime.VMKindBoxed {
		if cell, ok := cur.Boxed.(*runtime.BytecodeCell); ok {
			if _, replacingCell := value.Boxed.(*runtime.BytecodeCell); !replacingCell || value.Kind != runtime.VMKindBoxed {
				vm.writeCell(cell, value.ToValue())
				return nil
			}
		}
	}
	vm.localsStack[idx] = value
	return nil
}

// A conditional del must execute before a repeated declaration can bind.
func (vm *VM) rebindDeletedLocal(instruction Instruction, value runtime.VMValue) (runtime.VMValue, error) {
	previous := vm.localsStack[vm.currentFrameBP+int(instruction.Operands[1])]
	cell, captured := previous.Boxed.(*runtime.BytecodeCell)
	captured = captured && previous.Kind == runtime.VMKindBoxed
	if previous.Kind != runtime.VMKindUnset && !(captured && cell.Value == nil) {
		name, err := vm.constantStringAt(instruction, instruction.Operands[2], "local name must be string")
		if err != nil {
			return runtime.VMValue{}, err
		}
		return runtime.VMValue{}, fmt.Errorf("%q is already declared in this scope", name)
	}
	if captured {
		vm.writeCell(cell, value.ToValue())
		return previous, nil
	}
	return value, nil
}

// defineLocalVM replaces cells so each loop iteration can capture a fresh binding.
func (vm *VM) defineLocalVM(slot int64, value runtime.VMValue) error {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		if err := vm.ensureLocalSlot(slot); err != nil {
			return err
		}
		idx = vm.currentFrameBP + int(slot)
	}
	vm.localsStack[idx] = value
	return nil
}

func (vm *VM) getLocal(slot int64) (runtime.Value, error) {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		if err := vm.ensureLocalSlot(slot); err != nil {
			return nil, err
		}
	}
	value := vm.localsStack[idx]
	if value.Kind == runtime.VMKindUnset {
		return nil, fmt.Errorf("local is undefined")
	}
	if value.Kind == runtime.VMKindBoxed {
		if cell, ok := value.Boxed.(*runtime.BytecodeCell); ok {
			if cell.Value == nil {
				return nil, fmt.Errorf("local is undefined")
			}
			if pending, ok := cell.Value.(runtime.PendingFunction); ok {
				return nil, pendingFunctionError(pending)
			}
			return cell.Value, nil
		}
		if acc, ok := value.Boxed.(*runtime.StringAccumulator); ok {
			s := acc.Materialize()
			vm.localsStack[idx] = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: s}
			return s, nil
		}
	}
	return value.ToValue(), nil
}

func (vm *VM) getLocalVM(slot int64) (runtime.VMValue, error) {
	idx := vm.currentFrameBP + int(slot)
	if idx >= len(vm.localsStack) {
		if err := vm.ensureLocalSlot(slot); err != nil {
			return runtime.VMValueNull, err
		}
	}
	value := vm.localsStack[idx]
	if value.Kind == runtime.VMKindUnset {
		return runtime.VMValueNull, fmt.Errorf("local is undefined")
	}
	if value.Kind == runtime.VMKindBoxed {
		if cell, ok := value.Boxed.(*runtime.BytecodeCell); ok {
			if cell.Value == nil {
				return runtime.VMValueNull, fmt.Errorf("local is undefined")
			}
			if pending, ok := cell.Value.(runtime.PendingFunction); ok {
				return runtime.VMValueNull, pendingFunctionError(pending)
			}
			return runtime.VMValueFromValue(cell.Value), nil
		}
		if acc, ok := value.Boxed.(*runtime.StringAccumulator); ok {
			materialized := runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: acc.Materialize()}
			vm.localsStack[idx] = materialized
			return materialized, nil
		}
	}
	return value, nil
}

// pendingFunctionError matches the evaluator's error for a nested function called before its declaration ran.
func pendingFunctionError(pending runtime.PendingFunction) error {
	return fmt.Errorf("%q is not declared", pending.Name)
}

func (vm *VM) ensureLocalSlot(slot int64) error {
	if slot < 0 {
		return fmt.Errorf("local slot out of range")
	}
	maxInt := int64(int(^uint(0) >> 1))
	if slot > maxInt {
		return fmt.Errorf("local slot out of range")
	}
	end := vm.currentFrameBP + int(slot) + 1
	vm.ensureLocalsStack(end)
	return nil
}

func ensureSlot(values *[]runtime.VMValue, slot int64, label string) error {
	if slot < 0 {
		return fmt.Errorf("%s slot out of range", label)
	}
	maxInt := int64(int(^uint(0) >> 1))
	if slot > maxInt {
		return fmt.Errorf("%s slot out of range", label)
	}
	target := int(slot) + 1
	if target <= len(*values) {
		return nil
	}
	newLen := len(*values)
	if newLen == 0 {
		newLen = 1
	}
	for newLen < target {
		newLen *= 2
	}
	grown := make([]runtime.VMValue, newLen)
	copy(grown, *values)
	*values = grown
	return nil
}

// Pop frames a completed inline run left above baseline (after an uncaught throw) so a shared re-entry worker's next run does not inherit them.
func (vm *VM) dropInlineRunFrames(baseline int) {
	for len(vm.frames) > baseline {
		idx := len(vm.frames) - 1
		slot := &vm.frames[idx]
		vm.popLocalsStackFrame(slot)
		*slot = callFrame{}
		vm.frames = vm.frames[:idx]
	}
}

// Converts outermost-first frame snapshot to innermost-first contract frames; frame i pairs its CallLine with frame i+1's callLine.
func (vm *VM) snapshotContractFrames() (frames []runtime.StackFrame, topLevelLine int) {
	frames, topLevelLine, _, _ = vm.snapshotTrace()
	return frames, topLevelLine
}

// snapshotTrace continues the snapshot through the caller VMs of a cross-module or wrapper run; linked reports that it did, top locates topLevelLine.
func (vm *VM) snapshotTrace() (frames []runtime.StackFrame, topLevelLine int, linked bool, top runtime.FrameSource) {
	frames, topLevelLine = vm.ownContractFrames()
	if vm.traceHost == nil {
		return frames, topLevelLine, false, vm.traceSource()
	}
	return vm.linkedSnapshot(frames, topLevelLine)
}

// decoratedSpan marks the innermost end frames of a trace that one decorated call produced.
type decoratedSpan struct {
	end  int
	name string
}

// linkedSnapshot appends each suspended host's frames; any broken link leaves only this VM's own frames for the boundary merge to finish.
func (vm *VM) linkedSnapshot(own []runtime.StackFrame, ownTop int) ([]runtime.StackFrame, int, bool, runtime.FrameSource) {
	frames, top, topSource := append([]runtime.StackFrame(nil), own...), ownTop, vm.traceSource()
	var spans []decoratedSpan
	for cur, hops := vm, 0; ; hops++ {
		host := cur.traceHost
		if host == nil || host == cur || cur.traceHostLine == 0 || hops > maxTraceHops {
			// A root inside a nested run hides its outer frames, so only an unnested root completes the chain.
			if cur == vm || !cur.traceRoot || cur.traceFrameBaseline != 0 || top == 0 {
				return own, ownTop, false, vm.traceSource()
			}
			break
		}
		if cur.traceHostDecorated != "" {
			spans = append(spans, decoratedSpan{end: len(frames), name: cur.traceHostDecorated})
		}
		outer, outerTop := host.ownContractFrames()
		topSource = host.traceSource()
		if len(outer) == 0 {
			top = cur.traceHostLine
		} else {
			outer[0].CallLine = cur.traceHostLine
			// A frame entered without a call site (destructor, implicit dunder) leaves the chain for the boundary merge to finish.
			if slices.ContainsFunc(outer, func(f runtime.StackFrame) bool { return f.CallLine == 0 }) {
				return own, ownTop, false, vm.traceSource()
			}
			frames, top = append(frames, outer...), outerTop
		}
		cur = host
	}
	for _, span := range spans {
		restampDecoratedTrace(frames[:span.end], span.name)
	}
	return frames, top, true, topSource
}

const maxTraceHops = 256

func (vm *VM) ownContractFrames() (frames []runtime.StackFrame, topLevelLine int) {
	return vm.contractFramesBelow(len(vm.frames))
}

// contractFrameCount is len(contractFramesBelow(n)) without building the frames.
func (vm *VM) contractFrameCount(n int) int {
	count := 0
	for i := max(vm.traceFrameBaseline, 0); i < n; i++ {
		if vm.frames[i].functionName == inlineFrameName {
			continue
		}
		count++
		if vm.frames[i].tailRepeat > 0 {
			count++
		}
	}
	return count
}

// traceFrame locates a frame of this VM's code: a loaded module reports its name, the entry script its declared one.
func (vm *VM) traceFrame(name string) runtime.StackFrame {
	return runtime.StackFrame{Name: name, FrameSource: vm.traceSource()}
}

func (vm *VM) traceSource() runtime.FrameSource {
	file := runtime.TraceSourcePath(vm.chunk.traceFile)
	if vm.chunk.traceModule != "" {
		return runtime.FrameSource{Module: vm.chunk.traceModule, File: file}
	}
	return runtime.FrameSource{Module: vm.chunk.DeclaredModule, File: file, Entry: true}
}

func (vm *VM) contractFramesBelow(n int) (frames []runtime.StackFrame, topLevelLine int) {
	// A synchronous re-entry on a shared worker starts this run's frames at traceFrameBaseline; frames below it belong to the caller's run and must not leak into this run's trace.
	base := vm.traceFrameBaseline
	if base < 0 {
		base = 0
	}
	if n <= base {
		return nil, 0
	}
	frames = make([]runtime.StackFrame, 0, n-base)
	// An inline frame runs code the evaluator executes in its caller, so the caller inherits the inline frame's call line.
	inherited := -1
	for i := n - 1; i >= base; i-- {
		callLine := 0
		if i+1 < n {
			callLine = vm.frames[i+1].callLine
		}
		if inherited >= 0 {
			callLine, inherited = inherited, -1
		}
		if vm.frames[i].functionName == inlineFrameName {
			inherited = callLine
			continue
		}
		frame := vm.traceFrame(vm.frames[i].functionName)
		frame.CallLine = callLine
		frames = append(frames, frame)
		if r := vm.frames[i].tailRepeat; r > 0 {
			// Self-recursive TCE reused one frame; surface the elided repeats as a collapsed [xN] entry.
			frame.CallLine, frame.Repeat = vm.frames[i].tailCallLine, r
			frames = append(frames, frame)
		}
	}
	if inherited >= 0 {
		return frames, inherited
	}
	return frames, vm.frames[base].callLine
}

// vmRuntimeError is the error vm.runtimeError returns. It snapshots the
// call frames cheaply at throw time and renders through the canonical
// runtime.UncaughtError so the user-facing output matches the evaluator.
type vmRuntimeError struct {
	line         int
	message      string
	frames       []runtime.StackFrame
	topLevelLine int
	topSource    runtime.FrameSource
	linked       bool
}

func (e *vmRuntimeError) uncaught() *runtime.UncaughtError {
	return &runtime.UncaughtError{
		Class:          "RuntimeError",
		Message:        e.message,
		ErrorLine:      e.line,
		Frames:         runtime.CollapseFrames(e.frames),
		TopLevelLine:   e.topLevelLine,
		TopLevelSource: e.topSource,
	}
}

func (e *vmRuntimeError) Error() string { return e.uncaught().Render() }

func (e *vmRuntimeError) Thrown() runtime.Error { return e.toRuntimeError() }

// toRuntimeError converts a dispatch-loop fault into a catchable runtime.Error, preserving frames.
func (e *vmRuntimeError) toRuntimeError() runtime.Error {
	return runtime.Error{
		Class:          "RuntimeError",
		Message:        e.message,
		Parents:        []string{"RuntimeError", "Error"},
		TraceFrames:    e.frames,
		ErrorLine:      e.line,
		TopLevelLine:   e.topLevelLine,
		TopLevelSource: e.topSource,
		CallerLinked:   e.linked,
	}
}

func (vm *VM) runtimeError(instruction Instruction, format string, args ...any) error {
	frames, topLevel, linked, topSource := vm.snapshotTrace()
	if len(frames) == 0 && topLevel == 0 {
		// Top-level fault: show the failing instruction's line.
		topLevel, topSource = int(instruction.Line), vm.traceSource()
	}
	return &vmRuntimeError{
		line:         int(instruction.Line),
		message:      fmt.Sprintf(format, args...),
		frames:       frames,
		topLevelLine: topLevel,
		topSource:    topSource,
		linked:       linked,
	}
}

func (vm *VM) typedFault(instruction Instruction, class, message string) error {
	value := vm.withErrorStackTrace(runtime.Error{Class: class, Message: message}, int(instruction.Line))
	return vmThrownError{err: value}
}

// callPropagate keeps a callee's sys.exit terminating instead of reframing it as a runtime fault.
func (vm *VM) callPropagate(instruction Instruction, err error) error {
	var exitErr ExitError
	if errors.As(err, &exitErr) {
		return exitErr
	}
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		return vmThrownError{err: vm.withBridgedCallerFrames(err, thrown.err, int(instruction.Line))}
	}
	var bridged bridgedCallError
	var rt *vmRuntimeError
	if errors.As(err, &bridged) && errors.As(err, &rt) {
		return vmThrownError{err: vm.withBridgedCallerFrames(err, rt.toRuntimeError(), int(instruction.Line))}
	}
	var typed vmTypedError
	if errors.As(err, &typed) {
		return vmThrownError{err: vm.withErrorStackTrace(runtime.Error{Class: typed.class, Message: typed.message, Fields: typed.fields}, int(instruction.Line))}
	}
	var classified runtime.TypedError
	if errors.As(err, &classified) {
		return vmThrownError{err: vm.withErrorStackTrace(runtime.NewRecoverableError(err), int(instruction.Line))}
	}
	// Untagged host errors (network, file) get the evaluator's classification so catch (IOError) matches on both backends.
	if class := runtime.RecoverableErrorClass(err); class != "RuntimeError" {
		return vm.typedFault(instruction, class, err.Error())
	}
	return vm.runtimeError(instruction, "%s", err.Error())
}

// Prefers the thrown error's captured frames over the live snapshot so the trace shows the original throw site.
func (vm *VM) uncaughtThrowError(instruction Instruction, thrown runtime.Error) error {
	frames := thrown.TraceFrames
	errorLine := thrown.ErrorLine
	topLevel, topSource := thrown.TopLevelLine, thrown.TopLevelSource
	if len(frames) == 0 && !thrown.TraceSealed() {
		var topLine int
		var lineSource runtime.FrameSource
		frames, topLine, thrown.CallerLinked, lineSource = vm.snapshotTrace()
		if errorLine == 0 {
			errorLine = int(instruction.Line)
		}
		if topLevel == 0 {
			topLevel, topSource = topLine, lineSource
		}
		// Top-level throw with no frames: show the failing instruction's line.
		if topLevel == 0 && len(frames) == 0 {
			topLevel, topSource = int(instruction.Line), vm.traceSource()
		}
		// Stamp resolved location back so the unwrapped error and the wrapper agree.
		thrown.TraceFrames = frames
		thrown.ErrorLine = errorLine
		thrown.TopLevelLine, thrown.TopLevelSource = topLevel, topSource
	}
	u := &runtime.UncaughtError{
		Class:          thrown.Class,
		Message:        thrown.Message,
		ErrorLine:      errorLine,
		Frames:         frames[:len(frames):len(frames)],
		TopLevelLine:   topLevel,
		TopLevelSource: topSource,
	}
	return &wrappedError{uncaught: u, inner: vmThrownError{err: thrown}}
}

// bridgedCallError marks an error returned through the stateful-native bridge, whose callbacks run in their own VM call and capture only their own frames.
type bridgedCallError struct {
	inner error
}

func (e bridgedCallError) Error() string { return e.inner.Error() }
func (e bridgedCallError) Unwrap() error { return e.inner }

func bridgedError(err error) error {
	if err == nil {
		return nil
	}
	return bridgedCallError{inner: err}
}

func (vm *VM) withBridgedCallerFrames(err error, thrown runtime.Error, callLine int) runtime.Error {
	var bridged bridgedCallError
	if !errors.As(err, &bridged) || len(thrown.TraceFrames) == 0 || thrown.CallerLinked || thrown.TraceSealed() {
		return thrown
	}
	outer, topLevel, linked, topSource := vm.snapshotTrace()
	thrown.CallerLinked = linked
	if len(outer) > 0 {
		outer[0].CallLine = callLine
	} else {
		topLevel, topSource = callLine, vm.traceSource()
	}
	thrown.AppendOuterFrames(outer)
	thrown.TopLevelLine, thrown.TopLevelSource = topLevel, topSource
	return thrown
}

// wrappedError preserves Unwrap support so callers can recover the
// inner vmThrownError via errors.As while still seeing the formatted
// runtime-error stack trace via Error().
type wrappedError struct {
	prefix   string
	uncaught *runtime.UncaughtError
	render   sync.Once
	inner    error
}

// Error renders lazily: nested callback boundaries rewrap the same throw once per level.
func (e *wrappedError) Error() string {
	e.render.Do(func() {
		if e.uncaught != nil {
			e.uncaught.Frames = runtime.CollapseFrames(e.uncaught.Frames)
			e.prefix = e.uncaught.Render()
		}
	})
	return e.prefix
}
func (e *wrappedError) Unwrap() error { return e.inner }

// boundaryErrorLine stamps a Fast-path worker's zero-frame, zero-line error to the call site so the merged trace's innermost frame still shows a line.
func boundaryErrorLine(thrown runtime.Error, boundaryLine int) runtime.Error {
	if thrown.ErrorLine == 0 && len(thrown.TraceFrames) == 0 {
		thrown.ErrorLine = boundaryLine
	}
	return thrown
}

// propagateModuleError converts a Go error returned by a moduleLoader
// dispatch into the calling VM's exception state. If the error wraps a
// vmThrownError, the embedded runtime.Error is set as the calling VM's
// pendingThrow and control jumps to the nearest exception handler so
// `catch` clauses see the original typed throw rather than a stringified
// "uncaught X: Y" message. All other errors are returned verbatim.
func (vm *VM) propagateModuleError(instruction Instruction, ip int, err error) (int, error) {
	var thrown vmThrownError
	if errors.As(err, &thrown) {
		captured := vm.mergeBoundaryFrames(boundaryErrorLine(thrown.err, int(instruction.Line)), int(instruction.Line))
		vm.pendingThrow = &captured
		return vm.jumpToExceptionHandler(instruction, ip)
	}
	// A non-typed fault uncaught in the callee VM returns as *vmRuntimeError; carry it as a throw so a cross-module catch sees the clean message, not the rendered "uncaught ..." blob (parity with typed throws and the evaluator).
	var rt *vmRuntimeError
	if errors.As(err, &rt) {
		captured := vm.mergeBoundaryFrames(boundaryErrorLine(rt.toRuntimeError(), int(instruction.Line)), int(instruction.Line))
		vm.pendingThrow = &captured
		return vm.jumpToExceptionHandler(instruction, ip)
	}
	return 0, vm.callPropagate(instruction, err)
}

func (vm *VM) loadInterface(instruction Instruction) error {
	name, err := vm.constantString(instruction, "interface name must be string")
	if err != nil {
		return err
	}
	vm.push(vm.buildRuntimeInterface(name, map[string]bool{}))
	return nil
}

func (spec vmTypeSpec) elementTags(n int) []string {
	if len(spec.argTags) >= n {
		return spec.argTags[:n:n]
	}
	tags := make([]string, n)
	for i := range tags {
		tags[i] = elementSpecTag(spec.args[i])
	}
	return tags
}
