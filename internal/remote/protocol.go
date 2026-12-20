package remote

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

// ProtocolHeader carries the client's protocol version on every protected
// request. The handshake and the pairing exchange are the only two endpoints
// that may omit it: a client that cannot state its version must not act.
const ProtocolHeader = "X-GCode-Protocol"

// maxDevices is the protocol ceiling on paired clients. The seventeenth device
// is refused with 429 and nothing is written, so the device table cannot grow
// into an unbounded fan-out cost (§7.4).
const maxDevices = 16

// ProtocolError is the typed body clients act on. The message is user-facing
// and must stay actionable; it never carries a secret.
type ProtocolError struct {
	Error   string `json:"error"`
	Accept  []int  `json:"accept,omitempty"`
	Got     int    `json:"got,omitempty"`
	Message string `json:"message,omitempty"`
}

// DomainError is the body a state read answers when the domain it names does not
// exist. Accept is a list of names, not versions, which is why it is a separate
// type from ProtocolError: a client must be able to tell "upgrade your app" from
// "you asked for a section this host does not have".
type DomainError struct {
	Error   string   `json:"error"`
	Accept  []string `json:"accept"`
	Message string   `json:"message,omitempty"`
}

const (
	unauthorizedCode     = "unauthorized"
	forbiddenCode        = "forbidden"
	unsupportedCode      = "protocol-unsupported"
	pairingInvalidCode   = "pairing-code-invalid"
	rateLimitCode        = "too-many-requests"
	planChangedCode      = "plan-changed"
	shellOverBudgetCode  = "shell-over-budget"
	directoryBusyCode    = "directory-busy"
	directoryTimeoutCode = "directory-timeout"
)

// Sentinel errors the transport maps to status codes.
var (
	ErrUnauthorized = errors.New(unauthorizedCode)
	ErrProtocol     = errors.New(unsupportedCode)
	ErrScope        = errors.New(forbiddenCode)
	ErrPairingCode  = errors.New(pairingInvalidCode)
	ErrRateLimited  = errors.New(rateLimitCode)
)

// Unauthorized writes the one shape every failed authentication returns: no
// detail, no timing hint, no difference between a wrong token and a revoked one.
func Unauthorized(w http.ResponseWriter) {
	writeProtocolError(w, http.StatusUnauthorized, ProtocolError{Error: unauthorizedCode})
}

// ProtocolMismatch answers a missing or unsupported version. The client must
// show Message and stop; the host has no downgrade path by design.
func ProtocolMismatch(w http.ResponseWriter, got int) {
	writeProtocolError(w, http.StatusUpgradeRequired, ProtocolError{
		Error:   unsupportedCode,
		Accept:  []int{contracts.RemoteProtocolVersion},
		Got:     got,
		Message: "宿主协议与客户端不一致，请更新客户端",
	})
}

// ScopeDenied answers a device that is too weak for the route it called.
func ScopeDenied(w http.ResponseWriter) {
	writeProtocolError(w, http.StatusForbidden, ProtocolError{Error: forbiddenCode})
}

// ParseProtocolHeader reads the client's stated version. A missing header is
// reported as version 0 so callers can tell "absent" from "wrong".
func ParseProtocolHeader(r *http.Request) (version int, present bool) {
	value := strings.TrimSpace(r.Header.Get(ProtocolHeader))
	if value == "" {
		return 0, false
	}
	version = 0
	for _, r := range value {
		if r < '0' || r > '9' {
			return 0, true
		}
		version = version*10 + int(r-'0')
		if version > 1_000_000 {
			return 0, true
		}
	}
	return version, true
}

// routeScopes is the canonical scope of every protected route pattern. The
// registration helpers and the protocol document table both read it; a route
// that is missing here is an internal error, not an implicit allow.
var routeScopes = map[string]hostauth.Scope{
	"POST /v1/worktrees/list":            hostauth.Read,
	"POST /v1/worktrees/create":          hostauth.Control,
	"POST /v1/worktrees/remove":          hostauth.Admin,
	"POST /v1/git/status":                hostauth.Read,
	"POST /v1/git/commit":                hostauth.Control,
	"GET /v1/diagnostics":                hostauth.Admin,
	"GET /v1/sessions/tree":              hostauth.Read,
	"PUT /v1/sessions/tree":              hostauth.Control,
	"POST /v1/sessions/tree/fork":        hostauth.Control,
	"GET /v1/plan":                       hostauth.Read,
	"PUT /v1/plan":                       hostauth.Control,
	"POST /v1/plan/export":               hostauth.Control,
	"PUT /v1/plan-mode":                  hostauth.Control,
	"POST /v1/plan/confirm":              hostauth.Control,
	"GET /v1/handshake":                  hostauth.Pair,
	"POST /v1/pair":                      hostauth.Pair,
	"POST /v1/pair/code":                 hostauth.Admin,
	"GET /v1/devices":                    hostauth.Read,
	"POST /v1/devices/revoke":            hostauth.Admin,
	"GET /v1/health":                     hostauth.Read,
	"GET /v1/instructions":               hostauth.Read,
	"GET /v1/snapshot":                   hostauth.Read,
	"GET /v1/state/{domain}":             hostauth.Read,
	"GET /v1/events":                     hostauth.Read,
	"POST /v1/commands":                  hostauth.Control,
	"POST /v1/directories":               hostauth.Read,
	"POST /v1/directory-locations":       hostauth.Read,
	"POST /v1/directory-create":          hostauth.Control,
	"POST /v1/search":                    hostauth.Read,
	"POST /v1/session-files":             hostauth.Read,
	"POST /v1/session-directory":         hostauth.Read,
	"POST /v1/session-directory/preview": hostauth.Read,
	"POST /v1/project-files":             hostauth.Read,
	"POST /v1/project-files/preview":     hostauth.Read,
	loopbackPreviewRoute:                 hostauth.Read,
	"GET /v1/project-files/download":     hostauth.Read,
	"GET " + projectFileStreamPath:       hostauth.Read,
	"GET " + sessionFileStreamPath:       hostauth.Read,
	"POST /v1/attachments":               hostauth.Control,
	"GET /v1/resources":                  hostauth.Read,
	"GET /v1/terminals/{id}/stream":      hostauth.Control,
	"POST /v1/terminals/{id}/input":      hostauth.Control,
	"POST /v1/provider-key/reveal":       hostauth.Admin,
	"GET /v1/provider-configurations":    hostauth.Read,
	"POST /v1/linked-files/read":         hostauth.Read,
	"GET /v1/model-metadata":             hostauth.Read,
	"POST /v1/provider-logo":             hostauth.Read,
	"GET /v1/application-usage":          hostauth.Read,
	"PUT /v1/instructions":               hostauth.Control,
	"POST /v1/git-history":               hostauth.Read,
}

func writeProtocolError(w http.ResponseWriter, status int, body ProtocolError) {
	writeProtocolErrorBody(w, status, body)
}

// writeProtocolErrorBody writes a protocol-shaped refusal whose body is not
// ProtocolError itself (the state read answers with a domain list). It keeps the
// same content type and no-store rule so caching never hides a refusal.
func writeProtocolErrorBody(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
