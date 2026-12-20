package contracts

import (
	"context"

	"gcode/internal/model"
)

type RuntimeInfo struct {
	ConfigDirectory  string `json:"configDirectory"`
	DataDirectory    string `json:"dataDirectory"`
	PendingDirectory string `json:"pendingDirectory,omitempty"`
	StorageError     string `json:"storageError,omitempty"`
	Remote           bool   `json:"remote"`
}

type ProviderConfiguration struct {
	Provider    model.Provider `json:"provider"`
	HasAPIKey   bool           `json:"hasApiKey"`
	ModelChecks []ModelCheck   `json:"modelChecks"`
	ModelFetch  *ModelFetch    `json:"modelFetch,omitempty"`
}

type ProviderInput struct {
	Provider    model.Provider `json:"provider"`
	PreserveKey bool           `json:"preserveKey"`
	// Remote is set at the host boundary, never accepted on the wire.
	Remote bool `json:"-"`
}

// ProviderKeyService reveals a saved credential to one explicit user action.
// Keys must not enter snapshots or broadcast events, and the business host may
// record every reveal: nothing reads this interface implicitly.
type ProviderKeyService interface {
	RevealProviderKey(context.Context, string) (string, error)
}

// ProviderLogoService fetches public website artwork through the business host.
type ProviderLogoService interface {
	FetchProviderLogo(context.Context, string) (string, error)
}

type ModelQuery struct {
	ID      string `json:"id"`
	BaseURL string `json:"baseUrl"`
}

type ModelMetadata struct {
	Found           bool     `json:"found"`
	Provider        string   `json:"provider,omitempty"`
	ContextWindow   int      `json:"contextWindow"`
	MaxOutput       int      `json:"maxOutput"`
	InputTypes      []string `json:"inputTypes"`
	ReasoningLevels []string `json:"reasoningLevels"`
}

// ModelMetadataService looks up metadata in the business host's local catalog.
type ModelMetadataService interface {
	LookupModelMetadata(context.Context, ModelQuery) (ModelMetadata, error)
}

type PairedConnection struct {
	URL  string
	Name string
}

type ConnectionInfo struct {
	Devices   []PairedConnection
	URL       string
	ActiveURL string
	Enabled   bool
	HasToken  bool
	Pending   bool
}
type ConnectionInput struct {
	RelayPassword string
	URL           string
	Token         string
	Enabled       bool
	PreserveToken bool
}
type ConnectionSettingsService interface {
	ConnectionInfo(context.Context) (ConnectionInfo, error)
	ConfigureConnection(context.Context, ConnectionInput) error
}

// DevicePairing exchanges a host pairing code for this client's own device
// credential and stores it with the connection. It is the only path that turns
// a code into a credential, and it keeps the plaintext token on the client.
type DevicePairing interface {
	PairDevice(context.Context, PairDeviceInput) (ConnectionInfo, error)
}

// PairDeviceInput is what a user types into the pairing form: an address, the
// short code the host printed, and a name that identifies this client.
type PairDeviceInput struct {
	RelayPassword string
	Address       string
	PairingCode   string
	DeviceName    string
}
