package native

import "geblang/internal/runtime"

// GoroutineID exposes the calling goroutine's id for load-time use (module-load serialization / cycle detection), never the per-call hot path.
func GoroutineID() int64 { return runtime.GoroutineID() }

func sysGoroutineID() int64 { return runtime.GoroutineID() }
