package semantic

import (
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
)

// SourceTypeGraph resolves classes, interfaces and enums across source modules by following lexical imports, without evaluating module code.
type SourceTypeGraph struct {
	root     string
	load     func(string) (*ast.Program, bool)
	programs map[string]*ast.Program
	decls    map[string]map[string]sourceDecl
}

type sourceDecl struct {
	module   string
	name     string
	generics []string
	parents  []*ast.TypeRef
	extends  *ast.TypeRef
	isClass  bool
	// variants holds an enum's payload-free variants, the ones that are values.
	variants map[string]bool
	// aliasArgs are the type arguments of the alias that led here, written in aliasModule.
	aliasArgs   []*ast.TypeRef
	aliasModule string
}

func (d sourceDecl) id() string { return d.module + ":" + d.name }

// canonType is a type with every nominal name resolved to its declaring module; nil stands for an unknown or unbound type.
type canonType struct {
	name     string
	nullable bool
	args     []*canonType
}

func (c *canonType) key() (string, bool) {
	if c == nil {
		return "", false
	}
	out := c.name
	if c.nullable {
		out = "?" + out
	}
	if len(c.args) > 0 {
		parts := make([]string, len(c.args))
		for i, arg := range c.args {
			part, ok := arg.key()
			if !ok {
				return "", false
			}
			parts[i] = part
		}
		out += "<" + strings.Join(parts, ",") + ">"
	}
	return out, true
}

func NewSourceTypeGraph(program *ast.Program, canonical string, load func(string) (*ast.Program, bool)) *SourceTypeGraph {
	return &SourceTypeGraph{
		root:     canonical,
		load:     load,
		programs: map[string]*ast.Program{canonical: program},
		decls:    map[string]map[string]sourceDecl{},
	}
}

func (g *SourceTypeGraph) program(module string) *ast.Program {
	if p, present := g.programs[module]; present {
		return p
	}
	p, ok := g.load(module)
	if !ok {
		p = nil
	}
	g.programs[module] = p
	return p
}

func (g *SourceTypeGraph) declarations(module string) map[string]sourceDecl {
	if decls, ok := g.decls[module]; ok {
		return decls
	}
	decls := map[string]sourceDecl{}
	if p := g.program(module); p != nil {
		for _, stmt := range p.Statements {
			if export, ok := stmt.(*ast.ExportStatement); ok {
				stmt = export.Statement
			}
			switch stmt := stmt.(type) {
			case *ast.ClassStatement:
				parents := append([]*ast.TypeRef(nil), stmt.Implements...)
				if stmt.Extends != nil {
					parents = append(parents, stmt.Extends)
				}
				decls[stmt.Name.Value] = sourceDecl{module: module, name: stmt.Name.Value, generics: typeParamNames(stmt.Generics), parents: parents, extends: stmt.Extends, isClass: true}
			case *ast.InterfaceStatement:
				decls[stmt.Name.Value] = sourceDecl{module: module, name: stmt.Name.Value, generics: typeParamNames(stmt.Generics), parents: stmt.Parents}
			case *ast.EnumStatement:
				variants := map[string]bool{}
				for _, variant := range stmt.Variants {
					if variant.Name != nil && len(variant.FieldTypes) == 0 {
						variants[variant.Name.Value] = true
					}
				}
				decls[stmt.Name.Value] = sourceDecl{module: module, name: stmt.Name.Value, parents: stmt.Implements, variants: variants}
			}
		}
	}
	g.decls[module] = decls
	return decls
}

// globalType is the declared type of an exported top-level variable of module.
func (g *SourceTypeGraph) globalType(module, name string) (*ast.TypeRef, bool) {
	p := g.program(module)
	if p == nil {
		return nil, false
	}
	for _, stmt := range p.Statements {
		export, ok := stmt.(*ast.ExportStatement)
		if !ok {
			continue
		}
		if decl, ok := export.Statement.(*ast.DeclarationStatement); ok && decl.Name != nil && decl.Name.Value == name && decl.Type != nil {
			return decl.Type, true
		}
	}
	return nil, false
}

