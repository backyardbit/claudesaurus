package launcher

import (
	"os"

	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// plainTerminal is the Terminal of a launcher that was given none: it knows whether stdin and
// stdout are terminals, and takes the terminal's word for nothing else.
type plainTerminal struct{}

func (plainTerminal) IsTTY() bool {
	return term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
}

func (plainTerminal) SupportsGraphics() bool { return true }
