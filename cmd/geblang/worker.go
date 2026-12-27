package main

import (
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"geblang/internal/native"
)

var workerModuleName = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^[A-Za-z_][A-Za-z_0-9]*(\.[A-Za-z_][A-Za-z_0-9]*)*$`)
})

func runWorkerCommand(args []string, stdout, stderr io.Writer) (int, error) {
	entry := ""
	mode := executionAuto
	trace := false
	var allowFFI, forwarded []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			forwarded = append(forwarded, args[i+1:]...)
			break
		}
		if name, _, _ := strings.Cut(args[i], "="); limitFlag(name) != "" {
			return 2, fmt.Errorf("worker: limits are not supported; write an option of the program after --")
		}
		if _, ok, err := (&restrictFlags{}).take(args, i); ok || err != nil {
			return 2, fmt.Errorf("worker: restricted mode is not supported; write an option of the program after --")
		}
		switch args[i] {
		case "--entry":
			if entry != "" || i+1 >= len(args) || !workerModuleName().MatchString(args[i+1]) {
				return 2, fmt.Errorf("worker: --entry requires one canonical module name")
			}
			i++
			entry = args[i]
		case "--disable-vm":
			mode = executionEvaluatorOnly
		case "--vm-strict", "--vm":
			mode = executionVMStrict
		case "--trace-exec":
			trace = true
		case "--allow-ffi":
			if i+1 >= len(args) {
				return 2, fmt.Errorf("worker: --allow-ffi requires a library pattern")
			}
			i++
			allowFFI = append(allowFFI, args[i])
		case "--allow-process-control":
			native.SetProcessControlEnabled(true)
		case "--allow-onnx":
			native.SetOnnxEnabled(true)
		case "--allow-browser":
			native.SetBrowserEnabled(true)
		case "--help", "-h":
			printHelp(stdout, "worker")
			return 0, nil
		default:
			forwarded = append(forwarded, args[i])
		}
	}
	if entry == "" {
		return 2, fmt.Errorf("worker: specify --entry module.name")
	}
	if err := refuseRestriction("worker", moduleEntryPath()); err != nil {
		return 2, err
	}
	code, err := runModule(entry, forwarded, mode, trace, allowFFI, stdout, stderr)
	if err != nil && code == 0 {
		code = 1
	}
	return code, err
}
