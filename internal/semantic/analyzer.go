package semantic

import (
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/binding"
	"geblang/internal/inheritance"
	"geblang/internal/native"
	"geblang/internal/runtime"
	"geblang/internal/token"
	"geblang/internal/typealias"
)

// Severity is the importance of a semantic diagnostic. SeverityError
// is the default (zero value) so all existing call sites that haven't
// explicitly opted into a warning continue to be treated as errors.
type Severity int

const (
	SeverityError   Severity = 0
	SeverityWarning Severity = 1
)

// Diagnostic is a single semantic finding. Line and Column are 1-based,
// matching the parser's error positions. Zero values mean "position
// unknown" and downstream consumers (the LSP server) will surface
// them at (1, 1) as a fallback. Severity controls whether the
// finding blocks execution in `geblang run` (Error) or prints to
// stderr but allows the program to start (Warning).
type Diagnostic struct {
	Message  string
	Line     int
	Column   int
	Severity Severity
	// Rule categorizes the finding for tooling (e.g. "deprecated"). Empty
	// defaults to the generic "semantic" rule downstream.
	Rule string
}

type Analyzer struct {
	// pendingLocals are declarations whose initializer is being analyzed; closures in it see the new name.
	pendingLocals   []pendingLocal
	literalDepth    int
	destroyed       []destroyedBinding
	strictNumerics  bool
	typeParamValues typeParamValueState
	diagnostics     []Diagnostic
	// branchTypes types the branch values substituted into a call while its conditional arguments are checked.
	branchTypes map[ast.Expression]typeInfo
	// unionReturns lets callResultType report a union a callee declares.
	unionReturns       bool
	nestedFunctionSets map[*ast.FunctionStatement][]*ast.FunctionStatement
	// argumentErrorCalls are calls whose arguments validateCallArgs already reported.
	argumentErrorCalls  map[*ast.CallExpression]bool
	scopes              []map[string]typeInfo
	functions           map[string][]methodInfo
	classes             map[string]classInfo
	decoratorScopeNames map[string]bool
	interfaces          map[string]interfaceInfo
	enums               map[string]enumInfo
	aliases             map[string]typeInfo
	aliasRefs           map[string]*ast.TypeAliasStatement
	earlier             []ast.Statement
	// typeParamScope counts in-scope generic type-param names so the
	// unknown-type check accepts `func f<T>(T x)`.
	typeParamScope map[string]int
	// typeParamBounds holds the constraints of the type parameters in scope, innermost last.
	typeParamBounds map[string][]typeInfo
	// scopedImports counts the from-imports in force that a function body or block binds.
	scopedImports map[string]int
	// classSurface, when set, returns the full member set (methods +
	// fields, walked across parents/interfaces and modules) for a class
	// name, plus whether the class was cleanly resolvable. Injected by
	// the check command to enable cross-module unknown-method detection;
	// nil in the execution (test/run) path, which disables the check.
	classSurface func(className string) (map[string]bool, bool)
	// enumType reports whether a receiver type names an enum, whose own name reaches variants and built-in statics rather than its methods.
	enumType func(name string) bool
	// classMethodSigs resolves signatures using the receiver's concrete generic arguments.
	classMethodSigs func(className, methodLower string, typeArguments []*ast.TypeRef) ([]MethodSignature, bool)
	// staticMethodSigs is classMethodSigs restricted to undecorated static overloads, for calls on an imported class name.
	staticMethodSigs func(className, methodLower string, typeArguments []*ast.TypeRef) ([]MethodSignature, bool)
	// moduleFuncSigs, when set, returns the overload signatures of a function (or a class's constructors) declared in an imported source module: qualifier is the module alias of `alias.name(...)`, "" for a name brought in by `from m import name`.
	moduleFuncSigs func(qualifier, name string) ([]MethodSignature, bool)
	// constructingFunctions remembers alwaysConstructsResult per qualified name.
	constructingFunctions map[string]bool
	program               *ast.Program
	moduleMember          func(canonical, name string) (exists, known bool)
	moduleNote            func(canonical string) string
	// classFieldType resolves a field's declared type across parents/modules; nil disables field-receiver typing.
	classFieldType func(className, fieldLower string) (*ast.TypeRef, bool)
	// boundFieldType resolves a field's declared type with the class's type parameters bound to typeArgs.
	boundFieldType func(className, fieldLower string, typeArgs []*ast.TypeRef) (*ast.TypeRef, bool)
	// classStaticMember reports a static member reached through an instance; nil disables the check.
	classStaticMember func(className, memberLower string) (static, field, ok bool)
	// namesNoMethod reports a member that classSurface, which ignores case, may take for a method; nil never does.
	namesNoMethod func(className, member string) bool
	sourceTypes   *SourceTypeGraph
	// methodChecks enables the unknown-method checks (primitive + class).
	// Off in the execution path; turned on by the check command.
	methodChecks         bool
	unsetFieldWarnings   bool
	missingMethodReports bool
	// missingMemberWarnings adds those on this or a variable that a subclass may fill.
	missingMemberWarnings bool
	// unknownField and resultOverridden answer from the class graph; nil disables the checks behind them.
	unknownField     func(className, member, hook string) (unknown, inSubclass bool)
	resultOverridden func(className, methodLower, result string) bool
	// deferredCallee is the method a pipe or partial application names, which is not a field read.
	deferredCallee ast.Expression
	// instanceofOperands holds the text of every expression the program tests with instanceof, built on first use.
	instanceofOperands map[string]bool
	// callee is the callee of the call being analyzed, so a selector can tell a member read from a method call.
	callee ast.Expression
	// deprecated registries (from @deprecated): lowercased function name and
	// class name -> message, and class -> lowercased method -> message. Empty
	// message means no explanatory text was supplied.
	deprecatedFuncs   map[string]string
	deprecatedClasses map[string]string
	deprecatedMethods map[string]map[string]string
	// from-import local names, treated as known types.
	importedNames map[string]bool
	// import aliases (module names): legal only in qualified access, dir, reflect.module.
	moduleAliases map[string]bool
	// aliasModules maps an import alias to its module path; fromImports maps a from-import local name to "module.name".
	aliasModules map[string]string
	// typeQualifiers maps an import alias to the prefix its types carry; see memberTypeName.
	typeQualifiers map[string]string
	fromImports    map[string]string
	// every name bound by any declaration in the file; backs the
	// unknown-bare-callee check without lexical-scope false positives.
	declaredNames map[string]struct{}
	// reassignedNames holds every identifier the program writes after declaring it.
	reassignedNames map[string]bool
	// exprTypes, when non-nil, turns on best-effort recording of expression types.
	exprTypes map[ast.Expression]ExprType
	// recordCallResults also records expressions typed by local method returns and inherited generic fields.
	recordCallResults bool
	// arrowHints, when set, collects the parameter types untyped arrow arguments take from signature-typed parameters.
	arrowHints map[*ast.FunctionLiteral][]*ast.TypeRef
	// typeAliasLookup resolves exported type aliases of imported modules; nil leaves qualified names opaque.
	typeAliasLookup typealias.Lookup
	// topLevelConsts covers functions analyzed before a later top-level const declaration.
	topLevelConsts map[string]struct{}
}

// SetTypeAliasLookup installs the resolver for imported modules' exported type aliases. Call before Analyze.
func (a *Analyzer) SetTypeAliasLookup(lookup typealias.Lookup) {
	if lookup == nil {
		a.typeAliasLookup = nil
		return
	}
	a.typeAliasLookup = func(name string) (string, bool) {
		if bound, ok := a.lookup(name); ok && bound.imported {
			return bound.importedNative, bound.importedNative != ""
		}
		return lookup(name)
	}
}

// EnableMissingMethodReports reports missing members of certain types that a run leaves until the call is reached.
func (a *Analyzer) EnableMissingMethodReports() {
	a.missingMethodReports = true
}

// SetNamesNoMethodResolver installs the case-sensitive check for a field that shares a method's or the constructor's name.
func (a *Analyzer) SetNamesNoMethodResolver(fn func(className, member string) bool) {
	a.namesNoMethod = fn
}

// SetClassSurfaceResolver installs the cross-module class member
// resolver used by the unknown-method check. Call before Analyze.
func (a *Analyzer) SetClassSurfaceResolver(fn func(string) (map[string]bool, bool)) {
	a.classSurface = fn
}

// SetEnumTypeResolver installs the resolver that tells an enum receiver type from a class.
func (a *Analyzer) SetEnumTypeResolver(fn func(string) bool) {
	a.enumType = fn
}

// SetModuleFunctionSignatureResolver installs the resolver used to validate calls into other source modules (see moduleFuncSigs).
func (a *Analyzer) SetModuleFunctionSignatureResolver(fn func(string, string) ([]MethodSignature, bool)) {
	a.moduleFuncSigs = fn
}

// SetModuleMemberResolver installs the export lookup that names an unknown member in a write to an imported module.
func (a *Analyzer) SetModuleMemberResolver(fn func(canonical, name string) (exists, known bool)) {
	a.moduleMember = fn
}

// SetModuleNote installs the suffix source for module member errors, such as a note naming a project file a built-in shadows.
func (a *Analyzer) SetModuleNote(fn func(canonical string) string) {
	a.moduleNote = fn
}

// SetClassMethodSignatureResolver installs the resolver used to validate
// method-call arguments. Call before Analyze.
func (a *Analyzer) SetClassMethodSignatureResolver(fn func(string, string, []*ast.TypeRef) ([]MethodSignature, bool)) {
	a.classMethodSigs = fn
}

// SetStaticMethodSignatureResolver installs the resolver used to validate static calls on imported class names. Call before Analyze.
func (a *Analyzer) SetStaticMethodSignatureResolver(fn func(string, string, []*ast.TypeRef) ([]MethodSignature, bool)) {
	a.staticMethodSigs = fn
}

// SetClassFieldTypeResolver installs the field-type resolver used to type
// field receivers (e.g. `obj.field`) for the member/method checks. Call before Analyze.
func (a *Analyzer) SetClassFieldTypeResolver(fn func(string, string) (*ast.TypeRef, bool)) {
	a.classFieldType = fn
}

// SetBoundClassFieldTypeResolver installs the resolver that types a field of a generic receiver such as `Box<int>`. Call before Analyze.
func (a *Analyzer) SetBoundClassFieldTypeResolver(fn func(string, string, []*ast.TypeRef) (*ast.TypeRef, bool)) {
	a.boundFieldType = fn
}

// SetClassStaticMemberResolver installs the resolver behind the static-via-instance check. Call before Analyze.
func (a *Analyzer) SetClassStaticMemberResolver(fn func(string, string) (bool, bool, bool)) {
	a.classStaticMember = fn
}

// SetEarlierTypes supplies type declarations that are in force but were analysed before, such as those of earlier REPL lines. Call before Analyze.
func (a *Analyzer) SetEarlierTypes(stmts []ast.Statement) {
	a.earlier = stmts
}

// collectEarlierTypes adds the earlier declarations this program does not replace.
func (a *Analyzer) collectEarlierTypes() {
	for _, stmt := range a.earlier {
		var name *ast.Identifier
		switch stmt := stmt.(type) {
		case *ast.ClassStatement:
			name = stmt.Name
		case *ast.InterfaceStatement:
			name = stmt.Name
		case *ast.EnumStatement:
			name = stmt.Name
		default:
			continue
		}
		if _, replaced := a.declaredNames[name.Value]; !replaced {
			a.collectTypeDeclarations([]ast.Statement{stmt})
			_, isClass := stmt.(*ast.ClassStatement)
			a.declare(name.Value, typeInfo{name: name.Value, known: true, classValue: isClass})
		}
	}
}

// EnableMissingMemberWarnings warns of methods and fields missing where a subclass may supply them.
func (a *Analyzer) EnableMissingMemberWarnings() {
	a.missingMemberWarnings = true
}

// SetSourceTypeGraph installs cross-module class, interface and enum resolution for relations and generic arguments.
func (a *Analyzer) SetSourceTypeGraph(graph *SourceTypeGraph) {
	a.sourceTypes = graph
}

// EnableMethodChecks turns on the unknown-method diagnostics (primitive
// method typos and, when a class resolver is set, class methods). Call
// before Analyze.
func (a *Analyzer) EnableMethodChecks() {
	a.methodChecks = true
}

type typeInfo struct {
	functionDeclaration *ast.FunctionStatement
	functionLiteral     *ast.FunctionLiteral
	signature           *ast.TypeRef
	// shownSignature names a function value by its one declared signature in messages.
	shownSignature string
	name           string
	// written keeps a native type's source spelling for messages; name holds its module.Name.
	written  string
	nullable bool
	known    bool
	// declaredNullable tracks that the declared type was nullable, preserved through non-null narrowing.
	declaredNullable bool
	// args carries generic type arguments. For `list<int>`, args = [int].
	// For `dict<string, User>`, args = [string, User]. For non-generic types,
	// args is nil. Element- and call-argument validation walks these.
	args []typeInfo
	// destroyed is set on a binding after a `del x` statement
	// retires it. Identifier references that resolve to a
	// destroyed binding emit a 'use of destroyed binding' error.
	// Re-binding (let / const / typed declaration) of the same
	// name creates a fresh entry with destroyed=false.
	destroyed bool
	// union lists the members of a `A | B` type; the union itself stays unknown elsewhere.
	union []typeInfo
	// intersection lists the members of an `A & B` type, which stays unknown outside call arguments.
	intersection []typeInfo
	// explicit marks a binding declared with a type, which the runtime enforces on every write.
	explicit bool
	// tagged marks a binding whose collection value the runtime tags with the declared element types.
	tagged   bool
	constant bool
	// imported marks a block-scoped from-import binding, which cannot be reassigned.
	imported bool
	// importedNative is the module.Name of a native type that binding imports.
	importedNative string
	// importedMember is the module.name that an imported binding stands for.
	importedMember string
	// declared is the binding's declared type while a narrowing is in effect; writes check against it.
	declared *typeInfo
	// untypedLet marks a binding whose type was inferred from a let or const initializer.
	untypedLet bool
	// callResult is the declared type of the method result or element a never-reassigned untyped let or loop variable holds, used only to type it as a receiver.
	callResult *typeInfo
	// elements is the collection type whose element types the value of a never-reassigned untyped let or loop variable enforces.
	elements *typeInfo
	// certain is the exact run-time type of the value a never-reassigned untyped let holds, or a typed one constructs.
	certain *typeInfo
	// letType is the inferred type an untyped let written through any still checks writes against.
	letType *typeInfo
	// observed marks a type an instanceof test proved, whose element types the runtime does not enforce on later writes.
	observed bool
	// classValue marks the class itself, as opposed to an instance of it.
	classValue bool
	// boundMethod is the method a never-reassigned let holds as a value, so calls through it are checked.
	boundMethod *boundMethod
}

type boundMethod struct {
	receiver typeInfo
	name     string
	lookup   func(string, string, []*ast.TypeRef) ([]MethodSignature, bool)
}

type classInfo struct {
	name           string
	decorated      bool
	parent         string
	implements     []string
	typeParams     []string
	methods        map[string][]methodInfo
	implementsArgs [][]*ast.TypeRef
	parentArgs     []*ast.TypeRef
	pos            token.Token
	statics        map[string][]methodInfo
}

type interfaceInfo struct {
	name       string
	typeParams []string
	parents    []string
	parentArgs [][]*ast.TypeRef
	methods    map[string][]methodInfo
	// defaults names the interface's default-bodied methods, which implementers may override but need not declare.
	defaults       map[string]bool
	defaultMethods map[string][]methodInfo
	fields         []interfaceField
}

type interfaceField struct {
	name string
	typ  *ast.TypeRef
}

type enumInfo struct {
	name           string
	backingType    string
	implements     []string
	implementsArgs [][]*ast.TypeRef
	methods        map[string][]methodInfo
	variants       []string
	payload        map[string]bool
	pos            token.Token
}

type methodInfo struct {
	async      bool
	decorated  bool
	wraps      bool
	generator  bool
	variadic   bool
	name       string
	parameters []typeInfo
	// minArgs is the smallest positional arg count a caller may pass.
	// Defaults to len(parameters); lowered when trailing parameters
	// declare default values.
	minArgs    int
	returnType typeInfo
	// openReturn is returnType as declared, before a call bound its type parameters.
	openReturn *typeInfo
	// untypedReturn marks a function without a return annotation, whose result is dynamic.
	untypedReturn bool
	typeParams    []typeParam
	pos           token.Token
	paramNames    []string
	hasDefault    []bool
	shape         runtime.CallableShape
}

// typeParam captures the name and optional constraint of a generic type
// parameter declared on a function/method/class signature. The name is the
// literal identifier (`T`); the constraint, if present, is the upper-bound
// type the inferred argument must be assignable to.
type typeParam struct {
	name       string
	constraint typeInfo
}

func New() *Analyzer {
	return &Analyzer{scopes: []map[string]typeInfo{{}}, functions: map[string][]methodInfo{}, classes: map[string]classInfo{}, interfaces: map[string]interfaceInfo{}, enums: map[string]enumInfo{}, aliases: map[string]typeInfo{}, aliasRefs: map[string]*ast.TypeAliasStatement{}, typeParamScope: map[string]int{}, typeParamBounds: map[string][]typeInfo{}, scopedImports: map[string]int{}, deprecatedFuncs: map[string]string{}, deprecatedClasses: map[string]string{}, deprecatedMethods: map[string]map[string]string{}, importedNames: map[string]bool{}, moduleAliases: map[string]bool{}, aliasModules: map[string]string{}, typeQualifiers: map[string]string{}, fromImports: map[string]string{}, declaredNames: map[string]struct{}{}}
}

func (a *Analyzer) Analyze(program *ast.Program) []Diagnostic {
	ast.NormalizeBuiltinTypeCase(program)
	a.program = program
	if a.exprTypes == nil {
		defer SetParamsApart(program)()
	}
	a.collectTypeAliases(slices.Concat(a.earlier, program.Statements))
	a.rejectAliasCycles(program.Statements)
	a.collectTypeDeclarations(program.Statements)
	a.rejectInheritanceCycles(program.Statements)
	collectDeclaredNames(program.Statements, a.declaredNames)
	a.reassignedNames = reassignedNames(program)
	a.validateTypeAnnotations(program.Statements)
	declarationChecks := len(a.diagnostics)
	a.validateTopLevelOverloads()
	a.validateClassOverloads()
	a.validateInterfaceOverloads()
	a.validateInterfaceImplementations()
	sortDiagnostics(a.diagnostics[declarationChecks:])
	a.collectEarlierTypes()
	a.validateCastDunderReturns(program.Statements)
	a.validateCloneHooks(program.Statements)
	a.collectDeprecations(program.Statements)
	a.validateOverrides(program.Statements)
	a.validateOverrideReturns(program.Statements)
	a.topLevelConsts = collectTopLevelConsts(program.Statements)
	isModule := fileIsModule(program.Statements)
	seenInit := false
	for _, stmt := range program.Statements {
		a.analyzeStatement(stmt, nil)
		switch s := stmt.(type) {
		case *ast.InitStatement:
			if s.AutoMain {
				break
			}
			if seenInit {
				a.errorAt(s.Token, "only one init block is allowed per file")
			}
			seenInit = true
		}
		if isModule && !isAllowedAtModuleTopLevel(stmt) {
			a.errorAt(statementToken(stmt),
				"free-standing top-level %s is not allowed in a module file; wrap imperative setup in an init { ... } block",
				moduleTopLevelKind(stmt))
		}
	}
	a.reportUninferableTypeParamCalls()
	a.warnUnsetClassFields(program.Statements)
	if len(a.diagnostics) == 0 {
		return nil
	}
	written := WrittenTypeNames(program)
	for i := range a.diagnostics {
		a.diagnostics[i].Message = sourceParamNames(program, written(a.diagnostics[i].Message))
	}
	return a.diagnostics
}

// rejectInheritanceCycles reports each extends cycle and cuts it so later ancestor walks terminate.
func (a *Analyzer) rejectInheritanceCycles(stmts []ast.Statement) {
	for _, cycle := range inheritance.Find(stmts, false) {
		a.errorAt(cycle.Token, "%s", cycle.Error())
		closing := cycle.Path[len(cycle.Path)-2]
		if info, ok := a.classes[closing]; ok {
			info.parent = ""
			a.classes[closing] = info
		}
		if info, ok := a.interfaces[closing]; ok {
			info.parents = nil
			a.interfaces[closing] = info
		}
	}
}

// fileIsModule reports whether the program is a module file - i.e. its
// first non-comment top-level statement is `module name;`. Script
// files (no module declaration) keep their full top-level freedom.
func fileIsModule(stmts []ast.Statement) bool {
	for _, stmt := range stmts {
		if _, ok := stmt.(*ast.ModuleStatement); ok {
			return true
		}
		// First non-module statement decides; even if a later one is a
		// ModuleStatement (which would be a parse error in practice),
		// we treat the file as a script.
		return false
	}
	return false
}

// isAllowedAtModuleTopLevel returns true for the declarative
// statements that are permitted at the top level of a module file
// (declarations, type aliases, imports/exports, classes, interfaces,
// enums, functions, and the at-most-one init block). Anything else
// must live inside `init { ... }`.
func isAllowedAtModuleTopLevel(stmt ast.Statement) bool {
	switch s := stmt.(type) {
	case *ast.ModuleStatement,
		*ast.ImportStatement,
		*ast.FromImportStatement,
		*ast.InitStatement,
		*ast.TypeAliasStatement,
		*ast.DeclarationStatement,
		*ast.FunctionStatement,
		*ast.ClassStatement,
		*ast.InterfaceStatement,
		*ast.EnumStatement:
		return true
	case *ast.ExportStatement:
		// export wraps another statement - the wrapped form is what
		// needs to be a declarative kind.
		return isAllowedAtModuleTopLevel(s.Statement)
	case *ast.DestructuringStatement:
		// `let [a, b] = ...` is a declaration; bare `[a, b] = ...` is
		// not.
		return s.Define
	}
	return false
}

// statementToken returns the leading token of any statement, used to
// anchor diagnostics. Falls back to a zero token (position-less) when
// the type isn't recognised.
func statementToken(stmt ast.Statement) token.Token {
	switch s := stmt.(type) {
	case *ast.ModuleStatement:
		return s.Token
	case *ast.ImportStatement:
		return s.Token
	case *ast.FromImportStatement:
		return s.Token
	case *ast.ExportStatement:
		return s.Token
	case *ast.InitStatement:
		return s.Token
	case *ast.TypeAliasStatement:
		return s.Token
	case *ast.DeclarationStatement:
		return s.Token
	case *ast.DestructuringStatement:
		return s.Token
	case *ast.FunctionStatement:
		return s.Token
	case *ast.ClassStatement:
		return s.Token
	case *ast.InterfaceStatement:
		return s.Token
	case *ast.EnumStatement:
		return s.Token
	case *ast.ExpressionStatement:
		return tokenOfExpression(s.Expression)
	case *ast.ReturnStatement:
		return s.Token
	case *ast.YieldStatement:
		return s.Token
	case *ast.SimpleStatement:
		return s.Token
	case *ast.IfStatement:
		return s.Token
	case *ast.WhileStatement:
		return s.Token
	case *ast.ForStatement:
		return s.Token
	case *ast.TryStatement:
		return s.Token
	case *ast.MatchStatement:
		return s.Token
	case *ast.BlockStatement:
		return s.Token
	}
	return token.Token{}
}

// moduleTopLevelKind names the offending statement type for the
// diagnostic message.
func moduleTopLevelKind(stmt ast.Statement) string {
	switch stmt.(type) {
	case *ast.ExpressionStatement:
		return "expression"
	case *ast.ReturnStatement:
		return "return"
	case *ast.YieldStatement:
		return "yield"
	case *ast.SimpleStatement:
		return "statement"
	case *ast.IfStatement:
		return "if"
	case *ast.WhileStatement:
		return "while"
	case *ast.ForStatement:
		return "for"
	case *ast.TryStatement:
		return "try"
	case *ast.MatchStatement:
		return "match"
	case *ast.BlockStatement:
		return "block"
	case *ast.DestructuringStatement:
		return "destructuring assignment"
	}
	return "statement"
}

func (a *Analyzer) collectTypeDeclarations(stmts []ast.Statement) {
	for _, stmt := range stmts {
		switch stmt := stmt.(type) {
		case *ast.ExportStatement:
			a.collectTypeDeclarations([]ast.Statement{stmt.Statement})
		case *ast.TypeAliasStatement:
			continue
		case *ast.FunctionStatement:
			info := a.methodInfoFromFunction(stmt)
			key := strings.ToLower(info.name)
			a.functions[key] = append(a.functions[key], info)
			a.recordTopLevelFunction(stmt)
		case *ast.ClassStatement:
			info := classInfo{name: stmt.Name.Value, decorated: len(stmt.Decorators) > 0, methods: map[string][]methodInfo{}, pos: stmt.Name.Token}
			for _, generic := range stmt.Generics {
				info.typeParams = append(info.typeParams, generic.Name.Value)
			}
			if stmt.Extends != nil {
				info.parent, info.parentArgs = a.supertype(stmt.Extends)
			}
			for _, iface := range stmt.Implements {
				name, args := a.supertype(iface)
				info.implements = append(info.implements, name)
				info.implementsArgs = append(info.implementsArgs, args)
			}
			for _, member := range stmt.Members {
				fn, ok := member.(*ast.FunctionStatement)
				if !ok {
					continue
				}
				method := a.methodInfoFromFunction(fn)
				key := strings.ToLower(method.name)
				if fn.Static {
					if info.statics == nil {
						info.statics = map[string][]methodInfo{}
					}
					info.statics[key] = append(info.statics[key], method)
					continue
				}
				info.methods[key] = append(info.methods[key], method)
			}
			a.classes[info.name] = info
		case *ast.InterfaceStatement:
			info := interfaceInfo{name: stmt.Name.Value, methods: map[string][]methodInfo{}}
			for _, generic := range stmt.Generics {
				info.typeParams = append(info.typeParams, generic.Name.Value)
			}
			for _, parent := range stmt.Parents {
				name, args := a.supertype(parent)
				info.parents = append(info.parents, name)
				info.parentArgs = append(info.parentArgs, args)
			}
			for _, method := range stmt.Methods {
				methodInfo := a.methodInfoFromSignature(method)
				key := strings.ToLower(methodInfo.name)
				info.methods[key] = append(info.methods[key], methodInfo)
			}
			for _, def := range stmt.Defaults {
				if def.Name == nil {
					continue
				}
				if info.defaults == nil {
					info.defaults = map[string]bool{}
					info.defaultMethods = map[string][]methodInfo{}
				}
				key := strings.ToLower(def.Name.Value)
				info.defaults[key] = true
				info.defaultMethods[key] = append(info.defaultMethods[key], a.methodInfoFromFunction(def))
			}
			for _, field := range stmt.Fields {
				if field.Name != nil && field.Type != nil {
					info.fields = append(info.fields, interfaceField{name: field.Name.Value, typ: field.Type})
				}
			}
			a.interfaces[info.name] = info
		case *ast.EnumStatement:
			info := enumInfo{name: stmt.Name.Value, methods: map[string][]methodInfo{}, pos: stmt.Name.Token}
			if stmt.BackingType != nil {
				info.backingType = stmt.BackingType.Name
			}
			for _, v := range stmt.Variants {
				if v.Name != nil {
					info.variants = append(info.variants, v.Name.Value)
					if len(v.FieldTypes) > 0 {
						if info.payload == nil {
							info.payload = map[string]bool{}
						}
						info.payload[v.Name.Value] = true
					}
				}
			}
			for _, iface := range stmt.Implements {
				name, args := a.supertype(iface)
				info.implements = append(info.implements, name)
				info.implementsArgs = append(info.implementsArgs, args)
			}
			for _, method := range stmt.Methods {
				m := a.methodInfoFromFunction(method)
				key := strings.ToLower(m.name)
				info.methods[key] = append(info.methods[key], m)
			}
			a.enums[stmt.Name.Value] = info
		case *ast.ImportStatement:
			a.moduleAliases[stmt.ModuleName()] = true
			a.aliasModules[stmt.ModuleName()] = strings.Join(stmt.Path, ".")
			a.typeQualifiers[stmt.ModuleName()] = stmt.TypeQualifier()
		case *ast.FromImportStatement:
			for _, item := range stmt.Names {
				if local := item.Local(); local != "" {
					a.importedNames[local] = true
					if item.Name != nil {
						a.fromImports[local] = strings.Join(stmt.Path, ".") + "." + item.Name.Value
					}
				}
			}
		}
	}
}

// validateTypeAnnotations walks every statement and expression and
// flags any bare type name in an annotation position that resolves to
// no known type. Generic type-param names are scoped per signature.
func (a *Analyzer) validateTypeAnnotations(stmts []ast.Statement) {
	for _, stmt := range stmts {
		a.validateStmtAnnotations(stmt)
	}
}

func (a *Analyzer) validateStmtAnnotations(stmt ast.Statement) {
	switch s := stmt.(type) {
	case *ast.ExportStatement:
		a.validateStmtAnnotations(s.Statement)
	case *ast.TypeAliasStatement:
		a.checkTypeRefExists(s.Type, "type alias "+s.Name.Value)
	case *ast.DeclarationStatement:
		a.checkTypeRefExists(s.Type, "declaration of "+s.Name.Value)
		a.validateExprAnnotations(s.Value)
	case *ast.FunctionStatement:
		pop := a.pushTypeParams(s.Generics)
		a.validateGenericConstraints(s.Generics)
		a.validateSignatureAnnotations(s.Parameters, s.ReturnType, "function "+nameOf(s.Name))
		a.validateBlockAnnotations(s.Body)
		pop()
	case *ast.ClassStatement:
		pop := a.pushTypeParams(s.Generics)
		a.validateGenericConstraints(s.Generics)
		a.checkTypeRefExists(s.Extends, "extends clause of "+nameOf(s.Name))
		for _, iface := range s.Implements {
			a.checkTypeRefExists(iface, "implements clause of "+nameOf(s.Name))
		}
		for _, member := range s.Members {
			a.validateStmtAnnotations(member)
		}
		if s.Destructor != nil {
			a.validateBlockAnnotations(s.Destructor.Body)
		}
		pop()
	case *ast.InterfaceStatement:
		pop := a.pushTypeParams(s.Generics)
		a.validateGenericConstraints(s.Generics)
		for _, parent := range s.Parents {
			a.checkTypeRefExists(parent, "extends clause of "+nameOf(s.Name))
		}
		for _, sig := range s.Methods {
			sp := a.pushTypeParams(sig.Generics)
			a.validateGenericConstraints(sig.Generics)
			a.validateSignatureAnnotations(sig.Parameters, sig.ReturnType, "interface method "+nameOf(sig.Name))
			sp()
		}
		for _, def := range s.Defaults {
			a.validateStmtAnnotations(def)
		}
		for _, field := range s.Fields {
			a.validateStmtAnnotations(field)
		}
		pop()
	case *ast.EnumStatement:
		a.checkTypeRefExists(s.BackingType, "backing type of "+nameOf(s.Name))
		for _, variant := range s.Variants {
			a.validateExprAnnotations(variant.BackingValue)
		}
		for _, iface := range s.Implements {
			a.checkTypeRefExists(iface, "implements clause of "+nameOf(s.Name))
		}
		for _, method := range s.Methods {
			a.validateStmtAnnotations(method)
		}
	case *ast.InitStatement:
		a.validateBlockAnnotations(s.Body)
	case *ast.ExpressionStatement:
		a.validateExprAnnotations(s.Expression)
	case *ast.ReturnStatement:
		a.validateExprAnnotations(s.Value)
	case *ast.YieldStatement:
		a.validateExprAnnotations(s.Value)
	case *ast.SimpleStatement:
		a.validateExprAnnotations(s.Value)
	case *ast.IfStatement:
		a.validateExprAnnotations(s.Condition)
		a.validateBlockAnnotations(s.Consequence)
		for _, ei := range s.ElseIfs {
			a.validateExprAnnotations(ei.Condition)
			a.validateBlockAnnotations(ei.Body)
		}
		a.validateBlockAnnotations(s.Alternative)
	case *ast.WhileStatement:
		a.validateExprAnnotations(s.Condition)
		a.validateBlockAnnotations(s.Body)
	case *ast.ForStatement:
		a.validateStmtAnnotations(s.Init)
		a.validateExprAnnotations(s.Condition)
		a.validateStmtAnnotations(s.Update)
		a.validateBlockAnnotations(s.Body)
	case *ast.WithStatement:
		a.validateExprAnnotations(s.Value)
		a.validateBlockAnnotations(s.Body)
	case *ast.TryStatement:
		a.validateBlockAnnotations(s.Body)
		for _, catch := range s.Catches {
			a.checkTypeRefExists(catch.Type, "catch clause")
			a.validateBlockAnnotations(catch.Body)
		}
		a.validateBlockAnnotations(s.Finally)
	case *ast.MatchStatement:
		a.validateExprAnnotations(s.Expr)
		for _, c := range s.Cases {
			a.validateBlockAnnotations(c.Body)
		}
	case *ast.SelectStatement:
		for _, c := range s.Cases {
			a.validateBlockAnnotations(c.Body)
		}
		a.validateBlockAnnotations(s.Default)
	case *ast.DestructuringStatement:
		a.validateExprAnnotations(s.Value)
	}
}

