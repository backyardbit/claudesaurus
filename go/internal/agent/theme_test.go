package agent

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/backyardbit/claudesaurus/go/internal/protocol"
)

// The cases of src/main/theme.test.ts.

func themeOf(background, foreground []float64, ansi ...[]float64) TerminalTheme {
	theme := TerminalTheme{Background: background, Foreground: foreground, Ansi: make([][]float64, 16)}
	copy(theme.Ansi, ansi)
	return theme
}

var (
	tokyoNight = themeOf([]float64{26, 27, 38}, []float64{192, 202, 245},
		[]float64{21, 22, 30}, []float64{247, 118, 142}, []float64{158, 206, 106}, []float64{224, 175, 104}, []float64{122, 162, 247})
	tokyoNightDay = themeOf([]float64{225, 226, 231}, []float64{55, 96, 191},
		[]float64{233, 233, 237}, []float64{245, 42, 101}, []float64{88, 117, 57}, []float64{140, 108, 62}, []float64{46, 125, 233})
)

func withAlpha(colors [][]float64) [][]float64 {
	out := make([][]float64, len(colors))
	for i, color := range colors {
		if color != nil {
			out[i] = append(append([]float64{}, color...), 255)
		}
	}
	return out
}

func themeJSON(t *testing.T, theme TerminalTheme) string {
	t.Helper()
	encoded, err := protocol.Marshal(theme)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

func TestConvertsPixelEngineColorsToATerminalThemeAndSkipsIncompleteColors(t *testing.T) {
	equal(t, ThemeFromEngineColors(&EngineColors{Foreground: []float64{192, 202, 245, 255}, Palette: [][]float64{}}), (*TerminalTheme)(nil))
	got := ThemeFromEngineColors(&EngineColors{
		Background: []float64{26, 27, 38, 255},
		Foreground: []float64{192, 202, 245, 255},
		Palette:    withAlpha(tokyoNight.Ansi[:5]),
	})
	equal(t, *got, tokyoNight)
}

func TestFormatsHexColorsSchemeDetectionAndRexSetThemeArguments(t *testing.T) {
	equal(t, HexColor([]float64{26, 27, 38}), "#1a1b26")
	equal(t, IsDarkBackground([]float64{26, 27, 38}), true)
	equal(t, IsDarkBackground([]float64{225, 226, 231}), false)
	equal(t, RexSetThemeArgs(tokyoNight), RexThemeArgs{
		Background: "#1a1b26",
		Foreground: "#c0caf5",
		Palette:    []string{"0=#15161e", "1=#f7768e", "2=#9ece6a", "3=#e0af68", "4=#7aa2f7"},
		Scheme:     "dark",
	})
	equal(t, RexSetThemeArgs(tokyoNightDay).Scheme, "light")
}

func TestParsesCLAUDESAURUSTHEMEEnvValuesAndRejectsMalformedInput(t *testing.T) {
	equal(t, *ParseThemeEnv(themeJSON(t, tokyoNight)), tokyoNight)
	equal(t, ParseThemeEnv("not-json"), (*TerminalTheme)(nil))
	equal(t, ParseThemeEnv("{}"), (*TerminalTheme)(nil))
	equal(t, ParseThemeEnv(""), (*TerminalTheme)(nil))
}

func TestParsesGhosttyStyleRexThemeFiles(t *testing.T) {
	file := strings.Join([]string{
		"palette = 0=#15161e",
		"palette = 1=#f7768e",
		"palette = 2=#9ece6a",
		"palette = 3=#e0af68",
		"palette = 4=#7aa2f7",
		"background = #1a1b26",
		"foreground = #c0caf5",
	}, "\n")
	equal(t, *ParseRexThemeFile(file), tokyoNight)
	equal(t, ParseRexThemeFile("background = #1a1b26"), (*TerminalTheme)(nil))
}

// customThemesXML is Rex's preferences with the two Tokyo Night themes as themes the user made,
// their colours as fractions of 255.
func customThemesXML(t *testing.T, appearance string) string {
	t.Helper()
	fraction := func(color []float64) map[string]float64 {
		return map[string]float64{"red": color[0] / 255, "green": color[1] / 255, "blue": color[2] / 255}
	}
	custom := func(id, name string, theme TerminalTheme) map[string]any {
		ansi := []map[string]float64{}
		for _, color := range theme.Ansi[:5] {
			ansi = append(ansi, fraction(color))
		}
		return map[string]any{"id": id, "name": name, "palette": map[string]any{
			"background": fraction(theme.Background), "foreground": fraction(theme.Foreground), "ansi": ansi,
		}}
	}
	themes, err := json.Marshal([]any{custom("custom-dark", "Tokyo Night", tokyoNight), custom("custom-light", "Tokyo Night Day", tokyoNightDay)})
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`<plist><dict>
      <key>Workspace.appearance</key><string>%s</string>
      <key>Workspace.darkThemeID</key><string>custom-dark</string>
      <key>Workspace.lightThemeID</key><string>custom-light</string>
      <key>Workspace.customThemes</key><data>%s</data>
    </dict></plist>`, appearance, base64.StdEncoding.EncodeToString(themes))
}

