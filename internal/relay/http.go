package relay

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gcode/internal/remote"
)

// Server is the relay's HTTP surface: two authenticated upgrade routes, one
// unauthenticated pairing route and one unauthenticated health probe.
type Server struct {
	devices *remote.Devices
	hostID  string
	hub     *Hub
	pairs   *pairGate
	logger  *log.Logger
}

// Options configures a relay server. Directory is the configuration entry the
// relay reads: host.json names the identity it serves and devices.json holds the
// device table copied from the host (hashes only, never tokens).
type Options struct {
	Directory string
	Devices   *remote.Devices
	HostID    string
	Limits    Limits
	// PairLimits bounds the unauthenticated pairing streams. Zero values take
	// DefaultPairLimits, so a caller cannot open that route without a window.
	PairLimits PairLimits
	Logger     *log.Logger
}

// NewServer opens the device table and resolves the host identity. It never
// creates host.json: a relay that cannot name its host is misconfigured, not
// fresh.
func NewServer(options Options) (*Server, error) {
	devices := options.Devices
	if devices == nil {
		if options.Directory == "" {
			return nil, errors.New("relay needs a configuration directory or an open device table")
		}
		opened, err := remote.OpenDevices(options.Directory)
		if err != nil {
			return nil, err
		}
		devices = opened
	}
	hostID := options.HostID
	if hostID == "" {
		resolved, err := readHostID(options.Directory)
		if err != nil {
			return nil, err
		}
		hostID = resolved
	}
	logger := options.Logger
	if logger == nil {
		logger = log.New(os.Stderr, "gcode-relay: ", log.LstdFlags)
	}
	return &Server{
		devices: devices,
		hostID:  hostID,
		hub:     NewHub(options.Limits),
		pairs:   newPairGate(options.PairLimits),
		logger:  logger,
	}, nil
}

// Hub exposes the routing table for shutdown and diagnostics.
func (s *Server) Hub() *Hub { return s.hub }

// HostID is the identity this relay serves.
func (s *Server) HostID() string { return s.hostID }

// Handler returns the mux the relay process serves.
func (s *Server) Handler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/v1/relay/host", s.handleHost)
	mux.HandleFunc("/v1/relay/client", s.handleClient)
	mux.HandleFunc("/v1/relay/pair", s.handlePair)
	return mux, nil
}

// handleHealth answers an unauthenticated liveness probe. It reads only the
// in-memory routing table: no engine, no disk, no device table lookup.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	stats := s.hub.Stats()
	body := struct {
		Status string `json:"status"`
		Stats
	}{Status: "ok", Stats: stats}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(body)
}

// handleHost upgrades a host connection. Only an admin-scoped device whose
// identity matches the configured host id may register.
func (s *Server) handleHost(w http.ResponseWriter, r *http.Request) {
	device, ok := s.authenticate(w, r, remote.ScopeAdmin)
	if !ok {
		return
	}
	if host := r.URL.Query().Get("host"); host != s.hostID {
		s.logger.Printf("relay refused host registration from %s: host id does not match", r.RemoteAddr)
		writeError(w, http.StatusNotFound, CodeUnknownHost, "this relay does not serve that host id")
		return
	}
	if s.hub.HostCount() >= s.hub.Limits().MaxHosts && !s.hub.HasHost(s.hostID) {
		writeError(w, http.StatusTooManyRequests, CodeTooManyHosts, "the relay already holds its maximum number of hosts")
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		s.logger.Printf("relay host upgrade failed for device %s from %s: %v", device.ID, r.RemoteAddr, err)
		writeError(w, http.StatusBadRequest, CodeUpgradeFailed, "websocket upgrade failed: "+err.Error())
		return
	}
	s.logger.Printf("relay host connected: host=%s device=%s from=%s", s.hostID, device.ID, r.RemoteAddr)
	s.hub.serveHost(conn, s.hostID)
	s.logger.Printf("relay host disconnected: host=%s", s.hostID)
}

