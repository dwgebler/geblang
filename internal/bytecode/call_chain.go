package bytecode

// callChain walks the VMs suspended on one goroutine, innermost first. A re-entered worker is on the chain once per entry, each time with that entry's caller.
type callChain struct {
	at    *VM
	hosts bool
	// used counts, per re-entered worker, the entries already walked.
	used []usedEntries
}

type usedEntries struct {
	vm    *VM
	count int
}

// callChainFrom starts at vm and follows every synchronous call.
func callChainFrom(vm *VM) callChain {
	countChainWalk()
	return callChain{at: vm}
}

// hostChainFrom starts at vm and follows only links between hosted workers, not a wrapper VM's link to its launcher.
func hostChainFrom(vm *VM) callChain {
	countChainWalk()
	return callChain{at: vm, hosts: true}
}

func (c *callChain) next() {
	if host := c.at.reentryHost; host != nil && len(c.at.reentrySaved) == 0 {
		c.at = host
	} else {
		c.nextEntry()
	}
}

func (c *callChain) nextEntry() {
	vm := c.at
	if entries := vm.reentrySaved; len(entries) > 0 {
		if used := c.usedOf(vm); *used < len(entries) {
			*used++
			c.at = entries[len(entries)-*used].caller
			return
		}
	}
	if vm.reentryHost != nil || c.hosts {
		c.at = vm.reentryHost
		return
	}
	c.at = vm.wrapperHost
}

func (c *callChain) usedOf(vm *VM) *int {
	for i := range c.used {
		if c.used[i].vm == vm {
			return &c.used[i].count
		}
	}
	c.used = append(c.used, usedEntries{vm: vm})
	return &c.used[len(c.used)-1].count
}

// OnCallChain reports whether a call from vm into module must share variables with a VM already running it, here or where vm's task started.
func (vm *VM) OnCallChain(module string) bool {
	if host := vm.reentryHost; host != nil && host.moduleName == module {
		return true
	}
	if !vm.MayReachModule(module) {
		return false
	}
	_, _, found := vm.moduleHolder(module)
	return found
}

// ReentryWorker returns the nearest worker still active for module on caller's chain, entered once more for caller; nil when there is none. It walks the chain, so ask MayReach first.
func (caller *VM) ReentryWorker(module string) *VM {
	if caller == nil {
		return nil
	}
	for c := hostChainFrom(caller); c.at != nil; c.next() {
		if h := c.at; h.reentryActive && h.moduleName == module {
			h.IncReentryDepth(caller)
			return h
		}
	}
	return nil
}

// entrySite is the VM and line that re-entered vm, looking past callers that ran no code of their own.
func (vm *VM) entrySite() (*VM, int) {
	var buffer [4]usedEntries
	c := callChain{at: vm, used: buffer[:0]}
	for c.at != nil && *c.usedOf(c.at) < len(c.at.reentrySaved) {
		c.nextEntry()
		if c.at == nil {
			break
		}
		line, native := c.at.callSiteLine, c.at.hofCallLine
		if used := *c.usedOf(c.at); used > 0 {
			trace := &c.at.reentrySaved[len(c.at.reentrySaved)-used].trace
			line, native = trace.callLine, trace.hofLine
		}
		if line == 0 {
			line = native
		}
		if line != 0 {
			return c.at, line
		}
	}
	return vm, 0
}
