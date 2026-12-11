package desktop

import (
	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

type sidebarState struct {
	projection             sidebarProjectionCache
	revision               *ui.Signal[uint64]
	dialogState            *sidebarDialogs
	mobileOpen             *ui.Signal[bool]
	pairing                *ui.Signal[invitationView]
	pairingVersion         uint64
	selection              int
	selectedSession        string
	initialized            bool
	focusList              bool
	revealID               string
	revealGroup            string
	revealProject          *contracts.ProjectCreate
	renameID, renameTitle  string
	renameRequestID        string
	renameError            string
	focusRename            bool
	deleteID               string
	removeProject          contracts.Project
	renameProjectID        string
	renameProjectName      string
	renameProjectRequestID string
	renameProjectError     string
	renameProjectFocus     bool
	projectsClosed         bool
	conversationsClosed    bool
	limits                 map[string]int
}

type sidebarDialogs struct {
	deleteSession, renameProject, removeProject *ui.Signal[bool]
}

func (s *sidebarState) dialogs() *sidebarDialogs {
	if s.dialogState == nil {
		s.dialogState = &sidebarDialogs{
			deleteSession: ui.NewSignal(false),
			renameProject: ui.NewSignal(false),
			removeProject: ui.NewSignal(false),
		}
	}
	return s.dialogState
}

func (s *sidebarState) updates() *ui.Signal[uint64] {
	if s.revision == nil {
		s.revision = ui.NewSignal(uint64(0))
	}
	return s.revision
}

func (a *App) refreshSidebarRows() {
	if revision := a.sidebarUI.revision; revision != nil {
		revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

// sidebarViewMenu is the single radio choice between sidebar views, matching
// ZCode's project sidebar plus a device view.
func (a *App) sidebarViewMenu(menu *ui.Menu) {
	settings := &a.state.Settings
	for _, option := range []struct{ title, value string }{
		{"By project", "projects"}, {"By group", "grouped"},
		{"Recently updated", "timeline"}, {"By device", "device"},
	} {
		// TODO(mygo 1.0): this handler changes settings.SidebarGrouping, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		menu.Item(a.t(option.title)).Checked(settings.SidebarGrouping == option.value).OnClick(func() {
			settings.SidebarGrouping = option.value
			a.refreshSidebarRows()
			a.saveSettings()
		})
	}
}
