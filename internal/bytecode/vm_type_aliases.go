package bytecode

import (
	"path/filepath"
	"slices"
	"strings"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/parser"
	"geblang/internal/runtime"
	"geblang/internal/typealias"
)

type moduleTypeAliasLookup interface {
	ModuleTypeAlias(module, name string) (string, bool)
}

type typeAliasKey struct {
	mod  *ModuleContext
	name string
}

type typeAliasEntry struct {
	expanded string
	spec     *vmTypeSpec
}

func (vm *VM) importScopeChunk() *Chunk {
	if vm.curMod != nil {
		return &vm.curMod.Chunk
	}
	return &vm.chunk
}

// typeAliasTarget resolves one alias reference as written in the current module.
func (vm *VM) typeAliasTarget(name string) (string, bool) {
	chunk := vm.importScopeChunk()
	return vm.typeAliasTargetIn(importScope{moduleAliases: chunk.ModuleAliases, fromImports: chunk.FromImports}, name)
}

func (vm *VM) typeAliasTargetIn(scope importScope, name string) (string, bool) {
	lookup, ok := vm.moduleLoader.(moduleTypeAliasLookup)
	if !ok {
		return "", false
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix := name[:dot]
		if canonical, imported := scope.moduleAliases[prefix]; imported {
			prefix = canonical
		}
		if target, ok := lookup.ModuleTypeAlias(prefix, name[dot+1:]); ok {
			return target, true
		}
		return prefix + name[dot:], prefix != name[:dot] && native.IsNativeType(prefix, name[dot+1:])
	}
	if target, imported := scope.fromImports[name]; imported {
		if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			if native.IsNativeType(target[:dot], target[dot+1:]) {
				return target, true
			}
			return lookup.ModuleTypeAlias(target[:dot], target[dot+1:])
		}
	}
	return "", false
}

// resolvedFieldType is the type of a field declared by class, with aliases replaced by their targets; written is the answer for a field its chunk does not list.
func (vm *VM) resolvedFieldType(class runtime.BytecodeClass, name, written string) string {
	info := vm.declaredClassInfo(class)
	if info == nil {
		return written
	}
	for i, field := range info.FieldNames {
		if field == name && i < len(info.FieldCheckTypes) && info.FieldCheckTypes[i] != "" {
			return vm.expandAliasesIn(class.Module, info.FieldCheckTypes[i])
		}
	}
	extras, _, _ := vm.interfaceFields(class.Module, info)
	for _, extra := range extras {
		if extra.name == name {
			return extra.check
		}
	}
	return written
}

func (vm *VM) expandAliasesIn(module, typ string) string {
	scope := vm.importScopeFor(module)
	return typealias.ExpandString(typ, func(alias string) (string, bool) { return vm.typeAliasTargetIn(scope, alias) })
}

// interfaceFieldType is the type of an interface's field with every name qualified, so a class in another module can use it, then the unqualified form.
func (vm *VM) interfaceFieldType(module string, info InterfaceInfo, index int, written string) (string, string) {
	if index >= len(info.FieldCheckTypes) || info.FieldCheckTypes[index] == "" {
		return written, ""
	}
	shown := vm.expandAliasesIn(module, info.FieldCheckTypes[index])
	return vm.qualifyTypeIn(module, shown, info.TypeParameters), shown
}

// qualifyTypeIn spells every name of a type written in module, except typeParams, so that it means the same in any module.
func (vm *VM) qualifyTypeIn(module, typ string, typeParams []string) string {
	return native.QualifyTypeNames(typ, func(name string) string {
		if slices.Contains(typeParams, name) {
			return name
		}
		if target, ok := vm.importScopeFor(module).fromImports[name]; ok {
			return target
		}
		if qualified := vm.bindingTypeName(name, runtime.BytecodeClass{Module: module}); qualified != name || strings.Contains(name, ".") {
			return qualified
		}
		if _, ok := vm.interfaceIn(module, name); ok {
			return runtime.QualifiedTypeName(module, name)
		}
		return name
	})
}

func (vm *VM) interfaceIn(module, name string) (InterfaceInfo, bool) {
	if module == vm.moduleName {
		return vm.localInterface(name)
	}
	return vm.remoteInterface(module, name)
}

// clauseArguments gives the i-th clause's type arguments, written in module, as values are checked and as messages name them.
func (vm *VM) clauseArguments(module string, clauses [][]string, i int, ownerParams []string) (check, shown []string) {
	if i >= len(clauses) {
		return nil, nil
	}
	for _, arg := range clauses[i] {
		arg = vm.expandAliasesIn(module, arg)
		shown = append(shown, arg)
		check = append(check, vm.qualifyTypeIn(module, arg, ownerParams))
	}
	return check, shown
}

