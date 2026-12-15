package upload

import (
	"errors"
	"os"
	"syscall"
)

// reserve takes the disk space at the start. Thus a full disk gives an error
// immediately, and the file is in one piece on the disk.
func reserve(f *os.File, size int64) error {
	if size == 0 {
		return nil
	}
	err := syscall.Fallocate(int(f.Fd()), 0, 0, size)
	if errors.Is(err, syscall.ENOSPC) {
		return ErrSpace
	}
	if err != nil { // Some file systems do not have this function.
		return f.Truncate(size)
	}
	return nil
}
