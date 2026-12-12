package install

import (
	_ "embed"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode"
)

const (
	blockBegin = "-- >>> claudesaurus >>>"
	blockEnd   = "-- <<< claudesaurus <<<"
)

// Plugin is rex/claudesaurus.lua, the Rex plugin a build carries with it. The copy beside this
// file must stay byte for byte the same as the repository's (a test checks it).
//
//go:embed claudesaurus.lua
var Plugin []byte

// PluginFor is the plugin to install for the app in root: its own rex/claudesaurus.lua when it
// ships one (a newer version the launcher restarted into), and the embedded one otherwise.
func PluginFor(root string) []byte {
	if root != "" {
		if plugin, err := os.ReadFile(filepath.Join(root, "rex", "claudesaurus.lua")); err == nil {
			return plugin
		}
	}
	return Plugin
}

// RexConfigFile is Rex's init.lua: $REX_CONFIG, else rex/init.lua under $XDG_CONFIG_HOME or
// ~/.config.
func RexConfigFile() string {
	if config := os.Getenv("REX_CONFIG"); config != "" {
		return config
	}
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(HomeDir(), ".config")
	}
	return filepath.Join(base, "rex", "init.lua")
}

func readOrEmpty(file string) (string, error) {
	content, err := os.ReadFile(file)
	if err != nil {
		if exists(file) {
			return "", err
		}
		return "", nil
	}
	return string(content), nil
}

// blockIn is the marked block in config, markers included, and whether there is one.
func blockIn(config string) (string, bool) {
	start := strings.Index(config, blockBegin)
	if start == -1 {
		return "", false
	}
	end := strings.Index(config[start:], blockEnd)
	if end == -1 {
		return "", false
	}
	return config[start : start+end+len(blockEnd)], true
}

// isJSWhitespace matches what JavaScript's String.prototype.trim removes.
func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00a0, 0xfeff, 0x2028, 0x2029:
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

// expandReplacement applies the special patterns String.prototype.replace reads in a replacement
// string when the pattern is a plain string: $$, $&, $` and $'. The launcher passes the block
// through replace, so a path with a dollar sign in it comes out the same here.
func expandReplacement(replacement, matched, before, after string) string {
	if !strings.Contains(replacement, "$") {
		return replacement
	}
	var out strings.Builder
	for i := 0; i < len(replacement); i++ {
		if replacement[i] != '$' || i+1 >= len(replacement) {
			out.WriteByte(replacement[i])
			continue
		}
		switch replacement[i+1] {
		case '$':
			out.WriteByte('$')
		case '&':
			out.WriteString(matched)
		case '`':
			out.WriteString(before)
		case '\'':
			out.WriteString(after)
		default:
			out.WriteByte('$')
			continue
		}
		i++
	}
	return out.String()
}

// withBlock is config with block in place of its marked block, or added at the end.
func withBlock(config, block string) string {
	if current, ok := blockIn(config); ok {
		at := strings.Index(config, current)
		before, after := config[:at], config[at+len(current):]
		return before + expandReplacement(block, current, before, after) + after
	}
	if strings.TrimFunc(config, isJSWhitespace) == "" {
		return block + "\n"
	}
	return strings.TrimRight(config, "\n") + "\n\n" + block + "\n"
}

// jsonString quotes text as JSON.stringify does, which is how the launcher writes Lua strings.
func jsonString(text string) string {
	const hex = "0123456789abcdef"
	var out strings.Builder
	out.WriteByte('"')
	for _, r := range text {
		switch r {
		case '"':
			out.WriteString(`\"`)
		case '\\':
			out.WriteString(`\\`)
		case '\b':
			out.WriteString(`\b`)
		case '\f':
			out.WriteString(`\f`)
		case '\n':
			out.WriteString(`\n`)
		case '\r':
			out.WriteString(`\r`)
		case '\t':
			out.WriteString(`\t`)
		default:
			if r < 0x20 {
				out.WriteString(`\u00`)
				out.WriteByte(hex[r>>4])
				out.WriteByte(hex[r&0xf])
			} else {
				out.WriteRune(r)
			}
		}
	}
	out.WriteByte('"')
	return out.String()
}

// ReloadRex asks a running Rex to read its config again, without waiting for it and without the
// terminal's resume token.
func ReloadRex() {
	command := exec.Command("rex", "--autostart=false", "config", "reload")
	command.Env = EnvWithoutResumeToken(os.Environ())
	if err := command.Start(); err == nil {
		go func() { _ = command.Wait() }()
	}
}

// InstallRexActions puts plugin in Rex's config folder and loads it from a marked block in
// init.lua, with command as the way to start Claudesaurus. It does nothing when Rex has no config
// folder, or when the block was emptied by RemoveRexActions. reload runs when something changed;
// nil means ReloadRex.
func InstallRexActions(plugin []byte, command []string, reload func()) error {
	if reload == nil {
		reload = ReloadRex
	}
	configFile := RexConfigFile()
	configDir := filepath.Dir(configFile)
	if !exists(configDir) {
		return nil
	}
	config, err := readOrEmpty(configFile)
	if err != nil {
		return err
	}
	if current, ok := blockIn(config); ok && !strings.Contains(current, "dofile(") {
		return nil
	}

	pluginFile := filepath.Join(configDir, "plugins", "claudesaurus", "init.lua")
	parts := make([]string, len(command))
	for i, part := range command {
		parts[i] = jsonString(part)
	}
	setup := "dofile(" + jsonString(pluginFile) + ").setup({ command = { " + strings.Join(parts, ", ") + " } })"
	block := strings.Join([]string{
		blockBegin,
		"-- Added by Claudesaurus, which keeps it up to date; `claudesaurus --remove-rex-actions` removes it.",
		setup,
		blockEnd,
	}, "\n")

	changed := false
	installed, err := readOrEmpty(pluginFile)
	if err != nil {
		return err
	}
	if installed != string(plugin) {
		if err := os.MkdirAll(filepath.Dir(pluginFile), 0o777); err != nil {
			return err
		}
		if err := os.WriteFile(pluginFile, plugin, 0o666); err != nil {
			return err
		}
		changed = true
	}
	if next := withBlock(config, block); next != config {
		if err := os.WriteFile(configFile, []byte(next), 0o666); err != nil {
			return err
		}
		changed = true
	}
	if changed {
		reload()
	}
	return nil
}

// RemoveRexActions deletes the plugin and leaves an emptied marked block in init.lua, which keeps
// later runs from adding the actions again. nil reload means ReloadRex.
func RemoveRexActions(reload func()) error {
	if reload == nil {
		reload = ReloadRex
	}
	configFile := RexConfigFile()
	configDir := filepath.Dir(configFile)
	if err := os.RemoveAll(filepath.Join(configDir, "plugins", "claudesaurus")); err != nil {
		return err
	}
	if !exists(configDir) {
		return nil
	}
	block := strings.Join([]string{
		blockBegin,
		"-- Removed by `claudesaurus --remove-rex-actions`. Delete these lines to have Claudesaurus add",
		"-- its command palette actions again.",
		blockEnd,
	}, "\n")
	config, err := readOrEmpty(configFile)
	if err != nil {
		return err
	}
	if err := os.WriteFile(configFile, []byte(withBlock(config, block)), 0o666); err != nil {
		return err
	}
	reload()
	return nil
}
