package privdir

import (
	"context"
	"os"
	"runtime"
	"time"
)

// MoveDir renames a folder, retrying on Windows because virus scanners hold new files open for a moment.
func MoveDir(ctx context.Context, from, to string) error {
	for attempt := 0; ; attempt++ {
		err := os.Rename(from, to)
		if err == nil || runtime.GOOS != "windows" || attempt == 20 || isDir(to) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
