package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"

	"geblang/internal/formatter"
	"geblang/internal/profiling"
)

func runFmt(args []string) {
	// --clean = minimal form, --strip-comments = drop comments, --stdin = read stdin / write stdout (used by the VS Code extension).
	var opts formatter.Options
	stdin, checkOnly := false, false
	var paths []string
	for _, arg := range args {
		switch arg {
		case "--clean":
			opts.Clean = true
		case "--strip-comments":
			opts.StripComments = true
		case "--check":
			checkOnly = true
		case "--stdin", "-":
			stdin = true
		default:
			if strings.HasPrefix(arg, "--") {
				fmt.Fprintf(os.Stderr, "fmt: unknown option %s\n", arg)
				profiling.Exit(2)
			}
			paths = append(paths, arg)
		}
	}

	if stdin {
		if len(paths) != 0 || checkOnly {
			fmt.Fprintln(os.Stderr, "fmt: --stdin does not take file arguments or --check")
			profiling.Exit(2)
		}
		src, err := io.ReadAll(os.Stdin)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fmt:", err)
			profiling.Exit(1)
		}
		out, err := formatter.FormatWithOptions(src, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fmt:", err)
			profiling.Exit(1)
		}
		if _, err := os.Stdout.Write(out); err != nil {
			fmt.Fprintln(os.Stderr, "fmt:", err)
			profiling.Exit(1)
		}
		return
	}

	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "fmt: no files specified")
		fmt.Fprintln(os.Stderr, "usage: geblang fmt [--check] [--clean] [--strip-comments] <file-or-dir> [...] | geblang fmt [...] --stdin")
		profiling.Exit(2)
	}

	exitCode := 0
	for _, arg := range paths {
		files, err := discoverGeblangFiles(arg)
		if err != nil {
			fmt.Fprintln(os.Stderr, "fmt:", err)
			exitCode = 1
			continue
		}
		for _, path := range files {
			src, err := os.ReadFile(path)
			if err != nil {
				fmt.Fprintln(os.Stderr, "fmt:", err)
				exitCode = 1
				continue
			}
			out, err := formatter.FormatWithOptions(src, opts)
			if err != nil {
				fmt.Fprintf(os.Stderr, "fmt: %s: %v\n", path, err)
				exitCode = 1
				continue
			}
			if bytes.Equal(src, out) {
				continue
			}
			if checkOnly {
				fmt.Println(path)
				exitCode = 1
				continue
			}
			if err := os.WriteFile(path, out, 0644); err != nil {
				fmt.Fprintln(os.Stderr, "fmt:", err)
				exitCode = 1
			}
		}
	}
	if exitCode != 0 {
		profiling.Exit(exitCode)
	}
}
