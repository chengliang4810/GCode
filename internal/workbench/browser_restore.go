package workbench

import (
	"encoding/json"
	"errors"
	"log"
	"maps"
	"os"
	"slices"
	"sync"
	"time"

	"gcode/internal/storage"
)

const (
	maxBrowserPins    = 16
	maxClosedBrowsers = 25
)

type browserPage struct {
	ID          string `json:"id"`
	URL         string `json:"url"`
	Title       string `json:"title,omitempty"`
	Environment string `json:"environment,omitempty"`
	Pinned      bool   `json:"pinned,omitempty"`
}

type browserOwner struct {
	Project string `json:"project"`
	Session string `json:"session,omitempty"`
	Pane    string `json:"pane,omitempty"`
}

type browserSession struct {
	browserOwner
	Tabs   []browserPage `json:"tabs"`
	Active string        `json:"active,omitempty"`
}

// BrowserSessions shares immutable tab snapshots across the window's workbenches.
type BrowserSessions struct {
	mu       sync.Mutex
	path     string
	sessions map[browserOwner]browserSession
	timer    *time.Timer
	dirty    bool
	write    sync.Mutex
}

func OpenBrowserSessions(path string) *BrowserSessions {
	store := &BrowserSessions{path: path, sessions: make(map[browserOwner]browserSession)}
	if path == "" {
		return store
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return store
	}
	var records []browserSession
	if err == nil {
		err = json.Unmarshal(data, &records)
	}
	if err != nil {
		log.Printf("read browser tabs: %v", err)
		return store
	}
	for _, rec := range records {
		store.sessions[rec.browserOwner] = rec
	}
	return store
}

func (store *BrowserSessions) scheduleLocked() {
	if store.path == "" {
		return
	}
	store.dirty = true
	if store.timer != nil {
		store.timer.Stop()
	}
	store.timer = time.AfterFunc(300*time.Millisecond, func() {
		if err := store.Flush(); err != nil {
			log.Printf("save browser tabs: %v", err)
		}
	})
}

// Flush drains pending changes before the desktop exits.
func (store *BrowserSessions) Flush() error {
	if store == nil {
		return nil
	}
	store.write.Lock()
	defer store.write.Unlock()
	store.mu.Lock()
	if !store.dirty {
		store.mu.Unlock()
		return nil
	}
	if store.timer != nil {
		store.timer.Stop()
		store.timer = nil
	}
	// The current writer owns this snapshot. Edits made during I/O mark a
	// newer snapshot dirty and must survive a successful write of this one.
	store.dirty = false
	records := slices.Collect(maps.Values(store.sessions))
	store.mu.Unlock()
	if err := storage.WriteJSON(store.path, records); err != nil {
		store.mu.Lock()
		store.dirty = true
		store.mu.Unlock()
		return err
	}
	return nil
}

func (s *State) browserOwner() browserOwner {
	owner := browserOwner{Project: s.ProjectID, Pane: s.Host}
	if s.Host == "" {
		owner.Session = s.scopeID
	}
	return owner
}

