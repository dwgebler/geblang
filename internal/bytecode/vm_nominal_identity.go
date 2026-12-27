package bytecode

import (
	"strings"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

type nominalID struct {
	module, name string
	ok           bool
}

func (vm *VM) nominalIdentity(written string) (string, string, bool) {
	if vm.canonicalNames {
		id := canonicalNominalID(written)
		return id.module, id.name, id.ok
	}
	if id, cached := vm.nominalIDs[written]; cached {
		return id.module, id.name, id.ok
	}
	id := vm.resolveNominalIdentity(written)
	if vm.nominalIDs == nil {
		vm.nominalIDs = map[string]nominalID{}
	}
	vm.nominalIDs[written] = id
	return id.module, id.name, id.ok
}

func (vm *VM) resolveNominalIdentity(name string) nominalID {
	if name == "" || runtime.IsBuiltinTypeName(name) || strings.ContainsAny(name, "<>|&?") {
		return nominalID{}
	}
	if module, bare := runtime.SplitCanonicalTypeName(name); module == "" && bare != name {
		return nominalID{name: bare, ok: true}
	}
	if expanded := vm.expandTypeAliases(name); expanded != name {
		if strings.ContainsAny(expanded, "<>|&?") {
			return nominalID{}
		}
		if !strings.Contains(expanded, ".") && vm.declaresNominalType(expanded) {
			return nominalID{module: vm.moduleName, name: expanded, ok: true}
		}
		module, bare := runtime.SplitCanonicalTypeName(expanded)
		return vm.exportedNominal(module, bare)
	}
	chunk := vm.importScopeChunk()
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix := name[:dot]
		if canonical, ok := chunk.ModuleAliases[prefix]; ok {
			prefix = canonical
		}
		return vm.exportedNominal(prefix, name[dot+1:])
	}
	if target, ok := chunk.FromImports[name]; ok {
		module, bare := runtime.SplitCanonicalTypeName(target)
		return vm.exportedNominal(module, bare)
	}
	if vm.declaresNominalType(name) {
		return nominalID{module: vm.moduleName, name: name, ok: true}
	}
	if runtime.IsBuiltinErrorClass(name) {
		return nominalID{module: runtime.BuiltinModule, name: name, ok: true}
	}
	return nominalID{}
}

// canonicalNominalID reads a binding's spelling as absolute: a bare name is the entry module's.
func canonicalNominalID(name string) nominalID {
	if name == "" || runtime.IsBuiltinTypeName(name) || runtime.IsLanguageTypeName(name) || strings.ContainsAny(name, "<>|&?") {
		return nominalID{}
	}
	module, bare := runtime.SplitCanonicalTypeName(name)
	return nominalID{module: module, name: bare, ok: true}
}

// matchCanonical runs match with every type name read as a canonical binding spelling rather than in this module's scope.
func (vm *VM) matchCanonical(match func() bool) bool {
	if vm.canonicalNames {
		return match()
	}
	vm.canonicalNames = true
	defer func() { vm.canonicalNames = false }()
	return match()
}

// A non-type export, such as a factory function used as a type, has no identity.
func (vm *VM) exportedNominal(module, member string) nominalID {
	if module == runtime.BuiltinModule {
		return nominalID{module: module, name: member, ok: true}
	}
	if module == "" || vm.moduleLoader == nil {
		return nominalID{}
	}
	loaded, err := vm.moduleLoader.LoadModule(module, module)
	if err != nil || loaded == nil {
		return nominalID{}
	}
	value, ok := loaded.Exports[member]
	if !ok {
		return nominalID{module: module, name: member, ok: native.IsNativeType(module, member)}
	}
	switch v := value.(type) {
	case runtime.BytecodeClass:
		return nominalID{module: v.Module, name: v.Name, ok: true}
	case *runtime.Class:
		return nominalID{module: v.IdentityModule(), name: v.Name, ok: true}
	case *runtime.Interface:
		return nominalID{module: v.Module, name: v.Name, ok: true}
	case *runtime.EnumDef:
		return nominalID{module: v.Module, name: v.Name, ok: true}
	}
	return nominalID{}
}

func chunkDeclares(chunk *Chunk, name string) bool {
	for i := range chunk.Classes {
		if chunk.Classes[i].Name == name {
			return true
		}
	}
	for i := range chunk.Interfaces {
		if chunk.Interfaces[i].Name == name {
			return true
		}
	}
	for _, constant := range chunk.Constants {
		if enum, ok := constant.(*runtime.EnumDef); ok && enum.Name == name {
			return true
		}
	}
	return false
}

