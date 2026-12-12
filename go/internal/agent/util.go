// Package agent runs one agent session for the chat: it starts the agent, speaks ACP to it, and
// turns what it says into protocol messages for the page. It ports the main process's agent.ts
// and the modules around it (launch, registry, modes, capabilities, settings, sessionStore,
// resume, replay, status, background, agentQuestions, autoClose, systemPrompt, theme, util and
// debug), and keeps their files on disk in the same places and formats, so that a session or a
// setting saved by the TypeScript app works here and the other way round.
package agent

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// ErrorMessage is the text of an error as the chat shows it. For an error response from the agent
// that is its message alone.
func ErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// getenv reads a variable from env, or from the process's environment when env is nil.
func getenv(env map[string]string, key string) (string, bool) {
	if env == nil {
		return os.LookupEnv(key)
	}
	value, ok := env[key]
	return value, ok
}

// WriteAtomic writes a file by writing a temporary one beside it and renaming that over it, so a
// reader never sees half of it. With a mode, the file gets that mode and its directory 0700.
func WriteAtomic(file, content string, mode *os.FileMode) error {
	dir := filepath.Dir(file)
	dirMode, fileMode := os.FileMode(0o777), os.FileMode(0o666)
	if mode != nil {
		dirMode, fileMode = 0o700, *mode
	}
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	if mode != nil {
		os.Chmod(dir, dirMode)
	}
	temporary := fmt.Sprintf("%s.%d.tmp", file, os.Getpid())
	if err := os.WriteFile(temporary, []byte(content), fileMode); err != nil {
		return err
	}
	return os.Rename(temporary, file)
}

// The TypeScript measures and cuts strings in UTF-16 code units. These helpers do the same, so a
// clipped title or the tail of an output is the same text in both apps.

func utf16Len(text string) int {
	length := 0
	for _, r := range text {
		if r >= 0x10000 {
			length += 2
		} else {
			length++
		}
	}
	return length
}

// utf16Slice is text.slice(start, end) for 0 <= start <= end. A surrogate pair cut in half
// becomes U+FFFD, which is also what Node writes for half a pair.
func utf16Slice(text string, start, end int) string {
	if start == 0 && end >= len(text) {
		return text
	}
	units := utf16.Encode([]rune(text))
	if end > len(units) {
		end = len(units)
	}
	if start > end {
		start = end
	}
	return string(utf16.Decode(units[start:end]))
}

// utf16Tail is text.slice(-count).
func utf16Tail(text string, count int) string {
	if len(text) <= count {
		return text
	}
	length := utf16Len(text)
	if length <= count {
		return text
	}
	return utf16Slice(text, length-count, length)
}

// jsTrimEnd is text.trimEnd().
func jsTrimEnd(text string) string { return strings.TrimRightFunc(text, jsfmt.IsSpace) }

// validUTF8 replaces what is not UTF-8 with U+FFFD, as Node's decoder does.
func validUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	return strings.ToValidUTF8(string(data), "�")
}

// WriteToTerminal writes an escape sequence to the terminal, and gives up quietly when it cannot.
func WriteToTerminal(sequence string) {
	os.Stdout.WriteString(sequence)
}

// randomUUID is a version 4 UUID, as crypto.randomUUID gives.
func randomUUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