// handleClient upgrades a client stream. The host must be online, because a
// registration that can never be served would otherwise look successful until
// the first frame.
func (s *Server) handleClient(w http.ResponseWriter, r *http.Request) {
	device, ok := s.authenticate(w, r, remote.ScopeRead)
	if !ok {
		return
	}
	host := r.URL.Query().Get("host")
	if host != s.hostID {
		writeError(w, http.StatusNotFound, CodeUnknownHost, "this relay does not serve that host id")
		return
	}
	if !s.hub.HasHost(host) {
		writeError(w, http.StatusServiceUnavailable, CodeHostOffline, "the target host is not connected to the relay")
		return
	}
	if s.hub.StreamsFor(host) >= s.hub.Limits().MaxStreamsPerHost {
		writeError(w, http.StatusTooManyRequests, CodeTooManyStreams, "this host already has the maximum number of relay streams")
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		s.logger.Printf("relay client upgrade failed for device %s from %s: %v", device.ID, r.RemoteAddr, err)
		writeError(w, http.StatusBadRequest, CodeUpgradeFailed, "websocket upgrade failed: "+err.Error())
		return
	}
	s.hub.serveClient(conn, host)
}

// authenticate resolves a token against the copied device table first, then
// against the credentials the host announced over its own connection. Wrong,
// unknown and revoked tokens all answer the same 401 so a probe cannot learn
// which device ids exist.
//
// The second table is what lets a device that paired through this relay connect
// immediately: its hash reaches the relay on the host's authenticated
// connection, while the copied devices.json only changes when an operator syncs
// it.
//
// The catch-up window exists because the announcement and the new device's next
// connection travel on different sockets. It is open only shortly after a real
// announcement, so an ordinary unknown token is still refused at once.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request, need remote.Scope) (remote.Device, bool) {
	token := bearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, CodeUnauthorized, "a device token is required")
		return remote.Device{}, false
	}
	if device, err := s.devices.Authorize(token); err == nil {
		return s.scoped(w, device, need)
	}
	hash := remote.TokenHash(token)
	if device, ok := s.hub.paired.lookup(hash); ok {
		return s.scoped(w, device, need)
	}
	if s.hub.paired.warm() {
		deadline := time.Now().Add(pairedCatchUp)
		for time.Now().Before(deadline) {
			time.Sleep(pairedPoll)
			if device, ok := s.hub.paired.lookup(hash); ok {
				return s.scoped(w, device, need)
			}
		}
	}
	writeError(w, http.StatusUnauthorized, CodeUnauthorized, "the device token is unknown or revoked")
	return remote.Device{}, false
}

// scoped answers the scope question for a device that authenticated, from
// whichever table admitted it.
func (s *Server) scoped(w http.ResponseWriter, device remote.Device, need remote.Scope) (remote.Device, bool) {
	if !remote.Allows(device.Scope, need) {
		writeError(w, http.StatusForbidden, CodeScopeDenied, "this device lacks the required scope")
		return remote.Device{}, false
	}
	return device, true
}

// bearerToken extracts a bearer credential. It is a local copy because the host
// package keeps its equivalent unexported and the relay must not fork the
// authentication model, only read the same header.
func bearerToken(r *http.Request) string {
	const prefix = "bearer "
	value := r.Header.Get("Authorization")
	if len(value) <= len(prefix) || !strings.EqualFold(value[:len(prefix)], prefix) {
		return ""
	}
	return strings.TrimSpace(value[len(prefix):])
}

// readHostID reads the identity the host wrote on first start. Missing or
// unreadable means the operator has not staged the host's configuration.
func readHostID(directory string) (string, error) {
	if directory == "" {
		return "", errors.New("relay needs --data-dir pointing at the host's configuration entry")
	}
	data, err := os.ReadFile(filepath.Join(directory, "host.json"))
	if err != nil {
		return "", err
	}
	var identity struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(data, &identity); err != nil {
		return "", err
	}
	if identity.ID == "" {
		return "", errors.New("host.json has no id")
	}
	return identity.ID, nil
}

// apiError is the typed body every refused handshake carries.
type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// writeError answers a refused handshake with a machine-readable code.
func writeError(w http.ResponseWriter, status int, code, message string) {
	var body apiError
	body.Error.Code = code
	body.Error.Message = message
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
