// Package gocompile turns compiled bytecode into Go source that works on the VM's own values and hands back to the VM for anything it does not cover.
package gocompile

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"
)

// program is one chunk being compiled.
type program struct {
	chunk  *bytecode.Chunk
	number int
	units  []*unit
	direct map[int]*directInfo
	others *declarations
	sites  map[int]int // number of each call site, by instruction

	functions []Function
}

// directInfo describes a function that compiled code calls as a Go function.
type directInfo struct {
	params        []kind
	checked       []bool // the parameter's type needs the VM's check
	captured      int    // leading parameters that are cells
	method        bool   // the first parameter is the receiver
	constructor   bool
	result        kind
	checkedResult bool
	readsGlobals  bool
	writesGlobals bool
	source        string
}

// declared holds the modules that declare each name; manyModules stands for more than one.
type declared map[string]int

const manyModules = -1

func (d declared) add(name string, chunk int) {
	if other, exists := d[name]; exists && other != chunk {
		chunk = manyModules
	}
	d[name] = chunk
}

func (d declared) elsewhere(name string, chunk int) bool {
	other, exists := d[name]
	return exists && other != chunk
}

// declarations are the names that the program's own modules declare, unlike those of built-in values.
type declarations struct{ functions, methods declared }

func findDeclared(chunks []bytecode.Chunk) *declarations {
	found := &declarations{declared{}, declared{}}
	for i := range chunks {
		for _, export := range chunks[i].Exports {
			if export.FunctionIndex >= 0 {
				found.functions.add(export.Name, i)
			}
		}
		for _, class := range chunks[i].Classes {
			for name := range class.Methods {
				found.methods.add(name, i)
			}
		}
	}
	return found
}

// File is a generated Go file; Name is its path below the folder of the package that imports them all.
type File struct {
	Name   string
	Source []byte
}

// packageSize is how much source goes in one package: enough to be worth a compiler run, little enough to bound its memory.
const packageSize = 256 << 10

// Program is what Generate makes: Functions has those of each chunk, and Skipped says why any part was left out.
type Program struct {
	Files     []File
	Functions [][]Function
	Skipped   []error
}

// Generate returns the compiled form of the chunks, as a package called name with others below importPath.
func Generate(name, importPath string, chunks []bytecode.Chunk) Program {
	functions := make([][]Function, len(chunks))
	var skipped []error
	out := packages{importPath: importPath}
	others := findDeclared(chunks)
	seen := map[[32]byte]bool{}
	for number := range chunks {
		chunk := &chunks[number]
		key := chunk.CodeKey()
		if seen[key] {
			continue
		}
		seen[key] = true
		p := &program{chunk: chunk, number: number, direct: map[int]*directInfo{}, others: others}
		made := p.compile(&skipped)
		functions[number] = p.functions
		out.add(fmt.Sprintf("%d, %#v", number, key), made)
	}
	out.flush()
	files := append(out.files, File{Name: "program.go", Source: []byte(header + "package " + name + "\n\n" + out.imports.String())})
	return Program{Files: files, Functions: functions, Skipped: skipped}
}

// pieces is the Go form of a chunk: units are entered by the VM and may call the direct functions.
type pieces struct {
	direct, entries string
	units           []unitSource
}

type unitSource struct{ source, registration string }

// packages collects source in packages of a bounded size, because Go compiles each as a whole.
type packages struct {
	importPath                     string
	files                          []File
	bodies, registrations, imports strings.Builder
	needs                          string // the package with the direct functions that the collected source calls
}

// add takes the chunk's number and key as RegisterCompiled does.
func (o *packages) add(key string, made pieces) {
	size := len(made.direct)
	for _, unit := range made.units {
		size += len(unit.source)
	}
	if size == 0 {
		return
	}
	split := size > packageSize
	if split {
		o.flush()
	}
	o.bodies.WriteString(made.direct)
	register := func(units, entries string) {
		fmt.Fprintf(&o.registrations, "bytecode.RegisterCompiled(%s, []bytecode.CompiledUnit{\n%s}, map[int]bytecode.CompiledEntry{\n%s})\n", key, units, entries)
	}
	direct, units := "", ""
	if split {
		register("", made.entries)
		direct = o.flush()
		made.entries = ""
	}
	for _, unit := range made.units {
		if split && directCall.MatchString(unit.source) {
			o.needs = direct
		}
		o.bodies.WriteString(unit.source)
		units += unit.registration
		if split && o.bodies.Len() >= packageSize {
			register(units, "")
			o.flush()
			units = ""
		}
	}
	if units != "" || made.entries != "" {
		register(units, made.entries)
	}
	if split || o.bodies.Len() >= packageSize {
		o.flush()
	}
}