func TestParsesRexPreferencesPlistXMLForDarkLightAndSystemAppearance(t *testing.T) {
	equal(t, ParseRexPlistXML(customThemesXML(t, "system"), true), RexPlistTheme{Theme: &tokyoNight, ThemeID: "custom-dark", Dark: true})
	equal(t, ParseRexPlistXML(customThemesXML(t, "system"), false), RexPlistTheme{Theme: &tokyoNightDay, ThemeID: "custom-light", Dark: false})
	equal(t, ParseRexPlistXML(customThemesXML(t, "dark"), false), RexPlistTheme{Theme: &tokyoNight, ThemeID: "custom-dark", Dark: true})
	equal(t, ParseRexPlistXML(customThemesXML(t, "light"), true), RexPlistTheme{Theme: &tokyoNightDay, ThemeID: "custom-light", Dark: false})
}

func TestCachesDarkAndLightThemesSeparatelyAndResolvesThemByScheme(t *testing.T) {
	file := filepath.Join(t.TempDir(), "theme.json")
	SaveCachedTheme(tokyoNightDay, file)
	equal(t, LoadCachedTheme(true, file), (*TerminalTheme)(nil))
	equal(t, *LoadCachedTheme(false, file), tokyoNightDay)
	SaveCachedTheme(tokyoNight, file)
	equal(t, *LoadCachedTheme(true, file), tokyoNight)
	equal(t, *LoadCachedTheme(false, file), tokyoNightDay)
}

func TestResolvesInitialThemeInPriorityOrderEngineColorsEnvRexConfigCacheDarkFallback(t *testing.T) {
	dir := t.TempDir()
	cacheFile := filepath.Join(dir, "theme.json")
	SaveCachedTheme(tokyoNightDay, cacheFile)

	engineColors := &EngineColors{
		Background: []float64{26, 27, 38, 255},
		Foreground: []float64{192, 202, 245, 255},
		Palette:    withAlpha(tokyoNight.Ansi),
	}
	noColors := &EngineColors{Palette: [][]float64{}}
	rex := func(theme *TerminalTheme, dark bool) func(bool) RexConfigTheme {
		return func(bool) RexConfigTheme { return RexConfigTheme{Theme: theme, Dark: dark} }
	}

	equal(t, *ResolveInitialTheme(InitialThemeOptions{
		EngineColors:  engineColors,
		InRex:         true,
		Env:           map[string]string{ThemeEnv: themeJSON(t, tokyoNightDay)},
		CacheFile:     cacheFile,
		ReadRexConfig: rex(&tokyoNightDay, false),
	}), tokyoNight)

	equal(t, *ResolveInitialTheme(InitialThemeOptions{
		EngineColors:        noColors,
		InRex:               true,
		ShouldUseDarkColors: true,
		Env:                 map[string]string{ThemeEnv: themeJSON(t, tokyoNight)},
		CacheFile:           cacheFile,
		ReadRexConfig:       rex(&tokyoNightDay, false),
	}), tokyoNight)

	equal(t, *ResolveInitialTheme(InitialThemeOptions{
		EngineColors:        noColors,
		InRex:               true,
		ShouldUseDarkColors: true,
		Env:                 map[string]string{},
		CacheFile:           cacheFile,
		ReadRexConfig:       rex(&tokyoNight, true),
	}), tokyoNight)

	equal(t, *ResolveInitialTheme(InitialThemeOptions{
		EngineColors:  noColors,
		InRex:         true,
		Env:           map[string]string{},
		CacheFile:     cacheFile,
		ReadRexConfig: rex(nil, false),
	}), tokyoNightDay)

	fallback := ResolveInitialTheme(InitialThemeOptions{
		EngineColors:        noColors,
		InRex:               true,
		ShouldUseDarkColors: true,
		Env:                 map[string]string{},
		CacheFile:           filepath.Join(dir, "missing.json"),
		ReadRexConfig:       rex(nil, true),
	})
	if fallback == nil || !IsDarkBackground(fallback.Background) {
		t.Errorf("got %+v", fallback)
	}
}

// Beyond the TypeScript cases: the cache file's bytes, and reading Rex's preferences through a
// stand-in for plutil, which only macOS has.

