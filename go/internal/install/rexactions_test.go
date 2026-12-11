package install

// bin/rex-actions.mjs has no TypeScript tests. These pin its output; the comparison against the
// TypeScript launcher's own files is in the port's report.

import (
	"os"
	"path/filepath"
	"testing"
)

// rexHome points Rex's config at a temp folder and returns init.lua's path. It never creates
// the folder, so each test decides whether Rex "is installed".
func rexHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("REX_CONFIG", "")
	return filepath.Join(home, ".config", "rex", "init.lua")
}

func read(t *testing.T, file string) string {
	t.Helper()
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func write(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o666); err != nil {
		t.Fatal(err)
	}
}

func addedBlock(pluginFile, command string) string {
	return "-- >>> claudesaurus >>>\n" +
		"-- Added by Claudesaurus, which keeps it up to date; `claudesaurus --remove-rex-actions` removes it.\n" +
		`dofile("` + pluginFile + `").setup({ command = { ` + command + " } })\n" +
		"-- <<< claudesaurus <<<"
}

const removedBlock = "-- >>> claudesaurus >>>\n" +
	"-- Removed by `claudesaurus --remove-rex-actions`. Delete these lines to have Claudesaurus add\n" +
	"-- its command palette actions again.\n" +
	"-- <<< claudesaurus <<<"

func TestThePluginIsTheRepositorysCopy(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "..", "rex", "claudesaurus.lua"))
	if err != nil {
		t.Skipf("no repository copy to compare with: %v", err)
	}
	if string(source) != string(Plugin) {
		t.Error("go/internal/install/claudesaurus.lua differs from rex/claudesaurus.lua: copy it again")
	}
}

func TestInstallDoesNothingWithoutARexConfigFolder(t *testing.T) {
	configFile := rexHome(t)
	reloads := 0
	if err := InstallRexActions(Plugin, []string{"/bin/claudesaurus"}, func() { reloads++ }); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Dir(configFile)) || reloads != 0 {
		t.Errorf("config folder made: %v, reloads: %d", exists(filepath.Dir(configFile)), reloads)
	}
}

func TestInstallWritesThePluginAndABlockIntoAnEmptyConfig(t *testing.T) {
	configFile := rexHome(t)
	if err := os.MkdirAll(filepath.Dir(configFile), 0o777); err != nil {
		t.Fatal(err)
	}
	reloads := 0
	reload := func() { reloads++ }
	command := []string{"/opt/node", `/a "b"\c.mjs`}
	if err := InstallRexActions(Plugin, command, reload); err != nil {
		t.Fatal(err)
	}
	pluginFile := filepath.Join(filepath.Dir(configFile), "plugins", "claudesaurus", "init.lua")
	if read(t, pluginFile) != string(Plugin) {
		t.Error("the plugin was not copied")
	}
	want := addedBlock(pluginFile, `"/opt/node", "/a \"b\"\\c.mjs"`) + "\n"
	if got := read(t, configFile); got != want {
		t.Errorf("init.lua =\n%s\nwant\n%s", got, want)
	}
	if reloads != 1 {
		t.Errorf("reloads = %d, want 1", reloads)
	}

	if err := InstallRexActions(Plugin, command, reload); err != nil {
		t.Fatal(err)
	}
	if reloads != 1 || read(t, configFile) != want {
		t.Errorf("a second install changed something: reloads = %d", reloads)
	}
}

func TestInstallAddsTheBlockAfterAnExistingConfig(t *testing.T) {
	configFile := rexHome(t)
	for existing, prefix := range map[string]string{
		"rex.theme = \"dark\"":         "rex.theme = \"dark\"\n\n",
		"rex.theme = \"dark\"\n\n\n\n": "rex.theme = \"dark\"\n\n",
		"  \n\t\n":                     "",
		"\ufeff\u00a0\n":               "",
	} {
		write(t, configFile, existing)
		if err := InstallRexActions(Plugin, []string{"/bin/claudesaurus"}, func() {}); err != nil {
			t.Fatal(err)
		}
		pluginFile := filepath.Join(filepath.Dir(configFile), "plugins", "claudesaurus", "init.lua")
		want := prefix + addedBlock(pluginFile, `"/bin/claudesaurus"`) + "\n"
		if got := read(t, configFile); got != want {
			t.Errorf("from %q, init.lua =\n%q\nwant\n%q", existing, got, want)
		}
	}
}

