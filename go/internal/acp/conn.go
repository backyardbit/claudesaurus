// Package acp is a client for the Agent Client Protocol: JSON-RPC 2.0 over an agent's standard
// input and output, one message a line.
//
// It is written for this app rather than taken from an SDK because the app needs what the SDKs
// leave out: handlers for methods outside the protocol (cursor/ask_question, auth/status_update),
// a handler for every other notification (Grok's _x.ai/* ones), and messages passed on as the
// agent wrote them, unknown fields included.
//
// # Order
//
// The TypeScript SDK this replaces handles one message per event-loop task, so whatever a message
// sets off (a handler, or the code waiting on a response) has taken effect before the next message
// is looked at. The app depends on that: a session/update that follows the response to
// session/new must find the new session announced. A Conn keeps the same order:
//
//   - Handlers run on the reading goroutine, one at a time, in the order the messages arrived. A
//     request handler that has to wait (for the user, say) returns and replies later through its
//     Responder.
//   - Call returns a response together with a release function, and the next message is not read
//     until release is called. The caller does what must come first, then releases.
//
// A handler, or a caller that has not released, must therefore never wait for another message.
// Writing never waits: messages to the agent are queued and written by a goroutine of their own.
package acp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// ErrClosed is the error of a request the connection closed under, with the text the TypeScript
// SDK gives it.
var ErrClosed = errors.New("ACP connection closed")

// The JSON-RPC error codes ACP uses.
const (
	CodeParseError       = -32700
	CodeInvalidRequest   = -32600
	CodeMethodNotFound   = -32601
	CodeInvalidParams    = -32602
	CodeInternalError    = -32603
	CodeAuthRequired     = -32000
	CodeRequestCancelled = -32800
)

const cancelRequestMethod = "$/cancel_request"

// RPCError is an error response. Error is its message alone, which is what the app shows.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return e.Message }

func rpcError(code int, message string, data any) *RPCError {
	failure := &RPCError{Code: code, Message: message}
	if data != nil {
		if encoded, err := protocol.Marshal(data); err == nil {
			failure.Data = encoded
		}
	}
	return failure
}

// InvalidParams is the error for a request whose params cannot be read.
func InvalidParams(details string) *RPCError {
	return rpcError(CodeInvalidParams, "Invalid params", protocol.Object{{Key: "details", Value: details}})
}

// MethodNotFound is the error for a request nothing handles.
func MethodNotFound(method string) *RPCError {
	return rpcError(CodeMethodNotFound, `"Method not found": `+method, protocol.Object{{Key: "method", Value: method}})
}

// RequestHandler handles a request from the agent. It runs on the reading goroutine, so it must
// not wait: it either replies at once or keeps the Responder and replies later.
type RequestHandler func(method string, params json.RawMessage, reply *Responder)

// NotificationHandler handles a notification from the agent, on the reading goroutine.
type NotificationHandler func(method string, params json.RawMessage)

// Responder sends the one response to a request from the agent.
type Responder struct {
	conn   *Conn
	id     json.RawMessage
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// Context is cancelled when the agent withdraws the request with $/cancel_request, when the
// connection closes, and once the request is answered.
func (r *Responder) Context() context.Context { return r.ctx }

// Reply answers the request. Only the first Reply or Fail counts.
func (r *Responder) Reply(result any) {
	r.finish(func() any {
		return protocol.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: r.id}, {Key: "result", Value: result}}
	})
}

// Fail answers the request with an error: an *RPCError as it is, a cancelled context as "Request
// cancelled", and anything else as an internal error.
func (r *Responder) Fail(err error) {
	r.finish(func() any {
		var failure *RPCError
		switch {
		case errors.As(err, &failure):
		case r.ctx.Err() != nil && (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)):
			failure = rpcError(CodeRequestCancelled, "Request cancelled", nil)
		default:
			failure = rpcError(CodeInternalError, "Internal error", nil)
			if details := []byte(err.Error()); json.Valid(details) {
				failure.Data = details
			} else {
				failure.Data, _ = protocol.Marshal(protocol.Object{{Key: "details", Value: err.Error()}})
			}
		}
		return protocol.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: r.id}, {Key: "error", Value: failure}}
	})
}

func (r *Responder) finish(message func() any) {
	r.once.Do(func() {
		r.conn.forget(r.id, r)
		if !r.conn.isClosed() {
			r.conn.send(message())
		}
		r.cancel()
	})
}

// Async makes a RequestHandler of a function that may wait: it runs in a goroutine of its own,
// and its result or error is the reply.
func Async(handle func(ctx context.Context, params json.RawMessage) (any, error)) RequestHandler {
	return func(_ string, params json.RawMessage, reply *Responder) {
		go func() {
			result, err := handle(reply.Context(), params)
			if err != nil {
				reply.Fail(err)
				return
			}
			reply.Reply(result)
		}()
	}
}

type response struct {
	result json.RawMessage
	err    error
}

