package bytecode

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/desugar"
	"geblang/internal/inheritance"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

type Compiler struct {
	strictNumerics bool
	// localFitsOnly makes overload selection prefer candidates that fit without relying on other modules or later declarations.
	localFitsOnly bool
	// supertypes holds the declared supertypes of each local class, interface and enum by lowercased name.
	supertypes      map[string]declaredSupertypes
	decoratorThunks map[ast.Expression]runtime.DecoratorThunk
	pendingThunks   []ast.Expression
	chunk           Chunk
	loops           []*loopContext
	globals         map[string]int64
	globalTypes     map[string]string
	globalDeclared  map[string]*ast.TypeRef
	globalDeclKinds map[string]globalDecl
	deletedGlobals  map[string]bool
	declaredDecls   map[string]bool // case-sensitive class/func/enum/interface names
	scopes          []map[string]binding
	// locals is the next slot index for the function currently being
	// compiled. It resets to zero on every function boundary so that
	// slot numbers are relative to the function's own frame rather than
	// accumulating across the whole chunk. The previous value is pushed
	// onto localsStack at function entry and restored at exit. At any
	// point in compilation it doubles as the high-water mark (slots are
	// never reclaimed on scope exit).
	locals          int64
	localsStack     []int64
	scopeBases      []int
	funcs           map[string][]int64
	functionCursors map[string]int
	classes         map[string]int64
	// exportedClasses holds lowercased names of classes exported from this chunk; such a class may be subclassed and its methods overridden by an unseen importing module, so the compiler must not devirtualize its method calls.
	exportedClasses  map[string]bool
	methodSites      map[int64]methodCallSite
	staticSites      map[int64]staticCallSite
	pendingClasses   map[int64]bool
	declaredParents  map[int64]int64
	interfaces       map[string]int64
	interfaceAST     map[string]*ast.InterfaceStatement
	enums            map[string]int64
	typeAliases      map[string]*ast.TypeRef
	injectedDefaults map[*ast.FunctionStatement]*ast.InterfaceStatement
	// defaultOwner is the interface whose default method body is being compiled.
	defaultOwner *ast.InterfaceStatement
	inFunc       int
	// initCode is set while compiling a top-level statement that runs during module initialization.
	initCode bool
	// initializedGlobals holds globals whose top-level declaration has already been compiled.
	initializedGlobals map[string]bool
	// laterGlobalWrites holds global slots written by code that can run after module initialization.
	laterGlobalWrites map[int64]bool
	// displayResultAt is the index of the null displayResultCall leaves as its value, or -1.
	displayResultAt   int
	displayResultCall *ast.CallExpression
	// Registry index of the function body being compiled (-1 at top level); gates TCE to self-calls.
	currentFuncIndex int64
	// literalDepth counts function literals open inside the current function body; their returns never tail-call it.
	literalDepth int
	funcDefers   bool
	deferredCall *ast.CallExpression
	// cursorCall is the query call whose receiver the for-in loop being compiled keeps in cursorOwner.
	cursorCall  *ast.CallExpression
	cursorOwner int64
	// loopOpenings are the calls in that loop's source that may open something for it.
	loopOpenings []ast.LoopOpening
	// loopSourceSlot is that loop's variable for what they opened, or -1.
	loopSourceSlot int64
	classStack     []int64
	finalizers     []finalizerContext
	expectedTypes  []string
	returnTypes    []string
	yieldTypes     []string
	reflectFuncs   map[string]runtime.DecoratorTarget
	reflectClasses map[string]runtime.DecoratorTarget
	reflectMethods map[string]map[string]runtime.DecoratorTarget
	reflectStatics map[string]map[string]runtime.DecoratorTarget
	// moduleAliases maps an `import X as Y` alias name to its canonical
	// dotted module path. Populated for every native (bytecode-callable)
	// import so module-recognition sites can translate `Y.fn(...)` calls
	// back to the canonical `X.fn` dispatch.
	moduleAliases map[string]string
	// sourceModuleAliases marks aliases imported via OpImportModule, whose
	// dir() lists the runtime source Exports rather than the native symbols.
	sourceModuleAliases map[string]bool
	// fromImports: from-import local/alias name -> fully-qualified class name.
	fromImports map[string]string
	// scopedFromImports maps a block or body from-import's slot to its qualified target.
	scopedFromImports map[int64]string
	// scopedImportTypes maps an unambiguous type name imported inside a body to its qualified target.
	scopedImportTypes map[string]string
	// aliasUndo restores module aliases a block-scoped import shadowed when its scope closes.
	aliasUndo []aliasUndo
	// nativeSymbols sources the compile-time dir(<moduleAlias>) member list.
	nativeSymbols   map[string]map[string]struct{}
	moduleNote      func(string) string
	typeAliasLookup typealias.Lookup
	classRelations  ClassRelations
	// AssertionsDisabled elides assert(...) call sites at compile time
	// (no code emitted; arguments are not evaluated). Set via the
	// --no-assert CLI flag on `geblang` and `geblang build`.
	AssertionsDisabled bool
	// embeds dedups embed(...) file records by path across repeated compilation of the same node.
	embeds map[string][32]byte

	globalChecked map[string]bool
	globalExact   map[string]string
	provenSites   []provenCallSite
	program       *ast.Program
	letStable     *letStability
	// signatureCompiled marks functions whose ParamTypes are final rather than the pre-pass spelling.
	signatureCompiled map[int64]bool

	// literalMarks maps a call argument whose integer-literal-ness depends on its branch to the bool local recording it.
	literalMarks map[ast.Expression]int64
	literalMark  int64
	branchMark   int64

	// pendingLocals are local declarations whose initializer holds a closure that refers to the name being declared.
	pendingLocals []pendingLocal
	// forwardFuncs maps a scope depth to the slots its nested functions reserve before their declarations.
	forwardFuncs map[int]map[string]int64
}

type pendingLocal struct {
	name       string
	slot       int64
	declared   *ast.TypeRef
	scopeDepth int
	funcDepth  int
}

type binding struct {
	kind string
	slot int64
	typ  string
	// declared is the annotated type, nil for an untyped binding.
	declared            *ast.TypeRef
	deleted             bool
	functionDeclaration bool
	// checked marks a typed binding whose initial value was proven or asserted to match typ.
	checked bool
	// exact names the local class of a never-rebound constructor-initialized binding.
	exact string
}

func (c *Compiler) checkLocalDeclaration(name string, function bool) error {
	if !c.inGlobalScope() {
		if existing, ok := c.scopes[len(c.scopes)-1][name]; ok && !existing.deleted {
			if !function || !existing.functionDeclaration {
				return fmt.Errorf("%q is already declared in this scope", name)
			}
		}
	}
	return nil
}

func (c *Compiler) emitLocalDeclaration(name, typ string, declared *ast.TypeRef, line, column int) int64 {
	previous, existed := c.scopes[len(c.scopes)-1][name]
	slot := c.defineTypedLocal(name, typ, declared)
	if existed && previous.deleted {
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: name})
		c.emitAt(OpDefineLocal, line, column, slot, previous.slot, nameIndex)
	} else {
		c.emitAt(OpDefineLocal, line, column, slot)
	}
	return slot
}

type loopContext struct {
	finalizerDepth int
	continueTarget int
	continueJumps  []int
	breakJumps     []int
	iterSlot       int64
	hasIterSlot    bool
}

type finalizerContext struct {
	scopes         []map[string]binding
	loops          []*loopContext
	body           *ast.BlockStatement
	popHandler     bool
	iterSlot       int64
	hasIterSlot    bool
	withSlot       int64
	hasWithCleanup bool
}

// AssertionsDisabled, when set true before Compile (typically by the
// --no-assert CLI flag), elides every assert(...) call at compile time:
// neither the condition nor the message is evaluated. Off by default.
var AssertionsDisabled bool

