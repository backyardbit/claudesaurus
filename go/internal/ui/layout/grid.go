//go:build skia && darwin

package layout

import (
	"strconv"
	"strings"
)

// Chat grids have one flexible track, optionally preceded by a fixed
// icon and followed by intrinsic columns. Subtitles span 2 / -1.
func (n *Node) layoutGrid(cw float64) float64 {
	tracks := n.S.Tracks
	equal := n.Computed["grid-template-columns"] == "repeat(3, minmax(0, 1fr))"
	if equal {
		tracks = 3
	}
	if tracks == 0 {
		tracks = 1
	}
	type cell struct {
		k               *Node
		row, start, end int
	}
	var cells []cell
	widths := make([]float64, tracks)
	row, col, flex := 0, 0, 0
	if tracks > 1 {
		widths[0] = D(n.S.IconTrack)
		flex = 1
	}
	// Explicit rows span columns 2 / -1 and do not consume an auto slot
	// in the first row, even when they precede the status in DOM order.
	lastRow := 0
	autoIcon := strings.HasPrefix(n.Computed["grid-template-columns"], "auto ")
	for _, k := range n.flexItems() {
		if explicit, _ := strconv.Atoi(k.Computed["grid-row"]); explicit > 0 && k.S.Subtitle && tracks > 1 {
			cells = append(cells, cell{k, explicit - 1, 1, tracks})
			lastRow = max(lastRow, explicit-1)
			continue
		}

		if col == tracks {
			row++
			col = 0
		}
		end := col + 1
		if k.S.Subtitle && tracks > 1 {
			if col > 1 {
				row++
			}
			col, end = 1, tracks
		}
		if autoIcon && col == 0 || !equal && col > flex {
			widths[col] = max(widths[col], k.maxContent())
		}
		cells = append(cells, cell{k, row, col, end})
		col = end
	}
	row = max(row, lastRow)
	if tracks == 4 && strings.Contains(n.Computed["grid-template-columns"], "fit-content(40%)") {
		widths[2] = min(widths[2], LU(cw*.4))
	}
	gap := D(n.S.Gap)
	avail := cw - gap*float64(tracks-1)
	for _, v := range widths {
		avail -= v
	}
	if equal {
		for i := range widths {
			widths[i] = LU(max(0, avail) / float64(tracks-i))
			avail -= widths[i]
		}
	} else {
		widths[flex] = max(0, avail)
	}
	pt, _, _, pl := n.pad()
	heights := make([]float64, row+1)
	for _, c := range cells {
		k := c.k
		x, w := pl, 0.
		for _, v := range widths[:c.start] {
			x += v + gap
		}
		for _, v := range widths[c.start:c.end] {
			w += v + gap
		}
		k.relTo = n
		k.rx = x
		k.layout(k.S.Width.resolve(cw, w-gap), -1, cw, -1)
		heights[c.row] = max(heights[c.row], k.H)
	}
	y := 0.
	for r, h := range heights {
		for _, c := range cells {
			if c.row == r {
				c.k.ry = pt + y
				if n.S.AlignItems == AlignCenter {
					c.k.ry += LU((h - c.k.H) / 2)
				}
			}
		}
		y += h
		if r < row {
			y += D(n.S.RowGap)
		}
	}
	return y
}
