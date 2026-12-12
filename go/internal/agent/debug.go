package agent

import (
	"os"
	"path/filepath"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// DebugCapture records a run in a directory, for --debug: every message sent to the page, one a
// line, in messages.jsonl, which a ReplayAgent can play back, and notes in notes.jsonl.
//
// The TypeScript capture also saves a picture of the page every two seconds, the renderer's
// surface statistics every second, and its profiles. Those belong to the renderer, which calls
// Note with what it has.
type DebugCapture struct {
	log   string
	notes string
}

// StartDebugCapture makes the directory and empties its messages.jsonl.
func StartDebugCapture(directory string) (*DebugCapture, error) {
	if err := os.MkdirAll(directory, 0o777); err != nil {
		return nil, err
	}
	capture := &DebugCapture{log: filepath.Join(directory, "messages.jsonl"), notes: filepath.Join(directory, "notes.jsonl")}
	if err := os.WriteFile(capture.log, nil, 0o666); err != nil {
		return nil, err
	}
	return capture, nil
}

func appendLine(file string, value any) error {
	line, err := protocol.Marshal(value)
	if err != nil {
		return err
	}
	out, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o666)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = out.Write(append(line, '\n'))
	return err
}

// Record appends a message to messages.jsonl.
func (c *DebugCapture) Record(message protocol.MainMessage) error {
	return appendLine(c.log, message)
}

// Note appends {label: value} to notes.jsonl.
func (c *DebugCapture) Note(label string, value any) error {
	return appendLine(c.notes, protocol.Object{{Key: label, Value: value}})
}
