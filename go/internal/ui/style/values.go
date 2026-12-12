//go:build darwin && skia

package style

import (
	"math"
	"strconv"
	"strings"

	l "github.com/backyardbit/claudesaurus/go/internal/ui/layout"
	"github.com/backyardbit/claudesaurus/go/internal/ui/spike/css"
)

func parts(s string, sep byte) []string {
	var out []string
	start, depth := 0, 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || depth == 0 && s[i] == sep {
			if t := strings.TrimSpace(s[start:i]); t != "" {
				out = append(out, t)
			}
			start = i + 1
			continue
		}
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
		}
	}
	return out
}

func num(s string) float64 { v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64); return v }

func Color(v string) css.Color {
	switch v {
	case "white":
		return css.White
	case "black":
		return css.Black
	}
	if strings.HasPrefix(v, "#") {
		if len(v) == 4 {
			v = "#" + strings.Repeat(v[1:2], 2) + strings.Repeat(v[2:3], 2) + strings.Repeat(v[3:], 2)
		}
		if len(v) == 9 {
			if rgba, err := strconv.ParseUint(v[1:], 16, 32); err == nil {
				return css.RGB(uint8(rgba>>24), uint8(rgba>>16), uint8(rgba>>8)).WithAlpha(float64(rgba&255) / 255)
			}
		}
		if len(v) == 7 {
			if _, err := strconv.ParseUint(v[1:], 16, 32); err == nil {
				return css.Hex(v)
			}
		}
	}
	name, body, ok := strings.Cut(strings.TrimSuffix(v, ")"), "(")
	if !ok {
		return css.Transparent
	}
	if name == "color-mix" {
		p := parts(body, ',')
		if len(p) == 3 {
			a := parts(p[1], ' ')
			weight := 0.5
			if len(a) > 1 {
				weight = num(strings.TrimSuffix(a[1], "%")) / 100
			}
			if len(a) > 0 {
				x, y := Color(a[0]), Color(p[2])
				if p[0] == "in srgb" {
					u, w := weight*x.A, (1-weight)*y.A
					if u+w == 0 {
						return css.Transparent
					}
					return css.Color{R: (x.R*u + y.R*w) / (u + w), G: (x.G*u + y.G*w) / (u + w), B: (x.B*u + y.B*w) / (u + w), A: u + w}
				}
				return css.Mix(x, weight, y)
			}
		}
	}
	f := strings.Fields(body)
	if len(f) >= 3 {
		if name == "oklch" {
			light := num(strings.TrimSuffix(f[0], "%"))
			if strings.HasSuffix(f[0], "%") {
				light /= 100
			}
			return css.OKLCH(light, num(f[1]), num(f[2]), 1)
		}
		if name == "rgb" {
			return css.RGB(uint8(num(f[0])), uint8(num(f[1])), uint8(num(f[2])))
		}
	}
	return css.Transparent
}

func (e Env) length(v string, em float64) l.Len {
	if e.rem == 0 {
		e.rem = 15
	}
	if v == "auto" || v == "none" || v == "" {
		return l.Len{}
	}
	if strings.HasSuffix(v, ")") {
		name, body, _ := strings.Cut(v[:len(v)-1], "(")
		if name == "min" || name == "max" {
			a := parts(body, ',')
			if len(a) < 2 {
				return l.Len{}
			}
			x, y := e.length(a[0], em), e.length(a[1], em)
			if (x.V < y.V) == (name == "min") {
				return x
			}
			return y
		}
		if name == "calc" || name == "" {
			f := parts(body, ' ')
			if len(f) == 0 {
				return l.Len{}
			}
			var px, pct float64
			sign := 1.
			for i := 0; i < len(f); i++ {
				if f[i] == "+" || f[i] == "-" {
					sign = 1
					if f[i] == "-" {
						sign = -1
					}
					continue
				}
				a := e.length(f[i], em)
				factor := sign
				if i+2 < len(f) && (f[i+1] == "*" || f[i+1] == "/") {
					b := e.length(f[i+2], em)
					if f[i+1] == "/" {
						if b.V != 0 {
							factor /= b.V
						}
					} else if b.U == l.Pct {
						factor *= a.V
						a = b
					} else {
						factor *= b.V
					}
					i += 2
				}
				if a.U == l.Pct {
					pct += a.V * factor
					px += a.Offset * factor
				} else {
					px += a.V * factor
				}
			}
			if pct != 0 {
				return l.Len{U: l.Pct, V: pct, Offset: px}
			}
			return l.P(px)
		}
	}
	if strings.HasSuffix(v, "%") {
		return l.Pc(num(strings.TrimSuffix(v, "%")))
	}
	for _, a := range []struct {
		suffix string
		factor float64
	}{{"rem", e.rem}, {"em", em}, {"px", 1}, {"vw", e.Width / 100}, {"vh", e.Height / 100}, {"cqh", e.containerHeight / 100}} {
		if s, ok := strings.CutSuffix(v, a.suffix); ok {
			return l.P(num(s) * a.factor)
		}
	}
	return l.P(num(v))
}