// flush ends the current package and returns its import path.
func (o *packages) flush() string {
	if o.registrations.Len() == 0 {
		return ""
	}
	pkg := fmt.Sprintf("p%d", len(o.files))
	needs := ""
	if o.needs != "" {
		needs = fmt.Sprintf("\n\t. %q", o.needs)
	}
	path := o.importPath + "/" + pkg
	source := fmt.Sprintf(packageText, pkg, needs, path, o.registrations.String(), o.bodies.String())
	o.files = append(o.files, File{Name: pkg + "/" + pkg + ".go", Source: takeSourceLines(source)})
	fmt.Fprintf(&o.imports, "import _ %q\n", path)
	o.bodies.Reset()
	o.registrations.Reset()
	o.needs = ""
	return path
}

const header = "// Code generated by geblang build; DO NOT EDIT.\n\n"

const packageText = header + `package %s

import (
	"math"

	"geblang/internal/bytecode"
	"geblang/internal/runtime"%s
)

var (
	_ = math.Floor
	_ runtime.VMValue
)

func init() {
bytecode.RegisterCompiledLines(%q, "` + lineTable + `")
%s}

%s`

func (p *program) directName(fn int) string { return fmt.Sprintf("D%d_%d", p.number, fn) }

// withFrames is the form of u that the VM enters. Code that runs once for each call gains too little to be worth its size.
func (p *program) withFrames(u *unit) *body {
	b := newBody(p, u, false)
	if !Everywhere && (u.fn < 0 || !u.computes() && !p.recursive(u)) {
		b.only = u.looped()
	}
	return b
}

func (p *program) compile(skipped *[]error) pieces {
	p.units = append(p.units, newUnit(p.chunk, -1))
	for i := range p.chunk.Functions {
		p.units = append(p.units, newUnit(p.chunk, i))
	}
	p.chooseDirect()
	for _, u := range p.units {
		u.solve()
	}
	p.compileDirect()
	var made pieces
	var out, table strings.Builder
	for _, u := range p.units {
		name := fmt.Sprintf("r%d_%d", p.number, u.fn+1)
		if text, entry := p.glue(u, name); text != "" && newBody(p, u, true).worthwhile(entry) {
			made.units = append(made.units, unitSource{text, fmt.Sprintf("{Name: %q, Run: %s, Entries: []int{%d}},\n", u.name, name, entry)})
			p.functions = append(p.functions, p.coverage(u, nil, true))
			continue
		}
		b := p.withFrames(u)
		text, err := b.compile(name)
		if err != nil {
			*skipped = append(*skipped, fmt.Errorf("%s: %w", u.name, err))
			continue
		}
		if u.fn >= 0 || slices.ContainsFunc(u.reach, u.looped()) {
			p.functions = append(p.functions, p.coverage(u, b, text != ""))
		}
		if text == "" {
			continue
		}
		made.units = append(made.units, unitSource{text, fmt.Sprintf("{Name: %q, Run: %s, Entries: %#v},\n", u.name, name, b.entries)})
	}
	reached := p.reachable()
	for _, fn := range slices.Sorted(maps.Keys(p.direct)) {
		if info := p.direct[fn]; reached[fn] && !info.constructor {
			out.WriteString(p.entry(fn, info))
			fmt.Fprintf(&table, "%d: e%d_%d,\n", fn, p.number, fn)
		}
	}
	p.addCalled(&out, made.units)
	made.direct, made.entries = out.String(), table.String()
	return made
}

