package semantic

import (
	"strings"

	"geblang/internal/ast"
)

// ClassDecl is the resolved shape of a class used by cross-module
// method-existence checks. Method/field names are stored lowercased
// (dispatch is case-insensitive at storage level).
type ClassDecl struct {
	Name            string
	Parent          string // declared parent class name, or ""
	ParentArguments []*ast.TypeRef
	Implements      []string // implemented interface names
	// ImplementsArguments holds each implemented interface's type arguments, parallel to Implements.
	ImplementsArguments [][]*ast.TypeRef
	Methods             map[string]bool
	Fields              map[string]bool
	// HasCall marks a `__call` or `__callStatic` method (dynamic dispatch):
	// callers must not flag unknown methods on such a class.
	HasCall bool
	// Decorated marks class-level decorators, which may inject members:
	// callers must bail rather than risk a false positive.
	Decorated bool
	// MethodSigs holds the overload signatures per (lowercased) method name,
	// for static argument validation. A name in Methods may be absent here.
	MethodSigs map[string][]MethodSignature
	// TypeParams are the class's declared generic parameter names.
	TypeParams []string
	// FieldTypes maps lowercased field name -> declared type, nil where untyped.
	FieldTypes map[string]*ast.TypeRef
	// Statics maps a lowercased static member name to true for a field, false for a method.
	Statics map[string]bool
	// Instance holds the lowercased names of instance fields and methods.
	Instance map[string]bool
	// Declared maps a member name as written to true for a method, false for a field; constructors are left out.
	Declared map[string]bool
}

// methodSignatureFromFunc captures a method's parameter types + arity for
// static call validation. Geblang methods take `this` implicitly, so the
// AST parameters are exactly the caller-supplied arguments.
func methodSignatureFromFunc(m *ast.FunctionStatement) MethodSignature {
	sig := MethodSignature{}
	for _, g := range m.Generics {
		if g != nil && g.Name != nil {
			sig.TypeParams = append(sig.TypeParams, g.Name.Value)
		}
	}
	for _, p := range m.Parameters {
		sig.Params = append(sig.Params, p.Type)
		if p.Name != nil {
			sig.Names = append(sig.Names, p.Name.Value)
		}
		sig.Defaults = append(sig.Defaults, p.Default != nil)
		if p.Variadic {
			sig.Variadic = true
		}
		if p.Default == nil && !p.Variadic {
			sig.Required++
		}
	}
	if !m.Async && !ast.BlockContainsYield(m.Body) {
		sig.Declared = m.ReturnType
		if len(m.Decorators) == 0 {
			sig.Return = m.ReturnType
		}
	}
	return sig
}

// MethodSignature is one overload of a class method: the declared
// parameter types plus arity, so callers can validate call arguments
// statically. A nil Params entry marks an untyped parameter.
type MethodSignature struct {
	Params     []*ast.TypeRef
	Required   int // positional args that must be supplied (no default, not variadic)
	Variadic   bool
	TypeParams []string // the method's own generic parameter names
	Names      []string // declared parameter names, parallel to Params
	Defaults   []bool   // whether each parameter declares a default
	Static     bool
	Decorated  bool
	// Return is the declared result type; nil when untyped or when a decorator, async or yield changes the value a call yields.
	Return *ast.TypeRef
	// Declared is the written return type, nil for async and generator methods, kept even when a decorator withholds Return.
	Declared *ast.TypeRef
	// Wraps marks a decorator that resolves to a callable and so may replace the method.
	Wraps bool
	// constructs reports, for a module function, that every result is a new instance of exactly the class it declares to return.
	constructs func() bool
}

// InterfaceDecl is the resolved shape of an interface. Methods include
// both abstract signatures and default-implementation names; an
// instance responds to all of them.
type InterfaceDecl struct {
	Name            string
	Parents         []string
	ParentArguments [][]*ast.TypeRef
	Methods         map[string]bool
	Fields          map[string]bool
	FieldTypes      map[string]*ast.TypeRef
	TypeParams      []string
	// AbstractSigs and DefaultSigs hold the overloads per lowercased method name.
	AbstractSigs map[string][]MethodSignature
	DefaultSigs  map[string][]MethodSignature
}

// ModuleModel is the class/interface surface of one parsed module.
type ModuleModel struct {
	Classes    map[string]ClassDecl
	Interfaces map[string]InterfaceDecl
	// Enums shapes each enum as a parentless class: its methods, implemented interfaces and built-in variant accessors as fields.
	Enums map[string]ClassDecl
}

