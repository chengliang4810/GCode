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

type LocalSharingService interface {
	Settings() LocalSharing
	Configure(LocalSharingInput) error
}
