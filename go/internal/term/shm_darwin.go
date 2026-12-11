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
static int shm_peek(const char *name) {
	int fd = shm_open(name, O_RDONLY, 0);
	return fd < 0 ? -errno : fd;
}
static int shm_read(const char *name) {
	int fd = shm_open(name, O_RDONLY, 0);
	if (fd < 0) return -errno;
	shm_unlink(name);
	return fd;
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

// ReadSharedMemory copies out a shared memory object and unlinks it, as a terminal does with a
// t=s transmission. Tools and tests use it to stand in for the terminal.
func ReadSharedMemory(name string) ([]byte, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	fd := int(C.shm_read(cname))
	if fd < 0 {
		return nil, fmt.Errorf("shm_open %s: %w", name, syscall.Errno(-fd))
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, err
	}
	if st.Size == 0 {
		return nil, nil
	}
	data, err := syscall.Mmap(fd, 0, int(st.Size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("mmap %s: %w", name, err)
	}
	out := append([]byte(nil), data...)
	syscall.Munmap(data)
	return out, nil
}

// PeekSharedMemory is ReadSharedMemory without the unlink, for a recorder sitting between a
// program and the real terminal.
func PeekSharedMemory(name string) ([]byte, error) {
	cname := C.CString(name)
	defer C.free(unsafe.Pointer(cname))
	fd := int(C.shm_peek(cname))
	if fd < 0 {
		return nil, fmt.Errorf("shm_open %s: %w", name, syscall.Errno(-fd))
	}
	defer syscall.Close(fd)
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil || st.Size == 0 {
		return nil, err
	}
	data, err := syscall.Mmap(fd, 0, int(st.Size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	out := append([]byte(nil), data...)
	syscall.Munmap(data)
	return out, nil
}