// CompileOptions carries optional compile-time inputs.
type CompileOptions struct {
	// NativeSymbols sources the compile-time dir(<moduleAlias>) member list;
	// nil falls back to the runtime OpDir path.
	NativeSymbols map[string]map[string]struct{}
	// TypeAliasLookup expands imported exported type aliases for static checks only.
	TypeAliasLookup typealias.Lookup
	// ModuleNote returns the suffix for a missing-member error on canonical.
	ModuleNote func(canonical string) string
	// ClassRelations reads the ancestry of types declared in other modules.
	ClassRelations ClassRelations
}

// ClassRelations reports whether a type is another or a subtype of it, each named by its module and its name there; known is false when a supertype cannot be found in source.
type ClassRelations func(targetModule, target, actualModule, actual string) (assignable, known bool)

func Compile(program *ast.Program, source []byte, compilerVersion string) (Chunk, error) {
	return CompileWithOptions(program, source, compilerVersion, CompileOptions{})
}

func CompileWithOptions(program *ast.Program, source []byte, compilerVersion string, opts CompileOptions) (Chunk, error) {
	ast.NormalizeBuiltinTypeCase(program)
	desugar.ModuleTypeNames(program, nil)
	desugar.TypeParamsHideNames(program, nil)
	bareTypes := desugar.ScopedImportTypes(program)
	if err := desugar.Dataclasses(program); err != nil {
		return Chunk{}, err
	}
	if err := desugar.Memoize(program); err != nil {
		return Chunk{}, err
	}
	if err := desugar.Arrows(program); err != nil {
		return Chunk{}, err
	}
	if cycles := inheritance.Find(program.Statements, true); len(cycles) > 0 {
		return Chunk{}, locatedError{line: cycles[0].Token.Line, column: cycles[0].Token.Column, err: cycles[0]}
	}
	if cycles := typealias.Cycles(program.Statements); len(cycles) > 0 {
		token := cycles[0].Alias.Name.Token
		return Chunk{}, locatedError{line: token.Line, column: token.Column, err: cycles[0]}
	}
	if err := checkDecoratorArguments(program); err != nil {
		return Chunk{}, err
	}
	c := &Compiler{
		program:         program,
		displayResultAt: -1,
		nativeSymbols:   opts.NativeSymbols,
		moduleNote:      opts.ModuleNote,
		typeAliasLookup: opts.TypeAliasLookup,
		classRelations:  opts.ClassRelations,
		chunk: Chunk{
			SourceHash:     SourceHash(source),
			Compiler:       compilerVersion,
			DeclaredModule: program.SourceModule(),
		},
		AssertionsDisabled:  AssertionsDisabled,
		currentFuncIndex:    -1,
		globals:             map[string]int64{},
		globalTypes:         map[string]string{},
		globalDeclared:      map[string]*ast.TypeRef{},
		globalChecked:       map[string]bool{},
		globalExact:         map[string]string{},
		signatureCompiled:   map[int64]bool{},
		globalDeclKinds:     map[string]globalDecl{},
		deletedGlobals:      map[string]bool{},
		declaredDecls:       map[string]bool{},
		scopes:              []map[string]binding{{}},
		funcs:               map[string][]int64{},
		functionCursors:     map[string]int{},
		classes:             map[string]int64{},
		exportedClasses:     map[string]bool{},
		interfaces:          map[string]int64{},
		interfaceAST:        map[string]*ast.InterfaceStatement{},
		enums:               map[string]int64{},
		typeAliases:         map[string]*ast.TypeRef{},
		injectedDefaults:    map[*ast.FunctionStatement]*ast.InterfaceStatement{},
		reflectFuncs:        map[string]runtime.DecoratorTarget{},
		decoratorThunks:     map[ast.Expression]runtime.DecoratorThunk{},
		reflectClasses:      map[string]runtime.DecoratorTarget{},
		reflectMethods:      map[string]map[string]runtime.DecoratorTarget{},
		reflectStatics:      map[string]map[string]runtime.DecoratorTarget{},
		moduleAliases:       map[string]string{},
		sourceModuleAliases: map[string]bool{},
		fromImports:         map[string]string{},
		scopedFromImports:   map[int64]string{},
		scopedImportTypes:   map[string]string{},
	}
	// A top-level `del name` removes the binding, so a later same-name
	// declaration is a legal re-bind (the evaluator allows it at runtime).
	// Exempt del'd names from the redeclaration check rather than model
	// control flow; erring toward accept never rejects valid code.
	for _, stmt := range program.Statements {
		if del, ok := stmt.(*ast.DelStatement); ok && del.Target != nil {
			c.deletedGlobals[del.Target.Value] = true
		}
	}
	inScope := native.AmbientTypesInScope(program)
	for name := range bareTypes {
		if target, ok := inScope(name); ok {
			c.recordTypeImport(name, target)
			c.scopedImportTypes[name] = target
		} else {
			// Keeps a body's import from claiming a name that stands for itself elsewhere.
			c.scopedImportTypes[name] = name
		}
	}
	for _, alias := range typealias.InOrder(program.Statements) {
		c.declareTypeAlias(alias)
	}
	for _, stmt := range program.Statements {
		exported := false
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
			exported = true
		}
		if exported {
			if class, ok := stmt.(*ast.ClassStatement); ok && class.Name != nil {
				c.exportedClasses[strings.ToLower(class.Name.Value)] = true
			}
		}
		if from, ok := stmt.(*ast.FromImportStatement); ok {
			canonical := strings.Join(from.Path, ".")
			for _, n := range from.Names {
				// A from-imported name is immutable: it cannot be locally
				// redeclared or overloaded. Re-importing the same symbol is idempotent.
				if local := n.Local(); local != "" && n.Name != nil {
					if msg := c.claimGlobalKind(local, "import", canonical+"."+n.Name.Value); msg != "" {
						return Chunk{}, fmt.Errorf("line %d:%d: %s", from.Token.Line, from.Token.Column, msg)
					}
					c.fromImports[local] = canonical + "." + n.Name.Value
				}
			}
		}
		if fn, ok := stmt.(*ast.FunctionStatement); ok {
			c.declaredDecls[fn.Name.Value] = true
			if msg := c.claimGlobalKind(fn.Name.Value, "func", ""); msg != "" {
				return Chunk{}, fmt.Errorf("line %d:%d: %s", fn.Token.Line, fn.Token.Column, msg)
			}
			index := c.declareFunction(fn.Name.Value)
			/* Forward-call resolution: populate the function's
			 * signature (param names/types, return type, defaults,
			 * variadic flag) up front so a body compiled before
			 * this declaration can still match the call site
			 * against a real signature instead of skipping the
			 * "uninitialised" candidate. The body itself is filled
			 * in by compileFunctionStatement on the second pass. */
			c.populateFunctionSignature(index, fn)
			key := strings.ToLower(fn.Name.Value)
			meta, err := reflectFunctionMetadataFromStatement(c, fn, "function", int64(len(c.funcs[key])-1))
			if err != nil {
				return Chunk{}, err
			}
			c.reflectFuncs[key] = appendReflectFunctionTarget(c.reflectFuncs[key], meta)
		}
		if class, ok := stmt.(*ast.ClassStatement); ok {
			c.declaredDecls[class.Name.Value] = true
			if msg := c.claimGlobalKind(class.Name.Value, "class", ""); msg != "" {
				return Chunk{}, fmt.Errorf("line %d:%d: %s", class.Token.Line, class.Token.Column, msg)
			}
			c.declareClass(class.Name.Value)
			classKey := strings.ToLower(class.Name.Value)
			classDec, err := c.decoratorsMetadata(class.Decorators, "class", 0)
			if err != nil {
				return Chunk{}, err
			}
			c.reflectClasses[classKey] = runtime.DecoratorTarget{Target: "class", Decorators: classDec, Class: reflectClassMetadataFromStatement(class)}
			for _, member := range class.Members {
				fn, ok := member.(*ast.FunctionStatement)
				if !ok {
					continue
				}
				methodKey := strings.ToLower(fn.Name.Value)
				if fn.Static {
					if c.reflectStatics[classKey] == nil {
						c.reflectStatics[classKey] = map[string]runtime.DecoratorTarget{}
					}
					target := c.reflectStatics[classKey][methodKey]
					meta, err := reflectFunctionMetadataFromStatement(c, fn, "staticMethod", int64(reflectFunctionTargetOverloadCount(target)))
					if err != nil {
						return Chunk{}, err
					}
					c.reflectStatics[classKey][methodKey] = appendReflectFunctionTarget(target, meta)
				} else {
					if c.reflectMethods[classKey] == nil {
						c.reflectMethods[classKey] = map[string]runtime.DecoratorTarget{}
					}
					target := c.reflectMethods[classKey][methodKey]
					meta, err := reflectFunctionMetadataFromStatement(c, fn, "method", int64(reflectFunctionTargetOverloadCount(target)))
					if err != nil {
						return Chunk{}, err
					}
					c.reflectMethods[classKey][methodKey] = appendReflectFunctionTarget(target, meta)
				}
			}
		}
		if iface, ok := stmt.(*ast.InterfaceStatement); ok {
			c.declaredDecls[iface.Name.Value] = true
			if msg := c.claimGlobalKind(iface.Name.Value, "interface", ""); msg != "" {
				return Chunk{}, fmt.Errorf("line %d:%d: %s", iface.Token.Line, iface.Token.Column, msg)
			}
			c.declareInterface(iface.Name.Value)
			c.interfaceAST[strings.ToLower(iface.Name.Value)] = iface
		}
		if enum, ok := stmt.(*ast.EnumStatement); ok {
			c.declaredDecls[enum.Name.Value] = true
			if msg := c.claimGlobalKind(enum.Name.Value, "enum", ""); msg != "" {
				return Chunk{}, fmt.Errorf("line %d:%d: %s", enum.Token.Line, enum.Token.Column, msg)
			}
			c.declareEnum(enum)
		}
		if decl, ok := stmt.(*ast.DeclarationStatement); ok && decl.Name != nil {
			if msg := c.claimGlobalKind(decl.Name.Value, "var", ""); msg != "" {
				return Chunk{}, fmt.Errorf("line %d:%d: %s", decl.Token.Line, decl.Token.Column, msg)
			}
			// Pre-allocate the global slot so a function body compiled before this declaration can resolve a forward reference to it, matching the evaluator.
			c.globalSlot(decl.Name.Value)
		}
		if ds, ok := stmt.(*ast.DestructuringStatement); ok && ds.Define {
			for _, name := range ds.Names {
				if msg := c.claimGlobalKind(name.Value, "var", ""); msg != "" {
					return Chunk{}, fmt.Errorf("line %d:%d: %s", name.Token.Line, name.Token.Column, msg)
				}
				c.globalSlot(name.Value)
			}
		}
		if imp, ok := stmt.(*ast.ImportStatement); ok {
			if alias := imp.ModuleName(); alias != "" {
				if msg := c.claimGlobalKind(alias, "import", strings.Join(imp.Path, ".")); msg != "" {
					return Chunk{}, fmt.Errorf("line %d:%d: %s", imp.Token.Line, imp.Token.Column, msg)
				}
			}
		}
	}
	c.resolveReflectClassAliases(program)
	c.recordClassShapes(program)
	c.recordSupertypes(program)
	// Imports load before the module body runs, so a load failure never follows top-level output.
	for _, stmt := range program.Statements {
		if !isTopLevelImport(stmt) {
			continue
		}
		if err := c.compileStatement(stmt); err != nil {
			return Chunk{}, c.withStatementLocation(stmt, err)
		}
	}
	for _, stmt := range program.Statements {
		if isTopLevelImport(stmt) {
			continue
		}
		c.initCode = runsDuringInit(stmt)
		err := c.compileStatement(stmt)
		c.initCode = false
		if err != nil {
			return Chunk{}, c.withStatementLocation(stmt, err)
		}
	}
	if err := c.compileDecoratorThunks(); err != nil {
		return Chunk{}, err
	}
	c.markSnapshotExports()
	c.emit(OpReturn)
	c.chunk.TopLevelLocalCount = c.locals
	c.chunk.GlobalCount = int64(len(c.globals))
	c.chunk.GlobalNames = make([]string, len(c.globals))
	for name, slot := range c.globals {
		if slot >= 0 && int(slot) < len(c.chunk.GlobalNames) {
			c.chunk.GlobalNames[slot] = name
		}
	}
	for key, indices := range c.funcs {
		if len(indices) == 0 || strings.Contains(key, ".") || !isSourceIdentifier(key) || int(indices[0]) >= len(c.chunk.Functions) {
			continue
		}
		if c.chunk.FunctionNames == nil {
			c.chunk.FunctionNames = map[string][]int64{}
		}
		c.chunk.FunctionNames[c.chunk.Functions[indices[0]].Name] = append([]int64(nil), indices...)
	}
	embedPaths := make([]string, 0, len(c.embeds))
	for p := range c.embeds {
		embedPaths = append(embedPaths, p)
	}
	sort.Strings(embedPaths)
	for _, p := range embedPaths {
		c.chunk.Embeds = append(c.chunk.Embeds, EmbedRecord{Path: p, Hash: c.embeds[p]})
	}
	for i := range c.chunk.Instructions {
		instruction := &c.chunk.Instructions[i]
		if instruction.Op == OpCast && instruction.Operands[1] != 0 {
			target := c.chunk.Constants[instruction.Operands[0]].(runtime.String).Value
			if _, imported := c.chunk.FromImports[target]; imported {
				instruction.Operands[1] = 0
			}
		}
	}
	c.resolveCallSites()
	c.clearUnprovenCallMasks(program)
	c.chunk.consolidateOperands()
	c.chunk.sharedMeta = newChunkSharedMeta()
	return c.chunk, nil
}

