package bytecode

import "geblang/internal/runtime"

type decorationKey struct {
	module string
	class  bool
	index  int64
}

// requestDecoration is what a decorator made inside an isolated request, which needs no further copy there.
type requestDecoration struct{ runtime.Value }

// decoratedFunc returns what callable decorators put in place of a function; an isolated request gets its own copy.
func (vm *VM) decoratedFunc(index int64) (runtime.Value, bool) {
	value, ok := vm.decoratedFuncs[index]
	if ok && vm.isolationScope != nil {
		value = vm.isolationScope.decoration(decorationKey{module: vm.moduleName, index: index}, value)
	}
	return value, ok
}

func (vm *VM) decoratedClass(index int64) (runtime.Value, bool) {
	value, ok := vm.decoratedClasses[index]
	if ok && vm.isolationScope != nil {
		value = vm.isolationScope.decoration(decorationKey{module: vm.moduleName, class: true, index: index}, value)
	}
	return value, ok
}

func (vm *VM) ownDecoration(value runtime.Value) runtime.Value {
	if vm.isolationScope == nil {
		return value
	}
	return requestDecoration{value}
}

func (s *IsolationScope) decoration(key decorationKey, value runtime.Value) runtime.Value {
	if own, ok := value.(requestDecoration); ok {
		return own.Value
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if copied, ok := s.decorated[key]; ok {
		return copied
	}
	copied := s.cloner.CloneValue(value)
	if s.decorated == nil {
		s.decorated = map[decorationKey]runtime.Value{}
	}
	s.decorated[key] = copied
	return copied
}

// ForProgram is the state as other requests and the program take it over from the request that loaded the module.
func (state FunctionDecoratorState) ForProgram() FunctionDecoratorState {
	for _, values := range []map[int64]runtime.Value{state.decorated, state.decoratedClasses} {
		for index, value := range values {
			if own, ok := value.(requestDecoration); ok {
				values[index] = own.Value
			}
		}
	}
	return state
}
