package bytecode

// bodyExpectation is one call's claim on the async body it is about to start, held by the first VM of the calling goroutine.
type bodyExpectation struct {
	claimed bool
	// relay is a wrapper VM that passes the call on; the claim ends once it enters an ordinary body.
	relay *VM
}

func (e *bodyExpectation) over() bool { return e.relay != nil && len(e.relay.frames) > 0 }

// expectBody makes this goroutine run the body itself if the call vm makes next starts an async function.
func (vm *VM) expectBody() *bodyExpectation {
	e := &bodyExpectation{}
	vm.root().expected = e
	return e
}

// withdrawBody ends e if nothing has.
func (vm *VM) withdrawBody(e *bodyExpectation) {
	if root := vm.root(); root.expected == e {
		root.expected = nil
	}
}

func (vm *VM) takeExpectation() *bodyExpectation {
	root := vm.root()
	e := root.expected
	root.expected = nil
	return e
}

// claimTaskBody reports, once per expectBody, that the async body vm is about to start runs on this goroutine.
func (vm *VM) claimTaskBody() bool {
	e := vm.takeExpectation()
	if e == nil || e.over() {
		return false
	}
	e.claimed = true
	return true
}

// enterRun ends the expectation when vm starts an ordinary body, or hands it through a wrapper that only passes the call on.
func (vm *VM) enterRun() {
	root := vm.root()
	e := root.expected
	if !vm.relaysCall {
		if e != nil {
			root.expected = nil
		}
		return
	}
	vm.relaysCall = false
	if e == nil {
		return
	}
	if e.over() {
		root.expected = nil
		return
	}
	e.relay = vm
}

// holdExpectation sets the expectation aside while code that is not part of the call runs, until resumeExpectation.
func (vm *VM) holdExpectation() *bodyExpectation { return vm.takeExpectation() }

func (vm *VM) resumeExpectation(held *bodyExpectation) {
	if held != nil {
		vm.root().expected = held
	}
}