// writesGlobalSlot reports an opcode whose first operand is a global slot it assigns.
func writesGlobalSlot(op Op) bool {
	switch op {
	case OpSetGlobal, OpDefineGlobal, OpIncGlobalInt, OpDecGlobalInt, OpAppendGlobalList,
		OpAppendGlobalStringConst, OpAppendGlobalStringConstStmt,
		OpAddGlobalIntGlobal, OpSubGlobalIntGlobal, OpAddGlobalIntLocal, OpSubGlobalIntLocal,
		OpAddGlobalIntConst, OpSubGlobalIntConst:
		return true
	}
	return false
}

// runsDuringInit reports a top-level statement whose own code (not nested function bodies) runs only while the module initializes.
func runsDuringInit(stmt ast.Statement) bool {
	if export, ok := stmt.(*ast.ExportStatement); ok {
		stmt = export.Statement
	}
	switch stmt.(type) {
	case *ast.DeclarationStatement, *ast.DestructuringStatement, *ast.ExpressionStatement,
		*ast.BlockStatement, *ast.InitStatement, *ast.IfStatement, *ast.WhileStatement,
		*ast.ForStatement, *ast.TryStatement, *ast.MatchStatement, *ast.SimpleStatement:
		return true
	}
	return false
}

// markSnapshotExports lets importers read an exported variable that nothing reassigns after initialization from its export value, like a const.
func (c *Compiler) markSnapshotExports() {
	for i := range c.chunk.Exports {
		export := &c.chunk.Exports[i]
		if export.Variable && export.Slot >= 0 && !c.laterGlobalWrites[export.Slot] {
			export.Variable = false
		}
	}
}

func isTopLevelImport(stmt ast.Statement) bool {
	if export, ok := stmt.(*ast.ExportStatement); ok {
		stmt = export.Statement
	}
	switch stmt.(type) {
	case *ast.ImportStatement, *ast.FromImportStatement:
		return true
	}
	return false
}

// parityError marks a compiler failure that is a VM capability gap rather
// than a genuine static error in the user's code. IsParityError detects it.
type parityError struct{ err error }

func (e parityError) Error() string { return e.err.Error() }
func (e parityError) Unwrap() error { return e.err }

