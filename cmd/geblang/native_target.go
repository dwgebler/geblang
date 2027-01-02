package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"geblang/internal/enginesrc"
)

// nativeTargets are the platforms a native program can be built for.
var nativeTargets = enginesrc.Targets

type nativeTarget struct{ os, arch string }

func hostTarget() nativeTarget { return nativeTarget{runtime.GOOS, runtime.GOARCH} }

func (t nativeTarget) String() string { return t.os + "/" + t.arch }

func parseNativeTarget(value string) (nativeTarget, error) {
	name := strings.ToLower(value)
	if goos, arch, ok := strings.Cut(name, "/"); ok && slices.Contains(nativeTargets, name) {
		return nativeTarget{goos, arch}, nil
	}
	return nativeTarget{}, fmt.Errorf("unknown --target %q; use one of %s", value, strings.Join(nativeTargets, ", "))
}

// outputPath adds .exe for Windows, which does not run a program without an extension.
func (t nativeTarget) outputPath(path string) string {
	if t.os == "windows" && filepath.Ext(path) == "" {
		return path + ".exe"
	}
	return path
}
