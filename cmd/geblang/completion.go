package main

import (
	"fmt"
	"os"
	"sort"
	"strings"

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
    local cur
    cur="${COMP_WORDS[COMP_CWORD]}"
    if [ "${COMP_CWORD}" -eq 1 ]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    elif [ "${COMP_WORDS[1]}" = "serve" ] && [[ "${cur}" == -* ]]; then
        COMPREPLY=( $(compgen -W %q -- "${cur}") )
    else
        COMPREPLY=( $(compgen -f -- "${cur}") )
    fi
}
complete -o filenames -F _geblang_complete geblang
`, strings.Join(topLevelCommands, " "), strings.Join(serveCompletionFlags(), " "))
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
