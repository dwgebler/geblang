package check

import (
	"fmt"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

// checkCrossModuleInterfaceMethods reports a class or enum lacking a method that an interface declared in another module requires; the analyzer checks interfaces of the same file.
func checkCrossModuleInterfaceMethods(file string, program *ast.Program, opts Options) []Diagnostic {
	cache := opts.ModuleCache
	if cache == nil {
		cache = NewModuleCache()
	}
	r := &linkKindResolver{opts: opts, cache: cache, programs: map[string]*ast.Program{"": program}}
	var diags []Diagnostic
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		var kind string
		var name *ast.Identifier
		var implements []*ast.TypeRef
		methods := methodArities{}
		switch s := stmt.(type) {
		case *ast.ClassStatement:
			kind, name, implements = "class", s.Name, s.Implements
			if len(implements) == 0 || !r.collectClassMethods("", s, methods, 0) {
				continue
			}
		case *ast.EnumStatement:
			kind, name, implements = "enum", s.Name, s.Implements
			for _, method := range s.Methods {
				methods.add(method)
			}
			r.collectDefaults("", s.Implements, methods)
		default:
			continue
		}
		reported := map[*ast.FunctionSignature]bool{}
		for _, ref := range implements {
			for _, required := range r.requiredMethods("", ref.Name, 0, map[*ast.InterfaceStatement]bool{}) {
				if required.module == "" || reported[required.sig] || methods.has(required.sig) {
					continue
				}
				reported[required.sig] = true
				diags = append(diags, Diagnostic{
					File: file, Line: name.Token.Line, Column: name.Token.Column, Severity: SeverityError, Rule: "type",
					Message: fmt.Sprintf("%s %s implements %s but is missing compatible method %s", kind, name.Value, required.iface, signatureText(required.sig)),
				})
			}
		}
	}
	return diags
}

const anyArity = -1

// methodArities maps a lowercased method name to the parameter counts it is declared with.
type methodArities map[string]map[int]bool

func (m methodArities) add(method *ast.FunctionStatement) {
	if method != nil && method.Name != nil && !method.Static {
		m.addArity(method.Name.Value, len(method.Parameters))
	}
}

func (m methodArities) addArity(name string, arity int) {
	key := strings.ToLower(name)
	if m[key] == nil {
		m[key] = map[int]bool{}
	}
	m[key][arity] = true
}

func (m methodArities) has(sig *ast.FunctionSignature) bool {
	arities := m[strings.ToLower(sig.Name.Value)]
	return arities[len(sig.Parameters)] || arities[anyArity]
}

// collectClassMethods gathers a class's own, inherited and defaulted methods; false means an ancestor cannot be seen, so nothing can be concluded.
func (r *linkKindResolver) collectClassMethods(module string, class *ast.ClassStatement, methods methodArities, depth int) bool {
	if depth > 16 {
		return false
	}
	for _, member := range class.Members {
		if method, ok := member.(*ast.FunctionStatement); ok {
			methods.add(method)
		}
	}
	for _, decorator := range class.Decorators {
		if decorator.Name != nil && strings.EqualFold(decorator.Name.Value, "dataclass") {
			for _, generated := range []string{"__eq", "__string", "with"} {
				methods.addArity(generated, anyArity)
			}
		}
	}
	r.collectDefaults(module, class.Implements, methods)
	if class.Extends == nil {
		return true
	}
	declModule, bare, ok := r.declaringModule(module, class.Extends.Name, depth+1)
	if !ok {
		return runtime.IsBuiltinErrorClass(class.Extends.Name)
	}
	if parent := r.classDecl(declModule, bare); parent != nil {
		return r.collectClassMethods(declModule, parent, methods, depth+1)
	}
	inherited := native.LookupClassMethods(declModule + "." + bare)
	if declModule == "test" && bare == "Test" {
		inherited = native.TestBaseMethods
	}
	for name := range inherited {
		methods.addArity(name, anyArity)
	}
	return len(inherited) > 0
}

