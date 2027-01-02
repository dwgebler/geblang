package gocompile

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"geblang/internal/bytecode"
)

// body generates the Go function for one unit. In the direct form the unit is a call without a VM frame, so its slots are Go variables too.
type body struct {
	*unit
	program *program
	direct  bool
	inArray bool              // a direct function's slots are one array, which every exit can pass on without copying each slot
	deepest int               // the most operands an exit adds to that array
	only    func(ip int) bool // when set, the positions worth compiling
	entries []int

	leaders map[int]bool
	headers map[int]bool
	targets map[int]*target
	written map[int]bool // globals the unit stores to, which Go variables may hold

	guess, globalGuess map[int]kind
	seen, globalSeen   map[int]map[kind]bool
	boxedStore         map[int]bool
	hinted             map[int]bool

	work      []int
	emitting  bool
	out       *strings.Builder
	exitCode  []string
	exits     map[string]string
	finishes  map[string]string // the label of each way to hand over to the VM
	handovers map[string]*handover
	calls     bool
	slows     int
	globals   int
	mismatch  bool // some instruction on the way to a return never suits its operands
	failure   error
}

// arrayFrom is the size, in slots times instructions, from which a direct function keeps its slots in one array; code that tests everything uses both forms.
func arrayFrom() int {
	if Everywhere {
		return 60
	}
	return 500
}

func newBody(p *program, u *unit, direct bool) *body {
	b := &body{unit: u, program: p, direct: direct, written: map[int]bool{}, leaders: map[int]bool{}, headers: map[int]bool{},
		guess: map[int]kind{}, globalGuess: map[int]kind{}}
	b.inArray = direct && u.locals*len(u.reach) >= arrayFrom()
	for _, ip := range u.reach {
		instruction := &u.chunk.Instructions[ip]
		if _, write := globalOperands(instruction); write >= 0 {
			b.written[write] = true
		}
		if target, jumps := instruction.JumpTarget(); jumps {
			b.leaders[target] = true
			if target <= ip {
				b.headers[target] = true
			}
		}
	}
	return b
}

// compile returns the Go function, or "" when nothing is worth compiling.
func (b *body) compile(name string) (string, error) {
	if b.direct {
		b.entries = []int{b.starts[0]}
	} else {
		b.entries = b.chooseEntries()
	}
	if len(b.entries) == 0 {
		return "", nil
	}
	for _, ip := range b.entries {
		b.leaders[ip] = true
	}
	// The first pass finds each variable's type; the second keeps variables in Go variables of that type.
	b.analyse()
	b.learn()
	b.analyse()
	b.emitting = true
	b.exits, b.finishes = map[string]string{}, map[string]string{}
	b.handovers = map[string]*handover{}
	b.out = &strings.Builder{}
	b.seed()
	starts := make([]int, 0, len(b.targets))
	for ip := range b.targets {
		starts = append(starts, ip)
	}
	slices.Sort(starts)
	for _, ip := range starts {
		b.block(ip)
	}
	if b.failure != nil {
		return "", b.failure
	}
	for _, saves := range slices.Sorted(maps.Keys(b.handovers)) {
		b.exitCode = append(b.exitCode, b.capture(func() { b.writeHandover(saves, b.handovers[saves]) }))
	}
	return b.assemble(name), nil
}

func (b *body) analyse() {
	b.targets = map[int]*target{}
	b.seen, b.globalSeen = map[int]map[kind]bool{}, map[int]map[kind]bool{}
	b.boxedStore, b.hinted = map[int]bool{}, map[int]bool{}
	b.mismatch = false
	b.out = &strings.Builder{}
	b.work = nil
	b.seed()
	for len(b.work) > 0 && b.failure == nil {
		ip := b.work[len(b.work)-1]
		b.work = b.work[:len(b.work)-1]
		b.out.Reset()
		b.block(ip)
	}
}

func (b *body) learn() {
	pick := func(seen map[int]map[kind]bool, slot int) (kind, bool) {
		if len(seen[slot]) == 1 {
			for k := range seen[slot] {
				return k, true
			}
		}
		return 0, false
	}
	b.guess, b.globalGuess = map[int]kind{}, map[int]kind{}
	for slot := range b.seen {
		if k, ok := pick(b.seen, slot); ok && (!b.boxedStore[slot] || b.hinted[slot] && !b.direct) && !b.anyParam(slot) {
			b.guess[slot] = k
		}
	}
	for slot := range b.globalSeen {
		if k, ok := pick(b.globalSeen, slot); ok {
			b.globalGuess[slot] = k
		}
	}
}

