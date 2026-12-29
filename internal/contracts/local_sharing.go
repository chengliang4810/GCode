package contracts

// LocalSharing contains the public settings describing this machine's remote
// access. An empty relay selects direct HTTPS when sharing is enabled.
type LocalSharing struct {
	Enabled       bool   `json:"enabled"`
	Relay         string `json:"relay,omitempty"`
	DirectAddress string `json:"directAddress,omitempty"`
}

type LocalSharingInput struct {
	LocalSharing
	Password      string
	ClearPassword bool
}

type DeviceGrant struct {
	ID, Name           string
	Online, CanControl bool
	Terminal, Screen   bool
}

type LocalSharingService interface {
	SetScreenEnabled(deviceID string, enabled bool) error
	SetTerminalEnabled(deviceID string, enabled bool) error
	RemoveDevice(deviceID string) error
	DeviceGrants() ([]DeviceGrant, error)
	DeviceChanges() <-chan struct{}
	Settings() LocalSharing
	Configure(LocalSharingInput) error
}
