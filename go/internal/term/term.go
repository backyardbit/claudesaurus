// Package term is Claudesaurus's terminal engine: the Go replacement for the terminal side of
// PixelGUI's native engine. It owns the tty (raw mode, modes, restore on exit, signals and
// panics), probes what the terminal can do, shows BGRA frames with the kitty graphics protocol
// (Surface), and turns the terminal's input into typed events (keys with the full kitty keyboard
// protocol, SGR pixel mouse, wheel, focus, paste, resize, colours).
//
// See NOTES.md for what PixelGUI does on the wire and how this package matches it.
package term

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Options configure Open.
type Options struct {
	// In and Out are the terminal. By default Open reads a fresh descriptor of /dev/tty, so
	// nothing it does to its descriptor touches the shell's stdin, and writes stdout.
	In, Out *os.File
	// KeyEventTypes asks for key releases and repeats, all keys as escape codes, and associated
	// text (kitty flags 27), as Claudesaurus does. Otherwise only disambiguation (flags 1).
	KeyEventTypes bool
	// Tmux wraps graphics commands in tmux passthrough.
	Tmux bool
	// Medium forces how frames travel; 0 picks the best the terminal answered for.
	Medium Medium
	// ProbeTimeout bounds the start-up queries. Default 500ms, as PixelGUI.
	ProbeTimeout time.Duration
	// KeepSignals leaves SIGINT/SIGTERM/SIGHUP/SIGQUIT to the program. By default the terminal
	// is restored and the signal re-raised, so the process dies as it would have.
	KeepSignals bool
}

// Caps is what probing found.
type Caps struct {
	Graphics      bool   // the kitty graphics protocol answered
	Medium        Medium // best way to send pixels
	FrameEdits    bool   // a=f edits a rectangle of a shown image
	Compose       bool   // a=c copies a rectangle within an image (used to scroll)
	KittyKeyboard bool
	KeyboardFlags int  // flags the terminal reports active after our push
	PixelMouse    bool // SGR pixel mouse (1016)
	SyncOutput    bool // synchronized output (2026)
	ColorScheme   bool // colour scheme change reports (2031)
	KittyPaste    bool // kitty clipboard protocol (5522)
	Version       string
	Attributes    []int // DA1
}

// Terminal is an open terminal in raw mode on the alternate screen.
type Terminal struct {
	opts    Options
	in, out *os.File
	ownIn   bool
	restore func() error

	wmu     sync.Mutex
	written atomic.Int64

	caps   Caps
	mu     sync.Mutex
	size   ResizeEvent
	colors Colors
	pixelW int // pane pixels from the last report, 0 if unknown
	pixelH int

	parser   *Parser
	events   chan Event
	probing  atomic.Pointer[chan Event] // set while Open is probing
	stopRead chan struct{}
	readDone chan struct{}
	wakeR    *os.File // Close writes to wakeW to stop the reader
	wakeW    *os.File

	surfaces   sync.Map // id -> *Surface
	nextImage  atomic.Int32
	shmSeq     atomic.Int64
	pointerSet atomic.Bool

	colorTimer *time.Timer
	sigs       chan os.Signal
	closeOnce  sync.Once
	closed     atomic.Bool
	suspended  atomic.Bool
}

const (
	modesOn = "\x1b[?1049h\x1b[?25l\x1b[?1003h\x1b[?1006h\x1b[?1016h\x1b[?1004h\x1b[?2004h\x1b[?2048h"
	// modesOff is PixelGUI's restore order, after popping the kitty keyboard flags.
	modesOff = "\x1b[?2048l\x1b[?2004l\x1b[?1004l\x1b[?1016l\x1b[?1006l\x1b[?1003l\x1b[?25h\x1b[?1049l"
)