func typeParamNames(params []*ast.TypeParam) []string {
	out := make([]string, 0, len(params))
	for _, param := range params {
		out = append(out, param.Name.Value)
	}
	return out
}

// decl resolves name as written in module to its declaration.
func (g *SourceTypeGraph) decl(module, name string) (sourceDecl, bool) {
	return g.declWithin(module, name, map[string]bool{})
}

func (g *SourceTypeGraph) declWithin(module, name string, seen map[string]bool) (sourceDecl, bool) {
	if seen[module+":"+name] {
		return sourceDecl{}, false
	}
	seen[module+":"+name] = true
	if d, ok := g.declarations(module)[name]; ok {
		return d, true
	}
	p := g.program(module)
	if p == nil {
		return sourceDecl{}, false
	}
	byPath := ""
	for _, stmt := range p.Statements {
		if export, ok := stmt.(*ast.ExportStatement); ok {
			stmt = export.Statement
		}
		switch stmt := stmt.(type) {
		case *ast.TypeAliasStatement:
			if target, ok := aliasedName(stmt, name); ok {
				d, ok := g.declWithin(module, target, seen)
				if len(d.aliasArgs) == 0 {
					d.aliasArgs, d.aliasModule = stmt.Type.Arguments, module
				}
				return d, ok
			}
		case *ast.ImportStatement:
			path := strings.Join(stmt.Path, ".")
			if suffix, ok := strings.CutPrefix(name, stmt.TypeQualifier()+"."); ok && !strings.Contains(suffix, ".") {
				return g.declWithin(path, suffix, seen)
			}
			// Another import may own this spelling as its alias, so the full path is only the fallback.
			if suffix, ok := strings.CutPrefix(name, path+"."); ok && !strings.Contains(suffix, ".") {
				byPath = path
			}
		case *ast.FromImportStatement:
			for _, item := range stmt.Names {
				if item.Name != nil && item.Local() == name {
					return g.declWithin(strings.Join(stmt.Path, "."), item.Name.Value, seen)
				}
			}
		}
	}
	if byPath != "" {
		return g.declWithin(byPath, strings.TrimPrefix(name, byPath+"."), seen)
	}
	// An expanded alias names the declaring module, which the root need not import.
	if i := strings.LastIndex(name, "."); i > 0 && module == g.root {
		return g.declWithin(name[:i], name[i+1:], seen)
	}
	return sourceDecl{}, false
}

// aliasedName is the declaration name stmt gives as another spelling of name; a nullable or combined target is no declaration.
func aliasedName(stmt *ast.TypeAliasStatement, name string) (string, bool) {
	target := stmt.Type
	if stmt.Name.Value != name || target == nil || target.Operator != "" || target.ListAlias || target.Signature || target.Nullable || ast.IsBuiltinTypeName(target.Name) {
		return "", false
	}
	return target.Name, true
}

// canonRef resolves a type written in module; a name in bindings is a type parameter of the declaration being walked.
func (g *SourceTypeGraph) canonRef(module string, ref *ast.TypeRef, bindings map[string]*canonType) *canonType {
	if ref == nil || ref.Operator != "" || ref.ListAlias || ref.Signature {
		return nil
	}
	if bound, isParam := bindings[ref.Name]; isParam {
		if len(ref.Arguments) > 0 || bound == nil {
			return nil
		}
		out := *bound
		out.nullable = out.nullable || ref.Nullable
		return &out
	}
	out := &canonType{nullable: ref.Nullable}
	if ast.IsBuiltinTypeName(ref.Name) {
		if strings.EqualFold(ref.Name, "any") {
			return nil
		}
		out.name = strings.ToLower(ref.Name)
	} else {
		d, ok := g.decl(module, ref.Name)
		if !ok {
			return nil
		}
		out.name = d.id()
		if len(d.aliasArgs) > 0 {
			out.args = g.aliasArguments(d)
			return out
		}
	}
	for _, arg := range ref.Arguments {
		out.args = append(out.args, g.canonRef(module, arg, bindings))
	}
	return out
}

