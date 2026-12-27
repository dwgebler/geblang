package evaluator

import (
	"maps"
	"slices"
	"sync"

	"geblang/internal/ast"
	"geblang/internal/native"
	"geblang/internal/runtime"
)

type deniedMember struct {
	module, name string
	call         builtinFunc
}

// deniedMembers is computed once: the policy never changes, and every task builds its own table.
var deniedMembers struct {
	once sync.Once
	list []deniedMember
}

// restrictBuiltins makes every denied function and class throw however it is reached.
func restrictBuiltins(policy *native.Restriction, modules map[string]map[string]builtinFunc) {
	deniedMembers.once.Do(func() {
		for module, functions := range modules {
			names := append(slices.Collect(maps.Keys(functions)), nativeClassNames[module]...)
			for _, name := range names {
				if err := policy.CheckMember(module, name); err != nil {
					deniedMembers.list = append(deniedMembers.list, deniedMember{module, name, deniedBuiltin(err)})
				}
			}
		}
	})
	for _, denied := range deniedMembers.list {
		modules[denied.module][denied.name] = denied.call
	}
}

func deniedBuiltin(err error) builtinFunc {
	return func(*ast.CallExpression, []runtime.Value) (runtime.Value, error) { return nil, err }
}

// nativeClassNames are the constructible classes builtinModuleValue exports beside the function table.
var nativeClassNames = map[string][]string{
	"http":    {"Request", "Response", "Client", "Builder", "CookieJar", "FetchStream"},
	"net":     {"IpSet"},
	"process": {"Process", "Result"},
	"db":      {"Connection", "Transaction", "Statement", "Rows"},
	"test":    {"Test"},
	"re":      {"Pattern", "RegexSet"},
	"pcre":    {"Pattern"},
}

func dropRestrictedExports(policy *native.Restriction, module string, exports map[string]runtime.Value) {
	for name := range exports {
		if policy.CheckMember(module, name) != nil {
			delete(exports, name)
		}
	}
}
