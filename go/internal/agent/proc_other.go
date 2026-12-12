//go:build !unix

package agent

import (
	"fmt"
	"os"
)

// exitReason says how a process ended, as the chat words it.
func exitReason(state *os.ProcessState, _ error) string {
	if state == nil {
		return "code null"
	}
	return fmt.Sprintf("code %d", state.ExitCode())
}
