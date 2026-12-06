package bytecode

import (
	"strings"

	"geblang/internal/runtime"
)

// inheritsInterfaceDefault reports whether className in chunk, or an ancestor in any module, inherits method as an interface default; it reads chunk metadata only, so it is safe without a VM.
func inheritsInterfaceDefault(loader ModuleLoader, chunk *Chunk, module, className, method string) bool {
	if chunk == nil || chunk.sharedMeta == nil {
		return walkInterfaceDefault(loader, chunk, module, className, method)
	}
	// Every module an instance's class reaches is loaded before the instance exists, so the answer never changes.
	key := interfaceDefaultKey{loader: loader, class: strings.ToLower(className), method: strings.ToLower(method)}
	if cached, ok := chunk.sharedMeta.interfaceDefaults.Load(key); ok {
		return cached.(bool)
	}
	found := walkInterfaceDefault(loader, chunk, module, className, method)
	chunk.sharedMeta.interfaceDefaults.Store(key, found)
	return found
}

func walkInterfaceDefault(loader ModuleLoader, chunk *Chunk, module, className, method string) bool {
	lower := strings.ToLower(method)
	for depth := 0; chunk != nil && depth < 256; depth++ {
		ci := chunkClass(chunk, className)
		if ci == nil {
			return false
		}
		for {
			for _, ref := range ci.Implements {
				if interfaceDeclaresDefault(loader, chunk, module, ref, lower, map[string]bool{}) {
					return true
				}
			}
			if ci.ParentIndex < 0 || int(ci.ParentIndex) >= len(chunk.Classes) {
				break
			}
			ci = &chunk.Classes[ci.ParentIndex]
		}
		parentModule, parentName, ok := splitQualifiedClassName(ci.ParentName)
		if !ok || loader == nil {
			return false
		}
		next, found := loader.ModuleChunk(parentModule)
		if !found {
			return false
		}
		chunk, module, className = next, parentModule, parentName
	}
	return false
}

func chunkClass(chunk *Chunk, name string) *ClassInfo {
	for i := range chunk.Classes {
		if strings.EqualFold(chunk.Classes[i].Name, name) {
			return &chunk.Classes[i]
		}
	}
	return nil
}

func interfaceDeclaresDefault(loader ModuleLoader, chunk *Chunk, module, ref, lower string, visiting map[string]bool) bool {
	ifaceChunk, ifaceModule, ifaceName := chunk, module, ref
	if m, n, ok := splitQualifiedClassName(ref); ok {
		if loader == nil {
			return false
		}
		foreign, found := loader.ModuleChunk(m)
		if !found {
			return false
		}
		ifaceChunk, ifaceModule, ifaceName = foreign, m, n
	}
	key := ifaceModule + "." + strings.ToLower(ifaceName)
	if visiting[key] {
		return false
	}
	visiting[key] = true
	for i := range ifaceChunk.Interfaces {
		iface := &ifaceChunk.Interfaces[i]
		if !strings.EqualFold(iface.Name, ifaceName) {
			continue
		}
		if _, ok := iface.Defaults[lower]; ok {
			return true
		}
		for _, parent := range iface.Parents {
			if interfaceDeclaresDefault(loader, ifaceChunk, ifaceModule, parent, lower, visiting) {
				return true
			}
		}
		return false
	}
	return false
}

func classChainImplements(class *runtime.Class) bool {
	for c := class; c != nil; c = c.Parent {
		if len(c.Implements) > 0 {
			return true
		}
	}
	return false
}

// classOrDefaultHasMethod is classHasMethod extended to interface defaults declared in other modules, which Class.Methods never lists.
func classOrDefaultHasMethod(loader ModuleLoader, local *Chunk, localModule string, class *runtime.Class, method string) bool {
	if class == nil {
		return false
	}
	if classHasMethod(class, method) {
		return true
	}
	if !classChainImplements(class) {
		return false
	}
	if local != nil && class.Module == localModule {
		return inheritsInterfaceDefault(loader, local, localModule, class.Name, method)
	}
	if loader == nil {
		return false
	}
	chunk, ok := loader.ModuleChunk(class.Module)
	return ok && inheritsInterfaceDefault(loader, chunk, class.Module, class.Name, method)
}

// instanceHasMethod is classOrDefaultHasMethod for this VM's chunk and loader.
func (vm *VM) instanceHasMethod(class *runtime.Class, method string) bool {
	return classOrDefaultHasMethod(vm.moduleLoader, &vm.curMod.Chunk, vm.moduleName, class, method)
}