func (a *Analyzer) validateSignatureAnnotations(params []ast.Parameter, returnType *ast.TypeRef, context string) {
	for _, p := range params {
		a.checkTypeRefExists(p.Type, "parameter "+nameOf(p.Name)+" of "+context)
		a.validateExprAnnotations(p.Default)
	}
	a.checkTypeRefExists(returnType, "return type of "+context)
}

func (a *Analyzer) validateBlockAnnotations(block *ast.BlockStatement) {
	if block == nil {
		return
	}
	var imported []string
	for _, stmt := range block.Statements {
		if from, ok := stmt.(*ast.FromImportStatement); ok {
			for _, item := range from.Names {
				a.scopedImports[item.Local()]++
				imported = append(imported, item.Local())
			}
		}
		a.validateStmtAnnotations(stmt)
	}
	for _, name := range imported {
		a.scopedImports[name]--
	}
}

func (a *Analyzer) validateExprAnnotations(expr ast.Expression) {
	switch e := expr.(type) {
	case nil:
		return
	case *ast.CastExpression:
		a.checkTypeRefExists(e.Type, "cast")
		a.validateExprAnnotations(e.Value)
	case *ast.PrefixExpression:
		a.validateExprAnnotations(e.Right)
	case *ast.PostfixExpression:
		a.validateExprAnnotations(e.Left)
	case *ast.InfixExpression:
		a.validateExprAnnotations(e.Left)
		a.validateExprAnnotations(e.Right)
		// instanceof targets match cross-module types by trailing name, so
		// bare-name validation needs export resolution (the check layer).
	case *ast.AssignmentExpression:
		a.validateExprAnnotations(e.Left)
		a.validateExprAnnotations(e.Value)
	case *ast.SelectorExpression:
		a.validateExprAnnotations(e.Object)
	case *ast.IndexExpression:
		a.validateExprAnnotations(e.Left)
		a.validateExprAnnotations(e.Index)
	case *ast.CallExpression:
		a.validateExprAnnotations(e.Callee)
		for _, arg := range e.Arguments {
			a.validateExprAnnotations(arg.Value)
		}
	case *ast.ListLiteral:
		for _, el := range e.Elements {
			a.validateExprAnnotations(el)
		}
	case *ast.SetLiteral:
		for _, el := range e.Elements {
			a.validateExprAnnotations(el)
		}
	case *ast.DictLiteral:
		for _, entry := range e.Entries {
			a.validateExprAnnotations(entry.Key)
			a.validateExprAnnotations(entry.Value)
		}
	case *ast.TernaryExpression:
		a.validateExprAnnotations(e.Condition)
		a.validateExprAnnotations(e.ThenExpr)
		a.validateExprAnnotations(e.ElseExpr)
	case *ast.RangeExpression:
		a.validateExprAnnotations(e.Start)
		a.validateExprAnnotations(e.End)
		a.validateExprAnnotations(e.Step)
	case *ast.PipeExpression:
		a.validateExprAnnotations(e.Left)
		a.validateExprAnnotations(e.Right)
	case *ast.PartialExpression:
		a.validateExprAnnotations(e.Callee)
		for _, arg := range e.Arguments {
			if !arg.Hole {
				a.validateExprAnnotations(arg.Value)
			}
		}
	case *ast.AwaitExpression:
		a.validateExprAnnotations(e.Value)
	case *ast.SpreadExpression:
		a.validateExprAnnotations(e.Value)
	case *ast.FunctionLiteral:
		a.validateSignatureAnnotations(e.Parameters, e.ReturnType, "function literal")
		a.validateBlockAnnotations(e.Body)
	}
}

func nameOf(id *ast.Identifier) string {
	if id == nil {
		return ""
	}
	return id.Value
}

// castDunderExpectedReturn returns the declared-return-type a cast
// dunder must use. Empty when the method name is not a cast dunder.
func castDunderExpectedReturn(name string) string {
	switch name {
	case "__string":
		return "string"
	case "__int":
		return "int"
	case "__float":
		return "float"
	case "__bool":
		return "bool"
	case "__decimal":
		return "decimal"
	case "__bytes":
		return "bytes"
	}
	return ""
}

// validateCastDunderReturns rejects a class, enum or interface that declares a
// cast dunder (__string, __int, ...) with the wrong return type.
func (a *Analyzer) validateCastDunderReturns(stmts []ast.Statement) {
	check := func(owner string, tok token.Token, name string, ret *ast.TypeRef) {
		expected := castDunderExpectedReturn(name)
		if expected == "" {
			return
		}
		actual := ""
		if ret != nil {
			actual = ret.Name
		}
		if !strings.EqualFold(actual, expected) {
			a.errorAt(tok, "%s.%s must declare return type %s, got %q", owner, name, expected, actual)
		}
	}
	for _, stmt := range stmts {
		switch s := unwrapExport(stmt).(type) {
		case *ast.ClassStatement:
			for _, member := range s.Members {
				if fn, ok := member.(*ast.FunctionStatement); ok && !fn.Static && fn.Name != nil {
					check(s.Name.Value, fn.Token, fn.Name.Value, fn.ReturnType)
				}
			}
		case *ast.EnumStatement:
			for _, fn := range s.Methods {
				if fn.Name != nil {
					check(s.Name.Value, fn.Token, fn.Name.Value, fn.ReturnType)
				}
			}
		case *ast.InterfaceStatement:
			for _, fn := range s.Defaults {
				if !fn.Static && fn.Name != nil {
					check(s.Name.Value, fn.Token, fn.Name.Value, fn.ReturnType)
				}
			}
			for _, sig := range s.Methods {
				if sig.Name != nil {
					check(s.Name.Value, sig.Token, sig.Name.Value, sig.ReturnType)
				}
			}
		}
	}
}

func (a *Analyzer) validateTopLevelOverloads() {
	for name, methods := range a.functions {
		a.validateOverloadSet("function "+name, methods)
	}
}

func (a *Analyzer) validateClassOverloads() {
	for _, class := range a.classes {
		for name, methods := range class.methods {
			a.validateOverloadSet("method "+class.name+"."+name, methods)
		}
	}
}

func (a *Analyzer) validateInterfaceOverloads() {
	for _, iface := range a.interfaces {
		for name, methods := range iface.methods {
			a.validateOverloadSet("interface method "+iface.name+"."+name, methods)
		}
	}
}

func (a *Analyzer) validateOverloadSet(label string, methods []methodInfo) {
	seen := map[string]bool{}
	for _, method := range methods {
		key := method.identityKey()
		if seen[key] {
			a.errorAt(method.pos, "duplicate overload for %s with signature %s", label, method.signatureKey())
			continue
		}
		seen[key] = true
	}
}

func (a *Analyzer) validateInterfaceImplementations() {
	for _, class := range a.classes {
		for i, iface := range class.implements {
			a.checkImplements(implementer{
				kind: "class", name: class.name, pos: class.pos, iface: iface, args: clauseArgs(class.implementsArgs, i), openReturns: class.decorated,
				written: func(name string) []methodInfo { return a.classMethods(class.name, name) },
				bound:   func(name string) []methodInfo { return a.boundClassMethods(class, name) },
			})
		}
	}
	for _, enum := range a.enums {
		methods := func(name string) []methodInfo { return enum.methods[strings.ToLower(name)] }
		for i, iface := range enum.implements {
			a.checkImplements(implementer{kind: "enum", name: enum.name, pos: enum.pos, iface: iface, args: clauseArgs(enum.implementsArgs, i), written: methods, bound: methods})
		}
	}
}

func (a *Analyzer) analyzeStatement(stmt ast.Statement, fn *ast.FunctionStatement) {
	switch stmt := stmt.(type) {
	case *ast.TypeAliasStatement:
		return
	case *ast.DeclarationStatement:
		a.analyzeDeclaration(stmt)
	case *ast.DestructuringStatement:
		a.analyzeExpression(stmt.Value)
		for _, name := range stmt.Names {
			if stmt.Define {
				a.declare(name.Value, typeInfo{constant: stmt.Const})
			} else {
				a.checkBindingNotDestroyed(name)
				if !a.checkNotConstant(name) {
					a.checkImportedNameWrite(name)
				}
			}
		}
		if !stmt.Define {
			a.checkDestructuredWrites(stmt.Names, stmt.Keys, stmt.IsList, stmt.Value)
			for _, name := range stmt.Names {
				a.revertNarrowing(name.Value)
			}
		}
	case *ast.ImportStatement:
		if len(a.scopes) > 1 {
			a.declare(stmt.ModuleName(), typeInfo{imported: true})
		}
	case *ast.FromImportStatement:
		if len(a.scopes) > 1 {
			for _, item := range stmt.Names {
				if local := item.Local(); local != "" {
					binding := typeInfo{imported: true}
					if item.Name != nil {
						binding.importedMember = strings.Join(stmt.Path, ".") + "." + item.Name.Value
					}
					if item.Name != nil && native.IsNativeType(strings.Join(stmt.Path, "."), item.Name.Value) {
						binding.importedNative = strings.Join(stmt.Path, ".") + "." + item.Name.Value
					}
					a.declare(local, binding)
				}
			}
		}
	case *ast.ExpressionStatement:
		a.analyzeExpression(stmt.Expression)
		a.checkDiscardedWaitTask(stmt.Expression)
	case *ast.ExportStatement:
		a.analyzeStatement(stmt.Statement, fn)
	case *ast.FunctionStatement:
		a.checkNestedDecoratorReferences(stmt, fn)
		// Block-local functions cannot be reassigned, matching the evaluator.
		a.declare(stmt.Name.Value, typeInfo{name: "func", known: true, functionDeclaration: stmt, constant: len(a.scopes) > 1})
		popTypeParams := a.pushTypeParams(stmt.Generics)
		defer popTypeParams()
		defer a.pushTypeParamFunction(stmt)()
		a.pushScope()
		for _, param := range stmt.Parameters {
			if param.Default != nil {
				a.checkAssignableBranches(param.Type, param.Default, fmt.Sprintf("cannot use %%s default for %s parameter %s", param.Type.String(), param.Name.Value))
				a.analyzeExpression(param.Default)
				a.recordSlotHints(a.typeInfoFromRef(param.Type), param.Default)
			}
			/* Parameter names are scoped to one function body and
			 * tend to use common labels like `args`, `path`, `io`
			 * intentionally. The shadowing diagnostic for those
			 * would create more noise than signal - reserved for
			 * top-level / class-level declarations where the
			 * confusion is more likely (`let errors = [...]`
			 * followed by `errors.push(...)`). */
			a.declare(param.Name.Value, a.parameterBindingType(param))
		}
		a.analyzeBody(stmt.Body, stmt)
		a.popScope()
	case *ast.ReturnStatement:
		a.analyzeReturn(stmt, fn)
	case *ast.YieldStatement:
		if stmt.Value != nil {
			a.analyzeExpression(stmt.Value)
			if elem := ast.GeneratorElementType(fnReturnType(fn)); elem != nil {
				a.validateCallExpression(stmt.Value, a.typeInfoFromRef(elem))
				a.checkAssignableBranches(elem, stmt.Value, fmt.Sprintf("cannot yield %%s from %s yielding %s", fn.Name.Value, elem.String()))
			}
		}
	case *ast.SimpleStatement:
		if stmt.Value != nil {
			a.analyzeExpression(stmt.Value)
		}
	case *ast.InitStatement:
		a.analyzeBlock(stmt.Body, fn)
	case *ast.IfStatement:
		a.analyzeExpression(stmt.Condition)
		a.checkBoolCondition(stmt.Condition, stmt.Token, conditionMessage, false)
		consequenceNarrowing, alternativeNarrowing := a.narrowingsForCondition(stmt.Condition)
		a.analyzeBlockWithNarrowing(stmt.Consequence, fn, consequenceNarrowing)
		for _, elseif := range stmt.ElseIfs {
			a.analyzeExpression(elseif.Condition)
			a.checkBoolCondition(elseif.Condition, stmt.Token, conditionMessage, false)
			elseifCons, _ := a.narrowingsForCondition(elseif.Condition)
			a.analyzeBlockWithNarrowing(elseif.Body, fn, elseifCons)
		}
		a.analyzeBlockWithNarrowing(stmt.Alternative, fn, alternativeNarrowing)
	case *ast.WhileStatement:
		a.revertNarrowingsAssignedIn(stmt.Condition, stmt.Body)
		a.analyzeExpression(stmt.Condition)
		a.checkBoolCondition(stmt.Condition, stmt.Token, conditionMessage, false)
		consequenceNarrowing, _ := a.narrowingsForCondition(stmt.Condition)
		a.analyzeBlockWithNarrowing(stmt.Body, fn, consequenceNarrowing)
	case *ast.ForStatement:
		a.revertNarrowingsAssignedIn(stmt.Condition, stmt.Update, stmt.Body)
		if a.exprTypes != nil {
			a.recordForBody(stmt, fn)
			break
		}
		if stmt.Init != nil {
			a.analyzeStatement(stmt.Init, fn)
		}
		a.checkForInBinder(stmt)
		a.analyzeExpression(stmt.Iterable)
		a.analyzeExpression(stmt.Step)
		a.analyzeExpression(stmt.Condition)
		a.checkBoolCondition(stmt.Condition, stmt.Token, conditionMessage, false)
		if stmt.Update != nil {
			a.analyzeStatement(stmt.Update, fn)
		}
		names := stmt.VarNames
		if stmt.VarName != nil {
			names = []*ast.Identifier{stmt.VarName}
		}
		elements := a.loopVariableTypes(stmt.Iterable, len(names))
		// for-in loop variables shadow outer names in the body.
		a.pushScope()
		for i, name := range names {
			if name == nil {
				continue
			}
			var t typeInfo
			if i < len(elements) {
				t = a.asLoopVariable(name.Value, elements[i], stmt.Body)
			}
			if stmt.VarType != nil {
				t = a.typeInfoFromRef(stmt.VarType)
				t.tagged = true
			}
			a.declare(name.Value, t)
		}
		a.analyzeBlock(stmt.Body, fn)
		a.popScope()
	case *ast.TryStatement:
		a.analyzeBlock(stmt.Body, fn)
		for _, catch := range stmt.Catches {
			a.pushScope()
			if catch.Name != nil {
				a.declare(catch.Name.Value, typeInfo{})
			}
			a.analyzeBlock(catch.Body, fn)
			a.popScope()
		}
		a.analyzeBlock(stmt.Finally, fn)
	case *ast.MatchStatement:
		a.analyzeExpression(stmt.Expr)
		a.checkMatchExhaustiveness(stmt.Expr, stmt.Cases, stmt.Token)
		for i := range stmt.Cases {
			a.analyzeMatchCase(&stmt.Cases[i], fn)
		}
	case *ast.ClassStatement:
		a.checkQualifiedTypeImported(stmt.Extends)
		for _, iface := range stmt.Implements {
			a.checkQualifiedTypeImported(iface)
		}
		a.declare(stmt.Name.Value, typeInfo{name: stmt.Name.Value, known: true, classValue: true})
		a.checkInterfaceFieldConflicts(stmt)
		a.analyzeClassMembers(stmt)
	case *ast.InterfaceStatement:
		for _, parent := range stmt.Parents {
			a.checkQualifiedTypeImported(parent)
		}
		a.declare(stmt.Name.Value, typeInfo{name: stmt.Name.Value, known: true})
		a.analyzeInterfaceDefaults(stmt)
	case *ast.EnumStatement:
		for _, iface := range stmt.Implements {
			a.checkQualifiedTypeImported(iface)
		}
		a.declare(stmt.Name.Value, typeInfo{name: stmt.Name.Value, known: true})
		a.analyzeEnumMembers(stmt)
	case *ast.WithStatement:
		a.analyzeExpression(stmt.Value)
		a.pushScope()
		if stmt.Name != nil {
			a.declare(stmt.Name.Value, typeInfo{})
		}
		a.analyzeBlock(stmt.Body, fn)
		a.popScope()
	case *ast.SelectStatement:
		for _, sc := range stmt.Cases {
			a.analyzeExpression(sc.Channel)
			a.analyzeExpression(sc.Value)
			a.pushScope()
			if sc.Binding != "" {
				a.declare(sc.Binding, typeInfo{})
			}
			a.analyzeBlock(sc.Body, fn)
			a.popScope()
		}
		a.analyzeBlock(stmt.Default, fn)
	case *ast.DelStatement:
		if stmt.Target == nil {
			return
		}
		info, ok := a.lookup(stmt.Target.Value)
		if !ok {
			a.errorAt(stmt.Target.Token, "del: unknown identifier %q", stmt.Target.Value)
			return
		}
		if a.isDeclarationName(stmt.Target.Value, info) {
			a.errorAt(stmt.Target.Token, "cannot del %q: del operates on variables, not declarations", stmt.Target.Value)
			return
		}
		a.markBindingDestroyed(stmt.Target.Value)
	}
}

func (a *Analyzer) analyzeInterfaceDefaults(stmt *ast.InterfaceStatement) {
	popTypeParams := a.pushTypeParams(stmt.Generics)
	defer popTypeParams()
	for _, field := range stmt.Fields {
		a.analyzeExpression(field.Value)
	}
	for _, method := range stmt.Defaults {
		a.analyzeMethod(stmt.Name.Value, method)
	}
}

func (a *Analyzer) analyzeExpressionWithNarrowing(expr ast.Expression, narrowing map[string]typeInfo) {
	if expr == nil {
		return
	}
	a.withNarrowing(narrowing, func() { a.analyzeExpression(expr) })
}

func (a *Analyzer) withNarrowing(narrowing map[string]typeInfo, check func()) {
	a.pushScope()
	defer a.popScope()
	for name, typ := range narrowing {
		a.declareNarrowed(name, typ)
	}
	check()
}

// analyzeComprehension scopes each clause's loop variables over the later clauses and the bodies.
func (a *Analyzer) analyzeComprehension(clauses []ast.ComprehensionClause, bodies ...ast.Expression) {
	a.pushScope()
	defer a.popScope()
	for _, clause := range clauses {
		switch c := clause.(type) {
		case *ast.ComprehensionFor:
			a.analyzeExpression(c.Iterable)
			names := c.VarNames
			if c.VarName != nil {
				names = []*ast.Identifier{c.VarName}
			}
			var t typeInfo
			if c.VarType != nil {
				t = a.typeInfoFromRef(c.VarType)
			}
			for _, name := range names {
				if name != nil {
					a.declare(name.Value, t)
				}
			}
		case *ast.ComprehensionIf:
			a.analyzeExpression(c.Filter)
			a.checkBoolCondition(c.Filter, c.Token, conditionMessage, false)
		}
	}
	for _, body := range bodies {
		a.analyzeExpression(body)
	}
}

// analyzeMatchCase binds a typed case name over its guard and arm; fn is nil for a match expression.
func (a *Analyzer) analyzeMatchCase(mc *ast.MatchCase, fn *ast.FunctionStatement) {
	a.pushScope()
	defer a.popScope()
	if mc.Name != nil {
		var t typeInfo
		if mc.Type != nil {
			t = a.typeInfoFromRef(mc.Type)
		}
		a.declare(mc.Name.Value, t)
	}
	if mc.EnumVariant != nil {
		for _, param := range mc.EnumVariant.Params {
			if param.Name != nil {
				a.declare(param.Name.Value, typeInfo{})
			}
		}
	}
	if mc.ListPattern != nil {
		for _, binding := range mc.ListPattern.Bindings {
			if binding.Name != nil {
				a.declare(binding.Name.Value, typeInfo{})
			}
		}
	}
	a.analyzeExpression(mc.Guard)
	a.analyzeExpression(mc.Value)
	if mc.Body != nil {
		a.analyzeBlock(mc.Body, fn)
	}
}

// analyzeFunctionLiteral checks a closure body like a named function body.
type pendingLocal struct {
	name         string
	typ          typeInfo
	literalDepth int
}

func (a *Analyzer) analyzeFunctionLiteral(lit *ast.FunctionLiteral) {
	fn := &ast.FunctionStatement{Token: lit.Token, Async: lit.Async, Name: &ast.Identifier{Token: lit.Token, Value: "<closure>"},
		Parameters: lit.Parameters, ReturnType: lit.ReturnType, Body: lit.Body}
	a.pushScope()
	defer a.popScope()
	for _, pending := range a.pendingLocals {
		if pending.literalDepth == a.literalDepth {
			a.declare(pending.name, pending.typ)
		}
	}
	a.literalDepth++
	defer func() { a.literalDepth-- }()
	for _, param := range lit.Parameters {
		if param.Default != nil {
			a.checkAssignableBranches(param.Type, param.Default, fmt.Sprintf("cannot use %%s default for %s parameter %s", param.Type.String(), param.Name.Value))
			a.analyzeExpression(param.Default)
			a.recordSlotHints(a.typeInfoFromRef(param.Type), param.Default)
		}
		a.declare(param.Name.Value, a.parameterBindingType(param))
	}
	a.analyzeBody(lit.Body, fn)
}

type destroyedBinding struct {
	scope int
	name  string
}

// analyzeBody analyses a function's body; what it dels of the surrounding scopes is gone when it runs, not where it is written.
func (a *Analyzer) analyzeBody(body *ast.BlockStatement, fn *ast.FunctionStatement) {
	outside, before := len(a.scopes)-1, len(a.destroyed)
	a.analyzeBlock(body, fn)
	for _, binding := range a.destroyed[before:] {
		if binding.scope < outside {
			entry := a.scopes[binding.scope][binding.name]
			entry.destroyed = false
			a.scopes[binding.scope][binding.name] = entry
		}
	}
	a.destroyed = a.destroyed[:before]
}

func (a *Analyzer) analyzeBlock(block *ast.BlockStatement, fn *ast.FunctionStatement) {
	a.analyzeBlockWithNarrowing(block, fn, nil)
}

func (a *Analyzer) analyzeBlockWithNarrowing(block *ast.BlockStatement, fn *ast.FunctionStatement, narrowing map[string]typeInfo) {
	if block == nil {
		return
	}
	a.pushScope()
	defer a.popScope()
	for name, typ := range narrowing {
		a.declareNarrowed(name, typ)
	}
	a.declareBlockFunctions(block)
	for _, stmt := range block.Statements {
		a.analyzeStatement(stmt, fn)
		// Guard-pattern narrowing: if (x == null) { return/throw/... } narrows x to
		// non-null for all subsequent statements in this block.
		if ifStmt, ok := stmt.(*ast.IfStatement); ok && len(ifStmt.ElseIfs) == 0 && ifStmt.Alternative == nil {
			if a.blockAlwaysExits(ifStmt.Consequence) {
				_, altNarrowing := a.narrowingsForCondition(ifStmt.Condition)
				for name, typ := range altNarrowing {
					a.declareNarrowed(name, typ)
				}
			}
		}
	}
}

// declareBlockFunctions makes a block's nested functions visible to sibling and closure bodies declared before them.
func (a *Analyzer) declareBlockFunctions(block *ast.BlockStatement) {
	if len(block.FunctionNames()) == 0 {
		return
	}
	scope := a.scopes[len(a.scopes)-1]
	sets := map[string][]*ast.FunctionStatement{}
	for _, stmt := range block.Statements {
		if fn, ok := stmt.(*ast.FunctionStatement); ok && !fn.Static && fn.Name != nil {
			sets[fn.Name.Value] = append(sets[fn.Name.Value], fn)
			if _, exists := scope[fn.Name.Value]; !exists {
				a.declare(fn.Name.Value, typeInfo{name: "func", known: true, functionDeclaration: fn, constant: len(a.scopes) > 1})
			}
		}
	}
	if a.nestedFunctionSets == nil {
		a.nestedFunctionSets = map[*ast.FunctionStatement][]*ast.FunctionStatement{}
	}
	for _, set := range sets {
		for _, fn := range set {
			a.nestedFunctionSets[fn] = set
		}
	}
}

// checkNestedFunctionCall checks a call to a block-local function, which the compiler dispatches dynamically.
func (a *Analyzer) checkNestedFunctionCall(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	var decl *ast.FunctionStatement
	for i := len(a.scopes) - 1; i > 0; i-- {
		if bound, found := a.scopes[i][ident.Value]; found {
			decl = bound.functionDeclaration
			break
		}
	}
	set, ok := a.nestedFunctionSets[decl]
	if decl == nil || !ok {
		return
	}
	sigs := make([]MethodSignature, 0, len(set))
	for _, fn := range set {
		if len(fn.Decorators) > 0 {
			return
		}
		sigs = append(sigs, methodSignatureFromFunc(fn))
	}
	a.checkCallAgainstSignatures(call, ident.Token, ident.Value, sigs)
}

// checkInterfaceFieldConflicts applies the duplicate-field rule across the class's same-module interface chains.
func (a *Analyzer) checkInterfaceFieldConflicts(stmt *ast.ClassStatement) {
	defer a.pushTypeParams(stmt.Generics)()
	own := map[string]bool{}
	for _, member := range stmt.Members {
		if decl, ok := member.(*ast.DeclarationStatement); ok && decl.Name != nil && !strings.HasPrefix(decl.Kind, "static") {
			own[strings.ToLower(decl.Name.Value)] = true
		}
	}
	sources := map[string]runtime.InterfaceFieldSource{}
	refs := map[string]*ast.TypeRef{}
	visited := map[string]bool{}
	entered := map[string]bool{}
	var walk func(name string, args []*ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments) bool
	walk = func(name string, args []*ast.TypeRef, ownerParams []string, outer runtime.InterfaceArguments) bool {
		info, ok := a.interfaces[name]
		if !ok || entered[name] {
			return true
		}
		clause := make([]string, len(args))
		for i, arg := range args {
			clause[i] = arg.String()
		}
		bound := outer.Bind(info.typeParams, clause, clause, ownerParams)
		use := name + "<" + bound.Key(info.typeParams)
		if visited[use] {
			return true
		}
		visited[use], entered[name] = true, true
		defer delete(entered, name)
		for _, field := range info.fields {
			key := strings.ToLower(field.name)
			if own[key] {
				continue
			}
			typ, changed := runtime.BindTypeRef(field.typ, bound.Check)
			source := runtime.InterfaceFieldSource{Interface: info.name, Type: typ.String(), Check: a.expandAliases(typ).String(), Bound: changed}
			if prev, seen := sources[key]; seen {
				certain := !prev.Bound && !changed || a.namedHere(refs[key]) && a.namedHere(typ)
				if certain && !prev.Agrees(source) {
					a.errorAt(stmt.Token, "class %s inherits field %s from %s (%s) and %s (%s) with conflicting types", stmt.Name.Value, field.name, prev.Interface, prev.Type, source.Interface, source.Type)
					return false
				}
				continue
			}
			sources[key], refs[key] = source, typ
		}
		for i, parent := range info.parents {
			if !walk(parent, info.parentArgs[i], info.typeParams, bound) {
				return false
			}
		}
		return true
	}
	for _, iface := range stmt.Implements {
		name, args := a.supertype(iface)
		if !walk(name, args, nil, runtime.InterfaceArguments{}) {
			return
		}
	}
}

func (a *Analyzer) analyzeMethod(owner string, method *ast.FunctionStatement) {
	defer a.pushTypeParams(method.Generics)()
	a.pushScope()
	defer a.popScope()
	if !method.Static {
		a.declare("this", typeInfo{name: owner, known: true})
	}
	for _, param := range method.Parameters {
		if param.Default != nil {
			a.checkAssignableBranches(param.Type, param.Default, fmt.Sprintf("cannot use %%s default for %s parameter %s", param.Type.String(), param.Name.Value))
			a.analyzeExpression(param.Default)
			a.recordSlotHints(a.typeInfoFromRef(param.Type), param.Default)
		}
		a.declare(param.Name.Value, a.parameterBindingType(param))
	}
	a.analyzeBody(method.Body, method)
}

func (a *Analyzer) analyzeClassMembers(stmt *ast.ClassStatement) {
	popTypeParams := a.pushTypeParams(stmt.Generics)
	defer popTypeParams()
	members := stmt.Members
	if stmt.Destructor != nil {
		members = append(append([]ast.Statement{}, members...), stmt.Destructor)
	}
	for _, member := range members {
		if field, isField := member.(*ast.DeclarationStatement); isField {
			a.analyzeExpression(field.Value)
			if field.Type != nil {
				a.recordSlotHints(a.typeInfoFromRef(field.Type), field.Value)
			}
			a.checkFieldInitialiser(stmt.Name.Value, field)
			continue
		}
		method, ok := member.(*ast.FunctionStatement)
		if !ok {
			a.refuseClassMember(stmt.Name.Value, member)
			continue
		}
		a.analyzeMethod(stmt.Name.Value, method)
	}
}

// refuseClassMember is check-only, so that run keeps reporting the member when the class is defined.
func (a *Analyzer) refuseClassMember(className string, member ast.Statement) {
	if !a.methodChecks {
		return
	}
	a.errorAt(statementToken(member), "class %s may contain only fields and methods", className)
}

// checkFieldInitialiser reports an initialiser that cannot fit its field; check-only, so run keeps reporting it at initialisation.
func (a *Analyzer) checkFieldInitialiser(className string, field *ast.DeclarationStatement) {
	if !a.methodChecks || field.Type == nil || field.Value == nil || field.Name == nil || refNamesTypeParam(field.Type, a.typeParamScope) {
		return
	}
	if alias, isAlias := a.aliases[strings.ToLower(field.Type.Name)]; (isAlias && !alias.known) || !a.typeInfoFromRef(field.Type).known {
		return
	}
	a.checkFieldValue(field.Type, field.Value, className, field.Name)
}

func refNamesTypeParam(ref *ast.TypeRef, scope map[string]int) bool {
	if ref == nil {
		return false
	}
	if scope[ref.Name] > 0 {
		return true
	}
	for _, arg := range ref.NestedTypes() {
		if refNamesTypeParam(arg, scope) {
			return true
		}
	}
	return refNamesTypeParam(ref.Left, scope) || refNamesTypeParam(ref.Right, scope)
}

