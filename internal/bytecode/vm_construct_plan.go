package bytecode

import (
	"slices"
	"strings"

	"geblang/internal/runtime"
)

// constructPlan holds the per-class facts construction needs, derived once per VM from the immutable chunk.
type constructPlan struct {
	class          *runtime.Class
	freezes        bool
	abstractKnown  bool
	abstract       bool
	abstractReason string
	extendsError   bool
	destructible   bool
	fieldHint      int
	shape          *runtime.FieldShape
	segments       []fieldSegment
	foreignRoot    *ClassInfo
	skipped        map[runtime.FieldAt]bool
	ctor           int64
	ctorKinds      []vmTypeKind
	ctorMin        int
	ctorMax        int
	ctorInertLits  bool
	// slotTemplate holds every field's initial value by slot once all defaults are settled templates.
	slotTemplate   []runtime.Value
	slotContainers []int
}

// fieldSegment is one class of the same-chunk ancestor chain, root first.
type fieldSegment struct {
	index         int64
	info          *ClassInfo
	steps         []fieldStep
	hasImplements bool
}

type fieldStep struct {
	name         string
	defaultFunc  int64
	defaultConst int64
	decorated    bool
	placeholder  bool
	// template is the constant default already checked against the field type; each instance gets a copy.
	template runtime.Value
}

func (vm *VM) constructPlanFor(classIndex int64) *constructPlan {
	if vm.constructPlansLoader != vm.moduleLoader || vm.constructPlansModule != vm.moduleName || len(vm.constructPlans) != len(vm.curMod.Chunk.Classes) {
		vm.constructPlans = make([]*constructPlan, len(vm.curMod.Chunk.Classes))
		vm.constructPlansLoader = vm.moduleLoader
		vm.constructPlansModule = vm.moduleName
	}
	if plan := vm.constructPlans[classIndex]; plan != nil {
		return plan
	}
	plan, settled := vm.buildConstructPlan(classIndex)
	if settled {
		vm.constructPlans[classIndex] = plan
	}
	return plan
}

// buildConstructPlan's settled is false when an ancestor module is unresolved, so the error-ness must not be cached.
func (vm *VM) buildConstructPlan(classIndex int64) (*constructPlan, bool) {
	classes := vm.curMod.Chunk.Classes
	classInfo := &classes[classIndex]
	extendsError, settled := vm.errorAncestry(classInfo)
	plan := &constructPlan{ctor: -1, extendsError: extendsError, destructible: vm.destructible(classInfo, &vm.curMod.Chunk)}
	if vm.moduleLoader != nil && vm.chunk.sharedMeta != nil {
		// Only the shared class value is reused; otherwise RuntimeClassValue builds one per construction.
		plan.class = vm.RuntimeClassValue(classIndex)
		plan.freezes = runtime.FreezesInstances(plan.class)
	}
	var chain []int64
	seen := map[int64]bool{}
	for idx := classIndex; idx >= 0 && int(idx) < len(classes) && !seen[idx]; idx = classes[idx].ParentIndex {
		seen[idx] = true
		chain = append(chain, idx)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		info := &classes[chain[i]]
		segment := fieldSegment{index: chain[i], info: info, hasImplements: len(info.Implements) > 0}
		for f, name := range info.FieldNames {
			step := fieldStep{name: name, defaultFunc: -1, defaultConst: -1}
			if f < len(info.FieldDefaultFuncs) && info.FieldDefaultFuncs[f] >= 0 {
				step.defaultFunc = info.FieldDefaultFuncs[f]
			} else if f < len(info.FieldDefaults) && info.FieldDefaults[f] >= 0 {
				step.defaultConst = info.FieldDefaults[f]
			}
			step.decorated = f < len(info.FieldDecorators) && len(info.FieldDecorators[f]) > 0 && fieldHasInitialiser(info, f)
			if step.defaultFunc < 0 && step.defaultConst < 0 && !step.decorated {
				step.template = runtime.Null{}
			}
			segment.steps = append(segment.steps, step)
		}
		plan.fieldHint += len(info.FieldNames)
		plan.segments = append(plan.segments, segment)
	}
	if root := &classes[chain[len(chain)-1]]; root.ParentIndex < 0 && strings.Contains(root.ParentName, ".") {
		plan.foreignRoot = root
	}
	// Error state aliases an error instance's field map, so error classes stay map-backed.
	if !extendsError {
		plan.shape = vm.planFieldShape(plan)
	}
	if len(chain) > 1 || plan.foreignRoot != nil {
		vm.planSkippedFields(plan, classIndex)
	}
	if len(classInfo.ConstructorIndices) == 1 {
		vm.planSingleConstructor(plan, classInfo.ConstructorIndices[0])
	}
	if plan.ctor >= 0 && plan.ctorMin == plan.ctorMax && !classInfo.hasDecorators() {
		vm.planOverwrittenDefaults(plan)
	}
	return plan, settled
}

