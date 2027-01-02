// Package gotool finds and installs the Go toolchain that native builds use.
package gotool

import (
	"context"
	"errors"
	"fmt"
	"go/version"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

// EnvPath names the Go command to use instead of searching for one.
const EnvPath = "GEBLANG_GO"

// Toolchain is a Go command found on this computer.
type Toolchain struct {
	Path    string `json:"path"`
	Version string `json:"version,omitempty"`
	// Problem says why native builds cannot use it; empty when they can.
	Problem string `json:"problem,omitempty"`
}

// Required returns the oldest Go release that can build this geblang's native programs, or "" for a development build of Go.
func Required() string {
	release, _, _ := strings.Cut(runtime.Version(), " ")
	if !version.IsValid(release) {
		return ""
	}
	return release
}

// Display drops the "go" prefix that release names carry.
func Display(release string) string { return strings.TrimPrefix(release, "go") }

// Find returns the first usable toolchain, or nil, with the unusable ones it met on the way.
func Find(required, managed string) (*Toolchain, []Toolchain) {
	if chosen := os.Getenv(EnvPath); chosen != "" {
		return firstUsable(required, []string{chosen})
	}
	var paths []string
	if onPath, err := exec.LookPath("go"); err == nil {
		paths = append(paths, onPath)
	}
	return firstUsable(required, append(paths, knownPaths(required, managed)...))
}

func firstUsable(required string, paths []string) (*Toolchain, []Toolchain) {
	var rejected []Toolchain
	var seen []string
	for _, path := range paths {
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			real = path
		}
		if slices.Contains(seen, real) {
			continue
		}
		seen = append(seen, real)
		tool := inspect(path, required)
		if tool.Problem == "" {
			return &tool, rejected
		}
		rejected = append(rejected, tool)
	}
	return nil, rejected
}

func inspect(path, required string) Toolchain {
	tool := Toolchain{Path: path}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "env", "GOVERSION", "GOROOT")
	// A go.mod in the working directory could make this command refuse to run.
	cmd.Dir = os.TempDir()
	cmd.Env = Environ()
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	fields := strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)
	if err != nil || len(fields) != 2 {
		tool.Problem = "does not run"
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
			tool.Problem = "does not exist"
		}
		return tool
	}
	tool.Version, _, _ = strings.Cut(strings.TrimSpace(fields[0]), " ")
	if required != "" && version.Compare(tool.Version, required) < 0 {
		tool.Problem = "is too old"
		return tool
	}
	if _, err := os.Stat(filepath.Join(strings.TrimSpace(fields[1]), "src", "runtime")); err != nil {
		tool.Problem = "has no standard library source"
	}
	return tool
}

// Environ is the process environment without the settings that would swap or misplace the chosen toolchain.
func Environ() []string {
	env := slices.DeleteFunc(os.Environ(), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(name, "GOROOT") || strings.EqualFold(name, "GOTOOLCHAIN")
	})
	return append(env, "GOTOOLCHAIN=local")
}

func command(root string) string {
	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.exe"
	}
	return filepath.Join(root, "bin", name)
}

// knownPaths lists existing Go commands outside PATH: Geblang's own, usual install folders, and releases Go downloaded for itself.
func knownPaths(required, managed string) []string {
	var roots []string
	if managed != "" && required != "" {
		roots = append(roots, filepath.Join(managed, required))
	}
	switch runtime.GOOS {
	case "windows":
		roots = append(roots, filepath.Join(os.Getenv("ProgramFiles"), "Go"), filepath.Join(os.Getenv("ProgramW6432"), "Go"), `C:\Go`)
	case "darwin":
		roots = append(roots, "/usr/local/go", "/opt/homebrew/opt/go/libexec", "/usr/local/opt/go/libexec")
	default:
		roots = append(roots, "/usr/local/go", "/usr/lib/go", "/snap/go/current")
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		roots = append(roots, filepath.Join(home, "scoop", "apps", "go", "current"))
		roots = append(roots, newestFirst(filepath.Join(home, "sdk", "go*"), "")...)
	}
	platform := "." + runtime.GOOS + "-" + runtime.GOARCH
	roots = append(roots, newestFirst(filepath.Join(moduleCache(home), "golang.org", "toolchain@v0.0.1-go*"+platform), platform)...)
	var paths []string
	for _, root := range roots {
		if path := command(root); filepath.IsAbs(path) && isFile(path) {
			paths = append(paths, path)
		}
	}
	return paths
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func moduleCache(home string) string {
	if dir := os.Getenv("GOMODCACHE"); dir != "" {
		return dir
	}
	if first := filepath.SplitList(os.Getenv("GOPATH")); len(first) > 0 && first[0] != "" {
		return filepath.Join(first[0], "pkg", "mod")
	}
	return filepath.Join(home, "go", "pkg", "mod")
}

func newestFirst(pattern, suffix string) []string {
	matches, _ := filepath.Glob(pattern)
	release := func(path string) string {
		name := strings.TrimSuffix(filepath.Base(path), suffix)
		return name[strings.LastIndex(name, "go"):]
	}
	slices.SortFunc(matches, func(a, b string) int { return version.Compare(release(b), release(a)) })
	return matches
}

// Describe says what is wrong with a rejected toolchain.
func (t Toolchain) Describe() string {
	if t.Version == "" {
		return fmt.Sprintf("%s %s", t.Path, t.Problem)
	}
	return fmt.Sprintf("Go %s at %s %s", Display(t.Version), t.Path, t.Problem)
}
