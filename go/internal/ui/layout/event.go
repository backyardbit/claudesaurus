//go:build darwin && skia

package layout

import "github.com/backyardbit/claudesaurus/go/internal/term"

type Event struct {
	Type                    string
	Target, Current         *Node
	Input                   term.Event
	Stopped, PreventDefault bool
}
type Editor interface{ Handle(*Event) }

func El(tag, cls string, kids ...*Node) *Node { return (&Node{Tag: tag, Cls: cls}).Add(kids...) }
func Text(s string) *Node                     { return &Node{Tag: "#text", IsText: true, Text: s} }