func (g *SourceTypeGraph) aliasArguments(d sourceDecl) []*canonType {
	out := make([]*canonType, len(d.aliasArgs))
	for i, arg := range d.aliasArgs {
		out[i] = g.canonRef(d.aliasModule, arg, nil)
	}
	return out
}

// canonInfo resolves a type the root module's analyzer computed.
func (g *SourceTypeGraph) canonInfo(t typeInfo) *canonType {
	if !t.known || len(t.union) > 0 || strings.EqualFold(t.name, "any") {
		return nil
	}
	out := &canonType{nullable: t.nullable}
	if ast.IsBuiltinTypeName(t.name) {
		out.name = strings.ToLower(t.name)
	} else {
		d, ok := g.decl(g.root, t.name)
		if !ok {
			return nil
		}
		out.name = d.id()
	}
	for _, arg := range t.args {
		out.args = append(out.args, g.canonInfo(arg))
	}
	return out
}

// ancestor walks d's extends and implements clauses to target; complete is false when some clause could not be resolved.
func (g *SourceTypeGraph) ancestor(d sourceDecl, bindings map[string]*canonType, target string, seen map[string]bool) (args []*canonType, found, complete bool) {
	if d.id() == target {
		out := make([]*canonType, len(d.generics))
		for i, param := range d.generics {
			out[i] = bindings[param]
		}
		return out, true, true
	}
	if seen[d.id()] {
		return nil, false, true
	}
	seen[d.id()] = true
	complete = true
	for _, ref := range d.parents {
		if ref == nil {
			continue
		}
		parent, ok := g.decl(d.module, ref.Name)
		if !ok {
			complete = false
			continue
		}
		args := g.aliasArguments(parent)
		if len(args) == 0 {
			for _, arg := range ref.Arguments {
				args = append(args, g.canonRef(d.module, arg, bindings))
			}
		}
		clause := map[string]*canonType{}
		for i, param := range parent.generics {
			clause[param] = nil
			if i < len(args) {
				clause[param] = args[i]
			}
		}
		out, hit, full := g.ancestor(parent, clause, target, seen)
		if hit {
			return out, true, true
		}
		complete = complete && full
	}
	return nil, false, complete
}

func (g *SourceTypeGraph) start(actual typeInfo) (sourceDecl, map[string]*canonType, bool) {
	d, ok := g.decl(g.root, actual.name)
	if !ok {
		return sourceDecl{}, nil, false
	}
	args := g.aliasArguments(d)
	if len(args) == 0 {
		for _, arg := range actual.args {
			args = append(args, g.canonInfo(arg))
		}
	}
	bindings := map[string]*canonType{}
	for i, param := range d.generics {
		bindings[param] = nil
		if i < len(args) {
			bindings[param] = args[i]
		}
	}
	return d, bindings, true
}

// classExtends reports whether the class actual names is target or descends from it; known is false when either is no source class or a parent cannot be resolved.
func (g *SourceTypeGraph) classExtends(target, actual string) (assignable, known bool) {
	wanted, ok := g.decl(g.root, target)
	if !ok || !wanted.isClass {
		return false, false
	}
	current, ok := g.decl(g.root, actual)
	for seen := map[string]bool{}; ; {
		if !ok || !current.isClass || seen[current.id()] {
			return false, false
		}
		seen[current.id()] = true
		if current.id() == wanted.id() {
			return true, true
		}
		if current.extends == nil {
			return false, true
		}
		current, ok = g.decl(current.module, current.extends.Name)
	}
}

