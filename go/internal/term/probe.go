package term

import (
	"encoding/base64"
	"fmt"
	"os"
	"strings"
	"time"
)

// Image ids the probe uses, out of the way of surfaces (PixelGUI uses 299 and 4207).
const (
	probeShmID     = 4201
	probeFileID    = 4202
	probeFrameID   = 4203
	probeComposeID = 4204
)

// probe asks everything at once and reads the answers until the DA1 reply, which every terminal
// sends and sends last because terminals answer in order. A terminal that doesn't know a query
// stays silent, so the DA1 reply is also how we learn "no".
func (t *Terminal) probe() error {
	var q strings.Builder
	q.WriteString("\x1b[?u")
	for _, mode := range []int{1016, 2026, 2031, 5522} {
		fmt.Fprintf(&q, "\x1b[?%d$p", mode)
	}

	// Graphics: query shared memory and temp-file transmission without storing anything (a=q),
	// then store a 1x1 image and edit it (a=f) to see whether frame edits work.
	shmName := fmt.Sprintf("/ct-%d-probe", os.Getpid())
	if seg, err := createShm(shmName, 4); err == nil {
		seg.unmap()
		defer unlinkShm(shmName)
		fmt.Fprintf(&q, "\x1b_Gi=%d,a=q,t=s,f=32,s=1,v=1;%s\x1b\\", probeShmID, b64(shmName))
	}
	if f, err := os.CreateTemp("", "tty-graphics-protocol-ct-*.rgba"); err == nil {
		f.Write([]byte{0, 0, 0, 0})
		f.Close()
		defer os.Remove(f.Name())
		fmt.Fprintf(&q, "\x1b_Gi=%d,a=q,t=t,f=32,s=1,v=1;%s\x1b\\", probeFileID, b64(f.Name()))
	}
	pixel := b64(string([]byte{0, 0, 0, 0}))
	fmt.Fprintf(&q, "\x1b_Gi=%d,a=t,t=d,f=32,s=1,v=1,q=2;%s\x1b\\", probeFrameID, pixel)
	fmt.Fprintf(&q, "\x1b_Gi=%d,a=f,r=1,X=1,x=0,y=0,s=1,v=1,t=d,f=32;%s\x1b\\", probeFrameID, pixel)
	fmt.Fprintf(&q, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", probeFrameID)
	// Compose (a=c) copies a rectangle inside the image; scrolling uses it.
	two := b64(string(make([]byte, 8)))
	fmt.Fprintf(&q, "\x1b_Gi=%d,a=t,t=d,f=32,s=2,v=1,q=2;%s\x1b\\", probeComposeID, two)
	fmt.Fprintf(&q, "\x1b_Gi=%d,a=c,r=1,c=1,x=0,y=0,X=1,Y=0,w=1,h=1\x1b\\", probeComposeID)
	fmt.Fprintf(&q, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", probeComposeID)

	q.WriteString("\x1b[>0q")
	q.WriteString(colorQuery())
	q.WriteString("\x1b[16t\x1b[14t")
	q.WriteString("\x1b[c")
	if t.opts.Tmux {
		// Only the graphics part needs passthrough; tmux answers the rest itself.
		t.writeString(wrapTmux(q.String()))
	} else {
		t.writeString(q.String())
	}

	replies := *t.probing.Load()
	deadline := time.After(t.opts.ProbeTimeout)
	var shmOK, fileOK bool
	done := false
	for !done {
		select {
		case e := <-replies:
			switch e := e.(type) {
			case DeviceAttributes:
				t.caps.Attributes = e.Params
				done = true
			case KeyboardFlagsReport:
				t.caps.KittyKeyboard = true
				t.caps.KeyboardFlags = e.Flags
			case ModeReport:
				set := e.Value != 0 && e.Value != 4
				switch e.Mode {
				case 1016:
					t.caps.PixelMouse = set
				case 2026:
					t.caps.SyncOutput = set
				case 2031:
					t.caps.ColorScheme = set
				case 5522:
					t.caps.KittyPaste = set
				}
			case GraphicsReply:
				switch e.ID {
				case probeShmID:
					shmOK = e.OK()
				case probeFileID:
					fileOK = e.OK()
				case probeFrameID:
					t.caps.FrameEdits = e.OK()
				case probeComposeID:
					t.caps.Compose = e.OK()
				}
				t.caps.Graphics = t.caps.Graphics || e.OK()
			case VersionReport:
				t.caps.Version = e.Version
			case ColorReply:
				t.colors.set(e.Index, e.Color)
			case WindowReport:
				switch {
				case e.Kind == 6 && len(e.Params) >= 2 && e.Params[0] > 0:
					t.mu.Lock()
					t.size.CellHeight, t.size.CellWidth = e.Params[0], e.Params[1]
					t.mu.Unlock()
				case e.Kind == 4 && len(e.Params) >= 2:
					t.pixelW, t.pixelH = e.Params[1], e.Params[0]
				case e.Kind == 48 && len(e.Params) >= 4:
					t.setSize(e.Params[1], e.Params[0], e.Params[3], e.Params[2])
				}
			}
		case <-deadline:
			done = true
		}
	}
	// Let replies that raced the deadline land in the normal event stream.
	t.probing.Store(nil)
	for len(replies) > 0 {
		t.route(<-replies)
	}

	switch {
	case t.opts.Medium != 0:
		t.caps.Medium = t.opts.Medium
	case shmOK:
		t.caps.Medium = MediumShm
	case fileOK:
		t.caps.Medium = MediumTempFile
	default:
		t.caps.Medium = MediumDirect
	}
	t.mu.Lock()
	s := t.size
	if s.Width == 0 && t.pixelW > 0 {
		s.Width, s.Height = t.pixelW, t.pixelH
	}
	if s.CellWidth == 0 && s.Cols > 0 && s.Width > 0 {
		s.CellWidth, s.CellHeight = s.Width/s.Cols, s.Height/s.Rows
	}
	t.size = s
	t.parser.SetCellSize(s.CellWidth, s.CellHeight)
	t.parser.SetPixelMouse(t.caps.PixelMouse)
	t.mu.Unlock()

	// Terminals without graphics may have printed the probe's payloads; wipe the screen.
	after := "\x1b[H\x1b[2J"
	if t.caps.ColorScheme {
		after += "\x1b[?2031h"
	}
	t.writeString(after)
	return nil
}

func b64(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

func encodeBase64(s string) string { return b64(s) }

// wrapTmux wraps escape sequences for tmux passthrough.
func wrapTmux(s string) string {
	return "\x1bPtmux;" + strings.ReplaceAll(s, "\x1b", "\x1b\x1b") + "\x1b\\"
}