// reachable returns the functions that the VM may call by a value, a method name or an import.
func (p *program) reachable() map[int]bool {
	reached := map[int]bool{}
	add := func(functions ...int64) {
		for _, fn := range functions {
			reached[int(fn)] = true
		}
	}
	for _, export := range p.chunk.Exports {
		add(export.FunctionIndex)
		add(export.OverloadIndices...)
	}
	for i := range p.chunk.Classes {
		for _, methods := range []map[string][]int64{p.chunk.Classes[i].Methods, p.chunk.Classes[i].StaticMethods} {
			for _, overloads := range methods {
				add(overloads...)
			}
		}
	}
	for i := range p.chunk.Instructions {
		switch instruction := &p.chunk.Instructions[i]; instruction.Op {
		case bytecode.OpMakeClosure, bytecode.OpBindFunction:
			add(instruction.Operands[0])
		case bytecode.OpMakeOverloaded:
			add(instruction.Operands...)
		}
	}
	return reached
}

var directCall = regexp.MustCompile(`\bD\d+_(\d+)\(`)

// addCalled adds the direct functions that the source in out and the units call, and those they call in turn.
func (p *program) addCalled(out *strings.Builder, units []unitSource) {
	added := map[int]bool{}
	work := []string{out.String()}
	for _, unit := range units {
		work = append(work, unit.source)
	}
	for len(work) > 0 {
		text := work[len(work)-1]
		work = work[:len(work)-1]
		for _, call := range directCall.FindAllStringSubmatch(text, -1) {
			fn, _ := strconv.Atoi(call[1])
			if info := p.direct[fn]; info != nil && !added[fn] {
				added[fn] = true
				out.WriteString(info.source)
				work = append(work, info.source)
			}
		}
	}
}

// entry is the form of a direct function that takes any arguments, for calls whose target only the VM knows.
func (p *program) entry(fn int, info *directInfo) string {
	var out strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	const decline = "return runtime.VMValueNull, false"
	line("func e%d_%d(vm *bytecode.VM, d int, a []runtime.VMValue) (runtime.VMValue, bool) {", p.number, fn)
	line("if len(a) != %d { %s }", len(info.params), decline)
	if info.readsGlobals || info.writesGlobals {
		line("if vm.CompiledGlobals(%d) == nil { %s }", p.chunk.GlobalCount, decline)
	}
	var args strings.Builder
	for i, k := range info.params {
		at := fmt.Sprintf("a[%d]", i)
		switch {
		case k.typed():
			line("if %s.Kind != %s { %s }", at, k.vmKind(), decline)
		case info.method && i == 0:
			line("if !bytecode.CompiledReceiver(%s) { %s }", at, decline)
		case info.checked[i]:
			line("if !vm.CompiledParam(%d, %d, %s) { %s }", fn, i, at, decline)
		}
		args.WriteString(", ")
		if k.typed() {
			args.WriteString(k.unbox(at))
		} else {
			args.WriteString(at)
		}
	}
	line("r, ok := %s(vm, d%s)", p.directName(fn), args.String())
	if info.result == boxed {
		line("return r, ok")
	} else {
		line("return %s, ok", info.result.box("r"))
	}
	line("}")
	return out.String()
}

// glue is how the VM runs a direct function that it has entered.
func (p *program) glue(u *unit, name string) (string, int) {
	info := p.direct[u.fn]
	if info == nil {
		return "", 0
	}
	entry := u.starts[0]
	back := slices.IndexFunc(u.reach, func(ip int) bool { return p.chunk.Instructions[ip].Op == bytecode.OpReturn })
	if back < 0 {
		return "", 0
	}
	var out, args strings.Builder
	fmt.Fprintf(&out, "func %s(vm *bytecode.VM, _ int) int {\na := vm.CompiledArguments(%d)\nif a == nil { return bytecode.CompiledDeclined }\n", name, len(info.params))
	for i, k := range info.params {
		at := fmt.Sprintf("a[%d]", i)
		if k.typed() {
			fmt.Fprintf(&out, "if %s.Kind != %s { return bytecode.CompiledDeclined }\n", at, k.vmKind())
			at = k.unbox(at)
		}
		args.WriteString(", " + at)
	}
	fmt.Fprintf(&out, "r, ok := %s(vm, vm.CompiledCallBudget()%s)%s\nreturn vm.CompiledEnter(%d, %d, %s, ok)\n}\n", p.directName(u.fn), args.String(), sourceMark(0, bytecode.CompiledLineWhole), entry, u.reach[back], info.result.box("r"))
	return out.String(), entry
}