func parityErrorf(format string, args ...any) error {
	return parityError{err: fmt.Errorf(format, args...)}
}

// NewParityError wraps err as a VM capability gap so that IsParityError
// returns true. Intended for tests that need to synthesize a parity error.
func NewParityError(err error) error { return parityError{err: err} }

type locatedError struct {
	line   int
	column int
	err    error
}

func (e locatedError) Error() string {
	return fmt.Sprintf("line %d:%d: %v", e.line, e.column, e.err)
}

func (e locatedError) Position() (int, int) { return e.line, e.column }

type fileError struct {
	msg string
	err error
}

func (e fileError) Error() string { return e.msg }
func (e fileError) Unwrap() error { return e.err }

// InFile prefixes a compile error of the module at path with its file, giving path:line:col: message.
func InFile(path string, err error) error {
	if err == nil {
		return nil
	}
	msg := err.Error()
	if rest, ok := strings.CutPrefix(msg, "line "); ok {
		return fileError{msg: path + ":" + rest, err: err}
	}
	return fileError{msg: path + ": " + msg, err: err}
}

func (e locatedError) Unwrap() error {
	return e.err
}

func (c *Compiler) withStatementLocation(stmt ast.Statement, err error) error {
	if err == nil {
		return nil
	}
	var located locatedError
	if errors.As(err, &located) {
		return err
	}
	line, column := statementLocation(stmt)
	if line <= 0 {
		return err
	}
	return locatedError{line: line, column: column, err: err}
}

func statementLocation(stmt ast.Statement) (int, int) {
	switch stmt := stmt.(type) {
	case *ast.BlockStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ModuleStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ImportStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ExportStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.InitStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.DeclarationStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ExpressionStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ReturnStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.YieldStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.SimpleStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.IfStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.WhileStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ForStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.FunctionStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.ClassStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.InterfaceStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.EnumStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.TryStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.WithStatement:
		return stmt.Token.Line, stmt.Token.Column
	case *ast.MatchStatement:
		return stmt.Token.Line, stmt.Token.Column
	default:
		return 0, 0
	}
}

func functionTypeParameterSet(function FunctionInfo) map[string]bool {
	params := map[string]bool{}
	for _, name := range function.TypeParameters {
		params[strings.ToLower(name)] = true
	}
	return params
}

// functionMatchTypeParams adds enclosing scopes' type parameters to the own set for value matching.
func functionMatchTypeParams(function FunctionInfo) map[string]bool {
	if len(function.OuterTypeParameters) == 0 {
		return function.typeParamSet
	}
	params := make(map[string]bool, len(function.typeParamSet)+len(function.OuterTypeParameters))
	for name := range function.typeParamSet {
		params[name] = true
	}
	for _, name := range function.OuterTypeParameters {
		params[strings.ToLower(name)] = true
	}
	return params
}

func functionTypeParameterSetOrNil(function FunctionInfo) map[string]bool {
	if len(function.TypeParameters) == 0 {
		return nil
	}
	return functionTypeParameterSet(function)
}

func (c *Compiler) lookupStaticMethod(classInfo ClassInfo, name string) ([]int64, bool) {
	if indices, ok := classInfo.StaticMethods[strings.ToLower(name)]; ok {
		return c.mergedClassOverloads(classInfo, strings.ToLower(name), indices, true), true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(c.chunk.Classes) {
		return c.lookupStaticMethod(c.chunk.Classes[classInfo.ParentIndex], name)
	}
	return nil, false
}

func (c *Compiler) lookupMethod(classInfo ClassInfo, name string) ([]int64, bool) {
	if indices, ok := classInfo.Methods[strings.ToLower(name)]; ok {
		return c.mergedClassOverloads(classInfo, strings.ToLower(name), indices, false), true
	}
	if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(c.chunk.Classes) {
		return c.lookupMethod(c.chunk.Classes[classInfo.ParentIndex], name)
	}
	return nil, false
}

// crossModuleBoundary reports whether classInfo's same-chunk ancestor chain
// terminates in a cross-module parent, returning that qualified name.
func (c *Compiler) crossModuleBoundary(classInfo ClassInfo) (string, bool) {
	top := classInfo
	for top.ParentIndex >= 0 && int(top.ParentIndex) < len(c.chunk.Classes) {
		top = c.chunk.Classes[top.ParentIndex]
	}
	if strings.Contains(top.ParentName, ".") {
		return top.ParentName, true
	}
	return "", false
}

// importedInterfaceOf names an interface of another module that classInfo's local chain implements; its defaults are known only at run time.
func (c *Compiler) importedInterfaceOf(classInfo ClassInfo) string {
	for {
		for _, name := range classInfo.Implements {
			if imported := c.importedInterfaceAbove(name, map[string]bool{}); imported != "" {
				return imported
			}
		}
		if classInfo.ParentIndex < 0 || int(classInfo.ParentIndex) >= len(c.chunk.Classes) {
			return ""
		}
		classInfo = c.chunk.Classes[classInfo.ParentIndex]
	}
}

func (c *Compiler) importedInterfaceAbove(name string, visiting map[string]bool) string {
	if strings.Contains(name, ".") {
		return name
	}
	index, ok := c.interfaces[strings.ToLower(name)]
	if !ok || visiting[name] || index < 0 || int(index) >= len(c.chunk.Interfaces) {
		return ""
	}
	visiting[name] = true
	for _, parent := range c.chunk.Interfaces[index].Parents {
		if imported := c.importedInterfaceAbove(parent, visiting); imported != "" {
			return imported
		}
	}
	return ""
}

func (c *Compiler) emitConstant(value runtime.Value, line int, column int) {
	c.emitAt(OpConstant, line, column, c.addConstant(value))
}

func (c *Compiler) addConstant(value runtime.Value) int64 {
	// Reading a stored chunk gives the same form.
	if n, ok := value.(runtime.Int); ok && n.Value.IsInt64() {
		value = runtime.SmallInt{Value: n.Value.Int64()}
	}
	c.chunk.Constants = append(c.chunk.Constants, value)
	return int64(len(c.chunk.Constants) - 1)
}

// dictHasDistinctStringLiteralKeys gates the append-only const-key build; a repeated key needs the general last-wins path.
func dictHasDistinctStringLiteralKeys(entries []ast.DictEntry) bool {
	if len(entries) == 0 {
		return false
	}
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		key, ok := entry.Key.(*ast.StringLiteral)
		if !ok {
			return false
		}
		if _, dup := seen[key.Value]; dup {
			return false
		}
		seen[key.Value] = struct{}{}
	}
	return true
}

func (c *Compiler) emit(op Op, operands ...int64) {
	c.emitAt(op, 0, 0, operands...)
}

func (c *Compiler) emitAt(op Op, line int, column int, operands ...int64) {
	if len(operands) > 0 && (writesGlobalSlot(op) || op == OpDel && operands[1] == 1) && (!c.initCode || c.inFunc > 0) {
		if c.laterGlobalWrites == nil {
			c.laterGlobalWrites = map[int64]bool{}
		}
		c.laterGlobalWrites[operands[0]] = true
	}
	c.chunk.Instructions = append(c.chunk.Instructions, Instruction{Op: op, Operands: operands, Line: int32(line), Column: clampColumn(column)})
}

func (c *Compiler) recordCallee(line, column int, callee ast.Expression) {
	if c.chunk.CalleeNames == nil {
		c.chunk.CalleeNames = map[int64]string{}
	}
	c.chunk.CalleeNames[CallSiteKey(int32(line), clampColumn(column))] = callee.String()
}

// invokeNameConstant adds the "__invoke" name for a value call and records its callee text for not-callable errors.
func (c *Compiler) invokeNameConstant(call *ast.CallExpression) int64 {
	if call != c.deferredCall {
		c.recordCallee(call.Token.Line, call.Token.Column, call.Callee)
	}
	index := int64(len(c.chunk.Constants))
	c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: "__invoke"})
	return index
}

