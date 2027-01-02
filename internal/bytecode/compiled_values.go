package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
	"math"
	"strings"
)

// The helpers below do an instruction's common case on values. When ok is false they have changed nothing, and the VM runs the instruction.

// CompiledLoad reads a variable through the cell that a closure shares with it.
func CompiledLoad(value runtime.VMValue) (runtime.VMValue, bool) {
	if value.Kind != runtime.VMKindBoxed {
		return value, value.Kind != runtime.VMKindUnset
	}
	if cell, ok := value.Boxed.(*runtime.BytecodeCell); ok {
		if cell.Shared() != nil || cell.Value == nil {
			return value, false
		}
		value = runtime.VMValueOfResult(cell.Value)
	} else if text, ok := value.Boxed.(*runtime.StringAccumulator); ok {
		return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: text.B.String()}}, true
	}
	return value, value.Kind != runtime.VMKindBoxed || plainBoxed(value.Boxed)
}

// CompiledStore assigns a variable, in its cell when a closure shares it.
func CompiledStore(slot *runtime.VMValue, value runtime.VMValue) bool {
	if slot.Kind == runtime.VMKindBoxed && !plainBoxed(slot.Boxed) {
		cell, ok := slot.Boxed.(*runtime.BytecodeCell)
		if !ok || cell.ForWrite() != nil {
			return false
		}
		if _, deleted := cell.Value.(runtime.DeletedVariable); deleted {
			return false
		}
		cell.Value = value.ToValue()
		return true
	}
	*slot = value
	return true
}

// CompiledAssignable reports whether CompiledStore will work on a slot.
func CompiledAssignable(slot runtime.VMValue) bool {
	if slot.Kind != runtime.VMKindBoxed || plainBoxed(slot.Boxed) {
		return true
	}
	cell, ok := slot.Boxed.(*runtime.BytecodeCell)
	if !ok || cell.ForWrite() != nil {
		return false
	}
	_, deleted := cell.Value.(runtime.DeletedVariable)
	return !deleted
}

func (vm *VM) CompiledGetField(receiver runtime.VMValue, name string, ip int) (runtime.VMValue, bool) {
	instance, ok := receiver.Boxed.(*runtime.Instance)
	if !ok || receiver.Kind != runtime.VMKindBoxed || instance.Err != nil {
		return receiver, false
	}
	if sites := vm.fieldReadSites; sites != nil {
		if site := &sites[ip&(fieldReadSiteSize-1)]; site.ip == ip && site.name == name {
			if value, ok := instance.ReadSlot(site.shape, site.slot); ok {
				return value, true
			}
		}
	}
	value, ok := vm.readFieldAtSite(instance, name, ip)
	if !ok {
		return receiver, false
	}
	return runtime.VMValueOfResult(value), true
}

// CompiledSetField writes a field whose site the VM has already resolved.
func (vm *VM) CompiledSetField(receiver, value runtime.VMValue, name string, mode int64, ip int) (runtime.VMValue, bool) {
	instance, ok := receiver.Boxed.(*runtime.Instance)
	sites := vm.fieldWriteSites
	if !ok || receiver.Kind != runtime.VMKindBoxed || sites == nil {
		return value, false
	}
	site := &sites[ip&(fieldWriteSiteSize-1)]
	if site.ip != ip || instance.Class != site.class || instance.Frozen || site.class.Module != vm.moduleName || site.name != name || instance.LockedFields != nil && instance.LockedFields[name] {
		return value, false
	}
	// Later comparisons of the same text then end at its address.
	site.name = name
	field := site.field
	boxed := value.ToValue()
	if field.declared != "" && !(value.Kind == runtime.VMKindSmallInt && field.spec.kind == vmTypeInt) {
		if kind, proven := setFieldProvenKind(mode); !(proven && kind == field.spec.kind) && !primitiveFieldMatch(field.spec.kind, boxed) {
			if value.Kind == runtime.VMKindSmallInt && field.spec.kind != vmTypeAny {
				return value, false
			}
			if _, ok := vm.fieldWriteMismatch(instance, name, boxed); !ok {
				return value, false
			}
		}
	}
	locked := vm.lockProgramWrite()
	if !instance.SetSlot(site.shape, site.slot, boxed) {
		instance.SetField(name, boxed)
	}
	runtime.UnlockProgramWrite(locked)
	return value, true
}