func (a *Analyzer) analyzeEnumMembers(stmt *ast.EnumStatement) {
	a.validateBackedEnum(stmt)
	for _, method := range stmt.Methods {
		switch strings.ToLower(method.Name.Value) {
		case "variant", "fields", "value":
			if strings.EqualFold(method.Name.Value, "value") && stmt.BackingType == nil {
				break
			}
			a.errorAt(method.Name.Token, "enum %s method %q collides with a built-in variant accessor", stmt.Name.Value, method.Name.Value)
		}
		a.analyzeMethod(stmt.Name.Value, method)
	}
}

func (a *Analyzer) validateBackedEnum(stmt *ast.EnumStatement) {
	backed := stmt.BackingType != nil
	if backed {
		switch stmt.BackingType.Name {
		case "string", "int":
		default:
			a.errorAt(stmt.BackingType.Token, "enum %s backing type must be string or int, got %s", stmt.Name.Value, stmt.BackingType.Name)
		}
	}
	seen := map[string]token.Token{}
	for _, variant := range stmt.Variants {
		if variant.Name == nil {
			continue
		}
		if len(variant.FieldTypes) > 0 && variant.BackingValue != nil {
			a.errorAt(variant.Name.Token, "enum variant %s.%s cannot have both associated data and a backing value", stmt.Name.Value, variant.Name.Value)
		}
		if backed && variant.BackingValue == nil {
			a.errorAt(variant.Name.Token, "backed enum %s requires a backing value for %s", stmt.Name.Value, variant.Name.Value)
			continue
		}
		if !backed && variant.BackingValue != nil {
			a.errorAt(variant.Name.Token, "enum %s has a backing value for %s but no backing type", stmt.Name.Value, variant.Name.Value)
			continue
		}
		if !backed || variant.BackingValue == nil {
			continue
		}
		typ, key, ok := enumBackingLiteralInfo(variant.BackingValue)
		if !ok {
			a.errorAt(tokenOfExpression(variant.BackingValue), "enum backing value must be a string or int literal")
			continue
		}
		if typ != stmt.BackingType.Name {
			a.errorAt(tokenOfExpression(variant.BackingValue), "enum %s backing value for %s must be %s, got %s", stmt.Name.Value, variant.Name.Value, stmt.BackingType.Name, typ)
			continue
		}
		if first, exists := seen[key]; exists {
			a.errorAt(tokenOfExpression(variant.BackingValue), "enum %s backing value %s is already used at line %d:%d", stmt.Name.Value, key, first.Line, first.Column)
			continue
		}
		seen[key] = tokenOfExpression(variant.BackingValue)
	}
}

func enumBackingLiteralInfo(expr ast.Expression) (string, string, bool) {
	switch lit := expr.(type) {
	case *ast.StringLiteral:
		return "string", "string:" + lit.Value, true
	case *ast.IntegerLiteral:
		value, err := ast.ParseIntLiteral(lit.Value)
		if err != nil {
			return "", "", false
		}
		return "int", "int:" + value.String(), true
	case *ast.PrefixExpression:
		if lit.Operator == "-" {
			if intLit, ok := lit.Right.(*ast.IntegerLiteral); ok {
				value, err := ast.ParseIntLiteral("-" + intLit.Value)
				if err != nil {
					return "", "", false
				}
				return "int", "int:" + value.String(), true
			}
		}
	}
	return "", "", false
}

func (a *Analyzer) analyzeDeclaration(stmt *ast.DeclarationStatement) {
	a.checkAnnotationConstructorCall(stmt)
	var declared typeInfo
	if stmt.Type != nil {
		declared = a.typeInfoFromRef(stmt.Type)
		declared.explicit = true
		declared.tagged = true
		declared.certain = a.constructedHere(stmt, declared)
	} else if stmt.Value != nil {
		declared = a.expressionTypeName(stmt.Value)
		declared.untypedLet = true
		if !declared.known && !a.reassignedNames[stmt.Name.Value] {
			_, element := stmt.Value.(*ast.IndexExpression)
			if result := a.receiverTypeName(stmt.Value); result.known && !(element && a.instanceofOperand(stmt.Name)) {
				declared.callResult = &result
			}
		}
		if a.methodChecks && !a.reassignedNames[stmt.Name.Value] {
			if result, ok := a.certainReceiver(stmt.Value); ok {
				declared.certain = &result
			}
			if container, ok := a.elementContainer(stmt.Value); ok {
				declared.elements = &container
			}
		}
	}
	if (stmt.Type == nil || isBareFuncType(stmt.Type)) && stmt.Value != nil && !a.reassignedNames[stmt.Name.Value] {
		declared.boundMethod = a.methodValueTarget(stmt.Value)
	}
	declared.constant = stmt.Kind == "const"
	// Declared after the initializer, which sees the outer binding as at run time; bound even when untyped so del resolves it.
	defer a.declare(stmt.Name.Value, declared)
	if stmt.Value != nil {
		a.pendingLocals = append(a.pendingLocals, pendingLocal{name: stmt.Name.Value, typ: declared, literalDepth: a.literalDepth})
		a.analyzeExpression(stmt.Value)
		a.pendingLocals = a.pendingLocals[:len(a.pendingLocals)-1]
		if stmt.Type != nil {
			a.recordSlotHints(declared, stmt.Value)
		}
	}
	if stmt.Type == nil || stmt.Value == nil {
		return
	}
	before := len(a.diagnostics)
	a.validateCallExpression(stmt.Value, declared)
	a.validateContainerLiteral(declared, stmt.Value, stmt.Name.Value)
	a.checkAssignableBranches(stmt.Type, stmt.Value, fmt.Sprintf("cannot assign %%s to %s %s", stmt.Type.String(), stmt.Name.Value))
	a.checkCallResultInto(declared, stmt.Value, false, fmt.Sprintf("cannot assign %%s to %s %s", stmt.Type.String(), stmt.Name.Value))
	if len(a.diagnostics) == before && len(declared.union) == 0 {
		a.checkLocalCallPartialFit(declared, stmt.Value, fmt.Sprintf("cannot assign %%s to %s %s", stmt.Type.String(), stmt.Name.Value))
	}
}

// ambientErrorClasses are the built-in error types every program may
// reference without declaring them (mirrors the engine's
// isBuiltinErrorClass).
var ambientErrorClasses = func() map[string]struct{} {
	classes := map[string]struct{}{}
	for _, name := range runtime.BuiltinErrorClassNames() {
		classes[name] = struct{}{}
	}
	return classes
}()

// IsAmbientTypeName reports whether name is a primitive, pseudo-type,
// ambient error class, or ambient native type - known without any
// declaration or import.
func IsAmbientTypeName(name string) bool {
	if ast.IsBuiltinTypeName(name) {
		return true
	}
	if _, ok := ambientErrorClasses[name]; ok {
		return true
	}
	return isAmbientNativeTypeName(name)
}

func (a *Analyzer) isKnownTypeName(name string) bool {
	if name == "" {
		return true
	}
	if ast.IsBuiltinTypeName(name) {
		return true
	}
	if _, ok := ambientErrorClasses[name]; ok {
		return true
	}
	if isAmbientNativeTypeName(name) {
		return true
	}
	if a.typeParamScope[name] > 0 {
		return true
	}
	if _, ok := a.aliases[strings.ToLower(name)]; ok {
		return true
	}
	if _, ok := a.classes[name]; ok {
		return true
	}
	if _, ok := a.interfaces[name]; ok {
		return true
	}
	if _, ok := a.enums[name]; ok {
		return true
	}
	if a.importedNames[name] || a.scopedImports[name] > 0 {
		return true
	}
	if _, ok := a.lookup(name); ok {
		return true
	}
	return false
}

// checkTypeRefExists recursively flags any bare type name in an
// annotation that resolves to no known type. Module-qualified names
// (containing a dot) are validated by the cross-module check layer.
// checkForInBinder enforces a present for-in loop-variable type like a typed declaration.
func (a *Analyzer) checkForInBinder(stmt *ast.ForStatement) {
	if stmt.VarType == nil {
		return
	}
	a.checkTypeRefExists(stmt.VarType, "for-in loop variable")
	if stmt.Iterable == nil || stmt.VarType.Name == "" || !a.isKnownTypeName(stmt.VarType.Name) {
		return
	}
	declared := a.typeInfoFromRef(stmt.VarType)
	names := stmt.VarNames
	if stmt.VarName != nil {
		names = []*ast.Identifier{stmt.VarName}
	}
	binds := a.forInBindingTypes(stmt.Iterable, len(names))
	for i, name := range names {
		if name == nil || i >= len(binds) {
			continue
		}
		if binds[i].known && binds[i].name != "" && a.writeRejected(declared, nil, binds[i]) {
			a.errorAt(stmt.VarType.Token, "cannot assign %s to %s %s", binds[i].display(), stmt.VarType.String(), name.Value)
		}
	}
}

func (a *Analyzer) checkTypeRefExists(ref *ast.TypeRef, context string) {
	if ref == nil {
		return
	}
	if ref.Operator != "" {
		a.checkTypeRefExists(ref.Left, context)
		a.checkTypeRefExists(ref.Right, context)
		return
	}
	for _, arg := range ref.Arguments {
		a.checkTypeRefExists(arg, context)
	}
	for _, part := range ref.SignatureTypes() {
		a.checkTypeRefExists(part, context)
	}
	name := ref.Name
	if name == "" || strings.Contains(name, ".") {
		return
	}
	if a.isKnownTypeName(name) {
		return
	}
	a.errorAt(ref.Token, "unknown type %q in %s", name, context)
}

// validateGenericConstraints flags unknown type names in constraint
// clauses (<T implements Nope>), called with the params already pushed.
func (a *Analyzer) validateGenericConstraints(generics []*ast.TypeParam) {
	for _, g := range generics {
		if g == nil || g.Constraint == nil {
			continue
		}
		name := "type parameter"
		if g.Name != nil {
			name = "constraint of type parameter " + g.Name.Value
		}
		a.checkTypeRefExists(g.Constraint, name)
	}
}

// pushTypeParams adds generic type-param names to scope and returns a
// function that removes them.
func (a *Analyzer) pushTypeParams(generics []*ast.TypeParam) func() {
	for _, g := range generics {
		if g.Name != nil {
			a.typeParamScope[g.Name.Value]++
			a.typeParamBounds[g.Name.Value] = append(a.typeParamBounds[g.Name.Value], a.typeInfoFromRef(g.Constraint))
		}
	}
	return func() {
		for _, g := range generics {
			if g.Name != nil {
				a.typeParamScope[g.Name.Value]--
				bounds := a.typeParamBounds[g.Name.Value]
				a.typeParamBounds[g.Name.Value] = bounds[:len(bounds)-1]
			}
		}
	}
}

// Declare exposes the analyzer's binding-registration so REPL sessions
// can re-seed bindings from prior prompts before analyzing a new one.
// typeName is wrapped in a minimal typeInfo; nullable and generic
// arguments are not preserved across prompt boundaries.
func (a *Analyzer) Declare(name, typeName string) {
	if name == "" {
		return
	}
	a.declare(name, typeInfo{name: typeName, known: true})
}

// validateContainerLiteral validates that the elements of a list/dict/set
// literal match the declared generic element type. For nested literals, the
// check recurses (e.g. `list<list<int>>` validates each inner list as
// `list<int>`). The function is a no-op when the declared type is not a
// generic collection or when no value is provided.
func (a *Analyzer) validateContainerLiteral(declared typeInfo, value ast.Expression, name string) {
	if !declared.known || len(declared.args) == 0 {
		return
	}
	switch declared.name {
	case "list", "set":
		var elements []ast.Expression
		switch lit := value.(type) {
		case *ast.ListLiteral:
			elements = lit.Elements
		case *ast.SetLiteral:
			elements = lit.Elements
		default:
			return
		}
		elemType := declared.args[0]
		for _, element := range elements {
			a.checkElementAgainstType(elemType, element, fmt.Sprintf("cannot use %s as %s element of %s %s", a.expressionTypeName(element).display(), elemType.display(), declared.name, name))
			a.validateContainerLiteral(elemType, element, name)
		}
	case "dict":
		lit, ok := value.(*ast.DictLiteral)
		if !ok {
			return
		}
		if len(declared.args) < 2 {
			return
		}
		keyType := declared.args[0]
		valueType := declared.args[1]
		for _, entry := range lit.Entries {
			if entry.Spread {
				a.checkElementAgainstType(declared, entry.Value, fmt.Sprintf("cannot spread %s into %s %s", a.expressionTypeName(entry.Value).display(), declared.display(), name))
				continue
			}
			a.checkElementAgainstType(keyType, entry.Key, fmt.Sprintf("cannot use %s as %s key of dict %s", a.expressionTypeName(entry.Key).display(), keyType.display(), name))
			a.checkElementAgainstType(valueType, entry.Value, fmt.Sprintf("cannot use %s as %s value of dict %s", a.expressionTypeName(entry.Value).display(), valueType.display(), name))
			a.validateContainerLiteral(valueType, entry.Value, name)
		}
	}
}

// typeValueReceiver reports a `.type` result or an unshadowed built-in type name; string and bytes name static namespaces instead.
func (a *Analyzer) typeValueReceiver(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.SelectorExpression:
		return expr.Name != nil && expr.Name.Value == "type" && !expr.Optional && a.lacksTypeField(expr.Object)
	case *ast.Identifier:
		if expr.Value == "string" || expr.Value == "bytes" || !runtime.IsBuiltinTypeName(strings.ToLower(expr.Value)) {
			return false
		}
		_, shadowed := a.lookup(expr.Value)
		return !shadowed && a.typeParamScope[expr.Value] == 0
	}
	return false
}

// checkTypeValueMemberRead flags reading a member other than .type from a built-in type name or a typeof, reflect.typeOf or .type result.
func (a *Analyzer) checkTypeValueMemberRead(selector *ast.SelectorExpression) {
	if !a.methodChecks || selector.Name == nil || selector.Optional || selector.Name.Value == "type" {
		return
	}
	if ident, isIdent := selector.Object.(*ast.Identifier); isIdent && a.typeValueReceiver(ident) {
		a.errorAt(selector.Name.Token, "%s has no exported member %s", strings.ToLower(ident.Value), selector.Name.Value)
		return
	}
	recv := a.expressionTypeName(selector.Object)
	if (!recv.known && (a.nativeCallReturnsType(selector.Object) || a.typeValueReceiver(selector.Object))) || (recv.known && a.staticKind(recv.name) == "type") {
		a.errorAt(selector.Name.Token, "Type has no member %s", selector.Name.Value)
	}
}

