package state

import (
	"cmp"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

var (
	code    = rx("(?s)(?:```.*?(?:```|$)|~~~.*?(?:~~~|$)|`[^`\\n]*`)")
	money   = rx(`^\d[\d,.]*[kKmMbB]?(?:[\s.,;:!?)\]]|$)`)
	display = rx(`(?s)\\\[(.+?)\\\]`)
	inline  = rx(`(?s)\\\((.+?)\\\)`)
	oneLine = rx(`(?m)^[ \t]*\$\$(.+?)\$\$[ \t]*$`)
)

func prose(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		var b strings.Builder
		for j, r := range l {
			if r == '$' && money.MatchString(l[j+1:]) {
				_, after, ok := strings.Cut(l[j+1:], "$")
				if !ok || len(after) > 0 && after[0] >= '0' && after[0] <= '9' {
					b.WriteByte('\\')
				}
			}
			b.WriteRune(r)
		}
		lines[i] = b.String()
	}
	block := func(s string) string { return "$$\n" + strings.TrimSpace(s) + "\n$$" }
	s = display.ReplaceAllStringFunc(strings.Join(lines, "\n"), func(s string) string { return "\n" + block(s[2:len(s)-2]) + "\n" })
	s = inline.ReplaceAllStringFunc(s, func(s string) string { return "$" + strings.TrimSpace(s[2:len(s)-2]) + "$" })
	return oneLine.ReplaceAllStringFunc(s, func(s string) string { return block(capture(oneLine, s)) })
}

func NormalizeMath(s string) string {
	var b strings.Builder
	start := 0
	for _, loc := range code.FindAllStringIndex(s, -1) {
		b.WriteString(prose(s[start:loc[0]]))
		b.WriteString(s[loc[0]:loc[1]])
		start = loc[1]
	}
	b.WriteString(prose(s[start:]))
	return b.String()
}

var opener = rx("(`{3,}|~{3,})")
var closer = rx("^[\\s>]*(`{3,}|~{3,})\\s*$")

func FenceIsOpen(s string) bool {
	l := strings.Split(s, "\n")
	a := capture(opener, l[0])
	if a == "" {
		return false
	}
	b := capture(closer, l[len(l)-1])
	return len(l) == 1 || len(b) < len(a) || b[0] != a[0]
}

type CodeBlock struct {
	Key                                               string
	SourceSelected, Copied                            bool
	Language, Source, Preview, Placeholder, LineLabel string
	Lines                                             int
	Writing, Previewable                              bool
	Start, End                                        int
}

var fenceStart = rx("^(?:[ \\t>]*)(?:[-+*] |\\d+[.)] )?(`{3,}|~{3,})[ \\t]*([^ \\t\\r\\n]*)")

// CodeBlocks supplies byte offsets into the normalized source and preview state.
func CodeBlocks(text string, streaming bool) []CodeBlock {
	lines := strings.Split(text, "\n")
	var out []CodeBlock
	offset := 0
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		start := offset
		offset += len(line) + 1
		m := fenceStart.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		c := CodeBlock{Start: start, Language: cmp.Or(m[2], "text")}
		c.Previewable = c.Language == "html" || c.Language == "svg"
		var body []string
		closed := false
		for i++; i < len(lines); i++ {
			l := lines[i]
			offset += len(l) + 1
			if strings.HasPrefix(capture(closer, l), m[1]) {
				closed = true
				break
			}
			body = append(body, strings.TrimPrefix(l, line[:strings.Index(line, m[1])]))
		}
		c.End = min(len(text), offset-1)
		c.Source = strings.Join(body, "\n")
		if !closed {
			c.Source = strings.TrimSuffix(c.Source, "\n")
		}
		if c.Source != "" {
			c.Lines = strings.Count(c.Source, "\n") + 1
		}
		c.LineLabel = fmt.Sprintf("%d line%s", c.Lines, plural(c.Lines))
		if c.Previewable {
			if streaming && !closed {
				c.Writing = true
				c.Placeholder = "Writing " + strings.ToUpper(c.Language) + "…"
			} else {
				c.Preview = c.Language
			}
		}
		out = append(out, c)
	}
	return out
}

var videoExt = rx(`(?i)\.(mp4|m4v|mov|webm)$`)
var webURL = rx(`(?i)^(https?|file)://`)
var scheme = rx(`(?i)^[a-z][a-z\d+.-]*:`)

func videoPath(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		s = s[:i]
	}
	if v, e := url.PathUnescape(s); e == nil && utf8.ValidString(v) {
		return v
	}
	return s
}

func IsVideo(s string) bool     { return videoExt.MatchString(videoPath(s)) }
func VideoName(s string) string { return Basename(videoPath(s)) }
func VideoURL(s, cwd string) string {
	if webURL.MatchString(s) {
		return s
	}
	path := videoPath(s)
	if !strings.HasPrefix(path, "/") {
		if cwd == "" || strings.HasPrefix(path, "~") || scheme.MatchString(path) {
			return ""
		}
		path = strings.TrimSuffix(cwd, "/") + "/" + strings.TrimPrefix(path, "./")
	}
	var b strings.Builder
	b.WriteString("file://")
	for i := 0; i < len(path); i++ {
		c := path[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("/-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

type VideoView struct {
	Source, Title, URL, Problem, Heading string
	Pause                                bool
}

func Video(source, title, cwd string) VideoView {
	v := VideoView{Source: source, Title: title, URL: VideoURL(source, cwd)}
	if v.URL == "" {
		v.fail("Give the full path to the file.")
	}
	return v
}

const convert = "Convert it to MP4 with H.264 video, or to WebM."

func (v *VideoView) fail(reason string) {
	v.Heading = "Cannot play " + VideoName(v.Source)
	v.Problem = reason
	v.URL = ""
}

func (v *VideoView) Loaded(width int) {
	if width == 0 {
		v.fail("It has sound but no video this player can decode, as with ProRes. " + convert)
	}
}

func (v *VideoView) Error(message string) {
	if strings.HasPrefix(message, "PipelineStatus") {
		v.fail("It is not a video this player can decode. " + convert)
	} else {
		v.fail("The file could not be opened. Check that it exists.")
	}
}

func (v *VideoView) Visible(visible bool) { v.Pause = !visible }
