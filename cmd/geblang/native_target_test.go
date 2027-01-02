package main

import (
	"bytes"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseNativeTarget_AcceptsOnlySupportedPlatforms(t *testing.T) {
	for _, name := range append([]string{"Windows/AMD64"}, nativeTargets...) {
		if got, err := parseNativeTarget(name); err != nil || got.String() != strings.ToLower(name) {
			t.Errorf("%s: got %s, %v", name, got, err)
		}
	}
	for _, name := range []string{"", "windows", "amd64", "linux/", "linux/386", "linux/amd64/v3", "plan9/amd64"} {
		if got, err := parseNativeTarget(name); err == nil {
			t.Errorf("%q was accepted as %s", name, got)
		}
	}
}

func TestNativeTarget_OutputPath_AddsExeOnlyForWindowsWithoutExtension(t *testing.T) {
	cases := []struct{ target, out, want string }{
		{"windows/amd64", "build/app", "build/app.exe"},
		{"windows/arm64", "build/app.exe", "build/app.exe"},
		{"windows/amd64", "build.d/app", "build.d/app.exe"},
		{"linux/amd64", "build/app", "build/app"},
		{"darwin/arm64", "build/app", "build/app"},
	}
	for _, c := range cases {
		target, err := parseNativeTarget(c.target)
		if err != nil {
			t.Fatal(err)
		}

		if got := target.outputPath(c.out); got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.target, c.out, got, c.want)
		}
	}
}

func machineOf(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader := bytes.NewReader(data)
	if file, err := elf.NewFile(reader); err == nil {
		return "linux " + file.Machine.String()
	}
	if file, err := macho.NewFile(reader); err == nil {
		return "darwin " + file.Cpu.String()
	}
	if file, err := pe.NewFile(reader); err == nil {
		return map[uint16]string{pe.IMAGE_FILE_MACHINE_AMD64: "windows amd64", pe.IMAGE_FILE_MACHINE_ARM64: "windows arm64"}[file.Machine]
	}
	return "unknown"
}

func TestBuildNative_Target_ProducesThatPlatformsProgram(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping native build e2e in -short mode")
	}
	bin := geblangWithSource(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "app.gb"), []byte("import io;\nexport func main() { io.println(\"hi\"); }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct{ target, file, machine string }{
		{"linux/arm64", "app", "linux EM_AARCH64"},
		{"darwin/arm64", "app", "darwin CpuArm64"},
		{"windows/amd64", "app.exe", "windows amd64"},
	}
	for _, c := range cases {
		t.Run(c.target, func(t *testing.T) {
			out := t.TempDir()

			text, err := exec.Command(bin, "build", "--native", "--target", c.target, "--entry", "app", "--out", filepath.Join(out, "app"), dir).CombinedOutput()

			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			if got := machineOf(t, filepath.Join(out, c.file)); got != c.machine {
				t.Fatalf("got a program for %s, want %s", got, c.machine)
			}
		})
	}
}

func TestBuild_NativeOnlyFlagsWithoutNative_AreRefused(t *testing.T) {
	bin := buildGeblangBinary(t, false)
	for _, flags := range [][]string{{"--target", "linux/arm64"}, {"--check"}, {"--install-go"}} {
		text, err := exec.Command(bin, append([]string{"build", "--entry", "app", "--out", "x"}, flags...)...).CombinedOutput()

		if err == nil || !strings.Contains(string(text), "--native") {
			t.Errorf("%v: %v\n%s", flags, err, text)
		}
	}
}
