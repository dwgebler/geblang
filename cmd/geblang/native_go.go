package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"geblang/internal/gotool"

	"github.com/mattn/go-isatty"
)

// nativeGo finds the Go that native builds use and offers to install it when it is missing.
type nativeGo struct {
	required     string
	dir          string
	url          string
	in           io.Reader
	out          io.Writer
	interactive  bool
	allowInstall bool
}

func newNativeGo(allowInstall bool) nativeGo {
	return nativeGo{
		required:     gotool.Required(),
		dir:          gotool.ManagedDir(),
		url:          gotool.DownloadURL,
		in:           os.Stdin,
		out:          os.Stderr,
		interactive:  isTerminalFile(os.Stdin) && isTerminalFile(os.Stderr),
		allowInstall: allowInstall,
	}
}

// isTerminalFile also accepts Git Bash on Windows, whose terminal is a pipe.
func isTerminalFile(file *os.File) bool {
	return isatty.IsTerminal(file.Fd()) || isatty.IsCygwinTerminal(file.Fd())
}

var errGoMissing = errors.New("no suitable Go toolchain")

func (g nativeGo) locate() (*gotool.Toolchain, error) {
	found, rejected := gotool.Find(g.required, g.dir)
	if found != nil {
		return found, nil
	}
	fmt.Fprintf(g.out, "Native builds need %s.\n", g.requirement())
	if len(rejected) == 0 {
		fmt.Fprintln(g.out, "No Go installation was found on this computer.")
	}
	for _, tool := range rejected {
		fmt.Fprintf(g.out, "  %s\n", tool.Describe())
	}
	if chosen := os.Getenv(gotool.EnvPath); chosen != "" {
		fmt.Fprintf(g.out, "%s names that command. Point it at a suitable one, or unset it.\n", gotool.EnvPath)
		return nil, errGoMissing
	}
	canInstall := g.required != "" && g.dir != ""
	if !canInstall || !g.allowInstall && (!g.interactive || !g.confirm()) {
		g.instructions(canInstall)
		return nil, errGoMissing
	}
	return g.install()
}

func (g nativeGo) requirement() string {
	if g.required == "" {
		return "a Go toolchain"
	}
	return "Go " + gotool.Display(g.required) + " or later"
}

func (g nativeGo) confirm() bool {
	fmt.Fprintf(g.out, "\nGeblang can download the official Go %s from go.dev (about 70 MB, 280 MB unpacked) into\n  %s\n", gotool.Display(g.required), filepath.Join(g.dir, g.required))
	fmt.Fprint(g.out, "Only native builds use it. Your own Go and your PATH stay as they are.\nInstall it now? [Y/n] ")
	line, err := bufio.NewReader(g.in).ReadString('\n')
	if err != nil {
		fmt.Fprintln(g.out)
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(line))
	return answer == "" || answer == "y" || answer == "yes"
}

// goPackageCommands are install commands whose package follows current Go releases, by operating system.
var goPackageCommands = map[string][][]string{
	"darwin":  {{"brew", "install", "go"}, {"port", "install", "go"}},
	"windows": {{"winget", "install", "GoLang.Go"}, {"scoop", "install", "go"}, {"choco", "install", "golang"}},
	"linux":   {{"snap", "install", "go", "--classic"}, {"pacman", "-S", "go"}, {"brew", "install", "go"}},
}

// goInstallCommand returns the first command whose package manager is on this computer, or "".
func goInstallCommand(goos string, lookPath func(string) (string, error)) string {
	for _, command := range goPackageCommands[goos] {
		if _, err := lookPath(command[0]); err != nil {
			continue
		}
		line := strings.Join(command, " ")
		if command[0] == "snap" || command[0] == "pacman" || command[0] == "port" {
			line = "sudo " + line
		}
		return line
	}
	return ""
}

func (g nativeGo) instructions(canInstall bool) {
	system := map[string]string{"darwin": "macOS", "linux": "Linux", "windows": "Windows"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	fmt.Fprintf(g.out, "\nTo set up Go on %s (%s), do one of these, then build again:\n", system, runtime.GOARCH)
	if canInstall {
		fmt.Fprintln(g.out, "  - Let Geblang install its own copy:  geblang build --native --install-go")
	}
	if command := goInstallCommand(runtime.GOOS, exec.LookPath); command != "" {
		fmt.Fprintf(g.out, "  - Use your package manager:          %s\n", command)
	}
	fmt.Fprintln(g.out, "  - Install it yourself:               https://go.dev/doc/install")
	fmt.Fprintf(g.out, "  - Use a Go you already have:         set %s to the path of its go command\n", gotool.EnvPath)
	fmt.Fprintln(g.out, "\nPlain `geblang build` needs no Go.")
}

func (g nativeGo) install() (*gotool.Toolchain, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	name := "Go " + gotool.Display(g.required)
	fmt.Fprintf(g.out, "Downloading %s from go.dev\n", name)
	installer := gotool.Installer{URL: g.url, Dir: g.dir, Client: &http.Client{Transport: transport}}
	if g.interactive {
		shown := int64(-1)
		installer.Progress = func(done, total int64) {
			if percent := done * 100 / total; percent != shown {
				shown = percent
				fmt.Fprintf(g.out, "\r  %3d%% of %d MB", percent, total>>20)
				if percent == 100 {
					fmt.Fprintln(g.out, "\nChecking and unpacking")
				}
			}
		}
	}
	root, err := installer.Install(ctx, g.required)
	if err != nil {
		if g.interactive {
			fmt.Fprintln(g.out)
		}
		if ctx.Err() != nil {
			return nil, errors.New("Go was not installed: interrupted")
		}
		fmt.Fprintf(g.out, "%s was not installed: %v\n", name, err)
		g.instructions(false)
		return nil, errGoMissing
	}
	fmt.Fprintf(g.out, "Installed %s in %s\n", name, root)
	found, _ := gotool.Find(g.required, g.dir)
	if found == nil {
		return nil, errGoMissing
	}
	return found, nil
}

type doctorNativeBuild struct {
	Required string            `json:"requiredGo,omitempty"`
	Go       *gotool.Toolchain `json:"go,omitempty"`
}

func nativeBuildReport() *doctorNativeBuild {
	required := gotool.Required()
	found, _ := gotool.Find(required, gotool.ManagedDir())
	return &doctorNativeBuild{Required: gotool.Display(required), Go: found}
}

// runNativeCheck reports whether native builds can run here, without building anything; checkOnly also rules out the offer to install.
func runNativeCheck(g nativeGo, out io.Writer, checkOnly bool) int {
	if checkOnly {
		g.interactive, g.allowInstall = false, false
	}
	tool, err := g.locate()
	if err != nil {
		if !errors.Is(err, errGoMissing) {
			fmt.Fprintf(g.out, "geblang build --native: %v\n", err)
		}
		return 1
	}
	fmt.Fprintf(out, "Native builds are ready: Go %s at %s\n", gotool.Display(tool.Version), tool.Path)
	return 0
}