// anyParam reports a direct function's parameter that may hold any type.
func (b *body) anyParam(slot int) bool {
	if !b.direct || b.fn < 0 {
		return false
	}
	types := b.chunk.Functions[b.fn].ParamTypes
	if slot >= len(types) {
		return false
	}
	_, known := kindOfType(types[slot])
	return !known
}

func note(seen map[int]map[kind]bool, slot int, k kind) {
	if seen[slot] == nil {
		seen[slot] = map[kind]bool{}
	}
	seen[slot][k] = true
}

func (b *body) hint(slot int, k kind) {
	if slot >= 0 {
		b.hinted[slot] = true
		note(b.seen, slot, k)
	}
}

// startState is what holds when the VM, or a direct caller, enters at ip.
func (b *body) startState(ip int) *state {
	s := &state{locals: make([]kind, b.unit.locals), globals: map[int]kind{}, entered: !b.direct}
	assigned := b.assigned[b.index[ip]]
	for slot := range s.locals {
		if !assigned.has(slot) {
			s.locals[slot] = unknown
		}
	}
	for slot := range b.written {
		s.globals[slot] = inMemory
	}
	if b.fn >= 0 {
		f := &b.chunk.Functions[b.fn]
		for slot, typ := range f.ParamTypes {
			k, ok := kindOfType(typ)
			if !ok || !k.typed() || slot < int(f.UpvalueCount) || b.direct && b.program.pending(b.fn, slot) {
				continue
			}
			note(b.seen, slot, k)
			switch {
			case b.direct && b.captured.has(slot):
				b.line("%s = %s", b.local(slot), k.box(localVar(slot, k)))
			case b.direct:
				s.locals[slot] = k
			}
		}
	}
	return s
}

func (b *body) seed() {
	for n, ip := range b.entries {
		if b.emitting && !b.direct {
			fmt.Fprintf(b.out, "case %d:\n", n)
		}
		b.edge(ip, b.startState(ip))
	}
	if b.emitting && !b.direct {
		b.out.WriteString("}\n")
	}
}

func (b *body) line(format string, args ...any) {
	fmt.Fprintf(b.out, format+"\n", args...)
}

// edge goes to ip with the variables where that block expects them.
func (b *body) edge(ip int, s *state) {
	if !b.handles(ip) {
		b.line("goto %s", b.exit(ip, s, leave))
		return
	}
	s = s.clone()
	live := b.live[b.index[ip]]
	for slot, k := range s.locals {
		if k.typed() && !live.has(slot) {
			s.locals[slot] = unknown
		}
	}
	if !b.emitting {
		t := b.targets[ip]
		if t == nil {
			b.targets[ip] = targetOf(s)
			b.work = append(b.work, ip)
		} else if t.join(s, b.guess, b.globalGuess) && !slices.Contains(b.work, ip) {
			b.work = append(b.work, ip)
		}
		return
	}
	t := b.targets[ip]
	for slot, k := range s.locals {
		if want := t.locals[slot]; want.typed() && !k.typed() {
			b.line("if %s.Kind != %s { goto %s }", b.local(slot), want.vmKind(), b.exit(ip, s, leave))
			b.line("%s = %s", localVar(slot, want), want.unbox(b.local(slot)))
		}
	}
	for _, slot := range sortedSlots(s.globals) {
		if want := t.globals[slot]; want.typed() && !s.globals[slot].typed() {
			b.line("if %s.Kind != %s { goto %s }", global(slot), want.vmKind(), b.exit(ip, s, leave))
			b.line("%s = %s", globalVar(slot, want), want.unbox(global(slot)))
		}
	}
	for slot, k := range s.locals {
		if k.typed() && !t.locals[slot].typed() {
			b.line("%s = %s", b.local(slot), k.box(localVar(slot, k)))
		}
	}
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() && !t.globals[slot].typed() {
			b.storeGlobal(slot, s.globals[slot])
		}
	}
	if s.entered && !t.flushed {
		b.takeStack(ip, t)
	}
	for i, o := range s.stack {
		if t.flushed {
			b.line("vm.CompiledPush(%s)", o.kind.box(o.expr))
			continue
		}
		name := stackVar(t.base+i, t.stack[i])
		if t.stack[i] != o.kind {
			b.line("%s = %s", name, o.kind.box(o.expr))
		} else if o.kind != null && name != o.expr {
			b.line("%s = %s", name, o.expr)
		}
	}
	b.line("goto L%d", ip)
}

