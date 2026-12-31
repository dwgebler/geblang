package native

import "syscall"

// statfsBlockSize is the unit of the block counts: Frsize, which can differ from the preferred I/O size in Bsize.
func statfsBlockSize(fs *syscall.Statfs_t) uint64 {
	if fs.Frsize > 0 {
		return uint64(fs.Frsize)
	}
	return uint64(fs.Bsize)
}
