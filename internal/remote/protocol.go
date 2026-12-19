// This file is the single source of truth for the remote protocol vocabulary:
// version, header names, scopes, error bodies and route scopes. Handlers and
// clients read these values instead of repeating literals, and the protocol
// document tables mirror this file (drift is a test failure, not a review note).
package remote

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"gcode/internal/contracts"
)

// ProtocolHeader carries the client's protocol version on every protected
// request. The handshake and the pairing exchange are the only two endpoints
// that may omit it: a client that cannot state its version must not act.
const ProtocolHeader = "X-GCode-Protocol"

// maxDevices is the protocol ceiling on paired clients. The seventeenth device
// is refused with 429 and nothing is written, so the device table cannot grow
// into an unbounded fan-out cost (§7.4).
const maxDevices = 16

// Scope is the authority one paired device was granted. It is ordered: admin
// implies control, control implies read.
type Scope string

const (
	// ScopeRead may read state and subscribe to events.
	ScopeRead Scope = "read"
	// ScopeControl may send input, interrupt, answer questions and run automations.
	ScopeControl Scope = "control"
	// ScopeAdmin may manage devices, pairing, providers and storage.
	ScopeAdmin Scope = "admin"
	// ScopePair is the unauthenticated pairing exchange; it never reaches a
	// device record and only exists while a code is live.
	ScopePair Scope = "pair"
)

// ScopeRank orders scopes so one comparison answers "is this device allowed".
func ScopeRank(scope Scope) int {
	switch scope {
	case ScopeAdmin:
		return 3
	case ScopeControl:
		return 2
	case ScopeRead:
		return 1
	}
	return 0
}

// Allows reports whether a device holding have may perform need.
func Allows(have, need Scope) bool {
	if need == ScopePair {
		return true
	}
	return ScopeRank(have) >= ScopeRank(need)
}

// Keep control devices on an explicit set of workspace actions. New command
// kinds, including new host settings, never inherit control from the HTTP route.
func commandScope(kind string) Scope {
	switch kind {
	case "session.create", "session.update", "session.rename", "session.branch", "session.sidechat",
		"session.delete", "session.archive", "session.pin", "session.acknowledge", "session.storage.retry",
		"session.reorder", "session.project.reorder", "group.create", "group.rename", "group.delete", "group.reorder",
		"message.send", "message.stop", "message.retry", "request.answer", "attachment.release",
		"queue.remove", "queue.steer", "queue.edit", "queue.move", "task.stop",
		"project.create", "project.rename", "project.files.refresh", "project.delete",
		"file.open", "file.save", "file.create", "file.rename", "file.delete",
		"terminal.create", "terminal.input", "terminal.resize", "terminal.clear", "terminal.close",
		"goal.set", "goal.replace", "goal.edit", "goal.pause", "goal.resume", "goal.clear",
		"automation.run",
		"resource.refresh", "resource.fileAgents.list", "resource.skill.preview", "catalog.retry":
		return ScopeControl
	}
	if contracts.IsComposerGitCommand(kind) {
		return ScopeControl
	}
	return ScopeAdmin
}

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

// Sentinel errors the transport maps to status codes.
var (
	ErrUnauthorized = errors.New("unauthorized")
	ErrProtocol     = errors.New("protocol-unsupported")
	ErrScope        = errors.New("forbidden")
	ErrPairingCode  = errors.New("pairing-code-invalid")
	ErrRateLimited  = errors.New("too-many-requests")
)

// Unauthorized writes the one shape every failed authentication returns: no
// detail, no timing hint, no difference between a wrong token and a revoked one.
func Unauthorized(w http.ResponseWriter) {
	writeProtocolError(w, http.StatusUnauthorized, ProtocolError{Error: "unauthorized"})
}

