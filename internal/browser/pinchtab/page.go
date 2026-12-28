package pinchtab

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"net/url"
	"strings"

	"gcode/internal/browser"
)

type page struct {
	*bridge
	remoteID string
	tab      browser.Tab
	snapshot snapshot
}

type snapshot struct {
	URL             string
	VocabularyToken string
	Nodes           []node
}

type node struct {
	Ref         string `json:"ref"`
	Role        string `json:"role"`
	Name        string `json:"name"`
	Tag         string `json:"tag,omitempty"`
	Label       string `json:"label,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	NodeID      int64  `json:"nodeId"`
	Disabled    bool   `json:"disabled,omitempty"`
	Focused     bool   `json:"focused,omitempty"`
}

func validURL(address string) bool {
	u, err := url.Parse(address)
	return err == nil && u.User == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && !strings.Contains(address, "\\")
}

func (p *page) path(suffix string) string {
	return "/tabs/" + url.PathEscape(p.remoteID) + suffix
}

func (p *page) update(ctx context.Context) error {
	var state struct {
		TabID, URL, Title string
		Load              struct{ ReadyState string }
	}
	if err := p.json(ctx, p.path("/state"), nil, &state); err != nil {
		return err
	}
	if state.TabID != p.remoteID || !validURL(state.URL) {
		return browser.ErrTab
	}
	if p.tab.URL != state.URL {
		p.snapshot = snapshot{}
		p.tab.Revision++
	}
	p.tab.URL, p.tab.Title, p.tab.Loading = state.URL, state.Title, state.Load.ReadyState == "loading"
	return nil
}

func (e *Engine) Open(ctx context.Context, t browser.Target, address string) (browser.Tab, error) {
	if !valid(t) {
		return browser.Tab{}, browser.ErrTab
	}
	if !validURL(address) {
		return browser.Tab{}, errors.New("expected an absolute HTTP(S) URL without credentials")
	}
	var result browser.Tab
	err := e.do(ctx, t, true, func(ctx context.Context, p *page) error {
		var nav struct{ TabID string }
		args := map[string]any{"url": address, "tabId": p.remoteID}
		p.snapshot = snapshot{}
		if err := p.json(ctx, "/navigate", args, &nav); err != nil {
			return err
		}
		if nav.TabID == "" || p.remoteID != "" && nav.TabID != p.remoteID {
			return browser.ErrTab
		}
		p.remoteID = nav.TabID
		if err := p.update(ctx); err != nil {
			return err
		}
		result = p.tab
		return nil
	})
	return result, err
}

func (e *Engine) Navigate(ctx context.Context, t browser.Target, action browser.Navigation) (browser.Tab, error) {
	if !valid(t) {
		return browser.Tab{}, browser.ErrTab
	}
	switch action {
	case browser.Back, browser.Forward, browser.Reload:
	default:
		return browser.Tab{}, browser.ErrUnsupported
	}
	var result browser.Tab
	err := e.do(ctx, t, false, func(ctx context.Context, p *page) error {
		p.snapshot = snapshot{}
		var nav struct{ TabID string }
		if err := p.json(ctx, p.path("/"+string(action)), struct{}{}, &nav); err != nil {
			return err
		}
		if nav.TabID != p.remoteID {
			return browser.ErrTab
		}
		if err := p.update(ctx); err != nil {
			return err
		}
		result = p.tab
		return nil
	})
	return result, err
}

func (p *page) inspect(ctx context.Context) (snapshot, error) {
	var snap snapshot
	err := p.json(ctx, p.path("/snapshot?format=json&filter=interactive"), nil, &snap)
	if err != nil {
		return snapshot{}, err
	}
	if snap.URL != p.tab.URL {
		return snapshot{}, browser.ErrPageChanged
	}
	return snap, nil
}

func (e *Engine) Read(ctx context.Context, t browser.Target, dom bool) (string, error) {
	var result string
	err := e.do(ctx, t, false, func(ctx context.Context, p *page) error {
		if err := p.update(ctx); err != nil {
			return err
		}
		if !dom {
			var text struct{ Text, URL string }
			if err := p.json(ctx, p.path("/text?mode=raw&maxChars=60000"), nil, &text); err != nil {
				return err
			}
			if text.URL != p.tab.URL {
				return browser.ErrPageChanged
			}
			result = text.Text
			return nil
		}
		snap, err := p.inspect(ctx)
		if err != nil {
			return err
		}
		type entry struct {
			Selector    string `json:"selector"`
			Role        string `json:"role"`
			Name        string `json:"name"`
			Placeholder string `json:"placeholder,omitempty"`
			Disabled    bool   `json:"disabled,omitempty"`
		}
		nodes := make([]entry, 0, len(snap.Nodes))
		for _, n := range snap.Nodes {
			nodes = append(nodes, entry{n.Ref, n.Role, n.Name, n.Placeholder, n.Disabled})
		}
		data, err := json.Marshal(nodes)
		if err != nil {
			return err
		}
		result = string(data)
		p.snapshot = snap
		return nil
	})
	return result, err
}

func (p *page) capture(ctx context.Context) ([]byte, error) {
	data, err := p.request(ctx, p.path("/screenshot?format=png&raw=true"), nil, 16<<20)
	if err != nil {
		return nil, err
	}
	_, err = png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	return data, nil
}

func (e *Engine) Capture(ctx context.Context, t browser.Target) ([]byte, error) {
	var data []byte
	err := e.do(ctx, t, false, func(ctx context.Context, p *page) error {
		if err := p.update(ctx); err != nil {
			return err
		}
		var err error
		data, err = p.capture(ctx)
		return err
	})
	return data, err
}
