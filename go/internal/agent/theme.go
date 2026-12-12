package agent

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/backyardbit/claudesaurus/go/internal/jsfmt"
	"github.com/backyardbit/claudesaurus/go/internal/paths"
	"github.com/backyardbit/claudesaurus/go/internal/protocol"
	"github.com/backyardbit/claudesaurus/go/internal/rex"
)

// TerminalTheme is the terminal's colours: its background and foreground, and its 16 ANSI
// colours, each a list of red, green and blue from 0 to 255. An ANSI colour that is not known is
// nil. It is the TerminalThemeSchema of src/shared/prFrame.ts.
type TerminalTheme struct {
	Background []float64
	Foreground []float64
	Ansi       [][]float64
}

func (t TerminalTheme) MarshalJSON() ([]byte, error) {
	channels := func(color []float64) any {
		if color == nil {
			return []float64{}
		}
		return color
	}
	ansi := make([]any, len(t.Ansi))
	for i, color := range t.Ansi {
		if color != nil {
			ansi[i] = color
		}
	}
	return protocol.Marshal(protocol.Object{
		{Key: "background", Value: channels(t.Background)},
		{Key: "foreground", Value: channels(t.Foreground)},
		{Key: "ansi", Value: ansi},
	})
}

func readNumbers(raw json.RawMessage) ([]float64, bool) {
	items, ok := protocol.AsArray(raw)
	if !ok {
		return nil, false
	}
	numbers := make([]float64, 0, len(items))
	for _, item := range items {
		number, ok := protocol.AsNumber(item)
		if !ok {
			return nil, false
		}
		numbers = append(numbers, number)
	}
	return numbers, true
}

// readTheme reads a theme that is exactly as its schema says, and reports false otherwise.
func readTheme(raw json.RawMessage) (*TerminalTheme, bool) {
	background, okBackground := readNumbers(protocol.Field(raw, "background"))
	foreground, okForeground := readNumbers(protocol.Field(raw, "foreground"))
	entries, okAnsi := protocol.AsArray(protocol.Field(raw, "ansi"))
	if !okBackground || !okForeground || !okAnsi {
		return nil, false
	}
	theme := &TerminalTheme{Background: background, Foreground: foreground, Ansi: make([][]float64, len(entries))}
	for i, entry := range entries {
		if protocol.IsNull(entry) {
			continue
		}
		color, ok := readNumbers(entry)
		if !ok {
			return nil, false
		}
		theme.Ansi[i] = color
	}
	return theme, true
}

// EngineColors are the colours the terminal reported to the renderer, each with an alpha
// channel the theme has no use for. A colour it did not report is nil.
type EngineColors struct {
	Background []float64
	Foreground []float64
	Palette    [][]float64
}

// ThemeEnv names the variable a parent passes its theme to a subagent's pane in.
const ThemeEnv = rex.ThemeEnv

var darkFallback = TerminalTheme{Background: []float64{25, 23, 36}, Foreground: []float64{224, 222, 244}, Ansi: [][]float64{}}

// clampByte is Math.max(0, Math.min(255, Math.round(value))).
func clampByte(value float64) float64 {
	return math.Max(0, math.Min(255, math.Floor(value+0.5)))
}

func rgb(channels []float64) []float64 {
	color := []float64{0, 0, 0}
	for i := range color {
		if i < len(channels) {
			color[i] = clampByte(channels[i])
		}
	}
	return color
}

// HexColor writes a colour as #rrggbb.
func HexColor(channels []float64) string {
	color := rgb(channels)
	return fmt.Sprintf("#%02x%02x%02x", int(color[0]), int(color[1]), int(color[2]))
}

// IsDarkBackground reports whether a background is dark enough to want light text on it.
func IsDarkBackground(channels []float64) bool {
	color := rgb(channels)
	return (0.2126*color[0]+0.7152*color[1]+0.0722*color[2])/255 < 0.5
}

// ThemeFromEngineColors makes a theme of the colours the terminal reported, or nil when it did
// not report both a background and a foreground.
func ThemeFromEngineColors(colors *EngineColors) *TerminalTheme {
	if colors == nil || colors.Background == nil || colors.Foreground == nil {
		return nil
	}
	theme := &TerminalTheme{Background: rgb(colors.Background), Foreground: rgb(colors.Foreground), Ansi: make([][]float64, 16)}
	for i := range theme.Ansi {
		if i < len(colors.Palette) && colors.Palette[i] != nil {
			theme.Ansi[i] = rgb(colors.Palette[i])
		}
	}
	return theme
}

// RexThemeArgs are a theme as `rex set-theme` takes it.
type RexThemeArgs struct {
	Background string
	Foreground string
	// Palette lists the known ANSI colours as "index=#rrggbb".
	Palette []string
	// Scheme is "dark" or "light".
	Scheme string
}

