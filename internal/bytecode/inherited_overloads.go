package bytecode

import (
	"strings"

	"geblang/internal/runtime"
)

// overloadTable holds, per class, the method sets where a subclass inherits same-chunk ancestor overloads it does not override.
type overloadTable struct {
	methods map[string]map[string][]int64
	statics map[string]map[string][]int64
	depth   map[int64]int
}

func buildOverloadTable(classes []ClassInfo, functions []FunctionInfo) *overloadTable {
	names := make(map[string]int, len(classes))
	for _, ci := range classes {
		names[ci.Name]++
	}
	t := &overloadTable{}
	for i, ci := range classes {
		if names[ci.Name] > 1 {
			continue
		}
		for name := range ci.Methods {
			if set, ok := mergedOverloads(classes, functions, int64(i), name, false); ok && len(set) > len(ci.Methods[name]) {
				t.methods = addOverloadSet(t.methods, ci.Name, name, set)
				t.noteDepths(classes, set)
			}
		}
		for name := range ci.StaticMethods {
			if set, ok := mergedOverloads(classes, functions, int64(i), name, true); ok && len(set) > len(ci.StaticMethods[name]) {
				t.statics = addOverloadSet(t.statics, ci.Name, name, set)
				t.noteDepths(classes, set)
			}
		}
	}
	if t.methods == nil && t.statics == nil {
		return nil
	}
	return t
}

func addOverloadSet(sets map[string]map[string][]int64, class, name string, set []int64) map[string]map[string][]int64 {
	if sets == nil {
		sets = map[string]map[string][]int64{}
	}
	if sets[class] == nil {
		sets[class] = map[string][]int64{}
	}
	sets[class][name] = set
	return sets
}

func (t *overloadTable) noteDepths(classes []ClassInfo, set []int64) {
	if t.depth == nil {
		t.depth = map[int64]int{}
	}
	for _, index := range set {
		if _, ok := t.depth[index]; ok {
			continue
		}
		if owner := declaringClass(classes, index); owner >= 0 {
			t.depth[index] = classDepth(classes, owner)
		}
	}
}

// mergedOverloads is the class's own overloads of name followed by every same-chunk ancestor overload whose signature it does not redeclare.
func mergedOverloads(classes []ClassInfo, functions []FunctionInfo, classIndex int64, name string, static bool) ([]int64, bool) {
	if classIndex < 0 || int(classIndex) >= len(classes) {
		return nil, false
	}
	ci := classes[classIndex]
	table := ci.Methods
	if static {
		table = ci.StaticMethods
	}
	own := table[name]
	inherited, found := mergedOverloads(classes, functions, ci.ParentIndex, name, static)
	if len(own) == 0 {
		return inherited, found
	}
	if len(inherited) == 0 {
		return own, true
	}
	declared := make(map[string]bool, len(own))
	for _, index := range own {
		declared[overloadSignatureKey(functions, index)] = true
	}
	merged := append([]int64(nil), own...)
	for _, index := range inherited {
		if !declared[overloadSignatureKey(functions, index)] {
			merged = append(merged, index)
		}
	}
	return merged, true
}

func overloadSignatureKey(functions []FunctionInfo, index int64) string {
	if index < 0 || int(index) >= len(functions) {
		return ""
	}
	fn := functions[index]
	types := fn.ParamTypes
	if len(fn.ParamNames) > 0 && fn.ParamNames[0] == "this" && len(types) > 0 {
		types = types[1:]
	}
	parts := make([]string, len(types))
	for i, typ := range types {
		if typ == "" {
			typ = "any"
		}
		parts[i] = typ
	}
	return strings.Join(parts, ",")
}

func declaringClass(classes []ClassInfo, index int64) int64 {
	for ci, info := range classes {
		for _, set := range info.Methods {
			for _, candidate := range set {
				if candidate == index {
					return int64(ci)
				}
			}
		}
		for _, set := range info.StaticMethods {
			for _, candidate := range set {
				if candidate == index {
					return int64(ci)
				}
			}
		}
	}
	return -1
}

func classDepth(classes []ClassInfo, classIndex int64) int {
	depth := 0
	for ci := classes[classIndex].ParentIndex; ci >= 0 && int(ci) < len(classes) && depth <= len(classes); ci = classes[ci].ParentIndex {
		depth++
	}
	return depth
}

