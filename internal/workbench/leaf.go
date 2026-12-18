package workbench

import "github.com/egoist/mygo/ui"

// A workspace leaf holds its own workbench state (docs/workspace-split.md
// sections 3 and 9): the desktop gives every leaf its own State, so the two
// leaves never share tabs, the active surface or scroll positions. This file is
// that leaf-facing surface of the workbench: saving and reopening the tabs a
// leaf shows, pulling one tab out to another leaf, and naming the conversation
// requests are attributed to without switching the leaf's own surfaces.

// TabRef is one workspace surface by kind and ID: the form a workspace leaf
// saves its tabs in and reopens them from.
type TabRef struct {
	Kind string
	ID   string
}

// Tabs lists the surfaces this workspace holds in tab order and the index of
// the one it shows, which is what a workspace leaf persists.
func (s *State) Tabs() ([]TabRef, int) {
	tabs := make([]TabRef, 0, len(s.tabs))
	for _, tab := range s.tabs {
		tabs = append(tabs, TabRef{Kind: tab.kind, ID: tab.id})
	}
	return tabs, s.active
}

// Reopen restores saved surfaces in tab order. A surface whose backing data is
// gone (a deleted terminal or file, a change that no longer exists) is skipped
// instead of leaving an empty tab behind: the leaf shows what is still there.
// It is the restore and the window-reattach path of a workspace leaf.
func (s *State) Reopen(tabs []TabRef, active int) {
	if s.closed.Load() {
		return
	}
	for _, tab := range tabs {
		switch tab.Kind {
		case "terminal":
			for _, terminal := range s.snapshot.Terminals {
				if terminal.ID == tab.ID {
					s.openTerminal(terminal)
					break
				}
			}
		case "file":
			s.OpenFile(tab.ID)
		case "files":
			s.RefreshFiles()
			s.choose("files", "files", "Files")
		case "changes":
			s.choose("changes", "changes", "Changes")
		case "history":
			s.choose("history", "history", "History")
			s.refreshGitHistory(true)
		case "diff":
			s.OpenChange(tab.ID)
		}
	}
	if len(s.tabs) > 0 && active > 0 && active < len(s.tabs) {
		s.selectTab(active)
	}
}

// DetachTab removes one tab without ending what it shows: a terminal keeps
// running in the host and only its view is detached (section 9). It reports
// whether the tab was there.
func (s *State) DetachTab(kind, id string) bool {
	for i, tab := range s.tabs {
		if tab.kind != kind || tab.id != id {
			continue
		}
		if kind == "terminal" {
			if v := s.terminals[id]; v != nil {
				v.close()
				delete(s.terminals, id)
			}
		}
		if kind == "browser" {
			if b := s.browsers[id]; b != nil {
				b.close()
			}
			delete(s.browsers, id)
		}
		s.removeTab(i)
		return true
	}
	return false
}

// SetConversation names the conversation this workspace attributes its
// requests to (terminal.create, link configuration) without switching its
// surfaces: a workspace leaf owns its surfaces per leaf, while the right-column
// workspace keeps switching both together through SwitchSession.
func (s *State) SetConversation(id string) {
	if s.closed.Load() || s.scopeID == id {
		return
	}
	s.scopeID = id
}

// TabsRevision wakes a reader of the tab list whenever tabs are added, removed
// or reordered, so a leaf header can follow its own workbench's title.
func (s *State) TabsRevision() *ui.Signal[uint64] { return s.tabUpdates() }

// ActiveTabSignal carries the index of the tab the workspace shows.
func (s *State) ActiveTabSignal() *ui.Signal[int] { return s.tabSelection }

// ActiveTitle names the surface the workspace shows, for a leaf header.
func (s *State) ActiveTitle() string {
	if s.active < 0 || s.active >= len(s.tabs) {
		return s.t("Workspace")
	}
	return s.tabTitle(s.tabs[s.active])
}
