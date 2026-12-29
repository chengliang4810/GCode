// Package remote adapts the Go core at actual device boundaries.
package remote

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

const streamEpochHeader = "X-GCode-Stream-Epoch"

// Server is one listener over the core. There is no shared token: every caller
// states its protocol version and authenticates as a paired device, whose scope
// decides which routes it may call.
type Server struct {
	Core contracts.Service
	// Devices is the host's paired-client table. It is the only source of
	// authority; a request without a live device fails.
	Devices *Devices
	// Meta 是这次监听公开的身份与构建信息；ID 来自配置目录的 host.json。
	Meta   HostMeta
	BootID string
	// Now is the clock the command ledger uses to expire its rows. nil means
	// time.Now; a test injects a controllable clock to exercise the retention
	// window without sleeping.
	Now func() time.Time
	// OnDevicesChanged publishes authorization changes. A new pairing has no revoked ID.
	OnDevicesChanged func(revokedID string)
	// LoopbackPreviewPorts is the host operator's comma-separated allowlist.
	LoopbackPreviewPorts string
	Screen               ScreenService
	BrowserAllowed       func(deviceID string) bool
	Peers                PeerAcceptor
}

func (s Server) Handler() (http.Handler, error) {
	if s.Core == nil {
		return nil, errors.New("remote server requires a core service")
	}
	if s.Devices == nil {
		return nil, errors.New("remote server requires a device table")
	}
	previewAllowlist, err := previewPorts(s.LoopbackPreviewPorts)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/rtc", s.negotiate)
	mux.HandleFunc("POST /v1/screen", s.screenAction)
	mux.HandleFunc(browserRoute, s.browserHandler())
	s.sessionTreeHandlers(mux)
	mux.HandleFunc("GET /v1/diagnostics", s.exportDiagnostics)
	mux.HandleFunc("GET /v1/diagnostics/requests", s.modelRequests)
	mux.HandleFunc(loopbackPreviewRoute, loopbackPreviewHandler(previewAllowlist))
	streamID := rand.Text()
	// All listeners on this host share claims. Live event streams are separate.
	ledger, err := s.Devices.commandLedger(s.Now)
	if err != nil {
		return nil, err
	}
	receipts := newReceiptHub()
	mux.HandleFunc("GET /v1/handshake", s.handshake)
	mux.HandleFunc("GET /v1/health", s.health)
	s.pairingHandlers(mux)
	s.deviceHandlers(mux)
	s.resourceHandlers(mux)
	s.workspaceFileHandlers(mux)
	s.terminalHandlers(mux)
	s.providerKeyHandlers(mux)
	s.providerConfigurationHandlers(mux)
	s.providerLogoHandlers(mux)
	s.modelMetadataHandlers(mux)
	s.applicationUsageHandlers(mux)
	s.instructionHandlers(mux)
	mux.HandleFunc("GET /v1/snapshot", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(streamEpochHeader, streamID)
		shell, valid := shellRequested(r)
		if !valid {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "shell 只接受 1；省略它表示取完整快照",
			})
			return
		}
		sessionIDs, err := sessionScopeFromRequest(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if shell {
			s.shellSnapshot(w, r, sessionIDs)
			return
		}
		snapshot, err := s.Core.Snapshot(r.Context(), sessionIDs...)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		remoteSnapshot(r, &snapshot)
		s.terminalProjection(r, &snapshot)
		s.writeProjection(w, r, snapshot, "", 0)
	})
	mux.HandleFunc("POST /v1/commands", s.commandHandler(ledger, receipts))
	// The per-domain read is the lazy half of the snapshot: a client that only
	// needs one section asks for it here instead of refetching everything.
	s.stateHandlers(mux)
	mux.HandleFunc("POST /v1/directories", directoryHandler(s, "browsing", contracts.ProjectDirectoryService.ListDirectories))
	mux.HandleFunc("POST /v1/directory-locations", directoryHandler(s, "browsing", contracts.ProjectDirectoryService.ListDirectoryLocations))
	mux.HandleFunc("POST /v1/directory-create", directoryHandler(s, "creation", contracts.ProjectDirectoryCreator.CreateDirectory))
	mux.HandleFunc("GET /v1/events", s.eventHandler(streamID, receipts))
	return s.authorize(mux), nil
}

