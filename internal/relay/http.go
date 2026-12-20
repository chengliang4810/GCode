package relay

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"

	"gcode/internal/hostauth"
)

// Server is the relay's HTTP surface: two authenticated upgrade routes, one
// unauthenticated pairing route and one unauthenticated health probe.
type Server struct {
	registering      chan struct{}
	passwordHash     [sha256.Size]byte
	passwordRequired bool
	hub              *Hub
	pairs            *pairGate
	logger           *log.Logger
}

// Options configures relay admission and resource limits.
type Options struct {
	Password   string
	Limits     Limits
	PairLimits PairLimits
	Logger     *log.Logger
}

func NewServer(options Options) (*Server, error) {
	logger := options.Logger
	if logger == nil {
		logger = log.New(os.Stderr, "gcode-relay: ", log.LstdFlags)
	}
	hub := NewHub(options.Limits)
	return &Server{
		passwordHash:     sha256.Sum256([]byte(options.Password)),
		passwordRequired: options.Password != "",
		hub:              hub,
		pairs:            newPairGate(options.PairLimits),
		logger:           logger,
		registering:      make(chan struct{}, hub.Limits().MaxHosts),
	}, nil
}

func (s *Server) Hub() *Hub { return s.hub }

// Handler returns the mux the relay process serves.
func (s *Server) Handler() (http.Handler, error) {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	mux.HandleFunc("/v1/relay/host", s.requirePassword(s.handleHost))
	mux.HandleFunc("/v1/relay/client", s.requirePassword(s.handleClient))
	mux.HandleFunc("/v1/relay/pair", s.requirePassword(s.handlePair))
	return mux, nil
}

// requirePassword checks admission before looking up a host, starting a pairing
// window, or inspecting a device token.
func (s *Server) requirePassword(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.passwordRequired {
			provided, err := base64.RawStdEncoding.DecodeString(r.Header.Get(passwordHeader))
			hash := sha256.Sum256(provided)
			if err != nil || subtle.ConstantTimeCompare(hash[:], s.passwordHash[:]) != 1 {
				writeError(w, http.StatusUnauthorized, CodeRelayPassword, "the relay requires its configured access password")
				return
			}
		}
		next(w, r)
	}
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

// handleHost upgrades a socket for a bounded identity proof. The hub only
// publishes the host once its proof and initial grants have been validated.
func (s *Server) handleHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.URL.Query().Get("host")
	if !validDigest(hostID) {
		writeError(w, http.StatusBadRequest, CodeUnknownHost, "invalid host identity")
		return
	}
	select {
	case s.registering <- struct{}{}:
	default:
		writeError(w, http.StatusTooManyRequests, CodeTooManyHosts, "too many pending registrations")
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		<-s.registering
		writeError(w, http.StatusBadRequest, CodeUpgradeFailed, "websocket upgrade failed")
		return
	}
	grants, err := verifyHost(conn, hostID)
	<-s.registering
	if err != nil {
		_ = conn.WriteClose(closePolicyViolation, CodeUnauthorized)
		return
	}
	s.hub.serveHost(conn, hostID, grants)
}

func (s *Server) targetHost(w http.ResponseWriter, r *http.Request) *peer {
	id := r.URL.Query().Get("host")
	if !validDigest(id) {
		writeError(w, http.StatusNotFound, CodeUnknownHost, "invalid host identity")
		return nil
	}
	host := s.hub.host(id)
	if host == nil || host.closing.Load() {
		writeError(w, http.StatusServiceUnavailable, CodeHostOffline, "the target host is not connected to the relay")
		return nil
	}
	return host
}

func (s *Server) handleClient(w http.ResponseWriter, r *http.Request) {
	host := s.targetHost(w, r)
	if host == nil {
		return
	}
	token := bearerToken(r)
	if token == "" {
		writeError(w, http.StatusUnauthorized, CodeUnauthorized, "a device token is required")
		return
	}
	hash := hostauth.TokenHash(token)
	if !host.grants.allows(r.Context(), hash) {
		writeError(w, http.StatusUnauthorized, CodeUnauthorized, "the device token is unknown or revoked")
		return
	}
	if s.hub.deviceStreams(host, hash) >= s.hub.Limits().MaxStreamsPerDevice {
		writeError(w, http.StatusTooManyRequests, CodeTooManyStreams, "the device has reached its stream limit")
		return
	}
	conn, err := upgrade(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, CodeUpgradeFailed, "websocket upgrade failed")
		return
	}
	s.hub.serveStream(conn, host, hash, false, "")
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
