package bytecode

import (
	"errors"
	"os"
)

// stepEverything runs all code one instruction at a time, to test the step that natively compiled code relies on.
var stepEverything = os.Getenv("GEBLANG_STEP") != ""

// opStop never appears in a chunk; it fills the code around the instruction that the test mode runs.
const opStop Op = 255

var errStopped = errors.New("stopped after one instruction")

func (vm *VM) dispatch(instructions []Instruction, inlineExitDepth int) error {
	native := vm.nativeState()
	code := native.takeBuffer(len(instructions))
	defer func() { native.stepBuffers = append(native.stepBuffers, code) }()
	for ip := vm.runEntryIP; ip < len(instructions); {
		code[ip] = instructions[ip]
		native.steps++
		next, err := vm.step(code, ip, inlineExitDepth)
		code[ip] = Instruction{Op: opStop}
		if err != nil || next < 0 {
			return err
		}
		ip = next
	}
	return nil
}

// takeStepBuffer returns code at least as long as the VM's in which every instruction stops.
func (vm *VM) takeStepBuffer() []Instruction {
	size := len(vm.curMod.Chunk.Instructions)
	if meta := vm.curMod.Chunk.sharedMeta; meta != nil && meta.compiled != nil {
		if kept, _ := meta.compiled.stepBuffers.Get().(*[]Instruction); kept != nil && len(*kept) >= size {
			return *kept
		}
	}
	return stoppingCode(size + 2) // a wrapper VM runs two instructions more
}

func stoppingCode(size int) []Instruction {
	code := make([]Instruction, size)
	for i := range code {
		code[i].Op = opStop
	}
	return code
}

// takeBuffer is for the test mode, where the runs of one VM nest.
func (native *nativeState) takeBuffer(size int) []Instruction {
	if n := len(native.stepBuffers); n > 0 {
		code := native.stepBuffers[n-1]
		native.stepBuffers = native.stepBuffers[:n-1]
		if len(code) == size {
			return code
		}
	}
	return stoppingCode(size)
}

func (vm *VM) keepStepBuffer(code []Instruction) {
	if meta := vm.curMod.Chunk.sharedMeta; meta != nil && meta.compiled != nil {
		meta.compiled.stepBuffers.Put(&code)
	}
}

// step runs the instruction at ip and returns the position to go on from, or -1 when the run is over. An instruction that goes backwards, to a loop or an earlier function, is followed until it leaves the code before ip.
func (vm *VM) step(instructions []Instruction, ip, inlineExitDepth int) (int, error) {
	vm.runEntryIP, vm.stopIP = ip, -1
	err := vm.dispatchLoop(instructions[:ip+1], inlineExitDepth)
	if err == errStopped {
		err = nil
	}
	next := vm.stopIP
	// A step that is still running must not take this position for its own.
	vm.stopIP = -1
	return next, err
}
