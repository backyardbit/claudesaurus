package page

import (
	"context"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/term"
)

// EngineColors are the colours a terminal answered with (internal/term), as the theme code
// reads them. It is nil for a terminal that has not said its background and foreground.
func EngineColors(colors term.Colors) *agent.EngineColors {
	channels := func(color *term.RGBA) []float64 {
		if color == nil {
			return nil
		}
		return []float64{float64(color[0]), float64(color[1]), float64(color[2]), float64(color[3])}
	}
	if colors.Background == nil || colors.Foreground == nil {
		return nil
	}
	engine := &agent.EngineColors{
		Background: channels(colors.Background),
		Foreground: channels(colors.Foreground),
		Palette:    make([][]float64, len(colors.Palette)),
	}
	for i, color := range colors.Palette {
		engine.Palette[i] = channels(color)
	}
	return engine
}

// Themes keeps a page's terminal theme: the theme half of openPage in src/main/page.ts, which
// is the same whatever draws the page. A renderer makes one with the colours its terminal
// reported and tells it of each change.
type Themes struct {
	mu      sync.Mutex
	current *agent.TerminalTheme
}

// NewThemes finds the theme to draw the first frame in (see agent.ResolveInitialTheme) from the
// colours the terminal reported, which may be nil, and from whether the system is in dark mode.
// A theme the terminal reported is remembered as the last one seen; one found any other way is
// given to the Rex pane, which then draws its own edges in it.
func NewThemes(options Options, colors *agent.EngineColors, dark bool) *Themes {
	fromEngine := agent.ThemeFromEngineColors(colors)
	if fromEngine != nil {
		agent.SaveCachedTheme(*fromEngine, agent.ThemeCacheFile(nil))
	}
	inRex := options.Rex != nil && options.Rex.Block != ""
	initial := agent.ResolveInitialTheme(agent.InitialThemeOptions{EngineColors: colors, InRex: inRex, ShouldUseDarkColors: dark})
	if inRex && fromEngine == nil && initial != nil {
		go options.Rex.SetBlockTheme(context.Background(), options.Rex.Block, *initial)
	}
	return &Themes{current: initial}
}

// Current is the theme as last seen, or nil.
func (t *Themes) Current() *agent.TerminalTheme {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.current
}

// Changed takes colours the terminal reported later. It returns the new theme, or nil when the
// colours do not make one.
func (t *Themes) Changed(colors *agent.EngineColors) *agent.TerminalTheme {
	return t.Set(agent.ThemeFromEngineColors(colors))
}

// Set takes a new theme, remembers it as the last one seen, and returns it. A nil theme changes
// nothing.
func (t *Themes) Set(theme *agent.TerminalTheme) *agent.TerminalTheme {
	if theme == nil {
		return nil
	}
	agent.SaveCachedTheme(*theme, agent.ThemeCacheFile(nil))
	t.mu.Lock()
	t.current = theme
	t.mu.Unlock()
	return theme
}

// SizeOf is a pane's size as the terminal reports it, for Handler.Resize.
func SizeOf(size term.ResizeEvent) Size {
	return Size{
		Cols: size.Cols, Rows: size.Rows, Width: size.Width, Height: size.Height,
		CellWidth: size.CellWidth, CellHeight: size.CellHeight,
	}
}

// Strategy is how a surface is to update the terminal for a drawing setting: "tiles" leaves
// the choice to the surface, as PixelGUI's tiles: "auto" does, and "patches" rewrites only what
// changed in one image, as its tiles: "off".
func Strategy(drawing protocol.Drawing) term.Strategy {
	if drawing == protocol.DrawingPatches {
		return term.StrategyFrameEdits
	}
	return term.StrategyAuto
}