// Open takes over the terminal: raw mode, alternate screen, mouse, focus, paste and resize
// reporting, the kitty keyboard protocol; then probes capabilities, colours and cell size.
// Close (or a signal, or Recover after a panic) puts everything back.
func Open(opts Options) (*Terminal, error) {
	if opts.ProbeTimeout == 0 {
		opts.ProbeTimeout = 500 * time.Millisecond
	}
	t := &Terminal{
		opts:     opts,
		in:       opts.In,
		out:      opts.Out,
		events:   make(chan Event, 1024),
		stopRead: make(chan struct{}),
		readDone: make(chan struct{}),
	}
	if t.out == nil {
		t.out = os.Stdout
	}
	if t.in == nil {
		f, err := os.OpenFile("/dev/tty", os.O_RDWR|syscall.O_NOCTTY, 0)
		if err != nil {
			return nil, fmt.Errorf("open /dev/tty: %w", err)
		}
		t.in, t.ownIn = f, true
	}
	restore, err := MakeRaw(t.in.Fd())
	if err != nil {
		if t.ownIn {
			t.in.Close()
		}
		return nil, fmt.Errorf("raw mode: %w", err)
	}
	t.restore = restore
	t.readSize()
	t.parser = NewParser(t.size.CellWidth, t.size.CellHeight, false)
	t.nextImage.Store(4200)

	probing := make(chan Event, 256)
	t.probing.Store(&probing)
	if t.wakeR, t.wakeW, err = os.Pipe(); err != nil {
		restore()
		return nil, err
	}
	go t.readLoop()
	t.installSignals()
	t.writeString(modesOn + t.keyboardPush())
	if err := t.probe(); err != nil {
		t.Close()
		return nil, err
	}
	return t, nil
}

func (t *Terminal) keyboardPush() string {
	if t.opts.KeyEventTypes {
		return fmt.Sprintf("\x1b[>%du", kittyFlagsEventTypes)
	}
	return fmt.Sprintf("\x1b[>%du", kittyFlagsBasic)
}

// Caps reports what the terminal can do.
func (t *Terminal) Caps() Caps { return t.caps }

// Events delivers input and terminal reports. It is closed after Close.
func (t *Terminal) Events() <-chan Event { return t.events }

// Size is the latest pane size.
func (t *Terminal) Size() ResizeEvent {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.size
}

// Colors are the latest default colours.
func (t *Terminal) Colors() Colors {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.colors
}

// BytesWritten counts every byte sent to the terminal.
func (t *Terminal) BytesWritten() int64 { return t.written.Load() }

// Write sends raw bytes to the terminal, never interleaved with a frame.
func (t *Terminal) Write(p []byte) (int, error) {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	if t.closed.Load() {
		return 0, errors.New("terminal closed")
	}
	n, err := t.out.Write(p)
	t.written.Add(int64(n))
	return n, err
}

func (t *Terminal) writeString(s string) { t.Write([]byte(s)) }

// SetTitle sets the pane title (OSC 2).
func (t *Terminal) SetTitle(title string) { t.writeString("\x1b]2;" + title + "\x1b\\") }

// SetClipboard copies text to the system clipboard (OSC 52).
func (t *Terminal) SetClipboard(text string) {
	t.writeString("\x1b]52;c;" + encodeBase64(text) + "\x1b\\")
}

// RequestClipboard asks for the clipboard's text; a ClipboardEvent answers if the terminal allows.
func (t *Terminal) RequestClipboard() { t.writeString("\x1b]52;c;?\x1b\\") }

// SetPointer changes the mouse pointer's shape (OSC 22), with CSS cursor names such as
// "default", "pointer", "text", "ns-resize", as PixelGUI's PointerShape.
func (t *Terminal) SetPointer(shape string) {
	t.pointerSet.Store(true)
	t.writeString("\x1b]22;" + shape + "\x1b\\")
}

// RequestColors re-reads the default colours; a ColorsEvent follows.
func (t *Terminal) RequestColors() { t.writeString(colorQuery()) }

// Recover restores the terminal if the calling goroutine is panicking, then lets the panic go on.
// Use it as `defer t.Recover()` at the top of main and of every goroutine that might panic.
func (t *Terminal) Recover() {
	if r := recover(); r != nil {
		t.Close()
		panic(r)
	}
}

