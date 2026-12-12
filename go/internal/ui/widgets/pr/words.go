package pr

import "regexp"

var spaces = regexp.MustCompile(`\s+`)
var word = regexp.MustCompile(`[\pL\pN_]+|\s+|.`)

// changes marks bytes outside a longest common subsequence of words.
// Bound quadratic work per visible pair and skip unrelated replacements.
func changes(s, other string) []bool {
	if s == other || len(s) > 4096 || len(other) > 4096 {
		return nil
	}
	a, b := word.FindAllString(s, 257), word.FindAllString(other, 257)
	if len(a) > 256 || len(b) > 256 {
		return nil
	}
	stride := len(b) + 1
	lcs := make([]uint16, (len(a)+1)*stride)
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			k := i*stride + j
			if a[i] == b[j] {
				lcs[k] = 1 + lcs[k+stride+1]
			} else {
				lcs[k] = max(lcs[k+1], lcs[k+stride])
			}
		}
	}
	if int(lcs[0])*3 < max(len(a), len(b)) {
		return nil
	}
	changed := make([]bool, len(s))
	for i, j, pos := 0, 0, 0; i < len(a); {
		k := i*stride + j
		if j < len(b) && a[i] == b[j] {
			j++
		} else if j < len(b) && lcs[k+1] > lcs[k+stride] {
			j++
			continue
		} else {
			for n := 0; n < len(a[i]); n++ {
				changed[pos+n] = true
			}
		}
		pos += len(a[i])
		i++
	}
	// Pierre includes interior whitespace in each contiguous changed range.
	for _, space := range spaces.FindAllStringIndex(s, -1) {
		if space[0] > 0 && space[1] < len(s) && changed[space[0]-1] && changed[space[1]] {
			for j := space[0]; j < space[1]; j++ {
				changed[j] = true
			}
		}
	}
	return changed
}
