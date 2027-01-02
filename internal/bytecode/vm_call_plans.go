package bytecode

import (
	"slices"
	"strings"
	"unicode"
	"unsafe"

	"geblang/internal/native"
	"geblang/internal/runtime"
)

const (
	plannedArgLimit = 8
	plansPerCallee  = 8
	calleesPerSite  = 16
	// planAttemptLimit stops a site whose calls keep changing shape from paying for plans it never reuses.
	planAttemptLimit = 64
	recentPlanSites  = 64
)

type callForm uint8

const (
	positionalForm callForm = iota
	namedForm
	spreadForm
	staticForm
	staticSpreadForm
	parentForm
	parentNamedForm
)

type calleeKind uint8

const (
	methodCallee calleeKind = iota + 1
	staticCallee
	enumCallee
	parentCallee
	setCallee
	functionCallee
	constructorCallee
	// boundCallee is a value made from a method that has one form.
	boundCallee
)

// planReceiver identifies the callee of a call, so that a site can tell a callee it has seen.
type planReceiver struct {
	kind     calleeKind
	class    *runtime.Class
	identity unsafe.Pointer
	module   string
	index    int64
	name     string
	// label is the name that a static method's value shows in a trace.
	label    string
	instance *runtime.Instance
	// bridged marks a method value, whose result the caller takes over.
	bridged bool
}

// planSiteKey includes the line because a call made on behalf of native code has none, and may share an ip with a written one.
type planSiteKey struct {
	ip   int
	line int32
	form callForm
}

// planSite is what one call site has learnt about its callees; it belongs to one VM.
type planSite struct {
	key      planSiteKey
	callees  []*plannedCallee
	attempts int
	operands []int64
}

// plannedCallee is one callee of a site, with a plan per shape of arguments it was given.
type plannedCallee struct {
	receiver planReceiver
	names    []string
	// types are the written type arguments of the call.
	types []string
	home  string
	// class declares or inherits the overloads in home; empty for functions, enums and constructors.
	class string
	// foreign marks a class with an ancestor of another module, whose overloads take what these accept only by widening.
	foreign bool
	offset  int
	indices []int64
	// settled marks the arguments that every overload types alike; one that fits its type cannot affect the choice.
	settled uint16
	// lone marks the arguments for which at most one written type takes more than a scalar, so any other value can only choose that one.
	lone   uint16
	usable bool
	// refused counts the calls in a row that a plan could not run.
	refused int
	plans   []argPlan
}

// argPlan is the overload that arguments of one shape choose, and where each of them goes.
type argPlan struct {
	shape argShape
	index int64
	from  [plannedArgLimit]uint8
	count int
	// literals holds the integer literals that the overload takes as float or decimal, as last converted.
	literals []plannedLiteral
	// checked is set when an argument must be matched against its parameter at each call.
	checked bool
	// direct marks an overload that can be entered with its arguments in place.
	direct bool
	// positional marks a call that chooses the same overload with its arguments in parameter order.
	positional bool
	// bindings are the written types by the type parameter each one fills; calls read them and never change them.
	bindings map[string]string
}

// defaultedParam in argPlan.from marks a parameter that takes its default.
const defaultedParam = 0xff

type plannedLiteral struct {
	arg      int
	target   string
	given    int64
	accepted runtime.VMValue
}

// argShape is all that the choice between overloads can read from the arguments of a call.
type argShape struct {
	kinds    uint32
	classes  [2]*runtime.Class
	literals *bool
}

const (
	unplannedArg uint8 = iota
	intArg
	boolArg
	nullArg
	floatArg
	stringArg
	decimalArg
	instanceArg
	settledArg
)

func plannedArgKind(value *runtime.VMValue) (uint8, *runtime.Class) {
	switch value.Kind {
	case runtime.VMKindSmallInt:
		// Whether a larger one fits a float parameter depends on its value.
		if value.I64 >= -1<<53 && value.I64 <= 1<<53 {
			return intArg, nil
		}
	case runtime.VMKindBool:
		return boolArg, nil
	case runtime.VMKindNull:
		return nullArg, nil
	case runtime.VMKindFloat:
		return floatArg, nil
	case runtime.VMKindBoxed:
		switch boxed := value.Boxed.(type) {
		case runtime.String:
			return stringArg, nil
		case runtime.Decimal:
			return decimalArg, nil
		case *runtime.Instance:
			if boxed != nil && boxed.Class != nil && len(boxed.Class.TypeParameters) == 0 && !boxed.HasTypeBindings() {
				return instanceArg, boxed.Class
			}
		}
	}
	return unplannedArg, nil
}

func (c *plannedCallee) shapeOf(args []runtime.VMValue, literals []bool) (shape argShape, ok bool) {
	classes := 0
	for i := range args {
		kind, class := plannedArgKind(&args[i])
		if kind == unplannedArg || kind == instanceArg {
			switch {
			case c.settled&(1<<i) != 0, c.lone&(1<<i) != 0 && isAggregate(args[i].Boxed):
				kind = settledArg
			case kind == unplannedArg || classes == len(shape.classes):
				return shape, false
			default:
				shape.classes[classes] = class
				classes++
			}
		}
		shape.kinds |= uint32(kind) << (4 * i)
	}
	if len(literals) > 0 {
		shape.literals = &literals[0]
	}
	return shape, true
}

// isAggregate reports a value that no scalar type takes.
func isAggregate(value runtime.Value) bool {
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.Set, runtime.BytecodeFunction, runtime.BytecodeClosure, runtime.Function, runtime.OverloadedFunction:
		return true
	}
	return false
}

func (s *argShape) matches(given *argShape) bool {
	return s.kinds == given.kinds && s.literals == given.literals && sameClass(&s.classes[0], given.classes[0]) && sameClass(&s.classes[1], given.classes[1])
}

func (s *argShape) kindOf(i int) uint8 { return uint8(s.kinds >> (4 * i) & 0xf) }

