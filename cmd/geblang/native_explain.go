package main

import (
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"geblang/internal/bundle"
	"geblang/internal/gocompile"
)

// counts returns how many functions of the program there are, have a compiled form, and have nothing left to the VM.
func (p nativeProgram) counts(library bool) (all, compiled, whole int) {
	for i, functions := range p.Functions {
		if strings.HasPrefix(p.modules[i], "stdlib/") != library || p.repeated(i) {
			continue
		}
		for _, f := range functions {
			all++
			if f.Compiled {
				compiled++
			}
			if f.Compiled && len(f.Left) == 0 {
				whole++
			}
		}
	}
	return all, compiled, whole
}

// repeated reports a module that is also in the bundle as its entry.
func (p nativeProgram) repeated(i int) bool {
	return slices.Contains(p.modules, strings.TrimSuffix(p.modules[i], ".gbc")+bundle.EntryChunkSuffix)
}

func (p nativeProgram) summary() string {
	all, compiled, _ := p.counts(false)
	if all == compiled {
		return fmt.Sprintf("Compiled all of the program's functions (%d)", all)
	}
	return fmt.Sprintf("Compiled %d of the program's %d functions; the others run on the VM, and --native --explain says why", compiled, all)
}

// explainNative writes what a native build would leave to the VM.
func explainNative(files map[string][]byte, out io.Writer) error {
	program, err := compileProgram(files)
	if err != nil {
		return err
	}
	for i, name := range program.modules {
		if strings.HasPrefix(name, "stdlib/") || program.repeated(i) {
			continue
		}
		shown := false
		for _, f := range program.Functions[i] {
			if f.Compiled && len(f.Left) == 0 {
				continue
			}
			if !shown {
				fmt.Fprintln(out, moduleSource(name))
				shown = true
			}
			explainFunction(f, out)
		}
	}
	all, compiled, whole := program.counts(false)
	fmt.Fprintf(out, "%s: %d compiled completely, %d in part, %d run on the VM\n", countFunctions(all), whole, compiled-whole, all-compiled)
	if all, compiled, whole := program.counts(true); all > 0 {
		fmt.Fprintf(out, "standard library: %s: %d compiled completely, %d in part, %d run on the VM\n", countFunctions(all), whole, compiled-whole, all-compiled)
	}
	return nil
}

func countFunctions(n int) string {
	if n == 1 {
		return "1 function"
	}
	return fmt.Sprintf("%d functions", n)
}

func moduleSource(name string) string {
	name = strings.TrimSuffix(strings.TrimSuffix(name, bundle.EntryChunkSuffix), filepath.Ext(name))
	return strings.TrimPrefix(strings.TrimPrefix(name, "src/"), bundledEntryFolder+"/") + ".gb"
}

func explainFunction(f gocompile.Function, out io.Writer) {
	status := "runs on the VM"
	if f.Compiled {
		status = "compiled, except"
	}
	if f.Reason != "" {
		status += ": " + f.Reason
	}
	fmt.Fprintf(out, "  %s (line %d) %s\n", f.Name, f.Line, status)
	left := slices.Clone(f.Left)
	slices.SortStableFunc(left, func(a, b gocompile.Left) int { return cmp.Compare(a.Line, b.Line) })
	for _, l := range left {
		fmt.Fprintf(out, "    line %d: %s\n", l.Line, l.What)
	}
}
