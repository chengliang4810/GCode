package model

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/diagnostics"
	"gcode/internal/storage"
)

func TestRequestDiagnosticsFingerprintActualWireAndPreserveRetries(t *testing.T) {
	for _, protocol := range []Protocol{Chat, Responses, Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			provider := Provider{ID: "p", Name: "P", Protocol: protocol, APIKey: "secret", BaseURL: "http://fixture", Models: []Model{{ID: "m"}}}
			gateway, err := newTestClient().Bind(provider, provider.Models[0])
			if err != nil {
				t.Fatal(err)
			}
			request := Request{System: "stable system", Tools: []Tool{{Name: "Read", Parameters: map[string]any{"type": "object"}}}, History: []Message{
				{Role: "user", Text: "inspect", Images: []Image{{MIME: "image/png", Data: "image-one"}}},
			}}
			payload, err := gateway.adapter.encode(request, gateway.target)
			if err != nil {
				t.Fatal(err)
			}
			body, _ := json.Marshal(payload)
			first := requestDiagnostics(payload, body, request)
			if first.Bytes != len(body) || first.SHA256 != diagnosticHash(body) || first.ImageBytes != len("image-one") || len(first.MessageHashes) == 0 {
				t.Fatal("wire metadata lost content or length")
			}
			request.History[0].Images[0].Data = "image-two"
			payload, _ = gateway.adapter.encode(request, gateway.target)
			body, _ = json.Marshal(payload)
			second := requestDiagnostics(payload, body, request)
			if first.SHA256 == second.SHA256 || first.ImageHashes[0] == second.ImageHashes[0] ||
				first.MessageHashes[len(first.MessageHashes)-1] == second.MessageHashes[len(second.MessageHashes)-1] {
				t.Fatal("changed image was invisible to diagnostics")
			}
			request.System += "changed"
			payload, _ = gateway.adapter.encode(request, gateway.target)
			body, _ = json.Marshal(payload)
			if first.SystemHash == requestDiagnostics(payload, body, request).SystemHash {
				t.Fatal("system changes were invisible")
			}
			encoded, _ := json.Marshal(second)
			if strings.Contains(string(encoded), "image-two") || strings.Contains(string(encoded), "secret") {
				t.Fatal("diagnostics duplicated raw payload or credentials")
			}
		})
	}
}

func TestGatewayEncodePreservesWireBytes(t *testing.T) {
	request := Request{
		System: "system <&>\u2028",
		History: []Message{
			{Role: "user", Text: strings.Repeat("中文\n<file>", 2048), Images: []Image{{MIME: "image/png", Data: "YWJj"}}},
			{Role: "assistant", Calls: []Call{{ID: "c", Name: "read", Arguments: `{"z":9007199254740993, "a":"<file>"}`}}},
			{Role: "tool", CallID: "c", Text: "line\n\u2029"},
		},
	}
	for _, protocol := range []Protocol{Chat, Responses, Messages} {
		t.Run(string(protocol), func(t *testing.T) {
			wire, err := adapterFor(protocol)
			if err != nil {
				t.Fatal(err)
			}
			target := adapterTarget{model: Model{ID: "m"}}
			payload, err := wire.encode(request, target)
			if err != nil {
				t.Fatal(err)
			}
			want, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			got, err := (&Gateway{adapter: wire}).encode(request, target)
			if err != nil || !bytes.Equal(got, want) {
				t.Fatalf("request bytes changed: got %d bytes, want %d, err=%v", len(got), len(want), err)
			}
		})
	}
}