// callees returns the functions that the instruction may call as Go functions, or nil when it always needs the VM.
func (p *program) callees(i *bytecode.Instruction) []int {
	fits := func(fn int64, params int, method, constructor bool) []int {
		if info := p.direct[int(fn)]; info != nil && p.fills(int(fn), params) && info.method == method && info.constructor == constructor && info.captured == 0 {
			return []int{int(fn)}
		}
		return nil
	}
	o := i.Operands
	switch i.Op {
	case bytecode.OpCall, bytecode.OpTailCall:
		if info := p.direct[int(o[0])]; info != nil && !info.constructor && info.captured == 0 && p.fills(int(o[0]), int(o[1])) {
			return []int{int(o[0])}
		}
	case bytecode.OpCallResolvedStatic:
		return fits(o[3], int(o[2]), false, false)
	case bytecode.OpCallResolvedMethod:
		return fits(o[0], int(o[1])+1, true, false)
	case bytecode.OpMethodCall, bytecode.OpCallGuardedMethod:
		name, ok := p.chunk.Constants[o[0]].(runtime.String)
		if !ok {
			return nil
		}
		return p.methodsNamed(strings.ToLower(name.Value), int(o[1])+1)
	case bytecode.OpConstructClass:
		if class := p.chunk.Classes[o[0]]; len(o) == 2 && len(class.ConstructorIndices) == 1 && len(class.TypeParameters) == 0 {
			return fits(class.ConstructorIndices[0], int(o[1])+1, true, true)
		}
	case bytecode.OpCallParentConstructor:
		parent := p.chunk.Classes[o[0]].ParentIndex
		if len(o) != 2 || o[1] < 0 || parent < 0 {
			return nil
		}
		if class := p.chunk.Classes[parent]; len(class.ConstructorIndices) == 1 && len(class.TypeParameters) == 0 {
			return fits(class.ConstructorIndices[0], int(o[1])+1, true, true)
		}
	}
	return nil
}

// invokes reports a call of a function value, which may be any function of the chunk.
func (p *program) invokes(i *bytecode.Instruction) bool {
	if i.Op != bytecode.OpMethodCall || p.callees(i) != nil {
		return false
	}
	name, ok := p.chunk.Constants[i.Operands[0]].(runtime.String)
	return ok && name.Value == "__invoke"
}

// pending reports a parameter whose default the function computes itself when the caller gives no value.
func (p *program) pending(fn, param int) bool {
	defaults := p.chunk.Functions[fn].DefaultConstants
	if param >= len(defaults) || defaults[param] < 0 {
		return false
	}
	_, pending := p.chunk.Constants[defaults[param]].(runtime.PendingDefault)
	return pending
}

// fills reports whether fn can be called with given arguments, its other parameters having literal defaults.
func (p *program) fills(fn, given int) bool {
	f := &p.chunk.Functions[fn]
	if given > len(f.ParamSlots) {
		return false
	}
	for i := given; i < len(f.ParamSlots); i++ {
		if i >= len(f.DefaultConstants) || f.DefaultConstants[i] < 0 {
			return false
		}
		switch p.chunk.Constants[f.DefaultConstants[i]].(type) {
		case runtime.SmallInt, runtime.Bool, runtime.Float, runtime.Null, runtime.String, runtime.PendingDefault:
		default:
			return false
		}
	}
	return true
}

// withDefaults adds the defaults of the parameters that operands leave out.
func (b *body) withDefaults(fn int, operands []operand) []operand {
	f := &b.chunk.Functions[fn]
	for i := len(operands); i < len(f.ParamSlots); i++ {
		o := operand{kind: boxed, expr: fmt.Sprintf("vm.CompiledConstant(%d)", f.DefaultConstants[i]), local: -1}
		switch v := b.chunk.Constants[f.DefaultConstants[i]].(type) {
		case runtime.SmallInt:
			o.kind, o.expr = intKind, strconv.FormatInt(v.Value, 10)
		case runtime.Bool:
			o.kind, o.expr = boolean, strconv.FormatBool(v.Value)
		case runtime.Float:
			o.kind, o.expr = float, fmt.Sprintf("math.Float64frombits(0x%x)", math.Float64bits(v.Value))
		case runtime.Null:
			o.kind, o.expr = null, ""
		}
		operands = append(operands[:i:i], o)
	}
	return operands
}