// authorize is the single gate every request passes. Order matters and is part
// of the protocol: state the version, prove you are a device, then hold the
// scope the route needs. A route that is missing from routeScopes is refused
// rather than guessed, and every failure is the same unauthorized body so a
// caller cannot probe for valid tokens, revoked devices or existing routes.
func (s Server) authorize(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set(ProtocolHeader, strconv.Itoa(ProtocolVersion))
		_, pattern := mux.Handler(r)
		need, known := routeScope(r.Method, pattern)
		if !known {
			Unauthorized(w)
			return
		}
		if need == hostauth.Pair {
			// The handshake and the pairing exchange are the two routes a
			// client reaches before it can state a version. They still limit
			// themselves: the handshake answers from memory and the pairing
			// exchange enforces the code rules.
			mux.ServeHTTP(w, r)
			return
		}
		if version := requestProtocol(r); version != ProtocolVersion {
			ProtocolMismatch(w, version)
			return
		}
		device, err := s.Devices.Authorize(bearerToken(r))
		if err != nil {
			Unauthorized(w)
			return
		}
		if !hostauth.Allows(device.Scope, need) {
			ScopeDenied(w)
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestDeviceKey{}, device)))
	})
}

// routeScope resolves the canonical scope of the matched pattern. ServeMux
// returns either a method-qualified pattern or a bare path, so both shapes map
// to the "METHOD /path" keys of routeScopes.
func routeScope(method, pattern string) (hostauth.Scope, bool) {
	if pattern == "" {
		return "", false
	}
	key := pattern
	if !strings.Contains(key, " ") {
		key = method + " " + key
	}
	scope, known := routeScopes[key]
	return scope, known
}

// acceptsGzip reports whether the caller named gzip in Accept-Encoding. Only an
// explicit mention counts: an absent header keeps the uncompressed stream, so a
// client that cannot inflate never receives bytes it has to guess about. A
// quality of zero is a refusal, not a preference.
func acceptsGzip(header string) bool {
	accepted := false
	for _, token := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(token), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality := 1.0
		for _, param := range strings.Split(params, ";") {
			value, found := strings.CutPrefix(strings.TrimSpace(param), "q=")
			if !found {
				continue
			}
			if parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				quality = parsed
			}
		}
		if quality > 0 {
			accepted = true
		}
	}
	return accepted
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if len(header) < len("Bearer ") || !strings.EqualFold(header[:len("Bearer ")], "Bearer ") {
		return ""
	}
	return header[len("Bearer "):]
}

// requestOrigin is the address a pairing attempt is counted against: the origin
// the listener saw, never a client-supplied header.
func requestOrigin(r *http.Request) string {
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// pairingHandlers serves the exchange a device uses to become a client, plus
// the code an admin device hands to the next one.
func (s Server) pairingHandlers(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/pair", func(w http.ResponseWriter, r *http.Request) {
		// A browser page can reach this endpoint without reading credentials;
		// a native client never sends Origin. The content type check is the
		// second half of the same defence (§7.2).
		if r.Header.Get("Origin") != "" {
			writeProtocolError(w, http.StatusForbidden, ProtocolError{
				Error:   "pairing-origin",
				Message: "配对请求不得来自浏览器页面，请在客户端内完成配对",
			})
			return
		}
		if media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || media != "application/json" {
			writeProtocolError(w, http.StatusUnsupportedMediaType, ProtocolError{
				Error:   "pairing-content-type",
				Message: "配对请求必须使用 application/json",
			})
			return
		}
		var request pairingRequest
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		if err := decoder.Decode(&request); err != nil {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "配对请求无法解析",
			})
			return
		}
		device, token, err := s.Devices.pairFrom(requestOrigin(r), request.Code, request.DeviceName)
		if err != nil {
			writePairingFailure(w, err)
			return
		}
		// Publish credentials before the client opens its first authenticated relay stream.
		if s.OnDevicesChanged != nil {
			s.OnDevicesChanged("")
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, Pairing{Device: device, Token: token, HostID: s.Meta.ID, HostName: s.Meta.Name})
	})
	mux.HandleFunc("POST /v1/pair/code", func(w http.ResponseWriter, r *http.Request) {
		code, expires, err := s.Devices.issueForAdmin(requestDevice(r).ID)
		if errors.Is(err, ErrUnauthorized) {
			Unauthorized(w)
			return
		}
		if err != nil {
			writeProtocolError(w, http.StatusInternalServerError, ProtocolError{
				Error:   "pairing-code-unavailable",
				Message: "宿主无法生成配对码",
			})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, struct {
			Code      string    `json:"code"`
			ExpiresAt time.Time `json:"expiresAt"`
		}{code, expires.UTC()})
	})
}