// takeStack brings the operands that the VM has on its stack into the variables where the block expects them.
func (b *body) takeStack(ip int, t *target) {
	if len(t.stack) == 0 {
		return
	}
	b.line("if !vm.CompiledDepth(%d) { return %d }", len(t.stack), ip)
	for i := len(t.stack) - 1; i >= 0; i-- {
		k := t.stack[i]
		at := fmt.Sprintf("vm.CompiledPeek(%d)", len(t.stack)-1-i)
		switch {
		case k == null:
			b.line("if !%s.IsNull() { return %d }", at, ip)
		case k.typed():
			b.line("if tv = %s; tv.Kind != %s { return %d }", at, k.vmKind(), ip)
			b.line("%s = %s", stackVar(t.base+i, k), k.unbox("tv"))
		default:
			b.line("%s = %s", stackVar(t.base+i, k), at)
		}
	}
	b.line("vm.CompiledDrop(%d)", len(t.stack))
}

func (b *body) block(ip int) {
	s := b.targets[ip].state()
	start := ip
	if b.emitting {
		fmt.Fprintf(b.out, "L%d:\n", ip)
	}
	if b.headers[ip] {
		b.refresh(ip, s)
	}
	for {
		if ip != start && b.leaders[ip] || !b.handles(ip) {
			b.edge(ip, s)
			return
		}
		if !b.step(ip, s) || b.failure != nil {
			return
		}
		ip++
	}
}

// refresh reads globals again at the start of a loop, which may be waiting for another goroutine to change them.
func (b *body) refresh(ip int, s *state) {
	if !slices.ContainsFunc(sortedSlots(s.globals), func(slot int) bool { return s.globals[slot].typed() }) {
		return
	}
	b.line("if vm.CompiledShared() {")
	for _, slot := range sortedSlots(s.globals) {
		if k := s.globals[slot]; k.typed() {
			b.storeGlobal(slot, k)
		}
	}
	memory := s.clone()
	for slot := range memory.globals {
		memory.globals[slot] = inMemory
	}
	for _, slot := range sortedSlots(s.globals) {
		if k := s.globals[slot]; k.typed() {
			b.line("if %s.Kind != %s { goto %s }", global(slot), k.vmKind(), b.exit(ip, memory, leave))
			b.line("%s = %s", globalVar(slot, k), k.unbox(global(slot)))
		}
	}
	b.line("}")
}

// handles reports whether the instruction has a Go form here, whatever its operands turn out to be.
func (b *body) handles(ip int) bool {
	if ip >= len(b.chunk.Instructions) || b.only != nil && !b.only(ip) {
		return false
	}
	instruction := &b.chunk.Instructions[ip]
	if b.direct {
		switch instruction.Op {
		case bytecode.OpBindCollectionParams, bytecode.OpReturn, bytecode.OpJumpIfArgPresent, bytecode.OpStoreDefaultArg, bytecode.OpUnpackList, bytecode.OpPushExceptionHandler, bytecode.OpPopExceptionHandler:
			return true
		case bytecode.OpTailCall:
			return b.program.callees(instruction) != nil && b.program.direct[int(instruction.Operands[0])].result == b.program.direct[b.fn].result
		case bytecode.OpCall:
			return b.program.callees(instruction) != nil || b.program.runsAlone(instruction)
		}
		return compiles(instruction) || quick(instruction) || b.covers(instruction) || b.program.runsAlone(instruction)
	}
	switch instruction.Op {
	case bytecode.OpCall, bytecode.OpCallResolvedMethod, bytecode.OpCallGuardedMethod:
		return b.program.callees(instruction) != nil
	case bytecode.OpTailCall, bytecode.OpReturn, bytecode.OpBindCollectionParams:
		return false
	}
	return compiles(instruction) || quick(instruction) || b.covers(instruction) || inPlace[instruction.Op]
}

// The ways out of compiled code.
const (
	leave    = iota // the VM runs the instruction
	unwind          // a direct call ended in an error or a result of another type
	unwindTo        // the same for a tail call
)

