package term

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// On Linux a POSIX shared memory object named /x is the file /dev/shm/x, which is how shm_open
// finds it too, so there is nothing here that needs the C library.
func shmPath(name string) string { return filepath.Join("/dev/shm", filepath.Base(name)) }

// shmSegment is a POSIX shared memory object mapped into this process. The terminal opens it by
// name, reads it and unlinks it (the Kitty protocol's t=s), so each transmission gets a fresh name.
type shmSegment struct {
	name string
	data []byte
}

// createShm makes and maps a shared memory object of size bytes.
func createShm(name string, size int) (*shmSegment, error) {
	f, err := os.OpenFile(shmPath(name), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("shm_open %s: %w", name, err)
	}
	defer f.Close()
	if err := f.Truncate(int64(size)); err != nil {
		os.Remove(f.Name())
		return nil, fmt.Errorf("ftruncate %s: %w", name, err)
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		os.Remove(f.Name())
		return nil, fmt.Errorf("mmap %s: %w", name, err)
	}
	return &shmSegment{name: name, data: data}, nil
}

// unmap releases this process's mapping; the terminal still owns the name.
func (s *shmSegment) unmap() {
	if s.data != nil {
		syscall.Munmap(s.data)
		s.data = nil
	}
}

// unlinkShm removes a name the terminal never consumed (for example after a failed write).
func unlinkShm(name string) { os.Remove(shmPath(name)) }

// ReadSharedMemory copies out a shared memory object and unlinks it, as a terminal does with a
// t=s transmission. Tools and tests use it to stand in for the terminal.
func ReadSharedMemory(name string) ([]byte, error) {
	data, err := os.ReadFile(shmPath(name))
	if err != nil {
		return nil, fmt.Errorf("shm_open %s: %w", name, err)
	}
	os.Remove(shmPath(name))
	return data, nil
}

// PeekSharedMemory is ReadSharedMemory without the unlink, for a recorder sitting between a
// program and the real terminal.
func PeekSharedMemory(name string) ([]byte, error) {
	data, err := os.ReadFile(shmPath(name))
	if err != nil {
		return nil, fmt.Errorf("shm_open %s: %w", name, err)
	}
	return data, nil
}