func (s *State) savedBrowsers() browserSession {
	store := s.BrowserSessions
	if store == nil {
		return browserSession{}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	return store.sessions[s.browserOwner()]
}

func (s *State) saveBrowserOwner(b *browser) {
	if s.BrowserSessions == nil || !b.personalEnvironment() {
		return
	}
	if s.Host != "" || b.owner == s.scopeID {
		s.saveBrowsers()
		return
	}
	if scope, ok := s.scopes[b.owner]; ok && scope.loadedBrowsers != nil {
		s.saveBrowserTabs(*scope.loadedBrowsers, scope.tabs, scope.active)
	}
}

func (s *State) saveBrowsers() {
	if s.BrowserSessions == nil || s.tabQuiet != 0 {
		return
	}
	if s.loadedBrowsers == nil {
		if !slices.ContainsFunc(s.tabs, func(t surface) bool {
			return t.kind == "browser" && s.canRememberBrowser(s.browsers[t.id])
		}) {
			return
		}
		owner := s.browserOwner()
		s.loadedBrowsers = &owner
	}
	s.saveBrowserTabs(*s.loadedBrowsers, s.tabs, s.active)
}

// The desktop changes ProjectID before SwitchSession. Keep the owner that
// actually loaded each tab list, including for background navigations.
func (s *State) saveBrowserTabs(owner browserOwner, tabs []surface, active int) {
	store := s.BrowserSessions
	if store == nil {
		return
	}
	rec := browserSession{browserOwner: owner}
	for i, t := range tabs {
		if t.kind != "browser" {
			continue
		}
		b := s.browsers[t.id]
		if !s.canRememberBrowser(b) {
			continue
		}
		rec.Tabs = append(rec.Tabs, b.page())
		if i == active {
			rec.Active = t.id
		}
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	old := store.sessions[rec.browserOwner]
	if old.Active == rec.Active && slices.Equal(old.Tabs, rec.Tabs) {
		return
	}
	if len(rec.Tabs) == 0 {
		delete(store.sessions, rec.browserOwner)
	} else {
		store.sessions[rec.browserOwner] = rec
	}
	store.scheduleLocked()
}

func (b *browser) page() browserPage {
	return browserPage{ID: b.data.ID, URL: b.data.URL, Title: b.data.Title, Environment: b.environment, Pinned: b.pinned}
}

func (s *State) canRememberBrowser(b *browser) bool {
	return b.personalEnvironment() && s.restorablePage(b.page())
}

func (s *State) restorablePage(page browserPage) bool {
	return historyWebURL(page.URL) && s.hasBrowserEnvironment(page.Environment)
}

func (s *State) hasBrowserEnvironment(id string) bool {
	e := s.BrowserEnvironments
	return id == "" || e != nil && e.deleting != id && e.index(id) >= 0
}

// RestoreBrowsers seeds the right workspace only once per conversation.
// A leaf instead follows the exact tab IDs and order in its saved layout.
func (s *State) RestoreBrowsers() {
	if s.closed.Load() || s.Host != "" || s.BrowserSessions == nil || s.loadedBrowsers != nil {
		return
	}
	owner := s.browserOwner()
	s.loadedBrowsers = &owner
	rec := s.savedBrowsers()
	if len(rec.Tabs) == 0 {
		return
	}
	for _, tab := range s.tabs {
		if tab.kind == "browser" && s.canRememberBrowser(s.browsers[tab.id]) {
			return
		}
	}
	s.quietTabs(func() {
		var active string
		before := len(s.tabs)
		for _, page := range rec.Tabs {
			if !s.restorablePage(page) || page.Pinned && s.pinCount() >= maxBrowserPins {
				continue
			}
			// A different conversation may already own the old browser-N.
			id := s.openBrowserPage("", page)
			if id != "" && page.ID == rec.Active {
				active = id
			}
		}
		if len(s.tabs) > before {
			if active == "" {
				active = s.tabs[len(s.tabs)-1].id
			}
			s.pinsFirst()
			s.selectTab(s.tabIndex("browser", active))
		}
	})
	s.refreshTabs()
}

func (s *State) openBrowserPage(wanted string, page browserPage) string {
	id := s.openBrowserWithEnvironment(wanted, page.URL, page.Environment)
	if id == "" {
		return ""
	}
	b := s.browsers[id]
	if s.BrowserSessions != nil && s.loadedBrowsers == nil {
		owner := s.browserOwner()
		s.loadedBrowsers = &owner
	}
	b.pinned = page.Pinned
	if page.Title != "" {
		b.data.Title = page.Title
		s.tabs[s.tabIndex("browser", id)].title = page.Title
	}
	return id
}

func (s *State) rememberBrowser(b *browser) {
	if !s.canRememberBrowser(b) {
		return
	}
	if len(s.closedBrowsers) == maxClosedBrowsers {
		s.closedBrowsers = slices.Delete(s.closedBrowsers, 0, 1)
	}
	s.closedBrowsers = append(s.closedBrowsers, b.page())
}

// ReopenClosedBrowser consumes the newest user-closed page in this workspace.
func (s *State) ReopenClosedBrowser() bool {
	for !s.closed.Load() && len(s.closedBrowsers) > 0 {
		i := len(s.closedBrowsers) - 1
		page := s.closedBrowsers[i]
		s.closedBrowsers = slices.Delete(s.closedBrowsers, i, i+1)
		if !s.restorablePage(page) {
			continue
		}
		if s.ActiveKind() == "browser" {
			b := s.browsers[s.tabs[s.active].id]
			if b.personalEnvironment() && !b.pinned && b.data.URL == "" && b.environment == page.Environment && b.address.Peek() == "" {
				b.address.Set(page.URL)
				b.focusAddress = false
				b.data.Title = page.Title
				s.tabs[s.active].title = page.Title
				s.navigateBrowser(b)
				s.refreshTabs()
				return true
			}
		}
		var opened string
		s.quietTabs(func() { opened = s.openBrowserPage("", page) })
		s.refreshTabs()
		return opened != ""
	}
	return false
}

func (s *State) pinnedTab(t surface) bool {
	return t.kind == "browser" && s.browsers[t.id] != nil && s.browsers[t.id].pinned
}

func (s *State) pinCount() int {
	n := 0
	for _, tab := range s.tabs {
		if s.pinnedTab(tab) {
			n++
		}
	}
	return n
}

func (s *State) HasPinnedBrowser() bool { return s.pinCount() != 0 }

// openFromPinned handles an address-bar submission after URL validation.
// Reloading the current URL stays on the pinned tab.
func (s *State) openFromPinned(b *browser, address string) bool {
	if !b.pinned || address == b.data.URL {
		return false
	}
	b.address.Set(b.data.URL)
	b.addressError.Set("")
	s.openBrowserIn(address, b.environment)
	return true
}

func (s *State) pinsFirst() {
	slices.SortStableFunc(s.tabs, func(a, b surface) int {
		left, right := s.pinnedTab(a), s.pinnedTab(b)
		if left == right {
			return 0
		}
		if left {
			return -1
		}
		return 1
	})
}

func (s *State) setBrowserPinned(id string, pinned bool) {
	i, b := s.tabIndex("browser", id), s.browsers[id]
	if s.closed.Load() || i < 0 || b == nil || b.pinned == pinned {
		return
	}
	if pinned && (!s.canRememberBrowser(b) || s.pinCount() >= maxBrowserPins) {
		return
	}
	tab, active := s.tabs[i], s.tabs[s.active]
	s.tabs = slices.Delete(s.tabs, i, i+1)
	b.pinned = pinned
	s.tabs = slices.Insert(s.tabs, s.pinCount(), tab)
	s.active = s.tabIndex(active.kind, active.id)
	s.tabSelection.Set(s.active)
	s.revealTab = true
	s.refreshTabs()
}