func (c *Compiler) emitJump(op Op, line int, column int) int {
	c.emitAt(op, line, column, -1)
	return len(c.chunk.Instructions) - 1
}

func (c *Compiler) patchJump(index int) {
	c.chunk.Instructions[index].Operands[0] = int64(len(c.chunk.Instructions))
}

func (c *Compiler) pushScope() {
	c.scopes = append(c.scopes, map[string]binding{})
}

func (c *Compiler) popScope() {
	depth := len(c.scopes)
	for len(c.aliasUndo) > 0 && c.aliasUndo[len(c.aliasUndo)-1].depth == depth {
		u := c.aliasUndo[len(c.aliasUndo)-1]
		c.aliasUndo = c.aliasUndo[:len(c.aliasUndo)-1]
		if u.had {
			c.moduleAliases[u.name] = u.canonical
		} else {
			delete(c.moduleAliases, u.name)
		}
		if u.source {
			c.sourceModuleAliases[u.name] = true
		} else {
			delete(c.sourceModuleAliases, u.name)
		}
	}
	c.scopes = c.scopes[:len(c.scopes)-1]
}

type aliasUndo struct {
	depth     int
	name      string
	canonical string
	had       bool
	source    bool
}

// setModuleAlias records an import alias; inside a block or body it lasts until that scope closes, as the evaluator's import binding does.
func (c *Compiler) setModuleAlias(name, canonical string, source bool) {
	if !c.inGlobalScope() {
		prev, had := c.moduleAliases[name]
		c.aliasUndo = append(c.aliasUndo, aliasUndo{depth: len(c.scopes), name: name, canonical: prev, had: had, source: c.sourceModuleAliases[name]})
	}
	c.moduleAliases[name] = canonical
	c.recordChunkAlias(name, canonical)
	if source {
		c.sourceModuleAliases[name] = true
	} else if !c.inGlobalScope() {
		delete(c.sourceModuleAliases, name)
	}
}

func (c *Compiler) recordChunkAlias(name, canonical string) {
	aliases := &c.chunk.ModuleAliases
	if c.program.HiddenAliases[name] {
		aliases = &c.chunk.HiddenAliases
	}
	if *aliases == nil {
		*aliases = map[string]string{}
	}
	_, inBody := c.chunk.BodyAliases[name]
	if c.inGlobalScope() {
		if inBody {
			c.chunk.BodyAliases[name] = canonical
		}
	} else if !inBody {
		if c.chunk.BodyAliases == nil {
			c.chunk.BodyAliases = map[string]string{}
		}
		c.chunk.BodyAliases[name] = (*aliases)[name]
	}
	(*aliases)[name] = canonical
}

// bodyNativeAliases lists the native modules imported by the enclosing bodies, which have no slot of their own.
func (c *Compiler) bodyNativeAliases() []string {
	var names []string
	for _, u := range c.aliasUndo {
		if _, bound := c.resolveName(u.name); !bound && !c.sourceModuleAliases[u.name] && !slices.Contains(names, u.name) {
			names = append(names, u.name)
		}
	}
	return names
}

// importSlot gives a body or block import its own slot, bound in the current scope, so it cannot clobber a top-level name.
func (c *Compiler) importSlot(name string, line, column int) int64 {
	if c.inGlobalScope() {
		return c.globalSlot(name)
	}
	slot := c.globalSlot(fmt.Sprintf("%s@import:%d:%d", name, line, column))
	c.scopes[len(c.scopes)-1][name] = binding{kind: "global", slot: slot}
	return slot
}

func (c *Compiler) inGlobalScope() bool {
	return len(c.scopes) == 1
}

func (c *Compiler) defineLocal(name string) int64 {
	return c.defineLocalWithType(name, "")
}

func (c *Compiler) defineLocalWithType(name string, typ string) int64 {
	slot := c.allocateLocal()
	c.scopes[len(c.scopes)-1][name] = binding{kind: "local", slot: slot, typ: typ}
	return slot
}

func (c *Compiler) defineTypedLocal(name string, typ string, declared *ast.TypeRef) int64 {
	slot := c.defineLocalWithType(name, typ)
	if declared != nil {
		b := c.scopes[len(c.scopes)-1][name]
		b.declared = declared
		c.scopes[len(c.scopes)-1][name] = b
	}
	return slot
}

func (c *Compiler) clearLocalType(name string) {
	b := c.scopes[len(c.scopes)-1][name]
	b.typ = ""
	c.scopes[len(c.scopes)-1][name] = b
}

func (c *Compiler) markLocalExact(name, class string) {
	b := c.scopes[len(c.scopes)-1][name]
	b.exact = class
	c.scopes[len(c.scopes)-1][name] = b
}

func (c *Compiler) markLocalChecked(name string) {
	b := c.scopes[len(c.scopes)-1][name]
	b.checked = true
	c.scopes[len(c.scopes)-1][name] = b
}

func (c *Compiler) allocateLocal() int64 {
	slot := c.locals
	c.locals++
	return slot
}

// pushFunctionLocals saves the current locals counter and resets it to
// zero so the function being entered gets its own relative slot range.
func (c *Compiler) pushFunctionLocals() {
	c.localsStack = append(c.localsStack, c.locals)
	c.locals = 0
	c.scopeBases = append(c.scopeBases, len(c.scopes)-1)
}

// popFunctionLocals returns the LocalCount of the just-compiled function
// (the high-water mark) and restores the enclosing scope's counter.
func (c *Compiler) popFunctionLocals() int64 {
	count := c.locals
	last := len(c.localsStack) - 1
	c.locals = c.localsStack[last]
	c.localsStack = c.localsStack[:last]
	c.scopeBases = c.scopeBases[:len(c.scopeBases)-1]
	return count
}

// visibleLocals lists the current function's named locals, innermost binding first per name, for a computed reflect lookup.
func (c *Compiler) visibleLocals() []string {
	base := 1
	if len(c.scopeBases) > 0 {
		base = c.scopeBases[len(c.scopeBases)-1]
	}
	seen := map[string]bool{}
	var names []string
	for i := len(c.scopes) - 1; i >= base; i-- {
		scopeNames := make([]string, 0, len(c.scopes[i]))
		for name := range c.scopes[i] {
			scopeNames = append(scopeNames, name)
		}
		sort.Strings(scopeNames)
		for _, name := range scopeNames {
			b := c.scopes[i][name]
			if seen[name] || !isSourceIdentifier(name) {
				continue
			}
			seen[name] = true
			if b.kind == "local" && !b.deleted {
				names = append(names, name)
			}
		}
	}
	return names
}

func isSourceIdentifier(name string) bool {
	if name == "" {
		return false
	}
	first := name[0]
	return first == '_' || (first >= 'a' && first <= 'z') || (first >= 'A' && first <= 'Z')
}

func (c *Compiler) declareFunction(name string) int64 {
	key := strings.ToLower(name)
	index := int64(len(c.chunk.Functions))
	c.funcs[key] = append(c.funcs[key], index)
	c.chunk.Functions = append(c.chunk.Functions, FunctionInfo{Name: name})
	return index
}

// populateFunctionSignature fills in the parameter / return type
// metadata for a function declared but not yet compiled. Callers
// that depend on signature-based overload resolution (notably the
// forward-call lookup in selectFunctionIndicesCall) read this
// metadata; the function body is compiled later by
// compileFunctionStatement which overwrites everything except the
// reserved index.
// signatureDefaultConstant records a declared default during the signature pre-pass, so calls compiled before the function body still see the parameter as optional.
func (c *Compiler) signatureDefaultConstant(def ast.Expression, typ *ast.TypeRef) int64 {
	if def == nil {
		return -1
	}
	index, _ := c.parameterDefaultConstant(def, typ)
	return index
}