// Close deletes the images, puts every mode back the way PixelGUI does, leaves raw mode, and
// closes Events. It is safe to call more than once and from any goroutine.
func (t *Terminal) Close() error {
	var err error
	t.closeOnce.Do(func() {
		t.surfaces.Range(func(_, v any) bool {
			v.(*Surface).stop()
			return true
		})
		var g graphicsWriter
		g.tmux = t.opts.Tmux
		g.out = append(g.out, "\x1b[?2026h"...)
		t.surfaces.Range(func(_, v any) bool {
			v.(*Surface).deleteImages(&g)
			return true
		})
		g.deleteAll()
		g.out = append(g.out, "\x1b[?2026l"...)
		if t.caps.ColorScheme {
			g.out = append(g.out, "\x1b[?2031l"...)
		}
		if t.pointerSet.Load() {
			g.out = append(g.out, "\x1b]22;default\x1b\\"...)
		}
		g.out = append(g.out, "\x1b[<u"...)
		g.out = append(g.out, modesOff...)
		t.Write(g.out)
		t.closed.Store(true)
		t.surfaces.Range(func(_, v any) bool {
			v.(*Surface).unlinkLeftovers()
			return true
		})
		if t.sigs != nil {
			signal.Stop(t.sigs)
			close(t.sigs)
		}
		if t.restore != nil {
			err = t.restore()
		}
		close(t.stopRead)
		t.wakeW.Write([]byte{0})
		<-t.readDone
		t.wakeW.Close()
		t.wakeR.Close()
		if t.ownIn {
			t.in.Close()
		}
	})
	return err
}

// readLoop reads the terminal, parses, and routes events. A lone ESC waits 25ms for the rest of
// a sequence before it counts as the escape key.
func (t *Terminal) readLoop() {
	defer close(t.readDone)
	chunks := make(chan []byte, 64)
	// The reader works on the descriptors' numbers. Close closes them once this loop is done,
	// so the loop is not done before the reader is: a reader left behind would go on to read
	// whatever file is given its numbers next.
	reading := make(chan struct{})
	defer func() { <-reading }()
	go func() {
		defer close(reading)
		t.readInput(chunks)
	}()
	flush := time.NewTimer(time.Hour)
	flush.Stop()
	defer close(t.events)
	for {
		select {
		case chunk, ok := <-chunks:
			if !ok {
				return
			}
			for _, e := range t.parser.Feed(chunk) {
				t.route(e)
			}
			if t.parser.Pending() {
				flush.Reset(25 * time.Millisecond)
			}
		case <-flush.C:
			for _, e := range t.parser.Flush() {
				t.route(e)
			}
		case <-t.stopRead:
			return
		}
	}
}

func (t *Terminal) emit(e Event) {
	select {
	case t.events <- e:
	case <-t.stopRead:
	}
}

// route handles replies the terminal itself needs, then passes events on.
func (t *Terminal) route(e Event) {
	if p := t.probing.Load(); p != nil {
		switch e.(type) {
		case GraphicsReply, ModeReport, KeyboardFlagsReport, DeviceAttributes, VersionReport,
			ColorReply, WindowReport:
			select {
			case *p <- e:
			default:
			}
			return
		}
	}
	switch e := e.(type) {
	case WindowReport:
		switch {
		case e.Kind == 48 && len(e.Params) >= 4:
			t.setSize(e.Params[1], e.Params[0], e.Params[3], e.Params[2])
			return
		case e.Kind == 6 && len(e.Params) >= 2:
			t.mu.Lock()
			t.size.CellWidth, t.size.CellHeight = e.Params[1], e.Params[0]
			t.parser.SetCellSize(e.Params[1], e.Params[0])
			t.mu.Unlock()
		}
	case ColorSchemeEvent:
		t.emit(e)
		t.RequestColors()
		return
	case ColorReply:
		t.mu.Lock()
		t.colors.set(e.Index, e.Color)
		if t.colorTimer == nil {
			t.colorTimer = time.AfterFunc(50*time.Millisecond, func() {
				t.mu.Lock()
				t.colorTimer = nil
				c := t.colors
				t.mu.Unlock()
				t.emit(ColorsEvent{Colors: c})
			})
		}
		t.mu.Unlock()
		return
	case GraphicsReply:
		t.surfaces.Range(func(_, v any) bool {
			if s := v.(*Surface); s.owns(e.ID) {
				s.ack(e)
				return false
			}
			return true
		})
	}
	t.emit(e)
}

