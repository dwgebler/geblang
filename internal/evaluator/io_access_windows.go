//go:build windows

package evaluator

import "os"

func pathAccessible(path string, write bool) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if !write {
		if info.IsDir() {
			_, err = os.ReadDir(path)
			return err == nil
		}
		file, err := os.Open(path)
		if err != nil {
			return false
		}
		return file.Close() == nil
	}
	if info.Mode().Perm()&0o200 == 0 {
		return false
	}
	if info.IsDir() {
		return true
	}
	file, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return false
	}
	return file.Close() == nil
}