func (c *Compiler) populateFunctionSignature(index int64, fn *ast.FunctionStatement) {
	info := &c.chunk.Functions[index]
	info.ParamNames = make([]string, 0, len(fn.Parameters))
	info.ParamTypes = make([]string, 0, len(fn.Parameters))
	info.DefaultConstants = make([]int64, 0, len(fn.Parameters))
	for _, param := range fn.Parameters {
		info.ParamNames = append(info.ParamNames, param.Name.Value)
		if param.Type != nil {
			info.ParamTypes = append(info.ParamTypes, c.bytecodeTypeNameForParam(param.Type, nil))
		} else {
			info.ParamTypes = append(info.ParamTypes, "")
		}
		info.DefaultConstants = append(info.DefaultConstants, c.signatureDefaultConstant(param.Default, param.Type))
		if param.Variadic {
			info.Variadic = true
		}
	}
	info.ReturnType = c.bytecodeReturnType(fn.ReturnType)
	info.ReturnCheckType = c.bytecodeReturnCheckType(fn.ReturnType)
	info.TypeParameters = typeParameterNames(fn.Generics)
	info.Async = fn.Async && !ast.BlockContainsYield(fn.Body)
}

func (c *Compiler) nextFunctionIndex(name string) int64 {
	key := strings.ToLower(name)
	indices := c.funcs[key]
	cursor := c.functionCursors[key]
	if cursor >= len(indices) {
		index := c.declareFunction(name)
		c.functionCursors[key] = cursor + 1
		return index
	}
	c.functionCursors[key] = cursor + 1
	return indices[cursor]
}

func (c *Compiler) lastFunctionIndex(name string) (int64, error) {
	indices := c.funcs[strings.ToLower(name)]
	if len(indices) == 0 {
		return 0, fmt.Errorf("unknown bytecode function %s", name)
	}
	return indices[len(indices)-1], nil
}

// resolveTypeRef expands type aliases in ref. The result may be ref itself, so callers never change it.
func (c *Compiler) resolveTypeRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	if ref.Operator != "" {
		left, right := c.resolveTypeRef(ref.Left), c.resolveTypeRef(ref.Right)
		if left == ref.Left && right == ref.Right {
			return ref
		}
		out := *ref
		out.Left, out.Right = left, right
		return &out
	}
	if ref.Signature {
		return ref.WithSignatureMapped(c.resolveTypeRef)
	}
	if len(c.typeAliases) == 0 {
		return ref
	}
	args, changed := ref.Arguments, false
	for i, arg := range ref.Arguments {
		if resolved := c.resolveTypeRef(arg); resolved != arg {
			if !changed {
				args, changed = slices.Clone(args), true
			}
			args[i] = resolved
		}
	}
	if alias, ok := c.typeAliases[strings.ToLower(ref.Name)]; ok {
		resolved := cloneTypeRef(alias)
		if len(resolved.Arguments) == 0 && resolved.Operator == "" {
			resolved.Arguments = args
		}
		return typealias.ApplyReferenceModifiers(resolved, ref)
	}
	if !changed {
		return ref
	}
	out := *ref
	out.Arguments = args
	return &out
}

func cloneTypeRef(ref *ast.TypeRef) *ast.TypeRef {
	if ref == nil {
		return nil
	}
	out := *ref
	if len(ref.Arguments) > 0 {
		out.Arguments = make([]*ast.TypeRef, len(ref.Arguments))
		for i, arg := range ref.Arguments {
			out.Arguments[i] = cloneTypeRef(arg)
		}
	}
	out.Left = cloneTypeRef(ref.Left)
	out.Right = cloneTypeRef(ref.Right)
	return out.WithSignatureMapped(cloneTypeRef)
}

func typeParameterNames(params []*ast.TypeParam) []string {
	names := make([]string, 0, len(params))
	for _, param := range params {
		if param != nil && param.Name != nil {
			names = append(names, param.Name.Value)
		}
	}
	return names
}

// typeParamConstraintExprs keeps constraints as written for messages and records what the aliases among them mean.
func (c *Compiler) typeParamConstraintExprs(params []*ast.TypeParam) []string {
	exprs := make([]string, 0, len(params))
	for _, param := range params {
		if param == nil || param.Constraint == nil {
			exprs = append(exprs, "")
		} else {
			exprs = append(exprs, typeRefConstraintString(param.Constraint))
			ast.Inspect(param.Constraint, func(node any) {
				leaf, ok := node.(*ast.TypeRef)
				if !ok || leaf.Operator != "" {
					return
				}
				written := cmp.Or(leaf.Written, leaf.Name)
				if target := c.bytecodeTypeNameForParam(&ast.TypeRef{Name: leaf.Name}, nil); target != written {
					if c.chunk.ConstraintAliases == nil {
						c.chunk.ConstraintAliases = map[string]string{}
					}
					c.chunk.ConstraintAliases[written] = target
				}
			})
		}
	}
	return exprs
}

func typeRefConstraintString(ref *ast.TypeRef) string {
	if ref == nil {
		return ""
	}
	if ref.Operator != "" {
		return "(" + typeRefConstraintString(ref.Left) + ref.Operator + typeRefConstraintString(ref.Right) + ")"
	}
	return cmp.Or(ref.Written, ref.Name)
}

// signatureTypeName renders a signature type for runtime checks, with aliases inside it expanded.
func (c *Compiler) signatureTypeName(typ *ast.TypeRef) string {
	params := make([]string, len(typ.Params))
	for i, param := range typ.Params {
		params[i] = c.bytecodeTypeNameForParam(param, nil)
	}
	out := "func(" + strings.Join(params, ", ") + ")"
	if typ.Return != nil {
		out += ": " + c.bytecodeTypeNameForParam(typ.Return, nil)
	}
	if typ.Nullable {
		return "?" + out
	}
	return out
}

func (c *Compiler) bytecodeTypeName(typ *ast.TypeRef) string {
	if typ == nil || typ.Name == "any" {
		return "any"
	}
	if typ.Operator == "|" || typ.Operator == "&" {
		// Preserve union / intersection shape so the VM type-spec
		// parser can split on the top-level operator. Other binary
		// operators (legacy / unknown) keep the historical
		// "any" fallback.
		return joinTypeOperands(c.resolveTypeRef(typ), c.bytecodeTypeName)
	}
	if typ.Operator != "" {
		return "any"
	}
	typ = c.resolveTypeRef(typ)
	if typ.Signature && !typ.ListAlias {
		return c.signatureTypeName(typ)
	}
	name := typ.Name
	if isCallableTypeName(name) {
		name = "func"
	}
	if typ.ListAlias {
		name = "list"
	}
	if typ.Nullable {
		return "?" + name
	}
	return name
}

// bytecodeTypeNameForParam is like bytecodeTypeName but preserves generic type arguments.
// Concrete collection types (e.g. list<int>, int[]) retain their element type for runtime enforcement.
// Generic type parameters (e.g. list<T>) are also preserved for type-binding inference.
func (c *Compiler) bytecodeTypeNameForParam(typ *ast.TypeRef, typeParams []string) string {
	typ = c.resolveTypeRef(typ)
	if typ != nil && (typ.Operator == "|" || typ.Operator == "&") {
		return joinTypeOperands(typ, func(operand *ast.TypeRef) string { return c.bytecodeTypeNameForParam(operand, typeParams) })
	}
	base := c.bytecodeTypeName(typ)
	if typ == nil {
		return base
	}
	if typ.Operator == "" {
		typ = c.resolveTypeRef(typ)
	}
	if typ.ListAlias {
		return c.bytecodeTypeNameForParam(typ.ListForm(), typeParams)
	}
	if len(typ.Arguments) == 0 {
		return base
	}
	parts := make([]string, 0, len(typ.Arguments))
	for _, arg := range typ.Arguments {
		parts = append(parts, c.bytecodeTypeNameForParam(arg, typeParams))
	}
	return base + "<" + strings.Join(parts, ",") + ">"
}

func joinTypeOperands(typ *ast.TypeRef, name func(*ast.TypeRef) string) string {
	operands := typ.FlattenOperands()
	parts := make([]string, len(operands))
	for i, operand := range operands {
		parts[i] = name(operand)
		if operand.GroupedIn(typ.Operator, i == len(operands)-1) {
			parts[i] = "(" + parts[i] + ")"
		}
	}
	return strings.Join(parts, " "+typ.Operator+" ")
}

