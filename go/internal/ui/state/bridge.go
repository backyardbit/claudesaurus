package state

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
)

// PageBridge accepts page.Channel operation arguments (including the operation
// name). Invoke runs asynchronously. Deliver its reply on the UI loop with the
// typed value returned by page.Handler.Invoke, before JSON serialization.
type PageBridge struct {
	Send   func(args ...any)
	Invoke func(reply func(any, error), args ...any)
}

func (b PageBridge) emit(args ...any) {
	if b.Send != nil {
		b.Send(args...)
	}
}

func (b PageBridge) invoke(f func(any, error), args ...any) {
	if b.Invoke != nil {
		b.Invoke(f, args...)
	}
}

func (b PageBridge) Copy(text string) { b.emit("copy", text) }
func (b PageBridge) Quit()            { b.emit("quit") }

type Input = map[string]any
type RequestState struct {
	Loading, Loaded bool
	Problem         string
	serial          int
}

var remoteError = rx(`^Error invoking remote method '[^']+': (?:\w*Error: )?`)

func reason(err error) string {
	if err == nil {
		return ""
	}
	return remoteError.ReplaceAllString(err.Error(), "")
}

func (r *RequestState) load(b PageBridge, done func(any), args ...any) {
	r.Loading = true
	r.serial++
	serial := r.serial
	b.invoke(func(v any, err error) {
		if serial != r.serial {
			return
		}
		r.Loading = false
		r.Problem = reason(err)
		if err == nil {
			r.Loaded = true
			done(v)
		}
	}, args...)
}

func result[T any](v any) T {
	if x, ok := v.(T); ok {
		return x
	}
	raw, _ := json.Marshal(v)
	return decode[T](raw)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func uuid4() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
