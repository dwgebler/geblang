package native

// DiskUsage is the size in bytes of the filesystem holding a path, and how much of it is used and still free for this user.
type DiskUsage struct {
	Total, Used, Available uint64
}
