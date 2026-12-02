package main

import (
	"os"
	"testing"

	"geblang/internal/bytecode"
	"geblang/internal/lexer"
	"geblang/internal/parser"
)

func TestCompileTimeCallResolutionAcrossCacheAndBuild(t *testing.T) {
	source, err := os.ReadFile("../../tests/crossmodule/call_resolution_probe.gb")
	if err != nil {
		t.Fatal(err)
	}
	program := parser.New(lexer.New(string(source))).ParseProgram()
	chunk, err := bytecode.Compile(program, source, "probe")
	if err != nil {
		t.Fatalf("compile probe: %v", err)
	}
	resolved := map[bytecode.Op]bool{}
	for _, instruction := range chunk.Instructions {
		resolved[instruction.Op] = true
	}
	for _, op := range []bytecode.Op{bytecode.OpCallGuardedMethod, bytecode.OpCallResolvedStatic, bytecode.OpInstanceOfLocal} {
		if !resolved[op] {
			t.Fatalf("probe does not exercise opcode %d", op)
		}
	}
	runSourceModuleRegression(t, "../../tests/crossmodule", "call_resolution_probe", []string{"call_resolution_probe.gb", "call_resolution_donor.gb"}, "call-resolution-ok\n")
}
