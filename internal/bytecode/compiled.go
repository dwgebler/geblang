package bytecode

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"maps"
	"math"
	"sync"
	"sync/atomic"

	"geblang/internal/profiling"
	"geblang/internal/runtime"
)

// CompiledUnit is the Go form of one function, or of a module's top level. Run continues from an entry and returns the position the VM goes on from, or CompiledDeclined when it changed nothing.
type CompiledUnit struct {
	Name    string
	Run     func(vm *VM, entry int) int
	Entries []int
}

// CompiledDeclined means a value or the state of the VM did not suit the compiled code.
const CompiledDeclined = -1

// CompiledEntry runs one function of a chunk on its arguments, captured variables first. When ok is false, the VM's native state holds the error or the result of another type; with neither, nothing ran and the VM has to call the function.
type CompiledEntry func(vm *VM, d int, args []runtime.VMValue) (result runtime.VMValue, ok bool)

type compiledProgram struct {
	number  int32
	units   []CompiledUnit
	entries map[int]CompiledEntry
}

// compiledPrograms is written only by the init functions of generated code.
var compiledPrograms map[[32]byte]compiledProgram

// RegisterCompiled adds compiled code for the chunk with this CodeKey, which may come in parts; entries is by function, and number is in the names of the chunk's Go functions.
func RegisterCompiled(number int32, key [32]byte, units []CompiledUnit, entries map[int]CompiledEntry) {
	if compiledPrograms == nil {
		compiledPrograms = map[[32]byte]compiledProgram{}
	}
	program := compiledPrograms[key]
	program.number = number
	program.units = append(program.units, units...)
	if program.entries == nil {
		program.entries = entries
	} else {
		maps.Copy(program.entries, entries)
	}
	compiledPrograms[key] = program
}

// CodeKey identifies everything in the chunk that compiled code depends on.
func (c *Chunk) CodeKey() [32]byte {
	h := &keyHash{Hash: sha256.New()}
	h.int(int64(len(c.Instructions)))
	for i := range c.Instructions {
		instruction := &c.Instructions[i]
		h.int(int64(instruction.Op)<<1 | boolBit(instruction.Discard))
		h.int(int64(len(instruction.Operands)))
		for _, operand := range instruction.Operands {
			h.int(operand)
		}
	}
	for _, constant := range c.Constants {
		switch v := constant.(type) {
		case runtime.SmallInt:
			h.text("i")
			h.int(v.Value)
		case runtime.Float:
			h.text("f")
			h.int(int64(math.Float64bits(v.Value)))
		case runtime.Bool:
			h.text("b")
			h.int(boolBit(v.Value))
		case runtime.String:
			h.text("s" + v.Value)
		default:
			h.text(fmt.Sprintf("%T", constant))
		}
	}
	for i := range c.Functions {
		f := &c.Functions[i]
		h.text(f.Name)
		h.int(f.Entry)
		h.int(f.ParameterEntry)
		h.int(f.LocalCount)
		h.int(f.UpvalueCount)
		h.int(boolBit(f.Async)<<3 | boolBit(f.IsGenerator)<<2 | boolBit(f.Variadic)<<1 | boolBit(f.SharesParentFrame))
		h.int(int64(len(f.Decorators)))
		h.int(int64(len(f.ParamTypes)))
		for _, typ := range f.ParamTypes {
			h.text(typ)
		}
		h.text(f.ReturnCheckType)
	}
	h.flush()
	return [32]byte(h.Sum(nil))
}

type keyHash struct {
	hash.Hash
	pending []byte
}

func (h *keyHash) int(v int64) {
	h.pending = binary.LittleEndian.AppendUint64(h.pending, uint64(v))
	if len(h.pending) > 4096 {
		h.flush()
	}
}

func (h *keyHash) text(s string) {
	h.int(int64(len(s)))
	h.pending = append(h.pending, s...)
}

func (h *keyHash) flush() {
	_, _ = h.Write(h.pending)
	h.pending = h.pending[:0]
}

