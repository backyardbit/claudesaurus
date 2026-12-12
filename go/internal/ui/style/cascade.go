//go:build darwin && skia

package style

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/backyardbit/claudesaurus/go/internal/ui/gfx"
	l "github.com/backyardbit/claudesaurus/go/internal/ui/layout"
)

type Node = l.Node
type Env struct {
	Sans, Mono                          *l.Face
	Width, Height, containerHeight, rem float64
	Dark, Reduced, Starting             bool
}

var loaded = map[string]Env{}
var loadMu sync.Mutex

func Load(dir string) (Env, error) {
	loadMu.Lock()
	defer loadMu.Unlock()
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Env{}, err
	}
	if e, ok := loaded[dir]; ok {
		return e, nil
	}
	var e Env
	for _, name := range []string{"inter", "jetbrains-mono"} {
		paths, _ := filepath.Glob(filepath.Join(dir, name+"-latin-wght-normal-*.woff2"))
		if len(paths) == 0 {
			return e, fmt.Errorf("missing %s fonts under %s", name, dir)
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return e, err
		}
		f, err := gfx.LoadFont(data)
		if err != nil {
			return e, err
		}
		face := &l.Face{Name: name, Font: f}
		if name == "inter" {
			e.Sans = face
		} else {
			e.Mono = face
		}
	}
	loaded[dir] = e
	return e, nil
}

func anyMatch(n *Node, rules []rule) bool {
	for _, r := range rules {
		if match(n, r.Tests, "") {
			return true
		}
	}
	return false
}

func has(n *Node, rules []rule) bool {
	for _, k := range n.Children() {
		if !k.IsText && (anyMatch(k, rules) || has(k, rules)) {
			return true
		}
	}
	return false
}

func sibling(n *Node, d int) *Node {
	if n.Parent == nil {
		return nil
	}
	kids := n.Parent.Children()
	for i := slices.Index(kids, n) + d; i >= 0 && i < len(kids); i += d {
		if !kids[i].IsText {
			return kids[i]
		}
	}
	return nil
}