func RexSetThemeArgs(theme TerminalTheme) RexThemeArgs {
	args := RexThemeArgs{Background: HexColor(theme.Background), Foreground: HexColor(theme.Foreground), Palette: []string{}, Scheme: "light"}
	for i, color := range theme.Ansi {
		if color != nil {
			args.Palette = append(args.Palette, strconv.Itoa(i)+"="+HexColor(color))
		}
	}
	if IsDarkBackground(theme.Background) {
		args.Scheme = "dark"
	}
	return args
}

// ParseThemeEnv reads the theme a parent passed down, or nil when there is none to read.
func ParseThemeEnv(raw string) *TerminalTheme {
	if raw == "" || !json.Valid([]byte(raw)) {
		return nil
	}
	theme, _ := readTheme(json.RawMessage(raw))
	return theme
}

var hexRgb = regexp.MustCompile(`(?i)^#?([0-9a-f]{6})$`)

func parseHexRgb(raw string) []float64 {
	match := hexRgb.FindStringSubmatch(jsfmt.Trim(raw))
	if match == nil {
		return nil
	}
	value, _ := strconv.ParseInt(match[1], 16, 32)
	return []float64{float64(value >> 16 & 255), float64(value >> 8 & 255), float64(value & 255)}
}

var (
	lineBreak   = regexp.MustCompile(`\r?\n`)
	palettePair = regexp.MustCompile(`^(\d+)\s*=\s*(.+)$`)
)

