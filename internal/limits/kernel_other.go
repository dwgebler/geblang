//go:build !linux

package limits

import "time"

func limitKernelCPU(time.Duration) {}

func limitKernelMemory(int64) {}
