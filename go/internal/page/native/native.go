//go:build native && skia && darwin

// Package native installs the retained Go renderer when imported by the launcher.
package native

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/style"
)

// View runs on the page goroutine. Tree returns an html root. Widget callbacks
// can update the model synchronously. Worker results must use Bridge.Schedule.
type View interface {
	Post(channel string, value json.RawMessage)
	Tree() *ui.Node
}

// NewView is set by the widget integration before opening a page.
var NewView = Compose

type Bridge struct {
	Redraw   func()
	Schedule func(func())
	Send     func(channel string, args ...any)
	Typed    func(string, func(any, error), ...any)
	Invoke   func(channel string, done func(json.RawMessage, error), args ...any)
}

func init() { page.Renderer = Open }

// systemDark reports whether the system is in dark mode, for the theme to fall back on when the
// terminal has not said its colours. On macOS it asks the system (dark_darwin.go).
var systemDark = func() bool { return false }

type rendered struct {
	terminal   *term.Terminal
	themes     *page.Themes
	scene      ui.Scene
	options    page.Options
	mu         sync.Mutex
	queue      []func()
	wake, stop chan struct{}
	once       sync.Once
	view       View
	strategy   term.Strategy
}

func Open(o page.Options) (_ page.Page, err error) {
	t := o.Terminal
	defer func() {
		if err != nil && t != nil {
			t.Close()
		}
	}()
	if o.Cells {
		return nil, errors.New("native renderer requires terminal graphics")
	}
	if NewView == nil {
		return nil, errors.New("native renderer: install native.NewView before opening a page")
	}
	env, err := style.Load(filepath.Join(o.PagesDir, "ui", "assets"))
	if err != nil {
		return nil, err
	}
	if t == nil {
		t, err = term.Open(term.Options{KeyEventTypes: true})
		if err != nil {
			return nil, err
		}
	}
	r := &rendered{terminal: t, options: o, wake: make(chan struct{}, 1), stop: make(chan struct{})}
	r.themes = page.NewThemes(o, page.EngineColors(t.Colors()), systemDark())
	if c := t.Colors(); c.Background == nil || c.Foreground == nil {
		// The colours missed the start-up probe; ask again, and Run applies the answer.
		t.RequestColors()
	}
	r.scene.Env = env
	r.scene.Input.Copy = t.SetClipboard
	r.scene.Input.Cursor = t.SetPointer
	r.SetTitle(o.Name)
	return r, nil
}

func (r *rendered) enqueue(f func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	select {
	case <-r.stop:
		return
	default:
	}
	r.queue = append(r.queue, f)
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *rendered) Post(ch string, v any) {
	data, err := protocol.Marshal(v)
	if err != nil {
		return
	}
	r.enqueue(func() { r.view.Post(ch, data) })
}

func (r *rendered) SetDrawing(d protocol.Drawing) {
	r.enqueue(func() { r.strategy = page.Strategy(d) })
}

func (r *rendered) SetTitle(t string) { r.terminal.SetTitle(t) }

func (r *rendered) SetClipboard(t string) { r.terminal.SetClipboard(t) }

func (r *rendered) Theme() *agent.TerminalTheme { return r.themes.Current() }

func (r *rendered) Stop() { r.once.Do(func() { close(r.stop); r.terminal.Close() }) }

func args(values []any) ([]json.RawMessage, error) {
	out := make([]json.RawMessage, len(values))
	for i, v := range values {
		b, err := protocol.Marshal(v)
		if err != nil {
			return nil, err
		}
		out[i] = b
	}
	return out, nil
}

func (r *rendered) bridge(ctx context.Context, h page.Handler) Bridge {
	b := Bridge{Schedule: r.enqueue, Send: func(ch string, values ...any) {
		a, err := args(values)
		if err == nil && h.Receive != nil {
			r.enqueue(func() { h.Receive(ch, a) })
		}
	}, Typed: func(ch string, done func(any, error), values ...any) {
		a, err := args(values)
		go func() {
			var data any
			if err == nil && h.Invoke == nil {
				err = errors.New("no handler for " + ch)
			}
			if err == nil {
				data, err = h.Invoke(ctx, ch, a)
			}
			if done != nil {
				r.enqueue(func() { done(data, err) })
			}
		}()
	}}
	b.Invoke = func(ch string, done func(json.RawMessage, error), values ...any) {
		b.Typed(ch, func(v any, err error) {
			if done == nil {
				return
			}
			var raw []byte
			if err == nil {
				raw, err = protocol.Marshal(v)
			}
			done(raw, err)
		}, values...)
	}
	return b
}