// ParseRexThemeFile reads a theme file of Rex's, which are Ghostty's: lines of "background =
// #rrggbb", "foreground = #rrggbb" and "palette = index=#rrggbb". It is nil without both a
// background and a foreground.
func ParseRexThemeFile(content string) *TerminalTheme {
	var background, foreground []float64
	ansi := make([][]float64, 16)
	for _, rawLine := range lineBreak.Split(content, -1) {
		line := jsfmt.Trim(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key, value = jsfmt.Trim(key), jsfmt.Trim(value)
		switch key {
		case "background":
			background = parseHexRgb(value)
		case "foreground":
			foreground = parseHexRgb(value)
		case "palette":
			pair := palettePair.FindStringSubmatch(value)
			if pair == nil {
				continue
			}
			if index, err := strconv.Atoi(pair[1]); err == nil && index >= 0 && index < 16 {
				ansi[index] = parseHexRgb(pair[2])
			}
		}
	}
	if background == nil || foreground == nil {
		return nil
	}
	return &TerminalTheme{Background: background, Foreground: foreground, Ansi: ansi}
}

func plistValue(xml, key, tag, pattern string) (string, bool) {
	expression := regexp.MustCompile(`<key>` + regexp.QuoteMeta(key) + `</key>\s*<` + tag + `>(` + pattern + `)</` + tag + `>`)
	match := expression.FindStringSubmatch(xml)
	if match == nil {
		return "", false
	}
	return match[1], true
}

func plistString(xml, key string) (string, bool) {
	return plistValue(xml, key, "string", `[^<]*`)
}

var (
	anySpace  = regexp.MustCompile(`\s+`)
	notBase64 = regexp.MustCompile(`[^A-Za-z0-9+/_-]`)
)

// plistData reads a <data> value: base64, decoded as leniently as Node decodes it.
func plistData(xml, key string) (string, bool) {
	encoded, ok := plistValue(xml, key, "data", `(?s:.*?)`)
	if !ok || encoded == "" {
		return "", false
	}
	cleaned := notBase64.ReplaceAllString(anySpace.ReplaceAllString(encoded, ""), "")
	cleaned = strings.NewReplacer("-", "+", "_", "/").Replace(cleaned)
	if len(cleaned)%4 == 1 {
		cleaned = cleaned[:len(cleaned)-1]
	}
	decoded, err := base64.RawStdEncoding.DecodeString(cleaned)
	if err != nil {
		return "", true
	}
	return validUTF8(decoded), true
}

// RexPlistTheme is what Rex's preferences say of its theme: whether it is in dark mode, the id
// of the theme it uses then, and that theme's colours when it is one the user made.
type RexPlistTheme struct {
	Theme   *TerminalTheme
	ThemeID string
	Dark    bool
}

func floatColor(raw json.RawMessage) ([]float64, bool) {
	red, okRed := protocol.AsNumber(protocol.Field(raw, "red"))
	green, okGreen := protocol.AsNumber(protocol.Field(raw, "green"))
	blue, okBlue := protocol.AsNumber(protocol.Field(raw, "blue"))
	return []float64{clampByte(red * 255), clampByte(green * 255), clampByte(blue * 255)}, okRed && okGreen && okBlue
}

// ParseRexPlistXML reads Rex's preferences, as plutil prints them in XML. shouldUseDarkColors
// is the system's appearance, which decides when Rex follows the system.
func ParseRexPlistXML(xml string, shouldUseDarkColors bool) RexPlistTheme {
	dark := shouldUseDarkColors
	switch appearance, _ := plistString(xml, "Workspace.appearance"); appearance {
	case "dark":
		dark = true
	case "light":
		dark = false
	}
	themeKey := "Workspace.lightThemeID"
	if dark {
		themeKey = "Workspace.darkThemeID"
	}
	themeID, ok := plistString(xml, themeKey)
	if !ok {
		themeID, _ = plistString(xml, "Workspace.themeID")
	}
	none := RexPlistTheme{ThemeID: themeID, Dark: dark}
	customData, ok := plistData(xml, "Workspace.customThemes")
	if themeID == "" || !ok || customData == "" {
		return none
	}
	entries, ok := protocol.AsArray(json.RawMessage(customData))
	if !ok {
		return none
	}
	// Like the schema it ports, this takes the list whole or not at all.
	var matched *TerminalTheme
	for _, entry := range entries {
		var id, name *string
		for key, into := range map[string]**string{"id": &id, "name": &name} {
			if value := protocol.Field(entry, key); value != nil {
				if *into = protocol.OptionalString(value); *into == nil {
					return none
				}
			}
		}
		palette := protocol.Field(entry, "palette")
		background, okBackground := floatColor(protocol.Field(palette, "background"))
		foreground, okForeground := floatColor(protocol.Field(palette, "foreground"))
		if !okBackground || !okForeground {
			return none
		}
		theme := &TerminalTheme{Background: background, Foreground: foreground, Ansi: make([][]float64, 16)}
		if ansi := protocol.Field(palette, "ansi"); ansi != nil {
			colors, ok := protocol.AsArray(ansi)
			if !ok {
				return none
			}
			for i, raw := range colors {
				color, ok := floatColor(raw)
				if !ok {
					return none
				}
				if i < 16 {
					theme.Ansi[i] = color
				}
			}
		}
		if matched == nil && ((id != nil && *id == themeID) || (name != nil && *name == themeID)) {
			matched = theme
		}
	}
	return RexPlistTheme{Theme: matched, ThemeID: themeID, Dark: dark}
}

func rexConfigDir(env map[string]string) string {
	base, _ := getenv(env, "XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(paths.Home(), ".config")
	}
	return filepath.Join(base, "rex")
}

func readRexThemeFileByName(name string, env map[string]string) *TerminalTheme {
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, `\`) || strings.Contains(name, "..") {
		return nil
	}
	content, err := os.ReadFile(filepath.Join(rexConfigDir(env), "themes", name))
	if err != nil {
		return nil
	}
	return ParseRexThemeFile(validUTF8(content))
}

// RexConfigTheme is the theme Rex is set to use, when it can be found, and whether Rex is in
// dark mode.
type RexConfigTheme struct {
	Theme *TerminalTheme
	Dark  bool
}

// RexConfigOptions say where to look for Rex's theme. Platform is Go's name for the system and
// PlistPath Rex's preferences file; both default to this computer's. Env is the environment to
// find Rex's theme files through; nil is the process's.
type RexConfigOptions struct {
	ShouldUseDarkColors bool
	Platform            string
	PlistPath           string
	Env                 map[string]string
}

// ReadRexConfigTheme reads the theme Rex is set to use from its preferences. Rex only keeps
// them on macOS, where they are read with plutil; anywhere else there is no theme to find.
func ReadRexConfigTheme(options RexConfigOptions) RexConfigTheme {
	none := RexConfigTheme{Dark: options.ShouldUseDarkColors}
	platform := options.Platform
	if platform == "" {
		platform = runtime.GOOS
	}
	if platform != "darwin" {
		return none
	}
	plist := options.PlistPath
	if plist == "" {
		plist = filepath.Join(paths.Home(), "Library", "Preferences", "com.superlogical.rex.plist")
	}
	if _, err := os.Stat(plist); err != nil {
		return none
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	xml, err := exec.CommandContext(ctx, "plutil", "-convert", "xml1", "-o", "-", plist).Output()
	if err != nil {
		return none
	}
	parsed := ParseRexPlistXML(validUTF8(xml), options.ShouldUseDarkColors)
	if parsed.Theme != nil {
		return RexConfigTheme{Theme: parsed.Theme, Dark: parsed.Dark}
	}
	if parsed.ThemeID != "" {
		if fromFile := readRexThemeFileByName(parsed.ThemeID, options.Env); fromFile != nil {
			return RexConfigTheme{Theme: fromFile, Dark: parsed.Dark}
		}
	}
	return RexConfigTheme{Dark: parsed.Dark}
}

// ThemeCacheFile is where the last themes seen are kept. A nil env is the process's.
func ThemeCacheFile(env map[string]string) string { return paths.State(env, "theme.json") }

type cachedThemes struct {
	Last  *TerminalTheme `json:"last"`
	Dark  *TerminalTheme `json:"dark"`
	Light *TerminalTheme `json:"light"`
}

func readThemeCache(file string) cachedThemes {
	data, err := os.ReadFile(file)
	if err != nil || !protocol.IsObject(data) {
		return cachedThemes{}
	}
	var cached cachedThemes
	for key, into := range map[string]**TerminalTheme{"last": &cached.Last, "dark": &cached.Dark, "light": &cached.Light} {
		value := protocol.Field(data, key)
		if protocol.IsNull(value) {
			continue
		}
		theme, ok := readTheme(value)
		if !ok {
			return cachedThemes{}
		}
		*into = theme
	}
	return cached
}

// LoadCachedTheme is the last dark or light theme seen, or nil.
func LoadCachedTheme(dark bool, file string) *TerminalTheme {
	cached := readThemeCache(file)
	if dark {
		return cached.Dark
	}
	return cached.Light
}

// SaveCachedTheme remembers a theme as the last one seen, and as the last dark or light one.
// It writes nothing when that changes nothing.
func SaveCachedTheme(theme TerminalTheme, file string) {
	previous := readThemeCache(file)
	next := cachedThemes{Last: &theme, Dark: previous.Dark, Light: previous.Light}
	if IsDarkBackground(theme.Background) {
		next.Dark = &theme
	} else {
		next.Light = &theme
	}
	before, errBefore := protocol.Marshal(previous)
	after, errAfter := protocol.Marshal(next)
	if errBefore != nil || errAfter != nil || string(before) == string(after) {
		return
	}
	WriteAtomic(file, string(after)+"\n", nil)
}

// InitialThemeOptions are where ResolveInitialTheme looks, in order.
type InitialThemeOptions struct {
	// EngineColors are the colours the terminal reported, if it has.
	EngineColors *EngineColors
	// InRex says the terminal is Rex, whose preferences can be read.
	InRex               bool
	ShouldUseDarkColors bool
	// Env is the environment; nil is the process's.
	Env map[string]string
	// CacheFile is the theme cache; "" is the app's.
	CacheFile string
	// ReadRexConfig stands in for reading Rex's preferences, in tests.
	ReadRexConfig func(dark bool) RexConfigTheme
}

// ResolveInitialTheme finds the theme to draw the first frame in, before the terminal has
// answered: the colours the terminal reported, else the theme a parent passed down, else Rex's
// own setting, else the last theme seen for the appearance, else a dark theme when the
// appearance is dark. It is nil when there is nothing to go on.
func ResolveInitialTheme(options InitialThemeOptions) *TerminalTheme {
	if fromEngine := ThemeFromEngineColors(options.EngineColors); fromEngine != nil {
		return fromEngine
	}
	raw, _ := getenv(options.Env, ThemeEnv)
	if fromEnv := ParseThemeEnv(raw); fromEnv != nil {
		return fromEnv
	}
	dark := options.ShouldUseDarkColors
	if options.InRex {
		var rex RexConfigTheme
		if options.ReadRexConfig != nil {
			rex = options.ReadRexConfig(dark)
		} else {
			rex = ReadRexConfigTheme(RexConfigOptions{ShouldUseDarkColors: dark, Env: options.Env})
		}
		dark = rex.Dark
		if rex.Theme != nil {
			return rex.Theme
		}
	}
	cacheFile := options.CacheFile
	if cacheFile == "" {
		cacheFile = ThemeCacheFile(options.Env)
	}
	if fromCache := LoadCachedTheme(dark, cacheFile); fromCache != nil {
		return fromCache
	}
	if dark {
		fallback := darkFallback
		return &fallback
	}
	return nil
}

// JSON is the theme as the value of CLAUDESAURUS_THEME: JSON.stringify(theme). With
// SetThemeArgs it makes a TerminalTheme a rex.Theme.
func (t TerminalTheme) JSON() string {
	text, _ := protocol.Marshal(t)
	return string(text)
}

// SetThemeArgs is the argument of Rex's set_theme: JSON.stringify(rexSetThemeArgs(theme)).
func (t TerminalTheme) SetThemeArgs() string {
	args := RexSetThemeArgs(t)
	text, _ := protocol.Marshal(protocol.Object{
		{Key: "background", Value: args.Background},
		{Key: "foreground", Value: args.Foreground},
		{Key: "palette", Value: args.Palette},
		{Key: "scheme", Value: args.Scheme},
	})
	return string(text)
}

// RexTheme is a theme as the rex package takes one: nil, not a nil pointer in an interface,
// when there is none.
func RexTheme(theme *TerminalTheme) rex.Theme {
	if theme == nil {
		return nil
	}
	return *theme
}