// planReceiverOf identifies the callee that name reaches on receiver; ok is false for one that has no plans.
func (vm *VM) planReceiverOf(receiver runtime.Value, name string) (r planReceiver, ok bool) {
	switch callee := receiver.(type) {
	case *runtime.Instance:
		if callee == nil || callee.Class == nil {
			return r, false
		}
		return planReceiver{kind: methodCallee, class: callee.Class, name: name, instance: callee}, true
	case runtime.EnumVariant:
		return planReceiver{kind: enumCallee, identity: unsafe.Pointer(callee.Enum), name: name}, name != "__invoke"
	case runtime.OverloadedFunction:
		if name != "__invoke" || len(callee.Indices) == 0 || len(callee.Callables) > 0 || len(callee.TypeArguments) > 0 {
			return r, false
		}
		return planReceiver{kind: setCallee, identity: unsafe.Pointer(&callee.Indices[0]), index: int64(len(callee.Indices)), module: callee.Module, name: name}, true
	case *runtime.Module:
		exported, found := vm.moduleExport(callee, name)
		if _, nested := exported.(*runtime.Module); !found || nested || name == "__invoke" {
			return r, false
		}
		return vm.planReceiverOf(exported, "__invoke")
	case runtime.BytecodeFunction:
		if name != "__invoke" || callee.Raw || callee.ParameterOnly || callee.Async || len(callee.TypeBindings) > 0 || callee.ReceiverClass != "" {
			return r, false
		}
		return planReceiver{kind: functionCallee, module: callee.Module, index: callee.Index, name: name}, true
	case runtime.BytecodeClosure:
		if name != "__invoke" || len(callee.Upvalues) > 0 || len(callee.TypeBindings) > 0 || callee.Name == "" || callee.Name == "<closure>" {
			return r, false
		}
		return planReceiver{kind: functionCallee, module: callee.Module, index: callee.FunctionIndex, name: name, label: callee.Name}, true
	case runtime.BytecodeClass:
		if callee.Raw {
			return r, false
		}
		kind := staticCallee
		if name == "__invoke" {
			kind = constructorCallee
		}
		return planReceiver{kind: kind, module: callee.Module, index: callee.Index, name: name}, true
	}
	return r, false
}

// planMethodValue is planReceiverOf for a value that stands for an overloaded method, which it looks up as a call on its owner does.
func (vm *VM) planMethodValue(owner runtime.Value, name string) (r planReceiver, ok bool) {
	switch owner.(type) {
	case *runtime.Instance, runtime.BytecodeClass:
		r, ok = vm.planReceiverOf(owner, name)
		r.bridged = true
	}
	return r, ok
}

func (c *plannedCallee) matches(r *planReceiver, names, types []string) bool {
	seen := &c.receiver
	if seen.kind != r.kind || seen.identity != r.identity || seen.index != r.index || seen.bridged != r.bridged || seen.module != r.module || seen.name != r.name || seen.label != r.label || !slices.Equal(c.names, names) || !slices.Equal(c.types, types) {
		return false
	}
	return sameClass(&seen.class, r.class)
}

// sameClass compares by name as well, since an isolated copy of an object has a class value of its own, which it keeps for the next call.
func sameClass(seen **runtime.Class, class *runtime.Class) bool {
	if *seen == class {
		return true
	}
	if *seen == nil || class == nil || (*seen).Module != class.Module || (*seen).Name != class.Name {
		return false
	}
	*seen = class
	return true
}

func (vm *VM) planSiteAt(key planSiteKey) *planSite {
	if vm.recentPlans == nil {
		vm.recentPlans = new([recentPlanSites]*planSite)
		vm.planSites = map[planSiteKey]*planSite{}
	}
	recent := &vm.recentPlans[key.ip&(recentPlanSites-1)]
	if site := *recent; site != nil && site.key == key {
		return site
	}
	site := vm.planSites[key]
	if site == nil {
		site = &planSite{key: key}
		vm.planSites[key] = site
	}
	*recent = site
	return site
}

// plannedCall is one call as its site sees it.
type plannedCall struct {
	instruction Instruction
	ip          int
	form        callForm
	// receiver is the value that the ordinary dispatch searches for name; nil for a static or parent call by class index.
	receiver   runtime.Value
	name       string
	args       []runtime.VMValue
	names      []string
	fromSpread []bool
	literals   []bool
	// byReturn marks a spread, whose integer literals only a return type can turn into floats.
	byReturn bool
}

// detached copies a call for the work of making a plan, so that the call itself can stay on the Go stack.
func (call *plannedCall) detached() plannedCall {
	return plannedCall{
		instruction: call.instruction, ip: call.ip, form: call.form, receiver: call.receiver, name: call.name,
		args: slices.Clone(call.args), names: slices.Clone(call.names), fromSpread: slices.Clone(call.fromSpread), literals: slices.Clone(call.literals), byReturn: call.byReturn,
	}
}

// planFor finds the plan of a call, making it at the first call of its shape; nil leaves the call to the ordinary dispatch.
func (vm *VM) planFor(call *plannedCall, r *planReceiver) (*plannedCallee, *argPlan) {
	if len(call.args) > plannedArgLimit || !(vm.decoratorsApplied || vm.applyingDecorators) {
		return nil, nil
	}
	site := vm.planSiteAt(planSiteKey{ip: call.ip, line: call.instruction.Line, form: call.form})
	var callee *plannedCallee
	for _, known := range site.callees {
		if known.matches(r, call.names, vm.pendingCallTypeArgs) {
			callee = known
			break
		}
	}
	if callee == nil {
		if len(site.callees) == calleesPerSite || site.attempts >= planAttemptLimit {
			return nil, nil
		}
		site.attempts++
		kept, seen := call.detached(), *r
		callee = vm.planCallee(&kept, &seen)
		site.callees = append(site.callees, callee)
	}
	if !callee.usable {
		return nil, nil
	}
	shape, ok := callee.shapeOf(call.args, call.literals)
	if !ok {
		return nil, nil
	}
	for i := range callee.plans {
		if callee.plans[i].shape.matches(&shape) {
			if callee.plans[i].index < 0 {
				return nil, nil
			}
			return callee, &callee.plans[i]
		}
	}
	if site.attempts >= planAttemptLimit {
		return nil, nil
	}
	site.attempts++
	kept, seen := call.detached(), *r
	plan := vm.makePlan(&kept, &seen, callee, shape)
	slot := site.attempts % plansPerCallee
	if len(callee.plans) < plansPerCallee {
		slot = len(callee.plans)
		callee.plans = append(callee.plans, argPlan{})
	}
	callee.plans[slot] = plan
	if plan.index < 0 {
		return nil, nil
	}
	return callee, &callee.plans[slot]
}