func (vm *VM) declaresNominalType(name string) bool {
	return chunkDeclares(&vm.curMod.Chunk, name)
}

func (vm *VM) identityElementTags(spec vmTypeSpec, n int) []string {
	key := spec.raw
	if vm.canonicalNames {
		key = "\x00" + key
	}
	if cached, ok := vm.identityTags[key]; ok && len(cached) == n {
		return cached
	}
	tags := spec.elementTags(n)
	var out []string
	for i := 0; i < n && i < len(spec.args); i++ {
		arg := spec.args[i]
		if arg.kind != vmTypeOther || len(arg.args) > 0 {
			continue
		}
		module, bare, ok := vm.nominalIdentity(arg.base)
		if !ok {
			continue
		}
		if out == nil {
			out = append([]string(nil), tags...)
		}
		written := strings.TrimPrefix(tags[i], "?")
		out[i] = runtime.IdentityTag(written, runtime.QualifiedTypeName(module, bare))
		if strings.HasPrefix(tags[i], "?") {
			out[i] = "?" + out[i]
		}
	}
	if out == nil {
		out = tags
	}
	if vm.identityTags == nil {
		vm.identityTags = map[string][]string{}
	}
	vm.identityTags[key] = out
	return out
}

func (vm *VM) bindEnum(enum *runtime.EnumDef) {
	if enum.InterfacesBound() {
		return
	}
	if enum.Module == "" {
		enum.Module = vm.moduleName
	}
	ifaces := make([]*runtime.Interface, 0, len(enum.Implements))
	for _, name := range enum.Implements {
		if iface := vm.buildRuntimeInterface(name, map[string]bool{}); iface != nil {
			ifaces = append(ifaces, iface)
		}
	}
	enum.BindInterfaces(ifaces)
}

func (vm *VM) disambiguateParamTypes(written, declared, gotName, suffix string, arg runtime.Value, bound map[string]bool) (string, string) {
	if suffix != "" {
		return declared, gotName
	}
	module, ok := vm.boundOrScopeIdentity(written, bound)
	if !ok {
		return declared, gotName
	}
	if d, g, same := runtime.QualifySameNamedTypes(declared, module, arg); same {
		return d, g
	}
	return declared, gotName
}

// qualifyMismatch module-qualifies a type name that declared, as written in module, and the rejected value declare apart.
func (vm *VM) qualifyMismatch(declared, module string, value runtime.Value, got ...string) (string, []string) {
	return runtime.QualifyAmbiguousTypeNames(declared, func(written string) (string, bool) {
		if module != vm.moduleName && vm.moduleLoader != nil {
			return vm.foreignNominalIdentity(module, written)
		}
		resolved, _, ok := vm.nominalIdentity(written)
		return resolved, ok
	}, value, got)
}

// qualifyBoundMismatch is qualifyMismatch for a declared type with bindings substituted in; bound names its canonical binding spellings.
func (vm *VM) qualifyBoundMismatch(declared string, bound map[string]bool, value runtime.Value, got ...string) (string, []string) {
	return runtime.QualifyAmbiguousTypeNames(declared, func(written string) (string, bool) {
		return vm.boundOrScopeIdentity(written, bound)
	}, value, got)
}

func (vm *VM) boundOrScopeIdentity(written string, bound map[string]bool) (string, bool) {
	if bound[written] {
		id := canonicalNominalID(written)
		return id.module, id.ok
	}
	if vm.frameTypeParams()[strings.ToLower(written)] {
		return "", false
	}
	module, _, ok := vm.nominalIdentity(written)
	return module, ok
}

// foreignNominalIdentity resolves a type name as module's own source writes it.
func (vm *VM) foreignNominalIdentity(module, name string) (string, bool) {
	chunk, ok := vm.moduleLoader.ModuleChunk(module)
	if !ok {
		return "", false
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix := name[:dot]
		if canonical, ok := chunk.ModuleAliases[prefix]; ok {
			prefix = canonical
		}
		id := vm.exportedNominal(prefix, name[dot+1:])
		return id.module, id.ok
	}
	if target, ok := chunk.FromImports[name]; ok {
		id := vm.exportedNominal(runtime.SplitCanonicalTypeName(target))
		return id.module, id.ok
	}
	for i := range chunk.Classes {
		if strings.EqualFold(chunk.Classes[i].Name, name) {
			return module, true
		}
	}
	if vm.moduleDeclaresEnum(module, name) {
		return module, true
	}
	if runtime.IsBuiltinErrorClass(name) {
		return runtime.BuiltinModule, true
	}
	id := vm.exportedNominal(module, name)
	return id.module, id.ok
}