func (b *body) exit(ip int, s *state, how int) string {
	if !b.emitting {
		return ""
	}
	key := fmt.Sprintf("%d %d %s", how, ip, s.key())
	if label := b.exits[key]; label != "" {
		return label
	}
	label := fmt.Sprintf("X%d", len(b.exits))
	b.exits[key] = label
	main := b.out
	b.out = &strings.Builder{}
	defer func() {
		b.exitCode = append(b.exitCode, label+":\n"+b.out.String())
		b.out = main
	}()
	for _, slot := range sortedSlots(s.globals) {
		if s.globals[slot].typed() {
			b.line("if d%d { vm.CompiledStoreGlobal(%d, %s) }", slot, slot, s.globals[slot].box(globalVar(slot, s.globals[slot])))
		}
	}
	if b.direct {
		result := b.program.direct[b.fn].result
		if how == unwindTo {
			b.line("return %s, false", result.zero())
			return label
		}
		b.line("at = %d", ip)
		// Operands first: one may still read a slot that the next lines store to.
		for i, o := range s.stack {
			b.line("%s = %s", b.carried(i), o.kind.box(o.expr))
		}
		if b.inArray {
			for slot, k := range s.locals {
				if k.typed() {
					b.line("%s = %s", b.local(slot), k.box(localVar(slot, k)))
				}
			}
			b.line("an = %d", b.unit.locals+len(s.stack))
			b.deepest = max(b.deepest, len(s.stack))
		}
		b.line("goto %s", b.finish(s, how))
		return label
	}
	for slot, k := range s.locals {
		if k.typed() {
			b.line("%s = %s", b.local(slot), k.box(localVar(slot, k)))
		}
	}
	for _, o := range s.stack {
		b.line("vm.CompiledPush(%s)", o.kind.box(o.expr))
	}
	if how == unwind {
		b.line("return vm.CompiledCallFailed(%d)", ip)
	} else {
		b.line("return %d", ip)
	}
	return label
}

// finish is the code that hands a direct function over to the VM; one copy serves every exit with the same variables, or each exit would add a store of all of them.
func (b *body) finish(s *state, how int) string {
	helper := "CompiledFinish"
	if how == unwind {
		helper = "CompiledAfter"
	}
	tries := "nil"
	if len(s.tries) > 0 {
		tries = fmt.Sprintf("%#v", s.tries)
	}
	var values strings.Builder
	if b.inArray {
		values.WriteString(", F[:an]...")
	} else {
		for slot, k := range s.locals {
			value := b.local(slot)
			if k.typed() {
				value = k.box(localVar(slot, k))
			}
			values.WriteString(", " + value)
		}
		for i := range s.stack {
			values.WriteString(", " + b.carried(i))
		}
	}
	call := fmt.Sprintf("vm.%s(bytecode.CompiledAt{Fn: %d, IP: at, Locals: %d, Handlers: %s}, d%s)", helper, b.fn, b.unit.locals, tries, values.String())
	switch b.program.direct[b.fn].result {
	case intKind:
		call = "vm.CompiledInt(" + call + ")"
	case float:
		call = "vm.CompiledFloat(" + call + ")"
	case boolean:
		call = "vm.CompiledBool(" + call + ")"
	}
	label := b.finishes[call]
	if label == "" {
		label = fmt.Sprintf("T%d", len(b.finishes))
		b.finishes[call] = label
		b.exitCode = append(b.exitCode, label+":\nreturn "+call+"\n")
	}
	return label
}

// carried is where an exit leaves operand i for the code it shares.
func (b *body) carried(i int) string {
	if b.inArray {
		return b.local(b.unit.locals + i)
	}
	return fmt.Sprintf("e%dv", i)
}

func (k kind) zero() string {
	switch k {
	case intKind, float:
		return "0"
	case boolean:
		return "false"
	}
	return "runtime.VMValueNull"
}

// local is the slot itself, as the VM would read it.
func (b *body) local(slot int) string {
	if b.inArray {
		return fmt.Sprintf("F[%d]", slot)
	}
	if b.direct {
		return fmt.Sprintf("v%d", slot)
	}
	return fmt.Sprintf("L[%d]", slot)
}

func global(slot int) string { return fmt.Sprintf("G[%d]", slot) }

func (b *body) storeGlobal(slot int, k kind) {
	b.line("if d%d { vm.CompiledStoreGlobal(%d, %s); d%d = false }", slot, slot, k.box(globalVar(slot, k)), slot)
}

