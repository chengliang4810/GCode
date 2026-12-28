package workbench

import (
	"encoding/json"
	"errors"
	"log"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"gcode/internal/linktarget"
	"gcode/internal/storage"
)

const (
	browserHistoryLimit    = 300
	browserSuggestionLimit = 8
)

type browserVisit struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	At    int64  `json:"at"`
}

// BrowserHistory is shared by the desktop's workbenches on this machine.
type BrowserHistory struct {
	mu       sync.Mutex
	path     string
	visits   []browserVisit
	writing  chan struct{}
	dirty    bool
	writeErr error
}

// OpenBrowserHistory reads recent pages once. An empty path keeps them in memory.
func OpenBrowserHistory(path string) *BrowserHistory {
	h := &BrowserHistory{path: path}
	if path == "" {
		return h
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return h
	}
	var visits []browserVisit
	if err == nil {
		err = json.Unmarshal(data, &visits)
	}
	if err != nil {
		log.Printf("read browser history: %v", err)
		return h
	}
	seen := make(map[string]bool)
	for _, v := range visits {
		if !seen[v.URL] && historyWebURL(v.URL) {
			seen[v.URL] = true
			h.visits = append(h.visits, v)
			if len(h.visits) == browserHistoryLimit {
				break
			}
		}
	}
	return h
}

func historyWebURL(address string) bool {
	target, err := linktarget.Parse(address)
	return err == nil && target.Kind == linktarget.Web
}

// saveLocked coalesces changes while one atomic replacement is in flight.
func (h *BrowserHistory) saveLocked() {
	if h.path == "" {
		return
	}
	h.dirty = true
	if h.writing != nil {
		return
	}
	h.writing = make(chan struct{})
	go func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		for h.dirty {
			h.dirty = false
			snapshot := slices.Clone(h.visits)
			h.mu.Unlock()
			err := storage.WriteJSON(h.path, snapshot)
			if err != nil {
				log.Printf("save browser history: %v", err)
			}
			h.mu.Lock()
			h.writeErr = err
		}
		close(h.writing)
		h.writing = nil
	}()
}

// Flush waits for pending writes before desktop shutdown.
func (h *BrowserHistory) Flush() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for h.writing != nil {
		done := h.writing
		h.mu.Unlock()
		<-done
		h.mu.Lock()
	}
	return h.writeErr
}

func (h *BrowserHistory) visit(address string) {
	if h == nil || !historyWebURL(address) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	v := browserVisit{URL: address, At: time.Now().UnixMilli()}
	for i, old := range h.visits {
		if old.URL == address {
			v.Title = old.Title
			h.visits = slices.Delete(h.visits, i, i+1)
			break
		}
	}
	h.visits = slices.Insert(h.visits, 0, v)
	if len(h.visits) > browserHistoryLimit {
		h.visits = slices.Delete(h.visits, browserHistoryLimit, len(h.visits))
	}
	h.saveLocked()
}

// A late title event must not recreate a page the user just removed.
func (h *BrowserHistory) title(address, title string) {
	if h == nil || title == "" {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, v := range h.visits {
		if v.URL == address && v.Title != title {
			h.visits[i].Title = title
			h.saveLocked()
			return
		}
	}
}

func (h *BrowserHistory) forget(address string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for i, v := range h.visits {
		if v.URL == address {
			h.visits = slices.Delete(h.visits, i, i+1)
			h.saveLocked()
			return
		}
	}
}

func (h *BrowserHistory) clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.visits = []browserVisit{}
	h.saveLocked()
}

func bareHistoryURL(s string) string {
	s = strings.ToLower(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "https://"), "http://")
	return strings.TrimSuffix(strings.TrimPrefix(s, "www."), "/")
}

// suggestions returns prefix matches before title and substring matches.
// The second result keeps Clear available even when only the current URL exists.
func (h *BrowserHistory) suggestions(query, current string) ([]browserVisit, bool) {
	query = strings.TrimSpace(query)
	recent := query == "" || query == current
	prefix, lower := bareHistoryURL(query), strings.ToLower(query)
	h.mu.Lock()
	defer h.mu.Unlock()
	var first, later []browserVisit
	for _, v := range h.visits {
		if recent {
			if v.URL != current {
				first = append(first, v)
			}
		} else {
			bare := bareHistoryURL(v.URL)
			switch {
			case bare == prefix:
				continue
			case strings.HasPrefix(bare, prefix), strings.HasPrefix(strings.ToLower(v.URL), lower):
				first = append(first, v)
			case len(later) < browserSuggestionLimit && (strings.Contains(bare, prefix) || strings.Contains(strings.ToLower(v.Title), lower)):
				later = append(later, v)
			}
		}
		if len(first) == browserSuggestionLimit {
			break
		}
	}
	return append(first, later[:min(len(later), browserSuggestionLimit-len(first))]...), recent && len(h.visits) > 0
}
