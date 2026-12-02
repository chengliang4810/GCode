package remote

import (
	"encoding/json"
	"net/http"
	"runtime/debug"
	"time"

	"gcode/internal/contracts"
)

// HandshakeBudget is the body ceiling the protocol document gives the
// unauthenticated handshake. It doubles as the container liveness probe, so it
// must stay small enough to answer while the host is busy.
const HandshakeBudget = 512

// HostMeta is the fixed identity a running server publishes in its handshake.
// It never contains credentials or session content.
type HostMeta struct {
	ID        string
	Name      string
	Version   string
	Commit    string
	StartedAt time.Time
	TLS       bool
}

// MetaFromBuildInfo fills version and commit from the binary's own build
// metadata. A `go run` development build has no VCS stamp, so both stay empty
// instead of inventing a version.
func MetaFromBuildInfo() (version, commit string) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", ""
	}
	version = info.Main.Version
	if version == "(devel)" {
		version = ""
	}
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" {
			commit = setting.Value
		}
	}
	if len(commit) > 12 {
		commit = commit[:12]
	}
	return version, commit
}

type handshakeProtocol struct {
	Current int `json:"current"`
	Min     int `json:"min"`
}

type handshakeApp struct {
	Version string `json:"version,omitempty"`
	Commit  string `json:"commit,omitempty"`
}

type handshakePairing struct {
	Available bool `json:"available"`
	Required  bool `json:"required"`
}

type handshakeTLS struct {
	Enabled bool `json:"enabled"`
}

type handshakeLimits struct {
	ScopeSessions int `json:"scopeSessions"`
	CommandBytes  int `json:"commandBytes"`
}

type handshakeBody struct {
	HostID   string            `json:"hostId"`
	HostName string            `json:"hostName,omitempty"`
	Protocol handshakeProtocol `json:"protocol"`
	App      handshakeApp      `json:"app"`
	Pairing  handshakePairing  `json:"pairing"`
	TLS      handshakeTLS      `json:"tls"`
	Limits   handshakeLimits   `json:"limits"`
}

// handshake answers the unauthenticated probe. It reads only startup facts: no
// engine call, no disk read, so a saturated host still answers it.
func (s Server) handshake(w http.ResponseWriter, _ *http.Request) {
	body := handshakeBody{
		HostID:   s.Meta.ID,
		HostName: s.Meta.Name,
		// RM4 已把协议翻牌到 2：握手是客户端唯一能问"这台宿主说哪一版"的地方，
		// 客户端按它决定能否连接，不静默降级（协议 §10.1）。
		Protocol: handshakeProtocol{Current: contracts.RemoteProtocolVersion, Min: contracts.RemoteProtocolVersion},
		App:      handshakeApp{Version: s.Meta.Version, Commit: s.Meta.Commit},
		Pairing:  handshakePairing{Available: true, Required: true},
		TLS:      handshakeTLS{Enabled: s.Meta.TLS},
		Limits:   handshakeLimits{ScopeSessions: maxSessionScopeIDs, CommandBytes: int(maxCommandBytes)},
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		http.Error(w, "handshake failed", http.StatusInternalServerError)
		return
	}
	if len(encoded) > HandshakeBudget {
		http.Error(w, "handshake exceeds its budget", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(encoded)
}

type healthBody struct {
	OK        bool   `json:"ok"`
	HostID    string `json:"hostId"`
	BootID    string `json:"bootId"`
	Revision  uint64 `json:"rev"`
	Sequence  uint64 `json:"seq"`
	StartedAt string `json:"startedAt"`
	Uptime    int64  `json:"uptimeSeconds"`
}

// health proves the host can serve: it reads the engine's own counters and the
// boot identity. A failure here is a real outage, unlike a failed handshake.
func (s Server) health(w http.ResponseWriter, r *http.Request) {
	status := contracts.HostStatus{}
	if service, ok := s.Core.(contracts.HostStatusService); ok {
		var err error
		status, err = service.HostStatus(r.Context())
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error": err.Error()})
			return
		}
	}
	writeJSON(w, healthBody{
		OK:        true,
		HostID:    s.Meta.ID,
		BootID:    s.BootID,
		Revision:  status.Revision,
		Sequence:  status.Sequence,
		StartedAt: s.Meta.StartedAt.UTC().Format(time.RFC3339),
		Uptime:    int64(time.Since(s.Meta.StartedAt).Seconds()),
	})
}
