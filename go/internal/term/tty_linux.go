package term

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// Winsize is the kernel's idea of the terminal size: cells and, when the terminal fills them in,
// pixels.
type Winsize struct {
	Rows, Cols     uint16
	XPixel, YPixel uint16
}

func ioctl(fd uintptr, req uintptr, arg unsafe.Pointer) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return errno
	}
	return nil
}

// GetWinsize reads TIOCGWINSZ.
func GetWinsize(fd uintptr) (Winsize, error) {
	var ws Winsize
	err := ioctl(fd, syscall.TIOCGWINSZ, unsafe.Pointer(&ws))
	return ws, err
}

// SetWinsize writes TIOCSWINSZ (used on a pty master).
func SetWinsize(fd uintptr, ws Winsize) error {
	return ioctl(fd, syscall.TIOCSWINSZ, unsafe.Pointer(&ws))
}

func getTermios(fd uintptr) (syscall.Termios, error) {
	var t syscall.Termios
	err := ioctl(fd, syscall.TCGETS, unsafe.Pointer(&t))
	return t, err
}

func setTermios(fd uintptr, t *syscall.Termios) error {
	return ioctl(fd, syscall.TCSETS, unsafe.Pointer(t))
}

// IsTerminal reports whether fd is a tty.
func IsTerminal(fd uintptr) bool {
	_, err := getTermios(fd)
	return err == nil
}

// MakeRaw puts fd in raw mode the way cfmakeraw does, and returns a function that restores the
// previous mode. The restore function is safe to call more than once.
func MakeRaw(fd uintptr) (restore func() error, err error) {
	old, err := getTermios(fd)
	if err != nil {
		return nil, err
	}
	raw := old
	raw.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR |
		syscall.IGNCR | syscall.ICRNL | syscall.IXON
	raw.Oflag &^= syscall.OPOST
	raw.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
	raw.Cflag &^= syscall.CSIZE | syscall.PARENB
	raw.Cflag |= syscall.CS8
	raw.Cc[syscall.VMIN] = 1
	raw.Cc[syscall.VTIME] = 0
	if err := setTermios(fd, &raw); err != nil {
		return nil, err
	}
	return func() error { return setTermios(fd, &old) }, nil
}

// OpenPty opens a pseudo-terminal pair. The caller owns both files.
func OpenPty() (master, slave *os.File, err error) {
	m, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, nil, err
	}
	fd := m.Fd()
	var unlock int32
	if err := ioctl(fd, syscall.TIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		m.Close()
		return nil, nil, err
	}
	var n uint32
	if err := ioctl(fd, syscall.TIOCGPTN, unsafe.Pointer(&n)); err != nil {
		m.Close()
		return nil, nil, err
	}
	s, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}

// waitReadable blocks in select(2) until fd or wake can be read, and reports whether wake can.
func waitReadable(fd, wake int) (woken bool, err error) {
	var set syscall.FdSet
	bits := int(unsafe.Sizeof(set.Bits[0])) * 8
	set.Bits[fd/bits] |= 1 << (uint(fd) % uint(bits))
	set.Bits[wake/bits] |= 1 << (uint(wake) % uint(bits))
	if _, err := syscall.Select(max(fd, wake)+1, &set, nil, nil, nil); err != nil {
		return false, err
	}
	return set.Bits[wake/bits]&(1<<(uint(wake)%uint(bits))) != 0, nil
}