// planCallee finds the overloads of a callee when one module declares them all; usable is false for any other callee.
func (vm *VM) planCallee(call *plannedCall, r *planReceiver) *plannedCallee {
	callee := &plannedCallee{receiver: *r, names: slices.Clone(call.names), types: slices.Clone(vm.pendingCallTypeArgs), home: r.module}
	callee.receiver.instance = nil
	if named := slices.IndexFunc(call.names, func(name string) bool { return name != "" }); named >= 0 && slices.Contains(call.names[named:], "") {
		return callee
	}
	switch r.kind {
	case methodCallee:
		callee.offset, callee.home = 1, r.class.Module
		className := r.class.Name
		if r.class.Module == vm.moduleName {
			if vm.hasMethod(className, r.name) {
				vm.planMethods(callee, className, r.name)
				break
			}
			var site leaseSite
			site.defaultFn = -1
			vm.leaseMethodTarget(&site, r.class, r.name)
			if site.module == "" || site.defaultFn >= 0 {
				return callee
			}
			callee.home, className = site.module, site.target
		} else if native.IsNativeModule(r.class.Module) {
			return callee
		}
		vm.onModuleVM(callee.home, func(home *VM) { home.planMethods(callee, className, r.name) })
	case parentCallee:
		callee.offset, callee.home = 1, vm.moduleName
		classInfo := &vm.curMod.Chunk.Classes[r.index]
		if classInfo.ParentIndex >= 0 && int(classInfo.ParentIndex) < len(vm.curMod.Chunk.Classes) {
			if parent := &vm.curMod.Chunk.Classes[classInfo.ParentIndex]; vm.hasMethod(parent.Name, r.name) {
				vm.planMethods(callee, parent.Name, r.name)
				break
			} else if _, _, inherited := vm.lookupInterfaceFallbackOverloads(parent.Name, strings.ToLower(r.name)); inherited {
				return callee
			}
		}
		module, parent, ok := vm.crossModuleBoundary(classInfo)
		if !ok || vm.moduleLoader == nil || native.IsNativeModule(module) {
			return callee
		}
		callee.home = module
		vm.onModuleVM(module, func(home *VM) { home.planMethods(callee, parent, r.name) })
	case staticCallee:
		vm.onModuleVM(r.module, func(home *VM) { home.planStatics(callee, r.index, r.name) })
	case enumCallee:
		callee.offset = 1
		method, ok := vm.resolveEnumMethod((*runtime.EnumDef)(r.identity), strings.ToLower(r.name))
		if !ok || method.label != "" {
			return callee
		}
		callee.home, callee.indices = method.module, method.indices
	case setCallee:
		callee.indices = unsafe.Slice((*int64)(r.identity), r.index)
	case boundCallee:
		callee.offset, callee.indices = 1, []int64{r.index}
	case functionCallee:
		callee.indices = []int64{r.index}
	case constructorCallee:
		callee.offset = 1
		vm.onModuleVM(r.module, func(home *VM) {
			if r.index >= 0 && int(r.index) < len(home.curMod.Chunk.Classes) {
				if classInfo := &home.curMod.Chunk.Classes[r.index]; len(classInfo.TypeParameters) == 0 {
					callee.indices = classInfo.ConstructorIndices
				}
			}
		})
	}
	if len(callee.indices) == 0 {
		return callee
	}
	vm.onModuleVM(callee.home, func(home *VM) {
		callee.settled, callee.lone = home.settledArgs(callee, len(call.args))
		if r.label != "" && home.curMod.Chunk.Functions[callee.indices[0]].Name != r.label {
			return
		}
		callee.usable = callee.types == nil || (r.kind != enumCallee || len(callee.indices) == 1) && slices.ContainsFunc(callee.indices, func(index int64) bool {
			return len(callee.types) == len(home.curMod.Chunk.Functions[index].TypeParameters)
		})
	})
	return callee
}

func (vm *VM) hasMethod(className, name string) bool {
	classInfo, ok := vm.classInfo(className)
	if !ok {
		return false
	}
	_, found := vm.lookupMethodShared(classInfo, name)
	return found
}

func (vm *VM) planMethods(callee *plannedCallee, className, name string) {
	if classInfo, ok := vm.classInfo(className); ok {
		callee.indices, _ = vm.lookupMethodShared(classInfo, name)
		callee.class, callee.foreign = className, vm.hasForeignAncestor(classInfo)
	}
}

// planStatics looks up a static method on the class at index, or on the class of another module that it descends from.
func (vm *VM) planStatics(callee *plannedCallee, index int64, name string) {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Classes) {
		return
	}
	classInfo := &vm.curMod.Chunk.Classes[index]
	indices, found := vm.lookupStaticMethod(classInfo, name)
	module, parent, boundary := vm.crossModuleBoundary(classInfo)
	switch {
	case found:
		callee.home, callee.class, callee.indices, callee.foreign = vm.moduleName, classInfo.Name, indices, vm.hasForeignAncestor(classInfo)
	case boundary && vm.moduleLoader != nil && !native.IsNativeModule(module):
		vm.onModuleVM(module, func(home *VM) {
			if parentIndex, ok := home.curMod.classIndex[strings.ToLower(parent)]; ok {
				home.planStatics(callee, int64(parentIndex), name)
			}
		})
	}
}

// paramOfArg is the parameter that argument i of a call with names fills, counted without the receiver; -1 when function has none for it.
func paramOfArg(function *FunctionInfo, offset int, names []string, i int) int {
	params := function.ParamNames[min(offset, len(function.ParamNames)):]
	if i >= len(names) || names[i] == "" {
		if i < len(params) {
			return i
		}
		return -1
	}
	return slices.IndexFunc(params, func(param string) bool { return strings.EqualFold(param, names[i]) })
}

var scalarTypeNames = map[string]bool{"int": true, "float": true, "decimal": true, "string": true, "bool": true, "bytes": true}

// settledArgs finds the arguments that every overload types alike, and those for which only one written type is more than a scalar.
func (vm *VM) settledArgs(callee *plannedCallee, argc int) (settled, lone uint16) {
	for i := 0; i < argc; i++ {
		agreed, alike := "", true
		wide, single := "", true
		for _, index := range callee.indices {
			if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) || vm.curMod.Chunk.Functions[index].Variadic {
				return 0, 0
			}
			function := &vm.curMod.Chunk.Functions[index]
			param := paramOfArg(function, callee.offset, callee.names, i)
			if param < 0 {
				continue
			}
			written := "any"
			if at := param + callee.offset; at < len(function.ParamTypes) && function.ParamTypes[at] != "" {
				written = function.ParamTypes[at]
			}
			alike = alike && (agreed == "" || agreed == written)
			agreed = written
			if !scalarTypeNames[strings.TrimPrefix(vm.expandTypeAliases(written), "?")] {
				single = single && (wide == "" || wide == written)
				wide = written
			}
		}
		if alike && agreed != "" {
			settled |= 1 << i
		}
		if single && wide != "" {
			lone |= 1 << i
		}
	}
	return settled, lone
}

