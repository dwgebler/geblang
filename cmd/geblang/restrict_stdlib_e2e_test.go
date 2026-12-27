package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The modules restricted mode leaves loadable; a module that starts or stops loading must be listed here on purpose.
const restrictLoadableStdlib = `
async.atomic async.channel async.io async.rate async.scope async.stream async.sync async.tasks
cli.color cli.command cli.widgets config datetime.period deque file functools i18n jsonl llm.agent
llm.contract llm.scripted lrucache mailparse maps mcp.protocol mcp.session mcp.stdio mcp.uritemplate
messaging.contract messaging.managed money option pathlib priorityq profiler result schema.validator
seq store streams strings testing.assertions time.scheduler time.stopwatch vectorstore`

func TestStdlibModulesUnderRestrictedMode(t *testing.T) {
	isolatedBytecodeCache(t)
	root := filepath.Join("..", "..", "stdlib")
	var program, want strings.Builder
	program.WriteString(restrictProbeHeader)
	loadable := map[string]bool{}
	for _, name := range strings.Fields(restrictLoadableStdlib) {
		loadable[name] = true
	}
	var modules []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".gb" {
			return err
		}
		rel, err := filepath.Rel(root, path)
		modules = append(modules, strings.ReplaceAll(filepath.ToSlash(strings.TrimSuffix(rel, ".gb")), "/", "."))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range modules {
		fmt.Fprintf(&program, "probe(%q, func(): void { import %s as m; });\n", name, name)
		if loadable[name] {
			fmt.Fprintf(&want, "%s returned\n", name)
		} else {
			fmt.Fprintf(&want, "%s denied\n", name)
		}
	}
	dir := writeProject(t, map[string]string{"main.gb": program.String()})
	summary := func(out string) string {
		lines := strings.SplitAfter(out, "\n")
		for i, line := range lines {
			if label, message, ok := strings.Cut(line, " denied: module "); ok && strings.Contains(message, "is not available in restricted mode (pure)") {
				lines[i] = label + " denied\n"
			}
		}
		return strings.Join(lines, "")
	}

	vm, _ := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "main.gb")
	eval, _ := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "main.gb")
	checked, _ := runCLI(t, dir, nil, "check", "--restrict", "pure", "main.gb")

	if len(modules) < 80 || summary(vm) != want.String() {
		t.Fatalf("VM, %d modules: %s", len(modules), firstDifference(summary(vm), want.String()))
	}
	if eval != vm {
		t.Fatalf("evaluator against VM: %s", firstDifference(eval, vm))
	}
	if got, denied := strings.Count(checked, "error[restricted]"), len(modules)-len(loadable); got != denied {
		t.Fatalf("check reports %d modules, the run denies %d:\n%s", got, denied, checked)
	}
}

func TestStdlibWrappersCannotReachTheHost(t *testing.T) {
	isolatedBytecodeCache(t)
	dir := writeProject(t, map[string]string{
		"secret.txt": "TOP SECRET",
		"main.gb": restrictProbeHeader + `import async;
import async.io as aio;
import config;
import file;
import jsonl;
import mcp.stdio as stdio;
import pathlib;
import profiler;
import streams;
import time;
probe("file.open", func(): void { file.open("secret.txt"); });
probe("file.File", func(): void { file.File("secret.txt"); });
probe("pathlib", func(): void { pathlib.Path("secret.txt").exists(); });
probe("streams", func(): void { streams.open("secret.txt"); });
probe("async.io", func(): void { await aio.readText("secret.txt"); });
probe("config", func(): void { config.load({"files": ["secret.txt"]}); });
probe("mcp.stdio", func(): void { stdio.serve(func(dict<string, any> m, any s, any n): any { return null; }); });
probe("profiler", func(): void { with (p = profiler.Profile()) { } });
`,
	})
	denied := func(label, member string) string {
		return label + " denied: " + member + denialSuffix
	}
	want := denied("file.open", "io.open") + denied("file.File", "io.open") + denied("pathlib", "io.exists") + denied("streams", "io.open") +
		denied("async.io", "io.readText") + denied("config", "sys.cwd") + denied("mcp.stdio", "io.stdin") + denied("profiler", "profiler.snapshot")

	vm, _ := runCLI(t, dir, nil, "run", "--vm-strict", "--restrict", "pure", "main.gb")
	eval, _ := runCLI(t, dir, nil, "run", "--disable-vm", "--restrict", "pure", "main.gb")

	if vm != want {
		t.Fatalf("VM output:\n%s\nwant:\n%s", vm, want)
	}
	if eval != want {
		t.Fatalf("evaluator output:\n%s\nwant:\n%s", eval, want)
	}
}
