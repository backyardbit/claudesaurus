//go:build unix

package updater

import (
	"errors"
	"syscall"
)

// isProcessAlive reports whether pid names a running process. One we may not signal is still
// alive.
func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}