// makePlan settles the overload that the arguments of a call choose, as the ordinary dispatch would; its index is negative when that dispatch must run them.
func (vm *VM) makePlan(call *plannedCall, r *planReceiver, callee *plannedCallee, shape argShape) argPlan {
	unplanned := argPlan{shape: shape, index: -1}
	if r.kind == boundCallee && r.instance.HasTypeBindings() && slices.Contains(call.literals, true) {
		return unplanned
	}
	// The only form of an enum method ignores the written types of a call.
	if callee.types != nil && r.kind != enumCallee {
		return vm.typedPlan(call, r, callee, unplanned)
	}
	args := make([]runtime.Value, len(call.args))
	for i := range args {
		args[i] = call.args[i].ToValue()
	}
	pendingReturn, pendingLiterals, handoff, types := vm.pendingReturn, vm.pendingLiteralArgs, vm.literalHandoff, vm.pendingCallTypeArgs
	defer func() {
		vm.pendingReturn, vm.pendingLiteralArgs, vm.literalHandoff, vm.pendingCallTypeArgs = pendingReturn, pendingLiterals, handoff, types
	}()
	chosen, weighed, ok := vm.searchedOverload(call, r, callee, args)
	if !ok {
		return unplanned
	}
	site, literals := vm.returnSiteOf(call.instruction), call.literals
	if call.byReturn {
		literals = nil
	}
	plan := unplanned
	vm.onModuleVM(callee.home, func(home *VM) {
		if chosen < 0 {
			if chosen, ok = home.selectForPlan(r, callee, args, call.names, literals, site, home == vm); !ok {
				return
			}
		}
		plan = home.arrangePlan(call, r, callee, shape, chosen, args)
		if plan.index < 0 || len(call.names) == 0 || weighed || slices.Contains(plan.from[:plan.count], defaultedParam) {
			return
		}
		ordered := make([]runtime.Value, plan.count)
		for param := range ordered {
			ordered[param] = args[plan.from[param]]
		}
		again, ok := home.selectForPlan(r, callee, ordered, nil, nil, site, home == vm)
		plan.positional = ok && again == chosen
	})
	if plan.index < 0 || !plan.direct && !plan.positional {
		return unplanned
	}
	for i := range args {
		accepted := runtime.VMValueFromValue(args[i])
		before, _ := plannedArgKind(&call.args[i])
		after, _ := plannedArgKind(&accepted)
		if before == after {
			continue
		}
		literal := plannedLiteral{arg: i, target: "float", given: call.args[i].I64, accepted: accepted}
		if after == decimalArg {
			literal.target = "decimal"
		}
		if callee.foreign || before != intArg || after != floatArg && after != decimalArg {
			return unplanned
		}
		plan.literals = append(plan.literals, literal)
	}
	return plan
}

// typedPlan is makePlan for a call with written type arguments, whose integer literals must all stay ints.
func (vm *VM) typedPlan(call *plannedCall, r *planReceiver, callee *plannedCallee, unplanned argPlan) argPlan {
	overloaded := len(callee.indices) > 1
	set, _ := call.receiver.(runtime.OverloadedFunction)
	switch {
	case r.instance != nil && r.instance.HasTypeBindings(), overloaded && (callee.foreign || set.DirectCall),
		call.receiver != nil && vm.curMod.expecting.has(call.instruction.Operands[0]) && vm.weighedSiteFor(call.instruction, call.receiver, call.name) != nil:
		return unplanned
	}
	args := make([]runtime.Value, len(call.args))
	for i := range args {
		if args[i] = call.args[i].ToValue(); unplanned.shape.kindOf(i) == settledArg {
			return unplanned
		}
	}
	chosen := callee.indices[0]
	if overloaded {
		var ok bool
		if chosen, _, ok = vm.searchedOverload(call, r, callee, args); !ok {
			return unplanned
		}
	}
	site, plan := vm.returnSiteOf(call.instruction), unplanned
	vm.onModuleVM(callee.home, func(home *VM) {
		if slices.Contains(call.literals, true) && slices.ContainsFunc(callee.indices, func(index int64) bool {
			return !home.literalsNeverWiden(&home.curMod.Chunk.Functions[index], callee.offset)
		}) {
			return
		}
		if chosen < 0 {
			var ok bool
			if chosen, ok = home.selectForPlan(r, callee, args, call.names, nil, site, home == vm); !ok {
				return
			}
		}
		function := &home.curMod.Chunk.Functions[chosen]
		arranged := home.arrangePlan(call, r, callee, unplanned.shape, chosen, args)
		if arranged.index < 0 || len(callee.types) != len(function.TypeParameters) || slices.Contains(arranged.from[:arranged.count], defaultedParam) {
			return
		}
		arranged.bindings = home.writtenBindings(function, callee.types)
		ordered := make([]runtime.Value, arranged.count)
		for param := range ordered {
			ordered[param] = args[arranged.from[param]]
			at := callee.offset + param
			if at >= len(function.ParamTypes) {
				continue
			}
			accepted, _ := home.widenBoundInt(ordered[param], function.ParamTypes[at], arranged.bindings)
			if !home.matchValueToTypeSpecWith(function.matchTypeParams, arranged.bindings, accepted, home.typeSpec(function.ParamTypes[at])) {
				return
			}
		}
		arranged.positional = true
		if overloaded && len(call.names) > 0 {
			again, ok := home.selectForPlan(r, callee, ordered, nil, nil, site, home == vm)
			arranged.positional = ok && again == chosen
		}
		if arranged.direct || arranged.positional {
			plan = arranged
		}
	})
	return plan
}