// preferDerived narrows tied overload candidates to those declared on the most-derived class; candidates of unknown origin leave the tie as is.
func preferDerived(matches []int64, depth func(int64) (int, bool)) []int64 {
	if len(matches) < 2 {
		return matches
	}
	best := -1
	for _, index := range matches {
		d, ok := depth(index)
		if !ok {
			return matches
		}
		if d > best {
			best = d
		}
	}
	kept := make([]int64, 0, len(matches))
	for _, index := range matches {
		if d, _ := depth(index); d == best {
			kept = append(kept, index)
		}
	}
	return kept
}

func (vm *VM) overloadDepth(index int64) (int, bool) {
	if vm.curMod.overloads == nil {
		return 0, false
	}
	d, ok := vm.curMod.overloads.depth[index]
	return d, ok
}

func (vm *VM) preferDerivedOverloads(matches []int64) []int64 {
	if vm.curMod.overloads == nil {
		return matches
	}
	return preferDerived(matches, vm.overloadDepth)
}

func (vm *VM) inheritedOverloadSet(classInfo *ClassInfo, lowered string, static bool) ([]int64, bool) {
	t := vm.curMod.overloads
	if t == nil {
		return nil, false
	}
	sets := t.methods
	if static {
		sets = t.statics
	}
	set, ok := sets[classInfo.Name][lowered]
	return set, ok
}

func (c *Compiler) overloadDepth(index int64) (int, bool) {
	owner := declaringClass(c.chunk.Classes, index)
	if owner < 0 {
		return 0, false
	}
	return classDepth(c.chunk.Classes, owner), true
}

func (c *Compiler) mergedClassOverloads(classInfo ClassInfo, lowered string, own []int64, static bool) []int64 {
	for i := range c.chunk.Classes {
		if c.chunk.Classes[i].Name == classInfo.Name {
			if set, ok := mergedOverloads(c.chunk.Classes, c.chunk.Functions, int64(i), lowered, static); ok {
				return set
			}
			break
		}
	}
	return own
}

// OverloadApplies reports whether className's visible overloads of name, across module boundaries, accept args as given or, with widen, after int widening.
func (vm *VM) OverloadApplies(className, name string, static bool, args []runtime.Value, widen bool) bool {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return false
	}
	lookup := vm.lookupMethodShared
	offset := 1
	if static {
		lookup, offset = vm.lookupStaticMethod, 0
	}
	if indices, found := lookup(classInfo, name); found && vm.localOverloadApplies(indices, args, offset, widen, nil) {
		return true
	}
	module, parent, boundary := vm.crossModuleBoundary(classInfo)
	return boundary && vm.moduleLoader != nil && vm.moduleLoader.MethodOverloadApplies(module, parent, name, static, args, widen)
}

type namedApplier interface {
	NamedOverloadApplies(module, className, methodName string, static bool, args []runtime.Value, names []string, fromSpread []bool, widen bool) bool
}

// NamedOverloadApplies is OverloadApplies for a call with named arguments.
func (vm *VM) NamedOverloadApplies(className, name string, static bool, args []runtime.Value, names []string, fromSpread []bool, widen bool) bool {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return false
	}
	lookup := vm.lookupMethodShared
	if static {
		lookup = vm.lookupStaticMethod
	}
	if indices, found := lookup(classInfo, name); found && vm.localNamedApplies(indices, static, args, names, fromSpread, widen, nil) {
		return true
	}
	return vm.foreignNamedApplies(classInfo, name, static, args, names, fromSpread, widen)
}

func (vm *VM) localNamedApplies(indices []int64, static bool, args []runtime.Value, names []string, fromSpread []bool, widen bool, typeArgs []string) bool {
	offset := 1
	if static {
		offset = 0
	}
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		fn := &vm.curMod.Chunk.Functions[index]
		bound, boundNames := args, names
		if fromSpread != nil {
			bound, boundNames = dropUnknownSpreadNames(args, names, fromSpread, fn.ParamNames[min(offset, len(fn.ParamNames)):])
		}
		if ordered, err := vm.orderRuntimeArguments(Instruction{}, fn, bound, boundNames, offset); err == nil && vm.runtimeArgumentsFit(fn, ordered, offset, vm.writtenBindings(fn, typeArgs), widen) {
			return true
		}
	}
	return false
}

func (vm *VM) foreignNamedApplies(classInfo *ClassInfo, name string, static bool, args []runtime.Value, names []string, fromSpread []bool, widen bool) bool {
	module, parent, boundary := vm.crossModuleBoundary(classInfo)
	if !boundary || vm.moduleLoader == nil {
		return false
	}
	applier, ok := vm.moduleLoader.(namedApplier)
	return ok && applier.NamedOverloadApplies(module, parent, name, static, args, names, fromSpread, widen)
}