func (r *linkKindResolver) collectDefaults(module string, implements []*ast.TypeRef, methods methodArities) {
	for _, ref := range implements {
		for _, def := range r.inheritedDefaults(module, ref.Name, 0, map[*ast.InterfaceStatement]bool{}) {
			methods.addArity(def.method, anyArity)
		}
	}
}

func (r *linkKindResolver) classDecl(module, name string) *ast.ClassStatement {
	program := r.program(module)
	if program == nil {
		return nil
	}
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		if class, ok := stmt.(*ast.ClassStatement); ok && class.Name.Value == name {
			return class
		}
	}
	return nil
}

// declaringModule follows imports and plain type aliases from name as written in module to the module and bare name that declare it.
func (r *linkKindResolver) declaringModule(module, name string, depth int) (string, string, bool) {
	if depth > 16 {
		return "", "", false
	}
	program := r.program(module)
	if program == nil {
		return module, name, IsNativeImport(module)
	}
	if base, _, generic := strings.Cut(name, "<"); generic {
		name = strings.TrimSpace(base)
	}
	prefix, member, qualified := cutLastDot(name)
	for _, stmt := range program.Statements {
		if exported, ok := stmt.(*ast.ExportStatement); ok {
			stmt = exported.Statement
		}
		switch s := stmt.(type) {
		case *ast.ImportStatement:
			if qualified && s.TypeQualifier() == prefix {
				return r.declaringModule(strings.Join(s.Path, "."), member, depth+1)
			}
		case *ast.ClassStatement:
			if !qualified && s.Name.Value == name {
				return module, name, true
			}
		case *ast.TypeAliasStatement:
			if !qualified && s.Name.Value == name && s.Type != nil && s.Type.Operator == "" {
				return r.declaringModule(module, s.Type.Name, depth+1)
			}
		case *ast.FromImportStatement:
			for _, item := range s.Names {
				if !qualified && item.Name != nil && item.Local() == name {
					return r.declaringModule(strings.Join(s.Path, "."), item.Name.Value, depth+1)
				}
			}
		}
	}
	return "", "", false
}

type requiredMethod struct {
	iface  string
	module string
	sig    *ast.FunctionSignature
}

func (r *linkKindResolver) requiredMethods(module, name string, depth int, visited map[*ast.InterfaceStatement]bool) []requiredMethod {
	iface, declModule := r.interfaceDecl(module, name, depth)
	if iface == nil || visited[iface] {
		return nil
	}
	visited[iface] = true
	var out []requiredMethod
	for _, parent := range iface.Parents {
		out = append(out, r.requiredMethods(declModule, parent.Name, depth+1, visited)...)
	}
	for _, sig := range iface.Methods {
		if sig != nil && sig.Name != nil {
			out = append(out, requiredMethod{iface: iface.Name.Value, module: declModule, sig: sig})
		}
	}
	return out
}

// signatureText spells a required method; native interfaces leave parameters untyped, so those show their names.
func signatureText(sig *ast.FunctionSignature) string {
	params := make([]string, 0, len(sig.Parameters))
	for _, param := range sig.Parameters {
		if param.Type != nil {
			params = append(params, param.Type.String())
		} else if param.Name != nil {
			params = append(params, param.Name.Value)
		}
	}
	text := sig.Name.Value + "(" + strings.Join(params, ",") + ")"
	if sig.ReturnType != nil {
		text += ":" + sig.ReturnType.String()
	}
	return text
}

// nativeInterfaceProgram presents a native module's interfaces as declarations, or nil when it has none.
func nativeInterfaceProgram(module string) *ast.Program {
	interfaces := native.ModuleInterfaces(module)
	if len(interfaces) == 0 {
		return nil
	}
	program := &ast.Program{}
	for name, iface := range interfaces {
		program.Statements = append(program.Statements, &ast.ExportStatement{Statement: &ast.InterfaceStatement{Name: &ast.Identifier{Value: name}, Methods: iface.Methods}})
	}
	return program
}
