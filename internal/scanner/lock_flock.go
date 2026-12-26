//go:build linux || darwin

package scanner

import (
	"errors"
	"os"
	"syscall"
)

// lockShared waits for a shared flock on path. The lock ends when the file is
// closed, or when the process dies.
func lockShared(path string) (*os.File, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	for {
		err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH)
		if !errors.Is(err, syscall.EINTR) {
			break
		}
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