func (vm *VM) mayNameTypeAlias(name string) bool {
	if vm.moduleLoader == nil {
		return false
	}
	return strings.IndexByte(name, '.') >= 0 || len(vm.importScopeChunk().FromImports) > 0
}

func (vm *VM) typeAliasEntry(name string) typeAliasEntry {
	key := typeAliasKey{mod: vm.curMod, name: name}
	if entry, ok := vm.typeAliasCache[key]; ok {
		return entry
	}
	entry := typeAliasEntry{expanded: name}
	if vm.mayNameTypeAlias(name) {
		if expanded := typealias.ExpandString(name, vm.typeAliasTarget); expanded != name {
			spec := parseVMTypeSpec(expanded)
			entry = typeAliasEntry{expanded: expanded, spec: &spec}
		}
	}
	if vm.typeAliasCache == nil {
		vm.typeAliasCache = map[typeAliasKey]typeAliasEntry{}
	}
	vm.typeAliasCache[key] = entry
	return entry
}

// expandTypeAliases rewrites exported alias references in a type string to their targets.
func (vm *VM) expandTypeAliases(typ string) string {
	if vm.canonicalNames || !vm.mayNameTypeAlias(typ) {
		return typ
	}
	return vm.typeAliasEntry(typ).expanded
}

func (vm *VM) aliasedTypeSpec(spec vmTypeSpec) (vmTypeSpec, bool) {
	if spec.kind != vmTypeOther || vm.canonicalNames || !vm.mayNameTypeAlias(spec.raw) {
		return spec, false
	}
	entry := vm.typeAliasEntry(spec.raw)
	if entry.spec == nil {
		return spec, false
	}
	return *entry.spec, true
}

// ResolveClassTypeAliases rewrites alias references in class metadata and function signatures to their targets.
func ResolveClassTypeAliases(chunk *Chunk, lookup typealias.Lookup) {
	if lookup == nil {
		return
	}
	for i := range chunk.Functions {
		function := &chunk.Functions[i]
		var params []string
		for j, typ := range function.ParamTypes {
			expanded := typealias.ExpandString(typ, lookup)
			if expanded != typ && params == nil {
				params = append([]string(nil), function.ParamTypes...)
			}
			if params != nil {
				params[j] = expanded
			}
		}
		if params != nil {
			function.ParamTypes = params
		}
		function.ReturnType = typealias.ExpandString(function.ReturnType, lookup)
		function.ReturnCheckType = typealias.ExpandString(function.ReturnCheckType, lookup)
	}
	for i := range chunk.Classes {
		class := &chunk.Classes[i]
		if class.ParentName != "" {
			name, args := splitNominalTypeArgs(typealias.ExpandString(class.ParentName, lookup))
			class.ParentName = name
			if len(class.ParentArguments) == 0 && len(args) > 0 {
				class.ParentArguments = args
			}
		}
		var implements []string
		for j, iface := range class.Implements {
			expanded, args := splitNominalTypeArgs(typealias.ExpandString(iface, lookup))
			if expanded != iface && implements == nil {
				implements = append([]string(nil), class.Implements...)
			}
			if implements != nil {
				implements[j] = expanded
			}
			if len(args) > 0 && j < len(class.ImplementsArguments) && len(class.ImplementsArguments[j]) == 0 {
				class.ImplementsArguments[j] = args
			}
		}
		if implements != nil {
			class.Implements = implements
		}
	}
	for i := range chunk.Interfaces {
		iface := &chunk.Interfaces[i]
		var parents []string
		for j, parent := range iface.Parents {
			expanded, args := splitNominalTypeArgs(typealias.ExpandString(parent, lookup))
			if expanded != parent && parents == nil {
				parents = append([]string(nil), iface.Parents...)
			}
			if parents != nil {
				parents[j] = expanded
			}
			if len(args) > 0 && j < len(iface.ParentArguments) && len(iface.ParentArguments[j]) == 0 {
				iface.ParentArguments[j] = args
			}
		}
		if parents != nil {
			iface.Parents = parents
		}
	}
	for i, constant := range chunk.Constants {
		target, ok := constant.(runtime.DecoratorTarget)
		if !ok || target.Class == nil {
			continue
		}
		metadata := *target.Class
		metadata.Parent, _ = splitNominalTypeArgs(typealias.ExpandString(metadata.Parent, lookup))
		metadata.Interfaces = make([]string, len(target.Class.Interfaces))
		for j, iface := range target.Class.Interfaces {
			metadata.Interfaces[j], _ = splitNominalTypeArgs(typealias.ExpandString(iface, lookup))
		}
		target.Class = &metadata
		chunk.Constants[i] = target
	}
}

