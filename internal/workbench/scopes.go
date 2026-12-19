package workbench

import (
	"gcode/internal/contracts"
	"slices"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
)

type workspaceScope struct {
	tabs                      []surface
	recentFiles               []string
	search                    fileSearchState
	active                    int
	tabScroll                 *ui.ScrollState
	documents                 map[string]*document
	diffs                     map[string]*editor.DiffState
	folders                   *ui.Set[string]
	fileSearch, historySearch string
	pendingTerminal           bool
}

// SwitchSession keeps tabs, editor buffers/selections, tree state and scroll
// positions owned by their conversation. It never executes backend commands.
func (s *State) SwitchSession(id string) {
	if s.closed.Load() || s.scopeID == id {
		return
	}
	if s.gitHistory.cancel != nil {
		s.gitHistory.cancel()
	}
	s.gitHistory = gitHistoryState{generation: s.gitHistory.generation + 1}
	s.HideBrowserControls()
	s.cancelLink()
	s.pendingFile, s.pendingNavigation = "", nil
	s.cancelFileSearch()
	for _, command := range s.currentAutosaves() {
		s.command(command)
	}
	for _, document := range s.documents {
		document.reloadOpen.Set(false)
		if document.autosave != nil {
			document.autosave.Stop()
			document.autosave = nil
		}
	}
	s.scopes[s.scopeID] = s.scopeSnapshot()
	s.installScope(id, s.scopes[id])
	s.pendingClose.Set("")
	s.Error = ""
	s.fileActionOpen.Set(false)
	s.fileActionPending.Set(nil)
	s.commitID.Set("")
	s.historyChanged()
	s.imageOpen.Set(false)
	for i, tab := range s.tabs {
		if browser := s.browsers[tab.id]; tab.kind == "browser" && browser != nil {
			s.tabs[i].title = browser.data.Title
		}
	}
	s.Update(s.snapshot)
	if len(s.tabs) > 0 {
		s.quietTabs(func() { s.selectTab(min(s.active, len(s.tabs)-1)) })
	}
	s.refreshTabs()
}

// scopeSnapshot is the conversation scope the workspace shows right now, in
// the form SwitchSession keeps it while another conversation is on screen: its
// tabs, open documents, diffs and view state.
func (s *State) scopeSnapshot() workspaceScope {
	return workspaceScope{
		tabs: slices.Clone(s.tabs), active: s.active, tabScroll: s.tabScroll,
		recentFiles: slices.Clone(s.recentFiles),
		search:      s.search,
		documents:   s.documents, diffs: s.diffs, folders: s.folders,
		fileSearch: s.fileSearch, historySearch: s.historySearch.Peek(),
		pendingTerminal: s.pendingTerminal,
	}
}

// installScope makes the conversation scope named id the one the workspace
// shows: its tabs, active tab, documents and view state. The effects a real
// switch performs (flushing autosaves, stopping timers, rebuilding views) stay
// with SwitchSession, so undo can put a conversation's scope back without
// touching the rest of the window.
func (s *State) installScope(id string, next workspaceScope) {
	s.scopeID = id
	s.tabs, s.active, s.tabScroll = slices.Clone(next.tabs), next.active, next.tabScroll
	if s.tabScroll == nil {
		s.tabScroll = ui.NewScrollState()
	}
	s.tabSelection.Set(s.active)
	s.recentFiles = slices.Clone(next.recentFiles)
	s.search = next.search
	s.documents, s.diffs, s.folders = next.documents, next.diffs, next.folders
	if s.documents == nil {
		s.documents = map[string]*document{}
	}
	if s.diffs == nil {
		s.diffs = map[string]*editor.DiffState{}
	}
	if s.folders == nil {
		s.folders = ui.NewSet[string]()
	}
	s.fileSearch = next.fileSearch
	s.historySearch.Set(next.historySearch)
	s.pendingTerminal = next.pendingTerminal
}

// WithScope runs fn with the conversation scope id in place of the one the
// workspace shows, then puts the shown scope back exactly as it was. Undo
// returns a tab dragged out of the right workspace to the conversation that had
// it even after the window moved to another conversation: fn works on that
// scope's tabs and documents without the autosave flush, stopped timers and
// view rebuild a real SwitchSession performs.
func (s *State) WithScope(id string, fn func()) {
	if s.closed.Load() || id == s.scopeID {
		fn()
		return
	}
	shown := s.scopeID
	current := s.scopeSnapshot()
	s.installScope(id, s.scopes[id])
	defer func() {
		s.scopes[id] = s.scopeSnapshot()
		s.installScope(shown, current)
		s.refreshTabs()
	}()
	fn()
}