func normalizeCallableTypeName(name string) string {
	nullable := strings.HasPrefix(name, "?")
	trimmed := strings.TrimPrefix(name, "?")
	if isCallableTypeName(trimmed) {
		if nullable {
			return "?func"
		}
		return "func"
	}
	return name
}

func isCallableTypeName(name string) bool {
	return name == "func" || name == "callable" || name == "function"
}

// staticIterableSource reports whether a value of the named type can satisfy iterable<T>; classes defer to the runtime __iter check.
func staticIterableSource(name string) bool {
	switch strings.ToLower(strings.TrimPrefix(name, "?")) {
	case "generator", "iterable", "list", "set", "dict", "range", "string":
		return true
	case "int", "float", "decimal", "bool", "bytes", "null", "func", "callable", "function", "void":
		return false
	}
	return true
}

func isGeneratorTypeName(name string) bool {
	return name == "generator" || name == "iterable"
}

func (c *Compiler) bytecodeReturnType(typ *ast.TypeRef) string {
	if typ == nil {
		return "void"
	}
	return c.bytecodeTypeName(typ)
}

func (c *Compiler) currentExpectedType() string {
	if len(c.expectedTypes) == 0 {
		return ""
	}
	return c.expectedTypes[len(c.expectedTypes)-1]
}

func (c *Compiler) reflectReturnTypeName(typ *ast.TypeRef) string {
	if typ == nil {
		return "void"
	}
	return c.expandRecordedTypeAlias(c.bytecodeReturnCheckType(typ))
}

func (info FunctionInfo) reflectedReturnType() string {
	if info.ReturnCheckType != "" {
		return info.ReturnCheckType
	}
	return info.ReturnType
}

// Source form with aliases resolved, matching the evaluator's messages.
func (c *Compiler) bytecodeReturnCheckType(typ *ast.TypeRef) string {
	return c.resolveTypeRef(typ).String()
}

func (c *Compiler) yieldTypeFor(typ *ast.TypeRef) string {
	if elem := ast.GeneratorElementType(typ); elem != nil {
		return c.expectedTypeName(elem)
	}
	return ""
}

// expectedTypeName is what a value written to a place declared typ should be, with its type arguments; "" expects nothing.
func (c *Compiler) expectedTypeName(typ *ast.TypeRef) string {
	if name := c.bytecodeTypeNameForParam(typ, nil); name != "any" {
		return name
	}
	return ""
}

func (c *Compiler) currentYieldType() string {
	if len(c.yieldTypes) == 0 {
		return ""
	}
	return c.yieldTypes[len(c.yieldTypes)-1]
}

func (c *Compiler) currentReturnType() string {
	if len(c.returnTypes) == 0 {
		return ""
	}
	return c.returnTypes[len(c.returnTypes)-1]
}

// resolveQualifiedClassName takes a dotted reference like `pluginmod.Plugin`
// and replaces the alias prefix with its canonical module path so the
// runtime can locate the class through the module loader.
func (c *Compiler) resolveQualifiedClassName(name string) string {
	dot := strings.LastIndex(name, ".")
	if dot < 0 {
		return name
	}
	prefix := name[:dot]
	className := name[dot+1:]
	if canonical, ok := c.moduleAliases[prefix]; ok && !c.program.HiddenAliases[prefix] {
		return canonical + "." + className
	}
	return name
}

// canonicalModule returns the canonical native-module path that `name`
// resolves to. For an alias registered at `import` time (e.g.
// `import path as natpath`), returns the canonical path ("path"). For
// an unaliased identifier or a name that isn't a known module alias,
// returns `name` unchanged - safe for the caller to feed straight into
// `isBytecodeCallableModule` / `isStatefulBytecodeBuiltin`.
func (c *Compiler) canonicalModule(name string) string {
	if canonical, ok := c.moduleAliases[name]; ok {
		return canonical
	}
	return name
}

func (c *Compiler) resolveName(name string) (binding, bool) {
	for i := len(c.scopes) - 1; i >= 1; i-- {
		if resolved, ok := c.scopes[i][name]; ok {
			return resolved, true
		}
	}
	if slot, ok := c.globals[name]; ok {
		return binding{kind: "global", slot: slot, typ: c.globalTypes[name], declared: c.globalDeclared[name], checked: c.globalChecked[name], exact: c.globalExact[name]}, true
	}
	return binding{}, false
}

// resolveCaptureName resolves a closure's free name, seeing a local whose initializer is still being compiled.
func (c *Compiler) resolveCaptureName(name string) (binding, bool) {
	for i := len(c.pendingLocals) - 1; i >= 0; i-- {
		pending := c.pendingLocals[i]
		if pending.name != name || pending.funcDepth != len(c.localsStack) {
			continue
		}
		for j := len(c.scopes) - 1; j >= pending.scopeDepth; j-- {
			if resolved, ok := c.scopes[j][name]; ok {
				return resolved, true
			}
		}
		return binding{kind: "local", slot: pending.slot, declared: pending.declared}, true
	}
	return c.resolveNameOrForward(name)
}

// resolveNameOrForward is resolveName that also sees nested functions declared later in an enclosing block.
func (c *Compiler) resolveNameOrForward(name string) (binding, bool) {
	for i := len(c.scopes) - 1; i >= 1; i-- {
		if resolved, ok := c.scopes[i][name]; ok {
			return resolved, true
		}
		if slot, ok := c.forwardFuncs[i][name]; ok {
			return binding{kind: "local", slot: slot, typ: "callable", functionDeclaration: true}, true
		}
	}
	return c.resolveName(name)
}

// reserveLocal emits a null binding for name in a fresh slot without making name visible yet.
func (c *Compiler) reserveLocal(name string, line, column int) int64 {
	previous, existed := c.scopes[len(c.scopes)-1][name]
	slot := c.allocateLocal()
	c.emitConstant(runtime.Null{}, line, column)
	if existed && previous.deleted {
		nameIndex := int64(len(c.chunk.Constants))
		c.chunk.Constants = append(c.chunk.Constants, runtime.String{Value: name})
		c.emitAt(OpDefineLocal, line, column, slot, previous.slot, nameIndex)
	} else {
		c.emitAt(OpDefineLocal, line, column, slot)
	}
	return slot
}

// closureReferences reports whether a function literal within expr refers to name as a free variable.
func closureReferences(expr ast.Expression, name string) bool {
	found := false
	ast.Inspect(expr, func(node any) {
		lit, ok := node.(*ast.FunctionLiteral)
		if !ok || found {
			return
		}
		scanner := newFreeVarSet(lit.Parameters)
		scanner.scanFunction(lit.Parameters, lit.Body)
		found = scanner.free[name]
	})
	return found
}

var loopCaptureCache sync.Map

// LoopBodyCapturesVariables reports whether a closure in a for-in body refers to a loop variable, which then needs a fresh binding per pass.
func LoopBodyCapturesVariables(stmt *ast.ForStatement) bool {
	// A comprehension loops over hidden names, and the evaluator builds its loop anew each time, which the cache would keep.
	if stmt.Comprehension {
		return false
	}
	if cached, ok := loopCaptureCache.Load(stmt); ok {
		return cached.(bool)
	}
	names := stmt.VarNames
	if len(names) == 0 && stmt.VarName != nil {
		names = []*ast.Identifier{stmt.VarName}
	}
	found := false
	ast.Inspect(stmt.Body, func(node any) {
		if found {
			return
		}
		var free map[string]bool
		switch fn := node.(type) {
		case *ast.FunctionLiteral:
			scanner := newFreeVarSet(fn.Parameters)
			scanner.scanFunction(fn.Parameters, fn.Body)
			free = scanner.free
		case *ast.FunctionStatement:
			scanner := newFreeVarSet(fn.Parameters)
			scanner.scanFunction(fn.Parameters, fn.Body)
			free = scanner.free
		}
		for _, name := range names {
			if name != nil && free[name.Value] {
				found = true
			}
		}
	})
	loopCaptureCache.Store(stmt, found)
	return found
}

