package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"geblang/internal/limits"
	"geblang/internal/native"
	"geblang/internal/sigexit"
)

type testFileResult struct {
	Total   int64
	Failed  int64
	Skipped int64
	Error   string
	Classes []*native.TestRun
	stdout  []byte
	stderr  []byte
	// limitCode is the exit code of the limit that ended the worker, or 0.
	limitCode int
}

func writeTestFileResult(path string, result testFileResult) error {
	data, err := json.Marshal(result)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

func runParallelTestFiles(files []string, ledgerRoots map[string]string, jobs int, args []string, set limits.Set, junit *junitReport) ([]testFileResult, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp("", "geblang-test-results-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	defer sigexit.Claim(os.Interrupt)()
	// Only this process holds the writing end, so workers read the end of the pipe once it is gone.
	life, hold, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer life.Close()
	defer hold.Close()
	if jobs > len(files) {
		jobs = len(files)
	}
	results := make([]testFileResult, len(files))
	work := make(chan int, len(files))
	for index := range files {
		work <- index
	}
	close(work)
	var workers sync.WaitGroup
	endWorkers := func() {
		stop()
		workers.Wait()
	}
	limits.OnExit(endWorkers)
	defer sigexit.OnExit(endWorkers)()
	for range jobs {
		workers.Go(func() {
			for index := range work {
				if ctx.Err() != nil {
					return
				}
				junit.start(files[index])
				resultPath := filepath.Join(dir, fmt.Sprintf("%d.json", index))
				childArgs := append(append([]string(nil), args...), "--internal-test-ledger-root", ledgerRoots[files[index]], "--internal-test-result", resultPath, files[index])
				cmd := exec.CommandContext(ctx, executable, childArgs...)
				if hasLifeline {
					cmd.ExtraFiles = []*os.File{life}
				}
				cmd.Cancel = func() error { return endWorker(cmd.Process) }
				cmd.WaitDelay = 2 * time.Second
				// Each child gets its own result protocol; user output cannot forge totals.
				var stdout, stderr bytes.Buffer
				cmd.Stdout, cmd.Stderr = &stdout, &stderr
				cmd.Env = []string{}
				for _, value := range os.Environ() {
					if !isWorkerProfileSetting(value) {
						cmd.Env = append(cmd.Env, value)
					}
				}
				runErr := cmd.Run()
				var result testFileResult
				data, readErr := os.ReadFile(resultPath)
				if readErr == nil {
					readErr = json.Unmarshal(data, &result)
				}
				if reason, limited := set.ExitReason(cmd.ProcessState.ExitCode()); limited {
					result.Error, result.limitCode = reason, cmd.ProcessState.ExitCode()
				} else if readErr != nil {
					result.Error = fmt.Sprintf("test worker produced no valid result: %v", readErr)
					if runErr != nil {
						result.Error += ": " + runErr.Error()
					}
				} else if runErr != nil && result.Error == "" && result.Failed == 0 {
					result.Error = "test worker failed: " + runErr.Error()
				}
				result.stdout, result.stderr = stdout.Bytes(), stderr.Bytes()
				results[index] = result
				// A stopped run ends its workers early; their files stay marked as running.
				if ctx.Err() == nil {
					junit.add(files[index], result)
				}
			}
		})
	}
	workers.Wait()
	sigexit.Settle()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return results, nil
}

// hasLifeline is false on Windows, where Go cannot hand a child process extra files.
const hasLifeline = goruntime.GOOS != "windows"

// endWithRunner ends this worker when the process that started it has gone.
func endWithRunner() {
	if !hasLifeline {
		return
	}
	syscall.CloseOnExec(3)
	go func() {
		if _, err := os.NewFile(3, "runner").Read(make([]byte, 1)); err == io.EOF {
			sigexit.End(syscall.SIGTERM)
		}
	}()
}

// endWorker lets a worker close what it has open; WaitDelay kills one that does not end.
func endWorker(worker *os.Process) error {
	if err := worker.Signal(syscall.SIGTERM); err != nil {
		return worker.Kill()
	}
	return nil
}

func isWorkerProfileSetting(value string) bool {
	return strings.HasPrefix(value, "GEBLANG_PROFILE=") || strings.HasPrefix(value, "GEBLANG_PPROF=") || strings.HasPrefix(value, "GEBLANG_GO_PROFILE=")
}