// checkTypedCollectionMethodCall validates that mutation methods on typed
// collections (list<T>.push, set<T>.add, dict<K,V>.set/insert) receive
// arguments compatible with the declared element/key/value types.
// checkPrimitiveMethodCall flags `value.method(...)` when value has a
// statically known built-in type (from a literal or typed binding) that
// has no such method. Conversion helpers and unknown/any types are
// never flagged.
func (a *Analyzer) checkPrimitiveMethodCall(call *ast.CallExpression) {
	if !a.methodChecks {
		return
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional {
		return
	}
	recv := a.expressionTypeName(selector.Object)
	if (!recv.known && (a.nativeCallReturnsType(selector.Object) || a.typeValueReceiver(selector.Object))) || (recv.known && a.staticKind(recv.name) == "type") {
		a.errorAt(selector.Name.Token, "Type has no method %s", selector.Name.Value)
		return
	}
	elementsKnown := recv.known
	if !recv.known {
		if recv, ok = a.certainReceiver(selector.Object); !ok {
			if recv, ok = a.declaredMethodResult(selector.Object); !ok {
				return
			}
		}
	}
	isPrimitive, exists := primitiveMethodLookup(recv.name, selector.Name.Value)
	if !isPrimitive {
		if !elementsKnown {
			a.checkCertainObjectMethod(call, recv, selector)
		}
		return
	}
	// null has no methods, so a method missing from T fails on a ?T receiver either way.
	if exists && recv.nullable {
		return
	}
	if exists {
		a.checkPrimitiveMethodArity(call, recv.name, selector)
		if elementsKnown {
			a.checkPrimitiveCallbackArguments(call, recv, selector)
		}
		return
	}
	// native.PrimitiveMethods is the authoritative built-in method set,
	// guarded against phantoms (every entry callable) and completeness
	// drift (the tripwire test), so an unlisted method is a real typo.
	a.errorAt(selector.Name.Token, "%s has no method %s", recv.name, selector.Name.Value)
}

// checkMethodValueMethodCall flags `obj.method.name(...)`: the uncalled method is a func value, which has no methods.
func (a *Analyzer) checkMethodValueMethodCall(call *ast.CallExpression) {
	if !a.methodChecks || a.classSurface == nil {
		return
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	// Function values answer __invoke by calling themselves.
	if !ok || selector.Name == nil || selector.Optional || selector.Name.Value == "__invoke" {
		return
	}
	if inner, ok := selector.Object.(*ast.SelectorExpression); ok && isSelfReceiver(inner.Object) {
		return
	}
	target := a.methodValueTarget(selector.Object)
	if ident, ok := selector.Object.(*ast.Identifier); ok {
		if bound, found := a.lookup(ident.Value); found {
			target = bound.boundMethod
		}
	}
	if target == nil {
		return
	}
	members, resolvable := a.classSurface(target.receiver.name)
	if !resolvable || !members[strings.ToLower(target.name)] {
		return
	}
	a.errorAt(selector.Name.Token, "%s is a method value (func), which has no method %s; call it first: %s()", selector.Object.String(), selector.Name.Value, selector.Object.String())
}

func (a *Analyzer) checkPrimitiveMethodArity(call *ast.CallExpression, typeName string, selector *ast.SelectorExpression) {
	method := selector.Name.Value
	names := make([]string, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Spread || arg.Hole {
			return
		}
		if arg.Name != nil {
			names[i] = arg.Name.Value
		}
	}
	if native.HasNames(names) {
		if _, _, err := native.BindPrimitiveCall(typeName, method, native.ArgNames(names, len(names))); err != nil {
			a.errorAt(selector.Name.Token, "%s", err.Error())
		}
		return
	}
	if fits, ok := native.PrimitiveArityFits(typeName, method, len(call.Arguments)); !ok || fits {
		return
	}
	a.errorAt(selector.Name.Token, "%s.%s does not accept %d argument(s); expected %s", typeName, method, len(call.Arguments), strings.Join(native.PrimitiveCallForms(typeName, method), " or "))
}

// checkClassMethodCall flags `obj.method(...)` when obj is a typed
// instance of a resolvable class whose full hierarchy (parents +
// interfaces, across modules) has no such method or callable field.
// Only runs when a class-surface resolver is installed (the check
// command); stays silent on any uncertainty to avoid false positives.
func (a *Analyzer) checkClassMethodCall(call *ast.CallExpression) {
	if a.classSurface == nil {
		return
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	// (obj.x)(args) calls the value of obj.x, not a method.
	if !ok || selector.Name == nil || selector.Optional || selector.Parenthesized {
		return
	}
	if member, ok := a.nativeMemberReceiver(selector.Object); ok {
		if selector.Name.Value != "__invoke" {
			a.errorAt(selector.Name.Token, "%s has no method %s", member, selector.Name.Value)
		}
		return
	}
	receiverType := a.receiverTypeName(selector.Object)
	sigLookup := a.classMethodSigs
	class, imported := a.importedClassReceiver(selector.Object)
	if imported {
		receiverType, sigLookup = typeInfo{name: class, known: true}, a.staticMethodSigs
	}
	if !receiverType.known {
		return
	}
	if a.enumType != nil && (imported || namesClassItself(selector.Object, receiverType.name)) && a.enumType(receiverType.name) {
		return
	}
	members, resolvable := a.nativeClassMembers(receiverType.name)
	if !resolvable {
		members, resolvable = a.classSurface(receiverType.name)
	}
	if !resolvable {
		// An interface receiver has no class surface but its declared overloads still bind the arguments.
		if !imported && !receiverType.nullable {
			a.checkMethodCallArgs(call, selector, receiverType, sigLookup)
		}
		return
	}
	isMethod, present := members[strings.ToLower(selector.Name.Value)]
	if imported && present && !isMethod {
		return
	}
	if !present || !isMethod {
		if isSelfReceiver(selector.Object) {
			// A subclass may declare a method that shadows the field, so this is advisory.
			if present {
				a.warningAt(selector.Name.Token, "%s.%s is a field, not a method; call the value it holds with (%s)(...)", receiverType.name, selector.Name.Value, selector.String())
			} else if a.missingMemberWarnings {
				a.warningAt(selector.Name.Token, "%s has no method %s; declare it @abstract if only subclasses define it", receiverType.name, selector.Name.Value)
			}
			return
		}
		if a.testedMember(selector.Object) {
			return
		}
		if present {
			// A field holding a callable is not a method: both backends
			// throw "unknown method" for obj.field(...).
			a.errorAt(selector.Name.Token, "%s.%s is a field, not a method; call the value it holds with (%s)(...)", receiverType.name, selector.Name.Value, selector.String())
			return
		}
		a.errorAt(selector.Name.Token, "%s has no method %s", receiverType.name, selector.Name.Value)
		return
	}
	if !receiverType.nullable {
		a.checkMethodCallArgs(call, selector, receiverType, sigLookup)
	}
}

// checkCertainObjectMethod flags a method missing from an object only certainReceiver types, and arguments the method cannot take.
func (a *Analyzer) checkCertainObjectMethod(call *ast.CallExpression, recv typeInfo, selector *ast.SelectorExpression) {
	if a.classSurface == nil || selector.Parenthesized {
		return
	}
	members, resolvable := a.certainNativeMembers(recv.name)
	if !resolvable {
		members, resolvable = a.classSurface(recv.name)
	}
	isMethod, present := members[strings.ToLower(selector.Name.Value)]
	if resolvable && !present {
		a.errorAt(selector.Name.Token, "%s has no method %s", recv.name, selector.Name.Value)
	} else if isMethod && !recv.nullable && !a.receiverTypeName(selector.Object).known {
		a.checkMethodCallArgs(call, selector, recv, a.classMethodSigs)
	}
}

// methodValueTarget resolves `obj.method` used as a value to the method its calls dispatch to, or nil.
func (a *Analyzer) methodValueTarget(expr ast.Expression) *boundMethod {
	selector, ok := expr.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional || selector.Parenthesized || a.classSurface == nil {
		return nil
	}
	receiverType := a.receiverTypeName(selector.Object)
	sigLookup := a.classMethodSigs
	class, imported := a.importedClassReceiver(selector.Object)
	if imported {
		receiverType, sigLookup = typeInfo{name: class, known: true}, a.staticMethodSigs
	}
	if !receiverType.known || receiverType.nullable || sigLookup == nil {
		return nil
	}
	if a.enumType != nil && (imported || namesClassItself(selector.Object, receiverType.name)) && a.enumType(receiverType.name) {
		return nil
	}
	if a.namesNoMethod != nil && a.namesNoMethod(receiverType.name, selector.Name.Value) {
		return nil
	}
	members, resolvable := a.classSurface(receiverType.name)
	if resolvable {
		if isMethod, present := members[strings.ToLower(selector.Name.Value)]; !present || !isMethod {
			return nil
		}
	} else if imported {
		return nil
	}
	return &boundMethod{receiver: receiverType, name: selector.Name.Value, lookup: sigLookup}
}

// checkMethodValueCall checks `f(args)` where f is a never-reassigned let holding a method value.
func (a *Analyzer) checkMethodValueCall(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	bound, found := a.lookup(ident.Value)
	if !found || bound.boundMethod == nil {
		return
	}
	m := bound.boundMethod
	sigs, ok := m.lookup(m.receiver.name, strings.ToLower(m.name), a.methodReceiverArgs(m.receiver))
	if ok && len(sigs) > 0 {
		a.checkCallAgainstSignatures(call, ident.Token, m.receiver.name+"."+m.name, sigs)
	}
}

func isBareFuncType(ref *ast.TypeRef) bool {
	return ref.Operator == "" && !ref.Nullable && len(ref.Arguments) == 0 && strings.EqualFold(ref.Name, "func")
}

// importedClassReceiver returns the spelling of a class receiver named through an import (`C` from `from m import C`, or `m.C`).
func (a *Analyzer) importedClassReceiver(obj ast.Expression) (string, bool) {
	switch o := obj.(type) {
	case *ast.Identifier:
		if !a.importedNames[o.Value] || len(a.functions[strings.ToLower(o.Value)]) > 0 {
			return "", false
		}
		if _, local := a.classes[o.Value]; local {
			return "", false
		}
		if bound, ok := a.lookup(o.Value); ok && !bound.imported {
			return "", false
		}
		return o.Value, true
	case *ast.SelectorExpression:
		ident, ok := o.Object.(*ast.Identifier)
		if !ok || o.Name == nil || o.Optional || !a.moduleAliases[ident.Value] {
			return "", false
		}
		if _, shadowed := a.lookup(ident.Value); shadowed {
			return "", false
		}
		return a.memberTypeName(ident.Value, o.Name.Value), true
	}
	return "", false
}

// A subclass may define a method missing from this, so that is only a warning.
func isSelfReceiver(obj ast.Expression) bool {
	ident, ok := obj.(*ast.Identifier)
	return ok && (ident.Value == "this" || ident.Value == "parent")
}

// checkMethodCallArgs flags `obj.method(args)` when the method is resolvable but no overload can accept the arguments.
func (a *Analyzer) checkMethodCallArgs(call *ast.CallExpression, selector *ast.SelectorExpression, receiverType typeInfo, sigLookup func(string, string, []*ast.TypeRef) ([]MethodSignature, bool)) {
	if sigLookup == nil {
		return
	}
	sigs, ok := sigLookup(receiverType.name, strings.ToLower(selector.Name.Value), a.methodReceiverArgs(receiverType))
	if !ok || len(sigs) == 0 {
		return
	}
	a.checkCallAgainstSignatures(call, selector.Name.Token, receiverType.name+"."+selector.Name.Value, sigs)
}

// checkCallAgainstSignatures flags a call no overload in sigs can accept; it stays silent on any uncertainty.
func (a *Analyzer) checkCallAgainstSignatures(call *ast.CallExpression, tok token.Token, display string, sigs []MethodSignature) {
	args := make([]typeInfo, 0, len(call.Arguments))
	literals := make([]bool, 0, len(call.Arguments))
	named, spread := false, false
	for _, arg := range call.Arguments {
		spread = spread || arg.Spread
		named = named || arg.Name != nil
	}
	if spread {
		if !named {
			if got, param, mismatch := a.spreadCallMismatch(call, sigs); mismatch {
				a.errorAt(tok, "%s", callMismatchMessage(display, got, param))
			}
		}
		return
	}
	if named {
		if got, param, mismatch := a.namedCallMismatch(call, sigs); mismatch {
			a.errorAt(tok, "%s", callMismatchMessage(display, got, param))
		}
		return
	}
	countFits := sigsAcceptCount(sigs, len(call.Arguments))
	opaque := make([]bool, len(call.Arguments))
	for i, arg := range call.Arguments {
		argType := a.argumentType(arg.Value)
		if !argType.known || argType.name == "any" {
			argType, opaque[i] = typeInfo{name: "any", known: true}, true
		}
		args = append(args, argType)
		literals = append(literals, ast.IsIntegerLiteral(arg.Value))
	}
	if !countFits && slices.Contains(opaque, true) {
		a.errorAt(tok, "no matching overload for %s: no signature takes %d argument(s)", display, len(call.Arguments))
		return
	}
	if slices.Contains(opaque, true) {
		sigs = acceptingOpaque(sigs, opaque)
	}
	if !countFits {
		a.errorAt(tok, "no matching overload for %s: got (%s)", display, displayTypeInfos(args))
		return
	}
	if a.methodCallFits(call, sigs, args, literals) {
		return
	}
	param := ""
	if len(sigs) == 1 {
		param = a.firstParamMismatch(args, literals, expandVariadic(sigs[0], len(args)))
	}
	a.errorAt(tok, "%s", callMismatchMessage(display, displayTypeInfos(args), param))
}

// acceptingOpaque unchecks the parameters that take an argument whose type is only known at run time.
func acceptingOpaque(sigs []MethodSignature, opaque []bool) []MethodSignature {
	out := make([]MethodSignature, len(sigs))
	for i, sig := range sigs {
		sig = expandVariadic(sig, len(opaque))
		sig.Params = slices.Clone(sig.Params)
		for j := range sig.Params {
			if j < len(opaque) && opaque[j] {
				sig.Params[j] = nil
			}
		}
		out[i] = sig
	}
	return out
}

// expandVariadic gives sig one fixed parameter per argument, repeating the variadic element type over the tail.
func expandVariadic(sig MethodSignature, n int) MethodSignature {
	if !sig.Variadic || len(sig.Params) == 0 || len(sig.Names) != len(sig.Params) {
		return sig
	}
	fixed := len(sig.Params) - 1
	out := sig
	out.Variadic = false
	out.Params = append([]*ast.TypeRef(nil), sig.Params[:fixed]...)
	out.Names = append([]string(nil), sig.Names[:fixed]...)
	out.Defaults = nil
	if len(sig.Defaults) >= fixed {
		out.Defaults = append([]bool(nil), sig.Defaults[:fixed]...)
	}
	for i := fixed; i < n; i++ {
		out.Params = append(out.Params, sig.Params[fixed])
		out.Names = append(out.Names, sig.Names[fixed])
		if out.Defaults != nil {
			out.Defaults = append(out.Defaults, false)
		}
	}
	return out
}

// spreadCallMismatch reports a spread call only when every overload is variadic and gets a certainly wrong tail element.
func (a *Analyzer) spreadCallMismatch(call *ast.CallExpression, sigs []MethodSignature) (string, string, bool) {
	first := -1
	for i, arg := range call.Arguments {
		if arg.Spread {
			first = i
			break
		}
	}
	args := make([]typeInfo, len(call.Arguments))
	parts := make([]string, len(call.Arguments))
	for i, arg := range call.Arguments {
		args[i] = a.argumentType(arg.Value)
		parts[i] = args[i].display()
		if arg.Spread {
			parts[i] = "..." + parts[i]
			if args[i].known && args[i].name == "list" && len(args[i].args) == 1 {
				args[i] = args[i].args[0]
			} else {
				args[i] = typeInfo{}
			}
		}
	}
	param := ""
	for _, sig := range sigs {
		if !sig.Variadic || len(sig.Names) != len(sig.Params) || first < len(sig.Params)-1 {
			return "", "", false
		}
		expanded := expandVariadic(sig, len(args))
		mismatch := false
		for i, arg := range args {
			if !arg.known || arg.name == "any" || i >= len(expanded.Params) || expanded.Params[i] == nil {
				continue
			}
			if !a.methodOverloadPossible([]typeInfo{arg}, MethodSignature{Params: expanded.Params[i : i+1], TypeParams: sig.TypeParams}) {
				mismatch = true
				if len(sigs) == 1 {
					param = expanded.Params[i].String() + " for parameter '" + expanded.Names[i] + "', got " + arg.display()
				}
				break
			}
		}
		if !mismatch {
			return "", "", false
		}
	}
	return strings.Join(parts, ", "), param, true
}

// callMismatchMessage uses the function-call wording when the lone signature's failing parameter is known.
func callMismatchMessage(display, got, param string) string {
	if param != "" {
		return display + " expects " + param
	}
	return "no matching overload for " + display + ": got (" + got + ")"
}

// firstParamMismatch renders "<type> for parameter '<name>', got <arg>" for the first argument sig cannot take.
func (a *Analyzer) firstParamMismatch(args []typeInfo, literals []bool, sig MethodSignature) string {
	sig = expandVariadic(sig, len(args))
	if sig.Variadic || len(sig.Names) != len(sig.Params) {
		return ""
	}
	typed, _ := intLiteralArgsTyped(args, literals, sig)
	params := a.signatureParamInfos(sig)
	for i, arg := range args {
		if i >= len(params) || sig.Params[i] == nil || a.callArgumentsCompatible(typed[i:i+1], params[i:i+1], 0) {
			continue
		}
		return sig.Params[i].String() + " for parameter '" + sig.Names[i] + "', got " + arg.display()
	}
	return ""
}

// namedCallMismatch reports whether no overload accepts a call with named arguments (the names must bind to its parameters and the bound argument types must be acceptable), with the rendered arguments and, for a lone signature, its first failing parameter.
func (a *Analyzer) namedCallMismatch(call *ast.CallExpression, sigs []MethodSignature) (string, string, bool) {
	bound := make([]binding.Arg, len(call.Arguments))
	args := make([]typeInfo, len(call.Arguments))
	literals := make([]bool, len(call.Arguments))
	opaque := make([]bool, len(call.Arguments))
	for i, arg := range call.Arguments {
		if arg.Name != nil {
			bound[i].Name = arg.Name.Value
		}
		args[i] = a.argumentType(arg.Value)
		literals[i] = ast.IsIntegerLiteral(arg.Value)
		if !args[i].known || args[i].name == "any" {
			args[i], opaque[i] = typeInfo{name: "any", known: true}, true
		}
	}
	for _, sig := range sigs {
		if len(sig.Names) != len(sig.Params) {
			return "", "", false
		}
	}
	param := ""
	for _, sig := range sigs {
		result, err := binding.Order(binding.Signature{ParamNames: sig.Names, HasDefault: sig.Defaults, Variadic: sig.Variadic}, bound)
		if err != nil {
			continue
		}
		inOrder := MethodSignature{Params: make([]*ast.TypeRef, len(args)), Names: make([]string, len(args)), Required: len(args), TypeParams: sig.TypeParams}
		for index, slot := range result.Slots {
			// A named call binds one argument to the variadic parameter as one element.
			if slot != binding.DefaultSlot && !opaque[slot] {
				inOrder.Params[slot] = sig.Params[index]
				inOrder.Names[slot] = sig.Names[index]
			}
		}
		if a.methodOverloadPossible(args, inOrder) {
			return "", "", false
		}
		if typed, ok := intLiteralArgsTyped(args, literals, inOrder); ok && a.methodOverloadPossible(typed, inOrder) {
			return "", "", false
		}
		if len(sigs) == 1 {
			param = a.firstParamMismatch(args, literals, inOrder)
		}
	}
	parts := make([]string, len(args))
	for i, arg := range call.Arguments {
		parts[i] = args[i].display()
		if arg.Name != nil {
			parts[i] = arg.Name.Value + ": " + parts[i]
		}
	}
	return strings.Join(parts, ", "), param, true
}

func sigsAcceptCount(sigs []MethodSignature, n int) bool {
	for _, sig := range sigs {
		if n >= sig.Required && (sig.Variadic || n <= len(sig.Params)) {
			return true
		}
	}
	return false
}

// checkImportedCallArgs flags a call to a function or constructor of another source module (`alias.f(...)`, `alias.Class(...)`, or a `from`-imported name) when no overload can accept the arguments. Same rules as checkMethodCallArgs.
func (a *Analyzer) checkImportedCallArgs(call *ast.CallExpression) {
	if a.moduleFuncSigs == nil {
		return
	}
	qualifier, name, display := "", "", ""
	var tok token.Token
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || callee.Optional || !a.moduleAliases[ident.Value] {
			return
		}
		if _, shadowed := a.lookup(ident.Value); shadowed {
			return
		}
		qualifier, name, tok = ident.Value, callee.Name.Value, callee.Name.Token
		display = ident.Value + "." + name
	case *ast.Identifier:
		if !a.importedNames[callee.Value] || len(a.functions[strings.ToLower(callee.Value)]) > 0 {
			return
		}
		if _, shadowed := a.lookup(callee.Value); shadowed {
			return
		}
		name, tok, display = callee.Value, callee.Token, callee.Value
	default:
		return
	}
	sigs, ok := a.moduleFuncSigs(qualifier, name)
	if !ok || len(sigs) == 0 {
		return
	}
	a.checkCallAgainstSignatures(call, tok, display, sigs)
}

// checkLocalSpreadCall checks a spread call to a same-module function; the compiler checks its other calls.
func (a *Analyzer) checkLocalSpreadCall(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || len(a.functions[strings.ToLower(ident.Value)]) == 0 || !slices.ContainsFunc(call.Arguments, func(arg ast.CallArgument) bool { return arg.Spread }) {
		return
	}
	if a.shadowsModuleFunction(ident.Value) {
		return
	}
	if sigs, ok := ModuleCallSignatures(a.program, ident.Value); ok && len(sigs) > 0 {
		a.checkCallAgainstSignatures(call, ident.Token, ident.Value, sigs)
	}
}

// displayTypeInfos renders an argument/parameter type list for diagnostics.
func displayTypeInfos(infos []typeInfo) string {
	return strings.Join(displayList(infos), ", ")
}

func displayList(infos []typeInfo) []string {
	parts := make([]string, len(infos))
	for i, t := range infos {
		parts[i] = t.display()
	}
	return parts
}

// methodOverloadPossible reports whether one overload could accept args.
// Generic, untyped, or unresolvable parameter positions are treated as
// wildcards, so the result is only ever false when an overload is certainly
// incompatible.
func (a *Analyzer) methodOverloadPossible(args []typeInfo, sig MethodSignature) bool {
	sig = expandVariadic(sig, len(args))
	if sig.Variadic {
		return true
	}
	return a.callArgumentsCompatible(args, a.signatureParamInfos(sig), sig.Required)
}

// signatureParamInfos resolves sig's parameter types, with generic, untyped or unresolvable positions as `any`.
func (a *Analyzer) signatureParamInfos(sig MethodSignature) []typeInfo {
	generic := map[string]bool{}
	for _, t := range sig.TypeParams {
		generic[t] = true
	}
	params := make([]typeInfo, len(sig.Params))
	for i, pref := range sig.Params {
		if pref == nil || refMentionsTypeParam(pref, generic) {
			params[i] = typeInfo{name: "any", known: true}
			continue
		}
		params[i] = a.typeInfoFromRef(pref)
		if !params[i].known && len(params[i].union) == 0 && len(params[i].intersection) == 0 {
			params[i] = typeInfo{name: "any", known: true}
		}
	}
	return params
}

// intLiteralArgsTyped retypes integer-literal arguments to the float/decimal parameter they target.
func intLiteralArgsTyped(args []typeInfo, literals []bool, sig MethodSignature) ([]typeInfo, bool) {
	typed := append([]typeInfo(nil), args...)
	changed := false
	for i, literal := range literals {
		if !literal || i >= len(sig.Params) || sig.Params[i] == nil {
			continue
		}
		switch target := ast.IntegerLiteralTarget(sig.Params[i]); target {
		case "float", "decimal":
			typed[i] = typeInfo{name: target, known: true}
			changed = true
		}
	}
	return typed, changed
}

// refMentionsTypeParam reports whether a type reference (anywhere in its
// argument / union tree) names one of the given generic parameters.
func refMentionsTypeParam(ref *ast.TypeRef, generic map[string]bool) bool {
	if ref == nil {
		return false
	}
	if generic[ref.Name] {
		return true
	}
	for _, arg := range ref.NestedTypes() {
		if refMentionsTypeParam(arg, generic) {
			return true
		}
	}
	return refMentionsTypeParam(ref.Left, generic) || refMentionsTypeParam(ref.Right, generic)
}

func (a *Analyzer) checkTypedCollectionMethodCall(call *ast.CallExpression) {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok {
		return
	}
	if a.isModuleValueRef(selector.Object) {
		return
	}
	receiverType := a.expressionTypeName(selector.Object)
	if receiverType.observed {
		if receiverType, ok = a.taggedCollectionType(selector.Object); !ok {
			return
		}
	}
	if !receiverType.known || len(receiverType.args) == 0 || receiverType.nullable {
		return
	}
	receiver := receiverName(selector.Object)
	method := strings.ToLower(selector.Name.Value)
	switch receiverType.name {
	case "list":
		switch method {
		case "push", "prepend", "append", "unshift":
			a.validateArgs(call.Arguments, []typeInfo{receiverType.args[0]},
				fmt.Sprintf("list<%s>.%s element", receiverType.args[0].display(), selector.Name.Value), receiver)
		case "extend":
			if len(call.Arguments) >= 1 && !call.Arguments[0].Spread {
				a.checkExtendSource(receiverType.args[0], call.Arguments[0].Value, receiver)
			}
		case "fill":
			// fill(value, count) - first arg is the element.
			if len(call.Arguments) >= 1 {
				a.validateArgAt(call.Arguments[0], receiverType.args[0],
					fmt.Sprintf("list<%s>.fill element", receiverType.args[0].display()), receiver)
			}
		case "insert":
			// insert(index, value) - second arg is the element.
			if len(call.Arguments) >= 2 {
				a.validateArgAt(call.Arguments[1], receiverType.args[0],
					fmt.Sprintf("list<%s>.insert element", receiverType.args[0].display()), receiver)
			}
		case "set":
			// set(index, value)
			if len(call.Arguments) >= 2 {
				a.validateArgAt(call.Arguments[1], receiverType.args[0],
					fmt.Sprintf("list<%s>.set element", receiverType.args[0].display()), receiver)
			}
		}
	case "set":
		if method == "add" || method == "insert" {
			a.validateArgs(call.Arguments, []typeInfo{receiverType.args[0]},
				fmt.Sprintf("set<%s>.%s element", receiverType.args[0].display(), selector.Name.Value), receiver)
		}
	case "dict":
		if len(receiverType.args) < 2 {
			return
		}
		key := receiverType.args[0]
		value := receiverType.args[1]
		switch method {
		case "set", "insert", "put":
			// (key, value)
			if len(call.Arguments) >= 1 {
				a.validateArgAt(call.Arguments[0], key,
					fmt.Sprintf("dict<%s,%s>.%s key", key.display(), value.display(), selector.Name.Value), receiver)
			}
			if len(call.Arguments) >= 2 {
				a.validateArgAt(call.Arguments[1], value,
					fmt.Sprintf("dict<%s,%s>.%s value", key.display(), value.display(), selector.Name.Value), receiver)
			}
		}
	}
}

func (a *Analyzer) validateArgs(args []ast.CallArgument, expected []typeInfo, role, receiver string) {
	for i, arg := range args {
		if i >= len(expected) {
			break
		}
		a.validateArgAt(arg, expected[i], role, receiver)
	}
}

func (a *Analyzer) validateArgAt(arg ast.CallArgument, target typeInfo, role, receiver string) {
	if arg.Spread {
		return
	}
	a.checkElementAgainstType(target, arg.Value, fmt.Sprintf("cannot use %s as %s of %s", a.expressionTypeName(arg.Value).display(), role, receiver))
}

// checkValueAgainstType reports an error if expr cannot be assigned to the
// type described by target. Used by validateContainerLiteral and the
// .push/.set/.add element-type check.
// checkElementAgainstType checks a collection element write, where ints never widen to decimal or float.
func (a *Analyzer) checkElementAgainstType(target typeInfo, expr ast.Expression, message string) {
	saved := a.strictNumerics
	a.strictNumerics = true
	a.checkValueAgainstType(target, expr, message)
	a.strictNumerics = saved
}

func (a *Analyzer) checkValueAgainstType(target typeInfo, expr ast.Expression, message string) {
	if len(target.union) > 0 {
		actual := a.expressionTypeName(expr)
		if !actual.known || strings.EqualFold(actual.name, "any") {
			return
		}
		if (actual.nullable && !target.acceptsNull()) || !a.unionAccepts(target.union, actual) {
			a.errorAt(tokenOfExpression(expr), "%s", message)
		}
		return
	}
	if !target.known {
		return
	}
	if target.name == "any" {
		return
	}
	actual := a.expressionTypeName(expr)
	if !actual.known {
		return
	}
	// An `any` actual is statically opaque; runtime validation owns it.
	if strings.EqualFold(actual.name, "any") {
		return
	}
	tok := tokenOfExpression(expr)
	if actual.name == "null" {
		if !target.nullable {
			a.errorAt(tok, "%s", message)
		}
		return
	}
	if !target.nullable && actual.nullable {
		a.errorAt(tok, "%s", message)
		return
	}
	if !a.isAssignable(target, actual) {
		a.errorAt(tok, "%s", message)
	}
}

// checkExtendSource mirrors the runtime write barrier, which checks every source element of list.extend.
func (a *Analyzer) checkExtendSource(elem typeInfo, source ast.Expression, receiver string) {
	if (!elem.known && len(elem.union) == 0) || elem.name == "any" {
		return
	}
	if lit, ok := source.(*ast.ListLiteral); ok {
		for _, element := range lit.Elements {
			if _, spread := element.(*ast.SpreadExpression); spread {
				continue
			}
			a.checkElementAgainstType(elem, element, fmt.Sprintf("cannot use %s as list<%s>.extend element of %s", a.expressionTypeName(element).display(), elem.display(), receiver))
		}
		return
	}
	actual := a.expressionTypeName(source)
	if !actual.known || actual.name != "list" || len(actual.args) == 0 || actual.nullable {
		return
	}
	srcElem := actual.args[0]
	if !srcElem.known || strings.EqualFold(srcElem.name, "any") {
		return
	}
	saved := a.strictNumerics
	a.strictNumerics = true
	mismatch := (srcElem.nullable && !elem.acceptsNull()) || (len(elem.union) > 0 && !a.unionAccepts(elem.union, srcElem)) || (len(elem.union) == 0 && !a.isAssignable(elem, srcElem))
	a.strictNumerics = saved
	if mismatch {
		a.errorAt(tokenOfExpression(source), "cannot use %s as list<%s>.extend element of %s", srcElem.display(), elem.display(), receiver)
	}
}

func receiverName(expr ast.Expression) string {
	if ident, ok := expr.(*ast.Identifier); ok {
		return ident.Value
	}
	return expr.String()
}

func fnReturnType(fn *ast.FunctionStatement) *ast.TypeRef {
	if fn == nil {
		return nil
	}
	return fn.ReturnType
}

func (a *Analyzer) analyzeReturn(stmt *ast.ReturnStatement, fn *ast.FunctionStatement) {
	if fn != nil && ast.BlockContainsYield(fn.Body) {
		if stmt.Value != nil {
			a.analyzeExpression(stmt.Value)
			a.errorAt(stmt.Token, "generator %s cannot return a value; yield it, or use a bare return to stop", fn.Name.Value)
		}
		return
	}
	if fn == nil || fn.ReturnType == nil {
		if stmt.Value != nil {
			a.analyzeExpression(stmt.Value)
		}
		return
	}
	if stmt.Value == nil {
		/* Bare `return;` is always legal in a void function -
		 * there's nothing to assign, the early-exit just terminates
		 * the function body. For non-void returns, bare return is
		 * legal when the return type is nullable or `any`.
		 * Otherwise it's an error: the caller would observe a null
		 * where it expected a concrete value. */
		if !fn.ReturnType.Nullable &&
			!strings.EqualFold(fn.ReturnType.Name, "any") &&
			!strings.EqualFold(fn.ReturnType.Name, "void") &&
			!a.typeInfoFromRef(fn.ReturnType).acceptsNull() {
			a.errorAt(stmt.Token, "cannot return null from %s returning %s", fn.Name.Value, fn.ReturnType.String())
		}
		return
	}
	a.analyzeExpression(stmt.Value)
	a.recordSlotHints(a.typeInfoFromRef(fn.ReturnType), stmt.Value)
	a.validateCallExpression(stmt.Value, a.typeInfoFromRef(fn.ReturnType))
	a.checkAssignableBranches(fn.ReturnType, stmt.Value, fmt.Sprintf("cannot return %%s from %s returning %s", fn.Name.Value, fn.ReturnType.String()))
	a.checkCallResultInto(a.typeInfoFromRef(fn.ReturnType), stmt.Value, false, fmt.Sprintf("cannot return %%s from %s returning %s", fn.Name.Value, fn.ReturnType.String()))
}

// checkAssignableBranches checks each conditional and `??` branch of expr on its own; format has one %s for the branch's type.
func (a *Analyzer) checkAssignableBranches(target *ast.TypeRef, expr ast.Expression, format string) {
	a.checkAssignableBranchesIn(target, expr, format, false)
}

// checkAssignableBranchesIn is checkAssignableBranches; skipAny leaves any-typed branches to the runtime check, as field writes do.
func (a *Analyzer) checkAssignableBranchesIn(target *ast.TypeRef, expr ast.Expression, format string, skipAny bool) {
	switch e := expr.(type) {
	case *ast.TernaryExpression:
		cons, alt := a.narrowingsForCondition(e.Condition)
		a.withNarrowing(cons, func() { a.checkAssignableBranchesIn(target, e.ThenExpr, format, skipAny) })
		a.withNarrowing(alt, func() { a.checkAssignableBranchesIn(target, e.ElseExpr, format, skipAny) })
		return
	case *ast.InfixExpression:
		if e.Operator == "??" {
			if _, nested := e.Left.(*ast.TernaryExpression); nested {
				a.checkAssignableBranchesIn(target, e.Left, format, skipAny)
			} else {
				present := a.expressionTypeName(e.Left)
				present.nullable = false
				if present.name != "null" && !(skipAny && strings.EqualFold(present.name, "any")) {
					before := len(a.diagnostics)
					a.checkAssignableActual(target, e.Left, present, fmt.Sprintf(format, present.display()))
					a.positionDiagnostics(before, tokenOfExpression(e.Left))
				}
			}
			a.checkAssignableBranchesIn(target, e.Right, format, skipAny)
			return
		}
	}
	if skipAny {
		if leaf := a.expressionTypeName(expr); !leaf.known || strings.EqualFold(leaf.name, "any") {
			return
		}
	}
	before := len(a.diagnostics)
	a.checkAssignable(target, expr, fmt.Sprintf(format, a.expressionTypeName(expr).display()))
	a.positionDiagnostics(before, tokenOfExpression(expr))
}

// positionDiagnostics gives diagnostics recorded since index before a position when they have none.
func (a *Analyzer) positionDiagnostics(before int, tok token.Token) {
	if tok.Line == 0 {
		return
	}
	for i := before; i < len(a.diagnostics); i++ {
		if a.diagnostics[i].Line == 0 {
			a.diagnostics[i].Line = tok.Line
			a.diagnostics[i].Column = tok.Column
		}
	}
}

func (a *Analyzer) checkAssignable(target *ast.TypeRef, expr ast.Expression, message string) {
	a.checkAssignableActual(target, expr, a.expressionTypeName(expr), message)
}

func (a *Analyzer) checkAssignableActual(target *ast.TypeRef, expr ast.Expression, actual typeInfo, message string) {
	if target == nil || target.Operator != "" {
		return
	}
	// generic type params are unconstrained at the definition site
	if target.Name != "" && a.typeParamScope[target.Name] > 0 {
		return
	}
	targetInfo := a.typeInfoFromRef(target)
	if a.unionValueMisfits(targetInfo, expr, actual) {
		a.errorAt(tokenOfExpression(expr), "%s", message)
		return
	}
	if !actual.known || isAnyType(actual) {
		return
	}
	if len(targetInfo.union) > 0 {
		if !a.unionAccepts(targetInfo.union, actual) {
			if !unionWidensLiteral(targetInfo.union, expr) {
				a.errorAt(tokenOfExpression(expr), "%s", message)
			} else if unionWidensToFloat(targetInfo.union) {
				a.rejectOversizedFloatLiteral(expr)
			}
		}
		return
	}
	if actual.name == "null" {
		if !targetInfo.acceptsNull() {
			a.errorAt(tokenOfExpression(expr), "%s", message)
		}
		return
	}
	if targetInfo.name == "any" {
		return
	}
	if isNumericLiteralWidening(targetInfo.name, expr) {
		if targetInfo.name == "float" {
			a.rejectOversizedFloatLiteral(expr)
		}
		return
	}
	if target.ListAlias || targetInfo.name == "list" {
		if actual.name != "list" {
			a.errorAt(tokenOfExpression(expr), "%s", message)
			return
		}
		if len(targetInfo.args) > 0 && len(actual.args) > 0 && !a.isAssignable(targetInfo, actual) {
			a.errorAt(tokenOfExpression(expr), "%s", message)
		}
		return
	}
	if !targetInfo.nullable && actual.nullable {
		a.errorAt(tokenOfExpression(expr), "%s", message)
		return
	}
	if !a.isAssignable(targetInfo, actual) {
		a.errorAt(tokenOfExpression(expr), "%s", message)
	}
}

// overloadsWithTypedIntLiterals retypes int-literal args to float/decimal params, keeping the fewest conversions.
func (a *Analyzer) overloadsWithTypedIntLiterals(call *ast.CallExpression, args []typeInfo, overloads []methodInfo, expected typeInfo) []methodInfo {
	var best []methodInfo
	bestCount := -1
	for _, overload := range overloads {
		typed := append([]typeInfo(nil), args...)
		count := 0
		for i, arg := range call.Arguments {
			if i >= len(overload.parameters) || !ast.IsIntegerLiteral(arg.Value) {
				continue
			}
			switch integerLiteralParameterType(overload.parameters[i]) {
			case "float", "decimal":
				typed[i] = typeInfo{name: integerLiteralParameterType(overload.parameters[i]), known: true}
				count++
			}
		}
		if count == 0 || !a.callArgumentsCompatible(typed, overload.parameters, overload.minArgs) || !a.callReturnTypeCompatible(expected, overload) {
			continue
		}
		switch {
		case bestCount < 0 || count < bestCount:
			best, bestCount = []methodInfo{overload}, count
		case count == bestCount:
			best = append(best, overload)
		}
	}
	return best
}

func (a *Analyzer) validateCallExpression(expr ast.Expression, expected typeInfo) {
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	if _, ok := a.classes[ident.Value]; ok {
		return
	}
	overloads := a.moduleFunctions(ident.Value)
	if len(overloads) == 0 {
		return
	}
	// Generic call-site inference and constraint check fires regardless of
	// whether the surrounding context expects a particular return type.
	a.checkGenericCallInference(call, ident.Value, overloads)
	if !expected.known {
		return
	}
	args := make([]typeInfo, 0, len(call.Arguments))
	for _, arg := range call.Arguments {
		if arg.Name != nil {
			return
		}
		// A spread's argument count is only known at run time, where the overload is selected; only the return type can be checked here.
		if arg.Spread {
			for _, overload := range overloads {
				if len(overload.typeParams) > 0 || a.callReturnTypeCompatible(expected, overload) {
					return
				}
			}
			a.errorAt(ident.Token, "no matching overload for %s returning %s", ident.Value, expected.display())
			return
		}
		argType := a.argumentType(arg.Value)
		if !argType.known || strings.EqualFold(argType.name, "any") {
			return
		}
		args = append(args, argType)
	}
	bound := make([]methodInfo, len(overloads))
	for i, overload := range overloads {
		overload = overload.expandedFor(len(args))
		if len(call.TypeArguments) > 0 {
			bound[i] = a.bindCallOverload(overload, call.TypeArguments)
		} else {
			bound[i] = a.inferCallOverload(overload, args)
		}
	}
	declared := overloads
	overloads = bound
	argsFit, baseFit := false, false
	for _, overload := range overloads {
		argsFit = argsFit || a.callArgumentsCompatible(args, overload.parameters, overload.minArgs)
		baseFit = baseFit || a.callArgumentsBaseCompatible(args, overload.parameters, overload.minArgs)
	}
	matches := a.selectOverloads(args, overloads, expected)
	if len(matches) > 1 {
		exact := []methodInfo{}
		for _, overload := range matches {
			if nullableArgsExact(args, overload.parameters) {
				exact = append(exact, overload)
			}
		}
		if len(exact) > 0 {
			matches = exact
		}
	}
	if len(matches) == 0 {
		matches = a.overloadsWithTypedIntLiterals(call, args, overloads, expected)
	}
	// No overload accepts these arguments whatever the return type, so the arguments are the error.
	if len(matches) == 0 && !argsFit && len(a.overloadsWithTypedIntLiterals(call, args, overloads, typeInfo{name: "any", known: true})) == 0 {
		if !baseFit && !a.argumentErrorCalls[call] {
			expected := make([]string, len(overloads))
			for i := range overloads {
				expected[i] = "(" + displayTypeInfos(overloads[i].parameters) + ")"
				if declared[i].variadic {
					fixed := len(declared[i].parameters) - 1
					expected[i] = "(" + strings.Join(append(displayList(declared[i].parameters[:fixed]), "..."+declared[i].parameters[fixed].display()), ", ") + ")"
				}
			}
			a.errorAt(ident.Token, "no matching overload for %s: got (%s), expected %s", ident.Value, displayTypeInfos(args), strings.Join(expected, " or "))
		}
		return
	}
	if len(matches) == 0 {
		a.errorAt(ident.Token, "no matching overload for %s returning %s", ident.Value, expected.display())
		return
	}
	if len(matches) > 1 && !slices.ContainsFunc(args, a.namesSharedParam) && runtime.ClosestReturn(len(matches), func(i int) runtime.ReturnRank { return a.returnRank(expected, matches[i]) }) < 0 {
		a.errorAt(ident.Token, "ambiguous overload for %s returning %s", ident.Value, expected.display())
	}
}

// selectOverloads picks as the runtimes do: an overload taking an int as it is wins over one that widens it.
func (a *Analyzer) selectOverloads(args []typeInfo, overloads []methodInfo, expected typeInfo) []methodInfo {
	saved := a.strictNumerics
	defer func() { a.strictNumerics = saved }()
	var matches []methodInfo
	for _, strict := range []bool{true, false} {
		a.strictNumerics = strict
		for _, overload := range overloads {
			if a.callArgumentsCompatible(args, overload.parameters, overload.minArgs) && a.callReturnTypeCompatible(expected, overload) {
				matches = append(matches, overload)
			}
		}
		if len(matches) > 0 {
			break
		}
	}
	return matches
}

// expandedFor gives a variadic overload one fixed parameter per argument, repeating the variadic element type over the tail.
func (m methodInfo) expandedFor(count int) methodInfo {
	if !m.variadic || len(m.parameters) == 0 {
		return m
	}
	fixed := len(m.parameters) - 1
	parameters := slices.Clone(m.parameters[:fixed])
	for range count - fixed {
		parameters = append(parameters, m.parameters[fixed])
	}
	m.parameters, m.minArgs = parameters, min(m.minArgs, fixed)
	return m
}

func (a *Analyzer) bindCallOverload(overload methodInfo, typeArgs []*ast.TypeRef) methodInfo {
	if len(overload.typeParams) == 0 || len(typeArgs) > len(overload.typeParams) {
		return overload
	}
	params := map[string]bool{}
	bindings := map[string]typeInfo{}
	for i, param := range overload.typeParams {
		name := strings.ToLower(param.name)
		params[name] = true
		if i < len(typeArgs) && typeArgs[i] != nil {
			bindings[name] = a.typeInfoFromRef(typeArgs[i])
		}
	}
	return applyOverloadBindings(overload, bindings, params)
}

// inferCallOverload binds type parameters from argument types; one that cannot be inferred stays open as any.
func (a *Analyzer) inferCallOverload(overload methodInfo, args []typeInfo) methodInfo {
	if len(overload.typeParams) == 0 {
		return overload
	}
	params := map[string]bool{}
	for _, param := range overload.typeParams {
		params[strings.ToLower(param.name)] = true
	}
	bindings := map[string]typeInfo{}
	for i, paramType := range overload.parameters {
		if i < len(args) {
			a.collectTypeBindings(paramType, args[i], params, bindings, nil)
		}
	}
	for name := range params {
		if _, ok := bindings[name]; !ok {
			bindings[name] = typeInfo{name: "any", known: true}
		}
	}
	return applyOverloadBindings(overload, bindings, params)
}

func applyOverloadBindings(overload methodInfo, bindings map[string]typeInfo, params map[string]bool) methodInfo {
	if overload.openReturn == nil {
		open := overload.returnType
		overload.openReturn = &open
	}
	overload.parameters = append([]typeInfo(nil), overload.parameters...)
	for i, param := range overload.parameters {
		if bound, ok := substituteTypeParam(param, bindings, params); ok {
			overload.parameters[i] = bound
		}
	}
	if bound, ok := substituteTypeParam(overload.returnType, bindings, params); ok {
		overload.returnType = bound
	}
	return overload
}

// checkConstructorTypeArgs flags Box<string>(42): explicit bindings
// substitute into bare type-param params, then the normal compatibility
// walk runs (covariant passing stays accepted; opaque args defer to runtime).
// checkConstructorlessCall flags arguments to a class that declares no constructor; both runtimes reject them unless a built-in ancestor (an error class, say) supplies one.
func (a *Analyzer) checkConstructorlessCall(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || len(call.Arguments) == 0 {
		return
	}
	for _, arg := range call.Arguments {
		if arg.Spread {
			return
		}
	}
	cls, ok := a.classes[ident.Value]
	if !ok || cls.decorated {
		return
	}
	if bound, found := a.lookup(ident.Value); found && bound.name != cls.name {
		return
	}
	if _, has := cls.methods[strings.ToLower(cls.name)]; has {
		return
	}
	seen := map[string]bool{}
	for c := cls; c.parent != ""; {
		parent, local := a.classes[c.parent]
		if !local {
			if a.sourceTypes == nil || !a.sourceTypes.sourceRootedClass(c.parent) {
				return
			}
			break
		}
		if seen[parent.name] {
			return
		}
		seen[parent.name] = true
		c = parent
	}
	a.errorAt(ident.Token, "%s constructor expects no arguments", cls.name)
}

// checkErrorMessageArgType flags a statically non-string message passed to, or through parent(...) into, an error class that takes the optional message.
func (a *Analyzer) checkErrorMessageArgType(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || len(call.Arguments) != 1 {
		return
	}
	class := ident.Value
	if class == "parent" {
		this, found := a.lookup("this")
		if !found {
			return
		}
		cls, ok := a.classes[this.name]
		if !ok || cls.parent == "" {
			return
		}
		class = cls.parent
	}
	arg := call.Arguments[0]
	if arg.Spread || (arg.Name != nil && !strings.EqualFold(arg.Name.Value, "message")) || !a.takesErrorMessage(class) {
		return
	}
	actual := a.expressionTypeName(arg.Value)
	got := baseTypeName(actual.name)
	if !actual.known || got == "" || got == "any" || a.typeParamScope[got] > 0 {
		return
	}
	if got != "null" && a.isAssignable(typeInfo{name: "string", known: true}, actual) {
		return
	}
	a.errorAt(ident.Token, "%s message must be string", class)
}

// takesErrorMessage reports whether name is a built-in error class or a local error class without its own constructor whose chain stays in this module.
func (a *Analyzer) takesErrorMessage(name string) bool {
	cls, local := a.classes[name]
	if bound, found := a.lookup(name); found && (!local || bound.name != cls.name) {
		return false
	}
	if !local {
		return runtime.IsBuiltinErrorClass(name)
	}
	if _, has := cls.methods[strings.ToLower(cls.name)]; has || cls.decorated {
		return false
	}
	seen := map[string]bool{}
	for !seen[cls.name] {
		seen[cls.name] = true
		parent, ok := a.classes[cls.parent]
		if !ok {
			return runtime.IsBuiltinErrorClass(cls.parent)
		}
		cls = parent
	}
	return false
}

func (a *Analyzer) checkConstructorTypeArgs(call *ast.CallExpression) {
	if len(call.TypeArguments) == 0 {
		return
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	a.checkConstructorCallBindings(call, ident, call.TypeArguments)
}

// checkAnnotationConstructorCall applies the same validation to
// `Box<int> x = Box("text")`: the annotation's args are the bindings.
func (a *Analyzer) checkAnnotationConstructorCall(stmt *ast.DeclarationStatement) {
	if stmt.Type == nil || stmt.Type.Operator != "" || len(stmt.Type.Arguments) == 0 || stmt.Value == nil {
		return
	}
	call, ok := stmt.Value.(*ast.CallExpression)
	if !ok || len(call.TypeArguments) > 0 {
		return
	}
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || ident.Value != stmt.Type.Name {
		return
	}
	a.checkConstructorCallBindings(call, ident, stmt.Type.Arguments)
}

func (a *Analyzer) checkConstructorCallBindings(call *ast.CallExpression, ident *ast.Identifier, typeRefs []*ast.TypeRef) {
	cls, ok := a.unshadowedClass(ident.Value)
	if !ok || len(cls.typeParams) == 0 {
		return
	}
	bindings := map[string]typeInfo{}
	for i, arg := range typeRefs {
		if i >= len(cls.typeParams) {
			break
		}
		if arg == nil || arg.Operator != "" || len(arg.Arguments) > 0 {
			continue
		}
		ti := a.typeInfoFromRef(arg)
		if ti.known {
			bindings[strings.ToLower(cls.typeParams[i])] = ti
		}
	}
	if len(bindings) == 0 {
		return
	}
	ctors := cls.overloads(strings.ToLower(ident.Value), true)
	if len(ctors) == 0 {
		return
	}
	args := make([]typeInfo, 0, len(call.Arguments))
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return
		}
		argType := a.argumentType(arg.Value)
		// An `any`-typed argument is statically opaque; runtime
		// enforcement owns that case.
		if !argType.known || strings.EqualFold(argType.name, "any") {
			return
		}
		args = append(args, argType)
	}
	classParams := map[string]bool{}
	for _, p := range cls.typeParams {
		classParams[strings.ToLower(p)] = true
	}
	expected := ""
	for _, ctor := range ctors {
		ctor = ctor.expandedFor(len(args))
		substituted := make([]typeInfo, len(ctor.parameters))
		copy(substituted, ctor.parameters)
		fullyBound := true
		for i, p := range substituted {
			bound, isBound := substituteTypeParam(p, bindings, classParams)
			if !isBound {
				fullyBound = false
				break
			}
			substituted[i] = bound
		}
		if !fullyBound {
			return
		}
		if a.callArgumentsCompatible(args, substituted, ctor.minArgs) {
			return
		}
		typed := append([]typeInfo(nil), args...)
		for i, arg := range call.Arguments {
			if i < len(substituted) && ast.IsIntegerLiteral(arg.Value) && (integerLiteralParameterType(substituted[i]) == "float" || integerLiteralParameterType(substituted[i]) == "decimal") {
				typed[i] = typeInfo{name: integerLiteralParameterType(substituted[i]), known: true}
			}
		}
		if a.callArgumentsCompatible(typed, substituted, ctor.minArgs) {
			return
		}
		if expected == "" && len(args) >= ctor.minArgs && len(args) <= len(ctor.parameters) {
			expected = displayTypeInfos(substituted)
		}
	}
	if expected == "" {
		// Arity mismatches are reported elsewhere; only the
		// binding-contradiction case is this check's to flag.
		return
	}
	a.errorAt(ident.Token, "no matching overload for %s: got (%s), expected (%s)", ident.Value, displayTypeInfos(args), expected)
}

// withoutObservedElements leaves a tested collection's elements to the callee, whose run-time check may accept them as another type.
func (t typeInfo) withoutObservedElements() typeInfo {
	if t.observed && isCollectionTypeName(t.name) {
		t.args = nil
	}
	return t
}

// validateCallArgs flags collection element-type and generic-argument mismatches the bytecode compiler cannot see, since it compares base types only; base mismatches stay with the compiler to avoid duplicate diagnostics.
func (a *Analyzer) validateCallArgs(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	before := len(a.diagnostics)
	defer func() {
		if len(a.diagnostics) > before {
			if a.argumentErrorCalls == nil {
				a.argumentErrorCalls = map[*ast.CallExpression]bool{}
			}
			a.argumentErrorCalls[call] = true
		}
	}()
	var overloads []methodInfo
	var classTypeParams []string
	if cls, isClass := a.classes[ident.Value]; isClass {
		if bound, found := a.lookup(ident.Value); found && bound.name != cls.name {
			return
		}
		overloads = cls.overloads(strings.ToLower(cls.name), true)
		classTypeParams = cls.typeParams
	} else {
		overloads = a.moduleFunctions(ident.Value)
	}
	if len(overloads) == 0 {
		return
	}
	args := make([]typeInfo, 0, len(call.Arguments))
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return
		}
		argType := a.argumentType(arg.Value)
		if !argType.known {
			return
		}
		args = append(args, argType.withoutObservedElements())
	}
	overloads = slices.Clone(overloads)
	for i := range overloads {
		overloads[i] = overloads[i].expandedFor(len(args))
		overloads[i].parameters = a.bindCallTypeParams(overloads[i], classTypeParams, call.TypeArguments, args)
	}
	baseMatch := false
	for _, overload := range overloads {
		if a.callArgumentsCompatible(args, overload.parameters, overload.minArgs) {
			return
		}
		if a.callArgumentsBaseCompatible(args, overload.parameters, overload.minArgs) {
			baseMatch = true
		}
	}
	if baseMatch {
		expected := ""
		for _, overload := range overloads {
			if a.callArgumentsBaseCompatible(args, overload.parameters, overload.minArgs) {
				expected = displayTypeInfos(overload.parameters)
				break
			}
		}
		if len(overloads) == 1 && a.explainInvariantArgument(call, ident, args, overloads[0]) {
			return
		}
		a.errorAt(ident.Token, "no matching overload for %s: got (%s), expected (%s)", ident.Value, displayTypeInfos(args), expected)
		return
	}
	if len(overloads) == 1 {
		a.checkResultArguments(call, ident.Value, args, overloads[0])
		return
	}
	a.checkOverloadedResultArguments(call, ident, args, overloads)
}