// foreignTakesNamed is foreignOverloadOwner for a call with named arguments: an overload taking them unwidened comes first, then a local one.
func (vm *VM) foreignTakesNamed(classInfo *ClassInfo, indices []int64, name string, static bool, args []runtime.Value, names []string, fromSpread, literals []bool) bool {
	if vm.moduleLoader == nil || !vm.hasForeignAncestor(classInfo) {
		return false
	}
	if tiedLiterals(literals, len(args)) {
		return vm.literalsBelongAbove(classInfo, indices, overloadCall{name: name, static: static, args: args, names: names, literals: literals})
	}
	if vm.localNamedApplies(indices, static, args, names, fromSpread, false, nil) {
		return false
	}
	module, parent, _ := vm.crossModuleBoundary(classInfo)
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil || vm.overridesAllForeign(indices, module, parent, name, static) {
		return false
	}
	return vm.foreignNamedApplies(classInfo, name, static, args, names, fromSpread, false) ||
		!vm.localNamedApplies(indices, static, args, names, fromSpread, true, nil) && vm.foreignNamedApplies(classInfo, name, static, args, names, fromSpread, true)
}

func (vm *VM) localOverloadApplies(indices []int64, args []runtime.Value, paramOffset int, widen bool, typeArgs []string) bool {
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		fn := &vm.curMod.Chunk.Functions[index]
		min, max, variadic := bytecodeFunctionArityRange(fn, paramOffset)
		if len(args) >= min && (variadic || len(args) <= max) && vm.runtimeArgumentsFit(fn, args, paramOffset, vm.writtenBindings(fn, typeArgs), widen) {
			return true
		}
	}
	return false
}

func (vm *VM) localLiteralOverloadCost(indices []int64, args []runtime.Value, paramOffset int, literals []bool, typeArgs []string) int {
	best := -1
	for _, index := range indices {
		if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
			continue
		}
		fn := &vm.curMod.Chunk.Functions[index]
		min, max, variadic := bytecodeFunctionArityRange(fn, paramOffset)
		if len(args) < min || (!variadic && len(args) > max) {
			continue
		}
		converted := append([]runtime.Value(nil), args...)
		if count := vm.typeLiteralArgs(fn, converted, paramOffset, literals, nil); count > 0 && (best < 0 || count < best) && vm.runtimeArgumentsMatchWith(fn, converted, paramOffset, vm.writtenBindings(fn, typeArgs)) {
			best = count
		}
	}
	return best
}

// LiteralOverloadCost is the fewest int-literal conversions with which className's visible overloads of name, across module boundaries, accept args; -1 when none does.
func (vm *VM) LiteralOverloadCost(className, name string, static bool, args []runtime.Value, literals []bool) int {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return -1
	}
	lookup := vm.lookupMethodShared
	offset := 1
	if static {
		lookup, offset = vm.lookupStaticMethod, 0
	}
	best := -1
	if indices, found := lookup(classInfo, name); found {
		best = vm.localLiteralOverloadCost(indices, args, offset, literals, nil)
	}
	if module, parent, boundary := vm.crossModuleBoundary(classInfo); boundary {
		if foreign := vm.foreignLiteralOverloadCost(module, parent, name, static, args, literals); foreign >= 0 && (best < 0 || foreign < best) {
			best = foreign
		}
	}
	return best
}

type literalOverloadCoster interface {
	MethodLiteralOverloadCost(module, className, methodName string, static bool, args []runtime.Value, literals []bool) int
}

func (vm *VM) foreignLiteralOverloadCost(module, parent, name string, static bool, args []runtime.Value, literals []bool) int {
	coster, ok := vm.moduleLoader.(literalOverloadCoster)
	if !ok {
		return -1
	}
	return coster.MethodLiteralOverloadCost(module, parent, name, static, args, literals)
}

type foreignOutcome int

const (
	foreignNone foreignOutcome = iota
	foreignRun
	foreignNoMatch
)

