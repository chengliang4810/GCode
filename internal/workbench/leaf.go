package workbench

import (
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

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
// It is the restore and the window-reattach path of a workspace leaf. The
// saved active surface is selected even when it is the first tab, and when it
// was skipped the next opened tab (else the previous) takes its place.
func (s *State) Reopen(tabs []TabRef, active int) {
	if s.closed.Load() {
		return
	}
	s.quietTabs(func() {
		opened := make([]int, len(tabs))
		for i, tab := range tabs {
			s.reopenTab(tab)
			opened[i] = s.tabIndex(tab.Kind, tab.ID)
		}
		if len(s.tabs) == 0 {
			return
		}
		if len(tabs) == 0 {
			s.selectTab(min(max(active, 0), len(s.tabs)-1))
			return
		}
		pick := min(max(active, 0), len(tabs)-1)
		if opened[pick] >= 0 {
			s.selectTab(opened[pick])
			return
		}
		for i := pick; i < len(tabs); i++ {
			if opened[i] >= 0 {
				s.selectTab(opened[i])
				return
			}
		}
		for i := pick - 1; i >= 0; i-- {
			if opened[i] >= 0 {
				s.selectTab(opened[i])
				return
			}
		}
		s.selectTab(min(pick, len(s.tabs)-1))
	})
}

// reopenTab opens one saved surface in this workspace, if its backing data is
// still there.
func (s *State) reopenTab(tab TabRef) {
	switch tab.Kind {
	case "browser":
		if s.Host == "" || s.HoldsTab(tab.Kind, tab.ID) {
			return
		}
		for _, page := range s.savedBrowsers().Tabs {
			if page.ID == tab.ID && s.restorablePage(page) && (!page.Pinned || s.pinCount() < maxBrowserPins) {
				s.openBrowserPage(tab.ID, page)
				return
			}
		}
	case "terminal":
		for _, terminal := range s.snapshot.Terminals {
			if terminal.ID == tab.ID {
				s.openTerminal(terminal)
				break
			}
		}
	case "file":
		s.openFile(tab.ID, nil, true)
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

// reopenableTab reports the kinds Reopen opens from the snapshot alone: a
// surface another workspace can be handed, and a saved layout can restore.
// Reply diffs carry their own diff state, so Reopen skips them; a drag moves
// that state with the tab (TransferTab) instead.
func reopenableTab(kind string) bool {
	switch kind {
	case "terminal", "file", "files", "changes", "history", "diff":
		return true
	}
	return false
}

// OrderTabs puts the tabs named by order first, in that order, and shows the
// one at active among them. A tab the workspace holds that order does not name
// stays after them in its current order; a tab order names that the workspace
// does not hold is skipped. Undo uses it to put the tabs a drag moved out back
// the way the snapshot had them, without reopening what is already open.
func (s *State) OrderTabs(order []TabRef, active int) {
	if s.closed.Load() {
		return
	}
	s.quietTabs(func() {
		tabs := make([]surface, 0, len(s.tabs))
		used := make([]bool, len(s.tabs))
		for _, ref := range order {
			for i, tab := range s.tabs {
				if used[i] || tab.kind != ref.Kind || tab.id != ref.ID {
					continue
				}
				used[i] = true
				tabs = append(tabs, tab)
				break
			}
		}
		for i, tab := range s.tabs {
			if !used[i] {
				tabs = append(tabs, tab)
			}
		}
		s.tabs = tabs
		if len(tabs) == 0 {
			s.active = 0
			return
		}
		selectAt := min(max(active, 0), len(tabs)-1)
		if active >= 0 && active < len(order) {
			for i, tab := range tabs {
				if tab.kind == order[active].Kind && tab.id == order[active].ID {
					selectAt = i
					break
				}
			}
		}
		selected := tabs[selectAt]
		s.pinsFirst()
		s.active = -1
		s.selectTab(s.tabIndex(selected.kind, selected.id))
	})
	s.refreshTabs()
}

// tabIndex reports the position of one surface in the tab list, -1 when the
// workspace does not hold it.
func (s *State) tabIndex(kind, id string) int {
	for i, tab := range s.tabs {
		if tab.kind == kind && tab.id == id {
			return i
		}
	}
	return -1
}

// DetachTab removes one tab without ending what it shows: a terminal keeps
// running in the host and only its view is detached, a browser view closes and
// a file's open document (with its autosave) goes with the tab (section 9). It
// reports whether the tab was there.
func (s *State) DetachTab(kind, id string) bool {
	if s.closed.Load() {
		return false
	}
	for i, tab := range s.tabs {
		if tab.kind != kind || tab.id != id {
			continue
		}
		switch kind {
		case "terminal":
			if v := s.terminals[id]; v != nil {
				v.close()
				delete(s.terminals, id)
			}
		case "browser":
			if b := s.browsers[id]; b != nil {
				if b.pinned {
					return false
				}
				s.releaseBrowser(b)
			}
		case "file":
			if d := s.documents[id]; d != nil && d.modified() {
				return false
			}
			if s.pendingClose.Peek() == id {
				s.pendingClose.Set("")
			}
			if d := s.documents[id]; d != nil {
				if d.autosave != nil {
					d.autosave.Stop()
					d.autosave = nil
				}
				delete(s.documents, id)
			}
		case "diff", "reply-diff":
			delete(s.diffs, id)
		}
		s.removeTab(i)
		return true
	}
	return false
}

// TransferTab moves one tab and what it owns from this workspace to dst, the
// way pulling a surface out into its own leaf does: a file moves with its open
// document, unsaved edits and autosave responsibility, so pulling a tab out
// never drops an edit or leaves two views saving one buffer. A terminal keeps
// running in the host and dst opens its own view of the same terminal, a reply
// diff carries its diff state along, and a browser tab keeps its own browser-N
// ID in dst, so a moved tab and the layout snapshot taken before the move still
// name the same surface (undo restores its order and active selection); a
// destination already previewing the same file hands back that tab's ID. A file
// dst already has open stays where it is rather than overwriting the buffer dst
// holds, and so does a kind no workspace can reopen from the snapshot. The
// destination opens the surface first and the source lets it go only once dst
// actually holds it: a destination that refuses the surface (a terminal another
// workspace or leaf already shows, a browser preview it cannot open) leaves the
// source's tab and view where they are. It reports the tab dst holds and
// whether the transfer took place.
func (s *State) TransferTab(dst *State, kind, id string) (TabRef, bool) {
	if dst == nil || dst == s || s.closed.Load() || dst.closed.Load() {
		return TabRef{}, false
	}
	i := s.tabIndex(kind, id)
	if i < 0 {
		return TabRef{}, false
	}
	tab := s.tabs[i]
	switch kind {
	case "browser":
		b := s.browsers[id]
		if b == nil || b.pinned || b.automated || b.remote || !dst.hasBrowserEnvironment(b.environment) {
			return TabRef{}, false
		}
		// The destination opens the surface first: a preview it cannot open
		// leaves the source's tab and its browser view where they are. The
		// moved tab keeps its ID, so a snapshot taken before the move still
		// finds it in the destination.
		var opened string
		if b.file != "" {
			preview, err := dst.openFilePreview(id, b.file, tab.title)
			if err != nil {
				return TabRef{}, false
			}
			opened = preview
		} else {
			dst.quietTabs(func() { opened = dst.openBrowserPage(id, b.page()) })
			if opened != "" {
				dst.refreshTabs()
			}
		}
		if opened == "" || !dst.HoldsTab(kind, opened) {
			return TabRef{}, false
		}
		if !s.DetachTab(kind, id) {
			return TabRef{}, false
		}
		return TabRef{Kind: kind, ID: opened}, true
	case "file":
		if dst.tabIndex(kind, id) >= 0 || dst.documents[id] != nil {
			// The destination already has its own view of this file: moving the
			// document over it would drop one of the two buffers.
			return TabRef{}, false
		}
		d := s.takeDocument(id)
		if d != nil {
			dst.documents[id] = d
		}
		s.removeTab(i)
		dst.tabs = append(dst.tabs, tab)
		dst.quietTabs(func() { dst.selectTab(len(dst.tabs) - 1) })
		dst.refreshTabs()
		if d != nil {
			dst.scheduleAutosave(id)
		}
		return TabRef{Kind: kind, ID: id}, true
	case "reply-diff":
		d := s.diffs[id]
		if d == nil && dst.diffs[id] == nil {
			return TabRef{}, false
		}
		s.removeTab(i)
		delete(s.diffs, id)
		if at := dst.tabIndex(kind, id); at >= 0 {
			dst.quietTabs(func() { dst.selectTab(at) })
		} else {
			dst.tabs = append(dst.tabs, tab)
			dst.quietTabs(func() { dst.selectTab(len(dst.tabs) - 1) })
		}
		if d != nil && dst.diffs[id] == nil {
			if dst.diffs == nil {
				dst.diffs = map[string]*editor.DiffState{}
			}
			dst.diffs[id] = d
		}
		dst.refreshTabs()
		return TabRef{Kind: kind, ID: id}, true
	}
	if !reopenableTab(kind) || !dst.canReopenTab(kind, id) {
		return TabRef{}, false
	}
	// Open the destination first and detach the source only once dst holds the
	// tab: a destination that refuses the surface (a terminal another workspace
	// or leaf already shows) leaves the source's tab where it is.
	dst.Reopen([]TabRef{{Kind: kind, ID: id}}, 0)
	if !dst.HoldsTab(kind, id) {
		return TabRef{}, false
	}
	if !s.DetachTab(kind, id) {
		return TabRef{}, false
	}
	return TabRef{Kind: kind, ID: id}, true
}

// canReopenTab reports whether Reopen would open one of the surfaces a drag
// hands over through it: the data behind the tab has to still be in this
// workspace's snapshot, or the transfer would drop the tab from both.
func (s *State) canReopenTab(kind, id string) bool {
	switch kind {
	case "terminal":
		for _, terminal := range s.snapshot.Terminals {
			if terminal.ID == id {
				return true
			}
		}
		return false
	case "files", "changes", "history":
		return true
	case "diff":
		change := s.fileChange(id)
		return change != nil && !change.ContentUnavailable
	}
	return false
}

// HoldsTab reports whether this workspace holds one surface tab.
func (s *State) HoldsTab(kind, id string) bool {
	return !s.closed.Load() && s.tabIndex(kind, id) >= 0
}

// ShowsTerminal reports whether this workspace holds a view of the terminal:
// its tab is there and its view (or its pending error) is attached.
func (s *State) ShowsTerminal(id string) bool {
	if s.closed.Load() || id == "" {
		return false
	}
	return s.tabIndex("terminal", id) >= 0
}

// SetConversation names the conversation this workspace attributes its
// requests to (terminal.create, link configuration) without switching its
// surfaces: a workspace leaf owns its surfaces per leaf, while the right-column
// workspace keeps switching both together through SwitchSession.
func (s *State) SetConversation(id string) {
	if s.closed.Load() || s.scopeID == id && s.fileIndexProject == s.ProjectID {
		return
	}
	s.scopeID = id
	s.syncExplorerProject()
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

// ModifiedFiles follows tab order so a close prompt always starts at the same file.
func (s *State) ModifiedFiles() []string {
	var ids []string
	for _, tab := range s.tabs {
		if tab.kind == "file" {
			if d := s.documents[tab.id]; d != nil && d.modified() {
				ids = append(ids, tab.id)
			}
		}
	}
	return ids
}

// ResolveFileClose resumes the enclosing operation only after this file has
// been discarded explicitly or its save has reached the host snapshot.
func (s *State) ResolveFileClose(id string, resume func()) {
	d := s.documents[id]
	if d == nil || d.closeAfterSave {
		return
	}
	d.afterClose = resume
	if s.snapshot.Settings.Files.Autosave && d.conflict == nil && !d.file.ReadOnly && !d.checkingFile {
		d.closeAfterSave = true
		s.save(id)
		return
	}
	s.pendingClose.Set(id)
}

func (s *State) takeDocument(id string) *document {
	d := s.documents[id]
	if d == nil {
		return nil
	}
	if d.autosave != nil {
		d.autosave.Stop()
		d.autosave = nil
	}
	d.reloadOpen.Set(false)
	d.afterClose = nil
	d.closeAfterSave = false
	if s.pendingClose.Peek() == id {
		s.pendingClose.Set("")
	}
	delete(s.documents, id)
	return d
}

// FileDrafts keeps only unsaved editors across a project switch. Browser and
// terminal views still close with their workspace.
type FileDrafts []*document

func (s *State) TakeFileDrafts() FileDrafts {
	var drafts FileDrafts
	for _, id := range s.ModifiedFiles() {
		drafts = append(drafts, s.takeDocument(id))
	}
	return drafts
}

func (s *State) RestoreFileDrafts(drafts FileDrafts) {
	for _, d := range drafts {
		s.documents[d.file.ID] = d
		if !s.HoldsTab("file", d.file.ID) {
			s.tabs = append(s.tabs, surface{"file", d.file.ID, d.file.Name})
		}
	}
	s.Update(s.snapshot)
	s.refreshTabs()
}