// planSkippedFields drops the steps of fields whose starting value another class supplies.
func (vm *VM) planSkippedFields(plan *constructPlan, classIndex int64) {
	class := plan.class
	if class == nil {
		class = vm.RuntimeClassValue(classIndex)
	}
	plan.skipped = class.SkippedFields
	if plan.skipped == nil {
		return
	}
	for s := range plan.segments {
		segment := &plan.segments[s]
		depth := len(plan.segments) - 1 - s
		segment.steps = slices.DeleteFunc(segment.steps, func(step fieldStep) bool {
			return plan.skipped[runtime.FieldAt{Depth: depth, Name: step.name}]
		})
	}
}

// planFieldShape lays out the declared and interface fields in construction order.
func (vm *VM) planFieldShape(plan *constructPlan) *runtime.FieldShape {
	names := make([]string, 0, plan.fieldHint)
	for _, segment := range plan.segments {
		for _, step := range segment.steps {
			names = append(names, step.name)
		}
		if segment.hasImplements {
			for _, extra := range vm.interfaceExtraFields[segment.index] {
				names = append(names, extra.name)
			}
		}
	}
	if len(names) == 0 {
		return nil
	}
	return runtime.NewFieldShape(names)
}

// planOverwrittenDefaults marks constant defaults the constructor replaces before any code can read them.
func (vm *VM) planOverwrittenDefaults(plan *constructPlan) {
	for _, segment := range plan.segments {
		if len(segment.info.TypeParameters) > 0 {
			return
		}
	}
	assigned := ctorPrefixAssignments(&vm.curMod.Chunk, &vm.curMod.Chunk.Functions[plan.ctor])
	if len(assigned) == 0 {
		return
	}
	for s := range plan.segments {
		for k := range plan.segments[s].steps {
			step := &plan.segments[s].steps[k]
			if step.defaultConst >= 0 && !step.decorated && assigned[step.name] {
				step.placeholder = true
			}
		}
	}
}

// ctorPrefixAssignments returns the fields set from parameters or constants by the constructor's opening statements.
func ctorPrefixAssignments(chunk *Chunk, fn *FunctionInfo) map[string]bool {
	if fn.ParameterEntry != fn.Entry || len(fn.ParamSlots) == 0 {
		return nil
	}
	params := map[int64]bool{}
	for _, slot := range fn.ParamSlots[1:] {
		params[slot] = true
	}
	code := chunk.Instructions
	ip := int(fn.Entry)
	if ip < len(code) && chunk.at(ip).Op == OpBindCollectionParams {
		ip++
	}
	var assigned map[string]bool
	for ip+3 < len(code) {
		this, value, set, pop := chunk.at(ip), chunk.at(ip+1), chunk.at(ip+2), chunk.at(ip+3)
		if this.Op != OpGetLocal || len(this.Operands) != 1 || this.Operands[0] != fn.ParamSlots[0] || set.Op != OpSetField || len(set.Operands) == 0 || pop.Op != OpPop {
			break
		}
		if !(value.Op == OpConstant || value.Op == OpGetLocal && len(value.Operands) == 1 && params[value.Operands[0]]) {
			break
		}
		index := set.Operands[0]
		if index < 0 || int(index) >= len(chunk.Constants) {
			break
		}
		name, ok := chunk.Constants[index].(runtime.String)
		if !ok {
			break
		}
		if assigned == nil {
			assigned = map[string]bool{}
		}
		assigned[name.Value] = true
		ip += 4
	}
	return assigned
}

func (vm *VM) planSingleConstructor(plan *constructPlan, index int64) {
	if index < 0 || int(index) >= len(vm.curMod.Chunk.Functions) {
		return
	}
	fn := &vm.curMod.Chunk.Functions[index]
	if fn.Variadic || len(fn.Decorators) > 0 {
		return
	}
	plan.ctor = index
	plan.ctorMin, plan.ctorMax, _ = bytecodeFunctionArityRange(fn, 1)
	plan.ctorKinds = make([]vmTypeKind, plan.ctorMax)
	plan.ctorInertLits = true
	for i := range plan.ctorKinds {
		p := i + 1
		if p < len(fn.paramTypeSpecs) && fn.paramTypeSpecs[p].raw != "" {
			plan.ctorKinds[i] = fn.paramTypeSpecs[p].kind
		}
		if p < len(fn.ParamTypes) {
			raw := strings.TrimPrefix(fn.ParamTypes[p], "?")
			if vm.expandTypeAliases(fn.ParamTypes[p]) != fn.ParamTypes[p] || !intLiteralNeverWidens(raw, nil) {
				plan.ctorInertLits = false
			}
		}
	}
}

// singleConstructorMatch reports whether args bind the plan's lone constructor; false defers to full selection for its diagnostics.
func (vm *VM) singleConstructorMatch(plan *constructPlan, args []runtime.Value) bool {
	if plan.ctor < 0 || len(args) < plan.ctorMin || len(args) > plan.ctorMax {
		return false
	}
	fn := &vm.curMod.Chunk.Functions[plan.ctor]
	if len(fn.ParamTypes) == 0 {
		return true
	}
	for i, arg := range args {
		if primitiveFieldMatch(plan.ctorKinds[i], arg) || isPendingDefault(arg) {
			continue
		}
		p := i + 1
		if p >= len(fn.ParamTypes) {
			return false
		}
		var spec vmTypeSpec
		if p < len(fn.paramTypeSpecs) && fn.paramTypeSpecs[p].raw != "" {
			spec = fn.paramTypeSpecs[p]
		} else {
			spec = vm.typeSpec(fn.ParamTypes[p])
		}
		if !vm.matchValueToTypeSpecWith(fn.matchTypeParams, nil, arg, spec) && !intArgWidens(fn, p, arg) {
			return false
		}
	}
	return true
}

