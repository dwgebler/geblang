package bytecode

// ModuleContext is the dispatch loop's view of a VM's module (chunk + class index); a VM never switches it (it always aliases vm.chunk), so it is a stable indirection, not a live module-switching handle.
type ModuleContext struct {
	Chunk      Chunk
	classIndex map[string]int
	overloads  *overloadTable
	expecting  constantSet
}

// constantSet marks constants of a chunk by index.
type constantSet []uint64

func (s constantSet) has(index int64) bool {
	word := index >> 6
	return word < int64(len(s)) && s[word]&(1<<(index&63)) != 0
}

// expectingCalls marks the method-name constants of the calls in ExpectedReturns.
func (c Chunk) expectingCalls() constantSet {
	if len(c.ExpectedReturns) == 0 {
		return nil
	}
	set := make(constantSet, len(c.Constants)/64+1)
	for index := range c.ExpectedReturns {
		if index >= 0 && index < int64(len(c.Constants)) {
			set[index>>6] |= 1 << (index & 63)
		}
	}
	return set
}
