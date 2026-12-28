package workbench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"weak"

	"gcode/internal/contracts"
	"gcode/internal/storage"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var browserEnvironmentColors = [...]string{
	"#3b82f6", "#22a55b", "#f08c2e", "#e5484d",
	"#8e5cd9", "#e2559c", "#14a3a3", "#d6a616",
}

type browserEnvironment struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
}

// BrowserEnvironments is shared by the workbenches on the desktop UI thread.
// Only immutable snapshots and MyGo session handles go to background workers.
type BrowserEnvironments struct {
	path     string
	loadErr  error
	items    ui.Signal[[]browserEnvironment]
	busy     ui.Signal[bool]
	deleting string
	owners   map[weak.Pointer[State]]struct{}
}

// OpenBrowserEnvironments reads desktop-only metadata. An empty path keeps
// the list in memory. The built-in environment is never stored in the list.
func OpenBrowserEnvironments(path string) *BrowserEnvironments {
	e := &BrowserEnvironments{path: path, owners: make(map[weak.Pointer[State]]struct{})}
	if path == "" {
		return e
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return e
	}
	var list []browserEnvironment
	if err == nil {
		err = json.Unmarshal(data, &list)
		if err == nil && list == nil {
			err = errors.New("expected a browser environment list")
		}
	}
	if err == nil {
		seen := make(map[string]bool)
		for i, item := range list {
			if !strings.HasPrefix(item.ID, "env-") || seen[item.ID] || !validEnvironment(item, list[:i]) {
				err = errors.New("invalid browser environment metadata")
				break
			}
			seen[item.ID] = true
		}
	}
	if err != nil {
		e.loadErr = fmt.Errorf("read browser environments: %w", err)
		return e
	}
	e.items.Set(list)
	return e
}

func validEnvironment(item browserEnvironment, list []browserEnvironment) bool {
	name := item.Name
	if name == "" || name != strings.TrimSpace(name) || utf8.RuneCountInString(name) > 40 ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.EqualFold(name, "default") || name == "默认" ||
		!slices.Contains(browserEnvironmentColors[:], item.Color) {
		return false
	}
	return !slices.ContainsFunc(list, func(other browserEnvironment) bool {
		return other.ID != item.ID && strings.EqualFold(name, other.Name)
	})
}

func (e *BrowserEnvironments) nextColor() string {
	for _, color := range browserEnvironmentColors {
		if !slices.ContainsFunc(e.items.Peek(), func(item browserEnvironment) bool { return item.Color == color }) {
			return color
		}
	}
	return browserEnvironmentColors[0]
}

func (e *BrowserEnvironments) index(id string) int {
	return slices.IndexFunc(e.items.Peek(), func(item browserEnvironment) bool { return item.ID == id })
}

func (e *BrowserEnvironments) session(id string) (*mygo.Session, error) {
	if id != "" && (e == nil || e.index(id) < 0 || e.deleting == id) {
		return nil, errors.New("browser environment unavailable")
	}
	// Never clear the application's default WebView store. Each desktop
	// data directory has its own browser partition, including its default.
	var path string
	if e != nil && e.path != "" {
		path = filepath.Clean(e.path)
	}
	return mygo.NewSession("gcode-browser:" + path + ":" + id), nil
}

func (b *browser) personalEnvironment() bool {
	return b != nil && b.file == "" && !b.automated && !b.remote
}

func (s *State) browserEnvironmentStore() *BrowserEnvironments {
	e := s.BrowserEnvironments
	if e != nil {
		e.owners[weak.Make(s)] = struct{}{}
	}
	return e
}

func (s *State) browserSession(b *browser) (*mygo.Session, error) {
	if !b.personalEnvironment() {
		return nil, nil
	}
	return s.browserEnvironmentStore().session(b.environment)
}

func (e *BrowserEnvironments) updateList(before, after browserEnvironment) ([]browserEnvironment, error) {
	if e.loadErr != nil {
		return nil, e.loadErr
	}
	list := slices.Clone(e.items.Peek())
	if before.ID == "" {
		if after.ID != "" || !validEnvironment(after, list) {
			return nil, errors.New("invalid new browser environment")
		}
		after.ID = contracts.NewID("env")
		return append(list, after), nil
	}
	i := e.index(before.ID)
	if i < 0 || list[i] != before {
		return nil, errors.New("browser environment has changed")
	}
	if after == (browserEnvironment{}) {
		return slices.Delete(list, i, i+1), nil
	}
	if before.ID != after.ID || !validEnvironment(after, list) {
		return nil, errors.New("invalid browser environment")
	}
	list[i] = after
	return list, nil
}

