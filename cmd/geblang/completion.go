package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

	"geblang/internal/limits"
	"geblang/internal/native"
	"geblang/internal/profiling"
)

// topLevelCommands is the canonical set of geblang subcommands and the
// single source for shell completion. A guard test keeps it in sync
// with the documented command set so completion cannot lag the CLI.
var topLevelCommands = []string{
	"run", "serve", "build", "install", "resolve", "fmt", "check", "test", "doc", "bind",
	"lsp", "dap", "doctor", "cache", "init", "completion", "licenses",
	"help", "version",
}

func runCompletion(args []string) {
	shell := ""
	if len(args) > 0 {
		shell = args[0]
	}
	switch shell {
	case "bash":
		fmt.Fprint(os.Stdout, bashCompletionScript())
	default:
		fmt.Fprintln(os.Stderr, "usage: geblang completion bash")
		fmt.Fprintln(os.Stderr, "Emit a shell completion script. Enable it with, e.g.:")
		fmt.Fprintln(os.Stderr, "  source <(geblang completion bash)")
		if shell != "" && shell != "-h" && shell != "--help" {
			fmt.Fprintf(os.Stderr, "unsupported shell %q (supported: bash)\n", shell)
		}
		profiling.Exit(2)
	}
}

func bashCompletionScript() string {
	return fmt.Sprintf(`# bash completion for geblang. Enable with:
#   source <(geblang completion bash)
_geblang_complete() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
    if [ "${prev}" = "--restrict" ]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    elif [ "${prev}" = "--grant" ]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    elif [ "${COMP_CWORD}" -eq 1 ]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    elif [ "${COMP_WORDS[1]}" = "serve" ] && [[ "${cur}" == -* ]]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    elif [[ "${cur}" == -* && "${COMP_WORDS[1]}" = "check" ]]; then
        COMPREPLY=( $(compgen -W "--restrict --grant" -- "${cur}") )
    elif [[ "${cur}" == -* && " run repl test build " == *" ${COMP_WORDS[1]} "* ]]; then
        COMPREPLY=( $(compgen -W "--restrict --grant %s" -- "${cur}") )
    else
        COMPREPLY=( $(compgen -f -- "${cur}") )
    fi
}
complete -o filenames -F _geblang_complete geblang
`, native.RestrictPresetPure, strings.Join(native.RestrictGroupNames(), " "), strings.Join(topLevelCommands, " "), strings.Join(serveCompletionFlags(), " "), "--max-"+strings.Join(limits.Names(), " --max-"))
}

func serveCompletionFlags() []string {
	var flags []string
	for name := range serveValueFlags {
		flags = append(flags, name)
	}
	for name := range serveBoolFlags {
		flags = append(flags, name)
	}
	sort.Strings(flags)
	return flags
}
