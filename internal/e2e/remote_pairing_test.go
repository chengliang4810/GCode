//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/relaydial"
)

func TestDesktopRemotePairingAndConversation(t *testing.T) {
	url := strings.TrimSpace(os.Getenv("GCODE_E2E_REMOTE_URL"))
	code := strings.TrimSpace(os.Getenv("GCODE_E2E_REMOTE_CODE"))
	if url == "" || code == "" {
		t.Skip("GCODE_E2E_REMOTE_URL and GCODE_E2E_REMOTE_CODE are required for the live desktop run")
	}

	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "profile")

	app := startAppReady(t, binary, artifacts, "pair", data, "connection-pair",
		"--route", "settings/Devices", "--language", "en", "--appearance", "light", "--width", "1180", "--height", "860")
	app.act("connection-pair", "press", "")
	app.waitKey("pair-address")
	app.act("pair-address", "setValue", url)
	app.act("pair-code", "setValue", code)
	app.act("pair-device-name", "setValue", "e2e-desktop")
	app.act("connection-pair-submit", "press", "")
	var connectionToken string
	app.await("host accepted the code and desktop saved the binding", func() error {
		var connection struct {
			Selected string `json:"selected"`
			Enabled  bool   `json:"enabled"`
			Devices  []struct {
				URL   string `json:"url"`
				Token string `json:"token"`
			} `json:"devices"`
		}
		raw, err := os.ReadFile(filepath.Join(data, "connection.json"))
		if err != nil {
			return err
		}
		if err := json.Unmarshal(raw, &connection); err != nil {
			return err
		}
		for _, binding := range connection.Devices {
			if connection.Enabled && binding.URL == connection.Selected && binding.Token != "" {
				connectionToken = binding.Token
				return nil
			}
		}
		return fmt.Errorf("desktop has not saved an active binding")
	})
	app.capture("paired")
	app.stop()

	target, err := contracts.ParseTarget(url)
	if err != nil {
		t.Fatal(err)
	}
	host, err := relaydial.NewClient(target, connectionToken)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	before, err := host.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	beforeSet := make(map[string]bool, len(before.Sessions))
	for _, session := range before.Sessions {
		beforeSet[session.ID] = true
	}

	app = startAppReady(t, binary, artifacts, "conversation", data, "sidebar-new-conversation",
		"--route", "chat", "--language", "en", "--appearance", "light", "--width", "1180", "--height", "860")
	app.act("sidebar-new-conversation", "press", "")
	app.waitKey("input")

	app.act("model-trigger", "press", "")
	if len(before.Models) == 0 {
		t.Fatal("the paired host has no configured models")
	}
	choice := before.Models[0]
	app.act("model-provider:"+choice.ProviderID, "press", "")
	app.act("model-choice:"+choice.ID, "press", "")
	const prompt = "只回复两个字：收到"
	app.act("input", "setValue", prompt)
	app.act("send", "press", "")
	app.capture("sent")

	var newSessionID string
	app.await("宿主出现这次新建的会话", func() error {
		now, err := host.Snapshot(t.Context())
		if err != nil {
			return err
		}
		for _, session := range now.Sessions {
			if !beforeSet[session.ID] {
				newSessionID = session.ID
				return nil
			}
		}
		return fmt.Errorf("宿主没有出现新会话（之前 %d 条）", len(before.Sessions))
	})
	app.awaitWithin(inferenceTimeout, "宿主保存模型回复", func() error {
		if newSessionID == "" {
			return fmt.Errorf("还没有确定新会话")
		}
		snapshot, err := host.Snapshot(t.Context(), newSessionID)
		if err != nil {
			return err
		}
		for _, message := range snapshot.Messages[newSessionID] {
			if message.Role != "assistant" || message.Streaming {
				continue
			}
			for _, block := range message.Blocks {
				if strings.Contains(block.Text, "收到") {
					return nil
				}
			}
		}
		return fmt.Errorf("会话 %s 还没有完整的助手回复", newSessionID)
	})
	app.await("界面渲染了真实回复", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Role != "listItem" || strings.Contains(string(node.Key), "sidebar-") {
				continue
			}
			if strings.Contains(node.Label, "收到") && node.Label != prompt {
				return nil
			}
		}
		return fmt.Errorf("界面上还没有回复气泡")
	})
	app.capture("live-reply")
}