// manyMethods is how many methods of one name a call chooses between before it is left to the VM.
const manyMethods = 8

func (p *program) methodsNamed(name string, params int) []int {
	var found []int
	for c := range p.chunk.Classes {
		for _, fn := range p.chunk.Classes[c].Methods[name] {
			if info := p.direct[int(fn)]; info != nil && info.method && !info.constructor && len(info.params) == params && !slices.Contains(found, int(fn)) {
				found = append(found, int(fn))
			}
		}
	}
	if len(found) > manyMethods {
		return nil
	}
	slices.Sort(found)
	return found
}

// chooseDirect finds the functions whose every way to return stays in compiled code.
func (p *program) chooseDirect() {
	for _, u := range p.units {
		direct, constructor := p.chunk.DirectCall(int64(u.fn))
		if !direct || len(u.starts) > 1 {
			continue
		}
		f := &p.chunk.Functions[u.fn]
		info := &directInfo{captured: int(f.UpvalueCount), constructor: constructor}
		info.method = info.captured == 0 && len(f.ParamNames) > 0 && f.ParamNames[0] == "this"
		for i, typ := range f.ParamTypes {
			k, known := kindOfType(typ)
			if !known || i < info.captured || p.pending(u.fn, i) {
				k = boxed
			}
			info.params = append(info.params, k)
			info.checked = append(info.checked, (!known || p.pending(u.fn, i)) && i >= info.captured && !(i == 0 && info.method))
		}
		result, known := kindOfType(f.ReturnCheckType)
		if !known {
			result, info.checkedResult = boxed, f.ReturnCheckType != "void"
		}
		info.result = result
		p.direct[u.fn] = info
	}
}

// compileDirect generates the direct functions, dropping those that turn out to need the VM, and then those that call them.
func (p *program) compileDirect() {
	for again := true; again; {
		again = false
		p.spreadGlobals()
		for _, u := range p.units {
			info := p.direct[u.fn]
			if info == nil {
				continue
			}
			b := newBody(p, u, true)
			source, err := b.compile(p.directName(u.fn))
			if err != nil || source == "" {
				delete(p.direct, u.fn)
				again = true
				continue
			}
			info.source = source
		}
	}
}

func (p *program) spreadGlobals() {
	for fn, info := range p.direct {
		info.readsGlobals, info.writesGlobals = false, false
		for _, ip := range p.units[fn+1].reach {
			reads, write := globalOperands(&p.chunk.Instructions[ip])
			info.readsGlobals = info.readsGlobals || len(reads) > 0
			info.writesGlobals = info.writesGlobals || write >= 0
			if p.invokes(&p.chunk.Instructions[ip]) {
				info.readsGlobals, info.writesGlobals = true, true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for fn, info := range p.direct {
			for _, ip := range p.units[fn+1].reach {
				for _, callee := range p.callees(&p.chunk.Instructions[ip]) {
					callee := p.direct[callee]
					if callee.readsGlobals && !info.readsGlobals || callee.writesGlobals && !info.writesGlobals {
						info.readsGlobals = info.readsGlobals || callee.readsGlobals
						info.writesGlobals = info.writesGlobals || callee.writesGlobals
						changed = true
					}
				}
			}
		}
	}
}

// calleeGlobals reports how the functions a unit calls directly use globals.
func (b *body) calleeGlobals() (reads, writes bool) {
	for _, ip := range b.reach {
		if !b.handles(ip) {
			continue
		}
		if b.program.invokes(&b.chunk.Instructions[ip]) {
			return true, true
		}
		for _, callee := range b.program.callees(&b.chunk.Instructions[ip]) {
			reads, writes = reads || b.program.direct[callee].readsGlobals, writes || b.program.direct[callee].writesGlobals
		}
	}
	return reads, writes
}
