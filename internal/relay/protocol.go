// Package relay implements the dumb forwarding tier that lets a GCode host
// behind NAT serve clients on the public internet.
//
// The relay owns no sessions, no tasks and no bodies: it authenticates a
// connection against the host's device table, pairs one host connection with up
// to MaxStreamsPerHost client connections, and copies frames in both
// directions. Every frame it forwards carries a fixed 16-byte stream prefix so
// the host can tell clients apart on a single socket; the rest of the payload is
// opaque here and never interpreted.
package relay

// Frame limits. They are the relay's own ceilings, chosen to match the protocol
// budgets so the relay never refuses a frame the host would accept:
//
//   - MaxFrameBytes equals remote's command ceiling (4 MiB). One forwarded
//     message is either a command or an event, so anything larger is a protocol
//     violation rather than a legitimate body.
//   - MaxQueuedFrames and MaxQueuedBytes bound one peer's outbound queue. The
//     byte bound matches the protocol's per-subscriber pending budget (1 MiB),
//     which keeps a slow peer from growing the relay's memory without limit.
//     A peer that overflows is disconnected with 1013 instead of being allowed
//     to stall the other side.
const (
	// MaxFrameBytes caps one forwarded message, stream prefix included.
	MaxFrameBytes = 4 << 20
	// MaxQueuedFrames caps the number of frames waiting for one peer.
	MaxQueuedFrames = 64
	// MaxQueuedBytes caps the bytes waiting for one peer.
	MaxQueuedBytes = 1 << 20
	// MaxStreamsPerHost matches the protocol's maxStreamsPerDevice so a device
	// cannot open more relay streams than the host would accept subscriptions for.
	MaxStreamsPerHost = 4
	// MaxPairStreamsPerHost bounds the unauthenticated pairing streams one host
	// carries at once. A new device needs exactly one exchange, so a second
	// concurrent request is either a duplicate or an attempt to occupy the
	// host; both are refused rather than queued.
	MaxPairStreamsPerHost = 1
	// MaxHosts matches the protocol's paired-device ceiling. A relay serves one
	// host, but the ceiling keeps a misconfigured or hostile client from
	// registering an unbounded number of host identities.
	MaxHosts = 16
	// StreamIDBytes is the fixed stream prefix a forwarded frame carries. 16 hex
	// characters give 64 bits, so a stream id never collides within one process
	// lifetime and never needs negotiation.
	StreamIDBytes = 16
	// ControlFrameBytes caps a JSON control frame between the relay and a peer.
	ControlFrameBytes = 4 << 10
)

// WebSocket close codes. The 4xxx range is application-defined (RFC 6455 §7.4.2)
// and is what the mobile client switches on; the 1xxx codes are the standard
// ones a peer's frame layer can produce.
const (
	closeNormal          = 1000
	closeGoingAway       = 1001
	closeProtocolError   = 1002
	closeUnsupportedData = 1003
	closePolicyViolation = 1008
	closeMessageTooBig   = 1009
	closeInternalError   = 1011
	closeTryAgainLater   = 1013
	// closeReplaced tells a host that a newer host connection took its place.
	closeReplaced = 4409
	// closeHostOffline tells a client that its host went away.
	closeHostOffline = 4503
	// closeStreamUnknown tells a peer that its stream prefix is not registered.
	closeStreamUnknown = 4404
)

// Error codes carried in a JSON error frame and in the handshake body. They are
// stable identifiers: the client prints the message, but switches on the code.
const (
	CodeUnauthorized   = "unauthorized"
	CodeScopeDenied    = "scope-denied"
	CodeUnknownHost    = "unknown-host"
	CodeHostOffline    = "host-offline"
	CodeTooManyStreams = "too-many-streams"
	// CodeTooManyPairs refuses a pairing stream over the per-origin or global
	// window. It is a rate answer, not an authentication answer: the pairing
	// code is still the only authority, and a refused request never reached it.
	CodeTooManyPairs  = "too-many-pairs"
	CodeTooManyHosts   = "too-many-hosts"
	CodeStreamUnknown  = "stream-unknown"
	CodeFrameTooLarge  = "frame-too-large"
	CodeQueueOverflow  = "queue-overflow"
	CodeReplaced       = "replaced"
	CodeUpgradeFailed  = "upgrade-failed"
)

// controlFrame is the only structured message the relay sends. It never carries
// session data; the fields describe the relay's own connections.
//
// Pair marks the one kind of stream that carries no device token: the pairing
// exchange a brand-new device runs before it has a credential. Origin is the
// client address the relay saw on that stream, so the host counts pairing
// attempts per origin instead of counting every phone as the relay itself.
//
// DeviceID, Scope and TokenHash belong to the host-to-relay direction: a host
// announces the device its pairing exchange just admitted, so the relay can let
// the new credential through before its copied device table catches up.
type controlFrame struct {
	Type    string `json:"type"`
	Stream  string `json:"stream,omitempty"`
	Op      string `json:"op,omitempty"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
	Pair    bool   `json:"pair,omitempty"`
	Origin  string `json:"origin,omitempty"`

	DeviceID  string `json:"deviceId,omitempty"`
	Scope     string `json:"scope,omitempty"`
	TokenHash string `json:"tokenHash,omitempty"`
}

const (
	controlHello      = "hello"
	controlStream     = "stream"
	controlError      = "error"
	controlDevice     = "device"
	controlStreamOpen = "open"
	controlStreamShut = "close"
)
