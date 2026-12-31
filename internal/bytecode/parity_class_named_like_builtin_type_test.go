package bytecode_test

import (
	"os"
	"path/filepath"
	"testing"
)

func TestModuleClassNamedLikeABuiltInType(t *testing.T) {
	dir := t.TempDir()
	words := `module words;
export class List { int count = 0; }
export interface Dict { func size(): int; }
export enum Set { One, Two }
export class Any { int count = 0; }
export class Callable { int count = 0; }
export class Counted implements Dict { func size(): int { return 3; } }
export class Box<T> { T item; func Box(T item) { this.item = item; } }
type Items = list<int>;
export func casts(any l, any d, any f): any {
    return [l as list, l as list<any>, l as ?list<int>, l as Items, l as int|list<int>, d as dict<string, any>, (f as callable)(), l as any];
}
export func tests(any v): any {
    return [v instanceof list<int>, v instanceof List, v instanceof dict<string, int>, v instanceof Dict, v instanceof set<int>, v instanceof Set];
}
export func own(any v): any { return (v as Dict).size(); }
export func boxed(any v): any { return Box<list<int>>(v as list<int>) instanceof Box<list<int>>; }
export func generic<T>(any v): any { return v as T; }
export func kind(any v): any { return match (v) { case list<any> l => "list"; case List l => "List"; default => "other"; }; }
`
	if err := os.WriteFile(filepath.Join(dir, "words.gb"), []byte(words), 0o644); err != nil {
		t.Fatal(err)
	}
	source := `import io;
import words;
io.println("${words.casts([1], {"a": 1}, func(): any { return "ran"; })}");
for (v in [[1], {"a": 1}, {1}, words.List(), words.Counted(), words.Set.One]) {
    io.println("${words.tests(v)} ${words.kind(v)}");
}
io.println("${words.own(words.Counted())} ${words.boxed([1])} ${words.generic<list<int>>([1])}");
for (bad in ["x", {"a": 1}]) {
    try { words.own(bad); } catch (TypeError e) { io.println(e.message); }
}
`

	evaluator, vm := parityOutputsModulesDir(t, dir, source)

	want := `[[1], [1], [1], [1], [1], {"a": 1}, "ran", [1]]
[true, false, false, false, false, false] list
[false, false, true, false, false, false] other
[false, false, false, false, true, false] other
[false, true, false, false, false, false] List
[false, false, false, true, false, false] other
[false, false, false, false, false, true] other
3 true [1]
cannot cast string to words.Dict
cannot cast dict to words.Dict
`
	if evaluator != want || vm != want {
		t.Fatalf("evaluator:\n%s\nvm:\n%s\nwant:\n%s", evaluator, vm, want)
	}
}
