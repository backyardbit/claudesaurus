package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strings"

	"github.com/backyardbit/claudesaurus/go/internal/term/kittysim"
)

// shmScanner finds the shared memory names in kitty graphics commands as output streams past.
type shmScanner struct{ carry []byte }

func (s *shmScanner) names(chunk []byte) []string {
	data := append(s.carry, chunk...)
	var out []string
	i := 0
	for {
		start := bytes.Index(data[i:], []byte("\x1b_G"))
		if start < 0 {
			s.carry = s.carry[:0]
			// Keep a possible partial introducer.
			if n := len(data); n > 0 && data[n-1] == 0x1b {
				s.carry = append(s.carry, 0x1b)
			} else if n > 1 && data[n-2] == 0x1b && data[n-1] == '_' {
				s.carry = append(s.carry, 0x1b, '_')
			}
			return out
		}
		start += i
		end := bytes.Index(data[start:], []byte("\x1b\\"))
		if end < 0 {
			if len(data)-start > 1<<16 {
				s.carry = s.carry[:0]
			} else {
				s.carry = append([]byte(nil), data[start:]...)
			}
			return out
		}
		body := string(data[start+3 : start+end])
		keys, payload, _ := strings.Cut(body, ";")
		if strings.Contains(","+keys+",", ",t=s,") || strings.Contains(","+keys+",", ",t=t,") {
			if name, err := base64.StdEncoding.DecodeString(payload); err == nil {
				out = append(out, string(name))
			}
		}
		i = start + end + 2
	}
}

// replay feeds a trace's output to a simulated kitty terminal and reports what it shows.
func replay(path, compare, pngPath string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)
	shm := map[string][]byte{}
	var screen *kittysim.Screen
	var shown *image.RGBA // the pane just before the program deleted all its images
	missing := 0
	for {
		var hdr [13]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			if err == io.EOF {
				break
			}
			return err
		}
		data := make([]byte, binary.LittleEndian.Uint32(hdr[9:]))
		if _, err := io.ReadFull(r, data); err != nil {
			return err
		}
		switch hdr[0] {
		case 'W':
			cols, rows := int(binary.LittleEndian.Uint16(data)), int(binary.LittleEndian.Uint16(data[2:]))
			w, h := int(binary.LittleEndian.Uint16(data[4:])), int(binary.LittleEndian.Uint16(data[6:]))
			if screen == nil {
				screen = kittysim.New(cols, rows, w/cols, h/rows)
				screen.ReadShm = func(name string) ([]byte, error) {
					d, ok := shm[name]
					if !ok {
						missing++
						return nil, fmt.Errorf("no snapshot of %s", name)
					}
					delete(shm, name)
					return d, nil
				}
				screen.ReadFile = screen.ReadShm
			} else {
				screen.Cols, screen.Rows, screen.CellW, screen.CellH = cols, rows, w/cols, h/rows
			}
		case 'S':
			n := binary.LittleEndian.Uint16(data)
			shm[string(data[2:2+n])] = data[2+n:]
		case '>':
			if screen != nil {
				// Keep the pane as it was before the last delete that found images on show
				// (a surface deletes its own image before the terminal deletes everything).
				if bytes.Contains(data, []byte("a=d")) && len(screen.Placements) > 0 {
					shown = screen.Render()
				}
				screen.Write(data)
			}
		}
	}
	if screen == nil {
		return fmt.Errorf("no window size in the trace")
	}
	img := screen.Render()
	if shown != nil {
		fmt.Println("comparing the pane as it was before the program deleted its images on exit")
		img = shown
	}
	fmt.Printf("replayed: %d graphics commands, %d errors, %d images, %d placements, %d shm names never snapshotted\n",
		screen.Commands, len(screen.Errors), len(screen.Images), len(screen.Placements), missing)
	for i, e := range screen.Errors {
		if i == 5 {
			break
		}
		fmt.Println("  error:", e)
	}
	if pngPath != "" {
		out, err := os.Create(pngPath)
		if err != nil {
			return err
		}
		png.Encode(out, img)
		out.Close()
	}
	if compare != "" {
		return compareFrame(img, compare)
	}
	return nil
}

// compareFrame checks the rebuilt pane against a BGRA frame placed at its top left.
func compareFrame(img *image.RGBA, path string) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	w, h := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[4:]))
	pix := raw[8:]
	diff := 0
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			o := img.PixOffset(x, y)
			if x >= img.Rect.Dx() || y >= img.Rect.Dy() ||
				img.Pix[o] != pix[i+2] || img.Pix[o+1] != pix[i+1] || img.Pix[o+2] != pix[i] || img.Pix[o+3] != pix[i+3] {
				diff++
			}
		}
	}
	fmt.Printf("compared with %s (%dx%d): %d of %d pixels differ\n", path, w, h, diff, w*h)
	if diff > 0 {
		return fmt.Errorf("the replayed pane does not match the last frame")
	}
	return nil
}