type pendingCall struct {
	done      chan response
	released  chan struct{}
	abandoned bool
}

// Conn is one connection to an agent.
type Conn struct {
	// Logf, when set before Start, is told of messages that cannot be handled. Messages can carry
	// secrets, so it is given their kind and never their contents.
	Logf func(format string, args ...any)

	mu            sync.Mutex
	requests      map[string]RequestHandler
	notifications map[string]NotificationHandler
	nextID        int64
	pending       map[int64]*pendingCall
	incoming      map[string]*Responder
	closeErr      error
	closed        chan struct{}
	closeOnce     sync.Once

	outMu   sync.Mutex
	outbox  [][]byte
	outWake chan struct{}
}

// New makes a connection that is not yet reading. Register handlers, then Start it.
func New() *Conn {
	return &Conn{
		requests:      map[string]RequestHandler{},
		notifications: map[string]NotificationHandler{},
		pending:       map[int64]*pendingCall{},
		incoming:      map[string]*Responder{},
		closed:        make(chan struct{}),
		outWake:       make(chan struct{}, 1),
	}
}

// OnRequest sets the handler for a request method. The method "*" handles every request no other
// handler takes; without one, such a request is answered "Method not found".
func (c *Conn) OnRequest(method string, handler RequestHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests[method] = handler
}

// OnNotification sets the handler for a notification method. The method "*" handles every
// notification no other handler takes.
func (c *Conn) OnNotification(method string, handler NotificationHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notifications[method] = handler
}

// Start begins reading the agent's messages from r and writing to w. When r ends the connection
// closes, after every message read from it has been handled.
func (c *Conn) Start(r io.Reader, w io.Writer) {
	go c.write(w)
	go c.read(r)
}

// Done is closed when the connection has closed.
func (c *Conn) Done() <-chan struct{} { return c.closed }

// Close closes the connection: requests waiting for a response fail with ErrClosed, and requests
// from the agent that are still open have their contexts cancelled. It does not close the reader
// or writer given to Start.
func (c *Conn) Close() { c.shutdown(nil) }

func (c *Conn) isClosed() bool {
	select {
	case <-c.closed:
		return true
	default:
		return false
	}
}

func (c *Conn) shutdown(cause error) {
	c.closeOnce.Do(func() {
		if cause == nil {
			cause = ErrClosed
		}
		c.mu.Lock()
		c.closeErr = cause
		pending := c.pending
		c.pending = map[int64]*pendingCall{}
		incoming := c.incoming
		c.incoming = map[string]*Responder{}
		close(c.closed)
		c.mu.Unlock()
		for _, call := range pending {
			call.done <- response{err: cause}
		}
		for _, responder := range incoming {
			responder.cancel()
		}
	})
}

func (c *Conn) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

// send queues a message for the agent.
func (c *Conn) send(message any) error {
	if c.isClosed() {
		return c.err()
	}
	line, err := protocol.Marshal(message)
	if err != nil {
		return err
	}
	c.outMu.Lock()
	c.outbox = append(c.outbox, append(line, '\n'))
	c.outMu.Unlock()
	select {
	case c.outWake <- struct{}{}:
	default:
	}
	return nil
}

func (c *Conn) err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closeErr != nil {
		return c.closeErr
	}
	return ErrClosed
}

func (c *Conn) write(w io.Writer) {
	for {
		select {
		case <-c.closed:
			return
		case <-c.outWake:
		}
		for {
			c.outMu.Lock()
			lines := c.outbox
			c.outbox = nil
			c.outMu.Unlock()
			if len(lines) == 0 {
				break
			}
			for _, line := range lines {
				if _, err := w.Write(line); err != nil {
					c.shutdown(nil)
					return
				}
			}
		}
	}
}

func (c *Conn) read(r io.Reader) {
	reader := bufio.NewReaderSize(r, 64*1024)
	for {
		line, err := reader.ReadBytes('\n')
		if trimmed := bytes.TrimSpace(line); len(trimmed) > 0 && !c.isClosed() {
			c.receive(trimmed)
		}
		if err != nil || c.isClosed() {
			break
		}
	}
	c.shutdown(nil)
}

func protocolError(failure *RPCError) any {
	return protocol.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: nil}, {Key: "error", Value: failure}}
}

func (c *Conn) receive(line []byte) {
	if !json.Valid(line) {
		c.send(protocolError(rpcError(CodeParseError, "Parse error", nil)))
		return
	}
	if line[0] == '[' {
		c.send(protocolError(rpcError(CodeInvalidRequest, "Invalid request: JSON-RPC batches are not supported", nil)))
		return
	}
	members, ok := protocol.ObjectMembers(line)
	if !ok {
		c.logf("acp: a message that is not an object")
		return
	}
	var id, method, params, result, failure json.RawMessage
	var hasID, hasResult, hasError bool
	for _, member := range members {
		switch member.Key {
		case "id":
			id, hasID = member.Value, true
		case "method":
			method = member.Value
		case "params":
			params = member.Value
		case "result":
			result, hasResult = member.Value, true
		case "error":
			failure, hasError = member.Value, true
		}
	}
	name, isCall := protocol.AsString(method)
	switch {
	case isCall && hasID:
		c.handleRequest(name, compact(id), params)
	case isCall:
		c.handleNotification(name, params)
	case hasID && (hasResult || hasError):
		c.handleResponse(id, result, failure, hasError)
	default:
		c.send(protocolError(rpcError(CodeInvalidRequest, "Invalid request", json.RawMessage(line))))
	}
}

