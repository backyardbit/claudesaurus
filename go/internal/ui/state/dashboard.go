package state

import (
	"cmp"
	"fmt"
	"strings"
	"time"
)

type DashboardView struct {
	Tab, Query, Empty                        string
	Problems                                 []string
	Files, Artifacts, PullRequests, Routines []DashboardRow
	FileCount                                int
}

type DashboardRow struct {
	Name, Icon, Target, Thread, Detail, Age, Status, Next, Changes string
	Directory                                                      bool
	IndentRem                                                      float64
}

type SheetView struct {
	Kind, Title, Message, Problem, Content string
	Instructions, Model, Memory            string
	Repositories                           []string
}

func (s *ProjectPage) ToggleGroup(id string) {
	if s.Collapsed == nil {
		s.Collapsed = map[string]bool{}
	}
	s.Collapsed[id] = !s.Collapsed[id]
}

func (s *ProjectPage) ShowMore(g ThreadGroup) {
	if g.Hidden == 0 {
		delete(s.Shown, g.ID)
	} else {
		s.Shown[g.ID] = max(g.FirstRows, s.Shown[g.ID]) + 20
	}
}

func (s *ProjectPage) dashboardView(v ProjectView, now int64) DashboardView {
	d := DashboardView{Tab: s.Tab, Query: s.Query}
	loaded := func(key string) bool {
		r := value(s.Requests[key])
		if r.Problem != "" {
			problem := r.Problem
			if key == "roots" {
				problem = "Couldn’t load threads right now."
			}
			d.Problems = append(d.Problems, problem)
		}
		return r.Loaded
	}
	switch s.Tab {
	case "threads":
		if loaded("roots") && len(v.Groups) == 0 {
			d.Empty = "No threads match your search."
			if len(v.Threads) == 0 {
				d.Empty = "No threads yet. Ask for some work and it will show up here."
			}
		}
	case "library":
		artifacts, files := loaded("artifacts"), loaded("files")
		if artifacts && files && len(s.Files.Entries)+len(s.Artifacts) == 0 {
			d.Empty = "Nothing here yet. Files and artifacts Claude makes land here."
		}
		for _, a := range s.Artifacts {
			r := DashboardRow{Name: a.Title, Target: a.URL, Icon: FileIcon(".md"), Age: FormatAge(value(a.UpdatedAt), now)}
			if len(a.ThreadIDs) > 0 {
				r.Thread = a.ThreadIDs[0]
			}
			d.Artifacts = append(d.Artifacts, r)
		}
		for _, f := range s.Files.Entries {
			r := DashboardRow{Name: Basename(f.Path), Directory: f.IsDirectory, IndentRem: 0.5 + 1.1*float64(strings.Count(f.Path, "/")), Icon: "Folder"}
			if !r.Directory {
				d.FileCount++
				r.Target = f.Path
				r.Icon = FileIcon(r.Name)
				if f.SizeBytes != nil {
					r.Detail = FormatSize(*f.SizeBytes)
				}
			}
			d.Files = append(d.Files, r)
		}
	case "prs":
		if loaded("prs") && len(s.PullRequests) == 0 {
			d.Empty = "No pull requests yet. They come from the thread that made the changes."
		}
		for _, p := range s.PullRequests {
			r := DashboardRow{Name: p.Title, Target: p.URL, Thread: value(p.ThreadID), Status: p.State, Detail: fmt.Sprintf("%s#%.0f", Basename(p.Repository), p.Number), Age: FormatAge(value(p.UpdatedAt), now)}
			if p.Additions != nil && p.Deletions != nil {
				r.Changes = fmt.Sprintf("+%.0f −%.0f", *p.Additions, *p.Deletions)
			}
			d.PullRequests = append(d.PullRequests, r)
		}
	case "routines":
		if loaded("routines") && len(s.Routines) == 0 {
			d.Empty = "No scheduled tasks yet. Ask Claude in the project chat to set one up."
		}
		for _, a := range s.Routines {
			r := DashboardRow{Name: a.Name, Detail: a.Schedule, Status: "Paused", Icon: "Pause"}
			if a.Enabled {
				r.Status, r.Icon = "On", "Play"
			}
			if a.LastRunAt != nil {
				r.Age = "ran " + FormatAge(*a.LastRunAt, now)
			}
			if a.NextRunAt != nil {
				r.Next = "next " + time.UnixMilli(millis(*a.NextRunAt)).Local().Format("Jan 2, 2006, 3:04 PM")
			}
			d.Routines = append(d.Routines, r)
		}
	}
	return d
}

func (s *ProjectPage) OpenOutput(id, name string) {
	s.OpenOverlay("output", id)
	s.OutputName = name
}

func (s *ProjectPage) sheetView() SheetView {
	req := value(s.Requests["overlay"])
	v := SheetView{Kind: s.Overlay, Title: Basename(s.Target), Problem: req.Problem}
	switch s.Overlay {
	case "settings":
		v.Title = s.Project.Name + " settings"
	case "output":
		v.Title = cmp.Or(s.OutputName, s.Preview.Filename)
	}
	switch {
	case req.Loading:
		v.Message = "Loading…"
	case !req.Loaded:
	case s.Overlay == "settings":
		v.Instructions = cmp.Or(value(s.Settings.Instructions), "None")
		v.Model = "Default"
		if s.Settings.Model != nil {
			v.Model = *s.Settings.Model
		}
		v.Memory = "Off"
		if s.Settings.MemoryEnabled {
			v.Memory = "On"
		}
		v.Repositories = s.Settings.Repositories
		if len(v.Repositories) == 0 {
			v.Repositories = []string{"None"}
		}
	case s.Preview.Kind == "unsupported":
		v.Message = "This file can’t be shown here. Open it in the Claude app."
	case s.Preview.Kind == "text":
		v.Content = s.Preview.Content
		if s.Preview.Truncated {
			v.Message = "The rest of the file isn’t shown."
		}
	}
	return v
}
