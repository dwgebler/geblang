//go:build windows

package native

import (
	"os"
	"strings"

	"golang.org/x/sys/windows"
)

// RealPath resolves every link in p to the path of the file it names; on Windows that includes junctions, which filepath.EvalSymlinks leaves in place.
func RealPath(p string) (string, error) {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return "", err
	}
	// Zero access rights only query the file, so no read permission is needed.
	h, err := windows.CreateFile(name, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return "", &os.PathError{Op: "realpath", Path: p, Err: err}
	}
	defer windows.CloseHandle(h)
	return finalPathName(h)
}

func finalPathName(h windows.Handle) (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	for {
		// Flags 0 request FILE_NAME_NORMALIZED with a drive-letter (VOLUME_NAME_DOS) path.
		n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			name := windows.UTF16ToString(buf[:n])
			if rest, ok := strings.CutPrefix(name, `\\?\UNC\`); ok {
				return `\\` + rest, nil
			}
			return strings.TrimPrefix(name, `\\?\`), nil
		}
		buf = make([]uint16, n)
	}
}
