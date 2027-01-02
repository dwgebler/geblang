package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"

	"geblang/internal/bytecode"
	"geblang/internal/enginesrc"
	"geblang/internal/gocompile"
	"geblang/internal/gotool"
	"geblang/internal/privdir"
)

// buildRuntime returns the executable a program is added to, and the path its messages name.
func buildRuntime(path string, compile bool, target nativeTarget, goSetup nativeGo, files map[string][]byte) ([]byte, string, error) {
	if compile {
		program, err := compileProgram(files)
		if err != nil {
			return nil, "", err
		}
		for _, err := range program.Skipped {
			fmt.Fprintf(goSetup.out, "warning: %v; it runs on the VM\n", err)
		}
		data, err := compileEngine(target, goSetup, program.Files)
		if err == nil {
			fmt.Fprintln(goSetup.out, program.summary())
		}
		return data, "for " + target.String(), err
	}
	if path == "" {
		self, err := os.Executable()
		if err != nil {
			return nil, "", fmt.Errorf("get executable: %w", err)
		}
		path = self
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, path, fmt.Errorf("read runtime %s: %w", path, err)
	}
	return enginesrc.Detach(data), path, nil
}

// nativeProgram is a compiled bundle; Modules are the bytecode files in the order of Functions.
type nativeProgram struct {
	gocompile.Program
	modules []string
}

// compileProgram returns the Go form of the bytecode in a bundle's files.
func compileProgram(files map[string][]byte) (nativeProgram, error) {
	var names []string
	var chunks []bytecode.Chunk
	for _, name := range slices.Sorted(maps.Keys(files)) {
		if filepath.Ext(name) != ".gbc" {
			continue
		}
		chunk, err := bytecode.Decode(files[name])
		if err != nil {
			return nativeProgram{}, fmt.Errorf("read the bytecode of %s: %w", name, err)
		}
		names = append(names, name)
		chunks = append(chunks, chunk)
	}
	return nativeProgram{gocompile.Generate("compiled", "geblang/internal/compiled", chunks), names}, nil
}

// compileEngine compiles the Geblang runtime and program for target from the source attached to this executable.
func compileEngine(target nativeTarget, goSetup nativeGo, program []gocompile.File) ([]byte, error) {
	self, err := os.Executable()
	if err != nil {
		return nil, fmt.Errorf("get executable: %w", err)
	}
	archive, err := enginesrc.Read(self)
	if errors.Is(err, enginesrc.ErrNotAttached) {
		return nil, errors.New("this geblang was built without its source, which native builds need; use an official release, or run `go run ./cmd/sourcepack <path to geblang>` in the Geblang source folder")
	}
	if err != nil {
		return nil, fmt.Errorf("read the Geblang source in %s: %w", self, err)
	}
	tool, err := goSetup.locate()
	if err != nil {
		return nil, err
	}
	root := privdir.UserRoot()
	if root == "" {
		return nil, errors.New("no folder only this user can write is available for the Geblang source")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	source, err := enginesrc.Unpack(ctx, filepath.Join(root, "source"), archive)
	if err == nil {
		var engine []byte
		if engine, err = goBuildEngine(ctx, tool, source, target, goSetup, program); err == nil {
			return engine, nil
		}
	}
	if ctx.Err() != nil {
		return nil, errors.New("interrupted")
	}
	return nil, err
}

// compilersAtOnce bounds the memory of a build, where Go would start a compiler for every processor.
const compilersAtOnce = 4

func goBuildEngine(ctx context.Context, tool *gotool.Toolchain, source string, target nativeTarget, goSetup nativeGo, program []gocompile.File) ([]byte, error) {
	work, err := os.MkdirTemp("", "geblang-native-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(work)
	engine := filepath.Join(work, "engine")
	overlay, err := programOverlay(work, source, program)
	if err != nil {
		return nil, err
	}
	built := filepath.Join(source, ".built-"+target.os+"-"+target.arch+"-"+tool.Version)
	note := ""
	if _, err := os.Stat(built); err != nil {
		note = "; the first time takes a minute or so"
	}
	fmt.Fprintf(goSetup.out, "Compiling for %s%s\n", target, note)

	build := exec.CommandContext(ctx, tool.Path, "build", "-v", "-p", strconv.Itoa(min(runtime.NumCPU(), compilersAtOnce)), "-trimpath", "-buildvcs=false", "-ldflags=-s -w -funcalign=64", "-overlay", overlay, "-o", engine, "./cmd/geblang")
	build.Dir = source
	build.Env = append(gotool.Environ(), "GOFLAGS=-mod=vendor", "GOWORK=off", "GOPROXY=off", "GOOS="+target.os, "GOARCH="+target.arch, "CGO_ENABLED=0")
	messages, err := runGoBuild(build, goSetup)
	if err != nil {
		return nil, fmt.Errorf("go build: %w\n%s", err, messages)
	}
	_ = os.WriteFile(built, nil, 0o600)
	return os.ReadFile(engine)
}

// programOverlay makes Go see the program's source in the unpacked Geblang source, which stays as it is for other builds.
func programOverlay(work, source string, program []gocompile.File) (string, error) {
	replace := map[string]string{}
	for n, file := range program {
		generated := filepath.Join(work, fmt.Sprintf("program%d.go", n))
		if err := os.WriteFile(generated, file.Source, 0o600); err != nil {
			return "", err
		}
		replace[filepath.Join(source, "internal", "compiled", filepath.FromSlash(file.Name))] = generated
	}
	overlay, err := json.Marshal(map[string]any{"Replace": replace})
	if err != nil {
		return "", err
	}
	path := filepath.Join(work, "overlay.json")
	return path, os.WriteFile(path, overlay, 0o600)
}

var goPackageLine = regexp.MustCompile(`^[\w.~+/-]+$`)

// runGoBuild counts the packages `go build -v` names and returns its other output.
func runGoBuild(build *exec.Cmd, goSetup nativeGo) (string, error) {
	output, err := build.StderrPipe()
	if err != nil {
		return "", err
	}
	if err := build.Start(); err != nil {
		return "", err
	}
	var messages bytes.Buffer
	count := 0
	for lines := bufio.NewReader(output); ; {
		line, readErr := lines.ReadBytes('\n')
		if goPackageLine.Match(bytes.TrimSpace(line)) {
			count++
			if goSetup.interactive {
				fmt.Fprintf(goSetup.out, "\r  %d packages", count)
			}
		} else {
			messages.Write(line)
		}
		if readErr != nil {
			if readErr != io.EOF {
				messages.WriteString(readErr.Error())
			}
			break
		}
	}
	if goSetup.interactive && count > 0 {
		fmt.Fprintln(goSetup.out)
	}
	return messages.String(), build.Wait()
}