func (vm *VM) CompiledIndex(left, index runtime.VMValue) (runtime.VMValue, bool) {
	if left.Kind != runtime.VMKindBoxed {
		return left, false
	}
	switch container := left.Boxed.(type) {
	case *runtime.List:
		i := index.I64
		if index.Kind != runtime.VMKindSmallInt {
			return left, false
		}
		if i < 0 {
			i += int64(container.Len())
		}
		element, ok := container.At(int(i))
		if !ok {
			return left, false
		}
		return runtime.VMValueOfResult(element), true
	case runtime.Dict:
		if key, ok := vmStringArg(index); ok {
			entry, found := container.GetStringEntry(key)
			if !found {
				return runtime.VMValueNull, true
			}
			return runtime.VMValueOfResult(entry.Value), true
		}
		entry, found := native.LookupDictEntry(container, index.ToValue())
		if !found {
			return runtime.VMValueNull, true
		}
		return runtime.VMValueOfResult(entry.Value), true
	case runtime.String:
		if index.Kind != runtime.VMKindSmallInt {
			return left, false
		}
		info := runtime.StringRuneInfo(container.Value)
		i, n := index.I64, int64(info.RuneCount(container.Value))
		if i < 0 {
			i += n
		}
		if uint64(i) >= uint64(n) {
			return left, false
		}
		return runtime.VMValueOfResult(info.RuneValueAt(container.Value, int(i))), true
	}
	return left, false
}

func (vm *VM) CompiledSetIndex(left, index, value runtime.VMValue) bool {
	if left.Kind != runtime.VMKindBoxed {
		return false
	}
	boxed := value.ToValue()
	switch container := left.Boxed.(type) {
	case *runtime.List:
		i := index.I64
		if index.Kind != runtime.VMKindSmallInt || container.Frozen {
			return false
		}
		n := int64(container.Len())
		if i < 0 {
			i += n
		}
		if uint64(i) >= uint64(n) || len(runtime.CollectionElementTypes(container)) > 0 && !vm.collectionWriteMatches(container, 0, boxed) {
			return false
		}
		if !container.Held() && !runtime.AsyncActive() {
			container.Elements[i] = boxed
			return true
		}
		locked := vm.lockProgramWrite()
		stored := container.SetAt(int(i), boxed)
		runtime.UnlockProgramWrite(locked)
		return stored
	case runtime.Dict:
		if container.Frozen {
			return false
		}
		key := index.ToValue()
		if vm.vmCheckDictWriteTags(container, key, boxed) != nil {
			return false
		}
		stored, err := storeKeyFor(key)
		if err != nil {
			return false
		}
		locked := vm.lockProgramWrite()
		container.PutEntry(stored, runtime.DictEntry{Key: key, Value: boxed})
		runtime.UnlockProgramWrite(locked)
		return true
	}
	return false
}

// CompiledAppend is list.push(value) on a variable's list.
func (vm *VM) CompiledAppend(target, value runtime.VMValue) bool {
	list, ok := target.Boxed.(*runtime.List)
	if !ok || target.Kind != runtime.VMKindBoxed || list.Frozen {
		return false
	}
	boxed := value.ToValue()
	if len(runtime.CollectionElementTypes(list)) > 0 && !vm.collectionWriteMatches(list, 0, boxed) {
		return false
	}
	locked := vm.lockProgramWrite()
	list.Append(boxed)
	runtime.UnlockProgramWrite(locked)
	return true
}

// CompiledAppendText adds the text constant at index to the string in slot, which then holds a buffer.
func (vm *VM) CompiledAppendText(slot *runtime.VMValue, index int64) bool {
	if slot.Kind != runtime.VMKindBoxed {
		return false
	}
	added := vm.constantValue(index).(runtime.String).Value
	switch held := slot.Boxed.(type) {
	case *runtime.StringAccumulator:
		held.B.WriteString(added)
	case runtime.String:
		if held.Value == "" {
			*slot = vm.CompiledConstant(index)
			return true
		}
		text := &strings.Builder{}
		text.Grow(len(held.Value) + len(added) + 256)
		text.WriteString(held.Value)
		text.WriteString(added)
		*slot = runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: &runtime.StringAccumulator{B: text}}
	default:
		return false
	}
	return true
}

