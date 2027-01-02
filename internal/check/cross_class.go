package check

import (
	"sort"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/semantic"
	"geblang/internal/typealias"
)

// classGraph resolves the classes and interfaces visible to a file per module scope, so qualified, aliased and from-imported names reach their declaration.
type classGraph struct {
	file *moduleScope
	// classes, enums and interfaces index bare names over the file and its direct imports, for the file's receiver types that carry no module; ambiguous marks a name with several owners.
	classes    map[string]scopedClass
	enums      map[string]scopedClass
	interfaces map[string]scopedInterface
	owners     map[string]*moduleScope
	ambiguous  map[string]bool
	// testBase holds the spellings that name the native test.Test base in this program.
	testBase map[string]bool
	modules  map[string]*moduleScope
	opts     Options
	cache    *ModuleCache
}

type moduleScope struct {
	canonical string
	model     semantic.ModuleModel
	imports   map[string]string
	from      map[string][2]string
	// qualifiers holds the prefix each import's types carry, by module.
	qualifiers map[string][]string
	// opaque holds the names native imports bind; the graph cannot see their classes.
	opaque       map[string]bool
	canonicalize func(*ast.TypeRef) *ast.TypeRef
	aliases      map[string]*ast.TypeRef
	nativeTypes  typealias.Lookup
}

// nativeSpelling names the native types in ref by their module, so another file reads them alike.
func (s *moduleScope) nativeSpelling(ref *ast.TypeRef) *ast.TypeRef {
	return typealias.Expand(ref, s.nativeTypes)
}

// qualifiersOf lists, in order, the prefixes that name a type of target in s.
func (s *moduleScope) qualifiersOf(g *classGraph, target *moduleScope) []string {
	var out []string
	for canonical, qualifiers := range s.qualifiers {
		if g.modules[canonical] == target {
			out = append(out, qualifiers...)
		}
	}
	sort.Strings(out)
	return out
}

type scopedClass struct {
	decl  semantic.ClassDecl
	scope *moduleScope
}

type scopedInterface struct {
	decl  semantic.InterfaceDecl
	scope *moduleScope
}

type classKey struct {
	scope *moduleScope
	name  string
}

// newModuleScope records a module's declarations plus its import bindings and from-import local names.
func newModuleScope(program *ast.Program, opts Options) *moduleScope {
	scope := &moduleScope{model: semantic.ExtractModel(program), imports: map[string]string{}, qualifiers: map[string][]string{}, from: map[string][2]string{}, opaque: map[string]bool{}, aliases: map[string]*ast.TypeRef{}, nativeTypes: noAliases}
	if program == nil {
		return scope
	}
	scope.nativeTypes = native.ScopedTypeLookup(program, "", noAliases)
	self := program.DeclaredModule()
	opaqueImport := func(canonical string) bool {
		return IsNativeImport(canonical) && (canonical == self || !stdlibSourceModule(canonical, opts))
	}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			if alias, ok := exported.Statement.(*ast.TypeAliasStatement); ok {
				stmt = alias
			}
		}
		switch st := stmt.(type) {
		case *ast.TypeAliasStatement:
			if st.Name != nil && st.Type != nil {
				scope.aliases[st.Name.Value] = st.Type
			}
		case *ast.ImportStatement:
			canonical := joinPath(st.Path)
			if canonical == "" {
				continue
			}
			if opaqueImport(canonical) {
				if st.Alias != nil && !st.TypesSpelled {
					scope.opaque[st.Alias.Value] = true
				} else if st.TypesSpelled {
					scope.opaque[canonical] = true
				} else {
					scope.opaque[canonical] = true
					scope.opaque[st.Path[len(st.Path)-1]] = true
				}
				continue
			}
			scope.imports[canonical] = canonical
			scope.imports[st.TypeQualifier()] = canonical
			scope.qualifiers[canonical] = append(scope.qualifiers[canonical], st.TypeQualifier())
		case *ast.FromImportStatement:
			canonical := joinPath(st.Path)
			if canonical == "" {
				continue
			}
			if opaqueImport(canonical) {
				for _, n := range st.Names {
					if n.Name != nil {
						scope.opaque[n.Local()] = true
					}
				}
				continue
			}
			for _, n := range st.Names {
				if n.Name != nil {
					scope.from[n.Local()] = [2]string{canonical, n.Name.Value}
				}
			}
		}
	}
	return scope
}