// ModuleCallSignatures returns the signatures a call to `name` in another module must match: the overloads of an undecorated top-level function, or an undecorated class's constructors (one empty signature when a class with no parent declares none). ok is false when the name is not such a declaration, so callers stay silent.
func ModuleCallSignatures(program *ast.Program, name string) ([]MethodSignature, bool) {
	if program == nil {
		return nil, false
	}
	var sigs []MethodSignature
	for _, stmt := range program.Statements {
		if exp, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exp.Statement
		}
		switch s := stmt.(type) {
		case *ast.FunctionStatement:
			if s.Name == nil || s.Name.Value != name {
				continue
			}
			if len(s.Decorators) > 0 {
				return nil, false
			}
			sig := methodSignatureFromFunc(s)
			sig.constructs = func() bool { return alwaysConstructs(program, s) }
			sigs = append(sigs, sig)
		case *ast.ClassStatement:
			if s.Name == nil || s.Name.Value != name {
				continue
			}
			if len(s.Decorators) > 0 {
				return nil, false
			}
			var classGenerics []string
			for _, g := range s.Generics {
				if g != nil && g.Name != nil {
					classGenerics = append(classGenerics, g.Name.Value)
				}
			}
			var ctors []MethodSignature
			for _, member := range s.Members {
				if m, ok := member.(*ast.FunctionStatement); ok && m.Name != nil && m.Name.Value == s.Name.Value {
					if len(m.Decorators) > 0 {
						return nil, false
					}
					sig := methodSignatureFromFunc(m)
					sig.TypeParams = append(sig.TypeParams, classGenerics...)
					ctors = append(ctors, sig)
				}
			}
			if len(ctors) == 0 {
				if s.Extends != nil {
					// The constructor may be inherited from a parent elsewhere.
					return nil, false
				}
				ctors = []MethodSignature{{}}
			}
			return ctors, true
		}
	}
	return sigs, len(sigs) > 0
}

// ConstructorlessSubclassSignatures returns the no-argument constructor of an undecorated, constructor-less subclass in program whose extends chain resolves to source classes; a built-in ancestor may accept arguments.
func ConstructorlessSubclassSignatures(program *ast.Program, canonical, name string, load func(string) (*ast.Program, bool)) ([]MethodSignature, bool) {
	if program == nil {
		return nil, false
	}
	for _, stmt := range program.Statements {
		if exp, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exp.Statement
		}
		s, ok := stmt.(*ast.ClassStatement)
		if !ok || s.Name == nil || s.Name.Value != name {
			continue
		}
		if len(s.Decorators) > 0 || s.Extends == nil {
			return nil, false
		}
		for _, member := range s.Members {
			if m, ok := member.(*ast.FunctionStatement); ok && m.Name != nil && m.Name.Value == s.Name.Value {
				return nil, false
			}
		}
		if !NewSourceTypeGraph(program, canonical, load).sourceRootedClass(name) {
			return nil, false
		}
		return []MethodSignature{{}}, true
	}
	return nil, false
}

