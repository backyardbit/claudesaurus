//go:build darwin && skia

package celebration

import (
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/ui"
	"github.com/backyardbit/claudesaurus/go/internal/ui/state"
)

// View is owned by the shell's event loop. Stage is sampled once per party.
// Schedule should be the native bridge's Schedule function.
type View struct {
	Chat     *state.Chat
	Stage    func() Stage
	Schedule func(func())
	Reduced  bool
	// Replay supplies virtual elapsed seconds and random values for headless tests.
	ReplaySeconds func() float64
	ReplayRandom  func() float64
	current       *state.Celebration
	party         Party
	timer         *time.Timer
}

// Measure uses the previous frame's composer in device coordinates. Width,
// height and zoom are the same values passed to Scene.Frame and Scene.Zoom.
func Measure(root *ui.Node, width, height int, zoom float64) Stage {
	if zoom <= 0 {
		zoom = 1
	}
	w, h := float64(width)/zoom, float64(height)/zoom
	s := Stage{Width: w, Height: h, Ground: h - 80, Left: 24, Right: w - 24}
	if root != nil {
		root.Walk(func(n *ui.Node) {
			if n.Cls == "composer-wrap" && n.W > 0 {
				s.Left = n.X / zoom
				s.Right = (n.X + n.W) / zoom
				s.Ground = n.Y / zoom
			}
		})
	}
	return s
}

func (v *View) Working(model state.ChatView) *ui.Node {
	if v.Chat.TurnStartedAt == nil {
		return nil
	}
	elapsed := v.Chat.Now() - *v.Chat.TurnStartedAt
	if v.ReplaySeconds != nil {
		elapsed = int64(v.ReplaySeconds() * 1000)
	}
	return Working(model, elapsed, v.Reduced)
}

func (v *View) Celebration(model state.ChatView) *ui.Node {
	if model.Celebration == nil {
		return nil
	}
	if v.current != model.Celebration {
		v.Close()
		v.current = model.Celebration
		v.party = Party{Stage: v.Stage(), Still: v.Reduced, PR: v.current.PR, Random: v.ReplayRandom}
	}
	elapsed := max(0, v.Chat.Now()-v.current.ID)
	// Unrelated shell invalidations must not add physics steps.
	seconds := float64(elapsed) / 1000
	if v.ReplaySeconds != nil {
		seconds = v.ReplaySeconds()
	} else if v.timer != nil {
		seconds = v.party.last
	}
	n, done := v.party.Frame(seconds)
	if done {
		v.Close()
		v.Chat.EndCelebration()
		return nil
	}
	if schedule := v.Schedule; schedule != nil && v.timer == nil {
		delay := time.Second / 30
		if v.Reduced {
			delay = time.Duration(3000-elapsed) * time.Millisecond
		}
		current := v.current
		v.timer = time.AfterFunc(delay, func() {
			schedule(func() {
				if v.current == current {
					v.timer = nil
				}
			})
		})
	}
	return n
}

func (v *View) Close() {
	if v.timer != nil {
		v.timer.Stop()
		v.timer = nil
	}
	v.current = nil
	v.party = Party{}
}
