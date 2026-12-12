//go:build !unix

package updater

// isProcessAlive cannot tell on this platform, so a lock is only ever taken over by its age.
func isProcessAlive(pid int) bool {
	return pid > 0
}
