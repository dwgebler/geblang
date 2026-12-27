package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"geblang/internal/modules"
	"geblang/internal/profiling"
)

func runResolve(args []string) {
	profiling.Exit(resolveCommand(args, os.Stdout, os.Stderr))
}

func resolveCommand(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("resolve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	explain := flags.Bool("explain", false, "show candidate paths and manifests")
	strict := flags.Bool("strict", false, "fail when multiple files provide the module")
	from := flags.String("from", "", "resolve an import written in this file or directory (default: the --entry file, else the current directory)")
	entry := flags.String("entry", "", "also search the folder of this program's entry file, as running it does")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 1 {
		fmt.Fprintln(stderr, "usage: geblang resolve [--explain] [--strict] [--from path] [--entry file] <module>")
		return 2
	}
	importer := *from
	if importer == "" {
		importer = *entry
	}
	start, err := importFolder(importer)
	if err != nil {
		fmt.Fprintln(stderr, "resolve:", err)
		return 1
	}
	paths := []string{start}
	if *entry != "" {
		root, err := importFolder(*entry)
		if err != nil {
			fmt.Fprintln(stderr, "resolve:", err)
			return 1
		}
		paths = append(paths, root)
	}
	resolver := modules.NewImportResolver(start, paths)
	result, resolveErr := resolver.Explain(flags.Arg(0))
	if *explain {
		if manifest, err := resolver.FindManifest(start); err == nil && manifest != nil {
			fmt.Fprintln(stdout, "manifest:", manifest.Path)
		}
		for _, candidate := range result.Candidates {
			status := "missing"
			if candidate.Exists {
				status = "shadowed"
				if candidate.Path == result.Path {
					status = "selected"
				}
			}
			fmt.Fprintf(stdout, "%s: %s (%s)\n", status, candidate.Path, candidate.Origin)
			if candidate.Manifest != "" {
				fmt.Fprintln(stdout, "  manifest:", candidate.Manifest)
			}
		}
		if shadowed := resolver.ShadowedSource(flags.Arg(0)); shadowed != "" {
			fmt.Fprintf(stdout, "shadowed: %s (project file hidden by the reserved built-in)\n", shadowed)
		}
	}
	if resolveErr != nil {
		fmt.Fprintln(stderr, "resolve:", resolveErr)
		return 1
	}
	for _, diagnostic := range result.Diagnostics {
		fmt.Fprintln(stderr, "warning: remaining candidates could not be inspected:", diagnostic)
	}
	if result.Native {
		fmt.Fprintln(stdout, "builtin:", result.Module)
	} else {
		fmt.Fprintln(stdout, result.Path)
	}
	if result.Ambiguous() {
		fmt.Fprintf(stderr, "warning: module %q has multiple providers; the first matching file is selected\n", result.Module)
		if *strict {
			return 1
		}
	}
	return 0
}

// importFolder is the folder that the file or folder at path searches first.
func importFolder(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return abs, nil
	}
	return filepath.Dir(abs), nil
}
