package remote

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/storage"
)

type authzHost struct {
	core    *gcodehost.Host
	handler http.Handler
	devices *Devices
	tokens  map[hostauth.Scope]string
}

func openTestHost(t *testing.T) *gcodehost.Host {
	t.Helper()
	core, _ := openStoredHost(t, t.TempDir())
	return core
}

func openStoredHost(t testing.TB, home string) (*gcodehost.Host, *storage.Store) {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: home})
	if err != nil {
		t.Fatal(err)
	}
	core, err := gcodehost.Open(gcodehost.Options{Storage: store})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := core.Close(); err != nil {
			t.Error(err)
		}
	})
	return core, store
}

func openTestClient(t *testing.T, core contracts.Service) *Client {
	t.Helper()
	devices, token := testPairedDevices(t, hostauth.Admin)
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	client, err := NewClient(server.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func newAuthzHost(t *testing.T) *authzHost {
	t.Helper()
	return serveTestHost(t, openTestHost(t))
}

func serveTestHost(t *testing.T, core *gcodehost.Host) *authzHost {
	t.Helper()
	devices := testDevices(t)
	host := &authzHost{core: core, devices: devices, tokens: map[hostauth.Scope]string{}}
	// The admin device comes first: only the bootstrap path grants admin, and
	// it is available while the table is still empty.
	for _, scope := range []hostauth.Scope{hostauth.Admin, hostauth.Read, hostauth.Control} {
		host.tokens[scope] = testDeviceToken(t, devices, scope)
	}
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host.handler = handler
	return host
}

// call sends one request with the device token and the protocol header, both of
// which a real client always sets.
func (h *authzHost) call(scope hostauth.Scope, method, path, body string) *httptest.ResponseRecorder {
	return h.callWith(scope, method, path, body, true)
}

func (h *authzHost) callWith(scope hostauth.Scope, method, path, body string, withProtocol bool) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	if token, ok := h.tokens[scope]; ok {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if withProtocol {
		request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	}
	if request.URL.Path == "/v1/events" {
		ctx, cancel := context.WithCancel(request.Context())
		cancel()
		request = request.WithContext(ctx)
	}
	recorder := httptest.NewRecorder()
	h.handler.ServeHTTP(recorder, request)
	return recorder
}

// routePath turns a "METHOD /path" table key into a request path a client could
// really send, including a value for the wildcard segments.
func routePath(pattern string) string {
	path := pattern
	for _, segment := range strings.Split(path, "/") {
		if strings.HasPrefix(segment, "{") && strings.HasSuffix(segment, "}") {
			path = strings.Replace(path, segment, "abc", 1)
		}
	}
	return path
}

// TestAuthzRouteScopeMatrix walks every route in the canonical table for every
// device scope. A route the device may not hold answers 403; a route it may
// hold is left to the handler, so only 401/403/426 count as a denial.
func TestAuthzRouteScopeMatrix(t *testing.T) {
	if len(routeScopes) == 0 {
		t.Fatal("the route table is empty")
	}
	host := newAuthzHost(t)
	for pattern, need := range routeScopes {
		method, path, _ := strings.Cut(pattern, " ")
		path = routePath(path)
		if method == http.MethodGet && path == "/v1/handshake" || method == http.MethodPost && path == "/v1/pair" {
			// The two unauthenticated routes have their own tests: the
			// handshake is a probe and the pairing exchange is code-gated.
			continue
		}
		for _, scope := range []hostauth.Scope{hostauth.Read, hostauth.Control, hostauth.Admin} {
			recorder := host.call(scope, method, path, "")
			allowed := need == hostauth.Pair || need == hostauth.Read || scope == hostauth.Admin || (scope == hostauth.Control && need == hostauth.Control)
			allowed = allowed && !strings.HasPrefix(path, "/v1/terminals/")
			switch {
			case allowed && (recorder.Code == http.StatusUnauthorized || recorder.Code == http.StatusForbidden || recorder.Code == http.StatusUpgradeRequired):
				t.Fatalf("%s %s answered %d for a %s device that holds %s", method, path, recorder.Code, scope, need)
			case !allowed && recorder.Code != http.StatusForbidden:
				t.Fatalf("%s %s answered %d for a %s device that lacks %s, want 403", method, path, recorder.Code, scope, need)
			}
		}
		// No credential is the same answer for everyone.
		if recorder := host.callWith("", method, path, "", true); recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s %s answered %d without a device token, want 401", method, path, recorder.Code)
		}
	}
}

// TestAuthzEveryRouteIsRegistered is the drift guard behind the matrix: a
// routeScopes key that no handler answers is unreachable, so every scope test
// would pass for it and the missing handler would ship. A registered route can
// only be refused by scope, never by authentication, for an admin device.
func TestAuthzEveryRouteIsRegistered(t *testing.T) {
	host := newAuthzHost(t)
	for key := range routeScopes {
		method, path, _ := strings.Cut(key, " ")
		if response := host.call(hostauth.Admin, method, routePath(path), ""); response.Code == http.StatusUnauthorized {
			t.Fatalf("%q is in the route table but no handler answers it", key)
		}
	}
}

func TestAuthzUnknownDeviceAndRouteAreIndistinguishable(t *testing.T) {
	host := newAuthzHost(t)
	for _, path := range []string{"/v1/devices", "/v1/does-not-exist", "/v1/health"} {
		request := httptest.NewRequest(http.MethodGet, path, nil)
		request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
		request.Header.Set("Authorization", "Bearer "+strings.Repeat("f", 64))
		recorder := httptest.NewRecorder()
		host.handler.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusUnauthorized {
			t.Fatalf("%s answered %d for a forged token, want 401", path, recorder.Code)
		}
		if !strings.Contains(recorder.Body.String(), "unauthorized") {
			t.Fatalf("%s denial body = %s", path, recorder.Body.String())
		}
	}
}

// TestAuthzRevocationTakesEffectOnTheNextRequest is the R12 rule: a revoked
// device fails immediately, without restarting the host.
func TestAuthzRevocationTakesEffectOnTheNextRequest(t *testing.T) {
	core := openTestHost(t)
	devices := testDevices(t)
	adminToken := testDeviceToken(t, devices, hostauth.Admin)
	phoneToken := testDeviceToken(t, devices, hostauth.Control)
	devicesList := devices.List()
	if len(devicesList) != 2 {
		t.Fatalf("device table = %+v", devicesList)
	}
	var phoneID string
	for _, device := range devicesList {
		if device.Scope == hostauth.Control {
			phoneID = device.ID
		}
	}
	if phoneID == "" {
		t.Fatal("the control device is missing from the table")
	}
	handler, err := (Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	t.Cleanup(host.Close)
	admin, err := NewClient(host.URL, adminToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close() })
	phone, err := NewClient(host.URL, phoneToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = phone.Close() })

	ctx := context.Background()
	if _, err := phone.Snapshot(ctx); err != nil {
		t.Fatal("the phone could not read before being revoked")
	}
	listed, err := admin.Devices(ctx)
	if err != nil || len(listed) != 2 {
		t.Fatalf("device list = %+v, %v", listed, err)
	}
	if err := admin.RevokeDevice(ctx, phoneID); err != nil {
		t.Fatal(err)
	}
	if _, err := phone.Snapshot(ctx); err == nil {
		t.Fatal("the next request from a revoked device was accepted")
	} else if !strings.Contains(err.Error(), "401") {
		t.Fatalf("a revoked device answered %v, want 401", err)
	}
	if _, err := admin.Devices(ctx); err != nil {
		t.Fatal("revoking a device broke the admin device")
	}
	if err := admin.RevokeDevice(ctx, phoneID); err == nil {
		t.Fatal("revoking the same device twice succeeded")
	}
}

