//go:build !linux && !darwin

package scanner

import "os"

// lockShared does not lock, because these systems may not have flock.
func lockShared(path string) (*os.File, error) {
	return os.Open(path)
}