func TestPhysicalRetryPreservesEncodedRequest(t *testing.T) {
	attempts := 0
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		var body json.RawMessage
		_ = json.NewDecoder(r.Body).Decode(&body)
		bodies = append(bodies, string(body))
		w.Header().Set("x-request-id", "upstream-request")
		if attempts == 1 {
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":2,\"prompt_cache_hit_tokens\":8}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	provider := Provider{ID: "p", Name: "P", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "m"}}}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	gateway.Recorder = store
	directory := store.Directory()
	_, err = gateway.Stream(context.Background(), Request{History: []Message{{Role: "user", Text: "task"}}}, nil)
	if err != nil || len(bodies) != 2 || bodies[0] != bodies[1] {
		t.Fatalf("physical retry changed its body: %v", err)
	}
	list, err := diagnostics.ListRequests(t.Context(), directory, diagnostics.NewRedactor(), diagnostics.RequestQuery{})
	records := list.Records
	if err != nil || len(records) != 2 {
		t.Fatalf("retry captures: %v %v", records, err)
	}
	for _, record := range records {
		if record.ProviderRequestID != "upstream-request" {
			t.Fatal(record)
		}
		switch record.HTTPStatus {
		case 503:
			if record.Attempt != 1 || record.Succeeded || record.Input != nil || record.Cached != nil || record.Output != nil {
				t.Fatalf("failed attempt counted usage: %+v", record)
			}
		case 200:
			if record.Attempt != 2 || !record.Succeeded || record.Input == nil || *record.Input != 10 || record.Output == nil || *record.Output != 2 || record.Cached == nil || *record.Cached != 8 {
				t.Fatalf("lost reported usage: %+v", record)
			}
		default:
			t.Fatal(record)
		}
	}
}

func TestRequestCaptureRedactsBeforeStorageAndAgainOnRead(t *testing.T) {
	const original = "provider-value connected-value newly-configured-value"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(body, []byte(original)) {
			t.Error("diagnostics changed the outgoing request")
		}
		w.Header().Set("x-request-id", "connected-value")
		fmt.Fprintf(w, `data: {"choices":[{"delta":{"content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"prompt_cache_hit_tokens":0}}

data: [DONE]

`, original)
	}))
	defer server.Close()
	provider := Provider{ID: "p", Name: "P", APIKey: "provider-value", Protocol: Chat, BaseURL: server.URL, Models: []Model{{ID: "m"}}}
	gateway, err := newTestClient().Bind(provider, provider.Models[0])
	if err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	gateway.Recorder = store
	dir := store.Directory()
	gateway.DiagnosticSecrets = []string{"connected-value"}
	request := Request{History: []Message{{Role: "user", Text: original}}}
	request.SetSystem("task.md", "inspect")
	if _, err := gateway.Stream(t.Context(), request, nil); err != nil {
		t.Fatal(err)
	}
	redactor := diagnostics.NewRedactor("newly-configured-value")
	list, err := diagnostics.ListRequests(t.Context(), dir, redactor, diagnostics.RequestQuery{})
	records := list.Records
	if err != nil || len(records) != 1 {
		t.Fatalf("capture unavailable: %v", err)
	}
	record := records[0]
	if record.Input == nil || *record.Input != 12 || record.Cached == nil || *record.Cached != 0 || record.Output != nil || record.ProviderRequestID != diagnostics.Hidden {
		t.Fatalf("incorrect partial usage or request metadata: %+v", record)
	}
	for _, name := range []string{"metadata.json", "request.json", "response.body"} {
		data, err := os.ReadFile(filepath.Join(dir, "model-wire", record.ID, name))
		if err != nil || !bytes.Contains(data, []byte(diagnostics.Hidden)) || bytes.Contains(data, []byte("provider-value")) || bytes.Contains(data, []byte("connected-value")) {
			t.Fatalf("%s was not protected during capture: %v", name, err)
		}
	}
	for _, view := range []diagnostics.RequestView{diagnostics.History, diagnostics.Raw} {
		text, err := diagnostics.ReadRequest(t.Context(), dir, record.ID, view, redactor)
		if err != nil || strings.Contains(text, "newly-configured-value") || !strings.Contains(text, diagnostics.Hidden) {
			t.Fatalf("%s did not apply current redaction: %v", view, err)
		}
	}
	data, err := diagnostics.Export(t.Context(), dir, diagnostics.Summary{}, redactor)
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 4 {
		t.Fatalf("incomplete export: %v", err)
	}
	for _, f := range archive.File {
		data, err := archive.Open(f.Name)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(data)
		_ = data.Close()
		if err != nil || bytes.Contains(body, []byte("newly-configured-value")) {
			t.Fatalf("export failed to protect %s: %v", f.Name, err)
		}
	}
}