func (c *Compiler) isBoundName(name string) bool {
	_, ok := c.resolveName(name)
	return ok
}

func (c *Compiler) globalSlot(name string) int64 {
	if slot, ok := c.globals[name]; ok {
		return slot
	}
	slot := int64(len(c.globals))
	c.globals[name] = slot
	return slot
}

type globalDecl struct {
	kind      string
	canonical string // module path; lets idempotent re-import of one module pass
}

// Mirrors the evaluator's Environment.Define/DefineFunction: only func+func
// (overloads) and re-import of the same module pass; every other same-name
// top-level declaration is a redeclaration. Type aliases use a separate
// namespace and never call this.
func (c *Compiler) claimGlobalKind(name, kind, canonical string) string {
	if c.deletedGlobals[name] {
		return ""
	}
	if existing, ok := c.globalDeclKinds[name]; ok {
		if existing.kind == "func" && kind == "func" {
			return ""
		}
		if existing.kind == "import" && kind == "import" && existing.canonical == canonical {
			return ""
		}
		return fmt.Sprintf("%q is already declared in this scope", name)
	}
	c.globalDeclKinds[name] = globalDecl{kind: kind, canonical: canonical}
	return ""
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

func typeNameFromExpression(expr ast.Expression) (string, error) {
	switch expr := expr.(type) {
	case *ast.Identifier:
		return expr.Value, nil
	case *ast.SelectorExpression:
		if expr.Name.Value == "type" {
			return expr.Object.String(), nil
		}
		if ident, ok := expr.Object.(*ast.Identifier); ok {
			return ident.Value + "." + expr.Name.Value, nil
		}
	}
	return "", fmt.Errorf("expected type name, got %s", expr.String())
}

func (c *Compiler) constantValueFromExpression(expr ast.Expression) (runtime.Value, error) {
	switch expr := expr.(type) {
	case *ast.PrefixExpression:
		if expr.Operator == "-" {
			switch expr.Right.(type) {
			case *ast.IntegerLiteral, *ast.DecimalLiteral, *ast.FloatLiteral:
				positive, err := c.constantValueFromExpression(expr.Right)
				if err != nil {
					return nil, err
				}
				return negateNumericConstant(positive)
			}
		}
	case *ast.IntegerLiteral:
		value, err := runtime.NewIntLiteral(expr.Value)
		if err != nil {
			return nil, err
		}
		if value.Value.IsInt64() {
			return runtime.SmallInt{Value: value.Value.Int64()}, nil
		}
		return value, nil
	case *ast.DecimalLiteral:
		return runtime.NewDecimalLiteral(expr.Value)
	case *ast.FloatLiteral:
		stripped := strings.ReplaceAll(expr.Value[:len(expr.Value)-1], "_", "")
		value, err := strconv.ParseFloat(stripped, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid float literal %q", expr.Value)
		}
		return runtime.Float{Value: value}, nil
	case *ast.StringLiteral:
		return runtime.String{Value: expr.Value}, nil
	case *ast.EmbeddedLiteral:
		c.recordEmbed(expr)
		if expr.Binary {
			return runtime.Bytes{Value: expr.Content}, nil
		}
		return runtime.String{Value: string(expr.Content)}, nil
	case *ast.Literal:
		switch value := expr.Value.(type) {
		case bool:
			return runtime.Bool{Value: value}, nil
		case nil:
			return runtime.Null{}, nil
		}
	case *ast.ListLiteral:
		/* Accept the empty list literal as a default. Non-empty
		 * lists need runtime expression evaluation (each element
		 * could be an arbitrary expression). Empty lists are safe
		 * because the VM clones on default-fill to avoid the
		 * Python-style mutable-default trap. */
		if len(expr.Elements) == 0 {
			return &runtime.List{Elements: nil}, nil
		}
	case *ast.SetLiteral:
		if len(expr.Elements) == 0 {
			return runtime.NewSet(map[string]runtime.SetEntry{}), nil
		}
	case *ast.DictLiteral:
		if len(expr.Entries) == 0 {
			return runtime.DictFromEntries(map[string]runtime.DictEntry{}, nil), nil
		}
	}
	return nil, fmt.Errorf("bytecode compiler only supports literal default function parameters")
}

// recordEmbed dedups by path so a node visited twice on an edge compile path is recorded once.
func (c *Compiler) recordEmbed(e *ast.EmbeddedLiteral) {
	if c.embeds == nil {
		c.embeds = map[string][32]byte{}
	}
	c.embeds[e.Path] = SourceHash(e.Content)
}

func isBytecodeBuiltinModule(name string) bool {
	return name == "io" || name == "sys" || name == "reflect" || native.IsPureBuiltinModule(name)
}

func isBytecodeCallableModule(name string) bool {
	return isBytecodeBuiltinModule(name) || isStatefulBytecodeBuiltinModule(name)
}

func isBytecodeImportModule(path []string) bool {
	return len(path) == 1 && isBytecodeCallableModule(path[0]) && !isDualNameSourceModule(path[0])
}

// isDualNameSourceModule: root native modules that also have a stdlib source,
// so the VM must load them via OpImportModule to reach the source exports.
func isDualNameSourceModule(name string) bool {
	return name == "profiler"
}

func isEvaluatorOnlyBuiltinImport(path []string) bool {
	return len(path) == 1 && isEvaluatorOnlyBuiltinModule(path[0])
}

func isStatefulBytecodeBuiltinModule(name string) bool {
	return native.IsStatefulBytecodeBuiltinModule(name)
}

func isStatefulBytecodeBuiltin(module, name string) bool {
	return native.IsStatefulBytecodeBuiltin(module, name)
}

func isEvaluatorOnlyBuiltinModule(name string) bool {
	if isBytecodeCallableModule(name) {
		return false
	}
	switch name {
	case "reflect":
		return true
	default:
		return false
	}
}

// namesBuiltinError reports whether name means the built-in error class here rather than a type declared or imported under that name; a value binding does not hide it.
func (c *Compiler) namesBuiltinError(name string) bool {
	if !runtime.IsBuiltinErrorClass(name) {
		return false
	}
	_, aliased := c.typeAliases[strings.ToLower(name)]
	return !aliased && !c.importsType(name) && c.supertypes[strings.ToLower(name)].name != name
}

func isBuiltinErrorClass(name string) bool {
	return runtime.IsBuiltinErrorClass(name)
}

// IsParityError reports whether err is a VM capability gap (a construct the
// bytecode compiler doesn't support yet) rather than a genuine static error.
func IsParityError(err error) bool {
	if err == nil {
		return false
	}
	var pe parityError
	return errors.As(err, &pe)
}

func negateNumericConstant(value runtime.Value) (runtime.Value, error) {
	switch v := value.(type) {
	case runtime.SmallInt:
		if v.Value != math.MinInt64 {
			return runtime.SmallInt{Value: -v.Value}, nil
		}
		return runtime.Int{Value: new(big.Int).Neg(big.NewInt(v.Value))}, nil
	case runtime.Int:
		return runtime.Int{Value: new(big.Int).Neg(v.Value)}, nil
	case runtime.Decimal:
		return runtime.Decimal{Value: new(big.Rat).Neg(v.Value)}, nil
	case runtime.Float:
		return runtime.Float{Value: -v.Value}, nil
	}
	return nil, fmt.Errorf("cannot negate %s constant", value.TypeName())
}

func (c *Compiler) unknownNameError(name string, at token.Token) error {
	if name != "" && name == c.chunk.DeclaredModule {
		return fmt.Errorf("module %s cannot refer to itself by name; call its own functions directly", name)
	}
	return locatedError{line: at.Line, column: at.Column, err: fmt.Errorf("unknown name '%s'", c.program.WrittenNames(name))}
}
