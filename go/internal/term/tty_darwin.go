package term

import (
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
	err := ioctl(fd, syscall.TIOCGETA, unsafe.Pointer(&t))
	return t, err
}

func setTermios(fd uintptr, t *syscall.Termios) error {
	return ioctl(fd, syscall.TIOCSETA, unsafe.Pointer(t))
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
	if err := ioctl(fd, syscall.TIOCPTYGRANT, nil); err != nil {
		m.Close()
		return nil, nil, err
	}
	if err := ioctl(fd, syscall.TIOCPTYUNLK, nil); err != nil {
		m.Close()
		return nil, nil, err
	}
	var name [128]byte
	if err := ioctl(fd, syscall.TIOCPTYGNAME, unsafe.Pointer(&name[0])); err != nil {
		m.Close()
		return nil, nil, err
	}
	n := 0
	for n < len(name) && name[n] != 0 {
		n++
	}
	s, err := os.OpenFile(string(name[:n]), os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		m.Close()
		return nil, nil, err
	}
	return m, s, nil
}

// waitReadable blocks in select(2) until fd or wake can be read, and reports whether wake can.
func waitReadable(fd, wake int) (woken bool, err error) {
	var set syscall.FdSet
	set.Bits[fd/32] |= 1 << (uint(fd) % 32)
	set.Bits[wake/32] |= 1 << (uint(wake) % 32)
	if err := syscall.Select(max(fd, wake)+1, &set, nil, nil, nil); err != nil {
		return false, err
	}
	return set.Bits[wake/32]&(1<<(uint(wake)%32)) != 0, nil
}
