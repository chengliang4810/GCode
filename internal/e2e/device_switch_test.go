//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func TestDesktopNativePairedDeviceSwitch(t *testing.T) {
	binary, artifacts := testPaths(t)
	var liveProvider model.Provider
	if path := os.Getenv("GCODE_E2E_DEVICE_MODEL_PROVIDER_FILE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &liveProvider); err != nil {
			t.Fatal(err)
		}
		if liveProvider.ID == "" || len(liveProvider.Models) != 1 {
			t.Fatal("supply one configured provider with exactly one model")
		}
		t.Log("Using an explicitly selected live model provider")
	}
	type target struct {
		address, code, title, sessionID, reply string
		core                                   *gcodehost.Host
	}
	host := func(label string) target {
		t.Helper()
		title := "Fixture device " + label
		dir := t.TempDir()
		store, err := storage.Open(storage.Options{Directory: dir})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = store.Close() })
		core, err := gcodehost.Open(gcodehost.Options{Storage: store})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = core.Close() })
		reply := "GCODE_DEVICE_" + strings.ToUpper(label)
		config := liveProvider
		if config.ID == "" {
			provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
					http.NotFound(w, r)
					return
				}
				payload, _ := json.Marshal(reply)
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":20}}\n\ndata: [DONE]\n\n", payload)
			}))
			t.Cleanup(provider.Close)
			config = model.Provider{ID: "pairing-fixture", Name: "Pairing fixture", Protocol: model.Chat,
				BaseURL: provider.URL, Models: []model.Model{{ID: "test"}}}
		}
		if err := core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{
			Provider: config,
		}}); err != nil {
			t.Fatal(err)
		}
		if err := core.CreateSession(t.Context(), contracts.CreateSession{Name: title}); err != nil {
			t.Fatal(err)
		}
		snapshot, err := core.Snapshot(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		sessionID := snapshot.Sessions[0].ID
		modelID := config.ID + "/" + config.Models[0].ID
		if err := core.UpdateSession(t.Context(), contracts.UpdateSession{ID: sessionID, ModelID: &modelID}); err != nil {
			t.Fatal(err)
		}
		id, err := hostauth.EnsureIdentity(dir)
		if err != nil {
			t.Fatal(err)
		}
		devices, err := remote.OpenDevices(dir)
		if err != nil {
			t.Fatal(err)
		}
		code, _, err := devices.RefreshLocalPairingCode()
		if err != nil {
			t.Fatal(err)
		}
		handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: id.ID, Name: title, TLS: true}}).Handler()
		if err != nil {
			t.Fatal(err)
		}
		server := httptest.NewTLSServer(handler)
		t.Cleanup(server.Close)
		address := fmt.Sprintf("%s#sha256=%x", server.URL, sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo))
		return target{address, code, title, sessionID, reply, core}
	}
	first, second := host("Alpha"), host("Beta")
	app := startAppReady(t, binary, artifacts, "paired-device-switch", filepath.Join(artifacts, "data"), "connection-pair",
		"--route", "settings/Devices", "--language", "en")
	initialTree, err := app.client.tree()
	if err != nil {
		t.Fatal(err)
	}
	expect := func(want, other string) {
		t.Helper()
		app.await("visible conversation from "+want, func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			if tree.Window != initialTree.Window {
				return fmt.Errorf("device switch replaced native window %d with %d", initialTree.Window, tree.Window)
			}
			found, foreign := false, false
			for _, node := range tree.Nodes {
				found = found || node.Label == want
				foreign = foreign || node.Label == other
			}
			if !found || foreign {
				return fmt.Errorf("found %s=%t, %s=%t", want, found, other, foreign)
			}
			return nil
		})
	}
	settings := func() {
		app.act("sidebar-settings", "press", "")
		app.act("settings-nav-Devices", "press", "")
		app.waitKey("connection-pair")
	}
	pair := func(device target) {
		app.act("connection-pair", "press", "")
		app.act("pair-address", "setValue", device.address)
		app.act("pair-code", "setValue", device.code)
		app.act("connection-pair-submit", "press", "")
	}
	send := func(device, other target) {
		t.Helper()
		app.act("sidebar-session:"+device.sessionID, "press", "")
		app.await("the selected conversation has its own composer", func() error {
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			title, err := tree.findKey("conversation-title")
			if err != nil || title.Label != device.title {
				return fmt.Errorf("the conversation still shows %q: %v", title.Label, err)
			}
			return nil
		})
		prompt := "Reply with exactly " + device.reply + " as plain text. Do not use any tools."
		app.act("input", "setValue", prompt)
		app.act("send", "press", "")
		timeout := stateTimeout
		if liveProvider.ID != "" {
			timeout = inferenceTimeout
		}
		app.awaitWithin(timeout, "task and reply on "+device.title, func() error {
			snapshot, err := device.core.Snapshot(t.Context(), device.sessionID)
			if err != nil {
				return err
			}
			var sawPrompt, sawReply bool
			for _, message := range snapshot.Messages[device.sessionID] {
				for _, block := range message.Blocks {
					sawPrompt = sawPrompt || message.Role == "user" && block.Text == prompt
					sawReply = sawReply || message.Role == "assistant" && !message.Streaming && strings.Contains(block.Text, device.reply)
				}
			}
			if !sawPrompt || !sawReply {
				return fmt.Errorf("target core task=%t reply=%t", sawPrompt, sawReply)
			}
			tree, err := app.client.tree()
			if err != nil {
				return err
			}
			for _, node := range tree.Nodes {
				if node.Label != prompt && strings.Contains(node.Label, device.reply) {
					return nil
				}
			}
			return fmt.Errorf("the routed reply is missing from the native conversation")
		})
		if liveProvider.ID == "" {
			app.await("routed conversation shows its newly settled usage", func() error {
				tree, err := app.client.tree()
				if err != nil {
					return err
				}
				metric, err := tree.findKey("conversation-metrics:" + device.sessionID + ":usage")
				if err != nil {
					return err
				}
				if !strings.Contains(metric.Label, "120 Token") {
					return fmt.Errorf("usage in %s = %q", device.title, metric.Label)
				}
				return nil
			})
		}
		snapshot, err := other.core.Snapshot(t.Context(), other.sessionID)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range snapshot.Messages[other.sessionID] {
			for _, block := range message.Blocks {
				if block.Text == prompt {
					t.Fatalf("task for %s reached %s", device.title, other.title)
				}
			}
		}
	}
	pair(first)
	expect(first.title, second.title)
	send(first, second)
	app.capture("first-device")
	settings()
	pair(second)
	expect(second.title, first.title)
	send(second, first)
	app.capture("second-device")
	settings()
	app.act("connection-select-"+first.address, "press", "")
	expect(first.title, second.title)
	app.capture("returned-to-first")
	// The invitation must still use the local service while the
	// conversation shown above belongs to the first remote device.
	reserved, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	port := reserved.Addr().(*net.TCPAddr).Port
	_ = reserved.Close()
	app.act("sidebar-devices", "press", "")
	app.act("pairing-configure-sharing", "press", "")
	app.act("local-sharing-relay", "setValue", "")
	app.act("local-sharing-direct-address", "setValue", fmt.Sprintf("https://192.0.2.20:%d", port))
	app.act("local-sharing-save", "press", "")
	app.act("pairing-switch", "press", "")
	app.waitKey("pairing-qr")
	app.waitKey("copy-pairing-link")
	app.captureAfterIdle("local-invitation-while-viewing-remote")
	app.act("pairing-switch", "press", "")
	app.await("disabling sharing hides the invitation", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, key := range []string{"pairing-qr", "refresh-pairing-invite", "copy-pairing-link"} {
			if _, err := tree.findKey(key); err == nil {
				return fmt.Errorf("%s still shown", key)
			}
		}
		return nil
	})
	app.act("dialog-close", "press", "")
	settings()
	app.act("connection-select-local", "press", "")
	app.await("local view is restored", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Label == first.title || node.Label == second.title {
				return fmt.Errorf("remote conversation remains visible")
			}
		}
		return nil
	})
}

