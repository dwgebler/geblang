package runtime

import (
	"regexp"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/typealias"
)

// DefaultMismatch adds to a parameter mismatch that the value is the default, when a type argument rather than the declaration refuses it.
func DefaultMismatch(message string, declared *ast.TypeRef, typeParams map[string]bool) string {
	if !TypeRefUsesTypeParameter(declared, typeParams) {
		return message
	}
	return message + " as its default value"
}

var typeNamePattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_.]*`)

// DeclaringClassBindings threads extends-clause arguments up from the instance to resolve an ancestor's bindings.
func DeclaringClassBindings(instance *Instance, declaring *Class) map[string]string {
	if instance == nil || instance.Class == nil || declaring == nil {
		return nil
	}
	if declaring == instance.Class || bindsOnly(instance, declaring) {
		return instance.TypeBindings
	}
	bindings := instance.TypeBindings
	for current := instance.Class; current != nil && current != declaring; current = current.Parent {
		if current.Parent == nil {
			return nil
		}
		bindings = current.parentBindings(bindings)
	}
	return bindings
}

// AncestorBindings is what the type parameters of declaring stand for in class, given those of class itself.
func AncestorBindings(class, declaring *Class, bindings map[string]string) map[string]string {
	bound := bindings
	for current := class; current != nil && current.Parent != nil && current != declaring; current = current.Parent {
		// A parent named without type arguments keeps what its subclass has for a parameter of the same name.
		if len(current.ParentArguments) > 0 {
			bound = current.parentBindings(bound)
		}
	}
	return bound
}

// parentBindings is what c's extends clause binds the type parameters of its parent to, given those of c itself.
func (c *Class) parentBindings(bindings map[string]string) map[string]string {
	next := map[string]string{}
	for i, param := range c.Parent.TypeParameters {
		if i >= len(c.ParentArguments) {
			break
		}
		if bound, ok := substituteTypeParams(strings.TrimSpace(c.ParentArguments[i]), c, bindings); ok {
			next[param] = bound
		}
	}
	return next
}

// bindsOnly reports that the instance's bindings are exactly those of declaring, with no generic class below it to rename them.
func bindsOnly(instance *Instance, declaring *Class) bool {
	if len(instance.TypeBindings) != len(declaring.TypeParameters) {
		return false
	}
	for _, param := range declaring.TypeParameters {
		if instance.TypeBindings[param] == "" {
			return false
		}
	}
	for class := instance.Class; class != declaring; class = class.Parent {
		if class == nil || len(class.TypeParameters) > 0 {
			return false
		}
		if class.Parent == declaring && len(class.ParentArguments) < len(declaring.TypeParameters) {
			return false
		}
	}
	return true
}

func lookupBinding(bindings map[string]string, name string) (string, bool) {
	if bound, ok := bindings[name]; ok && bound != "" {
		return bound, true
	}
	for key, bound := range bindings {
		if strings.EqualFold(key, name) && bound != "" {
			return bound, true
		}
	}
	return "", false
}

func isTypeParameter(params []string, name string) bool {
	for _, param := range params {
		if strings.EqualFold(param, name) {
			return true
		}
	}
	return false
}

func substituteTypeParams(arg string, class *Class, bindings map[string]string) (string, bool) {
	return substituteParams(arg, class.TypeParameters, bindings)
}

// substituteParams rewrites the type parameters params inside arg; ok is false when one is unbound.
func substituteParams(arg string, params []string, bindings map[string]string) (string, bool) {
	if isPlainIdentifier(arg) {
		if !isTypeParameter(params, arg) {
			return arg, true
		}
		return lookupBinding(bindings, arg)
	}
	ok, regroup := true, false
	out := typeNamePattern.ReplaceAllStringFunc(arg, func(name string) string {
		if !isTypeParameter(params, name) {
			return name
		}
		bound, found := lookupBinding(bindings, name)
		if !found {
			ok = false
			return name
		}
		regroup = regroup || strings.ContainsAny(bound, "?|&(")
		return bound
	})
	if ok && regroup && strings.ContainsAny(arg, "?|&[") {
		own := make(map[string]string, len(params))
		for _, param := range params {
			own[param], _ = lookupBinding(bindings, param)
		}
		// Text cannot nest these: `?T` bound to `?int` is `?int`, not `??int`.
		if grouped, changed := BindTypeName(arg, own); changed {
			return grouped, true
		}
	}
	return out, ok
}

// ResolveInheritedTypeBindings rebinds ancestors' type parameters through each extends clause from the instance's own bindings.
func ResolveInheritedTypeBindings(instance *Instance) {
	if instance == nil || instance.Class == nil {
		return
	}
	if instance.Class.typeNamesApart() {
		instance.resolveTypeScopes()
	} else if hasGenericAncestor(instance.Class) {
		bindInheritedParameters(instance)
	}
}

func bindInheritedParameters(instance *Instance) {
	owned := append(make([]string, 0, 8), instance.Class.TypeParameters...)
	bindings := instance.TypeBindings
	for current := instance.Class; hasGenericAncestor(current); current = current.Parent {
		parent := current.Parent
		var next map[string]string
		if hasGenericAncestor(parent) {
			next = map[string]string{}
		}
		for i, param := range parent.TypeParameters {
			if i >= len(current.ParentArguments) {
				break
			}
			bound, ok := substituteTypeParams(strings.TrimSpace(current.ParentArguments[i]), current, bindings)
			if !ok {
				continue
			}
			if next != nil {
				next[param] = bound
			}
			if !isTypeParameter(owned, param) {
				if instance.TypeBindings == nil {
					instance.TypeBindings = map[string]string{}
				}
				instance.TypeBindings[param] = bound
				owned = append(owned, param)
			}
		}
		bindings = next
	}
}

func hasGenericAncestor(class *Class) bool {
	for parent := class.Parent; parent != nil; parent = parent.Parent {
		if len(parent.TypeParameters) > 0 {
			return true
		}
	}
	return false
}

func isPlainIdentifier(s string) bool {
	if s == "" {
		return false
	}
	for i, ch := range s {
		if ch == '_' || (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (i > 0 && ch >= '0' && ch <= '9') {
			continue
		}
		return false
	}
	return true
}

// InterfaceBindings resolves the type parameters of the interface (module, name) through the implements clause of value's class chain or enum and any interface extends clauses between; unbound ones are omitted.
func InterfaceBindings(instance Value, module, name string, params []string) map[string]string {
	if len(params) == 0 {
		return nil
	}
	iface, bindings, found := implementedInterface(instance, module, name)
	if !found {
		return nil
	}
	out := map[string]string{}
	for j, param := range params {
		if j < len(iface.TypeParameters) {
			if bound, ok := lookupBinding(bindings, iface.TypeParameters[j]); ok {
				out[param] = bound
			}
		}
	}
	return out
}

// InterfaceTypeArguments returns the type arguments value's class chain or enum supplies to the interface (module, name), "" for an unbound one; an empty module matches by name.
func InterfaceTypeArguments(instance Value, module, name string) ([]string, bool) {
	iface, bindings, found := implementedInterface(instance, module, name)
	if !found {
		return nil, false
	}
	args := make([]string, len(iface.TypeParameters))
	for j, param := range iface.TypeParameters {
		if bound, ok := lookupBinding(bindings, param); ok && !isTypeParameter(iface.TypeParameters, bound) {
			args[j] = bound
		}
	}
	return args, true
}

// InstanceMatchesParameterizedInterface reports whether an instance or enum variant implements module's name with args, each mapped through canonicalArg before comparison; an unbound argument matches any.
func InstanceMatchesParameterizedInterface(instance Value, module, name string, args []string, canonicalArg func(string) string) bool {
	bound, ok := InterfaceTypeArguments(instance, module, name)
	if !ok || len(args) > len(bound) {
		return false
	}
	for i, arg := range args {
		arg = strings.TrimSpace(arg)
		if bound[i] == "" || arg == "any" {
			continue
		}
		if canonicalArg != nil {
			arg = canonicalArg(arg)
		}
		if !typealias.EquivalentNames(bound[i], arg) {
			return false
		}
	}
	return true
}

func implementedInterface(value Value, module, name string) (*Interface, map[string]string, bool) {
	if variant, ok := value.(EnumVariant); ok {
		return enumImplementedInterface(variant.Enum, module, name)
	}
	instance, ok := value.(*Instance)
	if !ok || instance == nil {
		return nil, nil, false
	}
	for class := instance.Class; class != nil; class = class.Parent {
		var classBindings map[string]string
		for i, iface := range class.Implements {
			if iface == nil {
				continue
			}
			if classBindings == nil {
				classBindings = DeclaringClassBindings(instance, class)
			}
			var args []string
			if i < len(class.ImplementsArguments) {
				args = class.ImplementsArguments[i]
			}
			clause := bindParams(iface.TypeParameters, args, class.TypeParameters, classBindings)
			if found, bindings, ok := interfaceChainBindings(iface, clause, module, name, map[*Interface]bool{}); ok {
				return found, bindings, true
			}
		}
	}
	return nil, nil, false
}

func enumImplementedInterface(enum *EnumDef, module, name string) (*Interface, map[string]string, bool) {
	if enum == nil {
		return nil, nil, false
	}
	for _, iface := range enum.Interfaces() {
		if iface == nil {
			continue
		}
		clause := bindParams(iface.TypeParameters, enum.InterfaceArguments(iface), nil, nil)
		if found, bindings, ok := interfaceChainBindings(iface, clause, module, name, map[*Interface]bool{}); ok {
			return found, bindings, true
		}
	}
	return nil, nil, false
}

// bindParams binds targetParams to args, whose own type parameters ownerParams resolve through bindings.
func bindParams(targetParams, args, ownerParams []string, bindings map[string]string) map[string]string {
	out := map[string]string{}
	for j, param := range targetParams {
		if j >= len(args) {
			break
		}
		if bound, ok := substituteParams(strings.TrimSpace(args[j]), ownerParams, bindings); ok {
			out[param] = bound
		}
	}
	return out
}

// interfaceChainBindings finds (module, name) at or above iface, carrying iface's bindings through each extends clause.
func interfaceChainBindings(iface *Interface, bindings map[string]string, module, name string, seen map[*Interface]bool) (*Interface, map[string]string, bool) {
	if seen[iface] {
		return nil, nil, false
	}
	seen[iface] = true
	if interfaceIs(iface, module, name) {
		return iface, bindings, true
	}
	for i, parent := range iface.Parents {
		if parent == nil {
			continue
		}
		var args []string
		if i < len(iface.ParentArguments) {
			args = iface.ParentArguments[i]
		}
		next := bindParams(parent.TypeParameters, args, iface.TypeParameters, bindings)
		if found, out, ok := interfaceChainBindings(parent, next, module, name, seen); ok {
			return found, out, true
		}
	}
	return nil, nil, false
}

// AnyModule matches an interface by name alone, for a name whose module is unknown.
const AnyModule = "*"

// InstanceMatchesParameterizedClass reports whether instance's class chain holds module's class name with type arguments matching args invariantly, or implements that interface with them.
func InstanceMatchesParameterizedClass(instance *Instance, module, name string, args []string, canonicalArg func(string) string) bool {
	declaring := DeclaringAncestor(instance.Class, module, name)
	if declaring == nil {
		return InstanceMatchesParameterizedInterface(instance, module, name, args, canonicalArg)
	}
	if len(declaring.TypeParameters) == 0 || len(args) > len(declaring.TypeParameters) {
		return false
	}
	bindings := DeclaringClassBindings(instance, declaring)
	for i, arg := range args {
		arg = strings.TrimSpace(arg)
		if canonicalArg != nil {
			arg = canonicalArg(arg)
		}
		bound, ok := bindings[declaring.TypeParameters[i]]
		if !ok || !typealias.EquivalentNames(bound, arg) {
			return false
		}
	}
	return true
}

// DeclaringAncestor finds the class module declares as name in class's own chain.
func DeclaringAncestor(class *Class, module, name string) *Class {
	for c := class; c != nil; c = c.Parent {
		if strings.EqualFold(c.Name, name) && (module == AnyModule || moduleIdentityEqual(c.IdentityModule(), module)) {
			return c
		}
	}
	return nil
}

func interfaceIs(iface *Interface, module, name string) bool {
	bare := iface.Name
	if dot := strings.LastIndex(bare, "."); dot >= 0 {
		bare = bare[dot+1:]
	}
	return strings.EqualFold(bare, name) && (module == AnyModule || strings.EqualFold(iface.Module, module))
}