func (vm *VM) CompiledAppendGlobal(slot int, index int64) bool {
	if vm.bridgeActive.Load() || !vm.CompiledAppendText(&vm.curGlobals[slot], index) {
		return false
	}
	vm.globalsStamp = 0
	vm.markGlobalWritten(slot)
	return true
}

func (vm *VM) CompiledConcat(left, right runtime.VMValue) (runtime.VMValue, bool) {
	if left.Kind != runtime.VMKindBoxed || right.Kind != runtime.VMKindBoxed {
		return left, false
	}
	l, lok := left.Boxed.(runtime.String)
	r, rok := right.Boxed.(runtime.String)
	if !lok || !rok {
		return left, false
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: vm.strAppend.Concat(l.Value, r.Value)}}, true
}

func (vm *VM) CompiledPrimMethod(id int64, receiver runtime.VMValue, args []runtime.VMValue) (runtime.VMValue, bool) {
	if receiver.Kind != runtime.VMKindBoxed {
		return receiver, false
	}
	result, ok := vm.primMethodFast(id, receiver.Boxed, args)
	if list, isList := receiver.Boxed.(*runtime.List); !ok && isList && id == primMethodGet && args[0].Kind == runtime.VMKindSmallInt && args[0].I64 >= 0 {
		var element runtime.Value
		if element, ok = list.At(int(args[0].I64)); ok {
			result = runtime.VMValueOfResult(element)
		}
	}
	if ok {
		vm.dropLiteralMarks()
	}
	return result, ok
}

// dropLiteralMarks ends the marks of a call that compiled code has made, before another call takes them for its own.
func (vm *VM) dropLiteralMarks() {
	if vm.pendingLiteralArgs != nil {
		vm.pendingLiteralArgs = nil
	}
}

func CompiledList(values []runtime.VMValue) runtime.VMValue {
	elements := make([]runtime.Value, len(values))
	for i, value := range values {
		elements[i] = value.ToValue()
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: &runtime.List{Elements: elements}}
}

// CompiledRange starts a loop over a range of ints.
func CompiledRange(start, end, step runtime.VMValue, exclusive bool) (runtime.VMValue, bool) {
	if start.Kind != runtime.VMKindSmallInt || end.Kind != runtime.VMKindSmallInt || step.Kind != runtime.VMKindSmallInt || step.I64 == 0 {
		return start, false
	}
	holder := &struct {
		iter  iteratorValue
		state rangeIterator
	}{state: rangeIterator{small: true, cur: start.I64, endSmall: end.I64, stepSmall: step.I64, exclusive: exclusive}}
	holder.iter.rangeIter = &holder.state
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: &holder.iter}, true
}

// CompiledNext advances a loop over a list, a range or other stored values.
func CompiledNext(iterator runtime.VMValue) (value runtime.VMValue, more, ok bool) {
	iter, isIter := iterator.Boxed.(*iteratorValue)
	if !isIter || iterator.Kind != runtime.VMKindBoxed || iter.generator != nil || iter.userIter != nil || iter.rangeIter != nil && !iter.rangeIter.small {
		return iterator, false, false
	}
	if iter.rangeIter != nil {
		i, more := iter.rangeIter.advance()
		return runtime.VMValueSmallInt(i), more, true
	}
	next, more, err := iter.next(nil)
	if err != nil {
		return iterator, false, false
	}
	return runtime.VMValueOfResult(next), more, true
}

// CompiledIdle reports whether closing the loop over iterator does nothing.
func CompiledIdle(iterator runtime.VMValue) bool {
	iter, ok := iterator.Boxed.(*iteratorValue)
	return !ok || iterator.Kind != runtime.VMKindBoxed || iter.generator == nil && !iter.ownsCursor
}

// CompiledLoopSource reports whether value is a source that the VM has to hand to its loop.
func CompiledLoopSource(value runtime.VMValue) bool {
	_, ok := value.Boxed.(*loopSource)
	return ok && value.Kind == runtime.VMKindBoxed
}