func TestDesktopPairedDeviceListAtCapacity(t *testing.T) {
	binary, artifacts := testPaths(t)
	data := t.TempDir()
	store, err := storage.Open(storage.Options{Directory: data})
	if err != nil {
		t.Fatal(err)
	}
	config := store.ConfigDirectory()
	devices, err := remote.OpenDevices(config)
	if err != nil {
		t.Fatal(err)
	}
	var firstToken, lastToken, lastID string
	for index := range 16 {
		name := fmt.Sprintf("工作手机 %02d", index+1)
		if index == 0 || index == 15 {
			name = "同名手机"
		}
		code, _, err := devices.RefreshLocalPairingCode()
		if err != nil {
			t.Fatal(err)
		}
		device, token, err := devices.Pair(code, name)
		if err != nil {
			t.Fatal(err)
		}
		if index == 0 {
			firstToken = token
		}
		lastID, lastToken = device.ID, token
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	app := startApp(t, binary, artifacts, "many-devices", data, "--local", "--language", "zh-CN", "--appearance", "dark", "--width", "900", "--height", "600")
	app.act("sidebar-devices", "press", "")
	app.waitChecked("pairing-switch", false)
	key := "remove-device-" + lastID
	app.waitKey(key)
	v := app.waitKey("dialog-content").Bounds
	if err := app.client.call("input", map[string]any{"events": []map[string]any{{
		"type": "wheel", "x": v.X + v.Width/2, "y": v.Y + v.Height/2, "dy": 1500, "precise": true,
	}}}, nil); err != nil {
		t.Fatal(err)
	}
	app.await("last delete button is visible", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		button, err := tree.findKey(key)
		if err != nil {
			return err
		}
		b := button.Bounds
		if b.Height <= 0 || b.Y < v.Y-.5 || b.Y+b.Height > v.Y+v.Height+.5 {
			return fmt.Errorf("button %+v outside dialog %+v", b, v)
		}
		return nil
	})
	app.captureAfterIdle("last-device")
	app.act(key, "press", "")
	app.waitKey("remove-paired-device-confirm")
	app.await("confirmation identifies the selected device", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if strings.Contains(node.Label, "同名手机") && strings.Contains(node.Label, lastID) {
				return nil
			}
		}
		return fmt.Errorf("expected name and ID %s", lastID)
	})
	app.act("remove-paired-device-confirm", "press", "")
	app.await("only one paired device was removed", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		remaining := 0
		for _, node := range tree.Nodes {
			var key string
			if json.Unmarshal(node.Key, &key) == nil && strings.HasPrefix(key, "remove-device-") {
				remaining++
			}
		}
		if remaining != 15 {
			return fmt.Errorf("still showing %d device actions", remaining)
		}
		return nil
	})
	app.captureAfterIdle("after-delete")
	app.stop()
	reopened, err := remote.OpenDevices(config)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.Authorize(firstToken); err != nil {
		t.Fatalf("removed the other device with the same name: %v", err)
	}
	if _, err := reopened.Authorize(lastToken); err == nil || len(reopened.List()) != 15 {
		t.Fatal("the selected offline device was not removed on disk")
	}
}