// searchedOverload settles a call that the ordinary dispatch searches for, by a dict spread or by return type; the index is negative when it selects instead.
func (vm *VM) searchedOverload(call *plannedCall, r *planReceiver, callee *plannedCallee, args []runtime.Value) (index int64, weighed, ok bool) {
	if set, isSet := call.receiver.(runtime.OverloadedFunction); isSet && set.DirectCall {
		index, _, err := vm.selectFromSet(call.instruction, set, args, call.names, nil, call.fromSpread, call.literals)
		return index, true, err == nil
	}
	names := call.names
	if names == nil {
		names = make([]string, len(args))
	}
	if call.byReturn {
		declaring := &vm.curMod.Chunk.Classes[r.index]
		if r.kind == parentCallee {
			declaring = &vm.curMod.Chunk.Classes[declaring.ParentIndex]
		}
		vm.widenLiteralsForReturn(declaring, r.name, r.kind == staticCallee, args, names, call.fromSpread, call.literals, vm.returnSiteOf(call.instruction))
	}
	search := newOverloadSearch(call.name, args, names, call.fromSpread, callee.types)
	if call.receiver != nil && vm.curMod.expecting.has(call.instruction.Operands[0]) {
		if site := vm.weighedSiteFor(call.instruction, call.receiver, call.name); site != nil && vm.returnDecides(site, args, call.names, call.fromSpread) {
			search.function, search.literals, weighed = true, call.literals, true
		}
	}
	// By class index, only a search passes written types on to the overloads of another module.
	typed := callee.types != nil && call.receiver == nil && callee.home != vm.moduleName
	if !weighed && !typed && !slices.Contains(call.fromSpread, true) {
		return -1, false, true
	}
	var err error
	if r.kind == parentCallee {
		_, err = vm.searchParentOverloads(call.instruction, &vm.curMod.Chunk.Classes[r.index], r.instance, search)
	} else {
		receiver := call.receiver
		if receiver == nil {
			receiver = runtime.BytecodeClass{Module: vm.moduleName, Name: vm.curMod.Chunk.Classes[r.index].Name, Index: r.index}
		}
		_, err = vm.searchOverloads(call.instruction, receiver, search)
	}
	if err == nil && search.settled == nil && len(callee.indices) == 1 && !callee.foreign {
		return callee.indices[0], weighed, true
	}
	if err != nil || search.settled == nil || search.settled.module != callee.home {
		return -1, weighed, false
	}
	if weighed && len(search.args) == len(args) {
		copy(args, search.args)
	}
	return search.settled.index, weighed, true
}

// selectForPlan selects as the ordinary dispatch does and converts args for the chosen overload; ok is false when that dispatch reports an error.
func (vm *VM) selectForPlan(r *planReceiver, callee *plannedCallee, args []runtime.Value, names []string, literals []bool, site returnSite, own bool) (index int64, ok bool) {
	outer := vm.pendingReturn
	vm.pendingReturn = site
	defer func() { vm.pendingReturn = outer }()
	if slices.Contains(literals, true) && callee.class != "" {
		classInfo, _ := vm.classInfo(callee.class)
		if vm.literalMeetsTypeParam(callee, names, literals, classInfo.TypeParameters) {
			return -1, false
		}
		static := callee.offset == 0
		if own && (static || r.kind == parentCallee) {
			vm.widenLiteralsForReturn(classInfo, r.name, static, args, names, nil, literals, site)
		}
		if literals = vm.literalTie(classInfo, callee.indices, overloadCall{name: r.name, static: static, args: args, names: names, literals: literals, site: site, typeArgs: callee.types}); tiedLiterals(literals, len(args)) {
			return -1, false
		}
	}
	var err error
	label := plainOverload(r.name)
	if hasNamedArgument(names) {
		index, _, err = vm.selectNamedLiterals(Instruction{}, label, callee.indices, args, names, literals, callee.offset, nil, callee.types)
	} else {
		index, err = vm.selectRuntimeFunctionLiterals(Instruction{}, label, callee.indices, args, callee.offset, literals, nil, callee.types)
	}
	return index, err == nil
}

