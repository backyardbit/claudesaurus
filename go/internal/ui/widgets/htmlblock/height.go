package htmlblock

import "math"

// Convert the child document extent before enforcing the React CSS bounds.
func snapshotHeight(deviceHeight, scale float64) float64 {
	return math.Min(640, math.Max(48, math.Ceil(deviceHeight/scale)))
}