// computes reports whether most of the unit's work is on numbers.
func (u *unit) computes() bool {
	count := 0
	for _, ip := range u.reach {
		op := u.chunk.Instructions[ip].Op
		_, arithmetic := intOps[op]
		_, compares := comparisons[op]
		if arithmetic || compares || op == bytecode.OpJumpIfLocalCmpIntConst || op == bytecode.OpJumpIfLocalCmpIntGlobal || op == bytecode.OpJumpIfModNotZero || op == bytecode.OpJumpIfModZero {
			count++
		}
	}
	return 4*count >= len(u.reach)
}

// recursive reports whether the unit can be reached again through calls that compiled code makes.
func (p *program) recursive(u *unit) bool {
	seen := map[int]bool{}
	for work := []*unit{u}; len(work) > 0; {
		next := work[len(work)-1]
		work = work[:len(work)-1]
		for _, ip := range next.reach {
			for _, callee := range p.callees(&p.chunk.Instructions[ip]) {
				if callee == u.fn {
					return true
				}
				if !seen[callee] {
					seen[callee] = true
					work = append(work, p.units[callee+1])
				}
			}
		}
	}
	return false
}

const (
	minimumRun = 8
	callWeight = 20
)

// Everywhere makes compiled code run wherever at least three instructions follow, to test it.
var Everywhere bool

// chooseEntries picks the places where enough compiled code follows to repay entering it.
func (b *body) chooseEntries() []int {
	candidates := map[int]bool{}
	for _, ip := range b.starts {
		candidates[ip] = true
	}
	for ip := range b.headers {
		candidates[ip] = true
	}
	for _, ip := range b.reach {
		if !b.handles(ip) || mayEnter(&b.chunk.Instructions[ip]) {
			for _, next := range b.next(ip) {
				candidates[next] = true
			}
		}
	}
	var entries []int
	for ip := range candidates {
		if b.handles(ip) && b.index[ip] >= 0 && b.worthwhile(ip) {
			entries = append(entries, ip)
		}
	}
	slices.Sort(entries)
	return entries
}

// onVM reports whether compiled code only hands the instruction to the VM.
func (b *body) onVM(ip int) bool {
	instruction := &b.chunk.Instructions[ip]
	return inPlace[instruction.Op] && !b.covers(instruction)
}

// covers reports whether an instruction that the VM may have to run has a faster form here.
func (b *body) covers(i *bytecode.Instruction) bool {
	_, leaf := b.program.leaf(i)
	return leaf || b.program.foreign(i) || b.program.callees(i) != nil || b.plainNew(i) || b.program.invokes(i)
}

// worthwhile reports whether enough compiled code follows ip, next to what stays with the VM; at the top level, which runs once, only a loop is enough.
func (b *body) worthwhile(ip int) bool {
	seen := map[int]bool{ip: true}
	work := []int{ip}
	total, onVM, loops := 0, 0, false
	for len(work) > 0 && len(seen) < 1000 {
		ip := work[len(work)-1]
		work = work[:len(work)-1]
		if Everywhere || !b.onVM(ip) {
			total++
		} else {
			onVM++
		}
		if i := &b.chunk.Instructions[ip]; b.program.callees(i) != nil || b.program.invokes(i) {
			total += callWeight
		}
		for _, next := range b.next(ip) {
			loops = loops || seen[next] && next <= ip
			if !seen[next] && b.handles(next) {
				seen[next] = true
				work = append(work, next)
			}
		}
	}
	if Everywhere {
		return loops || total >= 3
	}
	return total >= 2*onVM && (loops || total >= minimumRun && b.fn >= 0)
}

// isVariable reports a name that generated code uses for a variable it does not declare itself.
func isVariable(name string) bool {
	switch name {
	case "ti", "tf", "tb", "tv", "xi", "yi", "ok", "nx", "bp", "at", "an", "vn":
		return true
	}
	last := len(name) - 1
	return isNumbered(name, "vd") || last > 1 && strings.Contains("ifbv", name[last:]) && isNumbered(name[:last], "lsuge")
}

func variableType(name string) string {
	switch name[0] {
	case 'v':
		return "runtime.VMValue"
	case 'd', 'o':
		return "bool"
	case 'n', 'b', 'a':
		return "int"
	}
	return kind(name[len(name)-1]).goType()
}

var errUnderflow = errors.New("compiled call reads below its own stack")

