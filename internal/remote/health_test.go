package remote

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

func handshakeServer(t *testing.T, core contracts.Service) (http.Handler, string) {
	t.Helper()
	devices, token := testPairedDevices(t, hostauth.Admin)
	server := Server{
		Core:    core,
		Devices: devices,
		Meta: HostMeta{
			ID: "b7f1c0de", Name: "studio", Version: "0.0.9-beta", Commit: "3d85108f1234",
			StartedAt: time.Now().Add(-90 * time.Second), TLS: true,
		},
		BootID: "boot-test",
	}
	handler, err := server.Handler()
	if err != nil {
		t.Fatal(err)
	}
	return handler, token
}

// 握手不需要凭据、不碰引擎、体积受限：它是容器与代理的存活探针。
func TestHandshakeAnswersWithoutCredentialsWithinBudget(t *testing.T) {
	core := openTestHost(t)
	handler, _ := handshakeServer(t, core)
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodGet, "/v1/handshake", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("handshake = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	if recorder.Body.Len() > HandshakeBudget {
		t.Fatalf("handshake body = %d bytes, budget %d", recorder.Body.Len(), HandshakeBudget)
	}
	var body struct {
		HostID   string `json:"hostId"`
		HostName string `json:"hostName"`
		Protocol struct {
			Current int `json:"current"`
			Min     int `json:"min"`
		} `json:"protocol"`
		App struct {
			Version string `json:"version"`
			Commit  string `json:"commit"`
		} `json:"app"`
		Pairing struct {
			Available bool `json:"available"`
			Required  bool `json:"required"`
		} `json:"pairing"`
		TLS struct {
			Enabled bool `json:"enabled"`
		} `json:"tls"`
		Limits struct {
			ScopeSessions int `json:"scopeSessions"`
			CommandBytes  int `json:"commandBytes"`
		} `json:"limits"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.HostID != "b7f1c0de" || body.HostName != "studio" {
		t.Fatalf("identity is missing: %+v", body)
	}
	if body.Protocol.Current != contracts.RemoteProtocolVersion || body.Protocol.Min != contracts.RemoteProtocolVersion {
		t.Fatalf("protocol = %+v", body.Protocol)
	}
	if body.App.Version != "0.0.9-beta" || body.App.Commit != "3d85108f1234" {
		t.Fatalf("app facts are missing: %+v", body.App)
	}
	if !body.Pairing.Available || !body.Pairing.Required {
		t.Fatalf("pairing must report the truth of this build: %+v", body.Pairing)
	}
	if !body.TLS.Enabled {
		t.Fatal("TLS must be reported as enabled")
	}
	if body.Limits.ScopeSessions != maxSessionScopeIDs || body.Limits.CommandBytes != maxCommandBytes {
		t.Fatalf("limits = %+v", body.Limits)
	}
}

// 健康端点要凭据，并回报引擎计数；引擎报错时如实变红。
func TestHealthRequiresCredentialsAndReportsEngineState(t *testing.T) {
	core := openTestHost(t)
	handler, token := handshakeServer(t, core)
	if err := core.CreateSession(t.Context(), contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	status, err := core.HostStatus(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated health = %d, want 401", recorder.Code)
	}

	request = httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	request.Header.Set("Authorization", "Bearer "+token)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("health = %d, want 200 (%s)", recorder.Code, recorder.Body.String())
	}
	var body struct {
		OK        bool   `json:"ok"`
		HostID    string `json:"hostId"`
		BootID    string `json:"bootId"`
		Revision  uint64 `json:"rev"`
		Sequence  uint64 `json:"seq"`
		StartedAt string `json:"startedAt"`
		Uptime    int64  `json:"uptimeSeconds"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if !body.OK || body.Revision != status.Revision || body.Sequence != status.Sequence || body.BootID != "boot-test" {
		t.Fatalf("health body = %+v", body)
	}
	if body.StartedAt == "" || body.Uptime < 60 {
		t.Fatalf("health lost its uptime facts: %+v", body)
	}

	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	request = httptest.NewRequest(http.MethodGet, "/v1/health", nil)
	request.Header.Set(ProtocolHeader, strconv.Itoa(contracts.RemoteProtocolVersion))
	request.Header.Set("Authorization", "Bearer "+token)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("a failing engine must turn health red, got %d", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), `"ok":false`) {
		t.Fatalf("health failure body = %s", recorder.Body.String())
	}
}