// buildClassGraph indexes the file under check and its directly-imported source modules; other modules load on demand.
func buildClassGraph(program *ast.Program, opts Options, cache *ModuleCache) *classGraph {
	g := &classGraph{
		classes:    map[string]scopedClass{},
		enums:      map[string]scopedClass{},
		interfaces: map[string]scopedInterface{},
		owners:     map[string]*moduleScope{},
		ambiguous:  map[string]bool{},
		testBase:   testBaseSpellings(program),
		modules:    map[string]*moduleScope{},
		opts:       opts,
		cache:      cache,
	}
	g.file = newModuleScope(program, opts)
	g.file.bindScopedImports(program)
	g.merge(g.file)
	for _, canonical := range importedModulePaths(program) {
		if scope := g.module(canonical); scope != nil {
			g.merge(scope)
		}
	}
	return g
}

// bindScopedImports adds the imports made inside bodies; a prefix that names different modules in different places names none here.
func (s *moduleScope) bindScopedImports(program *ast.Program) {
	scoped := map[string]string{}
	ast.Walk(program, func(node any) bool {
		imp, ok := node.(*ast.ImportStatement)
		if !ok {
			return true
		}
		qualifier, canonical := imp.TypeQualifier(), joinPath(imp.Path)
		if _, bound := s.imports[qualifier]; !bound && !s.opaque[qualifier] {
			if other, seen := scoped[qualifier]; seen && other != canonical {
				canonical = ""
			}
			scoped[qualifier] = canonical
		}
		return true
	})
	for qualifier, canonical := range scoped {
		if canonical == "" || IsNativeImport(canonical) {
			s.opaque[qualifier] = true
		} else {
			s.imports[qualifier] = canonical
		}
	}
}

func (g *classGraph) module(canonical string) *moduleScope {
	if scope, ok := g.modules[canonical]; ok {
		return scope
	}
	g.modules[canonical] = nil
	if g.opts.Resolver == nil || (IsNativeImport(canonical) && !stdlibSourceModule(canonical, g.opts)) {
		return nil
	}
	path, err := g.opts.Resolver.Chosen(canonical)
	if err != nil {
		return nil
	}
	prog, _, err := g.cache.load(path)
	if err != nil {
		return nil
	}
	scope := newModuleScope(prog, g.opts)
	scope.canonical = canonical
	scope.canonicalize = typealias.Canonicalizer(prog, canonical)
	g.modules[canonical] = scope
	return scope
}

// stdlibSourceModule reports a native-named module whose external import resolves to its standard library source.
func stdlibSourceModule(canonical string, opts Options) bool {
	if opts.Resolver == nil {
		return false
	}
	path, err := opts.Resolver.Resolve(canonical)
	return err == nil && fileUnderStdlib(path, opts.Resolver)
}

// importedModulePaths returns the canonical paths of every module the
// program imports, via either `import m` or `from m import ...`.
func testBaseSpellings(program *ast.Program) map[string]bool {
	spellings := map[string]bool{"test.Test": true}
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			isNative := joinPath(s.Path) == "test" && IsNativeImport("test")
			if s.Alias != nil && !s.TypesSpelled {
				if isNative {
					spellings[s.Alias.Value+".Test"] = true
				} else if s.Alias.Value == "test" {
					delete(spellings, "test.Test")
				}
			}
		case *ast.FromImportStatement:
			if joinPath(s.Path) != "test" || !IsNativeImport("test") {
				continue
			}
			for _, n := range s.Names {
				if n.Name != nil && n.Name.Value == "Test" {
					spellings[n.Local()] = true
				}
			}
		}
	}
	return spellings
}

