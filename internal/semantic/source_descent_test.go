package semantic_test

import (
	"testing"

	"geblang/internal/ast"
	"geblang/internal/lexer"
	"geblang/internal/parser"
	"geblang/internal/semantic"
)

func TestDescent_FollowsDeclaredSupertypesAcrossModules(t *testing.T) {
	sources := map[string]string{
		"base": `module base;
export interface Shape {}
export interface Solid extends Shape {}
export class Root implements Solid {}
export class Other {}
export enum Kind implements Shape { A }
export class Failure extends ValueError {}`,
		"mid":  `module mid; import base as b; export class Root {} export class Leaf extends b.Root {} export class Lost extends missing.Thing {}`,
		"last": `module last; from mid import Leaf as L; export class End extends L {}`,
	}
	descends := semantic.Descent(func(name string) (*ast.Program, bool) {
		source, ok := sources[name]
		if !ok {
			return nil, false
		}
		return parser.New(lexer.New(source)).ParseProgram(), true
	})

	for _, tc := range []struct {
		targetModule, target, actualModule, actual string
		assignable, known                          bool
	}{
		{"base", "Root", "last", "End", true, true},
		{"base", "Shape", "last", "End", true, true},
		{"base", "Shape", "base", "Kind", true, true},
		{"base", "Other", "last", "End", false, true},
		{"mid", "Root", "mid", "Leaf", false, true},
		{"base", "Root", "base", "Other", false, true},
		{"", "Error", "base", "Failure", true, true},
		{"", "IOError", "base", "Failure", false, true},
		{"", "Error", "base", "Root", false, true},
		{"base", "Root", "mid", "Lost", false, false},
		{"base", "Absent", "base", "Root", false, false},
		{"base", "Root", "absent", "Leaf", false, false},
	} {
		t.Run(tc.actualModule+"."+tc.actual+"_as_"+tc.targetModule+"."+tc.target, func(t *testing.T) {
			assignable, known := descends(tc.targetModule, tc.target, tc.actualModule, tc.actual)
			if assignable != tc.assignable || known != tc.known {
				t.Fatalf("got (%v, %v), want (%v, %v)", assignable, known, tc.assignable, tc.known)
			}
		})
	}
}