// splitNominalTypeArgs separates an alias target such as `mod.Box<int>` into its class name and type arguments.
func splitNominalTypeArgs(typ string) (string, []string) {
	if !strings.Contains(typ, "<") {
		return typ, nil
	}
	ref, err := parser.ParseTypeRef(typ)
	if err != nil || ref.Operator != "" || ref.Nullable || ref.ListAlias {
		return typ, nil
	}
	args := make([]string, len(ref.Arguments))
	for i, arg := range ref.Arguments {
		args[i] = arg.String()
	}
	return ref.Name, args
}

func (vm *VM) expandInstanceofTarget(target string) string {
	module, name, exact := parseExactInstanceofTarget(target)
	if !exact {
		return vm.expandTypeAliases(target)
	}
	lookup, ok := vm.moduleLoader.(moduleTypeAliasLookup)
	if !ok {
		return target
	}
	if module == "" {
		module = vm.moduleName
	}
	aliasTarget, ok := lookup.ModuleTypeAlias(module, name)
	if !ok {
		return target
	}
	expanded := vm.expandTypeAliases(aliasTarget)
	if !strings.ContainsAny(expanded, "<|&?[") {
		if targetModule, targetName, qualified := splitQualifiedClassName(expanded); qualified {
			return encodeExactInstanceofTarget(targetModule, targetName)
		}
	}
	return expanded
}

func (c *Compiler) expandRecordedTypeAlias(typ string) string {
	if c.typeAliasLookup == nil || typ == "" {
		return typ
	}
	expanded := typealias.ExpandString(typ, c.typeAliasLookup)
	if expanded != typ {
		if c.chunk.TypeAliasDeps == nil {
			c.chunk.TypeAliasDeps = map[string]string{}
		}
		c.chunk.TypeAliasDeps[typ] = expanded
	}
	return expanded
}

// expandStaticAliases spells imported aliases as their targets, with T[] as list<T> like a written parameter type.
func (c *Compiler) expandStaticAliases(typ string) string {
	if c.typeAliasLookup == nil {
		return typ
	}
	if expanded := typealias.ExpandString(typ, c.typeAliasLookup); expanded != typ {
		return runtime.ExpandListAliasTypeName(expanded)
	}
	return typ
}

// HiddenAliasesFresh reports whether program, whose aliases are decided, hides the import aliases that chunk was compiled with.
func HiddenAliasesFresh(chunk Chunk, program *ast.Program) bool {
	if len(chunk.HiddenAliases) != len(program.HiddenAliases) {
		return false
	}
	for alias := range chunk.HiddenAliases {
		if !program.HiddenAliases[alias] {
			return false
		}
	}
	return true
}

// TypeAliasDepsFresh reports whether every alias expanded when chunk was compiled still expands the same way.
func TypeAliasDepsFresh(chunk Chunk, lookup typealias.Lookup) bool {
	for name, expanded := range chunk.TypeAliasDeps {
		if lookup == nil || typealias.ExpandString(name, lookup) != expanded {
			return false
		}
	}
	return true
}

// resolvedDeclarationType expands local and imported aliases so alias-typed declarations get element checks.
func (c *Compiler) resolvedDeclarationType(typ *ast.TypeRef) *ast.TypeRef {
	if typ == nil {
		return nil
	}
	resolved := c.resolveTypeRef(typ)
	if expanded := c.expandRecordedTypeAlias(resolved.String()); expanded != resolved.String() {
		if parsed, err := parser.ParseTypeRef(expanded); err == nil {
			return parsed
		}
	}
	return resolved
}

// canonicalTypeName resolves each nominal leaf in the current import scope.
func (vm *VM) canonicalTypeName(name string) string {
	if vm.canonicalNames {
		return name
	}
	key := typeAliasKey{mod: vm.curMod, name: name}
	if value, ok := vm.canonicalTypeCache[key]; ok {
		return value
	}
	result := name
	if ref, err := parser.ParseTypeRef(name); err == nil {
		result = typealias.ExpandOnce(ref, func(leaf string) (string, bool) {
			qualified := vm.canonicalNominalName(leaf)
			return qualified, qualified != leaf
		}).String()
	}
	if vm.canonicalTypeCache == nil {
		vm.canonicalTypeCache = map[typeAliasKey]string{}
	}
	vm.canonicalTypeCache[key] = result
	return result
}

// canonicalUnboundName is canonicalTypeName leaving out bound type parameters, which hide a type of the same name.
func (vm *VM) canonicalUnboundName(name string, bindings map[string]string) string {
	hidden := false
	for param := range bindings {
		hidden = hidden || vm.canonicalTypeName(param) != param
	}
	if !hidden {
		return vm.canonicalTypeName(name)
	}
	return vm.canonicalNameOutside(name, func(leaf string) bool { _, bound := bindings[leaf]; return bound })
}

// canonicalNameBeside is canonicalTypeName leaving out the type parameters in params, whose names are lower-case.
func (vm *VM) canonicalNameBeside(name string, params map[string]bool) string {
	if len(params) == 0 {
		return vm.canonicalTypeName(name)
	}
	return vm.canonicalNameOutside(name, func(leaf string) bool { return params[strings.ToLower(leaf)] })
}

