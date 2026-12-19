package engine

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http/httptest"
	"runtime"
	"slices"
	"testing"

	"gcode/internal/contracts"
	"gcode/internal/remote"
	"gcode/internal/session/tree"
)

func TestSessionTreeRemotePagesAfterNavigation(t *testing.T) {
	home := t.TempDir()
	core := openStorageTestCore(t, home)
	t.Cleanup(func() { _ = core.Close() })
	ctx := t.Context()
	if err := core.Execute(ctx, contracts.Command{Kind: "session.create"}); err != nil {
		t.Fatal(err)
	}
	session := core.state.Sessions[0]
	var ids []string
	for i := range 9 {
		input, reply := appendHistoryTurn(t, core, session, fmt.Sprintf("user %d", i), fmt.Sprintf("reply %d", i))
		ids = append(ids, input, reply)
	}
	if err := core.Close(); err != nil {
		t.Fatal(err)
	}
	core = openStorageTestCore(t, home)
	devices, err := remote.OpenDevices(core.storage.ConfigDirectory())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	_, token, err := devices.Pair(code, "journal reader")
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	host := httptest.NewServer(handler)
	defer host.Close()
	client, err := remote.NewClient(host.URL, token)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	check := func(expected []string) {
		t.Helper()
		var got []string
		anchor := ""
		for {
			page, err := client.Messages(ctx, session.ID, 5, anchor)
			if err != nil || len(page.Messages) == 0 || page.Total != len(expected) || page.NextAfter == anchor {
				t.Fatal("invalid remote message page", page.Total, len(page.Messages), err)
			}
			for _, m := range page.Messages {
				got = append(got, m.ID)
			}
			if !page.HasMore {
				break
			}
			if len(got) >= len(expected) {
				t.Fatal("page failed to terminate")
			}
			anchor = page.NextAfter
		}
		if !slices.Equal(got, expected) {
			t.Fatalf("remote transcript %v, want %v", got, expected)
		}
	}
	check(ids)
	view, err := client.SessionTree(ctx, session.ID)
	if err != nil || view.LeafID != ids[17] || len(view.Nodes) != len(ids) {
		t.Fatal("missing remote tree", err)
	}
	if err := client.SwitchSessionNode(ctx, session.ID, ids[5]); err != nil {
		t.Fatal(err)
	}
	check(ids[:6])
	if _, err := client.Messages(ctx, session.ID, 5, ids[7]); err == nil {
		t.Fatal("a stale anchor crossed into a different branch")
	}
	input, reply := appendHistoryTurn(t, core, session, "branch", "only on new branch")
	check(slices.Concat(ids[:6], []string{input, reply}))
	if err := client.SwitchSessionNode(ctx, session.ID, ids[17]); err != nil {
		t.Fatal(err)
	}
	check(ids)
	request := tree.Fork{SessionID: session.ID, NodeID: ids[5], Title: "selected fork", RequestID: "remote-branch"}
	id, err := client.ForkSessionNode(ctx, request)
	if err != nil || id == "" || id == session.ID {
		t.Fatal("remote fork not created", err)
	}
	repeated, err := client.ForkSessionNode(ctx, request)
	if err != nil || repeated != id {
		t.Fatal("fork retry created a duplicate", err)
	}
	request.NodeID = ids[7]
	if _, err := client.ForkSessionNode(ctx, request); err == nil {
		t.Fatal("request ID accepted another fork source")
	}
	page, err := client.Messages(ctx, id, 20, "")
	if err != nil || page.Total != 6 || contracts.MessageText(page.Messages[5]) != "reply 2" {
		t.Fatal("remote fork exceeded its selected node", err)
	}
	check(ids)
	other, err := remote.NewClient(host.URL, rand.Text())
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := other.SessionTree(ctx, session.ID); err == nil {
		t.Fatal("unauthorized tree read succeeded")
	}
	if err := other.SwitchSessionNode(ctx, session.ID, ids[3]); err == nil {
		t.Fatal("unauthorized navigation succeeded")
	}
	tools, err := core.sessionRuntimeTools(session, "")
	if err != nil {
		t.Fatal(err)
	}
	command := "sleep 10"
	if runtime.GOOS == "windows" {
		command = "Start-Sleep -Seconds 10"
	}
	started := callSessionTestTool(t, tools, "shell", map[string]any{"command": command, "run_in_background": true})
	taskID := started.Data.(map[string]any)["backgroundTaskId"].(string)
	if err := client.SwitchSessionNode(ctx, session.ID, ids[3]); !errors.Is(err, tree.ErrBusy) {
		t.Fatal("navigation ignored a running background task", err)
	}
	if err := core.Execute(ctx, contracts.Command{Kind: "task.stop", ID: taskID, SessionID: session.ID}); err != nil {
		t.Fatal(err)
	}
	check(ids)
}
