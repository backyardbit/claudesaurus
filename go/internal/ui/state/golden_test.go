package state

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	p "github.com/backyardbit/claudesaurus/go/internal/protocol"
)

const goldenDir = "../../../../spec/golden/fixtures/"

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile(goldenDir + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	// Preserve the key order of embedded question forms.
	stamp := rx(`\{\s*"\$(now|iso)"\s*:\s*(-?\d+)\s*\}`)
	return stamp.ReplaceAllFunc(raw, func(b []byte) []byte {
		m := stamp.FindStringSubmatch(string(b))
		at := epoch.Add(time.Duration(count(m[2])) * time.Millisecond)
		if m[1] == "iso" {
			return []byte(at.Format(`"2006-01-02T15:04:05.000Z"`))
		}
		return []byte(strconv.FormatInt(at.UnixMilli(), 10))
	})
}

var epoch = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

func replay(t *testing.T, name string) *Chat {
	t.Helper()
	now := epoch.UnixMilli()
	c := NewChat(nil)
	c.Now = func() int64 { return now }
	var load func(string)
	load = func(name string) {
		var f struct {
			Messages []json.RawMessage
			Replies  map[string][]json.RawMessage
		}
		if err := json.Unmarshal(fixture(t, name), &f); err != nil {
			t.Fatal(err)
		}
		steps := func(a []json.RawMessage) {
			for _, step := range a {
				if include := p.OptionalString(p.Field(step, "$include")); include != nil {
					load(strings.TrimSuffix(*include, ".json"))
					continue
				}
				var pair [2]json.RawMessage
				if err := json.Unmarshal(step, &pair); err != nil {
					t.Fatal(err)
				}
				now += decode[int64](pair[0])
				m, err := p.DecodeMainMessage(pair[1])
				if err != nil {
					t.Fatal(err)
				}
				c.Apply(m)
			}
		}
		steps(f.Messages)
		if name == "agents" {
			c.Composer.Edit(c.State, "/agent ")
			eq(t, c.View().Composer.Title, "Listing agents…")
			steps(f.Replies["listAgents"])
		}
	}
	load(name)
	return c
}