func notInTypeName(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// literalMeetsTypeParam reports an integer literal for a parameter typed by the class, whose binding differs between objects.
func (vm *VM) literalMeetsTypeParam(callee *plannedCallee, names []string, literals []bool, typeParams []string) bool {
	for _, index := range callee.indices {
		function := &vm.curMod.Chunk.Functions[index]
		for i, literal := range literals {
			if !literal {
				continue
			}
			at := paramOfArg(function, callee.offset, names, i) + callee.offset
			if at < callee.offset || at >= len(function.ParamTypes) {
				continue
			}
			for _, word := range strings.FieldsFunc(vm.expandTypeAliases(function.ParamTypes[at]), notInTypeName) {
				if slices.ContainsFunc(typeParams, func(param string) bool { return strings.EqualFold(param, word) }) {
					return true
				}
			}
		}
	}
	return false
}

// arrangePlan puts the arguments in the order of the chosen overload's parameters.
func (vm *VM) arrangePlan(call *plannedCall, r *planReceiver, callee *plannedCallee, shape argShape, index int64, args []runtime.Value) argPlan {
	plan := argPlan{shape: shape, index: -1}
	function := &vm.curMod.Chunk.Functions[index]
	count := len(function.ParamSlots) - callee.offset
	if function.Variadic || function.SharesParentFrame || count < 0 || count > plannedArgLimit || len(function.ParamNames) != len(function.ParamSlots) {
		return plan
	}
	filled := 0
	for i := range args {
		param := paramOfArg(function, callee.offset, call.names, i)
		if param < 0 {
			if i < len(call.fromSpread) && call.fromSpread[i] {
				continue
			}
			return plan
		}
		if filled&(1<<param) != 0 {
			return plan
		}
		filled |= 1 << param
		plan.from[param] = uint8(i)
		value := runtime.VMValueFromValue(args[i])
		plan.checked = plan.checked || shape.kindOf(i) == settledArg
		if !vm.stackArgsFit(function, []runtime.VMValue{value}, callee.offset+param, !callee.foreign && shape.kindOf(i) != settledArg) {
			return plan
		}
	}
	for param := 0; param < count; param++ {
		if filled&(1<<param) != 0 {
			continue
		}
		at := callee.offset + param
		if at >= len(function.DefaultConstants) || function.DefaultConstants[at] < 0 || len(function.matchTypeParams) > 0 {
			return plan
		}
		if value := runtime.VMValueFromValue(vm.constantValue(function.DefaultConstants[at])); !vm.stackArgsFit(function, []runtime.VMValue{value}, at, false) {
			return plan
		}
		plan.from[param] = defaultedParam
	}
	plan.index, plan.count = index, count
	plan.direct = r.kind != constructorCallee && !function.Async && !function.IsGenerator && len(function.DefaultTypeParams) == 0 && !function.isCompiledConstructor() && (callee.offset == 0) == (len(function.ParamNames) == 0 || function.ParamNames[0] != "this") && vm.directEntryEligible(index)
	return plan
}

// runPlan runs a planned call whose receiver, if any, is self; the stack is cut to base. ran is false when the ordinary dispatch must run it.
func (vm *VM) runPlan(call *plannedCall, r *planReceiver, callee *plannedCallee, plan *argPlan, base int, self runtime.VMValue) (next int, err error, ran bool) {
	local := callee.home == vm.moduleName
	if plan.direct && local {
		bound := r.instance != nil && r.instance.HasTypeBindings()
		next, err, ran = vm.enterPlan(call, r, callee, plan, base, self, bound)
	} else if plan.direct && vm.moduleLoader != nil {
		next, err, ran = vm.leasePlan(call, r, callee, plan, base, self)
	}
	if !ran && plan.positional && !(plan.direct && local) {
		next, err, ran = vm.reorderPlan(call, plan, base)
	}
	if ran {
		callee.refused = 0
	} else if callee.refused++; callee.refused == planAttemptLimit {
		callee.usable = false
	}
	return next, err, ran
}

// arrange gathers the arguments of a planned call in parameter order; ok is false when one of them does not suit the overload after all, which only its home can tell and a nil home leaves open.
func (plan *argPlan) arrange(home *VM, callee *plannedCallee, args []runtime.VMValue, ordered []runtime.VMValue) (ok bool) {
	var function *FunctionInfo
	if home != nil {
		function = &home.curMod.Chunk.Functions[plan.index]
	}
	for param := range ordered {
		from := plan.from[param]
		if from == defaultedParam {
			ordered[param] = runtime.VMValueFromValue(cloneContainerDefault(home.constantValue(function.DefaultConstants[callee.offset+param])))
			continue
		}
		ordered[param] = args[from]
		if home != nil && plan.checked && plan.shape.kindOf(int(from)) == settledArg && !home.stackArgsFit(function, args[from:from+1], callee.offset+param, false) {
			return false
		}
	}
	for i := range plan.literals {
		literal := &plan.literals[i]
		if given := args[literal.arg].I64; given != literal.given {
			converted, err := castValue(args[literal.arg].ToValue(), literal.target)
			if err != nil {
				return false
			}
			literal.given, literal.accepted = given, runtime.VMValueFromValue(converted)
		}
		for param := range ordered {
			if int(plan.from[param]) == literal.arg {
				ordered[param] = literal.accepted
			}
		}
	}
	return true
}

// layOut replaces the stack from base up with values.
func (vm *VM) layOut(base int, values []runtime.VMValue) {
	if size := base + len(values); size < len(vm.stack) {
		vm.truncateStackRange(size)
	}
	vm.stack = append(vm.stack[:base], values...)
	if len(vm.stack) > vm.stackHigh {
		vm.stackHigh = len(vm.stack)
	}
}

func (vm *VM) enterPlan(call *plannedCall, r *planReceiver, callee *plannedCallee, plan *argPlan, base int, self runtime.VMValue, bound bool) (next int, err error, ran bool) {
	if !(vm.decoratorsApplied || vm.applyingDecorators) {
		return 0, nil, false
	}
	// Elsewhere the loader runs the method on a different worker, with that worker's globals.
	if r.bridged && vm.moduleLoader != nil && !vm.reentryActive && vm.reentryHost != nil {
		return 0, nil, false
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[plan.index]; decorated {
			return 0, nil, false
		}
	}
	var values [plannedArgLimit + 1]runtime.VMValue
	values[0] = self
	size := plan.count + callee.offset
	if !plan.arrange(vm, callee, call.args, values[callee.offset:size]) {
		return 0, nil, false
	}
	function := &vm.curMod.Chunk.Functions[plan.index]
	vm.layOut(base, values[:size])
	if callee.offset == 0 {
		vm.pendingTypeBindings = nil
	}
	if callee.types != nil {
		vm.pendingCallTypeArgs, vm.pendingTypeBindings = nil, plan.bindings
	}
	depth := len(vm.frames)
	if bound || len(function.TypeParameters) > 0 {
		slots := make([]runtime.Value, len(vm.stack)-base)
		for i := range slots {
			slots[i] = vm.stack[base+i].ToValue()
		}
		vm.truncateStackRange(base)
		next, err = vm.startPrevalidatedFunction(call.instruction, call.ip, function, slots, nil)
		if err == nil && (r.kind == methodCallee || r.kind == boundCallee) && len(vm.frames) > depth {
			vm.inheritTypeBindings(vm.instanceBindingsFor(function, r.instance))
		}
	} else {
		var lean bool
		if r.kind == methodCallee || r.kind == boundCallee {
			next, lean = vm.enterLeanMethod(function, r.instance, base, call.ip, call.instruction.Line)
		}
		if !lean {
			stackArgs := vm.stack[base:]
			vm.stack = vm.stack[:base]
			next, err = vm.enterStackArgs(call.instruction, call.ip, function, stackArgs, true)
		}
	}
	if err != nil {
		return 0, err, true
	}
	if r.bridged && vm.moduleLoader != nil {
		if len(vm.frames) > depth {
			vm.frames[len(vm.frames)-1].ownBridgedReturn = true
		} else if top := len(vm.stack) - 1; top >= 0 && vm.stack[top].Kind == runtime.VMKindBoxed {
			vm.stack[top] = runtime.VMValueFromValue(vm.OwnBridgedValue(vm.stack[top].Boxed))
		}
	}
	return next, nil, true
}

// leasePlan runs a planned call on the worker leased from the module that declares the callee.
func (vm *VM) leasePlan(call *plannedCall, r *planReceiver, callee *plannedCallee, plan *argPlan, base int, self runtime.VMValue) (next int, err error, ran bool) {
	lease := vm.idleLease(callee.home, call.args)
	if lease == nil {
		return 0, nil, false
	}
	worker := lease.worker
	function := &worker.curMod.Chunk.Functions[plan.index]
	if len(function.OuterTypeParameters) > 0 || !worker.directEntryEligible(plan.index) {
		return 0, nil, false
	}
	var values [plannedArgLimit + 1]runtime.VMValue
	values[0] = self
	size := plan.count + callee.offset
	if !plan.arrange(worker, callee, call.args, values[callee.offset:size]) {
		return 0, nil, false
	}
	if r.instance != nil && r.instance.HasTypeBindings() {
		bindings := worker.receiverTypeBindings(function, r.instance)
		for i := callee.offset; i < size; i++ {
			if values[i].Kind == runtime.VMKindSmallInt && i < len(function.ParamTypes) {
				if widened, ok := worker.widenBoundInt(values[i].ToValue(), function.ParamTypes[i], bindings); ok {
					values[i] = runtime.VMValueFromValue(widened)
				}
			}
		}
	}
	vm.layOut(base, values[:size])
	previousTypeArgs := vm.typeArgHandoff
	vm.typeArgHandoff, vm.pendingCallTypeArgs = nil, nil
	worker.pendingTypeBindings = plan.bindings
	next, err = vm.runOnLease(lease, call.instruction, call.ip, function, base, base, "", "")
	vm.typeArgHandoff = previousTypeArgs
	return next, err, true
}

// reorderPlan makes a call with names or a dict spread again with its arguments in parameter order.
func (vm *VM) reorderPlan(call *plannedCall, plan *argPlan, base int) (next int, err error, ran bool) {
	if call.form != namedForm && call.form != spreadForm && call.form != staticSpreadForm && call.form != parentNamedForm {
		return 0, nil, false
	}
	var values [plannedArgLimit + 1]runtime.VMValue
	if call.form != staticSpreadForm {
		values[0] = vm.stack[base]
	}
	if !plan.arrange(nil, nil, call.args, values[1:plan.count+1]) {
		return 0, nil, false
	}
	head, from := 1, 0
	again := Instruction{Op: OpMethodCall, Line: call.instruction.Line, Column: call.instruction.Column}
	switch call.form {
	case staticSpreadForm:
		again.Op, head, from = OpCallStaticMethod, 2, 1
	case parentNamedForm:
		again.Op, head = OpCallParentMethod, 2
	}
	again.Operands = vm.positionalOperands(planSiteKey{ip: call.ip, line: call.instruction.Line, form: call.form}, call.instruction.Operands[:head], plan.count)
	vm.layOut(base, values[from:plan.count+1])
	switch again.Op {
	case OpCallStaticMethod:
		next, err = vm.callStaticMethod(again, call.ip)
	case OpCallParentMethod:
		next, err = vm.callParentMethod(again, call.ip)
	default:
		next, err = vm.methodCall(again, call.ip)
	}
	return next, err, true
}

// plannedMethodCall runs a positional call by its plan; the receiver and arguments are on the stack.
func (vm *VM) plannedMethodCall(instruction Instruction, ip int, name string, argc int, literals []bool) (next int, err error, ran bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	call := plannedCall{instruction: instruction, ip: ip, form: positionalForm, receiver: vm.stack[base].Boxed, name: name, args: vm.stack[base+1:], literals: literals}
	return vm.runPlanned(&call, base)
}

// runPlanned runs a call on the receiver at stack[base] by its plan.
func (vm *VM) runPlanned(call *plannedCall, base int) (next int, err error, ran bool) {
	self := vm.stack[base]
	var r planReceiver
	var ok bool
	switch call.receiver.(type) {
	case runtime.Function:
		if call.name != "__invoke" {
			return 0, nil, false
		}
		function := call.receiver.(runtime.Function)
		if target := function.MethodTarget; function.OverloadOwner != nil {
			r, ok = vm.planMethodValue(function.OverloadOwner, function.Name)
			self = runtime.VMValueFromValue(function.OverloadOwner)
		} else if target != nil && target.Instance != nil {
			r, ok = planReceiver{kind: boundCallee, module: target.Module, index: target.Index, name: call.name, instance: target.Instance, bridged: true}, true
			self = runtime.VMValueFromValue(target.Instance)
		}
	default:
		r, ok = vm.planReceiverOf(call.receiver, call.name)
	}
	if !ok {
		return 0, nil, false
	}
	callee, plan := vm.planFor(call, &r)
	if plan == nil {
		return 0, nil, false
	}
	return vm.runPlan(call, &r, callee, plan, base, self)
}

// plannedNamedCall is plannedMethodCall for a call that names some of its arguments.
func (vm *VM) plannedNamedCall(instruction Instruction, ip int, name string, argc int, literals []bool) (next int, err error, ran bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || argc > plannedArgLimit || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	var names [plannedArgLimit]string
	if !vm.argumentNames(instruction.Operands[2:], names[:]) {
		return 0, nil, false
	}
	call := plannedCall{instruction: instruction, ip: ip, form: namedForm, receiver: vm.stack[base].Boxed, name: name, args: vm.stack[base+1:], names: names[:argc], literals: literals}
	return vm.runPlanned(&call, base)
}

func (vm *VM) argumentNames(meta []int64, names []string) bool {
	for i, constant := range meta {
		if constant < 0 {
			continue
		}
		if int(constant) >= vm.constantsLen() {
			return false
		}
		name, ok := vm.constantValue(constant).(runtime.String)
		if !ok {
			return false
		}
		names[i] = name.Value
	}
	return true
}

// spreadCall holds the arguments of a call with a spread, one by one.
type spreadCall struct {
	args       [plannedArgLimit]runtime.VMValue
	names      [plannedArgLimit]string
	fromSpread [plannedArgLimit]bool
	count      int
	named      bool
	full       bool
}

func (s *spreadCall) add(value runtime.VMValue, name string, fromSpread bool) bool {
	if s.count == plannedArgLimit {
		s.full = true
		return false
	}
	s.args[s.count], s.names[s.count], s.fromSpread[s.count] = value, name, fromSpread
	s.count++
	s.named = s.named || name != ""
	return true
}

// spreadArguments lists the arguments of a call whose operands are meta and whose values start at stack[from]; ok is false when the ordinary dispatch must read them.
func (vm *VM) spreadArguments(s *spreadCall, meta []int64, from int) (ok bool) {
	var names [plannedArgLimit]string
	if len(meta) > plannedArgLimit || from < 0 || !vm.argumentNames(meta, names[:]) {
		return false
	}
	for i, kind := range meta {
		if kind != spreadArgMeta {
			if !s.add(vm.stack[from+i], names[i], false) {
				return false
			}
			continue
		}
		switch spread := vm.stack[from+i].Boxed.(type) {
		case *runtime.List:
			for _, item := range spread.Items() {
				if !s.add(runtime.VMValueFromValue(item), "", false) {
					return false
				}
			}
		case runtime.Dict:
			strings := true
			spread.ForEachEntry(func(_ string, entry runtime.DictEntry) bool {
				key, isString := entry.Key.(runtime.String)
				strings = isString && key.Value != ""
				return strings && s.add(runtime.VMValueFromValue(entry.Value), key.Value, true)
			})
			if !strings || s.full {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// listArguments lists the arguments of a call that spreads lists only and names nothing; ok is false for any other call.
func (vm *VM) listArguments(args *[plannedArgLimit]runtime.VMValue, meta []int64, from int) (count int, ok bool) {
	for i, kind := range meta {
		if kind == positionalArgMeta && count < len(args) {
			args[count] = vm.stack[from+i]
			count++
			continue
		}
		list, isList := vm.stack[from+i].Boxed.(*runtime.List)
		if kind != spreadArgMeta || !isList {
			return 0, false
		}
		items := list.Items()
		if len(items) > len(args)-count {
			return 0, false
		}
		for _, item := range items {
			args[count] = runtime.VMValueFromValue(item)
			count++
		}
	}
	return count, true
}

// positionalOperands returns the operands of a call by position made in place of the call at a site, which keeps them.
func (vm *VM) positionalOperands(call planSiteKey, head []int64, count int) []int64 {
	site := vm.planSiteAt(call)
	if n := len(site.operands); n != len(head)+1 || site.operands[n-1] != int64(count) || !slices.Equal(site.operands[:n-1], head) {
		site.operands = append(slices.Clone(head), int64(count))
	}
	return site.operands
}

// plannedSpreadCall is plannedMethodCall for a call with a spread.
func (vm *VM) plannedSpreadCall(instruction Instruction, ip int, name string, argc int, literals []bool) (next int, err error, ran bool) {
	base := len(vm.stack) - 1 - argc
	if base < 0 || vm.stack[base].Kind != runtime.VMKindBoxed {
		return 0, nil, false
	}
	receiver := vm.stack[base].Boxed
	// Only a static call of this module types the literals of a spread.
	if class, ok := receiver.(runtime.BytecodeClass); ok && class.Module == vm.moduleName && slices.Contains(literals, true) {
		return 0, nil, false
	}
	var args [plannedArgLimit]runtime.VMValue
	count, listed := vm.listArguments(&args, instruction.Operands[2:], base+1)
	if !listed {
		return vm.plannedNamedSpread(instruction, ip, name, base)
	}
	vm.layOut(base+1, args[:count])
	operands := vm.positionalOperands(planSiteKey{ip: ip, line: instruction.Line, form: spreadForm}, instruction.Operands[:1], count)
	next, err = vm.methodCall(Instruction{Op: OpMethodCall, Operands: operands, Line: instruction.Line, Column: instruction.Column}, ip)
	return next, err, true
}

func (vm *VM) plannedNamedSpread(instruction Instruction, ip int, name string, base int) (next int, err error, ran bool) {
	var spread spreadCall
	if !vm.spreadArguments(&spread, instruction.Operands[2:], base+1) || !spread.named || vm.takesListSpreadOnly(vm.stack[base].Boxed, name) {
		return 0, nil, false
	}
	call := plannedCall{instruction: instruction, ip: ip, form: spreadForm, receiver: vm.stack[base].Boxed, name: name, args: spread.args[:spread.count], names: spread.names[:spread.count], fromSpread: spread.fromSpread[:spread.count]}
	return vm.runPlanned(&call, base)
}

// plannedClassCall runs a static or parent call written with a class index by its plan; the object of a parent call is at stack[base].
func (vm *VM) plannedClassCall(call *plannedCall, base int) (next int, err error, ran bool) {
	r := planReceiver{kind: staticCallee, module: vm.moduleName, index: call.instruction.Operands[0], name: call.name}
	var self runtime.VMValue
	if call.form == parentForm || call.form == parentNamedForm {
		self = vm.stack[base]
		instance, ok := self.Boxed.(*runtime.Instance)
		if !ok || instance == nil {
			return 0, nil, false
		}
		r.kind, r.instance = parentCallee, instance
	}
	callee, plan := vm.planFor(call, &r)
	if plan == nil {
		return 0, nil, false
	}
	pending, handoff := vm.pendingLiteralArgs, vm.literalHandoff
	vm.pendingLiteralArgs, vm.literalHandoff = nil, nil
	if next, err, ran = vm.runPlan(call, &r, callee, plan, base, self); !ran {
		vm.pendingLiteralArgs, vm.literalHandoff = pending, handoff
	}
	return next, err, ran
}

// plannedStaticSpread is plannedClassCall for a static call with a spread, whose arguments end the stack.
func (vm *VM) plannedStaticSpread(instruction Instruction, ip int, name string, argc int) (next int, err error, ran bool) {
	base := len(vm.stack) - argc
	if base < 0 || vm.chosenOverload != 0 {
		return 0, nil, false
	}
	call := plannedCall{instruction: instruction, ip: ip, form: staticSpreadForm, name: name, literals: vm.pendingLiteralArgs, byReturn: true}
	if call.literals == nil {
		call.literals = vm.literalHandoff
	}
	return vm.plannedClassSpread(&call, base, base)
}

// plannedParentNamed is plannedClassCall for a parent call with names or a spread.
func (vm *VM) plannedParentNamed(instruction Instruction, ip, argc int, literals []bool) (next int, err error, ran bool) {
	base := len(vm.stack) - argc - 1
	name, ok := vm.constantValue(instruction.Operands[1]).(runtime.String)
	if base < 0 || !ok {
		return 0, nil, false
	}
	call := plannedCall{instruction: instruction, ip: ip, form: parentNamedForm, name: name.Value, literals: literals}
	if slices.Contains(instruction.Operands[3:], spreadArgMeta) {
		if call.byReturn = vm.curMod.Chunk.Classes[instruction.Operands[0]].ParentIndex >= 0; !call.byReturn {
			call.literals = nil
		}
	}
	return vm.plannedClassSpread(&call, base, base+1)
}

// plannedClassSpread is plannedClassCall for a call whose arguments, some with names or spreads, start at stack[from].
func (vm *VM) plannedClassSpread(call *plannedCall, base, from int) (next int, err error, ran bool) {
	var args [plannedArgLimit]runtime.VMValue
	if count, listed := vm.listArguments(&args, call.instruction.Operands[3:], from); listed {
		call.args = args[:count]
		return vm.plannedClassCall(call, base)
	}
	return vm.plannedClassNamed(call, base, from)
}

func (vm *VM) plannedClassNamed(call *plannedCall, base, from int) (next int, err error, ran bool) {
	var spread spreadCall
	if !vm.spreadArguments(&spread, call.instruction.Operands[3:], from) || !spread.named {
		return 0, nil, false
	}
	call.args, call.names, call.fromSpread = spread.args[:spread.count], spread.names[:spread.count], spread.fromSpread[:spread.count]
	return vm.plannedClassCall(call, base)
}