func (vm *VM) planAbstractness(plan *constructPlan, classInfo *ClassInfo) (string, bool) {
	if plan.abstractKnown {
		return plan.abstractReason, plan.abstract
	}
	reason, abstract, settled := vm.classAbstractnessSettled(classInfo)
	if settled {
		plan.abstractKnown, plan.abstract, plan.abstractReason = true, abstract, reason
	}
	return reason, abstract
}

func (vm *VM) initializeFields(instruction Instruction, instance *runtime.Instance, plan *constructPlan) error {
	if plan.foreignRoot != nil {
		if parent := vm.runtimeClassForParent(plan.foreignRoot); parent != nil {
			if err := vm.initializeForeignFieldDefaults(instance, parent, len(plan.segments), plan.skipped, instruction.Line); err != nil {
				return err
			}
		}
	}
	if plan.slotTemplate != nil {
		instance.InitSlots(plan.slotTemplate)
		for _, k := range plan.slotContainers {
			instance.InitSlot(k, copyFieldTemplate(plan.slotTemplate[k]))
		}
		return nil
	}
	for s := range plan.segments {
		segment := &plan.segments[s]
		for k := range segment.steps {
			step := &segment.steps[k]
			if step.placeholder {
				instance.SetField(step.name, runtime.Null{})
				continue
			}
			if step.template != nil {
				instance.SetField(step.name, copyFieldTemplate(step.template))
				continue
			}
			value := runtime.Value(runtime.Null{})
			if step.defaultFunc >= 0 {
				computed, err := vm.fieldDefaultValue(step.defaultFunc, instance, instruction.Line)
				if err != nil {
					return err
				}
				value = computed
			} else if step.defaultConst >= 0 {
				if int(step.defaultConst) >= vm.constantsLen() {
					return vm.runtimeError(instruction, "field default constant out of range")
				}
				value = cloneContainerDefault(vm.constantValue(step.defaultConst))
			}
			if step.decorated {
				transformed, err := vm.applyFieldDecorators(instruction, segment.info, step.name, value)
				if err != nil {
					return fieldBarrierError{err: err}
				}
				value = transformed
			}
			if !runtime.IsNull(value) {
				if msg, ok := vm.checkFieldWrite(instance, step.name, &value); !ok {
					return runtime.ClassifiedError{Class: "TypeError", Message: msg}
				}
			}
			if step.defaultConst >= 0 && !step.decorated {
				step.template = vm.fieldTemplate(instance, step.name, value)
			}
			instance.SetField(step.name, value)
		}
		if segment.hasImplements {
			for _, extra := range vm.interfaceExtraFields[segment.index] {
				if _, exists := instance.GetField(extra.name); !exists {
					instance.SetField(extra.name, runtime.Null{})
				}
			}
		}
	}
	vm.planSlotTemplate(plan)
	return nil
}

// planSlotTemplate replays initializeFields' write order into slots once every step is a settled template.
func (vm *VM) planSlotTemplate(plan *constructPlan) {
	if plan.shape == nil || plan.foreignRoot != nil {
		return
	}
	template := make([]runtime.Value, plan.shape.Len())
	for _, segment := range plan.segments {
		for _, step := range segment.steps {
			value := step.template
			if step.placeholder {
				value = runtime.Null{}
			}
			if value == nil {
				return
			}
			template[plan.shape.Index(step.name)] = value
		}
		if segment.hasImplements {
			for _, extra := range vm.interfaceExtraFields[segment.index] {
				k := plan.shape.Index(extra.name)
				if k < 0 {
					return
				}
				if template[k] == nil {
					template[k] = runtime.Null{}
				}
			}
		}
	}
	var containers []int
	for k, value := range template {
		switch value.(type) {
		case *runtime.List, runtime.Dict, runtime.Set:
			containers = append(containers, k)
		}
	}
	plan.slotTemplate, plan.slotContainers = template, containers
}

// fieldTemplate keeps a checked constant default unless its type depends on the instance's type bindings.
func (vm *VM) fieldTemplate(instance *runtime.Instance, name string, value runtime.Value) runtime.Value {
	field := vm.resolveFieldType(instance.Class, name)
	if field.typeParams != nil {
		return nil
	}
	switch value.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
		if field.declared != "" && !runtime.HasCollectionType(value) {
			return nil
		}
		return copyFieldTemplate(value)
	}
	return value
}

func copyFieldTemplate(template runtime.Value) runtime.Value {
	switch template.(type) {
	case *runtime.List, runtime.Dict, runtime.Set:
		return runtime.PreserveCollectionType(template, cloneContainerDefault(template))
	}
	return template
}
