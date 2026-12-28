// Package browser defines page operations for the host and its browser backends.
package browser

import (
	"context"
	"errors"
)

var (
	ErrUnavailable         = errors.New("desktop browser unavailable")
	ErrTab                 = errors.New("browser tab is not available in this conversation")
	ErrTakenOver           = errors.New("browser paused for manual control")
	ErrPinned              = errors.New("unpin this browser tab first")
	ErrPageChanged         = errors.New("the page changed, check the new page before acting")
	ErrUnsupported         = errors.New("this browser does not support that operation")
	ErrCapacity            = errors.New("all isolated browsers are in use, wait for a task to finish or close an unused browser")
	ErrChromeAuthorization = errors.New("authorize the current Chrome tab for this conversation in GCode first")
	ErrEngineChanged       = errors.New("browser selection changed, stop and check the current page")
)

// Automated and Grant are host-only. A Chrome grant binds a turn to the
// single page the user shared, even if they connect another one mid-turn.
type Target struct {
	SessionID string
	TabID     string
	Automated bool   `json:"-"`
	Grant     uint64 `json:"-"`
}

type Tab struct {
	Revision     uint64 `json:"revision"`
	ID           string `json:"id"`
	URL          string `json:"url"`
	Title        string `json:"title"`
	Loading      bool   `json:"loading"`
	CanGoBack    bool   `json:"canGoBack"`
	CanGoForward bool   `json:"canGoForward"`
	Active       bool   `json:"active"`
	Automated    bool   `json:"automated"`
	Paused       bool   `json:"paused"`
	Pinned       bool   `json:"pinned"`
	Error        string `json:"error,omitempty"`
}

type Navigation string

const (
	Back     Navigation = "back"
	Forward  Navigation = "forward"
	Reload   Navigation = "reload"
	Stop     Navigation = "stop"
	TakeOver Navigation = "takeover"
	Release  Navigation = "release"
)

// Input coordinates and scroll distances are fractions of the web viewport.
type Input struct {
	Revision   uint64  `json:"revision,omitempty"`
	Kind       string  `json:"kind"`
	Selector   string  `json:"selector,omitempty"`
	Text       string  `json:"text,omitempty"`
	Key        string  `json:"key,omitempty"`
	PressEnter bool    `json:"pressEnter,omitempty"`
	X          float64 `json:"x,omitempty"`
	Y          float64 `json:"y,omitempty"`
	DX         float64 `json:"dx,omitempty"`
	DY         float64 `json:"dy,omitempty"`
}

type InputResult struct {
	Tab      Tab
	Scrolled bool
}

// Page actions do not confer access to other tabs or sessions.
type Page interface {
	Open(ctx context.Context, target Target, address string) (Tab, error)
	Close(ctx context.Context, target Target) error
	Navigate(ctx context.Context, target Target, action Navigation) (Tab, error)
	Input(ctx context.Context, target Target, input Input) (InputResult, error)
	Capture(ctx context.Context, target Target) ([]byte, error)
}

// Controls is the subset available to paired devices on the embedded browser.
type Controls interface {
	Page
	Tabs(ctx context.Context, sessionID string) ([]Tab, error)
	Select(ctx context.Context, target Target) (Tab, error)
}

type Automation interface {
	Page
	Read(ctx context.Context, target Target, dom bool) (string, error)
	Evaluate(ctx context.Context, target Target, code string) (string, error)
	Console(ctx context.Context, target Target) (string, error)
}

type Controller interface {
	Controls
	Automation
}