// CompiledIter starts a loop over stored values.
func (vm *VM) CompiledIter(value runtime.VMValue) (runtime.VMValue, bool) {
	if value.Kind != runtime.VMKindBoxed {
		return value, false
	}
	switch value.Boxed.(type) {
	case *runtime.List, runtime.Dict, runtime.Set, runtime.String, runtime.Range:
		iter, err := vm.iteratorFor(Instruction{}, value.Boxed)
		if err != nil {
			return value, false
		}
		return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: iter}, true
	}
	return value, false
}

func isNumber(value runtime.VMValue) bool {
	switch value.Kind {
	case runtime.VMKindSmallInt, runtime.VMKindFloat:
		return true
	case runtime.VMKindBoxed:
		switch value.Boxed.(type) {
		case runtime.Decimal, runtime.Int:
			return true
		}
	}
	return false
}

// CompiledArith is op on two numbers, or + on two strings.
func (vm *VM) CompiledArith(op Op, left, right runtime.VMValue) (runtime.VMValue, bool) {
	if left.Kind == runtime.VMKindSmallInt && right.Kind == runtime.VMKindSmallInt {
		switch op {
		case OpAdd:
			if sum := left.I64 + right.I64; (left.I64^sum)&(right.I64^sum) >= 0 {
				return runtime.VMValueSmallInt(sum), true
			}
		case OpSub:
			if difference := left.I64 - right.I64; (left.I64^right.I64)&(left.I64^difference) >= 0 {
				return runtime.VMValueSmallInt(difference), true
			}
		case OpMul:
			if product, ok := runtime.MulInt64(left.I64, right.I64); ok {
				return runtime.VMValueSmallInt(product), true
			}
		}
	}
	if !isNumber(left) || !isNumber(right) {
		if op == OpAdd {
			return vm.CompiledConcat(left, right)
		}
		return left, false
	}
	depth := len(vm.stack)
	if err := vm.binaryNumericValues(Instruction{Op: op}, left.ToValue(), right.ToValue()); err != nil {
		vm.truncateStack(depth)
		return left, false
	}
	return vm.CompiledPop(), true
}

// CompiledCompare orders two numbers.
func CompiledCompare(left, right runtime.VMValue) (order int, ok bool) {
	if !isNumber(left) || !isNumber(right) {
		return 0, false
	}
	order, err := native.NumericCompare(left.ToValue(), right.ToValue())
	return order, err == nil
}

// CompiledText is how a simple value appears in text.
func CompiledText(value runtime.VMValue) (runtime.VMValue, bool) {
	if value.Kind == runtime.VMKindBoxed {
		switch value.Boxed.(type) {
		case runtime.String:
			return value, true
		case runtime.Int, runtime.Decimal:
		default:
			return value, false
		}
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: runtime.String{Value: value.ToValue().Inspect()}}, true
}

func (vm *VM) CompiledDict(operands []int64, values []runtime.VMValue) runtime.VMValue {
	dict := runtime.NewDictHint(len(values))
	for i, value := range values {
		dict.AppendDistinctEntry(vm.constantValue(operands[2+2*i]).(runtime.String).Value, runtime.DictEntry{Key: vm.constantValue(operands[1+2*i]), Value: value.ToValue()})
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: dict}
}

// CompiledNative calls a pure native function that the VM has already looked up.
func (vm *VM) CompiledNative(name int64, values []runtime.VMValue) (runtime.VMValue, bool) {
	if int(name) >= len(vm.nativeCache) || native.PatchGeneration() != vm.nativeCacheGen {
		return runtime.VMValueNull, false
	}
	fn := vm.nativeCache[name]
	if fn == nil {
		return runtime.VMValueNull, false
	}
	args := vm.takeCallArgsBuffer(len(values))
	for i, value := range values {
		args[i] = value.ToValue()
	}
	result, err := fn(args)
	vm.releaseCallArgsBuffer(args)
	if err != nil {
		return runtime.VMValueNull, false
	}
	return runtime.VMValueOfResult(result), true
}

