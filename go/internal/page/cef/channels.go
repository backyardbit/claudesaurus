package cef

// The IPC channels the page uses (src/shared/protocol.ts, pr.ts, projects.ts).
const (
	UIChannel            = "claudesaurus:ui"
	MainChannel          = "claudesaurus:main"
	PRChannel            = "claudesaurus:pr"
	ProjectsChannel      = "claudesaurus:projects"
	ProjectsEventChannel = "claudesaurus:projects:event"
	ProjectsFocusChannel = "claudesaurus:projects:focus"
)