func match(n *Node, ts []test, pseudo string) bool {
	if n == nil {
		return false
	}
	for i, t := range ts {
		op := t.Op
		var ok bool
		switch op {
		case "*":
			ok = true
		case ">", " ":
			for p := n.Parent; p != nil; p = p.Parent {
				if match(p, ts[i+1:], "") {
					return true
				}
				if op == ">" {
					break
				}
			}
			return false
		case "+", "~":
			for p := sibling(n, -1); p != nil; p = sibling(p, -1) {
				if match(p, ts[i+1:], "") {
					return true
				}
				if op == "+" {
					break
				}
			}
			return false
		case ":root":
			ok = n.Parent == nil || n.Attr["data-native-page"] != ""
		case ":hover":
			ok = n.Hover
		case ":active":
			ok = n.Active
		case ":focus":
			ok = n.Focus
		case ":focus-visible":
			ok = n.FocusVisible
		case ":focus-within":
			ok = n.FocusWithin
		case ":disabled":
			_, ok = n.Attr["disabled"]
		case ":first-child":
			ok = sibling(n, -1) == nil
		case ":last-child":
			ok = sibling(n, 1) == nil
		case ":has":
			ok = has(n, t.Any)
		case ":is":
			ok = anyMatch(n, t.Any)
		case ":not":
			ok = !anyMatch(n, t.Any)
		default:
			switch op[0] {
			case ':':
				ok = pseudo == op
			case '#':
				ok = n.Attr["id"] == op[1:]
			case '.':
				for c := range strings.FieldsSeq(n.Cls) {
					if c == op[1:] {
						ok = true
						break
					}
				}
			case '[':
				k, v, eq := strings.Cut(op[1:len(op)-1], "=")
				a, exists := n.Attr[k]
				ok = exists && (!eq || a == strings.Trim(v, "\""))
			default:
				ok = n.Tag == op
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func (e Env) enabled(n *Node, r rule) bool {
	for _, c := range r.Conditions {
		if c == "start" {
			if !e.Starting {
				return false
			}
			continue
		}
		if strings.Contains(c, "reduced-motion") {
			if !e.Reduced {
				return false
			}
			continue
		}
		w := e.Width
		if strings.HasPrefix(c, "container") {
			p := n.Parent
			for p != nil && (p.Computed["container-type"] == "" && p.Computed["container"] == "" || strings.Contains(c, "swarms ") && !strings.HasPrefix(p.Computed["container"], "swarms ")) {
				p = p.Parent
			}
			if p == nil {
				return false
			}
			if p.W > 0 {
				w = p.W / l.Zoom
			}
		}
		lim := strings.TrimSuffix(strings.Split(c, ": ")[1], ")")
		if w > e.length(lim, 15).V {
			return false
		}
	}
	return true
}

func (e Env) Apply(root *Node) {
	if root.Attr == nil {
		root.Attr = map[string]string{}
	}
	root.Attr["data-scheme"] = "light"
	if e.Dark {
		root.Attr["data-scheme"] = "dark"
	}
	root.Walk(func(n *Node) {
		if strings.HasPrefix(n.Tag, "::") {
			return
		}
		var parent = l.Style{Face: e.Sans, FontSize: 16, Weight: 400, LineHeight: 1.2}
		if n.IsText || n.Tag == "anon" {
			n.S = n.Parent.S.Inherit()
			n.Vars = n.Parent.Vars
			return
		}
		n.Vars = map[string]string{}
		if page := n.Attr["data-native-page"]; page != "" {
			n.Vars["page"] = page
			n.Attr["data-scheme"] = root.Attr["data-scheme"]
		} else if n.Parent != nil {
			parent = n.Parent.S
			maps.Copy(n.Vars, n.Parent.Vars)
		} else if e.Dark {
			n.Vars["--bg"] = program.Colors[0]
			n.Vars["--fg"] = program.Colors[1]
		}
		local := e
		local.rem = 15
		if n.Vars["page"] == "projects" {
			local.rem = 13
		}
		n.S = parent.Inherit()

		switch n.Tag {
		case "pre":
			n.S.Pre, n.S.NoWrap = true, true
		case "button":
			n.S.Display = l.InlineBlock
			n.S.TextAlign = l.TextCenter
		case "input", "textarea":
			n.S.Display = l.InlineBlock
			n.S.Cursor = "text"
		case "span", "a", "strong", "em", "code", "kbd", "svg", "img", "b", "i", "small", "label":
			n.S.Display = l.Inline
		}
		var decl [][2]string
		for _, idx := range candidates(n) {
			r := program.Rules[idx]
			pseudo := ""
			if strings.HasPrefix(r.Tests[0].Op, "::") {
				pseudo = r.Tests[0].Op
			}
			if !match(n, r.Tests, pseudo) || !e.enabled(n, r) {
				continue
			}
			for _, d := range r.Decl {
				if pseudo != "" {
					d[0] = pseudo + "/" + d[0]
				}
				decl = append(decl, d)
			}
		}
		for _, k := range slices.Sorted(maps.Keys(n.Inline)) {
			decl = append(decl, [2]string{k, n.Inline[k]})
		}
		for _, d := range decl {
			if strings.HasPrefix(d[0], "--") {
				n.Vars[d[0]] = d[1]
			}
		}
		if (n.Parent == nil || n.Attr["data-native-page"] != "") && e.Dark {
			n.Vars["--bg"] = program.Colors[0]
			n.Vars["--fg"] = program.Colors[1]
			maps.Copy(n.Vars, n.Inline)
		}
		n.Computed = map[string]string{}
		for i, d := range decl {
			if strings.HasPrefix(d[0], "--") {
				n.Vars[d[0]] = expand(n.Vars[d[0]], n.Vars, 0)
				continue
			}
			v := expand(d[1], n.Vars, 0)
			decl[i][1] = v
			n.Computed[d[0]] = v
			if d[0] == "font-size" {
				n.S.FontSize = local.length(v, parent.FontSize).V
			}
		}
		for p := n.Parent; p != nil; p = p.Parent {
			if p.Computed["container-type"] == "size" && p.H > 0 {
				local.containerHeight = p.H / l.Zoom
				break
			}
		}
		for _, d := range decl {
			if d[0] == "gap" && d[1] == "inherit" {
				n.S.Gap, n.S.RowGap = parent.Gap, parent.RowGap
				continue
			}
			local.set(&n.S, d[0], d[1])
		}
		kids := n.Children()
		n.Before = e.generated(n, n.Before, "::before", decl)
		n.After = e.generated(n, n.After, "::after", decl)
		if n.Before != nil {
			kids = append([]*Node{n.Before}, kids...)
		}
		if n.After != nil {
			kids = append(kids, n.After)
		}
		n.Kids = kids
	})
}

func expand(s string, vars map[string]string, depth int) string {
	if depth > 24 {
		return ""
	}
	for {
		i := strings.Index(s, "var(")
		if i < 0 {
			return s
		}
		end := closeParen(s, i+3)
		if end < 0 {
			return ""
		}
		key, fallback, _ := strings.Cut(s[i+4:end], ",")
		v, ok := vars[strings.TrimSpace(key)]
		if !ok {
			v = strings.TrimSpace(fallback)
		}
		s = s[:i] + expand(v, vars, depth+1) + s[end+1:]
	}
}

func closeParen(s string, i int) int {
	depth := 0
	for ; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func (e Env) generated(parent, old *Node, tag string, decl [][2]string) *Node {
	if parent.Computed[tag+"/content"] != `""` {
		return nil
	}
	if old == nil {
		old = l.El(tag, "")
	}
	old.Parent = parent
	old.S = parent.S.Inherit()
	old.Computed = map[string]string{}
	for _, d := range decl {
		if key, ok := strings.CutPrefix(d[0], tag+"/"); ok {
			old.Computed[key] = d[1]
			e.set(&old.S, key, d[1])
		}
	}
	// The universal element rule for border-box does not select pseudo-elements.
	// Convert explicit content sizes to the border boxes the layout engine uses.
	if old.Computed["box-sizing"] != "border-box" {
		st := &old.S
		if st.Width.U == l.Px {
			st.Width.V += st.Padding[1] + st.Padding[3] + st.Border[1] + st.Border[3]
		}
		if st.Height.U == l.Px {
			st.Height.V += st.Padding[0] + st.Padding[2] + st.Border[0] + st.Border[2]
		}
	}
	return old
}
