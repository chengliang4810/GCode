package browser

import "context"

// Engine is a local choice for one conversation. Only a user-initiated
// invitation can select Chrome. A model cannot supply a backend or a grant.
type Engine string

const (
	Automatic Engine = ""
	Embedded  Engine = "embedded"
	Isolated  Engine = "pinchtab"
	Chrome    Engine = "chrome"
)

// EngineStatus is local UI state. No pairing codes are stored here.
type EngineStatus struct {
	Selected     Engine
	Effective    Engine
	Installed    bool
	NeedsChrome  bool
	Version      string
	CanSelect    bool
	ChromeOrigin string
	Pending      bool
}

// Manager is only implemented by the local desktop host.
type Manager interface {
	BrowserStatus(sessionID string) EngineStatus
	SelectBrowser(sessionID string, engine Engine) error
	InviteChrome(sessionID string) (string, error)
	ExportChromeExtension() (string, error)
	InstallBrowser(context.Context) error
}