func (e Env) set(s *l.Style, k, v string) {
	if v == "" || v == "inherit" || strings.HasPrefix(k, "--") {
		return
	}
	length := func(v string) l.Len { return e.length(v, s.FontSize) }
	fields := parts(v, ' ')
	if len(fields) == 0 {
		return
	}
	side := func() int {
		for i, suffix := range []string{"-top", "-right", "-bottom", "-left"} {
			if strings.HasSuffix(k, suffix) {
				return i
			}
		}
		return -1
	}
	switch k {
	case "display":
		s.Display = map[string]l.Display{"inline": l.Inline, "inline-block": l.InlineBlock, "flex": l.Flex, "inline-flex": l.InlineFlex, "grid": l.Grid, "inline-grid": l.InlineGrid, "none": l.None}[v]
	case "position":
		s.Fixed = v == "fixed"
		s.Position = map[string]l.Position{"relative": l.Relative, "absolute": l.Absolute, "fixed": l.Absolute}[v]
	case "z-index":
		s.ZIndex = int(num(v))
	case "width":
		s.Width = length(v)
	case "height":
		s.Height = length(v)
	case "max-width":
		s.MaxWidth = length(v)
	case "min-width":
		s.MinWidth = length(v)
	case "max-height":
		s.MaxHeight = length(v)
	case "min-height":
		s.MinHeight = length(v)
	case "top":
		s.Top = length(v)
	case "right":
		s.Right = length(v)
	case "bottom":
		s.Bottom = length(v)
	case "left":
		s.Left = length(v)
	case "margin", "margin-top", "margin-right", "margin-bottom", "margin-left", "padding", "padding-top", "padding-right", "padding-bottom", "padding-left", "padding-block", "inset":
		for i := range 4 {
			if side() != -1 && side() != i || k == "padding-block" && i%2 != 0 {
				continue
			}
			j := i % len(fields)
			if i == 3 && len(fields) == 3 {
				j = 1
			}
			a := length(fields[j])
			switch k[0] {
			case 'm':
				s.Margin[i] = a
			case 'p':
				s.Padding[i] = a.V
			case 'i':
				*[]*l.Len{&s.Top, &s.Right, &s.Bottom, &s.Left}[i] = a
			}
		}
	case "border", "border-top", "border-bottom", "border-left", "border-right":
		s.Dashed = len(fields) > 1 && fields[1] == "dashed"
		for i := range 4 {
			if side() == -1 || side() == i {
				s.Border[i] = length(fields[0]).V
			}
		}
		if len(fields) >= 3 {
			color := Color(fields[2])
			if k == "border-left" && s.Border[0]+s.Border[1]+s.Border[2] > 0 {
				s.LeftBorderColor = &color
			} else {
				s.BorderColor = color
				if k == "border" {
					s.LeftBorderColor = nil
				}
			}
		}
	case "border-bottom-width":
		s.Border[2] = length(v).V
	case "border-color", "border-bottom-color":
		if k == "border-color" {
			s.LeftBorderColor = nil
		}
		s.BorderColor = Color(v)
	case "border-radius":
		r := length(fields[0])
		s.Radius = r.V
		s.RadiusPct = r.U == l.Pct
	case "box-shadow":
		s.Shadows = nil
		for _, sh := range parts(v, ',') {
			f := parts(sh, ' ')
			inset := len(f) > 0 && f[0] == "inset"
			if inset {
				f = f[1:]
			}
			if len(f) < 3 {
				continue
			}
			a := l.Shadow{Inset: inset, X: length(f[0]).V, Y: length(f[1]).V, Color: Color(f[len(f)-1])}
			if len(f) > 3 {
				a.Blur = length(f[2]).V
			}
			if len(f) > 4 {
				a.Spread = length(f[3]).V
			}
			s.Shadows = append(s.Shadows, a)
		}
	case "background", "background-color":
		s.Background = Color(fields[0])
		s.Gradient = nil
		if body, ok := strings.CutPrefix(v, "linear-gradient("); ok {
			args := parts(strings.TrimSuffix(body, ")"), ',')
			if len(args) == 3 {
				a, b := parts(args[1], ' '), parts(args[2], ' ')
				if len(a) == 2 && len(b) == 2 {
					s.Gradient = &l.Gradient{Start: Color(a[0]), End: Color(b[0]), Fraction: length(a[1]).V / 100}
				}
			}
		}
	case "text-decoration":
		s.Decoration = v
	case "font-style":
		if v == "italic" && !strings.Contains(s.Features, "italic") {
			s.Features += ",italic"
		}
	case "color":
		s.Color = Color(v)
	case "::selection/background":
		s.Selection = Color(v)
	case "::-webkit-scrollbar-thumb/background":
		s.Thumb = Color(v)
	case "::placeholder/color":
		s.Placeholder = Color(v)
	case "stroke-width":
		s.StrokeWidth = num(v)
	case "stroke-linecap":
		s.RoundCap = v == "round"
	case "stroke", "fill":
		c := Color(v)
		if v == "currentColor" {
			c = s.Color
		}
		if k == "stroke" {
			s.Stroke = &c
		} else {
			s.Fill = &c
		}
	case "stroke-dasharray":
		for i, x := range strings.Fields(strings.ReplaceAll(v, ",", " ")) {
			if i < 2 {
				s.Dash[i] = num(x)
			}
		}
	case "opacity":
		s.Opacity = math.Max(0, math.Min(1, num(v)))
	case "transform-origin":
		if len(fields) >= 2 {
			s.Origin = [2]l.Len{length(fields[0]), length(fields[1])}
		}
	case "transform":
		for _, t := range fields {
			name, args, ok := strings.Cut(strings.TrimSuffix(t, ")"), "(")
			if !ok {
				continue
			}
			a := parts(args, ',')
			if len(a) == 0 {
				continue
			}
			switch name {
			case "scale":
				if len(a) == 1 {
					s.Scale = num(a[0])
				}
			case "skew":
				for i, angle := range a[:min(2, len(a))] {
					s.SkewDeg[i] = num(strings.TrimSuffix(angle, "deg"))
				}
			case "rotate":
				s.RotateDeg = num(strings.TrimSuffix(args, "deg"))
			case "translateX", "translate":
				s.TranslateX = length(a[0])
				if len(a) > 1 {
					s.TranslateY = length(a[1])
				}
			case "translateY":
				s.TranslateY = length(a[0])
			}
		}
	case "flex":
		if v == "none" {
			s.Grow, s.Shrink, s.Basis = 0, 0, l.Len{}
			return
		}
		s.Grow, s.Shrink, s.Basis = num(fields[0]), 1, l.Pc(0)
		if len(fields) > 1 {
			s.Shrink = num(fields[1])
		}
		if len(fields) > 2 {
			s.Basis = length(fields[2])
		}
	case "flex-direction":
		s.Column = v == "column"
	case "flex-shrink":
		s.Shrink = num(v)
	case "flex-basis":
		s.Basis = length(v)
	case "flex-wrap":
		s.Wrap = v == "wrap"
	case "gap":
		s.RowGap = length(fields[0]).V
		s.Gap = length(fields[len(fields)-1]).V
	case "column-gap":
		s.Gap = length(v).V
	case "row-gap":
		s.RowGap = length(v).V
	case "grid-template-columns":
		s.Tracks = len(fields)
		s.IconTrack = length(fields[0]).V
	case "grid-column":
		s.Subtitle = v == "2 / -1"
	case "text-overflow":
		s.Ellipsis = v == "ellipsis"
	case "-webkit-line-clamp":
		s.Clamp = int(num(v))
	case "outline":
		s.OutlineWidth = length(fields[0]).V
		if len(fields) >= 3 {
			s.OutlineColor = Color(fields[2])
		}
	case "outline-offset":
		s.OutlineOffset = length(v).V
	case "align-items", "align-self", "place-items":
		a := map[string]l.Align{"center": l.AlignCenter, "baseline": l.AlignBaseline, "flex-end": l.AlignEnd, "flex-start": l.AlignStart, "stretch": l.AlignStretch}[v]
		if k == "align-self" {
			s.AlignSelf = a
		} else {
			s.AlignItems = a
		}
	case "justify-content":
		s.Justify = map[string]l.Justify{"center": l.JustifyCenter, "flex-end": l.JustifyEnd, "space-between": l.JustifySpaceBetween}[v]
	case "overflow", "overflow-x", "overflow-y":
		s.Overflow = v != "visible"
		if k != "overflow-x" {
			s.ScrollY = v == "auto"
		}
		if k != "overflow-y" {
			s.ScrollX = v == "auto"
		}
	case "text-align":
		s.TextAlign = map[string]l.TextAlign{"center": l.TextCenter, "right": l.TextRight}[v]
	case "text-wrap", "text-wrap-style":
		s.Balance = v == "balance"
	case "white-space":
		s.NoWrap = v == "nowrap" || v == "pre"
		s.Pre = strings.HasPrefix(v, "pre")
	case "overflow-wrap":
		s.Anywhere = v == "anywhere"
	case "font-family":
		s.Face = e.Sans
		if strings.Contains(v, "Mono") {
			s.Face = e.Mono
		}
	case "font-weight":
		s.Weight = num(v)
	case "font-variant-numeric":
		if v == "tabular-nums" {
			s.Features = "tnum"
		}
	case "letter-spacing":
		s.LetterSpacing = length(v).V
	case "line-height":
		s.LineHeight = num(v)
		if s.LineHeight == 0 {
			s.LineHeight = length(v).V / s.FontSize
		}
	case "cursor":
		s.Cursor = v
	case "pointer-events":
		s.PointerEvents = v
	case "visibility":
		s.Visibility = v
	case "user-select":
		s.UserSelect = v
	}
}
