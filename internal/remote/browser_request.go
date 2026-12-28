package remote

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"math"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"gcode/internal/browser"
)

const (
	browserPath          = "/v1/browser"
	browserRoute         = "POST " + browserPath
	browserRequestLimit  = 96 << 10
	browserResponseLimit = 4 << 20
)

var errBrowserRequest = errors.New("浏览器请求无效")

type browserRequest struct {
	SessionID string          `json:"sessionId"`
	TabID     string          `json:"tabId,omitempty"`
	Action    string          `json:"action"`
	Previous  string          `json:"previous,omitempty"`
	Address   string          `json:"address,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	Ticket    string          `json:"ticket,omitempty"`
}

func decodeBrowserRequest(body io.Reader) (browserRequest, error) {
	// Preserve the distinction between an omitted previous, null and "".
	var wire struct {
		browserRequest
		Previous json.RawMessage `json:"previous"`
	}
	if err := jsonv2.UnmarshalRead(body, &wire, jsonv2.RejectUnknownMembers(true)); err != nil {
		return browserRequest{}, errBrowserRequest
	}
	a := wire.browserRequest
	if wire.Previous != nil && (a.Action != "frame" || wire.Previous[0] != '"' || jsonv2.Unmarshal(wire.Previous, &a.Previous) != nil) {
		return browserRequest{}, errBrowserRequest
	}
	return a, nil
}

func browserID(id string) bool {
	return id != "" && len(id) <= 256 && utf8.ValidString(id) &&
		strings.IndexFunc(id, unicode.IsSpace) < 0 && strings.IndexFunc(id, unicode.IsControl) < 0
}

func browserAddress(address string) bool {
	if len(address) > 8192 || !utf8.ValidString(address) || strings.Contains(address, "\\") ||
		strings.IndexFunc(address, unicode.IsSpace) >= 0 || strings.IndexFunc(address, unicode.IsControl) >= 0 {
		return false
	}
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n != 0
	}
	return true
}

func browserNavigation(action string) bool {
	switch browser.Navigation(action) {
	case browser.Back, browser.Forward, browser.Reload, browser.Stop, browser.TakeOver, browser.Release, "select", "close":
		return true
	}
	return false
}

func (a browserRequest) writes() bool {
	return a.Action == "open" || a.Action == "input" || browserNavigation(a.Action)
}

func (a browserRequest) validate() (browser.Input, error) {
	var empty browser.Input
	if !browserID(a.SessionID) || a.TabID != "" && !browserID(a.TabID) ||
		a.Action != "input" && a.Input != nil || a.Action != "open" && a.Address != "" ||
		!a.writes() && a.Ticket != "" ||
		a.Previous != "" && (a.Action != "frame" || !validBrowserFrameTag(a.Previous)) {
		return empty, errBrowserRequest
	}
	switch a.Action {
	case "ticket":
		return empty, nil
	case "tabs":
		if a.TabID == "" {
			return empty, nil
		}
	case "open":
		if browserAddress(a.Address) {
			return empty, nil
		}
	default:
		if a.TabID == "" {
			return empty, errBrowserRequest
		}
		if a.Action == "input" {
			return decodeBrowserInput(a.Input)
		}
		if a.Action == "frame" || browserNavigation(a.Action) {
			return empty, nil
		}
	}
	return empty, errBrowserRequest
}

// Keep the agent-only fields out of the wire types, including when empty.
func decodeBrowserInput(data []byte) (browser.Input, error) {
	var in struct {
		Revision uint64   `json:"revision"`
		Kind     string   `json:"kind"`
		X        *float64 `json:"x"`
		Y        *float64 `json:"y"`
		DX       *float64 `json:"dx"`
		DY       *float64 `json:"dy"`
		Text     *string  `json:"text"`
		Key      *string  `json:"key"`
	}
	var out browser.Input
	if len(data) > browserRequestLimit || jsonv2.Unmarshal(data, &in, jsonv2.RejectUnknownMembers(true)) != nil || in.Revision == 0 {
		return out, errBrowserRequest
	}
	out.Revision = in.Revision
	out.Kind = in.Kind
	if in.Kind != "scroll" && (in.DX != nil || in.DY != nil) ||
		in.Kind != "type" && in.Text != nil || in.Kind != "key" && in.Key != nil ||
		in.Kind != "click" && in.Kind != "scroll" && (in.X != nil || in.Y != nil) {
		return out, errBrowserRequest
	}
	switch in.Kind {
	case "click", "scroll":
		if in.X == nil || in.Y == nil || *in.X < 0 || *in.X > 1 || *in.Y < 0 || *in.Y > 1 {
			return out, errBrowserRequest
		}
		out.X, out.Y = *in.X, *in.Y
		if in.Kind == "scroll" {
			if in.DX != nil {
				out.DX = *in.DX
			}
			if in.DY != nil {
				out.DY = *in.DY
			}
			if math.Abs(out.DX) > 100 || math.Abs(out.DY) > 100 || out.DX == 0 && out.DY == 0 {
				return out, errBrowserRequest
			}
		}
	case "type":
		if in.Text == nil || *in.Text == "" || len(*in.Text) > 64<<10 || strings.ContainsRune(*in.Text, 0) {
			return out, errBrowserRequest
		}
		out.Text = *in.Text
	case "key":
		if in.Key == nil {
			return out, errBrowserRequest
		}
		switch *in.Key {
		case "Enter", "Tab", "Backspace", "Delete", "Escape", "ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown",
			"Home", "End", "PageUp", "PageDown", " ", "Space":
			out.Key = *in.Key
		default:
			return out, errBrowserRequest
		}
	default:
		return out, errBrowserRequest
	}
	return out, nil
}