func compact(data json.RawMessage) json.RawMessage {
	var buffer bytes.Buffer
	if err := json.Compact(&buffer, data); err != nil {
		return data
	}
	return buffer.Bytes()
}

func (c *Conn) handleRequest(method string, id, params json.RawMessage) {
	ctx, cancel := context.WithCancel(context.Background())
	responder := &Responder{conn: c, id: id, ctx: ctx, cancel: cancel}
	c.mu.Lock()
	handler, ok := c.requests[method]
	if !ok {
		handler, ok = c.requests["*"]
	}
	if ok {
		c.incoming[string(id)] = responder
	}
	c.mu.Unlock()
	if !ok {
		responder.Fail(MethodNotFound(method))
		return
	}
	handler(method, params, responder)
}

func (c *Conn) forget(id json.RawMessage, responder *Responder) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.incoming[string(id)] == responder {
		delete(c.incoming, string(id))
	}
}

func (c *Conn) handleNotification(method string, params json.RawMessage) {
	if method == cancelRequestMethod {
		id := protocol.Field(params, "requestId")
		if id == nil {
			return
		}
		c.mu.Lock()
		responder := c.incoming[string(compact(id))]
		c.mu.Unlock()
		if responder != nil {
			responder.cancel()
		}
		return
	}
	c.mu.Lock()
	handler, ok := c.notifications[method]
	if !ok {
		handler, ok = c.notifications["*"]
	}
	c.mu.Unlock()
	if ok {
		handler(method, params)
	}
}

func (c *Conn) handleResponse(id, result, failure json.RawMessage, failed bool) {
	number, err := strconv.ParseInt(string(bytes.TrimSpace(id)), 10, 64)
	if err != nil {
		c.logf("acp: a response to a request this side did not make")
		return
	}
	c.mu.Lock()
	call := c.pending[number]
	delete(c.pending, number)
	abandoned := call != nil && call.abandoned
	c.mu.Unlock()
	if call == nil {
		c.logf("acp: a response to a request this side did not make")
		return
	}
	if abandoned {
		return
	}
	if failed {
		decoded := &RPCError{}
		if err := json.Unmarshal(failure, decoded); err != nil {
			decoded = rpcError(CodeInternalError, "Internal error", nil)
		}
		call.done <- response{err: decoded}
	} else {
		call.done <- response{result: result}
	}
	select {
	case <-call.released:
	case <-c.closed:
	}
}

// Call sends a request and waits for its response. Until the release function it returns is
// called, the next message from the agent is not read: do first what must take effect before that
// message, then release. Release is safe to call more than once, and must be called before the
// caller waits on anything the agent sends.
//
// If ctx ends first, the request is withdrawn with $/cancel_request and Call returns ctx's error.
func (c *Conn) Call(ctx context.Context, method string, params any) (json.RawMessage, func(), error) {
	noRelease := func() {}
	call := &pendingCall{done: make(chan response, 1), released: make(chan struct{})}
	c.mu.Lock()
	if c.closeErr != nil {
		err := c.closeErr
		c.mu.Unlock()
		return nil, noRelease, err
	}
	id := c.nextID
	c.nextID++
	c.pending[id] = call
	c.mu.Unlock()

	message := protocol.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "id", Value: id}, {Key: "method", Value: method}}
	if params != nil {
		message = append(message, protocol.Member{Key: "params", Value: params})
	}
	if err := c.send(message); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, noRelease, err
	}

	var once sync.Once
	release := func() { once.Do(func() { close(call.released) }) }
	select {
	case got := <-call.done:
		return got.result, release, got.err
	case <-ctx.Done():
		c.mu.Lock()
		call.abandoned = true
		c.mu.Unlock()
		release()
		c.Notify(cancelRequestMethod, protocol.Object{{Key: "requestId", Value: id}})
		return nil, noRelease, ctx.Err()
	}
}

// Request sends a request and waits for its response, holding nothing back afterwards.
func (c *Conn) Request(ctx context.Context, method string, params any) (json.RawMessage, error) {
	result, release, err := c.Call(ctx, method, params)
	release()
	return result, err
}

// Notify sends a notification.
func (c *Conn) Notify(method string, params any) error {
	message := protocol.Object{{Key: "jsonrpc", Value: "2.0"}, {Key: "method", Value: method}}
	if params != nil {
		message = append(message, protocol.Member{Key: "params", Value: params})
	}
	return c.send(message)
}
