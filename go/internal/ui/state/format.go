package state

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/agent"
	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
)

func Basename(path string) string {
	a := strings.Split(strings.TrimRight(path, "/"), "/")
	return cmp.Or(a[len(a)-1], path)
}

var home = rx(`^/(?:home|Users)/[^/]+`)

func ShortPath(path string) string {
	path = home.ReplaceAllString(path, "~")
	a := strings.Split(path, "/")
	if len(a) > 3 {
		return "…/" + strings.Join(a[len(a)-2:], "/")
	}
	return path
}

func fixed(v float64) string {
	// JS toFixed rounds exact ties upward.
	if math.Mod(v, 0.5) == 0.25 {
		v = math.Nextafter(v, math.Inf(1))
	}
	return fmt.Sprintf("%.1f", v)
}

func FormatDuration(ms int64) string {
	if ms < 1000 {
		return fmt.Sprintf("%dms", ms)
	}
	sec := float64(ms) / 1000
	if sec < 60 {
		return fixed(sec) + "s"
	}
	return fmt.Sprintf("%dm %.0fs", ms/60000, math.Round(sec-float64(ms/60000)*60))
}

func FormatCompactDuration(ms int64) string {
	sec := max(0, (ms+500)/1000)
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	m := sec / 60
	if m < 60 {
		if sec%60 == 0 {
			return fmt.Sprintf("%dm", m)
		}
		return fmt.Sprintf("%dm %ds", m, sec%60)
	}
	if m%60 == 0 {
		return fmt.Sprintf("%dh", m/60)
	}
	return fmt.Sprintf("%dh %dm", m/60, m%60)
}

func FormatTokens(n float64) string {
	if n >= 1e6 {
		return fixed(n/1e6) + "M"
	}
	if n >= 1e3 {
		return fixed(n/1e3) + "k"
	}
	return jsfmt.Number(n)
}

func FormatAge(iso string, now int64) string {
	d, err := time.Parse(time.RFC3339Nano, iso)
	if err != nil {
		d, err = time.Parse(time.DateOnly, iso)
		if err != nil {
			return ""
		}
	}
	sec := (now - d.UnixMilli()) / 1000
	for _, u := range []struct {
		n    int64
		unit string
	}{{365 * 86400, "y"}, {30 * 86400, "mo"}, {86400, "d"}, {3600, "h"}, {60, "m"}} {
		if sec >= u.n {
			return fmt.Sprintf("%d%s ago", sec/u.n, u.unit)
		}
	}
	return "just now"
}

type Theme struct {
	Background, Foreground, Red, Green, Yellow, Blue []float64
	Scheme                                           string
}

func Palette(t *agent.TerminalTheme, dark bool) Theme {
	if t == nil {
		if !dark {
			return Theme{Scheme: "light"}
		}
		t = &agent.TerminalTheme{Background: []float64{25, 23, 36}, Foreground: []float64{224, 222, 244}}
	}
	v := Theme{Background: t.Background, Foreground: t.Foreground, Scheme: "light"}
	var c [3]float64
	copy(c[:], t.Background)
	if .2126*c[0]+.7152*c[1]+.0722*c[2] < 127.5 {
		v.Scheme = "dark"
	}
	for i, dst := range []*[]float64{&v.Red, &v.Green, &v.Yellow, &v.Blue} {
		if len(t.Ansi) > i+1 {
			*dst = t.Ansi[i+1]
		}
	}
	return v
}
