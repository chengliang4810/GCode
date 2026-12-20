//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"gcode/internal/accounting"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/model"
	"gcode/internal/session/tree"
	"gcode/internal/storage"
)

func openExecutionCore(t *testing.T, options host.Options) (*host.Host, error) {
	t.Helper()
	core, err := host.Open(options)
	if err != nil {
		return nil, err
	}
	state, err := core.Snapshot(t.Context())
	if err == nil {
		state.Settings.General.ThreadNamingModel = "first-message"
		err = core.UpdateSettings(t.Context(), contracts.UpdateSettings{Settings: &state.Settings})
	}
	if err != nil {
		return nil, errors.Join(err, core.Close())
	}
	return core, nil
}

func openProfile(t *testing.T, directory string) *host.Host {
	t.Helper()
	store, err := storage.Open(storage.Options{Directory: directory})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	core, err := openExecutionCore(t, host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	return core
}

func execute(t *testing.T, core *host.Host, cmd contracts.Operation) {
	t.Helper()
	if err := cmd.Apply(t.Context(), core); err != nil {
		t.Fatalf("%T: %v", cmd, err)
	}
}

func snapshot(t *testing.T, core *host.Host, sessions ...string) contracts.Snapshot {
	t.Helper()
	state, err := core.Snapshot(t.Context(), sessions...)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func closeProfile(t *testing.T, core *host.Host) {
	t.Helper()
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
}

func executionSettings(t *testing.T, core *host.Host) contracts.Settings {
	t.Helper()
	state, err := core.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return state.Settings
}

func chatEndpoint(t *testing.T, answer func(string) string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for i := len(body.Messages) - 1; i >= 0; i-- {
			if body.Messages[i].Role != "user" {
				continue
			}
			var text string
			if err := json.Unmarshal(body.Messages[i].Content, &text); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			encoded, err := json.Marshal(answer(text))
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", encoded)
			return
		}
		http.Error(w, "user message required", http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

func configureChat(t *testing.T, core *host.Host, endpoint string) {
	t.Helper()
	provider := model.Provider{ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: endpoint, Models: []model.Model{{ID: "assistant"}}}
	if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: provider}}); err != nil {
		t.Fatal(err)
	}
}

func sendTurn(t *testing.T, core *host.Host, id, modelID, text string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), stateTimeout)
	defer cancel()
	events, err := core.Subscribe(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: id, ModelID: modelID, Text: text}); err != nil {
		t.Fatal(err)
	}
	for {
		state, err := core.Snapshot(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		for _, session := range state.Sessions {
			if session.ID != id || session.Status == contracts.Working {
				continue
			}
			if session.LastOutcome != "completed" {
				t.Fatalf("turn ended in %s (%s)", session.Status, session.LastOutcome)
			}
			messages := state.Messages[id]
			for i := len(messages) - 1; i >= 0; i-- {
				if messages[i].Role == "user" {
					return messages[i].ID
				}
			}
			t.Fatal("conversation is missing the submitted message")
		}
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case _, ok := <-events:
			if !ok {
				t.Fatal("subscription closed before completion")
			}
		}
	}
}

func readProfileFile(directory, name string, value any) error {
	raw, err := os.ReadFile(filepath.Join(directory, name))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, value)
}

func readSavedSettings(directory string) (contracts.Settings, error) {
	settings := contracts.DefaultSettings()
	err := readProfileFile(directory, "settings.json", &settings)
	if errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	return settings, err
}

func readSavedProviders(directory string) ([]model.Provider, error) {
	var providers []model.Provider
	if err := readProfileFile(directory, "models.json", &providers); err != nil {
		return nil, err
	}
	for _, provider := range providers {
		if provider.APIKey != "" {
			return nil, errors.New("provider credentials leaked into models.json")
		}
	}
	return providers, nil
}

