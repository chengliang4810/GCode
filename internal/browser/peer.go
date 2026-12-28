package browser

import "context"

const (
	Select Navigation = "select"
	Close  Navigation = "close"
)

// Frame contains a JPEG, or just its tag when the viewer already has this image.
type Frame struct {
	Tag  string
	Data []byte
}

// Peer controls the host's shared tabs from a paired desktop.
type Peer interface {
	ListBrowserTabs(ctx context.Context, sessionID string) ([]Tab, error)
	BrowserFrame(ctx context.Context, sessionID, tabID, previous string) (Frame, error)
	OpenBrowserTab(ctx context.Context, sessionID, tabID, address string) (Tab, error)
	// Close returns the zero Tab on success.
	ControlBrowserTab(ctx context.Context, sessionID, tabID string, action Navigation) (Tab, error)
	SendBrowserInput(ctx context.Context, sessionID, tabID string, in Input) (Tab, error)
}