// checkOverloadedResultArguments reports a call whose compiler-untyped arguments rule out every overload its argument count fits.
func (a *Analyzer) checkOverloadedResultArguments(call *ast.CallExpression, ident *ast.Identifier, args []typeInfo, overloads []methodInfo) {
	untyped := make([]bool, len(args))
	for i, arg := range call.Arguments {
		untyped[i] = a.untypedForCompiler(arg.Value)
	}
	if !slices.Contains(untyped, true) {
		return
	}
	typedFit := false
	for _, overload := range overloads {
		if overload.variadic || len(overload.paramNames) != len(overload.parameters) {
			return
		}
		if len(args) < overload.minArgs || len(args) > len(overload.parameters) {
			continue
		}
		rejected := false
		typedOK := true
		for i := range args {
			if untyped[i] {
				rejected = rejected || a.untypedArgumentMisfits(call.Arguments[i].Value, overload.parameters[i], args[i])
			} else if !a.callArgumentsCompatible(args[i:i+1], overload.parameters[i:i+1], 0) {
				typedOK = false
			}
		}
		if !rejected {
			return
		}
		typedFit = typedFit || typedOK
	}
	if typedFit {
		a.errorAt(ident.Token, "no matching overload for %s: got (%s)", ident.Value, displayTypeInfos(args))
	}
}

// untypedArgumentMisfits reports a compiler-untyped argument that certainly cannot go to param.
func (a *Analyzer) untypedArgumentMisfits(expr ast.Expression, param, arg typeInfo) bool {
	if _, isCall := expr.(*ast.CallExpression); isCall {
		return a.resultMisfits(param, arg)
	}
	return !isAnyType(arg) && !a.callArgumentsCompatible([]typeInfo{arg}, []typeInfo{param}, 0)
}

// checkResultArguments reports an argument the compiler cannot type (a call result, member access or class value) passed where it cannot go.
func (a *Analyzer) checkResultArguments(call *ast.CallExpression, callee string, args []typeInfo, overload methodInfo) {
	if overload.variadic || len(args) < overload.minArgs || len(args) > len(overload.parameters) || len(overload.paramNames) != len(overload.parameters) {
		return
	}
	for i, arg := range call.Arguments {
		if !a.untypedForCompiler(arg.Value) {
			continue
		}
		if !a.untypedArgumentMisfits(arg.Value, overload.parameters[i], args[i]) {
			continue
		}
		a.errorAt(tokenOfExpression(arg.Value), "%s expects %s for parameter '%s', got %s", callee, overload.parameters[i].display(), overload.paramNames[i], args[i].display())
		return
	}
}

// untypedForCompiler reports an argument the bytecode compiler's static check cannot type, so the analyzer owns its mismatch.
func (a *Analyzer) untypedForCompiler(expr ast.Expression) bool {
	switch expr := expr.(type) {
	case *ast.CallExpression:
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			if _, isClass := a.classes[ident.Value]; isClass || len(a.functions[strings.ToLower(ident.Value)]) > 0 {
				return false
			}
		}
		return true
	case *ast.SelectorExpression:
		return true
	case *ast.Identifier:
		bound, found := a.lookup(expr.Value)
		if !found {
			_, imported := a.importedClassName(expr)
			return imported || runtime.IsBuiltinErrorClass(expr.Value)
		}
		if bound.functionDeclaration != nil {
			return len(a.functions[strings.ToLower(expr.Value)]) > 0
		}
		if bound.classValue {
			return true
		}
		_, isClass := a.classes[expr.Value]
		_, isEnum := a.enums[expr.Value]
		return (isClass || isEnum) && bound.name == expr.Value
	}
	return false
}

// bindCallTypeParams substitutes explicit type arguments into an overload's parameters and matches each inferred one against its own argument, as the runtime does.
func (a *Analyzer) bindCallTypeParams(overload methodInfo, classTypeParams []string, typeArgs []*ast.TypeRef, args []typeInfo) []typeInfo {
	names := slices.Clone(classTypeParams)
	for _, tp := range overload.typeParams {
		names = append(names, tp.name)
	}
	if len(names) == 0 {
		return overload.parameters
	}
	paramSet := map[string]bool{}
	explicit := map[string]typeInfo{}
	for i, name := range names {
		paramSet[strings.ToLower(name)] = true
		if i < len(typeArgs) && typeArgs[i] != nil {
			if ti := a.typeInfoFromRef(typeArgs[i]); ti.known {
				explicit[strings.ToLower(name)] = ti
			}
		}
	}
	shared := maps.Clone(explicit)
	for i, param := range overload.parameters {
		if i < len(args) && param.signature == nil {
			a.collectTypeBindings(param, a.viewAsAncestor(args[i], param), paramSet, shared, nil)
		}
	}
	out := make([]typeInfo, len(overload.parameters))
	for i, param := range overload.parameters {
		out[i] = param
		if param.signature != nil {
			out[i].signature = a.substituteSignature(param.signature, shared, paramSet)
			continue
		}
		if i >= len(args) {
			continue
		}
		bindings := maps.Clone(explicit)
		a.collectTypeBindings(param, a.viewAsAncestor(args[i], param), paramSet, bindings, nil)
		if sub, ok := substituteTypeParam(param, bindings, paramSet); ok {
			out[i] = sub
		}
	}
	return out
}

// viewAsAncestor spells actual as the generic class or interface target names, with the arguments its declaration binds there.
func (a *Analyzer) viewAsAncestor(actual, target typeInfo) typeInfo {
	if len(target.args) == 0 || actual.name == target.name {
		return actual
	}
	bound, ok := a.ancestorTypeArgs(actual, target.name)
	if !ok || len(bound) != len(target.args) {
		return actual
	}
	view := typeInfo{name: target.name, known: true, args: make([]typeInfo, len(bound))}
	for i, arg := range bound {
		if arg != nil {
			view.args[i] = *arg
		}
	}
	return view
}

// callArgumentsBaseCompatible mirrors callArgumentsCompatible but compares only
// the base type names (ignoring collection element args), matching what the
// bytecode compiler resolves at compile time.
func (a *Analyzer) callArgumentsBaseCompatible(args, parameters []typeInfo, minArgs int) bool {
	return a.argumentsFit(args, parameters, minArgs, func(param, arg typeInfo) bool {
		return !a.classValueMisfits(param, arg) && a.isAssignableType(param.name, arg.name)
	})
}

// checkGenericCallInference walks each overload, infers the binding of every
// type parameter T from the argument types, and verifies (a) T is bound to a
// single type across multiple argument positions and (b) the inferred binding
// satisfies the parameter's declared constraint. Only fires when at least one
// overload has type parameters; non-generic overloads are unaffected.
func (a *Analyzer) checkGenericCallInference(call *ast.CallExpression, name string, overloads []methodInfo) {
	// Collect argument types up front.
	args := make([]typeInfo, 0, len(call.Arguments))
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return
		}
		args = append(args, a.expressionTypeName(arg.Value).withoutObservedElements())
	}
	// If a unique overload matches by arity AND has type params, run the
	// inference check on it.
	var generic *methodInfo
	for i := range overloads {
		if len(overloads[i].typeParams) == 0 {
			continue
		}
		if len(overloads[i].parameters) != len(args) {
			continue
		}
		if generic != nil {
			return // ambiguous; let the overload-resolution path report it
		}
		copy := overloads[i]
		generic = &copy
	}
	if generic == nil {
		return
	}
	paramSet := map[string]bool{}
	bindings := map[string]typeInfo{}
	explicit := map[string]bool{}
	for i, tp := range generic.typeParams {
		paramSet[strings.ToLower(tp.name)] = true
		if i < len(call.TypeArguments) && call.TypeArguments[i] != nil {
			bindings[strings.ToLower(tp.name)] = a.typeInfoFromRef(call.TypeArguments[i])
			explicit[strings.ToLower(tp.name)] = true
		}
	}
	for i, paramType := range generic.parameters {
		if i >= len(args) {
			break
		}
		actual := args[i]
		if !actual.known {
			continue
		}
		// An explicitly bound bare T is a scalar slot, so an int argument widens into it.
		if key := strings.ToLower(paramType.name); explicit[key] && len(paramType.args) == 0 && a.isAssignableType(bindings[key].name, actual.name) {
			continue
		}
		a.inferTypeBinding(paramType, actual, paramSet, bindings, name, tokenOfExpression(call))
	}
	for _, tp := range generic.typeParams {
		key := strings.ToLower(tp.name)
		bound, ok := bindings[key]
		if !ok || !bound.known {
			continue
		}
		if !tp.constraint.known || tp.constraint.name == "any" {
			continue
		}
		if a.constraintRuledOut(tp.constraint, bound) {
			a.errorAt(tokenOfExpression(call), "type parameter %s of %s is inferred as %s which does not satisfy constraint %s",
				tp.name, name, bound.display(), tp.constraint.display())
		}
	}
}

// inferTypeBinding walks paramType (a parameter's declared type) alongside
// actual (an argument's inferred type). When paramType is a bare type-parameter
// reference (its name matches a key in paramSet), bind it to actual. If a
// previous binding exists and differs, raise a consistency error. Generic
// argument lists are walked structurally so e.g. `list<T>` paired with
// `list<int>` binds T -> int.
func (a *Analyzer) inferTypeBinding(paramType, actual typeInfo, paramSet map[string]bool, bindings map[string]typeInfo, name string, pos token.Token) {
	a.collectTypeBindings(paramType, actual, paramSet, bindings, func(param string, existing, actual typeInfo) {
		a.errorAt(pos, "type parameter %s of %s is bound to both %s and %s", param, name, existing.display(), actual.display())
	})
}

// strictAssignableType is isAssignableType without int widening, for comparing two inferred bindings.
func (a *Analyzer) strictAssignableType(target, actual string) bool {
	strict := a.strictNumerics
	a.strictNumerics = true
	defer func() { a.strictNumerics = strict }()
	return a.isAssignableType(target, actual)
}

func (a *Analyzer) collectTypeBindings(paramType, actual typeInfo, paramSet map[string]bool, bindings map[string]typeInfo, conflict func(param string, existing, actual typeInfo)) {
	if !paramType.known || !actual.known || strings.EqualFold(actual.name, "any") {
		return
	}
	key := strings.ToLower(paramType.name)
	if paramSet[key] {
		if existing, ok := bindings[key]; ok && existing.known {
			if conflict != nil && !sameTypeInfo(existing, actual) && !a.strictAssignableType(existing.name, actual.name) && !a.strictAssignableType(actual.name, existing.name) {
				conflict(paramType.name, existing, actual)
			}
			return
		}
		bindings[key] = actual
		return
	}
	if paramType.signature != nil {
		// A contradicting callback is reported once, by the argument check against the substituted signature.
		if conflict == nil {
			a.collectSignatureBindings(paramType.signature, actual, paramSet, bindings)
		}
		return
	}
	// Structural walk for generic containers: list<T>, dict<K,V>, Box<T>, etc.
	if len(paramType.args) > 0 && len(actual.args) == len(paramType.args) {
		for i := range paramType.args {
			a.collectTypeBindings(paramType.args[i], actual.args[i], paramSet, bindings, conflict)
		}
	}
}

// checkFunctionCallTypeArgs flags explicit call-site type arguments (firstMatch<float>(...)) that contradict the actual arguments.
func (a *Analyzer) checkFunctionCallTypeArgs(call *ast.CallExpression, name string, overloads []methodInfo) {
	if len(call.TypeArguments) == 0 {
		return
	}
	args, ok := a.positionalArgTypes(call)
	if !ok {
		return
	}
	var generic *methodInfo
	for i := range overloads {
		if len(overloads[i].typeParams) == 0 || len(overloads[i].parameters) != len(args) {
			continue
		}
		if generic != nil {
			return // ambiguous; overload resolution reports it
		}
		dup := overloads[i]
		generic = &dup
	}
	if generic == nil {
		return
	}
	names := make([]string, len(generic.typeParams))
	for i, tp := range generic.typeParams {
		names[i] = tp.name
	}
	a.validateExplicitTypeArgs(name, call.Token, names, generic.parameters, args, call.TypeArguments)
}

// checkMethodCallTypeArgs applies the same explicit-type-argument validation to obj.method<float>(...) calls.
func (a *Analyzer) checkMethodCallTypeArgs(call *ast.CallExpression) {
	if len(call.TypeArguments) == 0 || a.classMethodSigs == nil {
		return
	}
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil || selector.Optional {
		return
	}
	receiverType := a.receiverTypeName(selector.Object)
	if !receiverType.known || receiverType.nullable {
		return
	}
	sigs, ok := a.classMethodSigs(receiverType.name, strings.ToLower(selector.Name.Value), a.methodReceiverArgs(receiverType))
	if !ok {
		return
	}
	args, ok := a.positionalArgTypes(call)
	if !ok {
		return
	}
	var sig *MethodSignature
	for i := range sigs {
		if len(sigs[i].TypeParams) == 0 || sigs[i].Variadic || len(sigs[i].Params) != len(args) {
			continue
		}
		if sig != nil {
			return // ambiguous
		}
		dup := sigs[i]
		sig = &dup
	}
	if sig == nil {
		return
	}
	params := make([]typeInfo, len(sig.Params))
	for i, pref := range sig.Params {
		params[i] = a.typeInfoFromRef(pref)
	}
	a.validateExplicitTypeArgs(receiverType.name+"."+selector.Name.Value, selector.Name.Token, sig.TypeParams, params, args, call.TypeArguments)
}

// positionalArgTypes returns the inferred type of each call argument; ok=false when any argument is named or spread.
func (a *Analyzer) positionalArgTypes(call *ast.CallExpression) ([]typeInfo, bool) {
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Spread {
			return nil, false
		}
	}
	args := make([]typeInfo, len(call.Arguments))
	for i, arg := range call.Arguments {
		args[i] = a.expressionTypeName(arg.Value)
	}
	return args, true
}

// validateExplicitTypeArgs binds typeArgs to the named type params, substitutes them through params, and flags a mismatched actual argument.
func (a *Analyzer) validateExplicitTypeArgs(name string, tok token.Token, typeParamNames []string, params, args []typeInfo, typeArgs []*ast.TypeRef) {
	if len(typeArgs) > len(typeParamNames) {
		a.errorAt(tok, "%s has %d type parameter(s) but %d type argument(s) were given", name, len(typeParamNames), len(typeArgs))
		return
	}
	paramSet := map[string]bool{}
	for _, n := range typeParamNames {
		paramSet[strings.ToLower(n)] = true
	}
	bindings := map[string]typeInfo{}
	for i, ref := range typeArgs {
		if ref == nil || i >= len(typeParamNames) {
			continue
		}
		if ti := a.typeInfoFromRef(ref); ti.known {
			bindings[strings.ToLower(typeParamNames[i])] = ti
		}
	}
	if len(bindings) == 0 {
		return
	}
	for i, p := range params {
		if i >= len(args) {
			break
		}
		sub, ok := substituteTypeParam(p, bindings, paramSet)
		if !ok || !sub.known || strings.EqualFold(sub.name, "any") {
			continue
		}
		actual := args[i]
		if !actual.known || actual.name == "null" || strings.EqualFold(actual.name, "any") {
			continue
		}
		if !a.isAssignable(sub, actual) {
			a.errorAt(tok, "%s: cannot pass %s as %s required by the explicit type argument", name, actual.display(), sub.display())
			return
		}
	}
}

// substituteTypeParam replaces type-parameter references in ti (recursing through args, so list<T> becomes list<float>); ok=false if an unbound parameter is referenced.
func substituteTypeParam(ti typeInfo, bindings map[string]typeInfo, paramSet map[string]bool) (typeInfo, bool) {
	key := strings.ToLower(ti.name)
	if paramSet[key] {
		bound, ok := bindings[key]
		if !ok {
			return ti, false
		}
		return bound.orNull(ti.nullable), true
	}
	if len(ti.args) == 0 {
		return ti, true
	}
	out := ti
	out.args = make([]typeInfo, len(ti.args))
	for i, arg := range ti.args {
		sub, ok := substituteTypeParam(arg, bindings, paramSet)
		if !ok {
			return ti, false
		}
		out.args[i] = sub
	}
	return out, true
}

func (a *Analyzer) unionMembers(ref *ast.TypeRef) []typeInfo {
	if ref != nil && ref.Operator == "|" {
		return append(a.unionMembers(ref.Left), a.unionMembers(ref.Right)...)
	}
	return []typeInfo{a.typeInfoFromRef(ref)}
}

func (a *Analyzer) intersectionMembers(ref *ast.TypeRef) []typeInfo {
	if ref != nil && ref.Operator == "&" {
		return append(a.intersectionMembers(ref.Left), a.intersectionMembers(ref.Right)...)
	}
	return []typeInfo{a.typeInfoFromRef(ref)}
}

func integerLiteralParameterType(info typeInfo) string {
	var ref func(typeInfo) *ast.TypeRef
	ref = func(t typeInfo) *ast.TypeRef {
		if len(t.union) == 0 {
			return &ast.TypeRef{Name: t.name}
		}
		var out *ast.TypeRef
		for _, member := range t.union {
			if out == nil {
				out = ref(member)
			} else {
				out = &ast.TypeRef{Operator: "|", Left: out, Right: ref(member)}
			}
		}
		return out
	}
	return ast.IntegerLiteralTarget(ref(info))
}

func unionWidensLiteral(members []typeInfo, expr ast.Expression) bool {
	target := integerLiteralParameterType(typeInfo{union: members})
	return isNumericLiteralWidening(target, expr)
}

// unionAccepts reports whether arg fits some member of a union parameter; an unknown member may accept anything.
func (a *Analyzer) unionAccepts(members []typeInfo, arg typeInfo) bool {
	if arg.name == "int" && !a.strictNumerics {
		saved := a.strictNumerics
		a.strictNumerics = true
		exact := a.unionAccepts(members, arg)
		a.strictNumerics = saved
		return exact || unionWidensInt(members)
	}
	for _, member := range members {
		if len(member.intersection) > 0 {
			if a.intersectionAccepts(member.intersection, arg, a.isAssignable) {
				return true
			}
			continue
		}
		if !member.known || member.name == "any" {
			return true
		}
		if arg.name == "null" {
			if member.nullable || member.name == "null" {
				return true
			}
			continue
		}
		if a.isAssignable(member, arg) {
			return true
		}
	}
	return false
}

// unionWidensInt reports a union with exactly one numeric arm an int can widen to.
func unionWidensInt(members []typeInfo) bool {
	target := ""
	for _, member := range members {
		if len(member.intersection) > 0 || len(member.args) > 0 {
			continue
		}
		if member.name == "decimal" || member.name == "float" {
			if target != "" && target != member.name {
				return false
			}
			target = member.name
		}
	}
	return target != ""
}

func (a *Analyzer) callArgumentsCompatible(args, parameters []typeInfo, minArgs int) bool {
	return a.argumentsFit(args, parameters, minArgs, a.isAssignable)
}

// argumentsFit is the one argument rule for every call: a nullable argument fits where its non-null type does, since only an actual null fails at run time.
func (a *Analyzer) argumentsFit(args, parameters []typeInfo, minArgs int, assignable func(param, arg typeInfo) bool) bool {
	if len(args) < minArgs || len(args) > len(parameters) {
		return false
	}
	for i, arg := range args {
		if len(parameters[i].intersection) > 0 && arg.known {
			if !a.intersectionAccepts(parameters[i].intersection, arg, assignable) {
				return false
			}
			continue
		}
		if len(parameters[i].union) > 0 && arg.known {
			if !a.unionAccepts(parameters[i].union, arg) {
				return false
			}
			continue
		}
		if !parameters[i].known || !arg.known {
			return false
		}
		if arg.name == "null" {
			if !parameters[i].nullable && parameters[i].name != "any" {
				return false
			}
			continue
		}
		if parameters[i].name != "any" && !assignable(parameters[i], arg) {
			return false
		}
	}
	return true
}

// intersectionAccepts reports whether arg fits every member of an intersection parameter; an unknown member may accept anything.
func (a *Analyzer) intersectionAccepts(members []typeInfo, arg typeInfo, assignable func(param, arg typeInfo) bool) bool {
	for _, member := range members {
		if !member.known && len(member.union) == 0 && len(member.intersection) == 0 {
			continue
		}
		if !a.argumentsFit([]typeInfo{arg}, []typeInfo{member}, 0, assignable) {
			return false
		}
	}
	return true
}

// nullableArgsExact reports whether no non-null parameter receives a nullable argument, to prefer the overload declaring the nullability.
func nullableArgsExact(args, parameters []typeInfo) bool {
	for i, arg := range args {
		if i < len(parameters) && arg.nullable && !parameters[i].nullable && len(parameters[i].union) == 0 && len(parameters[i].intersection) == 0 && parameters[i].name != "any" {
			return false
		}
	}
	return true
}

// An async non-generator call yields Task<declared return>, never the declared type itself.
func (a *Analyzer) callReturnTypeCompatible(expected typeInfo, overload methodInfo) bool {
	if overload.untypedReturn {
		return true
	}
	if !overload.async || overload.generator {
		if overload.async && strings.EqualFold(expected.name, "Task") {
			return false
		}
		return a.returnTypeCompatible(expected, overload.returnType)
	}
	if expected.name == "any" {
		return true
	}
	if !strings.EqualFold(expected.name, "Task") {
		return false
	}
	if len(expected.args) == 0 || !overload.returnType.known {
		return true
	}
	return a.returnTypeCompatible(expected.args[0], overload.returnType)
}

func (a *Analyzer) returnTypeCompatible(expected, actual typeInfo) bool {
	if expected.name == "any" {
		return true
	}
	// An `any` actual is statically opaque; runtime validation owns it.
	if actual.known && strings.EqualFold(actual.name, "any") {
		return true
	}
	if !actual.known {
		return expected.nullable
	}
	if !expected.nullable && actual.nullable {
		return false
	}
	return a.isAssignable(expected, actual)
}

// checkDecimalFloatMix statically flags decimal+float arithmetic (the runtime precision wall) when both operand types are known.
func (a *Analyzer) checkDecimalFloatMix(expr *ast.InfixExpression) {
	switch expr.Operator {
	case "+", "-", "*", "/", "//", "%", "**":
	default:
		return
	}
	lt := a.expressionTypeName(expr.Left)
	rt := a.expressionTypeName(expr.Right)
	if !lt.known || !rt.known {
		return
	}
	if (lt.name == "decimal" && rt.name == "float") || (lt.name == "float" && rt.name == "decimal") {
		a.errorAt(expr.Token, "cannot mix decimal and float in %s (got %s and %s): cast one side - 'as float' drops decimal exactness, 'as decimal' adopts the float's imprecision", expr.Operator, lt.name, rt.name)
	}
}

// checkCollectionOperator flags arithmetic and bitwise operators with a
// list, dict or set operand: both backends throw "unsupported operands"
// for them (comparison operators are fine).
func (a *Analyzer) checkCollectionOperator(expr *ast.InfixExpression) {
	switch expr.Operator {
	case "+", "-", "*", "/", "//", "%", "**", "|", "&", "^", "<<", ">>":
	default:
		return
	}
	lt := a.expressionTypeName(expr.Left)
	rt := a.expressionTypeName(expr.Right)
	lc := lt.known && !lt.nullable && collectionKind(lt.name) != ""
	rc := rt.known && !rt.nullable && collectionKind(rt.name) != ""
	if !lc && !rc {
		return
	}
	// A class on the left may overload the operator (__add and so on) for a
	// collection argument; only a primitive left operand is certain to fail.
	if !lc && !(lt.known && isPrimitiveOperand(lt.name)) {
		return
	}
	if expr.Operator == "+" && lc && rc && collectionKind(lt.name) == "list" && collectionKind(rt.name) == "list" {
		a.errorAt(expr.Token, "cannot use + on %s and %s: lists have no + operator; copy one and extend it instead (let all = a.copy(); all.extend(b);)", lt.display(), rt.display())
		return
	}
	a.errorAt(expr.Token, "cannot use %s on %s and %s: lists, dicts and sets have no arithmetic or bitwise operators", expr.Operator, lt.display(), rt.display())
}

// checkPrimitiveOperands flags an arithmetic or bitwise operator over two statically known primitives the runtime rejects.
func (a *Analyzer) checkPrimitiveOperands(expr *ast.InfixExpression) {
	lt := a.expressionTypeName(expr.Left)
	rt := a.expressionTypeName(expr.Right)
	if !lt.known || !rt.known || lt.nullable || rt.nullable || !isPrimitiveOperand(lt.name) || !isPrimitiveOperand(rt.name) {
		return
	}
	if accepted, applies := primitiveOperatorAccepts(expr.Operator, lt.name, rt.name); applies && !accepted {
		a.errorAt(expr.Token, "unsupported operands for %s: %s and %s", expr.Operator, lt.name, rt.name)
	}
}

