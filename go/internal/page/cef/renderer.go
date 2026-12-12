//go:build darwin

package cef

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/page"
	"github.com/backyardbit/claudesaurus/go/internal/page/pixel"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// Importing this package makes it the page renderer. The program must run under Main (with
// Config.Lazy, so CEF starts only for a page) for it to work.
func init() {
	page.Renderer = Open
}

// PagesEnv names the directory holding the built pages (dist/: ui/index.html, pr/index.html).
const PagesEnv = "CLAUDESAURUS_PAGES"

// PagesDir finds the built pages: $CLAUDESAURUS_PAGES, the app bundle's Resources/pages, or a
// dist/ above the executable or the working directory (a checkout).
func PagesDir() (string, error) {
	if dir := os.Getenv(PagesEnv); dir != "" {
		return dir, nil
	}
	if bundle := BundlePath(); bundle != "" {
		dir := filepath.Join(bundle, "Contents", "Resources", "pages")
		if _, err := os.Stat(filepath.Join(dir, "ui", "index.html")); err == nil {
			return dir, nil
		}
	}
	var starts []string
	if exe, err := os.Executable(); err == nil {
		starts = append(starts, filepath.Dir(exe))
	}
	if wd, err := os.Getwd(); err == nil {
		starts = append(starts, wd)
	}
	for _, start := range starts {
		for d := start; d != filepath.Dir(d); d = filepath.Dir(d) {
			if _, err := os.Stat(filepath.Join(d, "dist", "ui", "index.html")); err == nil {
				return filepath.Join(d, "dist"), nil
			}
		}
	}
	return "", errors.New("cef: the built pages are not found; set " + PagesEnv)
}

// rendered is a page.Page drawn by CEF: the Host, with what it reports queued until Run hands
// it to the main process's handler.
type rendered struct {
	host   *Host
	t      *term.Terminal
	themes *page.Themes

	mu      sync.Mutex
	handler page.Handler
	ready   chan struct{}
	ctx     context.Context
	backlog []func(page.Handler)
	wake    chan struct{}
	stopped chan struct{}
	once    sync.Once
}

func newRendered(t *term.Terminal) *rendered {
	return &rendered{t: t, ready: make(chan struct{}), wake: make(chan struct{}, 1), stopped: make(chan struct{})}
}

// Open is page.Renderer: it shows the page in the terminal with CEF.
func Open(options page.Options) (_ page.Page, err error) {
	t := options.Terminal
	defer func() {
		if err != nil && t != nil {
			t.Close()
		}
	}()
	if options.Cells {
		return nil, errors.New("cef: this terminal cannot show images, and the CEF renderer has no character-cell fallback")
	}
	path, err := filepath.Abs(filepath.Join(options.PagesDir, options.HTML))
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	err = Start()
	if err != nil {
		return nil, err
	}
	if t == nil {
		if t, err = term.Open(term.Options{KeyEventTypes: true}); err != nil {
			return nil, err
		}
	}
	r := newRendered(t)
	r.themes = page.NewThemes(options, page.EngineColors(t.Colors()), systemDark())
	var theme *pixel.Theme
	if initial := r.themes.Current(); initial != nil {
		theme = toPixelTheme(*initial)
	}
	pageURL := url.URL{Scheme: "file", Path: path}
	host, err := OpenHost(Options{
		Terminal: t,
		URL:      pageURL.String(),
		Theme:    theme,
		InRex:    options.Rex != nil && options.Rex.Block != "",
		OnSend:   r.receive,
		OnInvoke: r.invoke,
		OnQuit: func() {
			r.deliver(func(h page.Handler) {
				if h.Quit != nil {
					h.Quit()
				} else {
					r.Stop()
				}
			})
		},
		OnFocus: func(focused bool) {
			r.deliver(func(h page.Handler) {
				if h.Focus != nil {
					h.Focus(focused)
				}
			})
		},
		OnResize: func(e term.ResizeEvent) {
			r.deliver(func(h page.Handler) {
				if h.Resize != nil {
					h.Resize(page.SizeOf(e))
				}
			})
		},
		OnColors: func(c term.Colors) {
			theme := r.themes.Changed(page.EngineColors(c))
			if theme == nil {
				return
			}
			r.deliver(func(h page.Handler) {
				if h.Theme != nil {
					h.Theme(*theme)
				}
			})
		},
		OnReload: func() {
			r.deliver(func(h page.Handler) {
				if h.Reloaded != nil {
					h.Reloaded()
				}
			})
		},
		OnLoaded: func(zoom float64) {
			size := t.Size()
			r.deliver(func(h page.Handler) {
				if h.Note != nil {
					h.Note("info", map[string]any{"width": size.Width, "height": size.Height,
						"cellWidth": size.CellWidth, "cellHeight": size.CellHeight,
						"basePx": pixel.BasePx(size.CellHeight), "displayScale": r.host.scale, "zoom": zoom})
				}
			})
		},
	})
	if err != nil {
		return nil, err
	}
	r.host = host
	host.SetTitle(options.Name)
	return r, nil
}

func toPixelTheme(t agent.TerminalTheme) *pixel.Theme {
	data, err := json.Marshal(t)
	if err != nil {
		return nil
	}
	var out pixel.Theme
	if json.Unmarshal(data, &out) != nil {
		return nil
	}
	return &out
}

// deliver runs fn with the handler, in order, once Run has given one.
func (r *rendered) deliver(fn func(page.Handler)) {
	r.mu.Lock()
	r.backlog = append(r.backlog, fn)
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *rendered) receive(channel string, args []json.RawMessage) {
	r.deliver(func(h page.Handler) {
		if h.Receive != nil {
			h.Receive(channel, args)
		}
	})
}

// An invoke can arrive before Run (for example, the Projects startup call).
// It waits independently of the ordered receive queue.
func (r *rendered) invoke(channel string, args []json.RawMessage) (any, error) {
	select {
	case <-r.stopped:
		return nil, context.Canceled
	case <-r.ready:
	}
	if r.handler.Invoke == nil {
		return nil, errors.New("no handler for " + channel)
	}
	return r.handler.Invoke(r.ctx, channel, args)
}

func (r *rendered) Post(channel string, value any) {
	if err := r.host.Emit(channel, value); err != nil {
		r.host.logf("post: %v", err)
	}
}

func (r *rendered) SetTitle(title string)    { r.host.SetTitle(title) }
func (r *rendered) SetClipboard(text string) { r.host.SetClipboard(text) }

func (r *rendered) SetDrawing(drawing protocol.Drawing) {
	r.host.setStrategy(page.Strategy(drawing))
}

func (r *rendered) Theme() *agent.TerminalTheme { return r.themes.Current() }

func (r *rendered) Run(ctx context.Context, handler page.Handler) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r.handler, r.ctx = handler, ctx
	close(r.ready)
	for {
		r.mu.Lock()
		backlog := r.backlog
		r.backlog = nil
		r.mu.Unlock()
		for _, fn := range backlog {
			fn(handler)
		}
		select {
		case <-r.wake:
		case <-r.host.Done():
			r.Stop()
			return nil
		case <-r.stopped:
			return nil
		case <-ctx.Done():
			r.Stop()
			return nil
		}
	}
}

func (r *rendered) Stop() {
	r.once.Do(func() {
		r.host.Close()
		select {
		case <-r.host.Browser().Closed():
		case <-time.After(5 * time.Second):
		}
		r.t.Close()
		close(r.stopped)
	})
}

var _ page.Page = (*rendered)(nil)