// ProtocolMismatch answers a missing or unsupported version. The client must
// show Message and stop; the host has no downgrade path by design.
func ProtocolMismatch(w http.ResponseWriter, got int) {
	writeProtocolError(w, http.StatusUpgradeRequired, ProtocolError{
		Error:   "protocol-unsupported",
		Accept:  []int{contracts.RemoteProtocolVersion},
		Got:     got,
		Message: "宿主协议与客户端不一致，请更新客户端",
	})
}

// ScopeDenied answers a device that is too weak for the route it called.
func ScopeDenied(w http.ResponseWriter) {
	writeProtocolError(w, http.StatusForbidden, ProtocolError{Error: "forbidden"})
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

// RouteScopes is the canonical scope of every protected route pattern. The
// registration helpers and the protocol document table both read it; a route
// that is missing here is an internal error, not an implicit allow.
var RouteScopes = map[string]Scope{
	"POST /v1/worktrees/list":            ScopeRead,
	"POST /v1/worktrees/create":          ScopeControl,
	"POST /v1/worktrees/remove":          ScopeAdmin,
	"POST /v1/git/status":                ScopeRead,
	"POST /v1/git/commit":                ScopeControl,
	"GET /v1/diagnostics":                ScopeAdmin,
	"GET /v1/sessions/tree":              ScopeRead,
	"PUT /v1/sessions/tree":              ScopeControl,
	"POST /v1/sessions/tree/fork":        ScopeControl,
	"GET /v1/plan":                       ScopeRead,
	"PUT /v1/plan":                       ScopeControl,
	"POST /v1/plan/export":               ScopeControl,
	"PUT /v1/plan-mode":                  ScopeControl,
	"POST /v1/plan/confirm":              ScopeControl,
	"GET /v1/handshake":                  ScopePair,
	"POST /v1/pair":                      ScopePair,
	"POST /v1/pair/code":                 ScopeAdmin,
	"GET /v1/devices":                    ScopeRead,
	"POST /v1/devices/revoke":            ScopeAdmin,
	"GET /v1/health":                     ScopeRead,
	"GET /v1/instructions":               ScopeRead,
	"GET /v1/snapshot":                   ScopeRead,
	"GET /v1/state/{domain}":             ScopeRead,
	"GET /v1/events":                     ScopeRead,
	"POST /v1/commands":                  ScopeControl,
	"POST /v1/directories":               ScopeRead,
	"POST /v1/directory-locations":       ScopeRead,
	"POST /v1/directory-create":          ScopeControl,
	"POST /v1/search":                    ScopeRead,
	"POST /v1/session-files":             ScopeRead,
	"POST /v1/session-directory":         ScopeRead,
	"POST /v1/session-directory/preview": ScopeRead,
	"POST /v1/project-files":             ScopeRead,
	"POST /v1/project-files/preview":     ScopeRead,
	loopbackPreviewRoute:                 ScopeRead,
	"GET /v1/project-files/download":     ScopeRead,
	"GET " + projectFileStreamPath:       ScopeRead,
	"GET " + sessionFileStreamPath:       ScopeRead,
	"POST /v1/attachments":               ScopeControl,
	"GET /v1/resources":                  ScopeRead,
	"GET /v1/terminals/{id}/stream":      ScopeControl,
	"POST /v1/terminals/{id}/input":      ScopeControl,
	"POST /v1/provider-key/reveal":       ScopeAdmin,
	"GET /v1/provider-configurations":    ScopeRead,
	"POST /v1/linked-files/read":         ScopeRead,
	"GET /v1/model-metadata":             ScopeRead,
	"POST /v1/provider-logo":             ScopeRead,
	"GET /v1/application-usage":          ScopeRead,
	"PUT /v1/instructions":               ScopeControl,
	"POST /v1/git-history":               ScopeRead,
}

// ScopeFor returns the canonical scope of a request. Handlers registered outside
// the table get ScopeAdmin so a new route cannot be silently weak.
func ScopeFor(method, pattern string) Scope {
	if scope, ok := RouteScopes[method+" "+pattern]; ok {
		return scope
	}
	return ScopeAdmin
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
