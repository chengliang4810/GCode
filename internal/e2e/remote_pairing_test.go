//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// hostSnapshot 用桌面自己保存的设备令牌去问宿主：这是"这次操作真的到达宿主"的唯一硬证据。
// 只读、只用 HTTP，不经过产品代码路径，因此不会把被测行为伪装成通过。
type hostSnapshot struct {
	IDs []string
}

// readScopedAssistantLen 只读一个会话的正文长度：协议要求带 sessionId 作用域才会返回正文。
func readScopedAssistantLen(t *testing.T, base, token, sessionID string) int {
	t.Helper()
	if sessionID == "" {
		return 0
	}
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(base, "/")+"/v1/snapshot?sessionId="+sessionID, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-GCode-Protocol", "2")
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("host snapshot(scope): %v", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0
	}
	var body struct {
		Messages map[string][]struct {
			Role   string `json:"role"`
			Blocks []struct{ Text string }
		} `json:"messages"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&body); err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, messages := range body.Messages {
		for _, message := range messages {
			if message.Role != "assistant" {
				continue
			}
			for _, block := range message.Blocks {
				total += len(block.Text)
			}
		}
	}
	return total
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func readHostSnapshot(t *testing.T, base, token string) hostSnapshot {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, strings.TrimRight(base, "/")+"/v1/snapshot", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-GCode-Protocol", "2")
	client := &http.Client{Timeout: 10 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("host snapshot: %v", err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 8<<20))
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("host snapshot = %d: %s", response.StatusCode, string(raw[:minInt(len(raw), 200)]))
	}
	var body struct {
		Sessions []struct {
			ID string `json:"id"`
		} `json:"sessions"`
		Messages map[string][]struct {
			Role   string                        `json:"role"`
			Blocks []struct{ Kind, Text string } `json:"blocks"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	snapshot := hostSnapshot{}
	for _, session := range body.Sessions {
		snapshot.IDs = append(snapshot.IDs, session.ID)
	}
	return snapshot
}

// 真实宿主 + 真实桌面 UI + 真实供应商。需要：
//
//	RCODE_E2E_REMOTE_URL   桌面要连的宿主地址（回环明文，例如 http://127.0.0.1:27655）
//	RCODE_E2E_REMOTE_CODE  宿主 --pair 生成的一次性配对码
//
// 断言分两层：界面（真人看得见的）与宿主快照（HTTP 直查，证明这次操作真的到了宿主）。
// 只有这样才算"桌面真的连上了真实宿主"，而不是界面自己演了一遍。
func TestDesktopRemotePairingAndConversation(t *testing.T) {
	url := strings.TrimSpace(os.Getenv("RCODE_E2E_REMOTE_URL"))
	code := strings.TrimSpace(os.Getenv("RCODE_E2E_REMOTE_CODE"))
	if url == "" || code == "" {
		t.Skip("RCODE_E2E_REMOTE_URL and RCODE_E2E_REMOTE_CODE are required for the live desktop run")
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
	app.await("宿主接受了配对码", func() error {
		tree, err := app.client.tree()
		if err != nil {
			return err
		}
		for _, node := range tree.Nodes {
			if node.Label == "Connection successful" {
				return nil
			}
			if strings.Contains(strings.ToLower(node.Label), "invalid") || strings.Contains(node.Label, "无效") {
				return fmt.Errorf("宿主拒绝了配对：%q", node.Label)
			}
		}
		return fmt.Errorf("界面上还没有配对结果")
	})
	app.capture("paired")
	app.stop()

	// 配对保存后读取令牌：后面用它直接问宿主，作为"真的连上"的独立证据。
	var connection struct {
		URL     string `json:"url"`
		Token   string `json:"token"`
		Enabled bool   `json:"enabled"`
	}
	raw, err := os.ReadFile(filepath.Join(data, "connection.json"))
	if err != nil {
		t.Fatalf("connection.json: %v", err)
	}
	if err := json.Unmarshal(raw, &connection); err != nil {
		t.Fatal(err)
	}
	if !connection.Enabled || connection.Token == "" {
		t.Fatalf("配对了但没有可用连接：enabled=%v hasToken=%v", connection.Enabled, connection.Token != "")
	}
	before := readHostSnapshot(t, url, connection.Token)
	beforeSet := make(map[string]bool, len(before.IDs))
	for _, id := range before.IDs {
		beforeSet[id] = true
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
		now := readHostSnapshot(t, url, connection.Token)
		for _, id := range now.IDs {
			if !beforeSet[id] {
				newSessionID = id
				return nil
			}
		}
		return fmt.Errorf("宿主没有出现新会话（之前 %d 条）", len(before.IDs))
	})
	app.await("新会话拿到真实 assistant 正文", func() error {
		if newSessionID == "" {
			return fmt.Errorf("还没有确定新会话")
		}
		if length := readScopedAssistantLen(t, url, connection.Token, newSessionID); length == 0 {
			return fmt.Errorf("会话 %s 还没有 assistant 正文", newSessionID)
		}
		return nil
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