// TestProtocolHeaderRequiredExceptHandshakeAndPair is the R16 rule: a protected
// route refuses a missing or stale version with a typed 426, while the two
// pre-authentication endpoints still answer.
func TestProtocolHeaderRequiredExceptHandshakeAndPair(t *testing.T) {
	host := newAuthzHost(t)
	for _, path := range []string{"/v1/health", "/v1/devices", "/v1/snapshot"} {
		recorder := host.callWith(hostauth.Admin, http.MethodGet, path, "", false)
		if recorder.Code != http.StatusUpgradeRequired {
			t.Fatalf("%s without a protocol header answered %d, want 426", path, recorder.Code)
		}
		var body ProtocolError
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Error != ErrProtocol.Error() || len(body.Accept) != 1 || body.Accept[0] != contracts.RemoteProtocolVersion {
			t.Fatalf("%s denial body = %+v", path, body)
		}
	}
	recorder := host.callWith(hostauth.Admin, http.MethodGet, "/v1/health", "", true)
	if recorder.Code != http.StatusOK {
		t.Fatalf("health with the protocol header answered %d", recorder.Code)
	}

	// A stale version is refused just like a missing one and reports what the
	// client claimed.
	request := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion+1))
	request.Header.Set("Authorization", "Bearer "+host.tokens[hostauth.Admin])
	response := httptest.NewRecorder()
	host.handler.ServeHTTP(response, request)
	if response.Code != http.StatusUpgradeRequired {
		t.Fatalf("a stale protocol version answered %d", response.Code)
	}
	var body ProtocolError
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Got != contracts.RemoteProtocolVersion+1 {
		t.Fatalf("a stale protocol version reported got=%d", body.Got)
	}

	// The handshake answers without any header, and so does the pairing
	// exchange, which is reached before a client has a version to state.
	handshake := host.callWith("", http.MethodGet, "/v1/handshake", "", false)
	if handshake.Code != http.StatusOK {
		t.Fatalf("the handshake without a protocol header answered %d", handshake.Code)
	}
	code, _, err := host.devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	pairBody, err := json.Marshal(struct {
		Code       string `json:"code"`
		DeviceName string `json:"deviceName"`
	}{code, "headerless phone"})
	if err != nil {
		t.Fatal(err)
	}
	pairRequest := httptest.NewRequest(http.MethodPost, "/v1/pair", strings.NewReader(string(pairBody)))
	pairRequest.Header.Set("Content-Type", "application/json")
	pairResponse := httptest.NewRecorder()
	host.handler.ServeHTTP(pairResponse, pairRequest)
	if pairResponse.Code != http.StatusOK {
		t.Fatalf("the pairing exchange without a protocol header answered %d", pairResponse.Code)
	}
	var paired struct {
		Device Device `json:"device"`
		Token  string `json:"token"`
	}
	if err := json.Unmarshal(pairResponse.Body.Bytes(), &paired); err != nil {
		t.Fatal(err)
	}
	if paired.Token == "" || paired.Device.ID == "" || paired.Device.Scope != hostauth.Control {
		t.Fatal("the pairing exchange returned an incomplete answer")
	}

	// The response states the host's version on every answer (§10.1).
	if got := pairResponse.Header().Get(ProtocolHeader); got != strconv.Itoa(contracts.RemoteProtocolVersion) {
		t.Fatalf("response protocol header = %q", got)
	}
}
