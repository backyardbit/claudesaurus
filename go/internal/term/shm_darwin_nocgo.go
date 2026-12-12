//go:build darwin && !cgo

package term

import (
	"errors"
	"fmt"
)

// macOS has no file behind a POSIX shared memory object: shm_open is only in the C library, which
// shm_darwin.go calls through cgo. A build without cgo (a cross-compile from another machine)
// goes without shared memory, and the surface sends its pixels through a temp file or inline
// instead.
var errNoShm = errors.New("shared memory needs a build with cgo")

type shmSegment struct {
	name string
	data []byte
}

func createShm(name string, size int) (*shmSegment, error) {
	return nil, fmt.Errorf("shm_open %s: %w", name, errNoShm)
}

func (s *shmSegment) unmap() {}

func unlinkShm(name string) {}

// ReadSharedMemory copies out a shared memory object and unlinks it, as a terminal does with a
// t=s transmission.
func ReadSharedMemory(name string) ([]byte, error) {
	return nil, fmt.Errorf("shm_open %s: %w", name, errNoShm)
}

// PeekSharedMemory is ReadSharedMemory without the unlink.
func PeekSharedMemory(name string) ([]byte, error) {
	return nil, fmt.Errorf("shm_open %s: %w", name, errNoShm)
}