// CompiledReceiver reports whether a method can be called directly on value.
func CompiledReceiver(value runtime.VMValue) bool {
	instance, ok := value.Boxed.(*runtime.Instance)
	return ok && value.Kind == runtime.VMKindBoxed && !instance.HasTypeBindings() && !runtime.MethodPatchesActive()
}

// CompiledMethod returns the function that calling a method of value runs, or -1.
func (vm *VM) CompiledMethod(value runtime.VMValue, name string, nameIndex int64, argc, ip int, literals bool) int64 {
	instance, ok := value.Boxed.(*runtime.Instance)
	if !ok || value.Kind != runtime.VMKindBoxed || instance.Class == nil || instance.Class.Module != vm.moduleName || !vm.decoratorsApplied || instance.HasTypeBindings() || runtime.MethodPatchesActive() {
		return -1
	}
	if vm.methodSites == nil {
		vm.methodSites = new(methodSiteCache)
	}
	site := &vm.methodSites[ip&(methodSiteCacheSize-1)]
	if site.ip != ip || site.class != instance.Class || site.argc != argc || site.name != name {
		vm.fillMethodSite(site, instance, ip, name, nameIndex, argc)
	}
	if site.index < 0 || literals && !site.literalSafe || site.exact && vm.curMod.Chunk.Functions[site.index].paramWiden != nil {
		return -1
	}
	if len(vm.decoratedFuncs) > 0 {
		if _, decorated := vm.decoratedFuncs[site.index]; decorated {
			return -1
		}
	}
	return site.index
}

// CompiledDeclared reports whether a class of this module has been declared yet.
func (vm *VM) CompiledDeclared(class int64) bool { return vm.classDeclaredError(class) == nil }

// CompiledNew makes an instance with its fields at their defaults, for a class whose construction the VM has planned; constructor is -1 when it has none.
func (vm *VM) CompiledNew(class, constructor int64) (runtime.VMValue, bool) {
	if vm.pendingTypeBindings != nil || vm.chosenOverload != 0 || vm.classDeclaredError(class) != nil || !vm.decoratorsApplied {
		return runtime.VMValueNull, false
	}
	if len(vm.decoratedClasses) > 0 {
		if _, decorated := vm.decoratedClass(class); decorated {
			return runtime.VMValueNull, false
		}
	}
	plan := vm.constructPlanFor(class)
	if plan.slotTemplate == nil || plan.class == nil || !plan.abstractKnown || plan.abstract || plan.extendsError || plan.foreignRoot != nil || constructor >= 0 && (plan.ctor != constructor || vm.decoratedFunction(constructor)) {
		return runtime.VMValueNull, false
	}
	instance := runtime.NewShapedInstance(plan.class, plan.shape)
	runtime.ResolveInheritedTypeBindings(instance)
	if instance.HasTypeBindings() {
		return runtime.VMValueNull, false
	}
	instance.InitSlots(plan.slotTemplate)
	for _, k := range plan.slotContainers {
		instance.InitSlot(k, copyFieldTemplate(plan.slotTemplate[k]))
	}
	return runtime.VMValue{Kind: runtime.VMKindBoxed, Boxed: instance}, true
}

func (vm *VM) decoratedFunction(index int64) bool {
	if len(vm.decoratedFuncs) == 0 {
		return false
	}
	_, decorated := vm.decoratedFuncs[index]
	return decorated
}

// CompiledBuilt does what remains once an instance's constructor has returned.
func (vm *VM) CompiledBuilt(class int64, value runtime.VMValue) {
	instance := value.Boxed.(*runtime.Instance)
	plan := vm.constructPlanFor(class)
	if plan.destructible {
		vm.lifetime.Track(instance)
	}
	if plan.freezes {
		instance.Frozen = true
	}
	instance.LockFields(instance.Class.SetOnceFields)
}

// CompiledParent reports whether class's constructor can be run directly as the parent of value's.
func (vm *VM) CompiledParent(value runtime.VMValue, class, constructor int64, implicit bool) bool {
	instance, ok := value.Boxed.(*runtime.Instance)
	return ok && value.Kind == runtime.VMKindBoxed && !instance.HasTypeBindings() && !(implicit && skipImplicitParentCall(instance)) &&
		vm.constructPlanFor(class).ctor == constructor && !vm.decoratedFunction(constructor)
}

