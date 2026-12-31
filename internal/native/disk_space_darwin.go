package native

import "syscall"

func statfsBlockSize(fs *syscall.Statfs_t) uint64 {
	return uint64(fs.Bsize)
}