func TestInstallReplacesItsOwnBlockAndLeavesTheRestAlone(t *testing.T) {
	configFile := rexHome(t)
	pluginFile := filepath.Join(filepath.Dir(configFile), "plugins", "claudesaurus", "init.lua")
	write(t, configFile, "before()\n\n"+addedBlock("/old/init.lua", `"/old/claudesaurus"`)+"\nafter()\n")
	write(t, pluginFile, "-- an old plugin\n")
	reloads := 0
	if err := InstallRexActions(Plugin, []string{"/new/claudesaurus"}, func() { reloads++ }); err != nil {
		t.Fatal(err)
	}
	want := "before()\n\n" + addedBlock(pluginFile, `"/new/claudesaurus"`) + "\nafter()\n"
	if got := read(t, configFile); got != want {
		t.Errorf("init.lua =\n%s\nwant\n%s", got, want)
	}
	if read(t, pluginFile) != string(Plugin) || reloads != 1 {
		t.Errorf("plugin not replaced, or reloads = %d", reloads)
	}
}

func TestInstallLeavesARemovedBlockRemoved(t *testing.T) {
	configFile := rexHome(t)
	config := "before()\n" + removedBlock + "\n"
	write(t, configFile, config)
	if err := InstallRexActions(Plugin, []string{"/bin/claudesaurus"}, func() { t.Error("reloaded") }); err != nil {
		t.Fatal(err)
	}
	if read(t, configFile) != config {
		t.Error("init.lua changed")
	}
	if exists(filepath.Join(filepath.Dir(configFile), "plugins")) {
		t.Error("the plugin was installed")
	}
}

func TestRemoveDeletesThePluginAndEmptiesTheBlock(t *testing.T) {
	configFile := rexHome(t)
	pluginFile := filepath.Join(filepath.Dir(configFile), "plugins", "claudesaurus", "init.lua")
	write(t, configFile, "before()\n")
	if err := InstallRexActions(Plugin, []string{"/bin/claudesaurus"}, func() {}); err != nil {
		t.Fatal(err)
	}
	reloads := 0
	if err := RemoveRexActions(func() { reloads++ }); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Dir(pluginFile)) {
		t.Error("the plugin folder is still there")
	}
	if got, want := read(t, configFile), "before()\n\n"+removedBlock+"\n"; got != want {
		t.Errorf("init.lua =\n%s\nwant\n%s", got, want)
	}
	if reloads != 1 {
		t.Errorf("reloads = %d, want 1", reloads)
	}
}

func TestRemoveWithoutARexConfigFolderWritesNothing(t *testing.T) {
	configFile := rexHome(t)
	if err := RemoveRexActions(func() { t.Error("reloaded") }); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Dir(configFile)) {
		t.Error("the config folder was made")
	}
}

func TestRexConfigFileFollowsTheEnvironment(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("REX_CONFIG", "")
	if got, want := RexConfigFile(), filepath.Join(home, ".config", "rex", "init.lua"); got != want {
		t.Errorf("default = %q, want %q", got, want)
	}
	t.Setenv("XDG_CONFIG_HOME", "/xdg")
	if got := RexConfigFile(); got != "/xdg/rex/init.lua" {
		t.Errorf("with XDG_CONFIG_HOME = %q", got)
	}
	t.Setenv("REX_CONFIG", "/elsewhere/my.lua")
	if got := RexConfigFile(); got != "/elsewhere/my.lua" {
		t.Errorf("with REX_CONFIG = %q", got)
	}
}

func TestABlockIsWrittenAsStringReplaceWouldWriteIt(t *testing.T) {
	// The launcher puts the block in with String.prototype.replace, which reads $$, $&, $` and $'
	// in it. A path with those in it must come out the same.
	current := "-- >>> claudesaurus >>>\nold\n-- <<< claudesaurus <<<"
	got := withBlock("A\n"+current+"\nB", "x $$ y $& z $` w $' v $1 $")
	want := "A\nx $ y " + current + " z A\n w \nB v $1 $\nB"
	if got != want {
		t.Errorf("withBlock = %q, want %q", got, want)
	}
}

func TestStringsAreQuotedAsJSONStringifyQuotesThem(t *testing.T) {
	for text, want := range map[string]string{
		"/plain/path":          `"/plain/path"`,
		"a\"b\\c":              `"a\"b\\c"`,
		"\b\f\n\r\t\x01\x1f":   `"\b\f\n\r\t\u0001\u001f"`,
		"<&>\u2028\u2029é\x7f": "\"<&>\u2028\u2029é\x7f\"",
	} {
		if got := jsonString(text); got != want {
			t.Errorf("jsonString(%q) = %s, want %s", text, got, want)
		}
	}
}
