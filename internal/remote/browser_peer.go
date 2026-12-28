package remote

import (
	"bytes"
	"context"
	"encoding/json/v2"

	"gcode/internal/browser"
)

var _ browser.Peer = (*Client)(nil)

func (c *Client) ListBrowserTabs(ctx context.Context, sessionID string) ([]browser.Tab, error) {
	data, err := c.BrowserTabs(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	return decodeBrowserTabs(data)
}

func decodeBrowserTabs(data []byte) ([]browser.Tab, error) {
	var tabs []browser.Tab
	if json.Unmarshal(data, &tabs) != nil || tabs == nil {
		return nil, errBrowserResponse
	}
	seen := make(map[string]bool, len(tabs))
	for _, tab := range tabs {
		if !validBrowserTab(tab) || seen[tab.ID] {
			return nil, errBrowserResponse
		}
		seen[tab.ID] = true
	}
	return tabs, nil
}

func validBrowserTab(tab browser.Tab) bool {
	return browserID(tab.ID) && tab.Revision != 0
}

func (c *Client) OpenBrowserTab(ctx context.Context, sessionID, tabID, address string) (browser.Tab, error) {
	return c.writeBrowserTab(ctx, browserRequest{Action: "open", SessionID: sessionID, TabID: tabID, Address: address})
}

func (c *Client) ControlBrowserTab(
	ctx context.Context,
	sessionID, tabID string,
	action browser.Navigation,
) (browser.Tab, error) {
	if !browserNavigation(string(action)) {
		return browser.Tab{}, errBrowserRequest
	}
	return c.writeBrowserTab(ctx, browserRequest{Action: string(action), SessionID: sessionID, TabID: tabID})
}

func (c *Client) SendBrowserInput(ctx context.Context, sessionID, tabID string, in browser.Input) (browser.Tab, error) {
	data, err := encodeBrowserInput(in)
	if err != nil {
		return browser.Tab{}, err
	}
	return c.writeBrowserTab(ctx, browserRequest{Action: "input", SessionID: sessionID, TabID: tabID, Input: data})
}

func encodeBrowserInput(in browser.Input) ([]byte, error) {
	if in.Selector != "" || in.PressEnter {
		return nil, errBrowserRequest
	}
	if len(in.Kind)+len(in.Key)+len(in.Text) > browserRequestLimit {
		return nil, errBrowserRequest
	}
	// The host requires both coordinates even at the viewport origin.
	var x, y *float64
	if in.Kind == "click" || in.Kind == "scroll" {
		x, y = &in.X, &in.Y
	} else if in.X != 0 || in.Y != 0 {
		return nil, errBrowserRequest
	}
	data, err := json.Marshal(struct {
		Revision uint64   `json:"revision"`
		Kind     string   `json:"kind"`
		X        *float64 `json:"x,omitzero"`
		Y        *float64 `json:"y,omitzero"`
		DX       float64  `json:"dx,omitzero"`
		DY       float64  `json:"dy,omitzero"`
		Text     string   `json:"text,omitzero"`
		Key      string   `json:"key,omitzero"`
	}{
		Revision: in.Revision, Kind: in.Kind, X: x, Y: y,
		DX: in.DX, DY: in.DY, Text: in.Text, Key: in.Key,
	})
	if err != nil {
		return nil, errBrowserRequest
	}
	return data, nil
}

func (c *Client) writeBrowserTab(ctx context.Context, a browserRequest) (browser.Tab, error) {
	data, _, err := c.sendBrowser(ctx, a)
	if err != nil {
		return browser.Tab{}, err
	}
	return a.decodeTab(data)
}

func (a browserRequest) decodeTab(data []byte) (browser.Tab, error) {
	if a.Action == string(browser.Close) {
		if !bytes.Equal(bytes.TrimSpace(data), []byte("{}")) {
			return browser.Tab{}, ErrBrowserOutcomeUnknown
		}
		return browser.Tab{}, nil
	}
	var tab browser.Tab
	if json.Unmarshal(data, &tab) != nil || !validBrowserTab(tab) {
		return browser.Tab{}, ErrBrowserOutcomeUnknown
	}
	if a.TabID != "" && tab.ID != a.TabID {
		return browser.Tab{}, ErrBrowserOutcomeUnknown
	}
	return tab, nil
}