// assemble puts the function together, leaving out labels nothing goes to.
func (b *body) assemble(name string) string {
	text := b.out.String()
	used := map[string]bool{}
	note := func(code string) {
		for {
			_, after, found := strings.Cut(code, "goto ")
			if !found {
				return
			}
			end := strings.IndexFunc(after, func(r rune) bool { return !isWord(byte(r)) })
			if end < 0 {
				end = len(after)
			}
			used[after[:end]] = true
			code = after[end:]
		}
	}
	note(text)
	for left := b.exitCode; len(left) > 0; {
		var unused []string
		for _, code := range left {
			if label, _, _ := strings.Cut(code, ":"); used[label] {
				text += code
				note(code)
			} else {
				unused = append(unused, code)
			}
		}
		if len(unused) == len(left) {
			break
		}
		left = unused
	}
	var out strings.Builder
	parameters := map[string]bool{}
	if b.direct {
		info := b.program.direct[b.fn]
		fmt.Fprintf(&out, "func %s(vm *bytecode.VM, d int", name)
		for slot, k := range info.params {
			p := fmt.Sprintf("v%d", slot)
			if k.typed() {
				p = localVar(slot, k)
			}
			parameters[p] = true
			fmt.Fprintf(&out, ", %s %s", p, k.goType())
		}
		fmt.Fprintf(&out, ") (%s, bool) {\n", info.result.goType())
	} else {
		fmt.Fprintf(&out, "func %s(vm *bytecode.VM, entry int) int {\n", name)
	}
	names := map[string]bool{}
	eachWord(text, func(word string) {
		if !names[word] && !parameters[word] && isVariable(word) {
			names[word] = true
		}
	})
	sorted := make([]string, 0, len(names))
	for v := range names {
		sorted = append(sorted, v)
	}
	slices.Sort(sorted)
	for _, v := range sorted {
		fmt.Fprintf(&out, "var %s %s\n_ = %s\n", v, variableType(v), v)
	}
	if b.inArray {
		fmt.Fprintf(&out, "var F [%d]runtime.VMValue\n_ = F\n", b.unit.locals+b.deepest)
		for slot, k := range b.program.direct[b.fn].params {
			if !k.typed() {
				fmt.Fprintf(&out, "F[%d] = v%d\n", slot, slot)
			}
		}
	}
	decline := "return bytecode.CompiledDeclined"
	if b.direct {
		decline = "panic(\"globals are missing\")"
	}
	if !b.direct {
		if b.unit.locals > 0 && (strings.Contains(text, "L[") || strings.Contains(text, "L = ")) {
			fmt.Fprintf(&out, "locals := vm.CompiledLocals(%d)\nif locals == nil { %s }\nL := (*[%d]runtime.VMValue)(locals)\n", b.unit.locals, decline, b.unit.locals)
		}
		if reads, writes := b.calleeGlobals(); reads || writes {
			fmt.Fprintf(&out, "if vm.CompiledGlobals(%d) == nil { %s }\n", b.chunk.GlobalCount, decline)
		}
		if b.calls {
			out.WriteString("d := vm.CompiledCallBudget()\n")
		}
	}
	if strings.Contains(text, "G[") || strings.Contains(text, "G = ") {
		fmt.Fprintf(&out, "globals := vm.CompiledGlobals(%d)\nif globals == nil { %s }\nG := (*[%d]runtime.VMValue)(globals)\n", b.globals, decline, b.globals)
	}
	if !b.direct {
		out.WriteString("switch entry {\n")
	}
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if label, isLabel := strings.CutSuffix(line, ":"); isLabel && isNumbered(label, "LXYZDVT") && !used[label] {
			continue
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	out.WriteString("}\n")
	return out.String()
}

func isWord(c byte) bool {
	return c == '_' || '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// eachWord calls visit with each name in text that does not belong to a string or a selector.
func eachWord(text string, visit func(word string)) {
	for i := 0; i < len(text); i++ {
		if text[i] == '"' {
			for i++; i < len(text) && text[i] != '"'; i++ {
				if text[i] == '\\' {
					i++
				}
			}
			continue
		}
		start := i
		for i < len(text) && isWord(text[i]) {
			i++
		}
		if i > start && (start == 0 || text[start-1] != '.') {
			visit(text[start:i])
		}
		if i > start {
			i--
		}
	}
}

// isNumbered reports a name made of one of the letters and a number.
func isNumbered(name, letters string) bool {
	if len(name) < 2 || !strings.Contains(letters, name[:1]) {
		return false
	}
	for _, c := range name[1:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
