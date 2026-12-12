package chatsocket

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
)

// Handler answers a message. A nil answer is a plain "ok"; an error refuses the message, and
// its text goes back to the sender.
type Handler func(Message) (answer *string, err error)

// Socket is a chat's listening socket. It listens from the first call of Path.
type Socket struct {
	handler Handler

	// fixed is where the socket is to listen, "" for a folder of its own.
	fixed string

	mu       sync.Mutex
	path     string
	listener net.Listener
}

// New makes a socket that hands every message to handler. Messages are handled concurrently.
func New(handler Handler) *Socket {
	return &Socket{handler: handler}
}

// NewAt is New for a socket that listens at a path it is given, "" for one of its own
// choosing. A subagent on another machine is told where to listen by the chat that started it,
// which has Rex forward that path.
func NewAt(handler Handler, path string) *Socket {
	return &Socket{handler: handler, fixed: path}
}

// ExpandHome reads a leading ~ of a path as the home folder, and leaves any other path alone.
func ExpandHome(file string) string {
	if file == "~" || strings.HasPrefix(file, "~/") {
		return filepath.Join(paths.Home(), file[1:])
	}
	return file
}

// Path is where the socket listens: the path it was given, over whatever an earlier chat left
// there, or else chat.sock in a new folder claudesaurus-chat-… of the temporary folder. The
// first call starts listening.
func (s *Socket) Path() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" {
		return s.path, nil
	}
	var folder, path string
	if s.fixed != "" {
		if err := os.MkdirAll(filepath.Dir(s.fixed), 0o700); err != nil {
			return "", err
		}
		_ = os.Remove(s.fixed)
		path = s.fixed
	} else {
		made, err := makeFolder()
		if err != nil {
			return "", err
		}
		folder, path = made, filepath.Join(made, "chat.sock")
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		if folder != "" {
			_ = os.RemoveAll(folder)
		}
		return "", err
	}
	s.path, s.listener = path, listener
	go s.accept(listener)
	return path, nil
}

const suffixChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

// makeFolder makes the socket's folder, claudesaurus-chat- and six characters as Node's mkdtemp
// names it. os.MkdirTemp would add up to ten, and a socket's path may only be 104 bytes long on
// macOS, where the temporary folder's own path is long already.
func makeFolder() (string, error) {
	for attempt := 0; ; attempt++ {
		suffix := make([]byte, 6)
		for i := range suffix {
			suffix[i] = suffixChars[rand.IntN(len(suffixChars))]
		}
		folder := filepath.Join(os.TempDir(), "claudesaurus-chat-"+string(suffix))
		err := os.Mkdir(folder, 0o700)
		if err == nil || !os.IsExist(err) || attempt == 100 {
			return folder, err
		}
	}
}

// Close stops listening and removes the socket's folder, or only the socket when it was told
// where to listen: that folder is not its own.
func (s *Socket) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listener != nil {
		_ = s.listener.Close()
	}
	if s.path == "" {
		return
	}
	if s.fixed != "" {
		_ = os.RemoveAll(s.path)
		return
	}
	_ = os.RemoveAll(filepath.Dir(s.path))
}

func (s *Socket) accept(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		go s.serve(connection)
	}
}

func (s *Socket) serve(connection net.Conn) {
	defer connection.Close()
	line, err := bufio.NewReader(connection).ReadBytes('\n')
	if err != nil {
		return
	}
	message, ok := Parse(line[:len(line)-1])
	if !ok {
		_, _ = io.WriteString(connection, "refused\n")
		return
	}
	answer, err := s.handler(message)
	switch {
	case err != nil:
		_, _ = io.WriteString(connection, "refused "+jsfmt.Quote(err.Error())+"\n")
	case answer == nil:
		_, _ = io.WriteString(connection, "ok\n")
	default:
		_, _ = io.WriteString(connection, "ok "+jsfmt.Quote(*answer)+"\n")
	}
}

