package gocompile

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// kind is how a value is held: in a Go variable of its own type, or as a runtime.VMValue.
type kind byte

const (
	inMemory kind = 0 // only in the slot, which is known to be set
	unknown  kind = '?'
	intKind  kind = 'i'
	float    kind = 'f'
	boolean  kind = 'b'
	boxed    kind = 'v'
	null     kind = 'n'
)

func (k kind) typed() bool { return k == intKind || k == float || k == boolean }

func (k kind) goType() string {
	switch k {
	case intKind:
		return "int64"
	case float:
		return "float64"
	case boolean:
		return "bool"
	}
	return "runtime.VMValue"
}

func (k kind) vmKind() string {
	switch k {
	case intKind:
		return "runtime.VMKindSmallInt"
	case float:
		return "runtime.VMKindFloat"
	case boolean:
		return "runtime.VMKindBool"
	}
	panic("no VM kind")
}

func (k kind) box(expr string) string {
	switch k {
	case intKind:
		return "runtime.VMValueSmallInt(" + expr + ")"
	case float:
		return "runtime.VMValueFloat(" + expr + ")"
	case boolean:
		return "runtime.VMValueBool(" + expr + ")"
	case null:
		return "runtime.VMValueNull"
	}
	return expr
}

// unbox reads a VMValue already known to have the kind.
func (k kind) unbox(expr string) string {
	switch k {
	case float:
		return "math.Float64frombits(uint64(" + expr + ".I64))"
	case boolean:
		return "(" + expr + ".I64 != 0)"
	}
	return expr + ".I64"
}

func kindOfType(name string) (kind, bool) {
	switch name {
	case "int":
		return intKind, true
	case "float":
		return float, true
	case "bool":
		return boolean, true
	case "", "any":
		return boxed, true
	}
	return 0, false
}

// operand is a value on the part of the stack that compiled code holds in Go variables.
type operand struct {
	kind  kind
	expr  string // a variable or a literal
	known bool   // expr is the int literal value
	value int64
	local int // the local slot a boxed value was read from, or -1
}

// state is what compiled code knows before an instruction. Everything not in a Go variable is where the VM keeps it.
type state struct {
	locals  []kind
	globals map[int]kind
	stack   []operand
	base    int   // variable number of stack[0]
	entered bool  // the VM has just entered, with the whole stack
	tries   []int // in a direct function: the handler of each try around this place and how many operands are below it
}

func (s *state) clone() *state {
	globals := make(map[int]kind, len(s.globals))
	for slot, k := range s.globals {
		globals[slot] = k
	}
	return &state{locals: slices.Clone(s.locals), globals: globals, stack: slices.Clone(s.stack), base: s.base, entered: s.entered, tries: slices.Clone(s.tries)}
}

func (s *state) key() string {
	var b strings.Builder
	for _, k := range s.locals {
		b.WriteByte(byte(k))
	}
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() {
			fmt.Fprintf(&b, ",%d%c", slot, s.globals[slot])
		}
	}
	for _, o := range s.stack {
		fmt.Fprintf(&b, "|%c%s", o.kind, o.expr)
	}
	fmt.Fprintf(&b, "!%v", s.tries)
	return b.String()
}

func sortedSlots(slots map[int]kind) []int {
	out := make([]int, 0, len(slots))
	for slot := range slots {
		out = append(out, slot)
	}
	slices.Sort(out)
	return out
}

// target is the state every way into a block agrees on.
type target struct {
	locals  []kind
	globals map[int]kind
	stack   []kind
	base    int
	flushed bool // the stack is all with the VM
	open    bool // so far only the VM enters here, so the stack's shape is not known
	tries   []int
}

func targetOf(s *state) *target {
	t := &target{locals: slices.Clone(s.locals), globals: map[int]kind{}, base: s.base, flushed: s.entered, open: s.entered, tries: s.tries}
	for slot, k := range s.globals {
		t.globals[slot] = k
	}
	if !s.entered {
		for _, o := range s.stack {
			t.stack = append(t.stack, o.kind)
		}
	}
	return t
}

func joinSlot(a, b, guess kind) kind {
	switch {
	case a == b:
		return a
	case a == unknown || b == unknown:
		return unknown
	case a == inMemory && b == guess, b == inMemory && a == guess:
		return guess
	}
	return unknown
}

// join widens t to admit s and reports a change.
func (t *target) join(s *state, guess, globalGuess map[int]kind) bool {
	changed := false
	for slot, k := range s.locals {
		if joined := joinSlot(t.locals[slot], k, guess[slot]); joined != t.locals[slot] {
			t.locals[slot] = joined
			changed = true
		}
	}
	for slot, k := range s.globals {
		if joined := joinSlot(t.globals[slot], k, globalGuess[slot]); joined != t.globals[slot] {
			t.globals[slot] = joined
			changed = true
		}
	}
	if s.entered {
		return changed
	}
	if t.open {
		t.open, t.flushed, t.base = false, false, s.base
		for _, o := range s.stack {
			t.stack = append(t.stack, o.kind)
		}
		return true
	}
	if t.flushed {
		return changed
	}
	if t.base != s.base || len(t.stack) != len(s.stack) {
		t.flushed, t.stack = true, nil
		return true
	}
	for i, o := range s.stack {
		if t.stack[i] != o.kind && t.stack[i] != boxed {
			t.stack[i] = boxed
			changed = true
		}
	}
	return changed
}

func (t *target) state() *state {
	s := &state{locals: slices.Clone(t.locals), globals: map[int]kind{}, base: t.base, tries: slices.Clone(t.tries)}
	for slot, k := range t.globals {
		s.globals[slot] = k
	}
	if t.flushed {
		s.base = 0
		return s
	}
	for i, k := range t.stack {
		s.stack = append(s.stack, operand{kind: k, expr: stackVar(t.base+i, k), local: -1})
	}
	return s
}

func stackVar(number int, k kind) string {
	if k == null {
		return ""
	}
	if number < 0 {
		return "u" + strconv.Itoa(-number) + string(k)
	}
	return "s" + strconv.Itoa(number) + string(k)
}

func localVar(slot int, k kind) string  { return "l" + strconv.Itoa(slot) + string(k) }
func globalVar(slot int, k kind) string { return "g" + strconv.Itoa(slot) + string(k) }