func checkSavedKey(directory string, provider model.Provider, want string) error {
	var credentials struct {
		Providers map[string]struct {
			Key      string
			BaseURL  string
			Protocol model.Protocol
		}
	}
	if err := readProfileFile(directory, "credentials.json", &credentials); err != nil {
		return err
	}
	secret, ok := credentials.Providers[provider.ID]
	if !ok || secret.BaseURL != provider.BaseURL || secret.Protocol != provider.Protocol || secret.Key != want {
		return errors.New("saved provider credential or its scope changed")
	}
	return nil
}

// The application owns the profile lock. Read only the committed journal prefix.
func readCommittedSnapshot(directory string) (contracts.Snapshot, error) {
	state, _, err := readCommittedProfile(directory)
	return state, err
}

func readCommittedProfile(directory string) (contracts.Snapshot, accounting.Attempts, error) {
	state, records, err := readStorageNativeIndex(directory)
	if err != nil {
		return contracts.Snapshot{}, nil, err
	}
	state.Settings, err = readSavedSettings(directory)
	if err != nil {
		return contracts.Snapshot{}, nil, err
	}
	var location struct{ Roots []storage.Root }
	raw, err := os.ReadFile(filepath.Join(directory, "location.json"))
	if err != nil {
		return contracts.Snapshot{}, nil, err
	}
	if err := json.Unmarshal(raw, &location); err != nil {
		return contracts.Snapshot{}, nil, err
	}
	roots := make(map[string]string, len(location.Roots))
	for _, root := range location.Roots {
		roots[root.ID] = root.Directory
	}
	attempts := make(accounting.Attempts)
	state.Runs = nil
	state.Messages = make(map[string][]contracts.Message)
	state.ContextUsage = make(map[string]contracts.ContextUsage)
	for i, session := range state.Sessions {
		root, ok := roots[session.StorageRootID]
		if !ok || !filepath.IsLocal(session.ID) || filepath.Base(session.ID) != session.ID {
			return contracts.Snapshot{}, nil, errors.New("invalid session storage identity")
		}
		raw, err := readCommittedJournal(root, session.ID, records[session.ID])
		if err != nil {
			return contracts.Snapshot{}, nil, err
		}
		journal, err := tree.Parse(raw, session.ID, session.StorageRootID)
		if err != nil {
			return contracts.Snapshot{}, nil, err
		}
		rows, _, err := journal.Project(journal.Head())
		if err != nil {
			return contracts.Snapshot{}, nil, err
		}
		if len(rows["session_info"]) != 1 || len(rows["usage"]) != 1 {
			return contracts.Snapshot{}, nil, errors.New("missing conversation data")
		}
		var usage contracts.ContextUsage
		var messages []contracts.Message
		var requests []accounting.Attempt
		err = errors.Join(
			json.Unmarshal(rows["session_info"][0], &state.Sessions[i]),
			json.Unmarshal(rows["usage"][0], &usage),
			appendRows(rows[tree.Message], &messages),
			appendRows(rows["run"], &state.Runs),
			appendRows(rows["request"], &requests),
			appendRows(rows["queue"], &state.Queue),
			appendRows(rows["change"], &state.Changes),
			appendRows(rows["terminal"], &state.Terminals),
		)
		if err != nil {
			return contracts.Snapshot{}, nil, err
		}
		if state.Sessions[i].ID != session.ID || state.Sessions[i].StorageRootID != session.StorageRootID {
			return contracts.Snapshot{}, nil, errors.New("session journal identity mismatch")
		}
		state.Messages[session.ID] = messages
		attempts[session.ID] = requests
		state.ContextUsage[session.ID] = usage
	}
	return state, attempts, nil
}

func appendRows[T any](rows []json.RawMessage, dst *[]T) error {
	for _, raw := range rows {
		var value T
		if err := json.Unmarshal(raw, &value); err != nil {
			return err
		}
		*dst = append(*dst, value)
	}
	return nil
}

func readCommittedJournal(root, id, cursor string) ([]byte, error) {
	folder, err := os.OpenRoot(filepath.Join(root, "sessions", id))
	if err != nil {
		return nil, err
	}
	defer folder.Close()
	var raw bytes.Buffer
	if _, err := storage.ReadSessionJournal(folder, cursor, &raw); err != nil {
		return nil, err
	}
	return raw.Bytes(), nil
}