// foreignOverloadOwner decides whether a call no local overload accepts as given belongs to a cross-module ancestor, mirroring the evaluator's exact-match-first selection over the whole inherited set.
func (vm *VM) foreignOverloadOwner(classInfo *ClassInfo, indices []int64, name string, static bool, args []runtime.Value, literals []bool, site returnSite) (string, string, foreignOutcome) {
	if vm.moduleLoader == nil || !vm.hasForeignAncestor(classInfo) {
		return "", "", foreignNone
	}
	offset := 1
	if static {
		offset = 0
	}
	module, parent, _ := vm.crossModuleBoundary(classInfo)
	if tiedLiterals(literals, len(args)) {
		if vm.literalsBelongAbove(classInfo, indices, overloadCall{name: name, static: static, args: args, literals: literals}) {
			return module, parent, foreignRun
		}
		return "", "", foreignNone
	}
	if vm.localOverloadApplies(indices, args, offset, false, nil) {
		return "", "", foreignNone
	}
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return "", "", foreignNone
	}
	if vm.moduleLoader.MethodOverloadApplies(module, parent, name, static, args, false) {
		return module, parent, foreignRun
	}
	// An own overload that takes the ints by widening comes first; literals are only converted to settle a tie.
	tied, widened := vm.overloadsTie(indices, overloadCall{name: name, static: static, args: args, site: site}, true)
	if widened && (literals == nil || !tied) {
		return "", "", foreignNone
	}
	if literals == nil && vm.moduleLoader.MethodOverloadApplies(module, parent, name, static, args, true) {
		return module, parent, foreignRun
	}
	if literals != nil {
		// Fewest conversions wins across the inherited set; a tie goes to the more derived local overload.
		if local := vm.localLiteralOverloadCost(indices, args, offset, literals, nil); local >= 0 {
			if foreign := vm.foreignLiteralOverloadCost(module, parent, name, static, args, literals); foreign < 0 || local <= foreign {
				return "", "", foreignNone
			}
		}
		return module, parent, foreignRun
	}
	if static {
		if lister, ok := vm.moduleLoader.(overloadSignatureLister); ok && len(lister.MethodOverloadSignatures(module, parent, name, true)) > 0 && !vm.overridesAllForeign(indices, module, parent, name, true) {
			return module, parent, foreignNoMatch
		}
	} else if _, _, declared := vm.moduleLoader.MethodFirstOverload(module, parent, name); declared && !vm.overridesAllForeign(indices, module, parent, name, false) {
		return module, parent, foreignNoMatch
	}
	return "", "", foreignNone
}

type overloadSignatureLister interface {
	MethodOverloadSignatures(module, className, methodName string, static bool) []string
}

// overridesAllForeign reports whether every ancestor overload is redeclared locally, leaving the local set as the whole candidate list.
func (vm *VM) overridesAllForeign(indices []int64, module, parent, name string, static bool) bool {
	lister, ok := vm.moduleLoader.(overloadSignatureLister)
	if !ok {
		return false
	}
	local := map[string]bool{}
	for _, index := range indices {
		local[overloadSignatureKey(vm.curMod.Chunk.Functions, index)] = true
	}
	for _, key := range lister.MethodOverloadSignatures(module, parent, name, static) {
		if !local[key] {
			return false
		}
	}
	return true
}

func (vm *VM) OverloadSignatures(className, name string, static bool) []string {
	var keys []string
	vm.VisitOverloads(className, name, static, func(key string, _ *FunctionInfo) { keys = append(keys, key) })
	return keys
}

// VisitOverloads passes each distinct overload a class's method name dispatches over, ancestors included, to visit.
func (vm *VM) VisitOverloads(className, name string, static bool, visit func(key string, info *FunctionInfo)) {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return
	}
	lookup := vm.lookupMethodShared
	if static {
		lookup = vm.lookupStaticMethod
	}
	seen := map[string]bool{}
	if indices, found := lookup(classInfo, name); found {
		for _, index := range indices {
			key := overloadSignatureKey(vm.curMod.Chunk.Functions, index)
			seen[key] = true
			visit(key, &vm.curMod.Chunk.Functions[index])
		}
	}
	if fn, overloads, found := vm.lookupInterfaceFallbackOverloads(className, strings.ToLower(name)); found && len(seen) == 0 && !static && vm.moduleLoader != nil {
		for _, index := range overloads {
			if info, err := vm.moduleLoader.ModuleFunctionInfo(fn.Module, index); err == nil {
				visit(overloadSignatureKey([]FunctionInfo{info}, 0), &info)
			}
		}
		return
	}
	if module, parent, boundary := vm.crossModuleBoundary(classInfo); boundary {
		if visitor, ok := vm.moduleLoader.(overloadVisitor); ok {
			visitor.VisitMethodOverloads(module, parent, name, static, func(key string, info *FunctionInfo) {
				if !seen[key] {
					seen[key] = true
					visit(key, info)
				}
			})
		}
	}
}

