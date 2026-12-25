package bytecode

import "sync/atomic"

// CountChainWalks runs f and reports how many call chain walks it made.
func CountChainWalks(f func()) int64 {
	var walks atomic.Int64
	chainWalks.Store(&walks)
	defer chainWalks.Store(nil)
	f()
	return walks.Load()
}
