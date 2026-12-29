//go:build unix

package sigexit

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"
)

// TestMain lets the test binary stand in for a program that a signal ends.
func TestMain(m *testing.M) {
	mode := os.Getenv("SIGEXIT_PROGRAM")
	if mode == "" {
		os.Exit(m.Run())
	}
	remove := OnExit(func() { fmt.Println("cleaned") })
	OnExit(func() { fmt.Println("cleaned") })
	switch mode {
	case "removed":
		remove()
	case "stuck":
		OnExit(func() { select {} })
	case "claimed", "released":
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGTERM)
		release := Claim(syscall.SIGTERM)
		if mode == "released" {
			release()
			release()
			break
		}
		fmt.Println("ready")
		<-ch
		time.Sleep(50 * time.Millisecond)
		fmt.Println("own handler")
		os.Exit(4)
	case "settles":
		OnExit(func() { time.Sleep(100 * time.Millisecond) })
		fmt.Println("ready")
		for !ending.Load() {
			time.Sleep(time.Millisecond)
		}
		Settle()
		os.Exit(5)
	}
	fmt.Println("ready")
	time.Sleep(time.Minute)
	os.Exit(6)
}

func TestOnExit_RunsBeforeTheSignalEndsTheProcess(t *testing.T) {
	const term, interrupt, hangup = syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP
	cases := []struct {
		mode, output string
		sig          syscall.Signal
		exit         int
	}{
		{"plain", "cleaned\ncleaned\n", term, -1},
		{"plain", "cleaned\ncleaned\n", interrupt, -1},
		{"plain", "cleaned\ncleaned\n", hangup, -1},
		{"removed", "cleaned\n", term, -1},
		{"stuck", "cleaned\ncleaned\n", term, -1},
		{"claimed", "own handler\n", term, 4},
		{"claimed", "cleaned\ncleaned\n", interrupt, -1},
		{"released", "cleaned\ncleaned\n", term, -1},
		{"settles", "cleaned\ncleaned\n", term, -1},
	}
	for _, tc := range cases {
		t.Run(tc.mode+" "+tc.sig.String(), func(t *testing.T) {
			output, status := runProgram(t, exec.Command(os.Args[0]), tc.mode, tc.sig)

			if output != tc.output || status.ExitStatus() != tc.exit || (tc.exit == -1 && status.Signal() != tc.sig) {
				t.Fatalf("ended with status %#x and output %q", status, output)
			}
		})
	}
}

func TestOnExit_LeavesAnIgnoredSignalIgnored(t *testing.T) {
	cmd := exec.Command("sh", "-c", `trap '' INT; exec "$0"`, os.Args[0])
	cmd.Env = append(os.Environ(), "SIGEXIT_PROGRAM=plain")
	program, out := startProgram(t, cmd)

	_ = program.Process.Signal(syscall.SIGINT)
	time.Sleep(100 * time.Millisecond)
	_ = program.Process.Signal(syscall.SIGKILL)

	rest, _ := io.ReadAll(out)
	_ = program.Wait()
	status := program.ProcessState.Sys().(syscall.WaitStatus)
	if status.Signal() != syscall.SIGKILL || len(rest) != 0 {
		t.Fatalf("ended with status %#x and output %q", status, rest)
	}
}

func startProgram(t *testing.T, cmd *exec.Cmd) (*exec.Cmd, *bufio.Reader) {
	t.Helper()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	out := bufio.NewReader(stdout)
	if line, err := out.ReadString('\n'); line != "ready\n" {
		t.Fatalf("program did not get ready: %q %v", line, err)
	}
	return cmd, out
}

func runProgram(t *testing.T, cmd *exec.Cmd, mode string, sig syscall.Signal) (string, syscall.WaitStatus) {
	t.Helper()
	cmd.Env = append(os.Environ(), "SIGEXIT_PROGRAM="+mode)
	program, out := startProgram(t, cmd)
	if err := program.Process.Signal(sig); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(out)
	_ = program.Wait()
	return string(rest), program.ProcessState.Sys().(syscall.WaitStatus)
}
