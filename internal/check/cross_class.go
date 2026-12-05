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
	// classes, interfaces and ambiguous index bare names over the file and its direct imports; the fallback for names typed in another module's context.
	classes    map[string]scopedClass
	interfaces map[string]scopedInterface
	ambiguous  map[string]bool
	// testBase holds the spellings that name the native test.Test base in this program.
	testBase map[string]bool
	modules  map[string]*moduleScope
	opts     Options
	cache    *ModuleCache
}

type moduleScope struct {
	model   semantic.ModuleModel
	imports map[string]string
	from    map[string][2]string
	// opaque holds the names native imports bind; the graph cannot see their classes.
	opaque       map[string]bool
	canonicalize func(*ast.TypeRef) *ast.TypeRef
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
func newModuleScope(program *ast.Program) *moduleScope {
	scope := &moduleScope{model: semantic.ExtractModel(program), imports: map[string]string{}, from: map[string][2]string{}, opaque: map[string]bool{}}
	if program == nil {
		return scope
	}
	for _, stmt := range program.Statements {
		switch st := stmt.(type) {
		case *ast.ImportStatement:
			canonical := joinPath(st.Path)
			if canonical == "" {
				continue
			}
			if IsNativeImport(canonical) {
				if st.Alias != nil {
					scope.opaque[st.Alias.Value] = true
				} else {
					scope.opaque[canonical] = true
					scope.opaque[st.Path[len(st.Path)-1]] = true
				}
				continue
			}
			scope.imports[canonical] = canonical
			if st.Alias != nil {
				scope.imports[st.Alias.Value] = canonical
			} else {
				scope.imports[st.Path[len(st.Path)-1]] = canonical
			}
		case *ast.FromImportStatement:
			canonical := joinPath(st.Path)
			if canonical == "" {
				continue
			}
			if IsNativeImport(canonical) {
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
		interfaces: map[string]scopedInterface{},
		ambiguous:  map[string]bool{},
		testBase:   testBaseSpellings(program),
		modules:    map[string]*moduleScope{},
		opts:       opts,
		cache:      cache,
	}
	g.file = newModuleScope(program)
	g.merge(g.file)
	for _, canonical := range importedModulePaths(program) {
		if scope := g.module(canonical); scope != nil {
			g.merge(scope)
		}
	}
	return g
}

func (g *classGraph) module(canonical string) *moduleScope {
	if scope, ok := g.modules[canonical]; ok {
		return scope
	}
	g.modules[canonical] = nil
	if g.opts.Resolver == nil || IsNativeImport(canonical) {
		return nil
	}
	path, err := g.opts.Resolver.Resolve(canonical)
	if err != nil {
		return nil
	}
	prog, _, err := g.cache.load(path)
	if err != nil {
		return nil
	}
	scope := newModuleScope(prog)
	scope.canonicalize = typealias.Canonicalizer(prog, canonical)
	g.modules[canonical] = scope
	return scope
}

// importedModulePaths returns the canonical paths of every module the
// program imports, via either `import m` or `from m import ...`.
func testBaseSpellings(program *ast.Program) map[string]bool {
	spellings := map[string]bool{"test.Test": true}
	for _, stmt := range program.Statements {
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			isNative := joinPath(s.Path) == "test" && IsNativeImport("test")
			if s.Alias != nil {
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
	for name, decl := range scope.model.Classes {
		if prev, seen := g.classes[name]; seen {
			if prev.scope != scope {
				g.ambiguous[name] = true
			}
			continue
		}
		g.classes[name] = scopedClass{decl, scope}
	}
	for name, decl := range scope.model.Interfaces {
		if prev, seen := g.interfaces[name]; seen {
			if prev.scope != scope {
				g.ambiguous[name] = true
			}
			continue
		}
		g.interfaces[name] = scopedInterface{decl, scope}
	}
}

// simpleName strips a module qualifier so "base.Base" -> "Base".
func simpleName(name string) string {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		return name[dot+1:]
	}
	return name
}

// target maps a qualified or from-imported name written in scope to its declaring module and bare name; bound reports that scope binds the name, and mod is nil when that module is not visible.
func (g *classGraph) target(scope *moduleScope, name string) (mod *moduleScope, bare string, bound bool) {
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		qualifier := name[:dot]
		if scope.opaque[qualifier] {
			return nil, "", true
		}
		if canonical, ok := scope.imports[qualifier]; ok {
			return g.module(canonical), name[dot+1:], true
		}
		return nil, "", false
	}
	if scope.opaque[name] {
		return nil, "", true
	}
	if ref, ok := scope.from[name]; ok {
		return g.module(ref[0]), ref[1], true
	}
	return nil, "", false
}

// lookupClass resolves name as written in scope; a bare name the file shares with an import stays ambiguous, since receiver types may be spelled in another module's context.
func (g *classGraph) lookupClass(scope *moduleScope, name string) (scopedClass, bool) {
	if mod, bare, bound := g.target(scope, name); bound {
		if mod == nil {
			return scopedClass{}, false
		}
		decl, found := mod.model.Classes[bare]
		return scopedClass{decl, mod}, found
	}
	if !strings.Contains(name, ".") && (scope != g.file || !g.ambiguous[name]) {
		if decl, found := scope.model.Classes[name]; found {
			return scopedClass{decl, scope}, true
		}
	}
	bare := simpleName(name)
	if g.ambiguous[bare] {
		return scopedClass{}, false
	}
	c, ok := g.classes[bare]
	return c, ok
}

// portableRef reports whether ref, written in scope, means the same types when read in the file under check.
func (g *classGraph) portableRef(scope *moduleScope, ref *ast.TypeRef) bool {
	if ref == nil || scope == g.file {
		return true
	}
	if ref.Name != "" && !semantic.IsAmbientTypeName(ref.Name) {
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
	for _, arg := range ref.Arguments {
		if !g.portableRef(scope, arg) {
			return false
		}
	}
	return g.portableRef(scope, ref.Left) && g.portableRef(scope, ref.Right)
}

// lookupInterface resolves name like lookupClass; ok is false only on an ambiguous name.
func (g *classGraph) lookupInterface(scope *moduleScope, name string) (scopedInterface, bool, bool) {
	if mod, bare, bound := g.target(scope, name); bound {
		if mod == nil {
			return scopedInterface{}, false, false
		}
		decl, found := mod.model.Interfaces[bare]
		return scopedInterface{decl, mod}, found, true
	}
	if !strings.Contains(name, ".") && (scope != g.file || !g.ambiguous[name]) {
		if decl, found := scope.model.Interfaces[name]; found {
			return scopedInterface{decl, scope}, true, true
		}
	}
	bare := simpleName(name)
	if g.ambiguous[bare] {
		return scopedInterface{}, false, false
	}
	i, found := g.interfaces[bare]
	return i, found, true
}

// surface returns a class's methods and fields across its hierarchy; ok is false on any uncertainty so callers stay silent.
func (g *classGraph) surface(className string) (map[string]bool, bool) {
	members := map[string]bool{}
	seen := map[classKey]bool{}
	for scope, name, parent := g.file, className, ""; name != ""; {
		if g.testBase[parent] {
			for m := range native.TestBaseMethods {
				members[strings.ToLower(m)] = true
			}
			return members, true
		}
		c, ok := g.lookupClass(scope, name)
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
	target, ok := g.lookupClass(g.file, className)
	if !ok {
		return true
	}
	targetKey := classKey{target.scope, target.decl.Name}
	scopes := []*moduleScope{g.file}
	for _, scope := range g.modules {
		if scope != nil {
			scopes = append(scopes, scope)
		}
	}
	for _, scope := range scopes {
		for _, decl := range scope.model.Classes {
			if !decl.Instance[memberLower] {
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

// methodSignatures returns the class's own and inherited overloads; ok=false on any uncertainty in the chain so callers stay silent.
func (g *classGraph) methodSignatures(className, methodLower string, typeArguments []*ast.TypeRef) ([]semantic.MethodSignature, bool) {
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
		for _, sig := range c.decl.MethodSigs[methodLower] {
			bound := sig
			bound.Params = make([]*ast.TypeRef, len(sig.Params))
			for i, ref := range sig.Params {
				bound.Params[i] = g.boundParamRef(c.scope, ref, c.decl.TypeParams, sig.TypeParams, bindings)
			}
			bound.Return = g.boundMethodRef(c.scope, sig.Return, c.decl.TypeParams, sig.TypeParams, bindings)
			sigs = append(sigs, bound)
		}
		parentArguments := make([]*ast.TypeRef, len(c.decl.ParentArguments))
		for i, ref := range c.decl.ParentArguments {
			parentArguments[i] = g.boundMethodRef(c.scope, ref, c.decl.TypeParams, nil, bindings)
		}
		typeArguments = parentArguments
		scope, name, parent = c.scope, c.decl.Parent, c.decl.Parent
	}
	if len(sigs) == 0 {
		return nil, false
	}
	return sigs, true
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
	var aliases []string
	for alias, canonical := range g.file.imports {
		if !strings.Contains(alias, ".") && g.modules[canonical] == scope {
			aliases = append(aliases, alias)
		}
	}
	sort.Strings(aliases)
	for _, alias := range aliases {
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
	for _, arg := range ref.Arguments {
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
			if ref == nil || typeRefNamesAny(ref, c.decl.TypeParams) || !g.portableRef(c.scope, ref) {
				return nil, false
			}
			return ref, true
		}
		for _, iface := range c.decl.Implements {
			if ref, found, ok := g.interfaceFieldType(c.scope, iface, fieldLower, map[classKey]bool{}); !ok {
				return nil, false
			} else if found {
				return ref, ref != nil
			}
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
		parentArguments := make([]*ast.TypeRef, len(c.decl.ParentArguments))
		for i, ref := range c.decl.ParentArguments {
			parentArguments[i] = g.boundMethodRef(c.scope, ref, c.decl.TypeParams, nil, bindings)
		}
		typeArguments = parentArguments
		scope, name = c.scope, c.decl.Parent
	}
	return nil, false
}

// interfaceFieldType reports an interface-provided field's declared type; ok is false only on an ambiguous name.
func (g *classGraph) interfaceFieldType(scope *moduleScope, name, fieldLower string, seen map[classKey]bool) (*ast.TypeRef, bool, bool) {
	i, found, ok := g.lookupInterface(scope, name)
	if !ok {
		return nil, false, false
	}
	key := classKey{i.scope, i.decl.Name}
	if !found || seen[key] {
		return nil, false, true
	}
	seen[key] = true
	if ref, found := i.decl.FieldTypes[fieldLower]; found {
		if ref == nil || len(i.decl.TypeParams) > 0 || !g.portableRef(i.scope, ref) {
			return nil, true, true
		}
		return ref, true, true
	}
	for _, parent := range i.decl.Parents {
		if ref, found, ok := g.interfaceFieldType(i.scope, parent, fieldLower, seen); !ok || found {
			return ref, found, ok
		}
	}
	return nil, false, true
}

func (g *classGraph) addInterfaceMembers(scope *moduleScope, name string, members map[string]bool, seen map[classKey]bool) bool {
	i, found, ok := g.lookupInterface(scope, name)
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

// testBaseSignatures types every parameter any: only the argument count of an inherited assertion is checked.
func testBaseSignatures(methodLower string) ([]semantic.MethodSignature, bool) {
	for name, doc := range native.TestBaseMethods {
		if strings.ToLower(name) != methodLower {
			continue
		}
		var sigs []semantic.MethodSignature
		for _, params := range append([][]string{doc.Params}, doc.Alternates...) {
			sig := semantic.MethodSignature{}
			for _, p := range params {
				sig.Params = append(sig.Params, &ast.TypeRef{Name: "any", Nullable: true})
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
