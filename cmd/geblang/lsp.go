package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"geblang/internal/idehost"
	"geblang/internal/lsp"
	"geblang/internal/profiling"
)

func runLsp(args []string) {
	tcp := false
	port := 0
	host := "127.0.0.1"
	filtered := args[:0:0]
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--tcp":
			tcp = true
		case "--host":
			i++
			if i >= len(args) || args[i] == "" || strings.HasPrefix(args[i], "--") {
				fmt.Fprintln(os.Stderr, "lsp: --host requires an address")
				profiling.Exit(2)
			}
			host = args[i]
			if err := idehost.Check(host); err != nil {
				fmt.Fprintln(os.Stderr, "lsp:", err)
				profiling.Exit(2)
			}
			tcp = true
		case "--port":
			i++
			if i >= len(args) {
				fmt.Fprintln(os.Stderr, "lsp: --port requires a port number")
				profiling.Exit(2)
			}
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 || n > 65535 {
				fmt.Fprintf(os.Stderr, "lsp: invalid port %q\n", args[i])
				profiling.Exit(2)
			}
			port = n
			tcp = true
		default:
			filtered = append(filtered, args[i])
		}
	}
	args = filtered
	if len(args) > 0 && (args[0] == "--help" || args[0] == "-h") {
		printHelp(os.Stdout, "lsp")
		return
	}
	if tcp {
		if err := lsp.ServeTCP(os.Stdout, host, port); err != nil {
			fmt.Fprintln(os.Stderr, "lsp:", err)
			profiling.Exit(1)
		}
		return
	}
	if err := lsp.Serve(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "lsp:", err)
		profiling.Exit(1)
	}
}
