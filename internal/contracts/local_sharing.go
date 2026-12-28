package contracts

// LocalSharing contains the public settings describing this machine's remote
// access. An empty relay selects direct HTTPS when sharing is enabled.
type LocalSharing struct {
	TerminalDevices string `json:"terminalDevices,omitempty"`
	ScreenDevices   string `json:"screenDevices,omitempty"`
	Enabled         bool   `json:"enabled"`
	Relay           string `json:"relay,omitempty"`
	DirectAddress   string `json:"directAddress,omitempty"`
}

type LocalSharingInput struct {
	LocalSharing
	Password      string
	ClearPassword bool
	Revoke        []string
}

type DeviceGrant struct {
	ID, Name                 string
	Terminal, Screen, Remove bool
}

type LocalSharingService interface {
	DeviceGrants() ([]DeviceGrant, error)
	Settings() LocalSharing
	Configure(LocalSharingInput) error
}