func TestGoldenFixtures(t *testing.T) {
	for _, name := range strings.Fields("session connecting auth failed agents other-agent queue suggestion tools markdown streaming-html notices subagents") {
		t.Run(name, func(t *testing.T) {
			c := replay(t, name)
			v := c.View()
			rows := v.Rows
			find := func(id string) Row {
				t.Helper()
				for _, r := range rows {
					if r.ID == id {
						return r
					}
				}
				t.Fatalf("missing %s", id)
				return Row{}
			}
			switch name {
			case "session":
				eq(t, v.Welcome, true)
				eq(t, v.Account, "Claude Max")
				eq(t, v.Folder, "~/work/my-app")
				eq(t, v.Config.Models[0].Label, "Opus 5.5")
				eq(t, len(v.Config.Primary), 2)
				eq(t, len(v.Config.Rest), 1)
				eq(t, v.Config.Context.Percent, 76)
			case "connecting":
				eq(t, v.Detail, "Downloading Codex 0.61.0… 45%")
				eq(t, v.Composer.Placeholder, "Starting Codex…")
			case "auth":
				eq(t, v.AuthTitle, "Sign in to Grok")
				eq(t, len(v.Auth.Methods), 2)
				eq(t, strings.HasSuffix(value(v.Auth.Command), "grok login --api-key"), true)
			case "failed":
				eq(t, v.Fatal, "Claude stopped")
				eq(t, strings.Contains(v.Failure, "ENOSPC"), true)
				eq(t, rows[0].Text, "Run the migration.")
				eq(t, v.Composer.CanSend, false)
			case "agents":
				eq(t, len(v.Composer.Entries), 9)
				eq(t, v.Composer.Entries[0].Current, true)
				c.Composer.Edit(c.State, "/agent co")
				c.Handle(Key{Key: "ArrowRight"})
				m := c.View().Composer
				eq(t, m.Active, 1)
				eq(t, m.Entries[0].Name, "Codex")
				eq(t, m.Entries[1].Name, "OpenCode")
			case "other-agent":
				eq(t, v.Agent, "Codex")
				eq(t, v.Config.Models[0].Label, "GPT-5.6 Sol")
				eq(t, len(c.MatchCommands("/resume")), 0)
			case "queue":
				a := []string{"Also bump Node on CI", "And update the README"}
				for _, text := range a {
					c.Composer.Edit(c.State, text)
					c.Handle(Key{Key: "Enter"})
				}
				v = c.View()
				eq(t, v.Composer.Queue, a)
				eq(t, v.Config.Context.Tone, "yellow")
				eq(t, v.Composer.Stop, true)
				eq(t, find("q1").Tool.Command, "pnpm up --latest")
			case "suggestion":
				eq(t, v.Composer.Placeholder, "Run the tests   (Tab to use)")
				c.Handle(Key{Key: "Tab"})
				eq(t, c.Composer.Text, "Run the tests")
			case "tools":
				eq(t, len(rows), 5)
				eq(t, rows[1].Kind, "fold")
				eq(t, rows[2].ID, "write")
				eq(t, rows[4].Edits.Files, 2)
				c.Open.Preview("write")
				rows = c.View().Rows
				eq(t, find("write").Tool.Preview, true)
				c.Open.Toggle(rows[1].Key)
				rows = c.View().Rows
				eq(t, rows[2].Kind, "run")
				eq(t, find("edit").Tool.Detail, "ci.yml")
				c.Open.Toggle(rows[2].Key)
				for _, id := range []string{"agent", "edit", "bash-ok", "bash-fail", "mcp"} {
					c.Open.Toggle("tool:" + id)
				}
				rows = c.View().Rows
				eq(t, len(find("agent").Children), 2)
				eq(t, find("bash-ok").Tool.Duration, "1.3s")
				eq(t, find("bash-fail").Tool.Failed, true)
				eq(t, find("mcp").Tool.Input.Text != "", true)
				eq(t, find("edit").Tool.Edits.Added > 0, true)
			case "markdown":
				r := rows[1]
				eq(t, r.Blocks[0].Language, "python")
				eq(t, r.Blocks[1].Preview, "svg")
				eq(t, r.Blocks[2].Preview, "html")
				eq(t, strings.Contains(r.Text, "$5"), true)
				c.OpenLink(capture(rx(`\[the pull request\]\(([^)]+)\)`), r.Text))
				eq(t, c.View().Panel.EffectiveTab, "pr")
				eq(t, c.OpenPR.Number, 42)
			case "streaming-html":
				b := rows[1].Blocks[0]
				eq(t, b.Placeholder, "Writing HTML…")
				eq(t, b.LineLabel, "3 lines")
			case "notices":
				eq(t, find("c1").Label, "Conversation compacted")
				eq(t, find("c2").Label, "Compaction failed")
				eq(t, rows[1].Label, "Worked for 2.8s")
				c.Open.Toggle(rows[1].Key)
				eq(t, c.View().Rows[2].Label, "Thought for 2.3s")
				eq(t, rows[len(rows)-1].Text[:8], "Starting")
			case "subagents":
				eq(t, v.Panel.SidePanelOpen, false)
				eq(t, v.Panel.ActiveCount, 5)
				eq(t, v.Panel.ToggleLabel, "1 needs you")
				eq(t, find("sp1").Agents[0].Title, "Port the parser to Go")
				eq(t, find("sp5").Agents[0].Status, "failed")
				eq(t, find("dev").Tool.Meta, "Waiting on it")
				eq(t, rows[len(rows)-1].Kind, "parent")
				c.ToggleSidePanel()
				eq(t, c.View().Panel.EffectiveTab, "activity")
				eq(t, len(v.Panel.Finished), 3)
			}
		})
	}
}

func TestPreviewInteractions(t *testing.T) {
	c := replay(t, "markdown")
	now := c.Now()
	c.Now = func() int64 { return now }
	block := c.View().Rows[1].Blocks[2]
	c.Open.Toggle(block.Key)
	c.CopyBlock(block)
	b := c.View().Rows[1].Blocks[2]
	eq(t, b.SourceSelected, true)
	eq(t, b.Preview, "")
	eq(t, b.Copied, true)
	now += 1500
	eq(t, c.View().Rows[1].Blocks[2].Copied, false)
	eq(t, c.Toast, "Copied")
	now += 300
	eq(t, c.View().Toast, "")
	video := Video("test.mp4", "Movie", "/tmp")
	eq(t, video.URL, "file:///tmp/test.mp4")
	video.Loaded(0)
	eq(t, video.Heading, "Cannot play test.mp4")
	eq(t, strings.Contains(video.Problem, "ProRes"), true)
}
