package limits

import (
	"bytes"
	"os"
	"strconv"
	"syscall"
	"time"
)

const (
	// kernelCPUGrace leaves the watcher time to end the process with its own exit code first.
	kernelCPUGrace = 2 * time.Second
	// kernelMemoryFactor leaves room for one large step, such as splitting a string that fills the limit, so the watcher ends the program with the right exit code.
	kernelMemoryFactor = 16
	// kernelMemorySlack covers address space the runtime holds without using it.
	kernelMemorySlack = 1 << 30
	// maxKernelMemory keeps the ceiling's sum in range; no machine has this much.
	maxKernelMemory = 1 << 50
)

// limitKernelCPU has the kernel kill the process if it is too busy to stop itself.
func limitKernelCPU(limit time.Duration) {
	lowerRlimit(syscall.RLIMIT_CPU, uint64((limit+kernelCPUGrace+time.Second-1)/time.Second))
}

// limitKernelMemory makes the kernel refuse memory far past the limit, which ends the process with a Go "out of memory" error.
func limitKernelMemory(limit int64) {
	if held := dataBytes(); held > 0 && limit < maxKernelMemory {
		lowerRlimit(syscall.RLIMIT_DATA, uint64(held+kernelMemoryFactor*limit+kernelMemorySlack))
	}
}

func lowerRlimit(resource int, value uint64) {
	var current syscall.Rlimit
	if syscall.Getrlimit(resource, &current) != nil || value >= current.Max {
		return
	}
	_ = syscall.Setrlimit(resource, &syscall.Rlimit{Cur: min(value, current.Cur), Max: value})
}

// dataBytes is the size of the process's private writable memory, which RLIMIT_DATA counts.
func dataBytes() int64 {
	status, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	_, rest, _ := bytes.Cut(status, []byte("VmData:"))
	fields := bytes.Fields(rest)
	if len(fields) == 0 {
		return 0
	}
	kilobytes, err := strconv.ParseInt(string(fields[0]), 10, 64)
	if err != nil {
		return 0
	}
	return kilobytes << 10
}
