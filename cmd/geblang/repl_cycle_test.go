package main

import (
	"testing"

	"geblang/internal/runtime"
)

func TestREPLMarksValuesThatContainThemselves(t *testing.T) {
	list := &runtime.List{Elements: []runtime.Value{runtime.SmallInt{Value: 1}}}
	list.Elements = append(list.Elements, list, list)
	if got, want := formatREPLValue(list), "[1, [...], [...]]"; got != want {
		t.Fatalf("list: got %q, want %q", got, want)
	}
	class := &runtime.Class{Name: "Node"}
	node := &runtime.Instance{Class: class, Fields: map[string]runtime.Value{}}
	node.Fields["next"] = node
	if got, want := formatREPLValue(node), "<Node {next: <Node {...}>}>"; got != want {
		t.Fatalf("instance: got %q, want %q", got, want)
	}
	shared := &runtime.List{Elements: []runtime.Value{runtime.SmallInt{Value: 2}}}
	if got, want := formatREPLValue(&runtime.List{Elements: []runtime.Value{shared, shared}}), "[[2], [2]]"; got != want {
		t.Fatalf("shared: got %q, want %q", got, want)
	}
}