// CompiledParentBuilt does what remains once a parent's constructor has returned.
func (vm *VM) CompiledParentBuilt(class int64, value runtime.VMValue) {
	instance := value.Boxed.(*runtime.Instance)
	instance.LockFields(vm.setOnceOf(&vm.curMod.Chunk.Classes[class], instance))
}

// CompiledParam reports whether value has the declared type of a parameter as it is.
func (vm *VM) CompiledParam(fn, param int, value runtime.VMValue) bool {
	memo, site, typ := vm.checks(), paramCheck.site(fn, param), exactType(value)
	if memo.find(site, typ) != nil && !vm.canonicalNames {
		return true
	}
	if CompiledPending(value) {
		return true
	}
	function := &vm.curMod.Chunk.Functions[fn]
	if value.Kind == runtime.VMKindSmallInt && paramWidenAt(function, param) != "" {
		return false
	}
	var spec vmTypeSpec
	if param < len(function.paramTypeSpecs) && function.paramTypeSpecs[param].raw != "" {
		spec = function.paramTypeSpecs[param]
	} else {
		spec = vm.typeSpec(function.ParamTypes[param])
	}
	if spec.ref != nil && value.Kind == runtime.VMKindBoxed {
		if declared := runtime.CollectionDeclaredType(value.Boxed); declared != nil && runtime.CollectionTypeAccepts(declared, spec.ref) {
			memo.keep(site, typ, "", true)
			return true
		}
	}
	if !vm.matchVMValueToTypeSpecWith(nil, nil, value, spec) {
		return false
	}
	if typ != nil && !vm.canonicalNames && fitsByType(value, &spec) {
		memo.keep(site, typ, "", true)
	}
	return true
}

// CompiledReturn reports whether a function may return value as it is.
func (vm *VM) CompiledReturn(fn int, value runtime.VMValue) bool {
	meta := vm.curMod.Chunk.Functions[fn].frameMeta
	if meta == nil {
		return true
	}
	memo, site, typ := vm.checks(), returnCheck.site(fn, 0), exactType(value)
	if memo.find(site, typ) != nil && !vm.canonicalNames {
		return true
	}
	if meta.returnWiden != "" && value.Kind == runtime.VMKindSmallInt {
		return false
	}
	if meta.returnSpec == nil {
		return true
	}
	if !vm.matchVMValueToTypeSpecWith(meta.typeParams, nil, value, *meta.returnSpec) || !vm.bindVMCollection(value, *meta.returnSpec, meta.typeParams, nil) {
		return false
	}
	if typ != nil && !vm.canonicalNames && fitsByType(value, meta.returnSpec) {
		memo.keep(site, typ, "", true)
	}
	return true
}

// CompiledBind gives collections passed to a function the element types that its parameters declare.
func (vm *VM) CompiledBind(fn int, values []runtime.VMValue) bool {
	typed := true
	for _, param := range vm.collectionParams(fn) {
		if value := values[param]; value.Kind != runtime.VMKindBoxed || !runtime.HasCollectionType(value.Boxed) {
			typed = false
			break
		}
	}
	if typed {
		return true
	}
	return vm.bindCollections(&vm.curMod.Chunk.Functions[fn], nil, func(param int) (runtime.Value, error) { return values[param].ToValue(), nil }) == nil
}

// CompiledFloatMod repeats the VM's expression, which some processors round once and not twice.
func CompiledFloatMod(l, r float64) float64 { return l - math.Floor(l/r)*r }

// CompiledPending reports whether the caller left out an argument whose default the function computes.
func CompiledPending(value runtime.VMValue) bool {
	return value.Kind == runtime.VMKindBoxed && isPendingDefault(value.Boxed)
}

// CompiledUnpack returns the elements of the list that a loop variable holds, when there are n.
func CompiledUnpack(value runtime.VMValue, n int) ([]runtime.Value, bool) {
	list, ok := value.Boxed.(*runtime.List)
	if !ok || value.Kind != runtime.VMKindBoxed {
		return nil, false
	}
	items := list.Items()
	return items, len(items) == n
}
