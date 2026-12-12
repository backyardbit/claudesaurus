//go:build darwin && skia

package style

import (
	"slices"
	"strings"
)

// Index by a necessary condition on the subject. In a selector list every
// branch must have a key or the rule stays in the universal bucket.
func keys(tests []test) []string {
	for _, t := range tests {
		switch t.Op {
		case " ", ">", "~", "+":
			return nil
		case ":is":
			var keysForList []string
			for _, r := range t.Any {
				alternatives := keys(r.Tests)
				if len(alternatives) == 0 {
					keysForList = nil
					break
				}
				keysForList = append(keysForList, alternatives...)
			}
			if len(keysForList) > 0 {
				return keysForList
			}
		default:
			if !strings.ContainsAny(t.Op[:1], ":*[") {
				return []string{t.Op}
			}
		}
	}
	return nil
}

var subjects = map[string][]int{}

func init() {
	for i, r := range program.Rules {
		names := keys(r.Tests)
		if len(names) == 0 {
			names = []string{"*"}
		}
		for _, key := range names {
			key = r.Page + key
			subjects[key] = append(subjects[key], i)
		}
	}
}

func candidates(n *Node) []int {
	page := n.Vars["page"]
	out := slices.Clone(subjects[page+"*"])
	out = append(out, subjects[page+n.Tag]...)
	if id := n.Attr["id"]; id != "" {
		out = append(out, subjects[page+"#"+id]...)
	}
	for c := range strings.FieldsSeq(n.Cls) {
		out = append(out, subjects[page+"."+c]...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
