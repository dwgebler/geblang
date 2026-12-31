//go:build unix

package sigexit

import (
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"syscall"
	"testing"
	"time"
)

const claimOrderChild = "SIGEXIT_CLAIM_ORDER_CHILD"

// The child handles each signal itself and gives the claim back straight away, as a program that exits from its handler does.
func TestClaim_ReleasedAfterHandlingASignal_LeavesTheProcessAlive(t *testing.T) {
	if os.Getenv(claimOrderChild) != "" {
		runtime.GOMAXPROCS(1)
		OnExit(func() {})
		for range 200 {
			ch := make(chan os.Signal, 1)
			signal.Notify(ch, syscall.SIGTERM)
			release := Claim(syscall.SIGTERM)
			if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			<-ch
			release()
			signal.Stop(ch)
			time.Sleep(time.Millisecond)
		}
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), claimOrderChild+"=1")

	out, err := cmd.CombinedOutput()

	if err != nil {
		t.Fatalf("the child ended with %v: %s", err, out)
	}
}

func TestClaim_Released_LetsTheNextSignalEndTheProcess(t *testing.T) {
	if os.Getenv(claimOrderChild) != "" {
		OnExit(func() {})
		Claim(syscall.SIGTERM)()
		_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(10 * time.Second)
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$")
	cmd.Env = append(os.Environ(), claimOrderChild+"=1")

	_ = cmd.Run()

	status := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if !status.Signaled() || status.Signal() != syscall.SIGTERM {
		t.Fatalf("the child ended with status %#x", status)
	}
}
