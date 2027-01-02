package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"geblang/internal/check"
	"geblang/internal/enginesrc"
)

var attachSource = sync.OnceValues(func() ([]byte, error) {
	archive := filepath.Join(sharedBinDir, "source.zip")
	pack := exec.Command("go", "run", "./cmd/sourcepack", "-o", archive)
	pack.Dir = filepath.Join("..", "..")
	if out, err := pack.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("%w\n%s", err, out)
	}
	return os.ReadFile(archive)
})

// geblangWithSource is a copy of the CLI under test that can make native builds.
func geblangWithSource(t *testing.T) string {
	t.Helper()
	archive, err := attachSource()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(buildGeblangBinary(t, false))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(t.TempDir(), "geblang"+executableSuffix())
	if err := os.WriteFile(bin, data, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := enginesrc.Attach(bin, archive); err != nil {
		t.Fatal(err)
	}
	return bin
}

func executableSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

func nativeBuildCommand(bin string, args ...string) *exec.Cmd {
	return exec.Command(bin, append([]string{"build", "--native"}, args...)...)
}

const dynamicApp = `module app;
import io;
import reflect;
import async;
import shapes;
from shapes import Shape;

class Square extends Shape {
    int side;
    func Square(int side) { parent("square"); this.side = side; }
    func area(): int { return this.side * this.side; }
}

func squares(int limit): generator<int> {
    for (int i = 1; i <= limit; i++) { yield i * i; }
}

export func main(list<string> args): int {
    any shape = Square(args.length() + 1);
    io.println("${shape.describe()} ${shape.area()}");
    io.println("${reflect.fields(Square).length()}");
    list<func(int): int> steps = [(int n) => n + 1, (int n) => n * 10];
    int total = 0;
    for (int n in squares(4)) { for (step in steps) { total += step(n); } }
    io.println("${total} ${await async.run(() => total / 4)}");
    try { shape.missing(); } catch (Error e) { io.println(e.message); }
    return 7;
}
`

const shapesModule = `module shapes;
export class Shape {
    string name;
    func Shape(string name) { this.name = name; }
    func describe(): string { return "a ${this.name}"; }
}
`

func TestNativeBuild_ProgramBehavesAsUnderTheVM(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	bin := geblangWithSource(t)
	dir := t.TempDir()
	for name, text := range map[string]string{"app.gb": dynamicApp, "shapes.gb": shapesModule} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, wantErr := exec.Command(bin, filepath.Join(dir, "app.gb"), "x", "y").CombinedOutput()

	out := filepath.Join(t.TempDir(), "app"+executableSuffix())
	text, err := nativeBuildCommand(bin, "--entry", "app", "--out", out, dir).CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, text)
	}
	got, gotErr := exec.Command(out, "x", "y").CombinedOutput()

	if !bytes.Contains(want, []byte("a square 9")) || !bytes.Equal(got, want) {
		t.Errorf("built program printed\n%s\nwant\n%s", got, want)
	}
	if exitStatus(gotErr) != 7 || exitStatus(wantErr) != 7 {
		t.Errorf("exit %v, want %v", gotErr, wantErr)
	}
}