func TestWritesTheThemeCacheAsTheTypeScriptDoesAndOnlyWhenItChanges(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state", "theme.json")
	SaveCachedTheme(TerminalTheme{Background: []float64{250, 250, 250}, Foreground: []float64{0, 0, 0}, Ansi: [][]float64{{1, 2, 3}, nil}}, file)
	written, _ := os.ReadFile(file)
	light := `{"background":[250,250,250],"foreground":[0,0,0],"ansi":[[1,2,3],null]}`
	equal(t, string(written), `{"last":`+light+`,"dark":null,"light":`+light+`}`+"\n")

	// Writing replaces the file, so the same file afterwards means nothing was written.
	before, _ := os.Stat(file)
	SaveCachedTheme(TerminalTheme{Background: []float64{250, 250, 250}, Foreground: []float64{0, 0, 0}, Ansi: [][]float64{{1, 2, 3}, nil}}, file)
	after, _ := os.Stat(file)
	equal(t, os.SameFile(before, after), true)
	SaveCachedTheme(tokyoNight, file)
	after, _ = os.Stat(file)
	equal(t, os.SameFile(before, after), false)

	for _, text := range []string{`[]`, `{"last":{"background":[1]}}`, `{"dark":{"background":["a"],"foreground":[],"ansi":[]}}`} {
		broken := filepath.Join(t.TempDir(), "theme.json")
		os.WriteFile(broken, []byte(text), 0o644)
		equal(t, LoadCachedTheme(true, broken), (*TerminalTheme)(nil))
	}
}

func TestReadsRexsThemeFromItsPreferencesOnMacOS(t *testing.T) {
	dir := t.TempDir()
	plist := filepath.Join(dir, "com.superlogical.rex.plist")
	os.WriteFile(plist, []byte("binary plist"), 0o644)
	xml := filepath.Join(dir, "plist.xml")
	bin := filepath.Join(dir, "bin")
	os.Mkdir(bin, 0o755)
	script := "#!/bin/sh\n[ \"$1 $2 $3 $4\" = \"-convert xml1 -o -\" ] || exit 2\n[ \"$5\" = \"" + plist + "\" ] || exit 3\ncat \"" + xml + "\"\n"
	os.WriteFile(filepath.Join(bin, "plutil"), []byte(script), 0o755)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	os.WriteFile(xml, []byte(customThemesXML(t, "dark")), 0o644)
	read := func(dark bool, env map[string]string) RexConfigTheme {
		return ReadRexConfigTheme(RexConfigOptions{ShouldUseDarkColors: dark, Platform: "darwin", PlistPath: plist, Env: env})
	}
	equal(t, read(false, nil), RexConfigTheme{Theme: &tokyoNight, Dark: true})

	// A theme that is not one the user made is read from Rex's theme files, by name.
	config := filepath.Join(dir, "config")
	os.MkdirAll(filepath.Join(config, "rex", "themes"), 0o755)
	os.WriteFile(filepath.Join(config, "rex", "themes", "Tokyo Night Day"), []byte("background = #e1e2e7\nforeground = #3760bf\n"), 0o644)
	os.WriteFile(xml, []byte(`<plist><dict>
		<key>Workspace.appearance</key><string>light</string>
		<key>Workspace.themeID</key><string>Tokyo Night Day</string>
	</dict></plist>`), 0o644)
	got := read(true, map[string]string{"XDG_CONFIG_HOME": config})
	equal(t, got.Dark, false)
	equal(t, []any{got.Theme.Background, got.Theme.Foreground}, []any{tokyoNightDay.Background, tokyoNightDay.Foreground})
	equal(t, read(true, map[string]string{"XDG_CONFIG_HOME": dir}), RexConfigTheme{Dark: false})

	// Anywhere but macOS, and without a preferences file, there is nothing to read.
	equal(t, ReadRexConfigTheme(RexConfigOptions{ShouldUseDarkColors: true, Platform: "linux", PlistPath: plist}), RexConfigTheme{Dark: true})
	equal(t, ReadRexConfigTheme(RexConfigOptions{Platform: "darwin", PlistPath: filepath.Join(dir, "none.plist")}), RexConfigTheme{})
}

// A theme as Rex takes it: the value of CLAUDESAURUS_THEME for a new pane, and the argument of
// set_theme, each as JSON.stringify writes it in the TypeScript.
func TestAThemeIsWrittenForRexAsTheTypeScriptWritesIt(t *testing.T) {
	theme := TerminalTheme{
		Background: []float64{26, 27, 38},
		Foreground: []float64{192, 202, 245},
		Ansi:       [][]float64{{21, 22, 30}, nil, {158, 206, 106}},
	}
	equal(t, theme.JSON(), `{"background":[26,27,38],"foreground":[192,202,245],"ansi":[[21,22,30],null,[158,206,106]]}`)
	equal(t, theme.SetThemeArgs(), `{"background":"#1a1b26","foreground":"#c0caf5","palette":["0=#15161e","2=#9ece6a"],"scheme":"dark"}`)
	equal(t, *ParseThemeEnv(theme.JSON()), theme)
	equal(t, RexTheme(nil) == nil, true)
	equal(t, RexTheme(&theme).JSON(), theme.JSON())
}