// primitiveOperatorAccepts mirrors the runtime's binary operators; decimal/float mixing is left to checkDecimalFloatMix.
func primitiveOperatorAccepts(op, left, right string) (accepted, applies bool) {
	numeric := numericRank(typeInfo{name: left, known: true}) > 0 && numericRank(typeInfo{name: right, known: true}) > 0
	switch op {
	case "+":
		return numeric || (left == "string" && right == "string"), true
	case "-", "*", "/", "//", "%", "**":
		return numeric, true
	case "&", "|", "^", "<<", ">>":
		return left == "int" && right == "int", true
	}
	return false, false
}

const (
	conditionMessage = "condition must be bool, got %s"
	notMessage       = "! expects bool, got %s"
)

// checkBoolCondition reports a condition whose static type is a built-in that is never bool; warn marks operands the runtime may skip.
func (a *Analyzer) checkBoolCondition(expr ast.Expression, tok token.Token, format string, warn bool) {
	if expr == nil {
		return
	}
	t := a.expressionTypeName(expr)
	if !t.known || len(t.union) > 0 || !isNeverBool(t.name) {
		return
	}
	if warn {
		a.warningAt(tok, format, t.name)
		return
	}
	a.errorAt(tok, format, t.name)
}

func (a *Analyzer) checkAssertCondition(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok || ident.Value != "assert" || len(call.Arguments) == 0 {
		return
	}
	if _, shadowed := a.lookup("assert"); shadowed {
		return
	}
	if _, declared := a.functions["assert"]; declared {
		return
	}
	a.checkBoolCondition(call.Arguments[0].Value, call.Token, "assert condition must be bool, got %s", false)
}

func isNeverBool(name string) bool {
	switch name {
	case "int", "float", "decimal", "string", "bytes", "list", "dict", "set", "null":
		return true
	}
	return false
}

func isPrimitiveOperand(name string) bool {
	switch name {
	case "int", "float", "decimal", "string", "bool", "bytes":
		return true
	}
	return false
}

// collectionKind is "list", "dict" or "set" for those types (with or
// without type arguments), else "".
func collectionKind(name string) string {
	base := name
	if lt := strings.IndexByte(base, '<'); lt >= 0 {
		base = base[:lt]
	}
	// Exact, lowercase: a user class named List or Set is not a built-in.
	switch strings.TrimSpace(base) {
	case "list", "dict", "set":
		return strings.TrimSpace(base)
	}
	return ""
}

func (a *Analyzer) analyzeExpression(expr ast.Expression) {
	if a.exprTypes != nil && expr != nil {
		a.recordExprType(expr)
		a.recordSkippedExpression(expr)
	}
	switch expr := expr.(type) {
	case *ast.Identifier:
		a.checkBindingNotDestroyed(expr)
		a.noteTypeParamValueUse(expr.Value)
		if _, shadowed := a.lookup(expr.Value); a.moduleAliases[expr.Value] && !shadowed {
			a.errorAt(expr.Token, "'%s' is a module, not a value; reference its members as '%s.<name>' or alias the import with 'import %s as <name>'", expr.Value, expr.Value, expr.Value)
		}
	case *ast.AssignmentExpression:
		a.analyzeAssignment(expr)
	case *ast.FunctionLiteral:
		a.analyzeFunctionLiteral(expr)
	case *ast.InfixExpression:
		a.analyzeExpression(expr.Left)
		switch expr.Operator {
		// instanceof's right operand is a type reference, not a value.
		case "instanceof":
		case "&&":
			cons, _ := a.narrowingsForCondition(expr.Left)
			a.analyzeExpressionWithNarrowing(expr.Right, cons)
			a.checkBoolCondition(expr.Left, expr.Token, conditionMessage, false)
			a.checkBoolCondition(expr.Right, expr.Token, conditionMessage, true)
		case "||":
			_, alt := a.narrowingsForCondition(expr.Left)
			a.analyzeExpressionWithNarrowing(expr.Right, alt)
			a.checkBoolCondition(expr.Left, expr.Token, conditionMessage, false)
			a.checkBoolCondition(expr.Right, expr.Token, conditionMessage, true)
		default:
			a.analyzeExpression(expr.Right)
		}
		a.checkDecimalFloatMix(expr)
		a.checkCollectionOperator(expr)
		a.checkPrimitiveOperands(expr)
		if expr.Operator == "//" || expr.Operator == "%" || expr.Operator == "/" {
			if lit, ok := expr.Right.(*ast.IntegerLiteral); ok && strings.Trim(lit.Value, "0_") == "" {
				a.ruleWarningAt(expr.Token, "div-by-zero", "%q by literal zero always throws at runtime", expr.Operator)
			}
		}
	case *ast.PrefixExpression:
		if ast.IsIncrementOperator(expr.Operator) {
			a.analyzeIncrement(expr.Right, expr.Operator, expr.Token)
			break
		}
		a.analyzeExpression(expr.Right)
		if expr.Operator == "!" {
			a.checkBoolCondition(expr.Right, expr.Token, notMessage, false)
		}
	case *ast.PostfixExpression:
		a.analyzeIncrement(expr.Left, expr.Operator, expr.Token)
	case *ast.MatchExpression:
		a.analyzeExpression(expr.Expr)
		a.checkMatchExhaustiveness(expr.Expr, expr.Cases, expr.Token)
		for i := range expr.Cases {
			a.analyzeMatchCase(&expr.Cases[i], nil)
		}
	case *ast.TernaryExpression:
		a.analyzeExpression(expr.Condition)
		a.checkBoolCondition(expr.Condition, expr.Token, conditionMessage, false)
		cons, alt := a.narrowingsForCondition(expr.Condition)
		a.analyzeExpressionWithNarrowing(expr.ThenExpr, cons)
		a.analyzeExpressionWithNarrowing(expr.ElseExpr, alt)
	case *ast.InterpolatedString:
		for _, part := range expr.Parts {
			a.analyzeExpression(part)
		}
	case *ast.FormattedInterpolation:
		a.analyzeExpression(expr.Value)
	case *ast.CastExpression:
		a.analyzeExpression(expr.Value)
		a.checkImpossibleCast(expr)
	case *ast.AwaitExpression:
		a.analyzeExpression(expr.Value)
	case *ast.SpreadExpression:
		a.analyzeExpression(expr.Value)
	case *ast.RangeExpression:
		a.analyzeExpression(expr.Start)
		a.analyzeExpression(expr.End)
		a.analyzeExpression(expr.Step)
	case *ast.PipeExpression:
		a.analyzeExpression(expr.Left)
		if call, ok := ast.LowerPipe(expr); ok {
			a.warnBuiltinCalledInstead(call.Callee)
		}
		// The piped value becomes the first argument, so a call on the right is not checked as written.
		if call, ok := expr.Right.(*ast.CallExpression); ok {
			a.deferredCallee = call.Callee
			if !a.isModuleValueRef(call.Callee) {
				a.analyzeExpression(call.Callee)
			}
			for _, arg := range call.Arguments {
				a.analyzeExpression(arg.Value)
			}
		} else if !a.isModuleValueRef(expr.Right) {
			a.deferredCallee = expr.Right
			a.analyzeExpression(expr.Right)
		}
	case *ast.ListComprehension:
		a.analyzeComprehension(expr.Clauses, expr.Body)
	case *ast.SetComprehension:
		a.analyzeComprehension(expr.Clauses, expr.Body)
	case *ast.DictComprehension:
		a.analyzeComprehension(expr.Clauses, expr.KeyBody, expr.ValueBody)
	case *ast.GeneratorComprehension:
		a.analyzeComprehension(expr.Clauses, expr.Body)
	case *ast.SelectorExpression:
		a.checkUnimportedModuleSelector(expr)
		a.checkHiddenModuleMember(expr)
		if !a.isModuleValueRef(expr.Object) {
			a.analyzeExpression(expr.Object)
		}
		static := a.checkStaticViaInstance(expr, false)
		if expr != a.callee {
			a.checkTypeValueMemberRead(expr)
		}
		if !static && expr != a.deferredCallee && (expr != a.callee || expr.Parenthesized) {
			a.checkUnknownField(expr, "__get")
		}
	case *ast.IndexExpression:
		a.analyzeExpression(expr.Left)
		a.analyzeExpression(expr.Index)
	case *ast.CallExpression:
		outer := a.callee
		a.callee = expr.Callee
		a.analyzeExpression(expr.Callee)
		a.callee = outer
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			a.checkBareCalleeKnown(ident)
		}
		a.warnBuiltinCalledInstead(expr.Callee)
		moduleArgAllowed := callAcceptsModuleArg(expr.Callee)
		for _, arg := range expr.Arguments {
			if moduleArgAllowed && a.isModuleValueRef(arg.Value) {
				continue
			}
			a.analyzeExpression(arg.Value)
		}
		a.recordArrowHints(expr)
		a.recordElementHints(expr)
		a.checkAssertCondition(expr)
		a.checkTypedCollectionMethodCall(expr)
		a.checkPrimitiveMethodCall(expr)
		a.checkMethodValueMethodCall(expr)
		a.checkNativeCallArity(expr)
		a.checkNativeCallArgTypes(expr)
		a.checkClassMethodCall(expr)
		a.checkImportedCallArgs(expr)
		a.checkLocalSpreadCall(expr)
		a.checkNestedFunctionCall(expr)
		a.checkMethodValueCall(expr)
		a.checkMethodCallTypeArgs(expr)
		a.checkConstructorTypeArgs(expr)
		a.checkConstructorlessCall(expr)
		a.checkErrorMessageArgType(expr)
		a.validateCallArgs(expr)
		a.checkBranchedCallArgs(expr)
		a.checkDeprecatedCall(expr)
		a.checkOversizedFloatCallLiterals(expr)
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			if overloads := a.moduleFunctions(ident.Value); len(overloads) > 0 {
				a.noteUntypedGenericCall(expr, ident)
				a.checkGenericCallInference(expr, ident.Value, overloads)
				a.checkFunctionCallTypeArgs(expr, ident.Value, overloads)
			}
		}
	case *ast.ListLiteral:
		for _, element := range expr.Elements {
			a.analyzeExpression(element)
		}
	case *ast.DictLiteral:
		for _, entry := range expr.Entries {
			a.analyzeExpression(entry.Key)
			a.analyzeExpression(entry.Value)
		}
	case *ast.SetLiteral:
		for _, element := range expr.Elements {
			a.analyzeExpression(element)
		}
	case *ast.PartialExpression:
		a.warnBuiltinCalledInstead(expr.Callee)
		a.deferredCallee = expr.Callee
		a.analyzeExpression(expr.Callee)
		for _, arg := range expr.Arguments {
			if !arg.Hole {
				a.analyzeExpression(arg.Value)
			}
		}
	}
}

func (a *Analyzer) isModuleValueRef(expr ast.Expression) bool {
	ident, ok := expr.(*ast.Identifier)
	return ok && a.moduleAliases[ident.Value]
}

// checkUnimportedModuleSelector errors when a known engine module name is the base of a selector without an import; the VM resolved pure natives bare while the evaluator threw at runtime (import required as of 1.19.0).
func (a *Analyzer) checkUnimportedModuleSelector(expr *ast.SelectorExpression) {
	ident, ok := expr.Object.(*ast.Identifier)
	if !ok {
		return
	}
	name := ident.Value
	switch name {
	case "string", "bytes", "int", "float", "decimal", "bool", "list", "dict", "set", "any", "null", "void", "this", "parent":
		return
	}
	if a.moduleAliases[name] || a.importedNames[name] {
		return
	}
	if _, declared := a.declaredNames[name]; declared {
		return
	}
	if _, bound := a.lookup(name); bound {
		return
	}
	if _, isClass := a.classes[name]; isClass {
		return
	}
	if _, isEnum := a.enums[name]; isEnum {
		return
	}
	for alias := range a.moduleAliases {
		if strings.HasPrefix(alias, name+".") {
			return
		}
	}
	if !native.IsNativeModule(name) {
		return
	}
	a.errorAt(ident.Token, "module %q is used without an import; add 'import %s;'", name, name)
}

// checkQualifiedTypeImported reports a module-qualified parent or interface whose module is not imported; only the VM could otherwise resolve it.
func (a *Analyzer) checkQualifiedTypeImported(ref *ast.TypeRef) {
	if ref == nil || ref.Operator != "" {
		return
	}
	dot := strings.LastIndex(ref.Name, ".")
	if dot <= 0 {
		return
	}
	qualifier := ref.Name[:dot]
	if a.moduleAliases[qualifier] || a.importedNames[qualifier] {
		return
	}
	if _, bound := a.lookup(qualifier); bound {
		return
	}
	if _, declared := a.declaredNames[qualifier]; declared {
		return
	}
	for _, path := range a.aliasModules {
		if path == qualifier {
			return
		}
	}
	a.errorAt(ref.Token, "module %q is used without an import; add 'import %s;'", qualifier, qualifier)
}

// dir(M) accepts a module name as its argument.
func callAcceptsModuleArg(callee ast.Expression) bool {
	ident, ok := callee.(*ast.Identifier)
	return ok && ident.Value == "dir"
}

// checkBindingNotDestroyed emits a diagnostic when the identifier
// resolves to a binding that has been retired by `del`.
func (a *Analyzer) checkBindingNotDestroyed(ident *ast.Identifier) {
	if ident == nil {
		return
	}
	info, ok := a.lookup(ident.Value)
	if !ok || !info.destroyed {
		return
	}
	a.errorAt(ident.Token, "use of destroyed binding %q", ident.Value)
}

// markBindingDestroyed walks scopes inner-to-outer to find the
// binding for `name` and flips its destroyed flag. Called by the
// `del x` statement's analyzer hook.
// checkBareCalleeKnown errors on a call to a bare name declared nowhere in
// the file, so the evaluator path rejects what the bytecode compiler
// already rejects. The declared-anywhere set (not lexical scope) keeps it
// free of false positives from the analyzer's partial scope tracking.
func (a *Analyzer) checkBareCalleeKnown(ident *ast.Identifier) {
	name := ident.Value
	if name == "" || name == "this" {
		return
	}
	if _, ok := a.declaredNames[name]; ok {
		return
	}
	if _, ok := a.lookup(name); ok {
		return
	}
	if a.typeParamScope[name] > 0 {
		return
	}
	if _, ok := a.functions[strings.ToLower(name)]; ok {
		return
	}
	if _, ok := a.classes[name]; ok {
		return
	}
	if _, ok := a.interfaces[name]; ok {
		return
	}
	if _, ok := a.enums[name]; ok {
		return
	}
	if _, ok := a.aliases[strings.ToLower(name)]; ok {
		return
	}
	if _, ok := ambientErrorClasses[name]; ok {
		return
	}
	if a.importedNames[name] || a.moduleAliases[name] {
		return
	}
	for _, builtin := range native.BareBuiltins {
		if builtin == name {
			return
		}
	}
	a.errorAt(ident.Token, "unknown function %q", name)
}

// warnBuiltinCalledInstead reports a call the author probably meant for their own function: both runtimes run the builtin.
func (a *Analyzer) warnBuiltinCalledInstead(callee ast.Expression) {
	ident, ok := callee.(*ast.Identifier)
	if !ok || ident.Value == "parent" || !slices.Contains(native.BareBuiltins, ident.Value) {
		return
	}
	if name := ident.Value; a.namesOwnFunction(name) {
		a.warningAt(ident.Token, "%s(...) calls the builtin %s, not the function of that name here; choose another name", name, name)
	}
}

func (a *Analyzer) namesOwnFunction(name string) bool {
	if info, ok := a.lookup(name); ok {
		if info.imported {
			return a.importsFunction(info.importedMember, name)
		}
		return info.functionDeclaration != nil || info.functionLiteral != nil || info.signature != nil || info.name == "func" || info.name == "callable"
	}
	if a.importedNames[name] {
		return a.importsFunction(a.fromImports[name], name)
	}
	if slices.ContainsFunc(a.functions[strings.ToLower(name)], func(fn methodInfo) bool { return fn.name == name }) {
		return true
	}
	// A function body may call a closure that the file declares further down.
	return slices.ContainsFunc(a.program.Statements, func(stmt ast.Statement) bool {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		decl, ok := stmt.(*ast.DeclarationStatement)
		if !ok || decl.Name == nil || decl.Name.Value != name {
			return false
		}
		_, closure := decl.Value.(*ast.FunctionLiteral)
		return closure
	})
}

// importsFunction reports whether the from-import of member ("module.name") as local is known to bring in a function.
func (a *Analyzer) importsFunction(member, local string) bool {
	if dot := strings.LastIndexByte(member, '.'); dot > 0 {
		if doc, ok := native.StdlibModuleDoc(member[:dot]); ok {
			if _, function := doc.Functions[member[dot+1:]]; function {
				return true
			}
		}
	}
	if a.moduleFuncSigs == nil {
		return false
	}
	sigs, ok := a.moduleFuncSigs("", local)
	return ok && len(sigs) > 0
}

// collectDeclaredNames gathers every name bound by a declaration anywhere in
// the statement tree, feeding checkBareCalleeKnown's declared-anywhere set.
func collectDeclaredNames(stmts []ast.Statement, into map[string]struct{}) {
	addIdent := func(ident *ast.Identifier) {
		if ident != nil && ident.Value != "" {
			into[ident.Value] = struct{}{}
		}
	}
	var walk func(stmt ast.Statement)
	walkBlock := func(block *ast.BlockStatement) {
		if block != nil {
			collectDeclaredNames(block.Statements, into)
		}
	}
	walk = func(stmt ast.Statement) {
		switch s := stmt.(type) {
		case *ast.DeclarationStatement:
			addIdent(s.Name)
		case *ast.DestructuringStatement:
			for _, name := range s.Names {
				addIdent(name)
			}
		case *ast.FunctionStatement:
			addIdent(s.Name)
			for _, param := range s.Parameters {
				addIdent(param.Name)
			}
			walkBlock(s.Body)
		case *ast.ClassStatement:
			addIdent(s.Name)
			collectDeclaredNames(s.Members, into)
			if s.Destructor != nil {
				walk(s.Destructor)
			}
		case *ast.InterfaceStatement:
			addIdent(s.Name)
		case *ast.EnumStatement:
			addIdent(s.Name)
		case *ast.ExportStatement:
			walk(s.Statement)
		case *ast.InitStatement:
			walkBlock(s.Body)
		case *ast.WithStatement:
			addIdent(s.Name)
			walkBlock(s.Body)
		case *ast.IfStatement:
			walkBlock(s.Consequence)
			for _, elseIf := range s.ElseIfs {
				walkBlock(elseIf.Body)
			}
			walkBlock(s.Alternative)
		case *ast.WhileStatement:
			walkBlock(s.Body)
		case *ast.ForStatement:
			addIdent(s.VarName)
			for _, name := range s.VarNames {
				addIdent(name)
			}
			if s.Init != nil {
				walk(s.Init)
			}
			walkBlock(s.Body)
		case *ast.TryStatement:
			walkBlock(s.Body)
			for _, catch := range s.Catches {
				addIdent(catch.Name)
				walkBlock(catch.Body)
			}
			walkBlock(s.Finally)
		case *ast.MatchStatement:
			for _, matchCase := range s.Cases {
				addIdent(matchCase.Name)
				walkBlock(matchCase.Body)
			}
		case *ast.SelectStatement:
			for _, selectCase := range s.Cases {
				if selectCase.Binding != "" {
					into[selectCase.Binding] = struct{}{}
				}
				walkBlock(selectCase.Body)
			}
			walkBlock(s.Default)
		case *ast.BlockStatement:
			walkBlock(s)
		}
	}
	for _, stmt := range stmts {
		walk(stmt)
	}
}

// isDeclarationName reports whether name binds a class, function, enum, or
// interface declaration (vs a variable). Class/enum/interface declarations
// bind a typeInfo whose name equals the declared name.
func (a *Analyzer) isDeclarationName(name string, info typeInfo) bool {
	if _, ok := a.functions[name]; ok {
		return true
	}
	if _, ok := a.classes[name]; ok {
		return true
	}
	if _, ok := a.interfaces[name]; ok {
		return true
	}
	return info.name == name
}

func (a *Analyzer) markBindingDestroyed(name string) bool {
	for i := len(a.scopes) - 1; i >= 0; i-- {
		if entry, ok := a.scopes[i][name]; ok {
			if !entry.destroyed {
				a.destroyed = append(a.destroyed, destroyedBinding{scope: i, name: name})
			}
			entry.destroyed = true
			a.scopes[i][name] = entry
			return true
		}
	}
	return false
}

func (a *Analyzer) analyzeIncrement(operand ast.Expression, operator string, tok token.Token) {
	if _, err := ast.LowerIncrement(operand, operator, tok); err != nil {
		a.errorAt(tok, "%s", err.Error())
		a.analyzeExpression(operand)
		return
	}
	a.analyzeAssignment(ast.IncrementAsCompound(operand, operator, tok))
}

func (a *Analyzer) analyzeAssignment(expr *ast.AssignmentExpression) {
	a.analyzeExpression(expr.Value)
	a.recordAssignmentHints(expr)
	if a.reportUnknownModuleMemberWrite(expr.Left) {
		return
	}
	switch target := expr.Left.(type) {
	case *ast.SelectorExpression:
		a.analyzeExpression(target.Object)
	case *ast.IndexExpression:
		a.analyzeExpression(target.Left)
		a.analyzeExpression(target.Index)
		a.checkIndexWrite(target, expr.Value)
	}
	if selector, ok := expr.Left.(*ast.SelectorExpression); ok {
		// A compound assignment reads the member first; that read already reported.
		if infix, compound := expr.Value.(*ast.InfixExpression); compound && infix.Left == expr.Left {
			if infix.Operator == "??" {
				a.checkFieldAssignment(selector, expr.Value)
			}
			return
		}
		if a.checkStaticViaInstance(selector, true) {
			return
		}
		if !a.checkMemberAssignment(selector) {
			a.checkUnknownField(selector, "__set")
		}
		a.checkFieldAssignment(selector, expr.Value)
		return
	}
	if targets, ok := expr.Left.(*ast.ListLiteral); ok {
		names := make([]*ast.Identifier, 0, len(targets.Elements))
		for _, element := range targets.Elements {
			ident, _ := element.(*ast.Identifier)
			if ident != nil && !a.checkNotConstant(ident) {
				a.checkImportedNameWrite(ident)
			}
			names = append(names, ident)
		}
		a.checkDestructuredWrites(names, nil, true, expr.Value)
		a.revertNarrowedTarget(targets)
		return
	}
	ident, ok := expr.Left.(*ast.Identifier)
	if !ok {
		return
	}
	a.checkBindingNotDestroyed(ident)
	if a.checkNotConstant(ident) {
		return
	}
	a.checkImportedNameWrite(ident)
	target, ok := a.lookup(ident.Value)
	if ok && target.declared != nil {
		defer a.narrowAfterAssign(ident.Value, expr.Value)
		target = *target.declared
	} else if ok && target.letType != nil {
		target = *target.letType
	}
	if ok && a.anySourced(expr.Value) {
		defer a.makeLetDynamic(ident.Value)
	}
	if target.functionDeclaration != nil {
		for i := len(a.scopes) - 1; i >= 0; i-- {
			if entry, exists := a.scopes[i][ident.Value]; exists {
				entry.functionDeclaration = nil
				a.scopes[i][ident.Value] = entry
				break
			}
		}
	}
	if !ok || (!target.known && len(target.union) == 0) {
		return
	}
	if target.explicit && len(target.union) == 0 {
		a.checkCallResultInto(target, expr.Value, false, fmt.Sprintf("cannot assign %%s to %s %s", target.display(), ident.Value))
		a.checkLocalCallPartialFit(target, expr.Value, fmt.Sprintf("cannot assign %%s to %s %s", target.display(), ident.Value))
	}
	if isBranchedValue(expr.Value) {
		a.eachAssignedBranch(expr.Value, func(leaf ast.Expression, actual typeInfo) {
			a.checkIdentWrite(ident, target, leaf, actual, tokenOfExpression(leaf))
		})
		return
	}
	a.checkIdentWrite(ident, target, expr.Value, a.expressionTypeName(expr.Value), ident.Token)
}

func isBranchedValue(expr ast.Expression) bool {
	if _, ok := expr.(*ast.TernaryExpression); ok {
		return true
	}
	infix, ok := expr.(*ast.InfixExpression)
	return ok && infix.Operator == "??"
}

// eachAssignedBranch visits each value a conditional or `??` expression may yield, as checkAssignableBranchesIn does.
func (a *Analyzer) eachAssignedBranch(expr ast.Expression, visit func(ast.Expression, typeInfo)) {
	switch e := expr.(type) {
	case *ast.TernaryExpression:
		cons, alt := a.narrowingsForCondition(e.Condition)
		a.withNarrowing(cons, func() { a.eachAssignedBranch(e.ThenExpr, visit) })
		a.withNarrowing(alt, func() { a.eachAssignedBranch(e.ElseExpr, visit) })
		return
	case *ast.InfixExpression:
		if e.Operator == "??" {
			if _, nested := e.Left.(*ast.TernaryExpression); nested {
				a.eachAssignedBranch(e.Left, visit)
			} else if present := a.expressionTypeName(e.Left); present.name != "null" {
				present.nullable = false
				visit(e.Left, present)
			}
			a.eachAssignedBranch(e.Right, visit)
			return
		}
	}
	visit(expr, a.expressionTypeName(expr))
}

// checkIdentWrite checks one value written to a variable of type target, reporting at tok.
func (a *Analyzer) checkIdentWrite(ident *ast.Identifier, target typeInfo, value ast.Expression, actual typeInfo, tok token.Token) {
	if !a.writeRejected(target, value, actual) {
		if actual.known && a.literalWidensToFloat(target, value, actual) {
			a.rejectOversizedFloatLiteral(value)
		}
		return
	}
	if actual.name == "null" && len(target.union) == 0 {
		a.errorAt(tok, "cannot assign null to %s %s", target.name, ident.Value)
		return
	}
	a.errorAt(tok, "cannot assign %s to %s %s", actual.display(), target.display(), ident.Value)
}

func (a *Analyzer) literalWidensToFloat(target typeInfo, value ast.Expression, actual typeInfo) bool {
	if len(target.union) > 0 {
		return !a.unionAccepts(target.union, actual) && unionWidensLiteral(target.union, value) && unionWidensToFloat(target.union)
	}
	return target.name == "float" && isNumericLiteralWidening(target.name, value)
}

// writeRejected reports a statically known value that a slot of type target cannot hold.
func (a *Analyzer) writeRejected(target typeInfo, value ast.Expression, actual typeInfo) bool {
	if target.explicit && a.unionValueMisfits(target, value, actual) {
		return true
	}
	if !actual.known || isAnyType(actual) {
		return false
	}
	if len(target.union) > 0 {
		return !a.unionAccepts(target.union, actual) && !unionWidensLiteral(target.union, value)
	}
	if !target.known || target.name == "any" {
		return false
	}
	if actual.name == "null" {
		return !target.nullable && !target.declaredNullable
	}
	if target.explicit && actual.nullable && !target.nullable && !target.declaredNullable {
		return true
	}
	return !isNumericLiteralWidening(target.name, value) && !a.isAssignable(target, actual)
}

// checkDestructuredWrites checks each statically known element type against its target's declared type.
func (a *Analyzer) checkDestructuredWrites(names []*ast.Identifier, keys []string, isList bool, value ast.Expression) {
	if sources, ok := ast.DestructuringSources(names, keys, isList, value); ok {
		for i, name := range names {
			switch {
			case name == nil:
			case sources[i] != nil:
				a.checkDestructuredWrite(name, a.expressionTypeName(sources[i]), sources[i])
			case !isList:
				a.checkDestructuredWrite(name, typeInfo{name: "null", known: true}, nil)
			}
		}
		return
	}
	if _, ok := value.(*ast.ListLiteral); ok && isList {
		return
	}
	if a.anySourced(value) {
		for _, name := range names {
			if name != nil {
				a.makeLetDynamic(name.Value)
			}
		}
		return
	}
	container := a.expressionTypeName(value)
	if !container.known {
		return
	}
	var element typeInfo
	switch {
	case isList && container.name == "list" && len(container.args) == 1:
		element = container.args[0]
	case !isList && container.name == "dict" && len(container.args) == 2:
		element = container.args[1]
	default:
		return
	}
	for _, name := range names {
		if name != nil {
			a.checkDestructuredWrite(name, element, nil)
		}
	}
}

// checkDestructuredWrite widens an integer-literal source like a plain assignment; source is nil when not a literal element.
func (a *Analyzer) checkDestructuredWrite(ident *ast.Identifier, actual typeInfo, source ast.Expression) {
	target, ok := a.lookup(ident.Value)
	if ok && (isAnyType(actual) || (source != nil && a.anySourced(source))) {
		defer a.makeLetDynamic(ident.Value)
	}
	if !ok || !actual.known || isAnyType(actual) {
		return
	}
	if target.declared != nil {
		target = *target.declared
	} else if target.letType != nil {
		target = *target.letType
	}
	if len(target.union) > 0 {
		if !a.unionAccepts(target.union, actual) {
			if source == nil || !unionWidensLiteral(target.union, source) {
				a.errorAt(ident.Token, "cannot assign %s to %s %s", actual.display(), target.display(), ident.Value)
			} else if unionWidensToFloat(target.union) {
				a.rejectOversizedFloatLiteral(source)
			}
		}
		return
	}
	if !target.known || target.name == "any" {
		return
	}
	if actual.name == "null" {
		if !target.nullable && !target.declaredNullable {
			a.errorAt(ident.Token, "cannot assign null to %s %s", target.name, ident.Value)
		}
		return
	}
	if source != nil && isNumericLiteralWidening(target.name, source) {
		if target.name == "float" {
			a.rejectOversizedFloatLiteral(source)
		}
		return
	}
	if !a.isAssignable(target, actual) {
		a.errorAt(ident.Token, "cannot assign %s to %s %s", actual.display(), target.display(), ident.Value)
	}
}

// checkHiddenModuleMember warns when an untyped local that hides an imported module is used like that module.
func (a *Analyzer) checkHiddenModuleMember(selector *ast.SelectorExpression) {
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || selector.Name == nil || a.moduleMember == nil || !a.moduleAliases[ident.Value] {
		return
	}
	local, shadowed := a.lookup(ident.Value)
	if !shadowed || (local.known && local.name != "any") {
		return
	}
	canonical := a.aliasModules[ident.Value]
	if exists, _ := a.moduleMember(canonical, selector.Name.Value); !exists {
		return
	}
	a.warningAt(selector.Name.Token, "%s.%s reads the local %q, which hides the imported module %q", ident.Value, selector.Name.Value, ident.Value, canonical)
}