func TestNativeBuild_WithoutAttachedSource_SaysWhatToDo(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte("export func main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	text, err := nativeBuildCommand(buildGeblangBinary(t, false), "--entry", "app", "--out", filepath.Join(dir, "app"), dir).CombinedOutput()

	if err == nil || !strings.Contains(string(text), "sourcepack") {
		t.Fatalf("%v\n%s", err, text)
	}
}

func TestBuild_BundledProgram_LeavesTheAttachedSourceOut(t *testing.T) {
	bin := geblangWithSource(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte("import io;\nexport func main() { io.println(\"hi\"); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "app"+executableSuffix())

	if text, err := exec.Command(bin, "build", "--entry", "app", "--out", out, dir).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, text)
	}

	plain, err := os.Stat(buildGeblangBinary(t, false))
	if err != nil {
		t.Fatal(err)
	}
	built, err := os.Stat(out)
	if err != nil {
		t.Fatal(err)
	}
	if extra := built.Size() - plain.Size(); extra > 1<<20 {
		t.Errorf("the program is %d bytes larger than geblang without its source", extra)
	}
	if text, err := exec.Command(out).CombinedOutput(); err != nil || strings.TrimSpace(string(text)) != "hi" {
		t.Errorf("%v\n%s", err, text)
	}
}

func exitStatus(err error) int {
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	if err != nil {
		return -1
	}
	return 0
}

// nativeSuiteFlags are the capabilities the language suite needs.
func nativeSuiteFlags() []string {
	var flags []string
	for _, lib := range []string{"libm.so.*", "libc.so.*", "libsqlite3*", "libzstd*", "libsystemd*", "libmagic*", "libncursesw*", "libncurses*", "libtinfo*", "libc.dylib", "libm.dylib", "libSystem*"} {
		flags = append(flags, "--allow-ffi", lib)
	}
	return flags
}

const (
	suiteMarker     = "native-suite:"
	suiteRunning    = "GEBLANG_NATIVE_SUITE_RUNNING"
	suiteTimeLimit  = 2 * time.Minute
	suiteOwnCommand = "sys.executable()"
)

// suiteNotBuildable lists the test files that cannot pass as built programs, and why.
var suiteNotBuildable = map[string]string{
	"sys_bundledir_test.gb":              "checks what sys.bundleDir returns outside a built program",
	"lazy_import_parse_error_test.gb":    "imports a broken module, which geblang build refuses",
	"lazy_import_semantic_error_test.gb": "imports a broken module, which geblang build refuses",
}

// suiteProgram turns a test file into a program that runs its test classes and prints their counts.
func suiteProgram(path string) (program, skip string, err error) {
	if reason := suiteNotBuildable[filepath.Base(path)]; reason != "" {
		return "", reason, nil
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	parsed, err := parseOnly(string(source))
	if err != nil {
		return "", "", err
	}
	if _, merged := check.SameModuleTestProgram(path, parsed, check.NewDefaultResolver(path)); merged {
		return "", "is merged into the module it tests, which only geblang test does", nil
	}
	if strings.Contains(string(source), suiteOwnCommand) {
		return "", "tests the geblang command, which " + suiteOwnCommand + " does not name in a built program", nil
	}
	var text strings.Builder
	text.Write(source)
	text.WriteString("\nimport test as __geb_test;\nimport io as __geb_io;\nimport sys as __geb_sys;\n")
	// A program that starts itself would otherwise run its tests, and so itself, without end.
	fmt.Fprintf(&text, "if (__geb_sys.getenv(\"%[1]s\") == \"1\") { __geb_sys.exit(99); }\n__geb_sys.setenv(\"%[1]s\", \"1\");\n", suiteRunning)
	for i, class := range testClasses(parsed, parsed, check.NewDefaultResolver(path)) {
		fmt.Fprintf(&text, "let __r%d = __geb_test.run(%s, {});\n", i, class)
		fmt.Fprintf(&text, "__geb_io.println(\"%s%s ${__r%d[\"passed\"]} ${__r%d[\"failed\"]} ${__r%d[\"skipped\"]}\");\n", suiteMarker, class, i, i, i)
		fmt.Fprintf(&text, "for (__f in __r%d[\"failures\"] as list<any>) { __geb_io.println(\"failed: ${__f}\"); }\n", i)
	}
	text.WriteString("export func main(): void {}\n")
	return text.String(), "", nil
}

type suiteCount struct {
	Class                   string
	Passed, Failed, Skipped int
}

func suiteCounts(output []byte) ([]suiteCount, error) {
	var counts []suiteCount
	for line := range strings.Lines(string(output)) {
		_, text, ok := strings.Cut(line, suiteMarker)
		if !ok {
			continue
		}
		var count suiteCount
		if _, err := fmt.Sscan(text, &count.Class, &count.Passed, &count.Failed, &count.Skipped); err != nil {
			return nil, err
		}
		counts = append(counts, count)
	}
	return counts, nil
}

// TestNativeBuild_LanguageSuite builds every language test file as a native program; run it with GEBLANG_NATIVE_SUITE=1, or parts of file names, separated by commas, for some of the files.
func TestNativeBuild_LanguageSuite(t *testing.T) {
	pattern := os.Getenv("GEBLANG_NATIVE_SUITE")
	if pattern == "" {
		t.Skip("set GEBLANG_NATIVE_SUITE=1 to build the whole language suite")
	}
	suite := newNativeSuite(t)
	var files []string
	err := filepath.WalkDir(filepath.Join(suite.root, "tests"), func(path string, entry fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, "_test.gb") && (pattern == "1" || slices.ContainsFunc(strings.Split(pattern, ","), func(part string) bool { return strings.Contains(filepath.ToSlash(path), part) })) {
			files = append(files, path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	slots := make(chan struct{}, max(1, runtime.GOMAXPROCS(0)/3))
	var mu sync.Mutex
	var total suiteCount
	t.Run("files", func(t *testing.T) {
		for _, file := range files {
			name, _ := filepath.Rel(suite.root, file)
			t.Run(filepath.ToSlash(name), func(t *testing.T) {
				t.Parallel()
				slots <- struct{}{}
				defer func() { <-slots }()
				for _, count := range suite.runFile(t, file) {
					mu.Lock()
					total.Passed += count.Passed
					total.Skipped += count.Skipped
					mu.Unlock()
				}
			})
		}
	})
	t.Logf("%d files: %d passed, %d skipped", len(files), total.Passed, total.Skipped)
}

// suiteFolder prefers memory, because the suite writes a program of about 50 MB for every test file.
func suiteFolder(t *testing.T) string {
	t.Helper()
	if info, err := os.Stat("/dev/shm"); err == nil && info.IsDir() {
		if dir, err := os.MkdirTemp("/dev/shm", "geblang-suite-"); err == nil {
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
			return dir
		}
	}
	return t.TempDir()
}

type nativeSuite struct{ bin, engine, root, work string }

// newNativeSuite compiles the runtime and copies the programs it will be given.
func newNativeSuite(t *testing.T) nativeSuite {
	t.Helper()
	archive, err := attachSource()
	if err != nil {
		t.Fatal(err)
	}
	work := suiteFolder(t)
	source, err := enginesrc.Unpack(context.Background(), filepath.Join(work, "source"), archive)
	if err != nil {
		t.Fatal(err)
	}
	setup := newNativeGo(false)
	tool, err := setup.locate()
	if err != nil {
		t.Fatal(err)
	}
	engine, err := goBuildEngine(context.Background(), tool, source, hostTarget(), setup, nil)
	if err != nil {
		t.Fatal(err)
	}
	suite := nativeSuite{bin: buildGeblangBinary(t, false), engine: filepath.Join(work, "engine"), root: filepath.Join(work, "repo"), work: work}
	if err := os.WriteFile(suite.engine, engine, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"tests", "stdlib", "examples"} {
		if err := os.CopyFS(filepath.Join(suite.root, name), os.DirFS(filepath.Join("..", "..", name))); err != nil {
			t.Fatal(err)
		}
	}
	// Some tests run ./geblang.
	if err := os.Symlink(suite.bin, filepath.Join(suite.root, "geblang"+executableSuffix())); err != nil {
		t.Fatal(err)
	}
	return suite
}

func (s nativeSuite) runFile(t *testing.T, file string) []suiteCount {
	t.Helper()
	program, skip, err := suiteProgram(file)
	if err != nil {
		t.Fatal(err)
	}
	if skip != "" {
		t.Skip(skip)
	}
	entry := strings.TrimSuffix(filepath.Base(file), ".gb") + "_native"
	path := filepath.Join(filepath.Dir(file), entry+".gb")
	if err := os.WriteFile(path, []byte(program), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	temp, err := os.MkdirTemp(s.work, "run-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(temp)
	out := filepath.Join(temp, "program"+executableSuffix())
	env := append(os.Environ(), "TMPDIR="+temp, "TMP="+temp, "TEMP="+temp)
	run := func(name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), suiteTimeLimit)
		defer cancel()
		command := exec.CommandContext(ctx, name, args...)
		command.Dir, command.Env, command.WaitDelay = s.root, env, 5*time.Second
		return command.CombinedOutput()
	}

	build := append([]string{"build", "--runtime", s.engine, "--entry", entry, "--out", out}, nativeSuiteFlags()...)
	if text, err := run(s.bin, append(build, filepath.Dir(file))...); err != nil {
		t.Fatalf("build: %v\n%s", err, text)
	}
	gotText, gotErr := run(out)
	wantText, wantErr := run(s.bin, append(nativeSuiteFlags(), path)...)
	got, gotParse := suiteCounts(gotText)
	want, wantParse := suiteCounts(wantText)
	if err := errors.Join(gotErr, wantErr, gotParse, wantParse); err != nil || !slices.Equal(got, want) {
		t.Fatalf("the built program counted %v, geblang run %v (%v)\nbuilt program:\n%s\ngeblang run:\n%s", got, want, err, gotText, wantText)
	}
	if slices.ContainsFunc(got, func(c suiteCount) bool { return c.Failed > 0 }) {
		t.Logf("fails the same way under geblang run, outside geblang test:\n%s", gotText)
	}
	return got
}
