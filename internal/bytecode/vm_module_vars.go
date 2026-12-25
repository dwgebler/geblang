package bytecode

import (
	"geblang/internal/native"
	"geblang/internal/runtime"
)

type moduleVariableReader interface {
	ModuleVariable(module string, slot int64, caller *VM) (runtime.Value, bool)
}

// ModuleVars maps a chunk's exported variables to their global slots.
func ModuleVars(chunk Chunk) map[string]int64 {
	var vars map[string]int64
	for _, export := range chunk.Exports {
		if !export.Variable || export.Slot < 0 {
			continue
		}
		if vars == nil {
			vars = map[string]int64{}
		}
		vars[export.Name] = export.Slot
	}
	return vars
}

// moduleExport reads a module member, resolving an exported variable to the module's current value.
func (vm *VM) moduleExport(module *runtime.Module, name string) (runtime.Value, bool) {
	if len(module.Vars) > 0 {
		if slot, ok := module.Vars[name]; ok {
			if value, live := vm.liveModuleVar(module, name, slot); live {
				if _, deleted := value.(runtime.DeletedVariable); deleted {
					return nil, false
				}
				return value, true
			}
		}
	}
	return module.ExportedValue(name)
}

// nativeFallbackMember resolves a member that a source module leaves to its same-named native module.
func (vm *VM) nativeFallbackMember(module *runtime.Module, name string) (runtime.Value, bool) {
	if module.Canonical == "" || !native.IsNativeModule(module.Canonical) {
		return nil, false
	}
	if members, ok := vm.statefulNative.(nativeMemberValuer); ok {
		return members.NativeMemberValue(module.Canonical, name)
	}
	return vm.builtinValue(module.Canonical, name)
}

// nativeFallbackDirNames lists the native members a source module's dir() also reports.
func (vm *VM) nativeFallbackDirNames(module *runtime.Module) []string {
	if module.Canonical == "" || !native.IsNativeModule(module.Canonical) {
		return nil
	}
	if namer, ok := vm.statefulNative.(nativeDirNamer); ok {
		return namer.NativeModuleDirNames(module.Canonical)
	}
	return nil
}

const exportReadCacheSize = 64

// exportReadSite links one member read of a module to an export that is not a live variable.
type exportReadSite struct {
	module    *runtime.Module
	ip        int
	nameIndex int64
	value     runtime.VMValue
	// asIs lets a request's copy of module use the site too.
	asIs bool
}

// exportReadCache is per VM, so VMs running in parallel never share it.
type exportReadCache [exportReadCacheSize]exportReadSite

// readModuleExport replaces the module on the stack top with its member; an export that is not a live variable is linked per site, since a module's Exports map is fixed once loaded.
func (vm *VM) readModuleExport(module *runtime.Module, name string, nameIndex int64, ip int) bool {
	top := len(vm.stack) - 1
	if vm.exportSites == nil {
		vm.exportSites = new(exportReadCache)
	}
	site := &vm.exportSites[ip&(exportReadCacheSize-1)]
	program := module.Program()
	if site.module == program && site.ip == ip && site.nameIndex == nameIndex && (program == module || site.asIs) {
		vm.stack[top] = site.value
		return true
	}
	value, found := vm.moduleExport(module, name)
	if !found {
		return false
	}
	vm.stack[top] = runtime.VMValueFromValue(value)
	if module.Env == nil {
		if _, isVar := module.Vars[name]; !isVar {
			if asIs := runtime.CopiesAsIs(value); asIs || program == module {
				*site = exportReadSite{module: program, ip: ip, nameIndex: nameIndex, value: vm.stack[top], asIs: asIs}
			}
		}
	}
	return true
}

func (vm *VM) liveModuleVar(module *runtime.Module, name string, slot int64) (runtime.Value, bool) {
	if module.Env != nil {
		return module.Env.Get(name)
	}
	if reader, ok := vm.moduleLoader.(moduleVariableReader); ok && slot >= 0 {
		return reader.ModuleVariable(module.Canonical, slot, vm)
	}
	return nil, false
}

func (vm *VM) importedVarValue(ref *runtime.ImportedVar) runtime.Value {
	if reader, ok := vm.moduleLoader.(moduleVariableReader); ok && ref.Slot >= 0 {
		if value, live := reader.ModuleVariable(ref.Module, ref.Slot, vm); live {
			if _, deleted := value.(runtime.DeletedVariable); !deleted {
				return value
			}
		}
	}
	return ref.Initial
}

// slotHoldsImportedVar reports a from-imported variable binding, which a write-back must not replace.
func (vm *VM) slotHoldsImportedVar(slot int64) bool {
	if slot < 0 || int(slot) >= len(vm.curGlobals) {
		return false
	}
	value := vm.curGlobals[slot]
	if value.Kind != runtime.VMKindBoxed {
		return false
	}
	_, ok := settledGlobal(value).Boxed.(*runtime.ImportedVar)
	return ok
}

// settledGlobal returns a stored global with a deferred request copy made.
func settledGlobal(value runtime.VMValue) runtime.VMValue {
	if lazy, ok := value.Boxed.(*runtime.LazyCopy); ok && value.Kind == runtime.VMKindBoxed {
		return runtime.VMValueFromValue(lazy.Settle())
	}
	return value
}

func isDeletedGlobal(value runtime.VMValue) bool {
	_, deleted := value.Boxed.(runtime.DeletedVariable)
	return deleted && value.Kind == runtime.VMKindBoxed
}

// GlobalValue reads one global under the globals lock, for a module read from another VM.
func (vm *VM) GlobalValue(slot int64) (runtime.Value, bool) {
	vm.globalsMu.Lock()
	defer vm.globalsMu.Unlock()
	if slot < 0 || int(slot) >= len(vm.globals) {
		return nil, false
	}
	return GlobalSlotValue(vm.globals[slot])
}

// GlobalSlotValue converts a stored global for reading without mutating the store.
func GlobalSlotValue(value runtime.VMValue) (runtime.Value, bool) {
	if value.Kind == runtime.VMKindUnset {
		return nil, false
	}
	value = settledGlobal(value)
	if value.Kind == runtime.VMKindBoxed {
		if acc, ok := value.Boxed.(*runtime.StringAccumulator); ok {
			return acc.Materialize(), true
		}
	}
	return value.ToValue(), true
}
