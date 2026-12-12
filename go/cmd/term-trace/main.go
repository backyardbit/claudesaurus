// Command term-trace runs a program in a pty and records every byte between it and the real
// terminal, so the escape sequences a terminal app writes and reads can be studied afterwards.
//
//	term-trace -o trace.bin -- program args...
//	term-trace -dump trace.bin            # print the records, escapes made visible
//	term-trace -replay trace.bin -compare frame.bgra -png pane.png
//
// Each record is: direction byte ('>' program to terminal, '<' terminal to program, 'W' window
// size, 'S' a shared memory snapshot), int64 nanoseconds since start, uint32 length, then the
// bytes. With -shm the recorder copies every kitty t=s object the program names before the
// terminal can read and unlink it, so -replay can rebuild exactly what the terminal was shown.
package main

import (
	"bufio"
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

func main() {
	out := flag.String("o", "trace.bin", "where to write the trace")
	dump := flag.String("dump", "", "print a trace instead of recording one")
	max := flag.Int("max", 160, "with -dump, bytes of each record to show")
	shm := flag.Bool("shm", false, "snapshot kitty shared memory objects into the trace")
	replayPath := flag.String("replay", "", "rebuild the pane's graphics from a trace")
	compare := flag.String("compare", "", "with -replay, a frame from term-demo -dump to compare against")
	png := flag.String("png", "", "with -replay, write the rebuilt pane here")
	flag.Parse()
	if *replayPath != "" {
		if err := replay(*replayPath, *compare, *png); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if *dump != "" {
		if err := dumpTrace(*dump, *max); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: term-trace -o FILE -- PROGRAM ARGS...")
		os.Exit(2)
	}
	os.Exit(record(*out, flag.Args(), *shm))
}

type recorder struct {
	mu    sync.Mutex
	w     *bufio.Writer
	start time.Time
}

func (r *recorder) add(dir byte, data []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var hdr [13]byte
	hdr[0] = dir
	binary.LittleEndian.PutUint64(hdr[1:], uint64(time.Since(r.start)))
	binary.LittleEndian.PutUint32(hdr[9:], uint32(len(data)))
	r.w.Write(hdr[:])
	r.w.Write(data)
}

func record(path string, argv []string, snapshot bool) int {
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	rec := &recorder{w: bufio.NewWriterSize(f, 1<<20), start: time.Now()}
	defer func() {
		rec.mu.Lock()
		rec.w.Flush()
		rec.mu.Unlock()
		f.Close()
	}()

	master, slave, err := term.OpenPty()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	syncSize := func() {
		if ws, err := term.GetWinsize(os.Stdin.Fd()); err == nil {
			term.SetWinsize(master.Fd(), ws)
			b := make([]byte, 8)
			binary.LittleEndian.PutUint16(b[0:], ws.Cols)
			binary.LittleEndian.PutUint16(b[2:], ws.Rows)
			binary.LittleEndian.PutUint16(b[4:], ws.XPixel)
			binary.LittleEndian.PutUint16(b[6:], ws.YPixel)
			rec.add('W', b)
		}
	}
	syncSize()

	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	slave.Close()

	restore, err := term.MakeRaw(os.Stdin.Fd())
	if err == nil {
		defer restore()
	}

	winch := make(chan os.Signal, 4)
	signal.Notify(winch, syscall.SIGWINCH)
	go func() {
		for range winch {
			syncSize()
			cmd.Process.Signal(syscall.SIGWINCH)
		}
	}()

	go func() {
		buf := make([]byte, 64<<10)
		for {
			n, err := os.Stdin.Read(buf)
			if n > 0 {
				rec.add('<', buf[:n])
				master.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	done := make(chan struct{})
	var scan shmScanner
	go func() {
		defer close(done)
		buf := make([]byte, 1<<20)
		for {
			n, err := master.Read(buf)
			if n > 0 {
				if snapshot {
					// Copy shared memory before the terminal sees the command naming it.
					for _, name := range scan.names(buf[:n]) {
						data, err := term.PeekSharedMemory(name)
						if err != nil {
							data, err = os.ReadFile(name) // a t=t temp file
						}
						if err == nil {
							rec.add('S', append(append(binary.LittleEndian.AppendUint16(nil, uint16(len(name))), name...), data...))
						}
					}
				}
				rec.add('>', buf[:n])
				os.Stdout.Write(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	err = cmd.Wait()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
	}
	if exit, ok := err.(*exec.ExitError); ok {
		return exit.ExitCode()
	}
	return 0
}

func dumpTrace(path string, max int) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	for {
		var hdr [13]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		n := binary.LittleEndian.Uint32(hdr[9:])
		data := make([]byte, n)
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		at := time.Duration(binary.LittleEndian.Uint64(hdr[1:]))
		if hdr[0] == 'S' {
			nl := binary.LittleEndian.Uint16(data)
			fmt.Printf("%10.3fms S %s %d bytes\n", float64(at)/1e6, data[2:2+nl], len(data)-2-int(nl))
			continue
		}
		if hdr[0] == 'W' {
			fmt.Printf("%10.3fms W %dx%d cells %dx%d px\n", float64(at)/1e6,
				binary.LittleEndian.Uint16(data[0:]), binary.LittleEndian.Uint16(data[2:]),
				binary.LittleEndian.Uint16(data[4:]), binary.LittleEndian.Uint16(data[6:]))
			continue
		}
		shown := data
		if len(shown) > max {
			shown = shown[:max]
		}
		fmt.Printf("%10.3fms %c %7d %s\n", float64(at)/1e6, hdr[0], n, visible(shown))
	}
}

func visible(b []byte) string {
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		switch {
		case c == 0x1b:
			out = append(out, "\\e"...)
		case c < 0x20 || c == 0x7f:
			out = append(out, fmt.Sprintf("\\x%02x", c)...)
		default:
			out = append(out, c)
		}
	}
	return string(out)
}