// reportUnknownModuleMemberWrite gives a write to a missing module member the same error as reading it.
func (a *Analyzer) reportUnknownModuleMemberWrite(left ast.Expression) bool {
	selector, ok := left.(*ast.SelectorExpression)
	if !ok || a.moduleMember == nil || selector.Name == nil || selector.Optional {
		return false
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || !a.moduleAliases[ident.Value] {
		return false
	}
	if _, shadowed := a.lookup(ident.Value); shadowed {
		return false
	}
	canonical := a.aliasModules[ident.Value]
	if exists, known := a.moduleMember(canonical, selector.Name.Value); exists || !known {
		return false
	}
	note := ""
	if a.moduleNote != nil {
		note = a.moduleNote(canonical)
	}
	a.diagnostics = append(a.diagnostics, Diagnostic{
		Message:  fmt.Sprintf("%s has no exported member %s", canonical, selector.Name.Value) + note,
		Line:     selector.Name.Token.Line,
		Column:   selector.Name.Token.Column,
		Severity: SeverityError,
		Rule:     "import",
	})
	return true
}

// checkNotConstant reports a write to a const binding, matching the evaluator's runtime error.
func (a *Analyzer) checkNotConstant(ident *ast.Identifier) bool {
	target, ok := a.lookup(ident.Value)
	if ok && !target.constant {
		return false
	}
	if !ok {
		if _, hoisted := a.topLevelConsts[ident.Value]; !hoisted {
			return false
		}
	}
	a.errorAt(ident.Token, "cannot assign to constant %q", ident.Value)
	return true
}

func collectTopLevelConsts(stmts []ast.Statement) map[string]struct{} {
	consts := map[string]struct{}{}
	for _, stmt := range stmts {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		if decl, ok := stmt.(*ast.DeclarationStatement); ok && decl.Kind == "const" && decl.Name != nil {
			consts[decl.Name.Value] = struct{}{}
		}
		if ds, ok := stmt.(*ast.DestructuringStatement); ok && ds.Const {
			for _, name := range ds.Names {
				consts[name.Value] = struct{}{}
			}
		}
	}
	return consts
}

// checkImportedNameWrite rejects rebinding a from-imported name that no local declaration shadows.
func (a *Analyzer) checkImportedNameWrite(ident *ast.Identifier) {
	if info, found := a.lookup(ident.Value); found {
		if !info.imported {
			return
		}
	} else if !a.importedNames[ident.Value] {
		return
	}
	a.errorAt(ident.Token, "cannot assign to imported name %q", ident.Value)
}

// checkMemberAssignment reports `obj.name = v` where the resolved class has no such field, matching the runtime unknown-field error.
func (a *Analyzer) checkMemberAssignment(selector *ast.SelectorExpression) bool {
	if a.classSurface == nil || selector.Name == nil || selector.Optional || isSelfReceiver(selector.Object) {
		return false
	}
	recv := a.expressionTypeName(selector.Object)
	if !recv.known || recv.nullable || recv.classValue || namesClassItself(selector.Object, recv.name) {
		return false
	}
	members, resolvable := a.classSurface(recv.name)
	if !resolvable {
		return false
	}
	if _, hasSet := members["__set"]; hasSet {
		return false
	}
	isMethod, present := members[strings.ToLower(selector.Name.Value)]
	if !present {
		a.errorAt(selector.Name.Token, "%s has no field %s", recv.name, selector.Name.Value)
		return true
	}
	if isMethod && (a.namesNoMethod == nil || !a.namesNoMethod(recv.name, selector.Name.Value)) {
		a.errorAt(selector.Name.Token, "%s.%s is a method and cannot be assigned; declare a callable field to swap behaviour", recv.name, selector.Name.Value)
		return true
	}
	return false
}

// checkStaticViaInstance reports a static member reached through a typed instance, which both runtimes reject.
func (a *Analyzer) checkStaticViaInstance(selector *ast.SelectorExpression, write bool) bool {
	if a.classStaticMember == nil || selector.Name == nil || selector.Optional || isSelfReceiver(selector.Object) {
		return false
	}
	recv := a.expressionTypeName(selector.Object)
	if !recv.known || recv.nullable || recv.classValue || namesClassItself(selector.Object, recv.name) {
		return false
	}
	static, field, ok := a.classStaticMember(recv.name, strings.ToLower(selector.Name.Value))
	if !ok || !static {
		return false
	}
	className := recv.name
	if dot := strings.LastIndex(className, "."); dot >= 0 {
		className = className[dot+1:]
	}
	a.errorAt(selector.Name.Token, "%s", native.StaticViaInstanceMessage(className, selector.Name.Value, field, write))
	return true
}

// namesClassItself reports a static receiver such as `Cls.x`, whose binding carries the class's own name as its type.
func namesClassItself(obj ast.Expression, typeName string) bool {
	switch o := obj.(type) {
	case *ast.Identifier:
		return o.Value == typeName
	case *ast.SelectorExpression:
		return o.Name != nil && o.Name.Value == typeName
	}
	return false
}

// checkFieldAssignment flags a write whose statically known value type cannot fit the declared field type.
func (a *Analyzer) checkFieldAssignment(selector *ast.SelectorExpression, value ast.Expression) {
	if selector.Name == nil || a.classFieldType == nil {
		return
	}
	recv := a.receiverTypeName(selector.Object)
	if !recv.known {
		if class, ok := a.staticClassReceiver(selector.Object); ok {
			recv = typeInfo{name: class, known: true}
		}
	}
	if !recv.known || recv.nullable {
		return
	}
	ref, ok := a.receiverFieldType(recv, strings.ToLower(selector.Name.Value))
	if !ok || ref == nil {
		return
	}
	if alias, isAlias := a.aliases[strings.ToLower(ref.Name)]; (isAlias && !alias.known) || !a.typeInfoFromRef(ref).known {
		return
	}
	a.checkFieldValue(ref, value, recv.name, selector.Name)
}

// checkFieldValue checks a value written to a typed field, at the field name.
func (a *Analyzer) checkFieldValue(ref *ast.TypeRef, value ast.Expression, className string, field *ast.Identifier) {
	format := fmt.Sprintf("cannot assign %%s to %s field %s.%s", ref.String(), className, field.Value)
	before := len(a.diagnostics)
	defer func() {
		for i := before; i < len(a.diagnostics); i++ {
			a.diagnostics[i].Line = field.Token.Line
			a.diagnostics[i].Column = field.Token.Column
		}
	}()
	_, branched := value.(*ast.TernaryExpression)
	if infix, ok := value.(*ast.InfixExpression); ok && infix.Operator == "??" {
		branched = true
	}
	actual := a.expressionTypeName(value)
	if !branched && (!actual.known || strings.EqualFold(actual.name, "any")) {
		a.checkCallResultInto(a.typeInfoFromRef(ref), value, true, format)
		return
	}
	a.checkAssignableBranchesIn(ref, value, format, true)
}

// methodCallFits tries exact and literal fits before int widening, so literal range checks still apply.
func (a *Analyzer) methodCallFits(call *ast.CallExpression, sigs []MethodSignature, args []typeInfo, literals []bool) bool {
	saved := a.strictNumerics
	a.strictNumerics = true
	defer func() { a.strictNumerics = saved }()
	for _, sig := range sigs {
		sig = expandVariadic(sig, len(args))
		if a.methodOverloadPossible(args, sig) {
			return true
		}
		if typed, ok := intLiteralArgsTyped(args, literals, sig); ok && a.methodOverloadPossible(typed, sig) {
			a.rejectOversizedFloatArgs(call, func(i int) string {
				if i < len(sig.Params) && sig.Params[i] != nil {
					return strings.ToLower(sig.Params[i].Name)
				}
				return ""
			})
			return true
		}
	}
	a.strictNumerics = saved
	for _, sig := range sigs {
		if a.methodOverloadPossible(args, expandVariadic(sig, len(args))) {
			return true
		}
	}
	return false
}

// rejectOversizedFloatLiteral reports an integer literal typed as float that lies outside float range.
func (a *Analyzer) rejectOversizedFloatLiteral(expr ast.Expression) {
	switch e := expr.(type) {
	case *ast.PrefixExpression:
		a.rejectOversizedFloatLiteral(e.Right)
	case *ast.TernaryExpression:
		a.rejectOversizedFloatLiteral(e.ThenExpr)
		a.rejectOversizedFloatLiteral(e.ElseExpr)
	case *ast.IntegerLiteral:
		n, ok := new(big.Int).SetString(e.Value, 0)
		if !ok {
			return
		}
		if f, _ := new(big.Float).SetInt(n).Float64(); math.IsInf(f, 0) {
			a.errorAt(e.Token, "integer literal %s is too large for float", e.Value)
		}
	}
}

// rejectOversizedFloatArgs applies rejectOversizedFloatLiteral to integer-literal arguments bound to float parameters.
func (a *Analyzer) rejectOversizedFloatArgs(call *ast.CallExpression, paramNames func(int) string) {
	for i, arg := range call.Arguments {
		if arg.Name == nil && !arg.Spread && ast.IsIntegerLiteral(arg.Value) && paramNames(i) == "float" {
			a.rejectOversizedFloatLiteral(arg.Value)
		}
	}
}

// checkOversizedFloatCallLiterals rejects an out-of-range integer literal passed where every arity-compatible function or constructor overload takes a float.
func (a *Analyzer) checkOversizedFloatCallLiterals(call *ast.CallExpression) {
	ident, ok := call.Callee.(*ast.Identifier)
	if !ok {
		return
	}
	overloads := a.moduleFunctions(ident.Value)
	if cls, isClass := a.unshadowedClass(ident.Value); isClass {
		overloads = cls.overloads(strings.ToLower(ident.Value), true)
	}
	var candidates []methodInfo
	for _, overload := range overloads {
		if len(call.Arguments) >= overload.minArgs && len(call.Arguments) <= len(overload.parameters) {
			candidates = append(candidates, overload)
		}
	}
	if len(candidates) == 0 {
		return
	}
	a.rejectOversizedFloatArgs(call, func(i int) string {
		for _, candidate := range candidates {
			if integerLiteralParameterType(candidate.parameters[i]) != "float" {
				return ""
			}
		}
		return "float"
	})
}

func unionWidensToFloat(members []typeInfo) bool {
	hasFloat := false
	for _, member := range members {
		if member.name == "decimal" {
			return false
		}
		hasFloat = hasFloat || member.name == "float"
	}
	return hasFloat
}

func isNumericLiteralWidening(target string, expr ast.Expression) bool {
	return ast.IsIntegerLiteral(expr) && (target == "decimal" || target == "float")
}

// narrowingsForCondition returns (consequenceNarrowing, alternativeNarrowing).
// consequenceNarrowing applies when the condition is true; alternativeNarrowing when false.
func (a *Analyzer) narrowingsForCondition(expr ast.Expression) (map[string]typeInfo, map[string]typeInfo) {
	if expr == nil {
		return nil, nil
	}
	// Conditions reach recording mode only through here (if/elseif/while);
	// record them so binder uses inside conditions get typed.
	if a.exprTypes != nil {
		a.analyzeExpression(expr)
	}
	if prefix, ok := expr.(*ast.PrefixExpression); ok && prefix.Operator == "!" {
		cons, alt := a.narrowingsForCondition(prefix.Right)
		return alt, cons
	}
	infix, ok := expr.(*ast.InfixExpression)
	if !ok {
		return nil, nil
	}
	switch infix.Operator {
	case "&&":
		// Both sides must be true -> merge both consequence narrowings.
		consL, _ := a.narrowingsForCondition(infix.Left)
		consR, _ := a.narrowingsForCondition(infix.Right)
		return mergeNarrowings(consL, consR), nil
	case "||":
		// Either side may be false -> merge both alternative narrowings.
		_, altL := a.narrowingsForCondition(infix.Left)
		_, altR := a.narrowingsForCondition(infix.Right)
		return nil, mergeNarrowings(altL, altR)
	case "instanceof":
		// if (x instanceof SomeClass) narrows x to SomeClass in the consequence.
		if ident, ok := infix.Left.(*ast.Identifier); ok {
			if typeIdent, ok := infix.Right.(*ast.Identifier); ok {
				narrowed := typeInfo{name: typeIdent.Value, known: true}
				if infix.RightType != nil {
					narrowed = a.typeInfoFromRef(infix.RightType)
				}
				narrowed.observed = true
				return map[string]typeInfo{ident.Value: narrowed}, nil
			}
		}
		return nil, nil
	case "!=", "==", "is not", "is":
		name, ok := nullComparedIdentifier(infix.Left, infix.Right)
		if !ok {
			return nil, nil
		}
		typ, ok := a.lookup(name)
		if !ok || !typ.known || !typ.nullable || typ.name == "null" {
			return nil, nil
		}
		nonNull := typ
		nonNull.nullable = false
		if infix.Operator == "!=" || infix.Operator == "is not" {
			return map[string]typeInfo{name: nonNull}, nil
		}
		return nil, map[string]typeInfo{name: nonNull}
	}
	return nil, nil
}

// declareNarrowed shadows name with its narrowed type in the innermost scope, remembering the declared type.
func (a *Analyzer) declareNarrowed(name string, typ typeInfo) {
	if prev, ok := a.lookup(name); ok {
		typ.declaredNullable = prev.nullable || prev.declaredNullable
		typ.constant = prev.constant
		declared := prev.declared
		if declared == nil {
			copied := prev
			declared = &copied
		}
		typ.declared = declared
	}
	a.declare(name, typ)
}

func isAnyType(t typeInfo) bool {
	return t.known && strings.EqualFold(t.name, "any")
}

// anySourced reports a value that may arrive through any, which the runtime does not check on a write to an untyped let.
func (a *Analyzer) anySourced(expr ast.Expression) bool {
	switch e := expr.(type) {
	case *ast.TernaryExpression:
		return a.anySourced(e.ThenExpr) || a.anySourced(e.ElseExpr)
	case *ast.InfixExpression:
		if e.Operator == "??" {
			return a.anySourced(e.Left) || a.anySourced(e.Right)
		}
	}
	if t := a.expressionTypeName(expr); t.known {
		return isAnyType(t)
	}
	result, ok := a.callResultType(expr, true)
	return ok && isAnyType(result)
}

// makeLetDynamic types later reads of an untyped let as any, as the VM does once an unchecked value is written to it.
func (a *Analyzer) makeLetDynamic(name string) {
	for i := len(a.scopes) - 1; i >= 0; i-- {
		entry, ok := a.scopes[i][name]
		if !ok {
			continue
		}
		if !entry.untypedLet || entry.declared != nil || !entry.known || isAnyType(entry) {
			return
		}
		inferred := entry
		a.scopes[i][name] = typeInfo{name: "any", known: true, constant: entry.constant, untypedLet: true, letType: &inferred}
		return
	}
}

// revertNarrowing restores name's declared type in every scope that narrowed it.
func (a *Analyzer) revertNarrowing(name string) {
	for i := len(a.scopes) - 1; i >= 0; i-- {
		entry, ok := a.scopes[i][name]
		if !ok {
			continue
		}
		if entry.declared == nil {
			return
		}
		reverted := *entry.declared
		reverted.declared = entry.declared
		a.scopes[i][name] = reverted
	}
}

// narrowAfterAssign re-narrows a written binding to the assigned value's type within the current scope only.
func (a *Analyzer) narrowAfterAssign(name string, value ast.Expression) {
	entry, ok := a.lookup(name)
	if !ok || entry.declared == nil {
		return
	}
	a.revertNarrowing(name)
	declared := *entry.declared
	actual := a.expressionTypeName(value)
	if !actual.known || actual.name == "null" || actual.nullable || len(actual.union) > 0 || isNumericLiteralWidening(declared.name, value) {
		return
	}
	switch {
	case len(declared.union) > 0:
		if !a.unionAccepts(declared.union, actual) {
			return
		}
	case !declared.known:
		return
	case declared.name != "any" && !a.isAssignable(declared, actual):
		return
	}
	actual.declared = entry.declared
	actual.declaredNullable = declared.nullable || declared.declaredNullable
	actual.constant = entry.constant
	a.declare(name, actual)
}

// revertNarrowingsAssignedIn drops narrowings a loop body may invalidate on a later iteration.
func (a *Analyzer) revertNarrowingsAssignedIn(nodes ...any) {
	for _, node := range nodes {
		ast.Inspect(node, func(n any) {
			switch e := n.(type) {
			case *ast.AssignmentExpression:
				a.revertNarrowedTarget(e.Left)
			case *ast.PostfixExpression:
				a.revertNarrowedTarget(e.Left)
			case *ast.PrefixExpression:
				if e.Operator == "++" || e.Operator == "--" {
					a.revertNarrowedTarget(e.Right)
				}
			}
		})
	}
}

func (a *Analyzer) revertNarrowedTarget(target ast.Expression) {
	switch t := target.(type) {
	case *ast.Identifier:
		a.revertNarrowing(t.Value)
	case *ast.ListLiteral:
		for _, element := range t.Elements {
			a.revertNarrowedTarget(element)
		}
	}
}

func mergeNarrowings(a, b map[string]typeInfo) map[string]typeInfo {
	if len(a) == 0 && len(b) == 0 {
		return nil
	}
	out := make(map[string]typeInfo, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

// blockAlwaysExits reports whether every execution path through block ends with
// an unconditional exit (return, throw, break, continue).
func (a *Analyzer) blockAlwaysExits(block *ast.BlockStatement) bool {
	if block == nil || len(block.Statements) == 0 {
		return false
	}
	for _, stmt := range block.Statements {
		if stmtAlwaysExits(stmt) {
			return true
		}
	}
	return false
}

func stmtAlwaysExits(stmt ast.Statement) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStatement:
		return true
	case *ast.SimpleStatement:
		return s.Kind == "throw" || s.Kind == "break" || s.Kind == "continue"
	case *ast.IfStatement:
		// An if-else where both branches always exit also always exits.
		if s.Alternative != nil && len(s.ElseIfs) == 0 {
			return blockAlwaysExitsStatic(s.Consequence) && blockAlwaysExitsStatic(s.Alternative)
		}
		return false
	}
	return false
}

func blockAlwaysExitsStatic(block *ast.BlockStatement) bool {
	if block == nil || len(block.Statements) == 0 {
		return false
	}
	for _, stmt := range block.Statements {
		if stmtAlwaysExits(stmt) {
			return true
		}
	}
	return false
}

func nullComparedIdentifier(left, right ast.Expression) (string, bool) {
	if ident, ok := left.(*ast.Identifier); ok && isNullLiteral(right) {
		return ident.Value, true
	}
	if ident, ok := right.(*ast.Identifier); ok && isNullLiteral(left) {
		return ident.Value, true
	}
	return "", false
}

func isNullLiteral(expr ast.Expression) bool {
	literal, ok := expr.(*ast.Literal)
	return ok && literal.Value == nil
}

func (a *Analyzer) expressionTypeName(expr ast.Expression) typeInfo {
	if a.branchTypes != nil {
		if t, ok := a.branchTypes[expr]; ok {
			return t
		}
	}
	switch expr := expr.(type) {
	case *ast.IntegerLiteral:
		return typeInfo{name: "int", known: true}
	case *ast.DecimalLiteral:
		return typeInfo{name: "decimal", known: true}
	case *ast.FloatLiteral:
		return typeInfo{name: "float", known: true}
	case *ast.StringLiteral:
		return typeInfo{name: "string", known: true}
	case *ast.EmbeddedLiteral:
		if expr.Binary {
			return typeInfo{name: "bytes", known: true}
		}
		return typeInfo{name: "string", known: true}
	case *ast.ListLiteral:
		return a.collectionLiteralType("list", expr.Elements)
	case *ast.SetLiteral:
		return a.collectionLiteralType("set", expr.Elements)
	case *ast.DictLiteral:
		return a.dictLiteralType(expr)
	case *ast.Identifier:
		if imported, ok := a.importedClassValueType(expr); ok {
			return imported
		}
		if value, ok := a.lookup(expr.Value); ok {
			value.untypedLet, value.letType, value.tagged = false, nil, false
			if decl := value.functionDeclaration; decl != nil {
				if shapes, _ := a.valueShapes(value); len(shapes) == 1 {
					value.shownSignature = shapes[0].TypeString()
				}
			}
			return value
		}
		if runtime.IsBuiltinErrorClass(expr.Value) {
			return typeInfo{name: expr.Value, known: true, classValue: true}
		}
		return typeInfo{}
	case *ast.CallExpression:
		if ident, ok := expr.Callee.(*ast.Identifier); ok {
			if ident.Value == "typeof" {
				return typeInfo{name: "Type", known: true}
			}
			if _, ok := a.unshadowedClass(ident.Value); ok {
				info := typeInfo{name: ident.Value, known: true}
				if len(expr.TypeArguments) > 0 {
					info.args = make([]typeInfo, 0, len(expr.TypeArguments))
					for _, arg := range expr.TypeArguments {
						info.args = append(info.args, a.typeInfoFromRef(arg))
					}
				}
				return info
			}
		}
		if imported, ok := a.importedConstructorType(expr); ok {
			return imported
		}
		if selector, ok := expr.Callee.(*ast.SelectorExpression); ok && selector.Name != nil && !selector.Optional {
			if result := a.nativeClassResult(expr, selector); result.known {
				return result
			}
			return a.primitiveMethodResult(selector)
		}
		return typeInfo{}
	case *ast.Literal:
		switch expr.Value.(type) {
		case bool:
			return typeInfo{name: "bool", known: true}
		case nil:
			return typeInfo{name: "null", nullable: true, known: true}
		default:
			return typeInfo{}
		}
	case *ast.SelectorExpression:
		if variant, ok := a.enumVariantType(expr); ok {
			return variant
		}
		if variant, ok := a.importedEnumVariantType(expr); ok {
			return variant
		}
		if imported, ok := a.importedClassValueType(expr); ok {
			return imported
		}
		if expr.Name == nil || a.classFieldType == nil {
			return typeInfo{}
		}
		if expr.Name.Value == "type" && a.namesType(expr.Object) {
			return typeInfo{}
		}
		recv := a.receiverTypeName(expr.Object)
		if !recv.known || recv.nullable {
			return typeInfo{}
		}
		ref, ok := a.receiverFieldType(recv, strings.ToLower(expr.Name.Value))
		if !ok {
			return typeInfo{}
		}
		field := a.typeInfoFromRef(ref)
		if a.sourceTypes != nil && !a.nameableHere(field) {
			return typeInfo{}
		}
		return field
	case *ast.InfixExpression:
		return a.infixNumericResult(expr)
	case *ast.FunctionLiteral:
		return typeInfo{name: "func", known: true, functionLiteral: expr, shownSignature: runtime.ShapeFromParameters(expr.Parameters, expr.ReturnType).TypeString()}
	case *ast.PrefixExpression:
		operand := a.expressionTypeName(expr.Right)
		if !operand.known || operand.nullable {
			return typeInfo{}
		}
		switch {
		case (expr.Operator == "-" || expr.Operator == "+") && numericRank(operand) > 0:
			return typeInfo{name: operand.name, known: true}
		case expr.Operator == "!" && operand.name == "bool":
			return typeInfo{name: "bool", known: true}
		}
		return typeInfo{}
	default:
		return typeInfo{}
	}
}

// importedClassValueType types `mod.Class` and a from-imported `Class` used as a value as the class itself.
func (a *Analyzer) importedClassValueType(expr ast.Expression) (typeInfo, bool) {
	name, ok := a.importedClassName(expr)
	if !ok {
		return typeInfo{}, false
	}
	info := a.importedTypeInfo(name)
	info.classValue = true
	return info, true
}

// importedConstructorType types `mod.Class(...)` and a from-imported `Class(...)` by the class name as written.
func (a *Analyzer) importedConstructorType(call *ast.CallExpression) (typeInfo, bool) {
	name, ok := a.importedClassName(call.Callee)
	if !ok {
		return typeInfo{}, false
	}
	info := a.importedTypeInfo(name)
	for _, arg := range call.TypeArguments {
		info.args = append(info.args, a.typeInfoFromRef(arg))
	}
	return info, true
}

// importedClassName returns the class an unshadowed from-imported name or module member denotes, as written.
func (a *Analyzer) importedClassName(expr ast.Expression) (string, bool) {
	if a.sourceTypes == nil {
		return "", false
	}
	name, root := "", ""
	switch callee := expr.(type) {
	case *ast.Identifier:
		if !a.importedNames[callee.Value] {
			return "", false
		}
		name, root = callee.Value, callee.Value
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || callee.Optional || !a.moduleAliases[ident.Value] {
			return "", false
		}
		name, root = a.memberTypeName(ident.Value, callee.Name.Value), ident.Value
	default:
		return "", false
	}
	if _, shadowed := a.lookup(root); shadowed {
		return "", false
	}
	if !a.sourceTypes.isClass(name) {
		return "", false
	}
	return name, true
}

// importedTypeInfo spells an imported type name as a declared annotation of it resolves, so an alias compares equal to its target.
func (a *Analyzer) importedTypeInfo(name string) typeInfo {
	if a.typeAliasLookup != nil {
		ref := &ast.TypeRef{Name: name}
		if expanded := typealias.Expand(ref, a.typeAliasLookup); expanded != ref && expanded.Operator == "" && len(expanded.Arguments) == 0 && !expanded.Nullable && !expanded.ListAlias && !expanded.Signature {
			return typeInfo{name: expanded.Name, known: true}
		}
	}
	return typeInfo{name: name, known: true}
}

// importedEnumVariantType types `Enum.Variant` for a from-imported enum and `mod.Enum.Variant` by the enum name as written.
func (a *Analyzer) importedEnumVariantType(expr *ast.SelectorExpression) (typeInfo, bool) {
	if a.sourceTypes == nil || expr.Name == nil || expr.Optional {
		return typeInfo{}, false
	}
	name, root := "", ""
	switch object := expr.Object.(type) {
	case *ast.Identifier:
		if !a.importedNames[object.Value] {
			return typeInfo{}, false
		}
		name, root = object.Value, object.Value
	case *ast.SelectorExpression:
		ident, ok := object.Object.(*ast.Identifier)
		if !ok || object.Name == nil || object.Optional || !a.moduleAliases[ident.Value] {
			return typeInfo{}, false
		}
		name, root = a.memberTypeName(ident.Value, object.Name.Value), ident.Value
	default:
		return typeInfo{}, false
	}
	if _, shadowed := a.lookup(root); shadowed {
		return typeInfo{}, false
	}
	if !a.sourceTypes.isEnumVariant(name, expr.Name.Value) {
		return typeInfo{}, false
	}
	return a.importedTypeInfo(name), true
}

// A payload variant is a constructor, not a value of the enum.
func (a *Analyzer) enumVariantType(expr *ast.SelectorExpression) (typeInfo, bool) {
	ident, ok := expr.Object.(*ast.Identifier)
	if !ok || expr.Name == nil {
		return typeInfo{}, false
	}
	enum, ok := a.enums[ident.Value]
	if !ok || enum.payload[expr.Name.Value] {
		return typeInfo{}, false
	}
	if bound, ok := a.lookup(ident.Value); ok && bound.name != enum.name {
		return typeInfo{}, false
	}
	for _, variant := range enum.variants {
		if variant == expr.Name.Value {
			return typeInfo{name: enum.name, known: true}, true
		}
	}
	return typeInfo{}, false
}

// primitiveMethodResult types `recv.method(...)` on a statically known primitive from the canonical method catalog, so chained calls stay typed; generic or `any` results stay unknown.
func (a *Analyzer) primitiveMethodResult(selector *ast.SelectorExpression) typeInfo {
	recv := a.expressionTypeName(selector.Object)
	if !recv.known || recv.nullable {
		return typeInfo{}
	}
	if recv.name == "list" && len(recv.args) == 1 {
		switch {
		case listMethodsKeepingElement[selector.Name.Value]:
			return recv
		case selector.Name.Value == "partition" || selector.Name.Value == "chunk":
			return typeInfo{name: "list", known: true, observed: recv.observed, args: []typeInfo{recv}}
		}
	}
	doc, ok := native.PrimitiveMethodDocs(recv.name)[selector.Name.Value]
	if !ok {
		return typeInfo{}
	}
	return concretePrimitiveType(strings.TrimSpace(doc.Result))
}

// listMethodsKeepingElement return a list of the receiver's element type; the catalog can only say list<any>.
var listMethodsKeepingElement = map[string]bool{
	"push": true, "prepend": true, "unshift": true, "pop": true, "shift": true, "remove": true,
	"slice": true, "reverse": true, "reversed": true, "sort": true, "sorted": true, "filter": true,
	"copy": true, "deepCopy": true, "toList": true, "insert": true, "removeAt": true, "unique": true,
	"sortBy": true, "topK": true, "bottomK": true, "topBy": true, "difference": true, "differenceBy": true,
	"intersection": true, "intersectionBy": true, "uniqueBy": true, "takeWhile": true, "dropWhile": true,
}

func concretePrimitiveType(name string) typeInfo {
	switch name {
	case "string", "int", "bool", "decimal", "float", "bytes":
		return typeInfo{name: name, known: true}
	}
	for _, container := range []string{"list", "set"} {
		if inner, ok := strings.CutPrefix(name, container+"<"); ok && strings.HasSuffix(inner, ">") {
			if elem := concretePrimitiveType(strings.TrimSuffix(inner, ">")); elem.known {
				return typeInfo{name: container, known: true, args: []typeInfo{elem}}
			}
		}
	}
	return typeInfo{}
}

const (
	rankInt     = 1
	rankDecimal = 2
	rankFloat   = 3
)

func numericRank(t typeInfo) int {
	if !t.known || t.nullable {
		return 0
	}
	switch t.name {
	case "int":
		return rankInt
	case "decimal":
		return rankDecimal
	case "float":
		return rankFloat
	}
	return 0
}

// infixNumericResult infers an arithmetic result type so assignability catches e.g. int x = a / b (decimal).
func (a *Analyzer) infixNumericResult(expr *ast.InfixExpression) typeInfo {
	switch expr.Operator {
	case "+", "-", "*", "/", "//", "%":
	default:
		return typeInfo{}
	}
	lk := numericRank(a.expressionTypeName(expr.Left))
	rk := numericRank(a.expressionTypeName(expr.Right))
	if lk == 0 || rk == 0 {
		return typeInfo{}
	}
	// decimal and float never mix at runtime; leave that to the runtime error.
	if (lk == rankDecimal && rk == rankFloat) || (lk == rankFloat && rk == rankDecimal) {
		return typeInfo{}
	}
	name := "int"
	if lk == rankFloat || rk == rankFloat {
		name = "float"
	} else if lk == rankDecimal || rk == rankDecimal || expr.Operator == "/" {
		name = "decimal"
	}
	return typeInfo{name: name, known: true}
}

func (a *Analyzer) isAssignableType(target, actual string) bool {
	return a.typeNamesAssignable(target, actual) || a.apartNamesAssignable(target, actual)
}

func (a *Analyzer) typeNamesAssignable(target, actual string) bool {
	if target == actual {
		return true
	}
	if actual == "int" && (target == "decimal" || target == "float") {
		return !a.strictNumerics
	}
	if a.canonicalNativeType(target) == a.canonicalNativeType(actual) {
		return true
	}
	if a.sourceTypes != nil {
		if assignable, known := a.sourceTypes.classExtends(target, actual); known {
			return assignable
		}
	}
	if a.sourceTypes != nil && (!a.declaresTypeHere(target) || !a.declaresTypeHere(actual)) {
		if assignable, known := a.sourceTypes.extends(target, actual); known {
			return assignable
		}
		if a.staticKind(actual) == "primitive" {
			if _, declared := a.sourceTypes.decl(a.sourceTypes.root, target); declared {
				return false
			}
		}
	}
	if assignable, known := a.errorClassRelation(target, actual); known {
		return assignable
	}
	if isCallableTypeName(target) {
		return a.typeHasInvoke(actual)
	}
	if isGeneratorTypeName(target) && isGeneratorTypeName(actual) {
		return true
	}
	if target == "iterable" {
		return staticIterableSource(actual)
	}
	if _, ok := a.interfaces[target]; ok {
		return a.classImplements(actual, target) || a.interfaceExtends(actual, target) || a.enumImplements(actual, target)
	}
	if _, ok := a.classes[target]; ok {
		return a.classExtends(actual, target)
	}
	// Qualified parents remain provable when imported source is unavailable.
	if strings.Contains(target, ".") && (a.classExtends(actual, target) || a.classImplements(actual, target) || a.enumImplements(actual, target)) {
		return true
	}
	// A bare class name from another module (an inherited field's declared type) cannot be judged here.
	return !strings.Contains(target, ".") && !a.declaresTypeHere(target)
}

func (a *Analyzer) declaresTypeHere(name string) bool {
	if ast.IsBuiltinTypeName(name) {
		return true
	}
	if _, ok := a.classes[name]; ok {
		return true
	}
	if _, ok := a.interfaces[name]; ok {
		return true
	}
	if _, ok := a.enums[name]; ok {
		return true
	}
	_, ok := a.aliases[strings.ToLower(name)]
	return ok
}

func isCallableTypeName(name string) bool {
	return name == "callable" || name == "func" || name == "function"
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

func (a *Analyzer) typeHasInvoke(name string) bool {
	if isCallableTypeName(name) {
		return true
	}
	if _, ok := a.interfaces[name]; ok {
		resolved, found := a.interfaceHasMethod(name, "__invoke", map[string]bool{})
		return found || !resolved
	}
	if _, ok := a.classes[name]; ok {
		seen := map[string]bool{}
		for current := name; current != "" && !seen[current]; {
			seen[current] = true
			class, ok := a.classes[current]
			if !ok {
				return a.typeHasInvoke(current)
			}
			if _, ok := class.methods["__invoke"]; ok {
				return true
			}
			current = class.parent
		}
		return false
	}
	if !a.declaresTypeHere(name) {
		if a.classSurface != nil {
			if members, resolvable := a.classSurface(name); resolvable {
				_, invokable := members["__invoke"]
				return invokable
			}
		}
		return true
	}
	return false
}

func (a *Analyzer) classExtends(actual, target string) bool {
	current, ok := a.classes[actual]
	for steps := 0; ok && current.parent != "" && steps <= len(a.classes); steps++ {
		if a.sameTypeName(current.parent, target) {
			return true
		}
		current, ok = a.classes[current.parent]
	}
	return false
}

func (a *Analyzer) enumImplements(enumName, ifaceName string) bool {
	enum, ok := a.enums[enumName]
	if !ok {
		return false
	}
	for _, implemented := range enum.implements {
		if a.sameTypeName(implemented, ifaceName) || a.interfaceExtends(implemented, ifaceName) {
			return true
		}
	}
	return false
}

func (a *Analyzer) classImplements(className, ifaceName string) bool {
	current, ok := a.classes[className]
	for steps := 0; ok && steps <= len(a.classes); steps++ {
		for _, implemented := range current.implements {
			if a.sameTypeName(implemented, ifaceName) || a.interfaceExtends(implemented, ifaceName) {
				return true
			}
		}
		if current.parent == "" {
			break
		}
		current, ok = a.classes[current.parent]
	}
	return false
}

func (a *Analyzer) interfaceExtends(actual, target string) bool {
	return a.interfaceExtendsWithin(actual, target, len(a.interfaces))
}

func (a *Analyzer) interfaceExtendsWithin(actual, target string, depth int) bool {
	if actual == target {
		return true
	}
	info, ok := a.interfaces[actual]
	if !ok || depth < 0 {
		return false
	}
	for _, parent := range info.parents {
		if parent == target || a.interfaceExtendsWithin(parent, target, depth-1) {
			return true
		}
	}
	return false
}

// A member is a constructor only when its name matches the class name exactly.
func (c classInfo) overloads(key string, constructors bool) []methodInfo {
	var out []methodInfo
	for _, m := range c.methods[key] {
		if (m.name == c.name) == constructors {
			out = append(out, m)
		}
	}
	return out
}

// classMethods returns a class's own overloads of methodName followed by every inherited overload it does not redeclare.
func (a *Analyzer) classMethods(className, methodName string) []methodInfo {
	key := strings.ToLower(methodName)
	var methods []methodInfo
	declared := map[string]bool{}
	visited := map[string]bool{}
	for current, ok := a.classes[className]; ok && !visited[current.name]; current, ok = a.classes[current.parent] {
		visited[current.name] = true
		var own []methodInfo
		for _, method := range current.overloads(key, false) {
			if !declared[method.parameterKey()] {
				own = append(own, method)
			}
		}
		for _, method := range own {
			declared[method.parameterKey()] = true
		}
		methods = append(methods, own...)
		if current.parent == "" {
			break
		}
	}
	return methods
}

func (a *Analyzer) methodCompatible(expected, actual methodInfo) bool {
	return sameParameters(expected, actual) && a.returnOverrides(expected.returnType, actual.returnType)
}

func sameParameters(expected, actual methodInfo) bool {
	return slices.EqualFunc(expected.parameters, actual.parameters, sameTypeInfo)
}

func (a *Analyzer) methodInfoFromFunction(fn *ast.FunctionStatement) methodInfo {
	info := methodInfo{async: fn.Async, decorated: len(fn.Decorators) > 0, wraps: len(fn.Decorators) > 0 && wrapsResult(fn.Decorators, a.decoratorNames()), generator: ast.BlockContainsYield(fn.Body), name: fn.Name.Value, returnType: a.typeInfoFromRef(fn.ReturnType), untypedReturn: fn.ReturnType == nil, pos: fn.Name.Token}
	info.minArgs = len(fn.Parameters)
	for i, param := range fn.Parameters {
		info.variadic = info.variadic || param.Variadic
		info.parameters = append(info.parameters, a.typeInfoFromRef(param.Type))
		if (param.Default != nil || param.Variadic) && i < info.minArgs {
			info.minArgs = i
		}
		if param.Name != nil {
			info.paramNames = append(info.paramNames, param.Name.Value)
		}
		info.hasDefault = append(info.hasDefault, param.Default != nil)
	}
	for _, generic := range fn.Generics {
		info.typeParams = append(info.typeParams, typeParam{
			name:       generic.Name.Value,
			constraint: a.typeInfoFromRef(generic.Constraint),
		})
	}
	info.shape = declaredShape(fn.Parameters, fn.ReturnType, fn.Generics)
	return info
}

func (a *Analyzer) methodInfoFromSignature(sig *ast.FunctionSignature) methodInfo {
	info := methodInfo{name: sig.Name.Value, returnType: a.typeInfoFromRef(sig.ReturnType), pos: sig.Name.Token}
	info.minArgs = len(sig.Parameters)
	for i, param := range sig.Parameters {
		info.parameters = append(info.parameters, a.typeInfoFromRef(param.Type))
		if param.Default != nil && i < info.minArgs {
			info.minArgs = i
		}
	}
	for _, generic := range sig.Generics {
		info.typeParams = append(info.typeParams, typeParam{
			name:       generic.Name.Value,
			constraint: a.typeInfoFromRef(generic.Constraint),
		})
	}
	info.shape = declaredShape(sig.Parameters, sig.ReturnType, sig.Generics)
	return info
}

func (m methodInfo) parameterKey() string {
	params := make([]string, 0, len(m.parameters))
	for _, param := range m.parameters {
		params = append(params, param.display())
	}
	return strings.Join(params, ",")
}

func (m methodInfo) signatureKey() string {
	params := make([]string, 0, len(m.parameters))
	for _, param := range m.parameters {
		params = append(params, param.display())
	}
	return fmt.Sprintf("(%s):%s", strings.Join(params, ","), m.returnType.display())
}

// identityKey is signatureKey with native types spelled by module, so two spellings of one type collide.
func (m methodInfo) identityKey() string {
	resolved := methodInfo{returnType: m.returnType.identity()}
	for _, param := range m.parameters {
		resolved.parameters = append(resolved.parameters, param.identity())
	}
	return resolved.signatureKey()
}

func (t typeInfo) identity() typeInfo {
	t.written = ""
	resolve := func(types []typeInfo) []typeInfo {
		out := make([]typeInfo, len(types))
		for i, inner := range types {
			out[i] = inner.identity()
		}
		return out
	}
	t.args, t.union, t.intersection = resolve(t.args), resolve(t.union), resolve(t.intersection)
	return t
}

func sameTypeInfo(left, right typeInfo) bool {
	if !left.known || !right.known {
		return !left.known && !right.known
	}
	if left.name != right.name || left.nullable != right.nullable {
		return false
	}
	if (left.signature == nil) != (right.signature == nil) || left.signature != nil && !strings.EqualFold(left.signature.String(), right.signature.String()) {
		return false
	}
	if len(left.args) != len(right.args) {
		return false
	}
	for i := range left.args {
		if !sameTypeInfo(left.args[i], right.args[i]) {
			return false
		}
	}
	return true
}

// isAssignable extends isAssignableType with generic-argument checking. The
// element rule matches the runtime: built-in collections (list/set/dict) are
// COVARIANT in their element types (`list<Dog>` is assignable to `list<Animal>`,
// `list<int>` to `list<any>`), while user generic classes stay INVARIANT (each
// argument must be the exact same type). Covariant collections are technically
// unsound with mutation, but the runtime allows it, so the analyzer matches to
// avoid false positives.
//
// When either side carries no type arguments (a raw instance whose reified
// bindings are still polymorphic), the check passes - argument checking only
// applies when both sides explicitly carry args.
func (a *Analyzer) isAssignable(target, actual typeInfo) bool {
	return a.typesAssignable(target, actual) || a.apartTypesAssignable(target, actual)
}

func (a *Analyzer) typesAssignable(target, actual typeInfo) bool {
	if a.classValueMisfits(target, actual) {
		return false
	}
	if target.signature != nil {
		return a.signatureAccepts(target.signature, actual)
	}
	if !a.isAssignableType(target.name, actual.name) {
		return false
	}
	if len(target.args) > 0 && target.name != actual.name {
		if assignable, resolved := a.implementedArgsAssignable(target, actual); resolved {
			return assignable
		}
		if a.sourceTypes != nil {
			if assignable, resolved := a.sourceTypes.argsAssignable(target, actual); resolved {
				return assignable
			}
		}
	}
	if len(target.args) == 0 || len(actual.args) == 0 {
		return true
	}
	if len(target.args) != len(actual.args) {
		return false
	}
	covariant := isCollectionTypeName(target.name)
	for i := range target.args {
		if covariant {
			if !a.elementAssignable(target.args[i], actual.args[i]) {
				return false
			}
		} else if !sameTypeInfo(target.args[i], actual.args[i]) {
			return false
		}
	}
	return true
}

// classValueMisfits reports a class value going where only an instance can; any, a type parameter and the catalogue's class and Type parameters take it.
func (a *Analyzer) classValueMisfits(target, actual typeInfo) bool {
	if !actual.classValue || target.classValue || !target.known || target.signature != nil || len(target.union) > 0 {
		return false
	}
	switch target.name {
	case "any", "class", "Type":
		return false
	}
	return a.typeParamScope[target.name] == 0
}

func isCollectionTypeName(name string) bool {
	switch name {
	case "list", "set", "dict":
		return true
	}
	return false
}

// elementAssignable is the covariant rule for collection element/value types:
// `any` on either side is permissive, a subtype is assignable to its supertype,
// nested collections recurse covariantly, but two unrelated concrete types
// (including numeric widening like int->float) are rejected. An unresolved type
// parameter stays permissive so generic code does not false-positive.
func (a *Analyzer) elementAssignable(target, actual typeInfo) bool {
	if !target.known || !actual.known {
		return true
	}
	if a.classValueMisfits(target, actual) {
		return false
	}
	if target.name == "any" || actual.name == "any" {
		return true
	}
	if target.signature != nil {
		return a.signatureAccepts(target.signature, actual)
	}
	if target.name == actual.name {
		if len(target.args) == 0 || len(actual.args) == 0 {
			return true
		}
		if len(target.args) != len(actual.args) {
			return false
		}
		covariant := isCollectionTypeName(target.name)
		for i := range target.args {
			if covariant {
				if !a.elementAssignable(target.args[i], actual.args[i]) {
					return false
				}
			} else if !sameTypeInfo(target.args[i], actual.args[i]) {
				return false
			}
		}
		return true
	}
	if actual.name == "int" && (target.name == "decimal" || target.name == "float") {
		return false
	}
	if a.isAssignableType(target.name, actual.name) {
		return true
	}
	if a.isConcreteTypeName(target.name) && a.isConcreteTypeName(actual.name) {
		return false
	}
	return true
}

func (a *Analyzer) isConcreteTypeName(name string) bool {
	switch name {
	case "int", "float", "decimal", "string", "bool", "bytes", "list", "set", "dict":
		return true
	}
	if _, ok := a.classes[name]; ok {
		return true
	}
	if _, ok := a.interfaces[name]; ok {
		return true
	}
	return a.sourceTypes != nil && a.sourceTypes.isClass(name)
}

// collectionLiteralType infers list<T>/set<T> when every element shares one
// known type; otherwise the bare collection type so element checks stay lenient.
func (a *Analyzer) collectionLiteralType(name string, elements []ast.Expression) typeInfo {
	elem, ok := a.homogeneousElementType(elements)
	if !ok {
		return typeInfo{name: name, known: true}
	}
	return typeInfo{name: name, known: true, args: []typeInfo{elem}}
}

func (a *Analyzer) dictLiteralType(lit *ast.DictLiteral) typeInfo {
	if len(lit.Entries) == 0 {
		return typeInfo{name: "dict", known: true}
	}
	keys := make([]ast.Expression, 0, len(lit.Entries))
	vals := make([]ast.Expression, 0, len(lit.Entries))
	for _, entry := range lit.Entries {
		if entry.Spread {
			return typeInfo{name: "dict", known: true}
		}
		keys = append(keys, entry.Key)
		vals = append(vals, entry.Value)
	}
	k, kok := a.homogeneousElementType(keys)
	v, vok := a.homogeneousElementType(vals)
	if !kok || !vok {
		return typeInfo{name: "dict", known: true}
	}
	return typeInfo{name: "dict", known: true, args: []typeInfo{k, v}}
}

// homogeneousElementType returns the common element type when every element is
// known and shares the exact same type; otherwise (empty, mixed, or any
// unknown) it reports not-ok so downstream element checks stay lenient.
func (a *Analyzer) homogeneousElementType(elements []ast.Expression) (typeInfo, bool) {
	if len(elements) == 0 {
		return typeInfo{}, false
	}
	var common typeInfo
	for i, el := range elements {
		t := a.expressionTypeName(el)
		if !t.known {
			return typeInfo{}, false
		}
		if i == 0 {
			common = t
			continue
		}
		if !sameTypeInfo(common, t) {
			return typeInfo{}, false
		}
	}
	return common, true
}

// parameterBindingType is the type a parameter NAME binds to inside the
// function body. A variadic `T ...rest` collects into a list<T>.
func (a *Analyzer) parameterBindingType(param ast.Parameter) typeInfo {
	t := a.typeInfoFromRef(param.Type)
	if param.Variadic {
		return typeInfo{name: "list", known: true, args: []typeInfo{t}, tagged: true}
	}
	t.tagged = true
	return t
}

func (a *Analyzer) typeInfoFromRef(ref *ast.TypeRef) typeInfo {
	if ref != nil && ref.Operator == "|" {
		return typeInfo{union: append(a.unionMembers(ref.Left), a.unionMembers(ref.Right)...)}.orNull(ref.Nullable)
	}
	if ref != nil && ref.Operator == "&" {
		return typeInfo{intersection: append(a.intersectionMembers(ref.Left), a.intersectionMembers(ref.Right)...)}.orNull(ref.Nullable)
	}
	if ref == nil || ref.Operator != "" {
		return typeInfo{}
	}
	// A body's import hides this file's type of the same name.
	if bound, ok := a.lookup(ref.Name); ok && bound.imported && a.declaresTypeHere(ref.Name) {
		return typeInfo{}
	}
	if a.typeAliasLookup != nil {
		if target, ok := a.typeAliasLookup(ref.Name); ok {
			if expanded := typealias.Expand(ref, a.typeAliasLookup); expanded != ref {
				info := a.typeInfoFromRef(expanded)
				if isQualifiedNativeType(target) && info.name == target {
					info.written = ref.Name
				}
				return info
			}
		}
	}
	var args []typeInfo
	if len(ref.Arguments) > 0 {
		args = make([]typeInfo, 0, len(ref.Arguments))
		for _, arg := range ref.Arguments {
			args = append(args, a.typeInfoFromRef(arg))
		}
	}
	if ref.ListAlias {
		elem := *ref
		elem.ListAlias, elem.Nullable = false, false
		return typeInfo{name: "list", nullable: ref.Nullable, known: true, args: []typeInfo{a.typeInfoFromRef(&elem)}}
	}
	if ref.Signature {
		return typeInfo{name: "func", nullable: ref.Nullable, known: true, signature: a.expandSignatureAliases(ref)}
	}
	if alias, ok := a.aliases[strings.ToLower(ref.Name)]; ok {
		return alias.orNull(ref.Nullable)
	}
	return typeInfo{name: ref.Name, nullable: ref.Nullable, known: true, args: args}
}

// orNull marks t nullable when nullable is set; a union takes it on every member.
func (t typeInfo) orNull(nullable bool) typeInfo {
	if !nullable {
		return t
	}
	if len(t.intersection) > 0 {
		members := make([]typeInfo, len(t.intersection))
		for i, member := range t.intersection {
			members[i] = member.orNull(true)
		}
		t.intersection = members
		return t
	}
	if len(t.union) == 0 {
		t.nullable = true
		return t
	}
	members := make([]typeInfo, len(t.union))
	for i, member := range t.union {
		members[i] = member.orNull(true)
	}
	t.union = members
	return t
}

func (t typeInfo) acceptsNull() bool {
	if len(t.intersection) > 0 {
		for _, member := range t.intersection {
			if member.known && !member.acceptsNull() {
				return false
			}
		}
		return true
	}
	if len(t.union) == 0 {
		return t.known && (t.nullable || t.name == "null" || t.name == "any")
	}
	for _, member := range t.union {
		if member.acceptsNull() {
			return true
		}
	}
	return false
}

func displayOperands(members []typeInfo, op string) string {
	parts := make([]string, len(members))
	for i, member := range members {
		parts[i] = member.display()
		if (op == "&" && len(member.union) > 0) || (i < len(members)-1 && member.absorbsFollowing()) {
			parts[i] = "(" + parts[i] + ")"
		}
	}
	return strings.Join(parts, " "+op+" ")
}

func (t typeInfo) absorbsFollowing() bool {
	if members := append(t.intersection, t.union...); len(members) > 0 {
		return members[len(members)-1].absorbsFollowing()
	}
	return t.signature != nil && t.signature.Return != nil
}

func (t typeInfo) display() string {
	if len(t.intersection) > 0 {
		return displayOperands(t.intersection, "&")
	}
	if len(t.union) > 0 {
		return displayOperands(t.union, "|")
	}
	if !t.known {
		if t.written != "" {
			return t.written
		}
		return "unknown"
	}
	if t.shownSignature != "" {
		return t.shownSignature
	}
	if t.signature != nil {
		return t.signature.NullableFormIf(t.nullable).String()
	}
	if t.classValue {
		return "class"
	}
	name := t.name
	if t.written != "" {
		name = t.written
	}
	if len(t.args) > 0 {
		parts := make([]string, 0, len(t.args))
		for _, arg := range t.args {
			parts = append(parts, arg.display())
		}
		name = name + "<" + strings.Join(parts, ", ") + ">"
	}
	if t.nullable && t.name != "null" {
		return "?" + name
	}
	return name
}

func (a *Analyzer) pushScope() {
	a.scopes = append(a.scopes, map[string]typeInfo{})
}

func (a *Analyzer) popScope() {
	if len(a.scopes) > 1 {
		a.scopes = a.scopes[:len(a.scopes)-1]
	}
}

func (a *Analyzer) declare(name string, typ typeInfo) {
	if len(a.scopes) == 0 {
		a.scopes = []map[string]typeInfo{{}}
	}
	a.scopes[len(a.scopes)-1][name] = typ
}

// unshadowedClass returns the same-module class name denotes, unless a local binding shadows it.
func (a *Analyzer) unshadowedClass(name string) (classInfo, bool) {
	cls, ok := a.classes[name]
	if !ok {
		return classInfo{}, false
	}
	if bound, found := a.lookup(name); found && bound.name != cls.name {
		return classInfo{}, false
	}
	return cls, true
}

// shadowsModuleFunction reports whether the nearest binding of name is anything but its top-level function declaration.
func (a *Analyzer) shadowsModuleFunction(name string) bool {
	for i := len(a.scopes) - 1; i >= 0; i-- {
		if bound, ok := a.scopes[i][name]; ok {
			return i > 0 || bound.functionDeclaration == nil
		}
	}
	return false
}

// moduleFunctions returns the top-level overloads a bare call to name reaches, or nil when a binding shadows them.
func (a *Analyzer) moduleFunctions(name string) []methodInfo {
	if a.shadowsModuleFunction(name) {
		return nil
	}
	return a.functions[strings.ToLower(name)]
}

func (a *Analyzer) lookup(name string) (typeInfo, bool) {
	for i := len(a.scopes) - 1; i >= 0; i-- {
		if value, ok := a.scopes[i][name]; ok {
			return value, true
		}
	}
	return typeInfo{}, false
}

// errorAt records a semantic error at tok; a zero token leaves it without a position.
func (a *Analyzer) decoratorNames() map[string]bool {
	if a.decoratorScopeNames == nil {
		a.decoratorScopeNames = map[string]bool{}
		if a.program != nil {
			a.decoratorScopeNames = decoratorScope(a.program.Statements)
		}
	}
	return a.decoratorScopeNames
}

// sortDiagnostics orders diagnostics from passes that walk declaration maps, whose iteration order is random.
func sortDiagnostics(diagnostics []Diagnostic) {
	sort.SliceStable(diagnostics, func(i, j int) bool {
		a, b := diagnostics[i], diagnostics[j]
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Column != b.Column {
			return a.Column < b.Column
		}
		return a.Message < b.Message
	})
}

func (a *Analyzer) errorAt(tok token.Token, format string, args ...any) {
	a.diagnostics = append(a.diagnostics, Diagnostic{
		Message:  a.program.WrittenNames(fmt.Sprintf(format, args...)),
		Line:     tok.Line,
		Column:   tok.Column,
		Severity: SeverityError,
	})
}

// warningAt is the Warning counterpart of errorAt. Warnings print to
// stderr but do not block execution in `geblang run`; they show up
// as severity=2 in the LSP and `geblang check` output. Use this for
// checks where the runtime can sometimes prove the analyzer wrong,
// or for stylistic findings that shouldn't fail a build.
func (a *Analyzer) warningAt(tok token.Token, format string, args ...any) {
	a.diagnostics = append(a.diagnostics, Diagnostic{
		Message:  a.program.WrittenNames(fmt.Sprintf(format, args...)),
		Line:     tok.Line,
		Column:   tok.Column,
		Severity: SeverityWarning,
	})
}

// ruleWarningAt is warningAt with an explicit rule category (e.g. "deprecated").
func (a *Analyzer) ruleWarningAt(tok token.Token, rule, format string, args ...any) {
	a.diagnostics = append(a.diagnostics, Diagnostic{
		Message:  a.program.WrittenNames(fmt.Sprintf(format, args...)),
		Line:     tok.Line,
		Column:   tok.Column,
		Severity: SeverityWarning,
		Rule:     rule,
	})
}

// waitOnlyTasks return a task that does nothing useful unless awaited, unlike async.run, whose task may run unobserved.
var waitOnlyTasks = map[string]bool{"async.sleep": true, "async.all": true, "async.race": true, "async.timeout": true}

// checkNativeCallArity reports a positional native call whose argument count the catalog signature rejects, as the bytecode compiler does, so both runtimes refuse it before running.
func (a *Analyzer) checkNativeCallArity(call *ast.CallExpression) {
	selector, ok := call.Callee.(*ast.SelectorExpression)
	if !ok || selector.Name == nil {
		return
	}
	ident, ok := selector.Object.(*ast.Identifier)
	if !ok || !a.moduleAliases[ident.Value] {
		return
	}
	if _, shadowed := a.lookup(ident.Value); shadowed {
		return
	}
	for _, arg := range call.Arguments {
		if arg.Name != nil || arg.Hole || arg.Spread {
			return
		}
	}
	module, name := a.aliasModules[ident.Value], selector.Name.Value
	if !native.ArityCheckedAtCompile(module, name) || native.ForwardsNamedArgs(module, name) {
		return
	}
	if fits, known := native.NativeArityFits(module, name, len(call.Arguments)); !known || fits {
		return
	}
	sig, _ := native.NativeSignature(module, name)
	a.errorAt(selector.Name.Token, "%s.%s(%s) does not accept %d argument(s)", module, name, strings.Join(sig.ParamNames, ", "), len(call.Arguments))
}

func (a *Analyzer) checkDiscardedWaitTask(expr ast.Expression) {
	call, ok := expr.(*ast.CallExpression)
	if !ok {
		return
	}
	qualified := ""
	var tok token.Token
	switch callee := call.Callee.(type) {
	case *ast.SelectorExpression:
		ident, ok := callee.Object.(*ast.Identifier)
		if !ok || callee.Name == nil || !a.moduleAliases[ident.Value] {
			return
		}
		if _, shadowed := a.lookup(ident.Value); shadowed {
			return
		}
		qualified, tok = a.aliasModules[ident.Value]+"."+callee.Name.Value, callee.Name.Token
	case *ast.Identifier:
		if _, shadowed := a.lookup(callee.Value); shadowed {
			return
		}
		qualified, tok = a.fromImports[callee.Value], callee.Token
	}
	if !waitOnlyTasks[qualified] {
		return
	}
	a.ruleWarningAt(tok, "discarded-task", "%s(...) returns a task that is never awaited, so nothing waits for it; write await %s(...)", qualified, qualified)
}

// checkMatchExhaustiveness warns on an enum match missing a variant (guarded cases never cover; unknowns suppress).
func (a *Analyzer) checkMatchExhaustiveness(subject ast.Expression, cases []ast.MatchCase, tok token.Token) {
	if subject == nil {
		return
	}
	st := a.expressionTypeName(subject)
	if !st.known {
		return
	}
	info, ok := a.enums[st.name]
	if !ok || len(info.variants) == 0 {
		return
	}
	covered := map[string]bool{}
	variantSet := map[string]bool{}
	for _, v := range info.variants {
		variantSet[v] = true
	}
	for _, mc := range cases {
		if mc.Guard != nil {
			continue
		}
		if mc.Default {
			return
		}
		// No-payload variants parse as type patterns (Enum.Variant, or a union TypeRef for `A | B`).
		if mc.Type != nil {
			if collectTypeVariants(mc.Type, st.name, variantSet, covered) {
				return
			}
			continue
		}
		if mc.EnumVariant != nil && mc.EnumVariant.Variant != nil {
			covered[mc.EnumVariant.Variant.Value] = true
			continue
		}
		markCoveredVariant(mc.Pattern, st.name, variantSet, covered)
		for _, alt := range mc.Alternates {
			markCoveredVariant(alt, st.name, variantSet, covered)
		}
	}
	var missing []string
	for _, v := range info.variants {
		if !covered[v] {
			missing = append(missing, v)
		}
	}
	if len(missing) == 0 {
		return
	}
	a.ruleWarningAt(tok, "match-nonexhaustive",
		"match on enum '%s' is not exhaustive: missing %s (add the missing case(s) or a 'default:' case)",
		st.name, strings.Join(missing, ", "))
}

// markCoveredVariant records the variant a selector or (qualified) identifier names.
func markCoveredVariant(expr ast.Expression, enumName string, variantSet, covered map[string]bool) {
	switch e := expr.(type) {
	case *ast.SelectorExpression:
		if e.Name != nil && variantSet[e.Name.Value] {
			covered[e.Name.Value] = true
		}
	case *ast.Identifier:
		if v, ok := variantFromQualified(e.Value, enumName, variantSet); ok {
			covered[v] = true
		}
	}
}

// collectTypeVariants records variants from a (possibly union) type pattern,
// returning true when it is a catch-all over the whole enum (bare enum or `any`).
func collectTypeVariants(tr *ast.TypeRef, enumName string, variantSet, covered map[string]bool) bool {
	if tr == nil {
		return false
	}
	if tr.Operator == "|" || tr.Operator == "&" {
		left := collectTypeVariants(tr.Left, enumName, variantSet, covered)
		right := collectTypeVariants(tr.Right, enumName, variantSet, covered)
		return left || right
	}
	if !strings.Contains(tr.Name, ".") {
		return tr.Name == enumName || strings.EqualFold(tr.Name, "any")
	}
	if v, ok := variantFromQualified(tr.Name, enumName, variantSet); ok {
		covered[v] = true
	}
	return false
}

// variantFromQualified resolves Enum.Variant or a bare variant, requiring the prefix to match.
func variantFromQualified(name, enumName string, variantSet map[string]bool) (string, bool) {
	if enum, variant, ok := strings.Cut(name, "."); ok {
		if enum == enumName && variantSet[variant] {
			return variant, true
		}
		return "", false
	}
	if variantSet[name] {
		return name, true
	}
	return "", false
}

// tokenOfExpression returns the leading token of an AST expression,
// or a zero Token if the type isn't recognised. The Expression
// interface intentionally doesn't expose a Token() method; this
// helper centralises the type switch used for diagnostic anchoring.
func tokenOfExpression(expr ast.Expression) token.Token {
	switch e := expr.(type) {
	case *ast.Identifier:
		return e.Token
	case *ast.IntegerLiteral:
		return e.Token
	case *ast.FloatLiteral:
		return e.Token
	case *ast.DecimalLiteral:
		return e.Token
	case *ast.StringLiteral:
		return e.Token
	case *ast.EmbeddedLiteral:
		return e.Token
	case *ast.PrefixExpression:
		return e.Token
	case *ast.InfixExpression:
		return e.Token
	case *ast.PostfixExpression:
		return e.Token
	case *ast.AssignmentExpression:
		return e.Token
	case *ast.CallExpression:
		return tokenOfExpression(e.Callee)
	case *ast.SelectorExpression:
		return tokenOfExpression(e.Object)
	case *ast.IndexExpression:
		return tokenOfExpression(e.Left)
	case *ast.ListLiteral:
		return e.Token
	case *ast.DictLiteral:
		return e.Token
	case *ast.SetLiteral:
		return e.Token
	case *ast.FunctionLiteral:
		return e.Token
	case *ast.CastExpression:
		return e.Token
	case *ast.TernaryExpression:
		return e.Token
	case *ast.Literal:
		return e.Token
	case *ast.InterpolatedString:
		return e.Token
	case *ast.FormattedInterpolation:
		return e.Token
	case *ast.ListComprehension:
		return e.Token
	case *ast.SetComprehension:
		return e.Token
	case *ast.DictComprehension:
		return e.Token
	case *ast.GeneratorComprehension:
		return e.Token
	case *ast.IterableSource:
		return e.Token
	case *ast.PipeExpression:
		return e.Token
	case *ast.PartialExpression:
		return e.Token
	case *ast.RangeExpression:
		return e.Token
	case *ast.MatchExpression:
		return e.Token
	case *ast.AwaitExpression:
		return e.Token
	case *ast.SpreadExpression:
		return e.Token
	}
	return token.Token{}
}

// reassignedNames collects every identifier a statement of program writes after declaring it.
func reassignedNames(program *ast.Program) map[string]bool {
	names := map[string]bool{}
	ast.Inspect(program, func(node any) {
		switch n := node.(type) {
		case *ast.AssignmentExpression:
			if ident, ok := n.Left.(*ast.Identifier); ok {
				names[ident.Value] = true
			}
		case *ast.DestructuringStatement:
			ast.Inspect(n, func(inner any) {
				if ident, ok := inner.(*ast.Identifier); ok {
					names[ident.Value] = true
				}
			})
		}
	})
	return names
}