// ScopeTabs lists the surfaces one conversation scope holds and the index of
// the one it shows: the scope the workspace shows now, or one it left behind.
func (s *State) ScopeTabs(scopeID string) ([]TabRef, int) {
	if scopeID == s.scopeID {
		return s.Tabs()
	}
	scope, ok := s.scopes[scopeID]
	if !ok {
		return nil, 0
	}
	tabs := make([]TabRef, 0, len(scope.tabs))
	for _, tab := range scope.tabs {
		tabs = append(tabs, TabRef{Kind: tab.kind, ID: tab.id})
	}
	return tabs, scope.active
}

func (s *State) currentAutosaves() []contracts.ChangeFile {
	if !s.snapshot.Settings.Files.Autosave {
		return nil
	}
	return documentAutosaves(s.documents)
}

// FlushAutosaves hands the host the edits whose autosave timer has not fired
// yet, the way switching conversation does before a scope leaves the screen:
// every conversation scope the state holds, not only the one it shows. A leaf
// state calls it before it closes, so a project switch or a closed leaf never
// drops an edit that reached neither a save nor its timer: closing the state
// only stops the timers (docs/workspace-split.md section 9).
func (s *State) FlushAutosaves() {
	if s.closed.Load() {
		return
	}
	for _, command := range s.allAutosaves() {
		s.command(command)
	}
}

// allAutosaves is every edit the state holds whose autosave timer has not fired
// yet: the shown conversation scope and every scope it left behind, one save
// per file.
func (s *State) allAutosaves() []contracts.ChangeFile {
	commands := s.currentAutosaves()
	if !s.snapshot.Settings.Files.Autosave {
		return commands
	}
	seen := make(map[string]bool, len(commands))
	for _, command := range commands {
		seen[command.ID] = true
	}
	ids := make([]string, 0, len(s.scopes))
	for id := range s.scopes {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, command := range documentAutosaves(s.scopes[id].documents) {
			if !seen[command.ID] {
				commands = append(commands, command)
				seen[command.ID] = true
			}
		}
	}
	return commands
}

func documentAutosaves(documents map[string]*document) []contracts.ChangeFile {
	var commands []contracts.ChangeFile
	for id, d := range documents {
		if d.editor != nil && d.editor.Buffer != nil && d.editor.Buffer.Modified() && !d.file.ReadOnly && d.conflict == nil {
			commands = append(commands, contracts.ChangeFile{Action: contracts.FileSave, ID: id, Text: d.editor.Buffer.String(), Version: d.file.Version})
		}
	}
	slices.SortFunc(commands, func(a, b contracts.ChangeFile) int {
		if a.ID < b.ID {
			return -1
		}
		if a.ID > b.ID {
			return 1
		}
		return 0
	})
	return commands
}

// PendingAutosaves freezes only enabled, writable, conflict-free edits for the
// shutdown worker, before the normal UI task queue is canceled.
func (s *State) PendingAutosaves() []contracts.ChangeFile {
	return s.allAutosaves()
}

// PruneSessions releases deleted conversations' clean buffers. Unsaved edits
// remain owned by their scope; deleting a conversation must not discard them.
func (s *State) PruneSessions(exists map[string]bool) {
	for id, scope := range s.scopes {
		if exists[id] || id == s.scopeID {
			continue
		}
		dirty := false
		for key, d := range scope.documents {
			if d.editor != nil && d.editor.Buffer != nil && d.editor.Buffer.Modified() {
				dirty = true
				continue
			}
			if d.autosave != nil {
				d.autosave.Stop()
			}
			delete(scope.documents, key)
		}
		for _, tab := range scope.tabs {
			if tab.kind == "browser" {
				if b := s.browsers[tab.id]; b != nil {
					b.close()
					delete(s.browsers, tab.id)
				}
			}
			if tab.kind == "terminal" {
				if terminal := s.terminals[tab.id]; terminal != nil {
					terminal.close()
					delete(s.terminals, tab.id)
				}
			}
		}
		if !dirty {
			delete(s.scopes, id)
			continue
		}
		scope.diffs, scope.folders = nil, nil
		scope.tabs = slices.DeleteFunc(scope.tabs, func(tab surface) bool { return tab.kind != "file" || scope.documents[tab.id] == nil })
		s.scopes[id] = scope
	}
}
