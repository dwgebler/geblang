package main

import "testing"

func TestProcessModuleCacheOnlyForOneShotCommands(t *testing.T) {
	for _, args := range [][]string{{"main.gb"}, {"run", "main.gb"}, {"test", "tests/"}, {"check", "."}, {"build", "."}, {"-m", "app"}} {
		if !usesProcessModuleCache(args) {
			t.Errorf("%v should use the process module cache", args)
		}
	}
	for _, args := range [][]string{nil, {"repl"}, {"lsp"}, {"dap"}, {"install"}, {"init"}} {
		if usesProcessModuleCache(args) {
			t.Errorf("%v must not use the process module cache", args)
		}
	}
}
