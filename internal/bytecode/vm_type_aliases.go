package bytecode

import (
	"path/filepath"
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

// shadowsModule reports whether this chunk's imports give module's own name to another module.
func (c *Chunk) shadowsModule(module string) bool {
	canonical, ok := c.ModuleAliases[module]
	return ok && canonical != module
}

// misreadsCanonical reports whether a full type name in typ means another type when read in this chunk.
func (c *Chunk) misreadsCanonical(typ string) bool {
	if len(c.ModuleAliases) == 0 || strings.IndexByte(typ, '.') < 0 {
		return false
	}
	for _, match := range qualifiedTypeName.FindAllString(typ, -1) {
		if c.shadowsModule(strings.TrimSuffix(match, ".")) {
			return true
		}
	}
	return false
}

// typeAliasTarget resolves one alias reference as written in the current module.
func (vm *VM) typeAliasTarget(name string) (string, bool) {
	lookup, ok := vm.moduleLoader.(moduleTypeAliasLookup)
	if !ok {
		return "", false
	}
	chunk := vm.importScopeChunk()
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		prefix := name[:dot]
		if canonical, imported := chunk.ModuleAliases[prefix]; imported {
			prefix = canonical
		}
		if target, ok := lookup.ModuleTypeAlias(prefix, name[dot+1:]); ok {
			return target, true
		}
		return prefix + name[dot:], prefix != name[:dot] && native.IsNativeType(prefix, name[dot+1:]) && !chunk.shadowsModule(prefix)
	}
	if target, imported := chunk.FromImports[name]; imported {
		if dot := strings.LastIndexByte(target, '.'); dot > 0 {
			if native.IsNativeType(target[:dot], target[dot+1:]) {
				return target, !chunk.shadowsModule(target[:dot])
			}
			return lookup.ModuleTypeAlias(target[:dot], target[dot+1:])
		}
	}
	return "", false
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

func (vm *VM) canonicalNominalName(name string) string {
	return vm.canonicalNominalNameAt(name, 0)
}

func (vm *VM) canonicalNominalNameAt(name string, depth int) string {
	if depth > 16 || vm.canonicalNames {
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
						return runtime.QualifiedTypeName(v.DeclaringModule(), v.Name)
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