func (vm *VM) canonicalNameOutside(name string, hides func(leaf string) bool) string {
	if vm.canonicalNames {
		return name
	}
	ref, err := parser.ParseTypeRef(name)
	if err != nil {
		return name
	}
	return typealias.ExpandOnce(ref, func(leaf string) (string, bool) {
		if hides(leaf) {
			return leaf, false
		}
		qualified := vm.canonicalNominalName(leaf)
		return qualified, qualified != leaf
	}).String()
}

// frameTypeParams are the lower-case names of the type parameters in scope where the running function was written.
func (vm *VM) frameTypeParams() map[string]bool {
	if len(vm.frames) == 0 || vm.frames[len(vm.frames)-1].meta == nil {
		return nil
	}
	return vm.frames[len(vm.frames)-1].meta.typeParams
}

func (vm *VM) canonicalNominalName(name string) string {
	return vm.canonicalNominalNameAt(name, 0)
}

func (vm *VM) canonicalNominalNameAt(name string, depth int) string {
	if depth > 16 || vm.canonicalNames || isBuiltinType(name) {
		return name
	}
	scope := vm.importScopeChunk()
	imported, fromImport := scope.FromImports[name]
	if fromImport {
		name = imported
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		module, member := name[:dot], name[dot+1:]
		if canonical, ok := scope.ModuleAliases[module]; ok && !fromImport {
			module = canonical
		}
		if module != vm.moduleName && vm.moduleLoader != nil {
			if loaded, err := vm.moduleLoader.LoadModule(module, module); err == nil {
				if target, ok := loaded.TypeAliases[member]; ok {
					return vm.canonicalAliasTarget(target, depth+1)
				}
				if value, ok := loaded.Exports[member]; ok {
					switch v := value.(type) {
					case runtime.BytecodeClass:
						return runtime.QualifiedTypeName(v.Module, v.Name)
					case *runtime.Class:
						return runtime.QualifiedTypeName(v.IdentityModule(), v.Name)
					case *runtime.Interface:
						return runtime.QualifiedTypeName(v.Module, v.Name)
					case *runtime.EnumDef:
						return runtime.QualifiedTypeName(v.Module, v.Name)
					case runtime.BytecodeFunction:
						if info, err := vm.moduleLoader.ModuleFunctionInfo(v.Module, v.Index); err == nil {
							result := vm.canonicalTypeQualifiers(info.ReturnType, v.Module)
							if result != "" && !runtime.IsBuiltinTypeName(result) && !strings.ContainsAny(result, "<>|&?[") {
								if !strings.Contains(result, ".") {
									result = runtime.QualifiedTypeName(v.Module, result)
								}
								if result != name && result != module+"."+member {
									return vm.canonicalNominalNameAt(result, depth+1)
								}
							}
						}
					}
				}
			}
		}
		return runtime.QualifiedTypeName(module, member)
	}
	classIndex := vm.classIndex
	if vm.curMod != nil {
		classIndex = vm.curMod.classIndex
	}
	if _, ok := classIndex[strings.ToLower(name)]; ok {
		return runtime.QualifiedTypeName(vm.moduleName, name)
	}
	for _, iface := range scope.Interfaces {
		if strings.EqualFold(iface.Name, name) {
			return runtime.QualifiedTypeName(vm.moduleName, name)
		}
	}
	for _, value := range scope.Constants {
		if enum, ok := value.(*runtime.EnumDef); ok && strings.EqualFold(enum.Name, name) {
			return runtime.QualifiedTypeName(vm.moduleName, name)
		}
	}
	return name
}

// canonicalAliasTarget follows an exported alias target through aliases it names in other modules.
func (vm *VM) canonicalAliasTarget(target string, depth int) string {
	ref, err := parser.ParseTypeRef(target)
	if err != nil {
		return target
	}
	return typealias.Expand(ref, func(leaf string) (string, bool) {
		if !strings.Contains(leaf, ".") {
			return leaf, false
		}
		qualified := vm.canonicalNominalNameAt(leaf, depth)
		return qualified, qualified != leaf
	}).String()
}

// BundleSourcePrefix marks an AliasSource path recorded relative to a bundle root by geblang build.
const BundleSourcePrefix = "bundle:"

// RebaseBundleSources points bundle-relative alias sources at root, the bundle's extraction directory.
func RebaseBundleSources(chunk *Chunk, root string) {
	for i, src := range chunk.AliasSources {
		if rel, ok := strings.CutPrefix(src.Path, BundleSourcePrefix); ok {
			chunk.AliasSources[i].Path = filepath.Join(root, filepath.FromSlash(rel))
		}
	}
}
