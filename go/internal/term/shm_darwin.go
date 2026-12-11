package term

/*
#include <sys/mman.h>
#include <fcntl.h>
#include <errno.h>
#include <stdlib.h>

static int shm_create(const char *name) {
	int fd = shm_open(name, O_RDWR | O_CREAT | O_EXCL, 0600);
	return fd < 0 ? -errno : fd;
}
static int shm_remove(const char *name) {
	return shm_unlink(name) < 0 ? -errno : 0;
}
*/
import "C"

import (
	"fmt"
	"syscall"
	"unsafe"
)

// shmSegment is a POSIX shared memory object mapped into this process. The terminal opens it by
// name, reads it and unlinks it (the Kitty protocol's t=s), so each transmission gets a fresh name.
type shmSegment struct {
	name string
	data []byte
}

// createShm makes and maps a shared memory object of size bytes.
func createShm(name string, size int) (*shmSegment, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	fd := int(C.shm_create(cname))
	if fd < 0 {
		return nil, fmt.Errorf("shm_open %s: %w", name, syscall.Errno(-fd))
	}
	defer syscall.Close(fd)
	if err := syscall.Ftruncate(fd, int64(size)); err != nil {
		C.shm_remove(cname)
		return nil, fmt.Errorf("ftruncate %s: %w", name, err)
	}
	data, err := syscall.Mmap(fd, 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		C.shm_remove(cname)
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
func unlinkShm(name string) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	C.shm_remove(cname)
}