// The names Node gives the errors a chat that is gone answers with. They reach the agent as
// the text of a tool result, so they read the same as in the TypeScript.
var errnoNames = map[syscall.Errno]string{
	syscall.ENOENT:       "ENOENT",
	syscall.ECONNREFUSED: "ECONNREFUSED",
	syscall.EACCES:       "EACCES",
	syscall.EPERM:        "EPERM",
	syscall.ENOTSOCK:     "ENOTSOCK",
	syscall.ECONNRESET:   "ECONNRESET",
	syscall.EPIPE:        "EPIPE",
	syscall.ETIMEDOUT:    "ETIMEDOUT",
	syscall.EAGAIN:       "EAGAIN",
	syscall.ENOTDIR:      "ENOTDIR",
	syscall.ENAMETOOLONG: "ENAMETOOLONG",
}

func nodeError(call, path string, err error) error {
	var errno syscall.Errno
	if !errors.As(err, &errno) {
		return err
	}
	name, known := errnoNames[errno]
	if !known {
		return err
	}
	if path == "" {
		return errors.New(call + " " + name)
	}
	return errors.New(call + " " + name + " " + path)
}

// Send hands a message to the chat listening at socketPath and returns its answer, nil for a
// plain "ok". A refusal comes back as an error with the chat's reason.
func Send(socketPath string, message Message) (*string, error) {
	connection, err := net.Dial("unix", socketPath)
	if err != nil {
		return nil, nodeError("connect", socketPath, err)
	}
	defer connection.Close()
	if _, err := io.WriteString(connection, message.Encode()+"\n"); err != nil {
		return nil, nodeError("write", "", err)
	}
	reply, err := io.ReadAll(connection)
	if err != nil {
		return nil, nodeError("read", "", err)
	}
	line := jsfmt.Trim(string(reply))
	switch {
	case line == "ok":
		return nil, nil
	case strings.HasPrefix(line, "ok "):
		answer, ok := jsfmt.AsString(json.RawMessage(line[3:]))
		if !ok {
			return nil, errUnreadable
		}
		return &answer, nil
	case strings.HasPrefix(line, "refused "):
		reason, ok := jsfmt.AsString(json.RawMessage(line[8:]))
		if !ok {
			return nil, errUnreadable
		}
		return nil, errors.New(reason)
	}
	return nil, errors.New("The chat refused the message.")
}

var errUnreadable = errors.New("The chat's answer could not be read.")

func socketRecord(block string) string {
	return paths.State(nil, "sockets", jsfmt.SafeName(block))
}

// Publish records where the chat in the pane block listens, so that other chats find it.
// A failure is ignored.
func Publish(block, socketPath string) {
	if os.MkdirAll(paths.State(nil, "sockets"), 0o777) != nil {
		return
	}
	_ = os.WriteFile(socketRecord(block), []byte(socketPath), 0o666)
}

// SocketOf is where the chat in the pane block listens, "" if no chat published one.
func SocketOf(block string) string {
	record, err := os.ReadFile(socketRecord(block))
	if err != nil {
		return ""
	}
	return jsfmt.Trim(string(record))
}

// Unpublish forgets the record of the pane block, if it still names socketPath: a newer chat
// in the same pane keeps its own.
func Unpublish(block, socketPath string) {
	if SocketOf(block) == socketPath {
		_ = os.Remove(socketRecord(block))
	}
}

// QuestionParent sends a subagent's question to the chat that started it: the askParent of
// src/main/main.ts. parentBlock is the pane of that chat (the --parent-block flag), ownBlock
// this chat's pane (REX_BLOCK). parentSocket is that chat's socket for a subagent on another
// machine, which Rex forwards (the --parent-socket flag), and "" for one on the same machine,
// which finds the socket by the pane.
func QuestionParent(parentBlock, parentSocket, ownBlock, question string) (string, error) {
	if parentBlock == "" || ownBlock == "" {
		return "", errors.New("You were not started as a subagent.")
	}
	socket := parentSocket
	if socket == "" {
		socket = SocketOf(parentBlock)
	}
	if socket == "" {
		return "", errors.New("The agent that started you is not running any more.")
	}
	answer, err := Send(socket, Message{Type: SubagentQuestion, From: ownBlock, Question: question})
	if err != nil {
		return "", err
	}
	if answer == nil {
		return "Your question went to the agent that started you.", nil
	}
	return *answer, nil
}
