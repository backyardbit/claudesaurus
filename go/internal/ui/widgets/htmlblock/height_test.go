package htmlblock

import "testing"

func TestPreviewSnapshotBeforeAttachment(t *testing.T) {
	// A second browser can report an about:blank DOMSnapshot before the
	// sandboxed frame attaches. A 96-device-pixel placeholder must stay
	// 48 CSS pixels so the 64px document can determine the final height.
	for _, tc := range []struct{ device, scale, want float64 }{
		{96, 2, 48}, {128, 2, 64}, {96, 1.5, 64}, {106, 2, 53}, {97, 2, 49}, {1600, 2, 640},
	} {
		if got := snapshotHeight(tc.device, tc.scale); got != tc.want {
			t.Errorf("%g at %gx: got %g, want %g", tc.device, tc.scale, got, tc.want)
		}
	}
}
