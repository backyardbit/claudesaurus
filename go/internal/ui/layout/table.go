//go:build darwin && skia

package layout

// layoutTable handles the rectangular, collapsed-border tables produced
// by GFM. Columns share their widest cell across head and body. The table
// itself is a scroll viewport when its intrinsic width exceeds available.
func (n *Node) layoutTable(available float64) float64 {
	var widths []float64
	for _, group := range n.Kids {
		for _, row := range group.Kids {
			if row.Tag != "tr" {
				continue
			}
			for j, cell := range row.Kids {
				if j == len(widths) {
					widths = append(widths, 0)
				}
				widths[j] = max(widths[j], cell.maxContent())
			}
		}
	}
	var total, y, half float64
	for _, w := range widths {
		total += w
	}
	n.W = min(available, total)
	for _, group := range n.Kids {
		group.H = 0
		group.relTo, group.ry, group.W = n, y, total
		for _, row := range group.Kids {
			if row.Tag != "tr" {
				continue
			}
			row.H = 0
			row.relTo, row.ry, row.W = group, group.H, total
			var x float64
			for j, cell := range row.Kids {
				cell.relTo, cell.rx = row, x
				// Interior rows have half the collapsed rule above and half below.
				top, bottom := cell.S.Border[0], cell.S.Border[2]
				if y+group.H > 0 {
					cell.S.Border[0], cell.S.Border[2] = bottom/2, bottom/2
				}
				cell.layout(widths[j], -1, total, -1)
				cell.S.Border[0], cell.S.Border[2] = top, bottom
				row.H = max(row.H, cell.H)
				x += widths[j]
			}
			// Collapsed horizontal borders straddle adjacent rows.
			if y == 0 && group.H == 0 && len(row.Kids) > 0 {
				half = D(row.Kids[0].S.Border[2]) / 2
				row.H -= half
			}
			for _, cell := range row.Kids {
				cell.H = row.H
			}
			group.H += row.H
		}
		y += group.H
	}
	return y + half
}