// readInput waits for the terminal with select(2), alongside a pipe that Close writes to, so
// waiting costs nothing and Close can always interrupt it (closing a descriptor doesn't wake a
// blocked read on macOS, and Go doesn't poll ttys there).
func (t *Terminal) readInput(chunks chan<- []byte) {
	defer close(chunks)
	fd := int(t.in.Fd())
	wake := int(t.wakeR.Fd())
	buf := make([]byte, 64<<10)
	for {
		woken, err := waitReadable(fd, wake)
		if err != nil {
			if err == syscall.EINTR {
				continue
			}
			return
		}
		if woken {
			return
		}
		n, err := syscall.Read(fd, buf)
		if n > 0 {
			select {
			case chunks <- append([]byte(nil), buf[:n]...):
			case <-t.stopRead:
				return
			}
		}
		if err != nil && err != syscall.EAGAIN && err != syscall.EINTR || n == 0 && err == nil {
			return // the terminal went away
		}
	}
}

// readSize takes the size from TIOCGWINSZ.
func (t *Terminal) readSize() {
	ws, err := GetWinsize(t.out.Fd())
	if err != nil {
		ws, err = GetWinsize(t.in.Fd())
	}
	if err != nil {
		return
	}
	t.setSize(int(ws.Cols), int(ws.Rows), int(ws.XPixel), int(ws.YPixel))
}

// setSize records a size and emits a ResizeEvent when it changed.
func (t *Terminal) setSize(cols, rows, width, height int) {
	t.mu.Lock()
	s := t.size
	s.Cols, s.Rows = cols, rows
	if width > 0 && height > 0 {
		s.Width, s.Height = width, height
		if cols > 0 && rows > 0 {
			s.CellWidth, s.CellHeight = width/cols, height/rows
		}
	} else if s.CellWidth > 0 {
		s.Width, s.Height = cols*s.CellWidth, rows*s.CellHeight
	}
	changed := s != t.size
	t.size = s
	if t.parser != nil {
		t.parser.SetCellSize(s.CellWidth, s.CellHeight)
	}
	t.mu.Unlock()
	if changed && t.probing.Load() == nil && t.parser != nil {
		t.emit(s)
	}
}

func (t *Terminal) installSignals() {
	t.sigs = make(chan os.Signal, 8)
	sigs := []os.Signal{syscall.SIGWINCH, syscall.SIGCONT, syscall.SIGTSTP}
	if !t.opts.KeepSignals {
		sigs = append(sigs, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	}
	signal.Notify(t.sigs, sigs...)
	go func() {
		for sig := range t.sigs {
			switch sig {
			case syscall.SIGWINCH:
				t.readSize()
			case syscall.SIGTSTP:
				t.suspend()
			case syscall.SIGCONT:
				t.resume()
			default:
				t.Close()
				signal.Reset(sig)
				syscall.Kill(os.Getpid(), sig.(syscall.Signal))
			}
		}
	}()
}

// suspend gives the terminal back before stopping, as a shell job does on ^Z.
func (t *Terminal) suspend() {
	if t.closed.Load() || !t.suspended.CompareAndSwap(false, true) {
		return
	}
	t.writeString("\x1b[<u" + modesOff)
	t.restore()
	signal.Reset(syscall.SIGTSTP)
	syscall.Kill(os.Getpid(), syscall.SIGTSTP)
	signal.Notify(t.sigs, syscall.SIGTSTP)
}

// resume takes the terminal again after a stop, and makes every surface send a whole frame.
func (t *Terminal) resume() {
	if t.closed.Load() || !t.suspended.CompareAndSwap(true, false) {
		return
	}
	MakeRaw(t.in.Fd())
	t.writeString(modesOn + t.keyboardPush())
	if t.caps.ColorScheme {
		t.writeString("\x1b[?2031h")
	}
	t.surfaces.Range(func(_, v any) bool {
		v.(*Surface).invalidate()
		return true
	})
	t.readSize()
	t.emit(t.Size())
}
