package hosts

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

// src/main/links.ts: the link between a chat and a subagent it runs on another machine. The
// two reach each other through their chat sockets, which are Unix sockets, so Rex forwards one
// each way for as long as the link is open.

// Waits a test shortens.
var (
	readyTimeout = 15 * time.Second
	readyPoll    = 50 * time.Millisecond
)

// Sockets are where the two ends of a link are on the other machine, as the subagent there is
// told them: with a leading ~ for its home folder.
type Sockets struct {
	// Parent is the parent chat's socket, forwarded to the subagent's machine.
	Parent string
	// Chat is where the subagent listens, forwarded back to the parent's machine.
	Chat string
}

// RemoteSockets are the sockets of the link named key.
func RemoteSockets(key string) Sockets {
	folder := "~/.local/state/claudesaurus/links/" + key
	return Sockets{Parent: folder + "/parent.sock", Chat: folder + "/chat.sock"}
}

// Link is an open link. LocalChat is the socket here that reaches the subagent's chat there.
type Link struct {
	LocalChat string

	forward *exec.Cmd
	exited  chan struct{}
	once    sync.Once
}

// Close ends the forwarding and removes the local socket.
func (l *Link) Close() {
	l.once.Do(func() {
		l.forward.Process.Kill()
		os.Remove(l.LocalChat)
	})
}

// LinkOptions say what to link.
type LinkOptions struct {
	// Host is the other machine, by its label in Rex, and Session a session of the subagent's
	// there, which the forwarding lives and dies with.
	Host, Session string
	// Key names the link.
	Key string
	// ParentSocket is this chat's socket, and LocalChat where the subagent's is to appear here.
	ParentSocket, LocalChat string
}

// OpenLink has Rex forward the two sockets, and returns once the subagent's is reachable here.
func OpenLink(options LinkOptions) (*Link, error) {
	remote := RemoteSockets(options.Key)
	os.Remove(options.LocalChat)
	forward := exec.Command("rex",
		"-S", options.Host, "forward", "new", "-s", options.Session,
		"-R", remote.Parent+":"+options.ParentSocket,
		"-L", options.LocalChat+":"+remote.Chat,
	)
	var stderr bytes.Buffer
	forward.Stderr = &stderr
	fail := func(why string) (*Link, error) {
		return nil, errors.New("Rex could not link this chat to " + options.Host + ": " + why)
	}
	if err := forward.Start(); err != nil {
		os.Remove(options.LocalChat)
		return fail(err.Error())
	}
	link := &Link{LocalChat: options.LocalChat, forward: forward, exited: make(chan struct{})}
	go func() {
		forward.Wait()
		close(link.exited)
		// Whenever the forwarding ends, what it left of the socket goes with it.
		os.Remove(options.LocalChat)
	}()
	giveUp := time.After(readyTimeout)
	for {
		if _, err := os.Stat(options.LocalChat); err == nil {
			select {
			case <-link.exited:
			default:
				return link, nil
			}
		}
		select {
		case <-link.exited:
			link.Close()
			why := jsfmt.Trim(strings.TrimPrefix(stderr.String(), "Error: "))
			if why == "" {
				why = "rex forward stopped."
			}
			return fail(why)
		case <-giveUp:
			link.Close()
			return fail("rex forward did not start in time.")
		case <-time.After(readyPoll):
		}
	}
}