// overloadVisitor is the optional loader side of VisitOverloads.
type overloadVisitor interface {
	VisitMethodOverloads(module, className, methodName string, static bool, visit func(key string, info *FunctionInfo))
}

// methodOverloadForms describes every form of an overloaded method, without its receiver.
func (vm *VM) methodOverloadForms(module, className, name string, static bool) []runtime.Function {
	var forms []runtime.Function
	visit := func(_ string, info *FunctionInfo) {
		params := overloadParams(info)
		if len(info.ParamNames) > 0 && info.ParamNames[0] == "this" {
			params = params[1:]
		}
		forms = append(forms, runtime.Function{Name: name, Parameters: params, TypeParameters: info.TypeParameters, Async: info.Async})
	}
	if vm.ownsModule(module) {
		vm.VisitOverloads(className, name, static, visit)
	} else if visitor, ok := vm.moduleLoader.(overloadVisitor); ok {
		visitor.VisitMethodOverloads(module, className, name, static, visit)
	}
	return forms
}

func (vm *VM) hasForeignAncestor(ci *ClassInfo) bool {
	classes := vm.curMod.Chunk.Classes
	for steps := 0; ci.ParentIndex >= 0 && int(ci.ParentIndex) < len(classes) && steps <= len(classes); steps++ {
		ci = &classes[ci.ParentIndex]
	}
	return strings.Contains(ci.ParentName, ".")
}

// callForeignOverload runs an instance call on the cross-module ancestor when that is where its overload lives.
func (vm *VM) callForeignOverload(instruction Instruction, classInfo *ClassInfo, indices []int64, instance *runtime.Instance, name string, args []runtime.Value, literals []bool) (runtime.Value, error, bool) {
	module, parent, outcome := vm.foreignOverloadOwner(classInfo, indices, name, false, args, literals, vm.returnSiteOf(instruction))
	switch outcome {
	case foreignNone:
		return nil, nil, false
	case foreignNoMatch:
		return nil, vm.runtimeError(instruction, "no matching overload for %s", vm.overloadNameText(receiverOverload(instance, name), nil)), true
	}
	vm.literalHandoff = literals
	result, err := vm.moduleLoader.CallParentInModule(module, parent, name, instance, args, vm)
	vm.literalHandoff = nil
	return result, err, true
}

// callForeignNamedOverload is callForeignOverload for a named-argument call whose local overloads all failed to bind.
func (vm *VM) callForeignNamedOverload(classInfo *ClassInfo, instance *runtime.Instance, name string, args []runtime.Value, names []string, fromSpread []bool) (runtime.Value, error, bool) {
	if vm.moduleLoader == nil || !vm.hasForeignAncestor(classInfo) {
		return nil, nil, false
	}
	module, parent, _ := vm.crossModuleBoundary(classInfo)
	if _, err := vm.moduleLoader.LoadModule(module, module); err != nil {
		return nil, nil, false
	}
	if indices, found := vm.lookupMethod(classInfo, name); found && (vm.overridesAllForeign(indices, module, parent, name, false) || vm.localNamedApplies(indices, false, args, names, fromSpread, true, nil)) {
		return nil, nil, false
	}
	result, err := vm.moduleLoader.CallParentInModuleNamed(module, parent, name, instance, args, names, fromSpread, vm)
	return result, err, true
}

// callForeignTakingNamed runs the ancestor overload foreignTakesNamed found; handled is false when the call stays local.
func (vm *VM) callForeignTakingNamed(classInfo *ClassInfo, indices []int64, instance *runtime.Instance, name string, args []runtime.Value, names []string, fromSpread, literals []bool) (runtime.Value, error, bool) {
	if !vm.foreignTakesNamed(classInfo, indices, name, false, args, names, fromSpread, literals) {
		return nil, nil, false
	}
	module, parent, _ := vm.crossModuleBoundary(classInfo)
	defer vm.handOffLiterals(literals)()
	vm.pendingLiteralArgs = nil
	result, err := vm.moduleLoader.CallParentInModuleNamed(module, parent, name, instance, args, names, fromSpread, vm)
	return result, err, true
}

// writtenBindings binds fn's type parameters to a call's written type arguments; nil when the call has none.
func (vm *VM) writtenBindings(fn *FunctionInfo, typeArgs []string) map[string]string {
	if len(typeArgs) == 0 {
		return nil
	}
	return vm.bindCallTypeArgs(runtime.BytecodeFunction{TypeParameters: fn.TypeParameters}, typeArgs).TypeBindings
}