// deviceHandlers lists paired clients and revokes one. Revocation is read from
// the in-memory table on every request, so the next call from that device fails
// without restarting the host.
func (s Server) deviceHandlers(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/devices", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, struct {
			Devices []Device `json:"devices"`
		}{s.Devices.List()})
	})
	mux.HandleFunc("POST /v1/devices/revoke", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			ID string `json:"id"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
		if err := decoder.Decode(&request); err != nil || strings.TrimSpace(request.ID) == "" {
			writeProtocolError(w, http.StatusBadRequest, ProtocolError{
				Error:   "invalid-request",
				Message: "撤销请求需要一个设备 ID",
			})
			return
		}
		err := s.RevokeDevice(request.ID)
		if err != nil {
			failure := ProtocolError{Error: "unknown-device", Message: "设备不存在或已被撤销"}
			if !errors.Is(err, ErrDeviceNotFound) {
				failure = ProtocolError{Error: "device-revoke-failed", Message: "设备已在本进程内失效，但写入设备表失败"}
			}
			writeProtocolError(w, http.StatusNotFound, failure)
			return
		}
		writeJSON(w, struct {
			OK bool `json:"ok"`
		}{true})
	})
}

// RevokeDevice also publishes the reduced relay grants when a failed disk
// write has already invalidated a device in memory.
func (s Server) RevokeDevice(id string) error {
	err := s.Devices.Revoke(id)
	if errors.Is(err, ErrDeviceNotFound) {
		return err
	}
	if s.OnDevicesChanged != nil {
		s.OnDevicesChanged(id)
	}
	return err
}

// writePairingFailure maps the pairing rules to their status codes. No branch
// echoes the submitted code, and the caller cannot tell a wrong code from an
// expired one beyond the shared "invalid or expired" text.
func writePairingFailure(w http.ResponseWriter, err error) {
	var limited *pairingLimitError
	switch {
	case errors.Is(err, errPairingRequest):
		writeProtocolError(w, http.StatusBadRequest, ProtocolError{
			Error:   "invalid-request",
			Message: "配对请求需要配对码与设备名称",
		})
	case errors.Is(err, ErrPairingCode):
		writeProtocolError(w, http.StatusUnauthorized, ProtocolError{
			Error:   pairingInvalidCode,
			Message: "配对码无效或已过期，请在宿主上重新生成",
		})
	case errors.As(err, &limited):
		// A time-based refusal tells the client when to retry; a permanent one
		// (the device ceiling) must not invent a wait.
		if limited.retryAfter > 0 {
			seconds := int(limited.retryAfter.Seconds() + 0.999)
			w.Header().Set("Retry-After", strconv.Itoa(max(seconds, 1)))
		}
		writeProtocolError(w, http.StatusTooManyRequests, ProtocolError{
			Error:   rateLimitCode,
			Message: "配对尝试过多，请稍后再试",
		})
	default:
		writeProtocolError(w, http.StatusInternalServerError, ProtocolError{
			Error:   "pairing-unavailable",
			Message: "宿主无法完成配对",
		})
	}
}

func sessionScopeFromRequest(r *http.Request) ([]string, error) {
	values, present := r.URL.Query()["sessionId"]
	if !present {
		return nil, nil
	}
	if len(values) > maxSessionScopeIDs {
		return nil, fmt.Errorf("session scope contains too many IDs (maximum %d)", maxSessionScopeIDs)
	}
	for _, id := range values {
		if id == "" {
			return nil, errors.New("session scope contains an empty ID")
		}
	}
	return values, nil
}

func remoteSnapshot(r *http.Request, snapshot *contracts.Snapshot) {
	projectBrowserPreviews(snapshot)
	if !hostauth.Allows(requestDevice(r).Scope, hostauth.Admin) {
		snapshot.Memory = contracts.MemoryState{Restricted: true}
	}
	if snapshot.Runtime != nil {
		info := *snapshot.Runtime
		info.Remote = true
		snapshot.Runtime = &info
	}
}
func directoryHandler[Service, Request, Result any](s Server, operation string, handle func(Service, context.Context, Request) (Result, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		service, ok := any(s.Core).(Service)
		if !ok {
			http.Error(w, "directory "+operation+" unavailable", http.StatusNotImplemented)
			return
		}
		var request Request
		if !decodeWorkspaceRequest(w, r, &request) {
			http.Error(w, "invalid directory request", http.StatusBadRequest)
			return
		}
		result, err := handle(service, r.Context(), request)
		if err != nil {
			writeDirectoryError(w, err)
			return
		}
		writeJSON(w, result)
	}
}

func decodeWorkspaceRequest(w http.ResponseWriter, r *http.Request, request any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	return decoder.Decode(request) == nil && decoder.Decode(new(any)) == io.EOF
}

type requestDeviceKey struct{}

func requestDevice(r *http.Request) Device {
	device, _ := r.Context().Value(requestDeviceKey{}).(Device)
	return device
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// writeJSONStatus is writeJSON for an answer whose status code is part of the
// meaning (202 accepted, 200 replayed, 4xx refused).
func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