func boolBit(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// opCompiled replaces the instruction where compiled code can be entered, once the chunk is linked. It is never saved.
const opCompiled Op = 254

type compiledChunk struct {
	number  int32
	units   []CompiledUnit
	entries []CompiledEntry // by function; nil for those that only the VM can call
	// replaced holds the instructions whose place opCompiled took; its last operand is the index here.
	replaced    []Instruction
	checks      *checkMemo
	sites       siteTable
	functions   []atomic.Uint32 // what entryFor found out about each function
	stepBuffers sync.Pool
}

func linkCompiled(chunk Chunk) *compiledChunk {
	if compiledPrograms == nil {
		return nil
	}
	program := compiledPrograms[chunk.CodeKey()]
	units := program.units
	if len(units) == 0 && len(program.entries) == 0 {
		return nil
	}
	entries := make([]CompiledEntry, len(chunk.Functions))
	for fn, entry := range program.entries {
		entries[fn] = entry
	}
	count := 0
	for _, unit := range units {
		count += len(unit.Entries)
	}
	replaced := make([]Instruction, 0, count)
	for u, unit := range units {
		for entry, ip := range unit.Entries {
			code := &chunk.Instructions[ip]
			if code.Op == opCompiled {
				continue
			}
			replaced = append(replaced, *code)
			code.Op, code.Operands = opCompiled, []int64{int64(u), int64(entry), int64(len(replaced) - 1)}
		}
	}
	return &compiledChunk{number: program.number, units: units, entries: entries, replaced: replaced, checks: newCheckMemo(len(chunk.Functions)),
		sites: newSiteTable(len(chunk.Instructions)), functions: make([]atomic.Uint32, len(chunk.Functions))}
}

// at returns the instruction at ip as the compiler wrote it.
func (c *Chunk) at(ip int) *Instruction {
	instruction := &c.Instructions[ip]
	if instruction.Op == opCompiled {
		return &c.sharedMeta.compiled.replaced[instruction.Operands[2]]
	}
	return instruction
}

// compiledRecord counts how a unit fares on this VM.
type compiledRecord struct {
	runs, misses uint32
}

// nativeState is what a VM needs for compiled code and for single steps.
type nativeState struct {
	records     []compiledRecord
	stepBuffers [][]Instruction
	passed      []runtime.VMValue // the arguments of the calls under way, innermost last
	steps       int
	err         error
	// odd marks a call whose result, oddValue, has another type than its Go form returns.
	odd      bool
	oddValue runtime.VMValue
	family   *compiledFamily
	kept     *compiledFamily // the workers of the last run that this VM was the root of
	marks    []vmMark        // where compiled code and this VM's frames meet, outermost first
	joining  bool            // compiled code itself is at work on an error's trace
}

func (vm *VM) nativeState() *nativeState {
	if vm.native == nil {
		vm.native = &nativeState{}
	}
	return vm.native
}

const compiledTrial = 256

func (r *compiledRecord) useful() bool {
	return r.misses < compiledTrial || r.misses <= r.runs/2
}

func (vm *VM) runCompiled(instruction *Instruction, ip int) (int, error) {
	compiled := vm.chunk.sharedMeta.compiled
	u := int(instruction.Operands[0])
	native := vm.nativeState()
	if len(native.records) != len(compiled.units) {
		native.records = make([]compiledRecord, len(compiled.units))
	}
	record := &native.records[u]
	if record.useful() && !profiling.Active.Load() {
		record.runs++
		if next := compiled.units[u].Run(vm, int(instruction.Operands[1])); next != CompiledDeclined {
			switch next {
			case CompiledFailed:
				err := native.err
				native.err = nil
				return 0, err
			case CompiledEnded:
				return 0, errRunEnded
			}
			if code := vm.curMod.Chunk.Instructions; next >= len(code) || code[next].Op != opCompiled {
				return next - 1, nil
			}
			ip = next
		}
		record.misses++
	}
	next, err := vm.runOne(ip)
	if err != nil {
		return 0, err
	}
	if next < 0 {
		return 0, errRunEnded
	}
	return next - 1, nil
}

// The methods below serve generated code.

// CompiledLocals returns the current frame's first n locals, or nil when a function's frame has fewer.
func (vm *VM) CompiledLocals(n int) []runtime.VMValue {
	if end := vm.currentFrameBP + n; end > len(vm.localsStack) {
		if len(vm.frames) > 0 {
			return nil
		}
		vm.ensureLocalsStack(end)
	}
	return vm.localsStack[vm.currentFrameBP : vm.currentFrameBP+n]
}

// CompiledFrame returns the locals from the current frame's first.
func (vm *VM) CompiledFrame() []runtime.VMValue { return vm.localsStack[vm.currentFrameBP:] }

// CompiledGlobals returns the module's first n globals, or nil when it has fewer.
func (vm *VM) CompiledGlobals(n int) []runtime.VMValue {
	if n > len(vm.curGlobals) {
		return nil
	}
	return vm.curGlobals[:n]
}

// CompiledShared reports whether another goroutine may use this VM's globals.
func (vm *VM) CompiledShared() bool { return vm.bridgeActive.Load() }

func (vm *VM) CompiledStoreGlobal(slot int, value runtime.VMValue) {
	if vm.bridgeActive.Load() {
		// The checks before every store leave setGlobalVM no reason to fail.
		_ = vm.setGlobalVM(int64(slot), value)
		return
	}
	vm.curGlobals[slot] = value
	vm.globalsStamp = 0
	vm.markGlobalWritten(slot)
}

func (vm *VM) CompiledPush(value runtime.VMValue) { vm.pushVM(value) }

func (vm *VM) CompiledPop() runtime.VMValue {
	value := vm.stack[len(vm.stack)-1]
	vm.truncateStack(len(vm.stack) - 1)
	return value
}

func (vm *VM) CompiledConstant(index int64) runtime.VMValue {
	return runtime.VMValueOfResult(vm.constantValue(index))
}

// CompiledPlain reports whether a slot holds the variable's value itself, not a cell or other stand-in, and is set.
func CompiledPlain(value runtime.VMValue) bool {
	if value.Kind != runtime.VMKindBoxed {
		return value.Kind != runtime.VMKindUnset
	}
	return plainBoxed(value.Boxed)
}

// CompiledReplaceable reports whether storing to a slot only replaces what it holds.
func CompiledReplaceable(value runtime.VMValue) bool {
	if value.Kind != runtime.VMKindBoxed || plainBoxed(value.Boxed) {
		return true
	}
	_, text := value.Boxed.(*runtime.StringAccumulator)
	return text
}

func plainBoxed(value runtime.Value) bool {
	switch value.(type) {
	case runtime.String, *runtime.Instance, *runtime.List, runtime.Dict, runtime.Int, runtime.Decimal:
		return true
	case *runtime.BytecodeCell, *runtime.StringAccumulator, *runtime.SharedVar, *runtime.ImportedVar, *runtime.LazyCopy, runtime.DeletedVariable, runtime.PendingFunction:
		return false
	}
	return true
}

// CompiledIsString reports whether value is a string.
func CompiledIsString(value runtime.VMValue) bool {
	_, ok := value.Boxed.(runtime.String)
	return ok && value.Kind == runtime.VMKindBoxed
}

// CompiledEqual compares two values of the same simple kind; ok is false for any others.
func CompiledEqual(a, b runtime.VMValue) (equal, ok bool) {
	aNull, bNull := a.IsNull(), b.IsNull()
	if aNull || bNull {
		return aNull && bNull, true
	}
	if a.Kind != b.Kind {
		return false, false
	}
	switch a.Kind {
	case runtime.VMKindSmallInt, runtime.VMKindBool:
		return a.I64 == b.I64, true
	case runtime.VMKindBoxed:
		left, lok := a.Boxed.(runtime.String)
		right, rok := b.Boxed.(runtime.String)
		return left.Value == right.Value, lok && rok
	}
	return false, false
}

// CompiledCallBudget returns how many frames compiled calls may add, or 0 when calls must go through the VM.
func (vm *VM) CompiledCallBudget() int {
	if vm.forwardThis != nil || vm.frameLabels != nil || len(vm.pendingTypeBindings) > 0 || vm.pendingCallTypeArgs != nil || vm.pendingLiteralArgs != nil || runtime.MethodPatchesActive() {
		return 0
	}
	return int(vm.maxCallDepth.Load()) - vm.callDepth()
}

// DirectCall reports whether compiled code may call function index without a VM frame.
func (c *Chunk) DirectCall(index int64) (direct, constructor bool) {
	if index < 0 || int(index) >= len(c.Functions) {
		return false, false
	}
	f := c.Functions[index]
	constructor = compiledConstructorName(f.Name)
	return len(f.TypeParameters) == 0 && len(f.OuterTypeParameters) == 0 && !f.IsGenerator && !f.Async && !f.SharesParentFrame && !f.Variadic &&
		f.DefaultOwner == "" && len(f.Decorators) == 0 && !f.SourceOrderDecorated &&
		slotsInOrder(f.ParamSlots) && len(f.ParamTypes) == len(f.ParamSlots), constructor
}

func slotsInOrder(slots []int64) bool {
	for i, slot := range slots {
		if int(slot) != i {
			return false
		}
	}
	return true
}

// JumpTarget returns where the instruction may continue other than at the next one.
func (i *Instruction) JumpTarget() (int, bool) {
	switch i.Op {
	case OpJump, OpJumpIfFalse, OpIterNext, OpPushExceptionHandler,
		OpJumpIfNotLessInt, OpJumpIfNotLessEqualInt, OpJumpIfNotGreaterInt,
		OpJumpIfNotGreaterEqualInt, OpJumpIfNotEqualInt, OpJumpIfEqualInt,
		OpNullCoalesce, OpOptionalChain, OpJumpIfArgPresent,
		OpJumpIfModNotZero, OpJumpIfModZero, OpJumpIfLocalCmpIntConst, OpJumpIfLocalCmpIntGlobal, OpCatch:
		if len(i.Operands) > 0 && i.Operands[0] >= 0 {
			return int(i.Operands[0]), true
		}
	}
	return 0, false
}