// extends reports whether actual names target or a type it extends or implements; known is false when the answer depends on unresolved source.
func (g *SourceTypeGraph) extends(target, actual string) (assignable, known bool) {
	wanted, ok := g.decl(g.root, target)
	if !ok {
		return false, false
	}
	d, _, ok := g.start(typeInfo{name: actual, known: true})
	if !ok {
		return false, false
	}
	_, found, complete := g.ancestor(d, map[string]*canonType{}, wanted.id(), map[string]bool{})
	if found {
		return true, true
	}
	return false, complete
}

// argsAssignable compares target's type arguments with those actual's clauses bind to target's declaration.
func (g *SourceTypeGraph) argsAssignable(target, actual typeInfo) (assignable, resolved bool) {
	wanted, ok := g.decl(g.root, target.name)
	if !ok {
		return true, false
	}
	d, bindings, ok := g.start(actual)
	if !ok {
		return true, false
	}
	bound, found, _ := g.ancestor(d, bindings, wanted.id(), map[string]bool{})
	if !found {
		return true, false
	}
	for i, want := range target.args {
		if i >= len(bound) {
			break
		}
		wantKey, wantOK := g.canonInfo(want).key()
		gotKey, gotOK := bound[i].key()
		if wantOK && gotOK && wantKey != gotKey {
			return false, true
		}
	}
	return true, true
}

// ancestryEnd follows the extends chain of name, as written in the root module, to the last name with no source declaration; closed is set when the chain ends inside source instead.
func (g *SourceTypeGraph) ancestryEnd(name string) (module, end string, closed bool) {
	module = g.root
	seen := map[string]bool{}
	for {
		d, ok := g.decl(module, name)
		if !ok {
			return module, name, false
		}
		if !d.isClass || d.extends == nil || seen[d.id()] {
			return d.module, d.name, true
		}
		seen[d.id()] = true
		module, name = d.module, d.extends.Name
	}
}

// sourceRootedClass reports whether name, as written in the root module, is a class whose whole extends chain resolves to source classes.
func (g *SourceTypeGraph) sourceRootedClass(name string) bool {
	module, end, closed := g.ancestryEnd(name)
	if !closed {
		return false
	}
	d, ok := g.decl(module, end)
	return ok && d.isClass && d.extends == nil
}

// nativeRoot is the built-in class a class written as name in the root module descends from, or name itself when it is one.
func (g *SourceTypeGraph) nativeRoot(name string) (string, bool) {
	module, end, closed := g.ancestryEnd(name)
	if closed {
		return "", false
	}
	return g.nativeClassNamed(module, end)
}

// nativeClassNamed resolves name through module's imports to a built-in class.
func (g *SourceTypeGraph) nativeClassNamed(module, name string) (string, bool) {
	p := g.program(module)
	if p == nil {
		return "", false
	}
	for _, stmt := range p.Statements {
		switch stmt := stmt.(type) {
		case *ast.ImportStatement:
			path := strings.Join(stmt.Path, ".")
			if class, ok := strings.CutPrefix(name, stmt.TypeQualifier()+"."); ok && isNativeClass(path, class) {
				return path + "." + class, true
			}
		case *ast.FromImportStatement:
			path := strings.Join(stmt.Path, ".")
			for _, item := range stmt.Names {
				if item.Name != nil && item.Local() == name && isNativeClass(path, item.Name.Value) {
					return path + "." + item.Name.Value, true
				}
			}
		}
	}
	return "", false
}

// isNativeClass excludes built-in interfaces, which a class of any ancestry can implement.
func isNativeClass(module, name string) bool {
	if !native.IsNativeType(module, name) {
		return false
	}
	_, isInterface := native.ModuleInterfaces(module)[name]
	return !isInterface
}

// isClass reports whether name, as written in the root module, resolves to a class declaration.
func (g *SourceTypeGraph) isClass(name string) bool {
	d, ok := g.decl(g.root, name)
	return ok && d.isClass
}

// isEnumVariant reports whether enum, as written in the root module, is an enum with the payload-free variant.
func (g *SourceTypeGraph) isEnumVariant(enum, variant string) bool {
	d, ok := g.decl(g.root, enum)
	return ok && d.variants[variant]
}