func (e *BrowserEnvironments) forEachOwner(fn func(*State)) {
	for ref := range e.owners {
		s := ref.Value()
		if s == nil || s.closed.Load() || s.BrowserEnvironments != e {
			delete(e.owners, ref)
			continue
		}
		fn(s)
	}
}

func (s *State) closeEnvironmentTabs(id string) {
	if id == "" {
		return
	}
	for tabID, b := range s.browsers {
		if !b.personalEnvironment() || b.environment != id {
			continue
		}
		// A deleted environment must not enter the recently closed list.
		// Its confirmation also covers pinned tabs.
		s.releaseBrowser(b)
		if i := s.tabIndex("browser", tabID); i >= 0 {
			s.removeTab(i)
		}
		for key, scope := range s.scopes {
			i := slices.IndexFunc(scope.tabs, func(t surface) bool { return t.kind == "browser" && t.id == tabID })
			if i < 0 {
				continue
			}
			scope.tabs = slices.Delete(scope.tabs, i, i+1)
			if i < scope.active || scope.active == len(scope.tabs) {
				scope.active = max(0, scope.active-1)
			}
			s.scopes[key] = scope
		}
	}
}

type environmentAction uint8

const (
	environmentList environmentAction = iota + 1
	environmentEdit
	environmentDelete
	environmentClear
)

type environmentDialog struct {
	action environmentAction
	item   browserEnvironment
}

func (s *State) applyEnvironment(d environmentDialog, draft browserEnvironment, done func(browserEnvironment, error)) {
	e := s.BrowserEnvironments
	if e == nil || e.busy.Peek() || s.closed.Load() {
		return
	}
	var list []browserEnvironment
	var session *mygo.Session
	var err error
	switch d.action {
	case environmentEdit:
		list, err = e.updateList(d.item, draft)
		if err == nil && d.item.ID == "" {
			draft = list[len(list)-1]
		}
	case environmentDelete, environmentClear:
		if d.action == environmentDelete {
			if d.item.ID == "" {
				return
			}
			list, err = e.updateList(d.item, browserEnvironment{})
		} else if d.item.ID != "" {
			if i := e.index(d.item.ID); i < 0 || e.items.Peek()[i] != d.item {
				err = errors.New("browser environment has changed")
			}
		}
		if err == nil {
			session, err = e.session(d.item.ID)
		}
		if err == nil && (s.win == nil || !mygo.WebViewAvailable()) {
			err = errors.New("WebView unavailable")
		}
	default:
		return
	}
	if err != nil {
		done(draft, err)
		return
	}
	e.busy.Set(true)
	if d.action == environmentDelete {
		e.deleting = d.item.ID
		e.forEachOwner(func(owner *State) { owner.closeEnvironmentTabs(d.item.ID) })
	}
	finish := func(err error) {
		e.deleting = ""
		e.busy.Set(false)
		if err == nil || errors.Is(err, storage.ErrReplacementNotSynced) {
			if d.action == environmentClear {
				e.reloadTabs(d.item.ID)
			} else {
				e.items.Set(list)
			}
		}
		if !s.closed.Load() {
			done(draft, err)
		}
	}
	write := func() error {
		if session != nil {
			if err := session.ClearData(mygo.SiteDataAll); err != nil {
				return fmt.Errorf("clear browser environment: %w", err)
			}
		}
		if d.action != environmentClear && e.path != "" {
			return storage.WriteJSON(e.path, list)
		}
		return nil
	}
	win := s.win
	if win == nil {
		finish(write())
		return
	}
	go func() {
		err := write()
		win.Update(func() { finish(err) })
	}()
}

func (e *BrowserEnvironments) reloadTabs(id string) {
	e.forEachOwner(func(s *State) {
		for _, b := range s.browsers {
			if b.personalEnvironment() && b.environment == id && b.view != nil {
				b.stopAnnotation()
				b.view.Page().Reload()
				b.changed()
			}
		}
	})
}