// ExtractModel walks a parsed program and returns its class/interface
// declarations. Pure (no IO); the check package calls it per module to
// build a cross-module class graph. Keys are the declared names (as
// written); member sets are lowercased.
func ExtractModel(program *ast.Program) ModuleModel {
	model := ModuleModel{
		Classes:    map[string]ClassDecl{},
		Interfaces: map[string]InterfaceDecl{},
		Enums:      map[string]ClassDecl{},
	}
	if program == nil {
		return model
	}
	scope := decoratorScope(program.Statements)
	var walk func(stmt ast.Statement)
	walk = func(stmt ast.Statement) {
		switch s := stmt.(type) {
		case *ast.ExportStatement:
			walk(s.Statement)
		case *ast.ClassStatement:
			if s.Name == nil {
				return
			}
			decl := ClassDecl{
				Name:       s.Name.Value,
				Methods:    map[string]bool{},
				Fields:     map[string]bool{},
				FieldTypes: map[string]*ast.TypeRef{},
				Decorated:  len(s.Decorators) > 0,
				MethodSigs: map[string][]MethodSignature{},
				Statics:    map[string]bool{},
				Instance:   map[string]bool{},
				Declared:   map[string]bool{},
			}
			for _, g := range s.Generics {
				if g != nil && g.Name != nil {
					decl.TypeParams = append(decl.TypeParams, g.Name.Value)
				}
			}
			if s.Extends != nil {
				decl.Parent = s.Extends.Name
				decl.ParentArguments = s.Extends.Arguments
			}
			for _, iface := range s.Implements {
				decl.Implements = append(decl.Implements, iface.Name)
				decl.ImplementsArguments = append(decl.ImplementsArguments, iface.Arguments)
			}
			for _, member := range s.Members {
				switch m := member.(type) {
				case *ast.FunctionStatement:
					if m.Name == nil {
						continue
					}
					name := strings.ToLower(m.Name.Value)
					decl.Methods[name] = true
					if _, isField := decl.Declared[m.Name.Value]; !isField && m.Name.Value != decl.Name {
						decl.Declared[m.Name.Value] = true
					}
					if m.Static {
						decl.Statics[name] = false
					} else {
						decl.Instance[name] = true
					}
					sig := methodSignatureFromFunc(m)
					sig.Static, sig.Decorated, sig.Wraps = m.Static, len(m.Decorators) > 0, wrapsResult(m.Decorators, scope)
					decl.MethodSigs[name] = append(decl.MethodSigs[name], sig)
					if name == "__call" || name == "__callstatic" {
						decl.HasCall = true
					}
				case *ast.DeclarationStatement:
					if m.Name != nil {
						lower := strings.ToLower(m.Name.Value)
						decl.Fields[lower] = true
						decl.Declared[m.Name.Value] = false
						decl.FieldTypes[lower] = m.Type
						if strings.HasPrefix(m.Kind, "static ") {
							decl.Statics[lower] = true
						} else {
							decl.Instance[lower] = true
						}
					}
				}
			}
			model.Classes[s.Name.Value] = decl
		case *ast.EnumStatement:
			if s.Name == nil {
				return
			}
			decl := ClassDecl{Name: s.Name.Value, Methods: map[string]bool{}, Fields: map[string]bool{"variant": true, "fields": true}, MethodSigs: map[string][]MethodSignature{}, Statics: map[string]bool{}, Instance: map[string]bool{}}
			if s.BackingType != nil {
				decl.Fields["value"] = true
			}
			for _, iface := range s.Implements {
				decl.Implements = append(decl.Implements, iface.Name)
				decl.ImplementsArguments = append(decl.ImplementsArguments, iface.Arguments)
			}
			for _, m := range s.Methods {
				if m.Name == nil {
					continue
				}
				name := strings.ToLower(m.Name.Value)
				decl.Methods[name] = true
				decl.Instance[name] = true
				sig := methodSignatureFromFunc(m)
				sig.Decorated, sig.Wraps = len(m.Decorators) > 0, wrapsResult(m.Decorators, scope)
				decl.MethodSigs[name] = append(decl.MethodSigs[name], sig)
			}
			model.Enums[s.Name.Value] = decl
		case *ast.InterfaceStatement:
			if s.Name == nil {
				return
			}
			decl := InterfaceDecl{Name: s.Name.Value, Methods: map[string]bool{}, Fields: map[string]bool{}, FieldTypes: map[string]*ast.TypeRef{}, AbstractSigs: map[string][]MethodSignature{}, DefaultSigs: map[string][]MethodSignature{}}
			for _, g := range s.Generics {
				if g != nil && g.Name != nil {
					decl.TypeParams = append(decl.TypeParams, g.Name.Value)
				}
			}
			for _, parent := range s.Parents {
				decl.Parents = append(decl.Parents, parent.Name)
				decl.ParentArguments = append(decl.ParentArguments, parent.Arguments)
			}
			for _, method := range s.Methods {
				if method.Name != nil {
					name := strings.ToLower(method.Name.Value)
					decl.Methods[name] = true
					// No result type: an implementer may be async or a generator.
					sig := methodSignatureFromFunc(&ast.FunctionStatement{Generics: method.Generics, Parameters: method.Parameters})
					sig.Declared = method.ReturnType
					decl.AbstractSigs[name] = append(decl.AbstractSigs[name], sig)
				}
			}
			for _, def := range s.Defaults {
				if def.Name != nil {
					name := strings.ToLower(def.Name.Value)
					decl.Methods[name] = true
					sig := methodSignatureFromFunc(def)
					sig.Static, sig.Decorated, sig.Wraps = def.Static, len(def.Decorators) > 0, wrapsResult(def.Decorators, scope)
					decl.DefaultSigs[name] = append(decl.DefaultSigs[name], sig)
				}
			}
			for _, field := range s.Fields {
				if field.Name != nil {
					decl.Fields[strings.ToLower(field.Name.Value)] = true
					decl.FieldTypes[strings.ToLower(field.Name.Value)] = field.Type
				}
			}
			model.Interfaces[s.Name.Value] = decl
		}
	}
	for _, stmt := range program.Statements {
		walk(stmt)
	}
	return model
}
