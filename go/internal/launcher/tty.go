package launcher

import "os"

// plainTerminal is the Terminal used until internal/term provides one: it knows whether stdin
// and stdout are terminals, and takes the terminal's word for nothing else.
type plainTerminal struct{}

func (plainTerminal) IsTTY() bool {
	return isTerminal(os.Stdin) && isTerminal(os.Stdout)
}

func (plainTerminal) SupportsGraphics() bool { return true }