func (r *rendered) update() {
	root := r.view.Tree()
	if th := r.Theme(); th != nil {
		if root.Inline == nil {
			root.Inline = map[string]string{}
		}
		root.Inline["--bg"] = agent.HexColor(th.Background)
		root.Inline["--fg"] = agent.HexColor(th.Foreground)
		for i, name := range []string{"--red", "--green", "--yellow", "--blue"} {
			delete(root.Inline, name)
			if i+1 < len(th.Ansi) && len(th.Ansi[i+1]) >= 3 {
				root.Inline[name] = agent.HexColor(th.Ansi[i+1])
			}
		}
		r.scene.Env.Dark = agent.IsDarkBackground(th.Background)
	}
	r.scene.Update(root)
}

func (r *rendered) Run(ctx context.Context, h page.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer r.Stop()
	defer r.scene.Close()
	select {
	case <-r.stop:
		return nil
	default:
	}
	r.view = NewView(r.options, r.bridge(ctx, h))
	if r.view == nil {
		return errors.New("native: unsupported page " + r.options.HTML)
	}
	if d, ok := r.view.(interface{ Attach(*ui.Scene) }); ok {
		d.Attach(&r.scene)
	}
	if closer, ok := r.view.(interface{ Close() }); ok {
		defer closer.Close()
	}
	scale, _ := strconv.ParseFloat(os.Getenv("PIXEL_DISPLAY_SCALE"), 64)
	if !(scale > 0 && scale <= 8) {
		scale = 2
	}
	r.scene.Input.Scale = scale
	if r.options.Rex != nil && r.options.Rex.Block != "" {
		r.scene.CornerRadius = 10 * scale
	}
	size := r.terminal.Size()
	zoom := pixel.PageZoom(pixel.BasePx(size.CellHeight), scale)
	var surface *term.Surface
	var strategy term.Strategy
	var tick <-chan time.Time
	dirty := true
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-r.stop:
			return nil
		default:
		}
		r.mu.Lock()
		queue := r.queue
		r.queue = nil
		r.mu.Unlock()
		for _, f := range queue {
			f()
			select {
			case <-r.stop:
				return nil
			default:
			}
		}
		dirty = dirty || len(queue) > 0
		if dirty && size.Width > 0 && size.Height > 0 {
			if v, ok := r.view.(interface{ Viewport(int, int, bool) }); ok {
				dark := r.scene.Env.Dark
				if th := r.Theme(); th != nil {
					dark = agent.IsDarkBackground(th.Background)
				}
				v.Viewport(int(float64(size.Width)/(scale*zoom)), int(float64(size.Height)/(scale*zoom)), dark)
			}
			r.scene.Zoom = scale * zoom
			r.update()
			if surface == nil || strategy != r.strategy {
				if surface != nil {
					surface.Close()
				}
				strategy = r.strategy
				surface = r.terminal.NewSurface(term.SurfaceOptions{Z: 1, Strategy: strategy})
				r.scene.Close()
			}
			frame, damage, active, err := r.scene.Frame(size.Width, size.Height, time.Now())
			if err != nil {
				return err
			}
			if d, ok := r.view.(interface{ AfterFrame() }); ok {
				d.AfterFrame()
			}
			if len(damage) > 0 {
				surface.Present(frame, damage...)
			}
			dirty = false
			tick = nil
			if active {
				tick = time.After(time.Second / 60)
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-r.stop:
			return nil
		case <-r.wake:
		case <-tick:
			dirty = true
		case event, ok := <-r.terminal.Events():
			if !ok {
				return nil
			}
			switch e := event.(type) {
			case term.ResizeEvent:
				if e.CellHeight != size.CellHeight && size.CellHeight > 0 && e.CellHeight > 0 {
					zoom = pixel.ScaleZoom(zoom, float64(e.CellHeight)/float64(size.CellHeight))
				}
				size = e
				dirty = true
				if h.Resize != nil {
					h.Resize(page.SizeOf(e))
				}
			case term.ColorsEvent:
				if th := r.themes.Changed(page.EngineColors(e.Colors)); th != nil {
					dirty = true
					if h.Theme != nil {
						h.Theme(*th)
					}
				}
			case term.FocusEvent:
				if h.Focus != nil {
					h.Focus(e.Focused)
				}
			default:
				if k, ok := event.(term.KeyEvent); ok && k.Kind == term.KeyPress && k.Mods.Ctrl {
					if k.Key == "q" {
						if h.Quit != nil {
							h.Quit()
						} else {
							return nil
						}
						continue
					}
					if dir, ok := map[string]int{"=": 1, "+": 1, "-": -1, "0": 0}[k.Key]; ok {
						zoom = pixel.StepZoom(zoom, dir)
						dirty = true
						continue
					}
				}
				if wheel, ok := event.(term.WheelEvent); ok && wheel.Precise && wheel.Mods.Ctrl {
					zoom = pixel.ScaleZoom(zoom, 1-wheel.DeltaY/100)
					dirty = true
					continue
				}
				if r.scene.Root != nil {
					dirty = r.scene.Handle(event)
				}
			}
		}
	}
}
