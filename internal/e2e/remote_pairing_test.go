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
	"gcode/internal/remote"
)

// 真实宿主 + 真实桌面 UI + 真实供应商。需要：
//
//	GCODE_E2E_REMOTE_URL   桌面要连的宿主地址（例如带证书指纹的 HTTPS 地址）
//	GCODE_E2E_REMOTE_CODE  宿主为本次测试生成的一次性配对码
//
// 断言分两层：界面（真人看得见的）与宿主快照（独立客户端直查，证明这次操作到达宿主）。
// 只有这样才算"桌面真的连上了真实宿主"，而不是界面自己演了一遍。
func TestDesktopRemotePairingAndConversation(t *testing.T) {
	url := strings.TrimSpace(os.Getenv("GCODE_E2E_REMOTE_URL"))
	code := strings.TrimSpace(os.Getenv("GCODE_E2E_REMOTE_CODE"))
	if url == "" || code == "" {
		t.Skip("GCODE_E2E_REMOTE_URL and GCODE_E2E_REMOTE_CODE are required for the live desktop run")
	}
	// 断言分三层：宿主出现**新的会话 id**（id 集合差，不受别处新增干扰）→ 该会话的
	// assistant 正文非空（真实供应商回复真的落盘）→ 界面上出现回复气泡。
	// 三层都满足才算"桌面真的连上了真实宿主并完成了一轮对话"。缺环境变量时上面的
	// t.Skip 会让它在没有真实宿主的地方自动跳过。
	binary, artifacts := testPaths(t)
	data := filepath.Join(artifacts, "profile")

	// 一、真人配对：设置 → 设备 → 配对这台设备 → 填地址/配对码/设备名 → 提交。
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
	host, err := remote.NewClientVia(target.Origin, connectionToken, relaydial.Direct(target))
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

	// 二、重启后连接生效，真人新建一次对话、选模型、说一句话。
	app = startAppReady(t, binary, artifacts, "conversation", data, "sidebar-new-conversation",
		"--route", "chat", "--language", "en", "--appearance", "light", "--width", "1180", "--height", "860")
	app.act("sidebar-new-conversation", "press", "")
	app.waitKey("input")
	// 远程宿主上桌面不会自动挑模型，真人必须自己选一次。
	app.act("model-trigger", "press", "")
	providerKey := ""
	app.await("模型选择器列出宿主上的 provider", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if strings.HasPrefix(string(node.Key), `"model-provider:`) {
				providerKey = strings.Trim(string(node.Key), `"`)
				return nil
			}
		}
		return fmt.Errorf("选择器里没有宿主 provider")
	})
	app.act(providerKey, "press", "")
	const prompt = "只回复两个字：收到"
	app.act("input", "setValue", prompt)
	app.act("send", "press", "")
	app.capture("sent")

	// 三层证据，缺一个都不算通过：
	//   1) 宿主出现**新的会话 id**（用 id 集合差，不用条数——条数会被别处新增干扰）；
	//   2) 这个新会话的 assistant 正文变长（真实供应商回复真的落盘）；
	//   3) 界面上能看到回复。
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
	app.await("新会话拿到真实 assistant 正文", func() error {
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
