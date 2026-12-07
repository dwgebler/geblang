package bytecode

import (
	"strings"
	"sync"

	"geblang/internal/runtime"
)

// chunkSharedMeta is created once per compiled/decoded chunk and shared
// by every VM bound to a copy of that chunk: the prepared (memoised)
// function metadata, the class index, and the type-assert specs are
// written exactly once (under `once`) and read-only afterwards, so
// concurrent VMs share them without copying or re-deriving.
type chunkSharedMeta struct {
	once                         sync.Once
	preparedFunctions            []FunctionInfo
	classIndex                   map[string]int
	overloads                    *overloadTable
	typeAssertSpecs              typeAssertTable
	requiresCallSitePolymorphism bool

	// staticOverlay carries static-member assignments keyed by the
	// declared constant-pool index; the pool itself stays immutable.
	staticMu      sync.RWMutex
	staticOverlay map[int64]runtime.Value

	// vmPools recycles wrapper VMs whose run handed out no vm-capturing
	// closures (escapedRefs == 0), keyed by instruction shape so a pool
	// hit can rewrite the wrapper tail in place without reallocating.
	vmPools sync.Map

	// classValues memoises the *runtime.Class built for a class of this
	// chunk on loader-backed VMs, keyed by classValueKey. Those classes'
	// method wrappers close over the loader only, never a VM, and nothing
	// mutates a runtime.Class after it is built, so every instance of the
	// class can share one value instead of rebuilding it per construction.
	classValues sync.Map

	testAncestors sync.Map
	abstractness  sync.Map

	interfaceDefaults sync.Map
}

type interfaceDefaultKey struct {
	loader ModuleLoader
	class  string
	method string
}

type classValueKey struct {
	loader ModuleLoader
	module string
	index  int64
}

// wrapperShape identifies a wrapper-derived instruction layout: the
// parent code length and the appended wrapper length.
type wrapperShape struct {
	baseLen    int
	wrapperLen int
}

// wrapperVMPool keeps a few idle wrapper VMs across GCs (sync.Pool alone is emptied by every GC, so busy servers kept rebuilding them).
type wrapperVMPool struct {
	mu       sync.Mutex
	free     []*VM
	overflow sync.Pool
}

const wrapperVMPoolRetained = 64

func (p *wrapperVMPool) Get() *VM {
	p.mu.Lock()
	if n := len(p.free); n > 0 {
		vm := p.free[n-1]
		p.free[n-1] = nil
		p.free = p.free[:n-1]
		p.mu.Unlock()
		return vm
	}
	p.mu.Unlock()
	vm, _ := p.overflow.Get().(*VM)
	return vm
}

func (p *wrapperVMPool) Put(vm *VM) {
	p.mu.Lock()
	if len(p.free) < wrapperVMPoolRetained {
		p.free = append(p.free, vm)
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()
	p.overflow.Put(vm)
}

func (meta *chunkSharedMeta) poolFor(shape wrapperShape) *wrapperVMPool {
	if p, ok := meta.vmPools.Load(shape); ok {
		return p.(*wrapperVMPool)
	}
	p, _ := meta.vmPools.LoadOrStore(shape, &wrapperVMPool{})
	return p.(*wrapperVMPool)
}

func newChunkSharedMeta() *chunkSharedMeta { return &chunkSharedMeta{} }

func (meta *chunkSharedMeta) prepare(chunk Chunk) {
	meta.once.Do(func() {
		cache := map[string]vmTypeSpec{}
		spec := func(typ string) vmTypeSpec {
			typ = strings.TrimSpace(typ)
			if s, ok := cache[typ]; ok {
				return s
			}
			s := parseVMTypeSpec(typ)
			cache[typ] = s
			return s
		}
		functions := append([]FunctionInfo(nil), chunk.Functions...)
		hasPoly := false
		for i := range functions {
			f := &functions[i]
			f.typeParamSet = functionTypeParameterSetOrNil(*f)
			f.matchTypeParams = functionMatchTypeParams(*f)
			f.requiresParamValidation = functionRequiresParamValidation(*f)
			f.constructorFlag = constructorFlagFor(f.Name)
			f.frameMeta = newFrameMeta(*f, spec)
			f.simpleEntry, f.thisReceiver = functionEntryShape(f)
			if f.Async || f.IsGenerator || len(f.Decorators) > 0 {
				hasPoly = true
			}
			if len(f.ParamTypes) == 0 {
				continue
			}
			f.paramTypeSpecs = make([]vmTypeSpec, len(f.ParamTypes))
			for j, typ := range f.ParamTypes {
				if typ != "" {
					f.paramTypeSpecs[j] = spec(typ)
				}
			}
		}
		if !hasPoly {
			for _, classInfo := range chunk.Classes {
				if len(classInfo.Decorators) > 0 || len(classInfo.MethodDecorators) > 0 {
					hasPoly = true
					break
				}
			}
		}
		classIndex := make(map[string]int, len(chunk.Classes))
		for i, classInfo := range chunk.Classes {
			classIndex[strings.ToLower(classInfo.Name)] = i
		}
		meta.preparedFunctions = functions
		meta.classIndex = classIndex
		meta.overloads = buildOverloadTable(chunk.Classes, chunk.Functions)
		meta.typeAssertSpecs = buildTypeAssertTable(chunk, spec)
		meta.requiresCallSitePolymorphism = hasPoly
	})
}

// StaticValueAt reads a static member of this chunk, including writes made by the chunk's VMs.
func (c Chunk) StaticValueAt(constIdx int64) runtime.Value {
	if meta := c.sharedMeta; meta != nil {
		meta.staticMu.RLock()
		v, ok := meta.staticOverlay[constIdx]
		meta.staticMu.RUnlock()
		if ok {
			return v
		}
	}
	return c.Constants[constIdx]
}

// WriteStaticValue stores a static member of this chunk where the chunk's VMs read it.
func (c Chunk) WriteStaticValue(constIdx int64, value runtime.Value) {
	meta := c.sharedMeta
	if meta == nil {
		c.Constants[constIdx] = value
		return
	}
	meta.staticMu.Lock()
	if meta.staticOverlay == nil {
		meta.staticOverlay = map[int64]runtime.Value{}
	}
	meta.staticOverlay[constIdx] = value
	meta.staticMu.Unlock()
}

// typeAssertTable holds each OpTypeAssert's prepared spec indexed by its type constant.
type typeAssertTable []*vmTypeSpec

func (t typeAssertTable) at(constIdx int64) *vmTypeSpec {
	if uint64(constIdx) < uint64(len(t)) {
		return t[constIdx]
	}
	return nil
}

func buildTypeAssertTable(chunk Chunk, spec func(string) vmTypeSpec) typeAssertTable {
	size := 0
	for _, instruction := range chunk.Instructions {
		if instruction.Op == OpTypeAssert && len(instruction.Operands) > 0 && instruction.Operands[0] >= int64(size) && int(instruction.Operands[0]) < len(chunk.Constants) {
			size = int(instruction.Operands[0]) + 1
		}
	}
	if size == 0 {
		return nil
	}
	table := make(typeAssertTable, size)
	for _, instruction := range chunk.Instructions {
		if instruction.Op != OpTypeAssert || len(instruction.Operands) == 0 {
			continue
		}
		constIdx := instruction.Operands[0]
		if constIdx < 0 || int(constIdx) >= size || table[constIdx] != nil {
			continue
		}
		typeStr, ok := chunk.Constants[constIdx].(runtime.String)
		if !ok {
			continue
		}
		s := spec(typeStr.Value)
		table[constIdx] = &s
	}
	return table
}
