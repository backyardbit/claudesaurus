package katex

func (s style) scripts(base, sub, sup Box, hasSub, hasSup bool) Box {
	e := s.em()
	if base.limits && s.level == 0 {
		w := max(base.Width, sub.Width, sup.Width)
		b := Box{class: "op"}
		b.place(base, lu((w-base.Width)/2), 0)
		if hasSup {
			b.place(sup, lu((w-sup.Width+base.italic)/2), -max(base.Height+.2*e, base.Height+sup.Depth+.111*e))
			b.Height += .1 * e
		}
		if hasSub {
			b.place(sub, lu((w-sub.Width-base.italic)/2), base.Depth+max(.6*e, sub.Height+.166*e))
			b.Depth += .1 * e
		}
		return b
	}
	up := s.metric(.363, .431, .404)
	if s.cramped {
		up = s.metric(.289, .286, .294)
	} else if s.level == 0 {
		up = .413 * e
	}
	down := s.metric(.15, .143, .2)
	if hasSub && hasSup {
		down = s.metric(.247, .286, .4)
	}
	if len(base.Marks) != 1 || base.class == "op" {
		small := s.script(false)
		up = max(up, base.Height-small.metric(.386, .353, .494))
		down = max(down, base.Depth+small.metric(.05, .071, .1))
	}
	up = max(up, sup.Depth+.25*.431*e)
	if !hasSup {
		down = max(down, sub.Height-.8*.431*e)
	} else if hasSub {
		if gap := 4*s.rule() - (up - sup.Depth - sub.Height + down); gap > 0 {
			down += gap
			psi := max(0, .8*.431*e-up+sup.Depth)
			up += psi
			down -= psi
		}
	}
	x := base.Width
	if hasSub {
		base.place(sub, x-base.italic, down)
	}
	if hasSup {
		base.place(sup, x, -up)
	}
	base.Width += css(s.root, .05)
	base.italic = 0
	return base
}

func (s style) fraction(num, den Box, bar bool) Box {
	e := s.em()
	up, down := s.metric(.394, .384, .387), s.metric(.345, .344, .532)
	gap := s.rule()
	if !bar {
		up = s.metric(.444, .471, .504)
		gap *= 3
	}
	if s.level == 0 {
		up, down = .677*e, .686*e
		gap = 3 * s.rule()
		if !bar {
			gap = 7 * s.rule()
		}
	}
	pad := css(s.root, .12)
	w := max(num.Width, den.Width)
	b := Box{class: "ord"}
	if bar {
		top := .25*e + s.rule()/2
		up = max(up, top+gap+num.Depth)
		down = max(down, den.Height-.25*e+s.rule()/2+gap)
		b.line(pad, -top, w, s.rule())
	} else {
		delta := max(0, (gap-up-down+num.Depth+den.Height)/2)
		up += delta
		down += delta
		pad = 0
	}
	b.place(num, pad+lu((w-num.Width)/2), -up)
	b.place(den, pad+lu((w-den.Width)/2), down)
	b.Width = w + 2*pad
	if !bar {
		h := s.metric(1.01, 1.157, 1.42)
		if s.level == 0 {
			h = 2.39 * e
		}
		outer := s.delimiter("(", h)
		outer.place(b, outer.Width, 0)
		outer.place(s.delimiter(")", h), outer.Width, 0)
		outer.class = "ord"
		return outer
	}
	return b
}

func (s style) delimiter(token string, h float64) Box {
	if token == "." {
		return Box{Width: css(s.root, .12)}
	}
	if v, ok := symbols[token]; ok {
		token = v[2]
	}
	var a Box
	for _, font := range []string{"Main-Regular", "Size1-Regular", "Size2-Regular", "Size3-Regular", "Size4-Regular"} {
		r := []rune(token)
		if len(r) == 0 {
			break
		}
		if _, ok := metrics[font][int(r[0])]; !ok {
			continue
		}
		a = s.glyph(font, token, "ord")
		if a.Height+a.Depth >= h {
			break
		}
	}
	b := Box{}
	b.place(a, 0, (a.Height-a.Depth)/2-.25*s.em())
	return b
}

func (s style) delimit(left string, a Box, right string) Box {
	half := max(a.Height-.25*s.em(), a.Depth+.25*s.em())
	h := max(half*1.802, 2*half-.5*s.root)
	b := s.delimiter(left, h)
	b.class = "inner"
	b.place(a, b.Width, 0)
	b.place(s.delimiter(right, h), b.Width, 0)
	return b
}

func (s style) radical(a, index Box) Box {
	gap := s.rule() * 1.25
	if s.level == 0 {
		gap = s.rule() + .431*s.em()/4
	}
	e := s.em()
	required := (a.Height + a.Depth + gap + s.rule()) / e
	height, advance := 1., .833
	for _, h := range []float64{1.2, 1.8, 2.4, 3} {
		if height >= required {
			break
		}
		height = h
		advance = 1
	}
	rule := .04 * e
	gap += max(0, (height*e-rule-a.Height-a.Depth-gap)/2)
	shift := height*e - a.Height - gap - rule
	b := Box{class: "ord"}
	x := 0.
	if index.Width > 0 {
		x = index.Width + lu(5*e/18) - lu(10*e/18)
	}
	b.place(a, x+css(e, advance), 0)
	b.Height = height*e - shift + rule
	b.Depth = max(a.Depth, shift)
	if index.Width > 0 {
		b.place(index, lu(5*e/18), -.6*(b.Height-b.Depth))
	}
	b.Marks = append(b.Marks, Mark{X: x, Y: shift - (height+.08)*e, Width: b.Width - x, Height: (height + .08) * e, Size: e, Path: paths[int(height*1080+.5)], ViewHeight: height * 1080})
	return b.nested()
}

func (s style) matrix(rows [][]Box, align, name string) Box {
	widths := []float64{}
	e := s.em()
	for _, row := range rows {
		for j, c := range row {
			if j == len(widths) {
				widths = append(widths, 0)
			}
			widths[j] = max(widths[j], c.Width)
		}
	}
	y := 0.
	b := Box{class: "ord"}
	for i, row := range rows {
		above, below := .84*e, .36*e
		if name == "cases" {
			above *= 1.2
			below *= 1.2
		}
		ams := name == "aligned" || name == "align" || name == "align*" || name == "gathered"
		for _, c := range row {
			above = max(above, c.Height)
			below = max(below, c.Depth)
		}
		x := 0.
		for j, c := range row {
			extra := widths[j] - c.Width
			off := extra / 2
			if j < len(align) {
				switch align[j] {
				case 'l':
					off = 0
				case 'r':
					off = extra
				}
			}
			b.place(c, x+lu(off), y+above)
			x += widths[j]
			if ams {
				if j%2 == 1 {
					x += lu(e)
				}
			} else if name == "cases" {
				x += lu(e)
			} else {
				x += 2 * css(e, .5)
			}
		}
		if ams && i+1 < len(rows) {
			below += .3 * e
		}
		y += above + below
	}
	b.Height = y/2 + .25*e
	b.Depth = y - b.Height
	for i := range b.Marks {
		b.Marks[i].Y -= b.Height
	}
	return b
}