func importedModulePaths(program *ast.Program) []string {
	var paths []string
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			if p := joinPath(s.Path); p != "" {
				paths = append(paths, p)
			}
		case *ast.FromImportStatement:
			if p := joinPath(s.Path); p != "" {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

func (g *classGraph) merge(scope *moduleScope) {
	index := func(name string) bool {
		if owner, seen := g.owners[name]; seen {
			g.ambiguous[name] = g.ambiguous[name] || owner != scope
			return owner == scope
		}
		g.owners[name] = scope
		return true
	}
	for name, decl := range scope.model.Classes {
		if index(name) {
			g.classes[name] = scopedClass{decl, scope}
		}
	}
	for name, decl := range scope.model.Enums {
		if index(name) {
			g.enums[name] = scopedClass{decl, scope}
		}
	}
	for name, decl := range scope.model.Interfaces {
		if index(name) {
			g.interfaces[name] = scopedInterface{decl, scope}
		}
	}
}

// declares reports a class, interface, enum or type alias of scope's own.
func (s *moduleScope) declares(name string) bool {
	_, isClass := s.model.Classes[name]
	_, isEnum := s.model.Enums[name]
	_, isInterface := s.model.Interfaces[name]
	return isClass || isEnum || isInterface || s.aliases[name] != nil
}

// indexed reports whether the bare-name indexes answer for name: the file neither declares it nor sees it in two imports.
func (g *classGraph) indexed(scope *moduleScope, name string) bool {
	return scope == g.file && !scope.declares(name) && !g.ambiguous[name] && !semantic.IsAmbientTypeName(name)
}

// target maps a qualified or from-imported name written in scope to its declaring module and bare name; bound reports that scope binds the name, and mod is nil when that module is not visible.
func (g *classGraph) target(scope *moduleScope, name string) (mod *moduleScope, bare string, bound bool) {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		qualifier := name[:dot]
		if scope.opaque[qualifier] {
			return nil, "", true
		}
		canonical, ok := scope.imports[qualifier]
		if !ok {
			// An expanded alias names the declaring module, which scope need not import.
			canonical = qualifier
		}
		return g.module(canonical), name[dot+1:], true
	}
	if scope.opaque[name] {
		return nil, "", true
	}
	if ref, ok := scope.from[name]; ok {
		return g.module(ref[0]), ref[1], true
	}
	return nil, "", false
}

// lookupClass resolves name as written in scope.
func (g *classGraph) lookupClass(scope *moduleScope, name string) (scopedClass, bool) {
	return g.lookupDecl(scope, name, func(m semantic.ModuleModel) map[string]semantic.ClassDecl { return m.Classes }, g.classes)
}

// lookupEnum is lookupClass for an enum, shaped as a parentless class.
func (g *classGraph) lookupEnum(scope *moduleScope, name string) (scopedClass, bool) {
	return g.lookupDecl(scope, name, func(m semantic.ModuleModel) map[string]semantic.ClassDecl { return m.Enums }, g.enums)
}

// lookupClassOrEnum resolves a method receiver type, which may name a class or an enum.
func (g *classGraph) lookupClassOrEnum(scope *moduleScope, name string) (scopedClass, bool) {
	if c, ok := g.lookupClass(scope, name); ok {
		return c, true
	}
	return g.lookupEnum(scope, name)
}

func (g *classGraph) isEnum(name string) bool {
	if _, isClass := g.lookupClass(g.file, name); isClass {
		return false
	}
	_, isEnum := g.lookupEnum(g.file, name)
	return isEnum
}

func (g *classGraph) lookupDecl(scope *moduleScope, name string, decls func(semantic.ModuleModel) map[string]semantic.ClassDecl, index map[string]scopedClass) (scopedClass, bool) {
	scope, name, _, ok := g.followAliases(scope, name)
	if !ok {
		return scopedClass{}, false
	}
	if mod, bare, bound := g.target(scope, name); bound {
		if mod == nil {
			return scopedClass{}, false
		}
		decl, found := decls(mod.model)[bare]
		return scopedClass{decl, mod}, found
	}
	if decl, found := decls(scope.model)[name]; found {
		return scopedClass{decl, scope}, true
	}
	if !g.indexed(scope, name) {
		return scopedClass{}, false
	}
	c, ok := index[name]
	return c, ok
}

// portableRef reports whether ref, written in scope, means the same types when read in the file under check.
func (g *classGraph) portableRef(scope *moduleScope, ref *ast.TypeRef) bool {
	if ref == nil || scope == g.file {
		return true
	}
	if ref.Name != "" && !namesSameTypeEverywhere(ref.Name) {
		_, isClass := scope.model.Classes[ref.Name]
		_, isIface := scope.model.Interfaces[ref.Name]
		if !isClass && !isIface {
			return false
		}
		if c, ok := g.lookupClass(g.file, ref.Name); isClass && (!ok || c.scope != scope) {
			return false
		}
		if i, found, _ := g.lookupInterface(g.file, ref.Name); isIface && (!found || i.scope != scope) {
			return false
		}
	}
	for _, arg := range ref.NestedTypes() {
		if !g.portableRef(scope, arg) {
			return false
		}
	}
	return g.portableRef(scope, ref.Left) && g.portableRef(scope, ref.Right)
}

// lookupInterface resolves name like lookupClass; ok is false when nothing scope can see answers for it.
func (g *classGraph) lookupInterface(scope *moduleScope, name string) (scopedInterface, bool, bool) {
	if mod, bare, bound := g.target(scope, name); bound {
		if mod == nil {
			return scopedInterface{}, false, false
		}
		decl, found := mod.model.Interfaces[bare]
		return scopedInterface{decl, mod}, found, true
	}
	if decl, found := scope.model.Interfaces[name]; found {
		return scopedInterface{decl, scope}, true, true
	}
	if !g.indexed(scope, name) {
		return scopedInterface{}, false, false
	}
	i, found := g.interfaces[name]
	return i, found, true
}

// resolveInterface is lookupInterface through type aliases; args are the type arguments an alias supplies.
func (g *classGraph) resolveInterface(scope *moduleScope, name string) (scopedInterface, []*ast.TypeRef, bool, bool) {
	scope, name, args, ok := g.followAliases(scope, name)
	if !ok {
		return scopedInterface{}, nil, false, false
	}
	i, found, ok := g.lookupInterface(scope, name)
	return i, args, found, ok
}

// followAliases returns the declaration name a chain of type aliases ends at; ok is false for an alias of a union, intersection or nullable type.
func (g *classGraph) followAliases(scope *moduleScope, name string) (*moduleScope, string, []*ast.TypeRef, bool) {
	var args []*ast.TypeRef
	for depth := 0; depth < 16; depth++ {
		aliasScope, alias := g.lookupAlias(scope, name)
		if alias == nil {
			return scope, name, args, true
		}
		if alias.Operator != "" || alias.Nullable || alias.ListAlias {
			return nil, "", nil, false
		}
		if len(alias.Arguments) > 0 {
			args = g.boundArguments(aliasScope, alias.Arguments, nil, nil)
		}
		scope, name = aliasScope, alias.Name
	}
	return nil, "", nil, false
}

// aliasedClass names the class that member, a type alias declared in module canonical, stands for; aliased reports whether member is an alias at all.
func (g *classGraph) aliasedClass(canonical, member string) (module, class string, aliased bool) {
	scope := g.module(canonical)
	if scope == nil || scope.aliases[member] == nil {
		return canonical, member, false
	}
	c, ok := g.lookupClass(scope, member)
	// An alias that binds type arguments is not exported as a value.
	if _, _, args, _ := g.followAliases(scope, member); !ok || len(args) > 0 {
		return "", "", true
	}
	return c.scope.canonical, c.decl.Name, true
}

func (g *classGraph) lookupAlias(scope *moduleScope, name string) (*moduleScope, *ast.TypeRef) {
	if mod, bare, bound := g.target(scope, name); bound {
		if mod == nil {
			return nil, nil
		}
		return mod, mod.aliases[bare]
	}
	if strings.Contains(name, ".") {
		return nil, nil
	}
	return scope, scope.aliases[name]
}

// surface returns a class's methods and fields across its hierarchy; ok is false on any uncertainty so callers stay silent.
func (g *classGraph) surface(className string) (map[string]bool, bool) {
	return g.surfaceIn(g.file, className)
}

// surfaceIn is surface for a class name written in scope.
func (g *classGraph) surfaceIn(scope *moduleScope, className string) (map[string]bool, bool) {
	members := map[string]bool{}
	seen := map[classKey]bool{}
	for name, parent := className, ""; name != ""; {
		if g.testBase[parent] {
			for m := range native.TestBaseMethods {
				members[strings.ToLower(m)] = true
			}
			return members, true
		}
		c, ok := g.lookupClassOrEnum(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] || c.decl.HasCall || c.decl.Decorated {
			return nil, false
		}
		seen[key] = true
		for m := range c.decl.Methods {
			members[m] = true
		}
		// Fields are members marked false: obj.field(...) fails at runtime on both backends.
		for f := range c.decl.Fields {
			if _, ok := members[f]; !ok {
				members[f] = false
			}
		}
		for _, iface := range c.decl.Implements {
			if !g.addInterfaceMembers(c.scope, iface, members, map[classKey]bool{}) {
				return nil, false
			}
		}
		scope, name, parent = c.scope, c.decl.Parent, c.decl.Parent
	}
	return members, true
}

// namesNoMethod reports that member, compared by case, is a field of className or matches only its constructor.
func (g *classGraph) namesNoMethod(className, member string) bool {
	seen := map[classKey]bool{}
	method, constructor := false, false
	for scope, name := g.file, className; name != ""; {
		c, ok := g.lookupClass(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] {
			break
		}
		seen[key] = true
		if isMethod, declared := c.decl.Declared[member]; declared && !isMethod {
			return true
		} else if declared {
			method = true
		}
		constructor = constructor || strings.EqualFold(member, c.decl.Name) && c.decl.Methods[strings.ToLower(member)]
		scope, name = c.scope, c.decl.Parent
	}
	return constructor && !method
}

// staticMember reports whether memberLower reaches a static member through an instance of className, and whether it is a field; ok is false on any uncertainty.
func (g *classGraph) staticMember(className, memberLower string) (static, field, ok bool) {
	seen := map[classKey]bool{}
	for scope, name, parent := g.file, className, ""; name != ""; {
		if g.testBase[parent] {
			return false, false, false
		}
		c, found := g.lookupClass(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !found || seen[key] || c.decl.HasCall || c.decl.Decorated || c.decl.Methods["__get"] {
			return false, false, false
		}
		seen[key] = true
		if c.decl.Instance[memberLower] {
			return false, false, true
		}
		members := map[string]bool{}
		for _, iface := range c.decl.Implements {
			if !g.addInterfaceMembers(c.scope, iface, members, map[classKey]bool{}) {
				return false, false, false
			}
		}
		if _, inIface := members[memberLower]; inIface {
			return false, false, true
		}
		if isField, isStatic := c.decl.Statics[memberLower]; isStatic && !static {
			static, field = true, isField
		}
		scope, name, parent = c.scope, c.decl.Parent, c.decl.Parent
	}
	if static && g.subclassShadows(className, memberLower) {
		return false, false, false
	}
	return static, field, true
}

// subclassShadows reports a known subclass of className that declares memberLower as an instance member, which an instance of it reads instead.
func (g *classGraph) subclassShadows(className, memberLower string) bool {
	scopes := []*moduleScope{g.file}
	for _, scope := range g.modules {
		if scope != nil {
			scopes = append(scopes, scope)
		}
	}
	return g.anySubclass(className, scopes, func(c scopedClass) bool { return c.decl.Instance[memberLower] })
}

// anySubclass reports whether match accepts a subclass of className declared in scopes, or className is unknown.
func (g *classGraph) anySubclass(className string, scopes []*moduleScope, match func(scopedClass) bool) bool {
	target, ok := g.lookupClass(g.file, className)
	if !ok {
		return true
	}
	targetKey := classKey{target.scope, target.decl.Name}
	for _, scope := range scopes {
		for _, decl := range scope.model.Classes {
			if decl.Parent == "" || !match(scopedClass{decl, scope}) {
				continue
			}
			seen := map[classKey]bool{}
			for cur, curScope := decl, scope; cur.Parent != ""; {
				parent, found := g.lookupClass(curScope, cur.Parent)
				key := classKey{parent.scope, parent.decl.Name}
				if !found || seen[key] {
					break
				}
				if key == targetKey {
					return true
				}
				seen[key] = true
				cur, curScope = parent.decl, parent.scope
			}
		}
	}
	return false
}

// methodSignatures returns the class's own and inherited overloads, interface defaults included, or an interface's declared overloads; ok=false on any uncertainty so callers stay silent.
func (g *classGraph) methodSignatures(className, methodLower string, typeArguments []*ast.TypeRef) ([]semantic.MethodSignature, bool) {
	if _, isClass := g.lookupClass(g.file, className); !isClass {
		if _, _, found, _ := g.resolveInterface(g.file, className); found {
			sigs, ok := g.interfaceSignatures(g.file, className, typeArguments, methodLower, true, map[classKey]bool{})
			return sigs, ok && len(sigs) > 0
		}
	}
	seen := map[classKey]bool{}
	var sigs []semantic.MethodSignature
	for scope, name, parent := g.file, className, ""; name != ""; {
		if g.testBase[parent] {
			base, ok := testBaseSignatures(methodLower)
			if ok {
				sigs = append(sigs, base...)
			}
			break
		}
		if _, _, aliasArguments, _ := g.followAliases(scope, name); len(aliasArguments) > 0 {
			typeArguments = aliasArguments
		}
		c, ok := g.lookupClassOrEnum(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] || c.decl.HasCall || c.decl.Decorated {
			return nil, false
		}
		seen[key] = true
		bindings := typeBindings(c.decl.TypeParams, typeArguments)
		for _, sig := range c.decl.MethodSigs[methodLower] {
			sigs = append(sigs, g.boundSignature(c.scope, sig, c.decl.TypeParams, bindings))
		}
		// A class method of the same name replaces every interface default.
		if !c.decl.Methods[methodLower] {
			for i, iface := range c.decl.Implements {
				defaults, ok := g.interfaceSignatures(c.scope, iface, g.boundArguments(c.scope, c.decl.ImplementsArguments[i], c.decl.TypeParams, bindings), methodLower, false, map[classKey]bool{})
				if !ok {
					return nil, false
				}
				sigs = append(sigs, defaults...)
			}
		}
		typeArguments = g.boundArguments(c.scope, c.decl.ParentArguments, c.decl.TypeParams, bindings)
		scope, name, parent = c.scope, c.decl.Parent, c.decl.Parent
	}
	if len(sigs) == 0 {
		return nil, false
	}
	return sigs, true
}

// interfaceSignatures returns name's default overloads of methodLower and its parents', plus the abstract ones when abstract is set; ok is false when an interface in the chain is unresolvable.
func (g *classGraph) interfaceSignatures(scope *moduleScope, name string, typeArguments []*ast.TypeRef, methodLower string, abstract bool, seen map[classKey]bool) ([]semantic.MethodSignature, bool) {
	i, aliasArguments, found, ok := g.resolveInterface(scope, name)
	if !ok || !found {
		return nil, false
	}
	if len(aliasArguments) > 0 {
		typeArguments = aliasArguments
	}
	key := classKey{i.scope, i.decl.Name}
	if seen[key] {
		return nil, true
	}
	seen[key] = true
	bindings := typeBindings(i.decl.TypeParams, typeArguments)
	var sigs []semantic.MethodSignature
	for _, sig := range i.decl.DefaultSigs[methodLower] {
		sigs = append(sigs, g.boundSignature(i.scope, sig, i.decl.TypeParams, bindings))
	}
	if abstract {
		for _, sig := range i.decl.AbstractSigs[methodLower] {
			sigs = append(sigs, g.boundSignature(i.scope, sig, i.decl.TypeParams, bindings))
		}
	}
	for p, parent := range i.decl.Parents {
		inherited, ok := g.interfaceSignatures(i.scope, parent, g.boundArguments(i.scope, i.decl.ParentArguments[p], i.decl.TypeParams, bindings), methodLower, abstract, seen)
		if !ok {
			return nil, false
		}
		sigs = append(sigs, inherited...)
	}
	return sigs, true
}

func typeBindings(params []string, arguments []*ast.TypeRef) map[string]*ast.TypeRef {
	bindings := map[string]*ast.TypeRef{}
	for i, param := range params {
		if i < len(arguments) {
			bindings[param] = arguments[i]
		}
	}
	return bindings
}

// boundArguments spells a supertype's type arguments, written in scope, as the file under check reads them.
func (g *classGraph) boundArguments(scope *moduleScope, refs []*ast.TypeRef, params []string, bindings map[string]*ast.TypeRef) []*ast.TypeRef {
	out := make([]*ast.TypeRef, len(refs))
	for i, ref := range refs {
		out[i] = g.boundMethodRef(scope, ref, params, nil, bindings)
	}
	return out
}

func (g *classGraph) boundSignature(scope *moduleScope, sig semantic.MethodSignature, params []string, bindings map[string]*ast.TypeRef) semantic.MethodSignature {
	bound := sig
	bound.Params = make([]*ast.TypeRef, len(sig.Params))
	for i, ref := range sig.Params {
		bound.Params[i] = g.boundParamRef(scope, ref, params, sig.TypeParams, bindings)
	}
	bound.Return = g.boundMethodRef(scope, sig.Return, params, sig.TypeParams, bindings)
	bound.Declared = g.boundMethodRef(scope, sig.Declared, params, sig.TypeParams, bindings)
	return bound
}

// staticMethodSignatures is methodSignatures for a call on the class name: ok is false unless every overload is an undecorated static.
func (g *classGraph) staticMethodSignatures(className, methodLower string, typeArguments []*ast.TypeRef) ([]semantic.MethodSignature, bool) {
	sigs, ok := g.methodSignatures(className, methodLower, typeArguments)
	if !ok {
		return nil, false
	}
	for _, sig := range sigs {
		if !sig.Static || sig.Decorated {
			return nil, false
		}
	}
	return sigs, true
}

// portableReturn spells a return type as the file under check reads it: unchanged, or qualified by the file's alias for the declaring module.
func (g *classGraph) portableReturn(scope *moduleScope, ref *ast.TypeRef) *ast.TypeRef {
	ref = scope.nativeSpelling(ref)
	portable := g.portableRef(scope, ref)
	if ref == nil || scope == g.file || len(ref.Arguments) > 0 || ref.Left != nil || strings.Contains(ref.Name, ".") {
		if portable {
			return ref
		}
		return nil
	}
	if _, isClass := scope.model.Classes[ref.Name]; !isClass {
		if portable {
			return ref
		}
		return nil
	}
	if c, ok := g.lookupClass(g.file, ref.Name); ok && c.scope == scope && g.file.from[ref.Name] != [2]string{} {
		return ref
	}
	for _, alias := range g.file.qualifiersOf(g, scope) {
		name := alias + "." + ref.Name
		if c, ok := g.lookupClass(g.file, name); ok && c.scope == scope {
			return &ast.TypeRef{Token: ref.Token, Name: name, Nullable: ref.Nullable}
		}
	}
	if portable {
		return ref
	}
	return nil
}

// typeRefNamesAny reports whether ref mentions any of names (a class's type parameters).
func typeRefNamesAny(ref *ast.TypeRef, names []string) bool {
	if ref == nil || len(names) == 0 {
		return false
	}
	for _, name := range names {
		if strings.EqualFold(ref.Name, name) {
			return true
		}
	}
	for _, arg := range ref.NestedTypes() {
		if typeRefNamesAny(arg, names) {
			return true
		}
	}
	return typeRefNamesAny(ref.Left, names) || typeRefNamesAny(ref.Right, names)
}

// fieldType returns the declared type of a field, walking ancestors; ok=false on any uncertainty.
func (g *classGraph) fieldType(className, fieldLower string) (*ast.TypeRef, bool) {
	seen := map[classKey]bool{}
	for scope, name := g.file, className; name != ""; {
		c, ok := g.lookupClass(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] || c.decl.HasCall || c.decl.Decorated {
			return nil, false
		}
		seen[key] = true
		if ref, found := c.decl.FieldTypes[fieldLower]; found {
			ref = c.scope.nativeSpelling(ref)
			if ref == nil || typeRefNamesAny(ref, c.decl.TypeParams) || !g.portableRef(c.scope, ref) {
				return nil, false
			}
			return ref, true
		}
		if ref, found, ok := g.implementedFieldType(c, fieldLower, nil); !ok || found {
			return ref, ref != nil
		}
		scope, name = c.scope, c.decl.Parent
	}
	return nil, false
}

// boundFieldType is fieldType with the class's type parameters bound to typeArguments through every ancestor's parent arguments.
func (g *classGraph) boundFieldType(className, fieldLower string, typeArguments []*ast.TypeRef) (*ast.TypeRef, bool) {
	seen := map[classKey]bool{}
	for scope, name := g.file, className; name != ""; {
		c, ok := g.lookupClass(scope, name)
		key := classKey{c.scope, c.decl.Name}
		if !ok || seen[key] || c.decl.HasCall || c.decl.Decorated {
			return nil, false
		}
		seen[key] = true
		bindings := map[string]*ast.TypeRef{}
		for i, param := range c.decl.TypeParams {
			if i < len(typeArguments) {
				bindings[param] = typeArguments[i]
			}
		}
		if ref, found := c.decl.FieldTypes[fieldLower]; found {
			bound := g.boundMethodRef(c.scope, ref, c.decl.TypeParams, nil, bindings)
			return bound, bound != nil
		}
		if ref, found, ok := g.implementedFieldType(c, fieldLower, bindings); !ok || found {
			return ref, ref != nil
		}
		parentArguments := make([]*ast.TypeRef, len(c.decl.ParentArguments))
		for i, ref := range c.decl.ParentArguments {
			parentArguments[i] = g.boundMethodRef(c.scope, ref, c.decl.TypeParams, nil, bindings)
		}
		typeArguments = parentArguments
		scope, name = c.scope, c.decl.Parent
	}
	return nil, false
}

// implementedFieldType is interfaceFieldType over the interfaces c implements, with c's own type parameters bound by bindings.
func (g *classGraph) implementedFieldType(c scopedClass, fieldLower string, bindings map[string]*ast.TypeRef) (*ast.TypeRef, bool, bool) {
	for i, iface := range c.decl.Implements {
		arguments := g.boundArguments(c.scope, c.decl.ImplementsArguments[i], c.decl.TypeParams, bindings)
		if ref, found, ok := g.interfaceFieldType(c.scope, iface, arguments, fieldLower, map[classKey]bool{}); !ok || found {
			return ref, found, ok
		}
	}
	return nil, false, true
}

// interfaceFieldType reports an interface-provided field's declared type with the clause's type arguments; ok is false only on an ambiguous name.
func (g *classGraph) interfaceFieldType(scope *moduleScope, name string, typeArguments []*ast.TypeRef, fieldLower string, seen map[classKey]bool) (*ast.TypeRef, bool, bool) {
	i, aliasArguments, found, ok := g.resolveInterface(scope, name)
	if !ok {
		return nil, false, false
	}
	key := classKey{i.scope, i.decl.Name}
	if !found || seen[key] {
		return nil, false, true
	}
	seen[key] = true
	if len(aliasArguments) > 0 {
		typeArguments = aliasArguments
	}
	bindings := typeBindings(i.decl.TypeParams, typeArguments)
	if ref, found := i.decl.FieldTypes[fieldLower]; found {
		if len(i.decl.TypeParams) > 0 {
			return g.boundMethodRef(i.scope, ref, i.decl.TypeParams, nil, bindings), true, true
		}
		ref = i.scope.nativeSpelling(ref)
		if ref == nil || !g.portableRef(i.scope, ref) {
			return nil, true, true
		}
		return ref, true, true
	}
	for p, parent := range i.decl.Parents {
		arguments := g.boundArguments(i.scope, i.decl.ParentArguments[p], i.decl.TypeParams, bindings)
		if ref, found, ok := g.interfaceFieldType(i.scope, parent, arguments, fieldLower, seen); !ok || found {
			return ref, found, ok
		}
	}
	return nil, false, true
}

func (g *classGraph) addInterfaceMembers(scope *moduleScope, name string, members map[string]bool, seen map[classKey]bool) bool {
	i, _, found, ok := g.resolveInterface(scope, name)
	if !ok || !found {
		return false // unresolvable interface may carry default methods
	}
	key := classKey{i.scope, i.decl.Name}
	if seen[key] {
		return true
	}
	seen[key] = true
	for m := range i.decl.Methods {
		members[m] = true
	}
	for f := range i.decl.Fields {
		if _, ok := members[f]; !ok {
			members[f] = false
		}
	}
	for _, parent := range i.decl.Parents {
		if !g.addInterfaceMembers(i.scope, parent, members, seen) {
			return false
		}
	}
	return true
}

// testBaseParamType types an assertion's message and the text assertThrows/assertThrowsOf expect; the callable stays any because the static callable type excludes classes.
func testBaseParamType(methodLower, param string) *ast.TypeRef {
	if methodLower != "fail" && methodLower != "skip" && strings.HasPrefix(param, "string ") {
		return &ast.TypeRef{Name: "string"}
	}
	return &ast.TypeRef{Name: "any", Nullable: true}
}

// testBaseSignatures checks only the argument count of an inherited assertion, except as testBaseParamType types it.
func testBaseSignatures(methodLower string) ([]semantic.MethodSignature, bool) {
	for name, doc := range native.TestBaseMethods {
		if strings.ToLower(name) != methodLower {
			continue
		}
		var sigs []semantic.MethodSignature
		for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
			sig := semantic.MethodSignature{}
			for _, p := range params {
				sig.Params = append(sig.Params, testBaseParamType(methodLower, p))
				if !strings.Contains(p, " = ") {
					sig.Required++
				}
			}
			sigs = append(sigs, sig)
		}
		return sigs, true
	}
	return nil, false
}
