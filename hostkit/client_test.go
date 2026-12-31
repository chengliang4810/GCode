package hostkit

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/storage"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func nextView(t *testing.T, c *Client, version int64) view {
	t.Helper()
	result := make(chan string, 1)
	go func() { result <- c.Next(version) }()
	select {
	case raw := <-result:
		var v view
		if json.Unmarshal([]byte(raw), &v) != nil || v.Error != "" {
			t.Fatalf("bad view %q", raw)
		}
		return v
	case <-time.After(10 * time.Second):
		t.Fatal("no mobile frame")
	}
	return view{}
}

func TestMobileResumeProjection(t *testing.T) {
	for _, tc := range []struct {
		name      string
		scope     hostauth.Scope
		offline   bool
		archived  bool
		agent     string
		status    contracts.SessionStatus
		modelID   string
		runStatus string
		want      string
	}{
		{name: "interrupted", scope: hostauth.Control, want: `"latest"`},
		{
			name: "failed", scope: hostauth.Admin, status: contracts.Errored,
			runStatus: contracts.RunStatusFailed, want: `"latest"`,
		},
		{name: "offline", scope: hostauth.Control, offline: true},
		{name: "read only", scope: hostauth.Read},
		{name: "archived", scope: hostauth.Control, archived: true},
		{name: "managed", scope: hostauth.Control, agent: "Explore"},
		{name: "working", scope: hostauth.Control, status: contracts.Working},
		{name: "awaiting input", scope: hostauth.Control, status: contracts.AwaitingInput},
		{name: "model outside project", scope: hostauth.Control, modelID: "global"},
		{name: "completed after interruption", scope: hostauth.Control, runStatus: contracts.RunStatusCompleted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := contracts.Session{
				ID: "chat", ProjectID: "project", ModelID: cmp.Or(tc.modelID, "private"),
				Status: cmp.Or(tc.status, contracts.Idle), Archived: tc.archived, SubagentType: tc.agent,
			}
			state := contracts.Snapshot{
				Models: []contracts.Model{{ID: "global"}},
				Projects: []contracts.Project{{
					ID: "project", ModelChoices: &contracts.ModelChoices{Models: []contracts.Model{{ID: "private"}}},
				}},
				Sessions: []contracts.Session{session, {ID: "other", ModelID: "global", Status: contracts.Idle}},
				Runs: []contracts.Run{
					{
						SessionID: "chat", ID: "latest", StartedAt: time.Unix(1, 0),
						Status: cmp.Or(tc.runStatus, contracts.RunStatusInterrupted),
					},
					{SessionID: "chat", ID: "older", Status: contracts.RunStatusInterrupted},
					{SessionID: "other", ID: "unselected", Status: contracts.RunStatusFailed},
				},
			}
			data, _ := project(
				state,
				"chat",
				tc.scope,
				tc.offline,
				false,
			)
			var frame struct{ Sessions []map[string]json.RawMessage }
			if err := json.Unmarshal([]byte(data), &frame); err != nil {
				t.Fatal(err)
			}
			if len(frame.Sessions) != 2 {
				t.Fatalf("expected both sessions, got %d", len(frame.Sessions))
			}
			if got := string(frame.Sessions[0]["RetryableRunID"]); got != tc.want {
				t.Fatalf("RetryableRunID = %q, want %q", got, tc.want)
			}
			if frame.Sessions[1]["RetryableRunID"] != nil {
				t.Fatal("unselected session exposed a resume action")
			}
		})
	}
}

func TestMobileResumeFromAlert(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	const prompt = "inspect the mobile workspace"
	requests := make(chan []string, 2)
	provider := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		inputs := []string{}
		for _, m := range body.Messages {
			if m.Role == "user" && !strings.HasPrefix(m.Content, "<system-reminder>") {
				inputs = append(inputs, m.Content)
			}
		}
		select {
		case requests <- inputs:
			<-r.Context().Done()
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(h http.Handler) http.Handler { return h })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	nextRequest := func() []string {
		t.Helper()
		select {
		case inputs := <-requests:
			return inputs
		case <-time.After(10 * time.Second):
			t.Fatal("host did not issue a model request")
			return nil
		}
	}
	ctx := t.Context()
	cfg := model.Provider{
		ID: "local", Name: "Local", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}},
	}
	must(core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}))
	must(core.CreateSession(ctx, contracts.CreateSession{Name: "Resume"}))
	id := nextView(t, phone, phone.Watch("")).Sessions[0].ID
	must(core.SendMessage(ctx, contracts.SendMessage{SessionID: id, ModelID: "local/chat", Text: prompt}))
	if inputs := nextRequest(); !slices.Equal(inputs, []string{prompt}) {
		t.Fatal("expected only the original input")
	}
	active := nextView(t, phone, phone.Watch(id)).Sessions[0]
	if active.RunID == "" || active.RetryableRunID != "" {
		t.Fatalf("unexpected running actions: %+v", active)
	}
	alerts := phone.WatchAlerts()
	if frame := nextView(t, phone, alerts); len(frame.Alerts) != 0 {
		t.Fatal("unexpected alert before interruption")
	}
	must(phone.Stop(id, active.RunID, ""))
	frame := nextView(t, phone, alerts)
	if len(frame.Alerts) != 1 || frame.Alerts[0].Kind != contracts.RunStatusInterrupted {
		t.Fatalf("expected interruption alert: %+v", frame.Alerts)
	}
	version := phone.Watch(frame.Alerts[0].SessionID)
	stopped := nextView(t, phone, version).Sessions[0]
	if stopped.RetryableRunID != active.RunID || stopped.RunID != "" {
		t.Fatalf("resume target after alert: %+v", stopped)
	}
	rejected := func(target string) {
		t.Helper()
		if err := phone.Resume(id, target); err == nil || err.Error() != controlError(contracts.ErrRunChanged).Error() {
			t.Fatalf("invalid resume target %q: %v", target, err)
		}
	}
	rejected("")
	rejected("expired")
	must(phone.Resume(id, stopped.RetryableRunID))
	inputs := nextRequest()
	if len(inputs) != 2 || inputs[0] != prompt {
		t.Fatal("original input missing from the resumed context")
	}
	if inputs[1] == prompt || inputs[1] == "" {
		t.Fatal("expected original input and a continuation")
	}
	rejected(stopped.RetryableRunID)
	state, err := core.Snapshot(ctx, id)
	must(err)
	second := contracts.ActiveRunID(state, id)
	if len(state.Runs) != 2 || second == "" || second == active.RunID {
		t.Fatalf("unexpected runs after resume: %+v", state.Runs)
	}
	must(phone.Stop(id, second, ""))
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		current := nextView(t, phone, version).Sessions[0]
		if current.RetryableRunID == second {
			rejected(stopped.RetryableRunID)
			return
		}
	}
	t.Fatal("second interruption was not projected")
}

func TestNativeChat(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	engineer := regexp.MustCompile(`memberId="([^"]+)"`)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string
				Content any
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Messages) == 0 {
			t.Errorf("bad chat request: %v", err)
			return
		}
		prompt := fmt.Sprint(req.Messages[len(req.Messages)-1].Content)
		reply := "host task completed"
		switch {
		case prompt == "hello" && req.Messages[len(req.Messages)-1].Role == "user":
			args, _ := json.Marshal(`{"title":"访问量","html":"<h1>321</h1>","height":152}`)
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"mobile-visual","function":{"name":"html_render","arguments":%s}}]},"finish_reason":"tool_calls"}]}`+"\n\ndata: [DONE]\n\n", args)
			return
		case strings.Contains(prompt, "Phone review card"):
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		case strings.Contains(prompt, "本次负责制定计划"):
			match := engineer.FindStringSubmatch(prompt)
			if len(match) != 2 {
				t.Errorf("expected one engineer: %.130s", prompt)
				return
			}
			reply = fmt.Sprintf(`{"plan":"Review one file","assignments":[{"memberId":%q,"task":"Inspect README","paths":["README.md"]}]}`, match[1])
		case strings.Contains(prompt, "本次负责审查"):
			reply = `{"approved":true,"review":"review passed"}`
		}
		w.Header().Set("Content-Type", "text/event-stream")
		content, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", content)
	}))
	defer provider.Close()
	defer unblock()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	defer core.Close()
	cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "model"}}}
	if err = core.SaveProvider(t.Context(), contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Screen: testScreen{}, Devices: devices, Meta: remote.HostMeta{ID: "local", Name: "GCode", TLS: true}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(handler)
	defer server.Close()
	pin := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	address := server.URL + "#sha256=" + hex.EncodeToString(pin[:])
	if _, err := Connect(address, "00000000", "", "Pixel 9", ""); err == nil || err.Error() != "pairing-code-invalid" {
		t.Fatalf("mobile pairing must expose the code, got %v", err)
	}
	client, err := Connect("gcode://connect?host="+url.QueryEscape(address)+"&code="+url.QueryEscape(code), "", "", "Pixel 9", "")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	bound := devices.List()
	if len(bound) != 1 || bound[0].Name != "Pixel 9" || bound[0].ID != client.DeviceID() {
		t.Fatal("mobile model and public device ID must match the host list")
	}
	token, err := client.OpenScreen()
	if err != nil || token != "grant" {
		t.Fatalf("open screen: %v", err)
	}
	frame, err := client.Frame(token)
	if err != nil || string(frame) != "image" {
		t.Fatalf("frame: %v", err)
	}
	if _, err = client.Frame("invalid"); err == nil {
		t.Fatal("invalid token accepted")
	}
	if err = client.Input(token, "click", 0.5, 0.25, ""); err != nil {
		t.Fatal(err)
	}
	if err = client.Input(token, "close", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	next := func(c *Client, version int64) view { return nextView(t, c, version) }
	version := client.Watch("")
	first := next(client, version)
	if len(first.Catalog.Models) == 0 {
		t.Fatal("missing model catalog")
	}
	if first.Memory != nil || first.Boards != nil || first.Legion != nil || first.Agents != nil {
		t.Fatal("management data included in chat")
	}
	if err := core.CreateProject(t.Context(), contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: t.TempDir()}}); err != nil {
		t.Fatal(err)
	}
	version = client.WatchWork()
	work := next(client, version)
	if len(work.Projects) == 0 || work.Memory == nil || work.Memory.Restricted || work.Boards == nil || work.Legion == nil {
		t.Fatalf("missing work data %+v", work)
	}
	projectID := work.Projects[0].ID
	if !slices.ContainsFunc(work.Agents, func(a workAgent) bool { return a.ID == "Explore" && a.ReadOnly && a.Title != "" }) {
		t.Fatalf("missing agent descriptors: %+v", work.Agents)
	}
	if err := client.EditBoard(fmt.Sprintf(`{"action":"saveBoard","board":{"projectId":%q,"name":"Phone board","agent":"Explore","parallel":1}}`, projectID)); err != nil {
		t.Fatal(err)
	}
	if err := client.EditLegion(fmt.Sprintf(`{"action":"create_squad","projectId":%q,"template":"light","name":"Phone squad"}`, projectID)); err != nil {
		t.Fatal(err)
	}
	if err := client.EditMemory(`{"action":"save","content":"I prefer green labels"}`); err != nil {
		t.Fatal(err)
	}
	for len(*work.Boards) == 0 || len(work.Legion.Squads) == 0 || len(work.Memory.Entries) == 0 {
		work = next(client, version)
	}
	if err := client.EditBoard(`{"action":"saveBoard","bad":1}`); err == nil {
		t.Fatal("malformed action accepted")
	}
	version = client.Watch("")
	if switched := next(client, version); switched.Memory != nil || switched.Legion != nil || switched.Boards != nil || switched.Agents != nil {
		t.Fatal("work management data retained after leaving the screen")
	}
	otherCode, _, err := devices.IssueCode()
	if err != nil {
		t.Fatal(err)
	}
	other, err := Connect(address, otherCode, "", "Tablet", "")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	background := other.WatchAlerts()
	if v := next(other, background); v.Alerts == nil || len(v.Alerts) != 0 || v.Offline {
		t.Fatal("新设备未收到空提醒快照")
	}
	submission, err := client.PrepareSend("", "", "test/model", "hello", "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = submission.Submit(); err != nil {
		t.Fatal(err)
	}
	var session string
	for session == "" {
		v := next(client, version)
		if len(v.Sessions) > 0 {
			if v.Sessions[0].UpdatedAt <= 0 {
				t.Fatal("missing session update time")
			}
			session = v.Sessions[0].ID
		}
	}
	saved := client.Credential()
	client.Close()
	restored, err := Connect("", "", "", "Pixel 9", saved)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if restored.DeviceID() != bound[0].ID {
		t.Fatal("mobile client lost its public pairing ID on reopen")
	}
	version = restored.Watch(session)
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		v := next(restored, version)
		for _, m := range v.Messages {
			if strings.Contains(m.Text, "host task completed") {
				index := slices.IndexFunc(v.Messages, func(m item) bool { return m.Role == "html-render" })
				if index < 0 || v.Messages[index].Text != "访问量" || v.Messages[index].VisualHeight != 152 {
					t.Fatalf("missing HTML after reconnect: %+v", v.Messages)
				}
				page, err := restored.VisualPage(v.Messages[index].VisualRef, true)
				if err != nil || !strings.Contains(string(page), `sandbox="allow-scripts"`) || !strings.Contains(string(page), "color-scheme:dark") {
					t.Fatalf("remote visual was not isolated: %v", err)
				}
				alertsVersion := restored.WatchAlerts()
				for {
					av := next(restored, alertsVersion)
					if av.Sessions != nil || av.Messages != nil || av.Catalog != nil || av.Boards != nil || av.Alerts == nil {
						t.Fatal("后台提醒帧不应包含业务快照")
					}
					index := slices.IndexFunc(av.Alerts, func(a remote.Alert) bool { return a.SessionID == session && a.Kind == "completed" })
					if index < 0 {
						continue
					}
					alert := av.Alerts[index]
					if alert.ID == "" || alert.Pending || alert.At <= 0 {
						t.Fatal("完成提醒元数据错误")
					}
					if !slices.Contains(next(restored, restored.WatchAlerts()).Alerts, alert) {
						t.Fatal("重连无法补发")
					}
					if !slices.Contains(next(other, background).Alerts, alert) {
						t.Fatal("第二台设备未收到相同提醒")
					}
					if !slices.Contains(next(restored, restored.WatchWork()).Alerts, alert) {
						t.Fatal("工作快照缺少完成提醒")
					}
					if !slices.Contains(next(restored, restored.Watch("")).Alerts, alert) {
						t.Fatal("普通快照缺少完成提醒")
					}
					break
				}
				testNativeWorkAfterReconnect(t, restored, next, started, unblock)
				return
			}
		}
	}
	t.Fatal("reply missing after reconnect")
}

func testNativeWorkAfterReconnect(t *testing.T, c *Client, next func(*Client, int64) view, started <-chan struct{}, unblock func()) {
	t.Helper()
	version := c.WatchWork()
	work := next(c, version)
	board := (*work.Boards)[0]
	if err := c.EditBoard(fmt.Sprintf(`{"action":"saveCard","boardId":%q,"card":{"title":"Phone review card"}}`, board.ID)); err != nil {
		t.Fatal(err)
	}
	for len(board.Cards) == 0 {
		board = (*next(c, version).Boards)[0]
	}
	apply := func(action string) {
		t.Helper()
		if err := c.EditBoard(fmt.Sprintf(`{"action":%q,"boardId":%q,"cardId":%q}`, action, board.ID, board.Cards[0].ID)); err != nil {
			t.Fatal(err)
		}
	}
	apply("startCard")
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("card did not start")
	}
	saved := c.Credential()
	c.Close()
	unblock()
	reconnected, err := Connect("", "", "", "Pixel 9", saved)
	if err != nil {
		t.Fatal(err)
	}
	defer reconnected.Close()
	c = reconnected
	version = c.WatchWork()
	wait := func(ready func(view) bool) view {
		t.Helper()
		deadline := time.Now().Add(25 * time.Second)
		for time.Now().Before(deadline) {
			v := next(c, version)
			if ready(v) {
				return v
			}
		}
		t.Fatal("work did not reach its expected state")
		return view{}
	}
	work = wait(func(v view) bool { return (*v.Boards)[0].Cards[0].Column == contracts.BoardReview })
	card := (*work.Boards)[0].Cards[0]
	if card.Result != "host task completed" || card.AssignedAgent != "Explore" || card.SessionID == "" || len(work.Memory.Entries) != 1 {
		t.Fatalf("lost task or memory on reconnect: %+v", card)
	}
	apply("acceptCard")
	wait(func(v view) bool { return (*v.Boards)[0].Cards[0].Column == contracts.BoardDone })
	if err := c.EditLegion(fmt.Sprintf(`{"action":"deploy","squadId":%q,"task":"Review the change"}`, work.Legion.Squads[0].ID)); err != nil {
		t.Fatal(err)
	}
	stage := func(want contracts.LegionStage) contracts.LegionOperation {
		t.Helper()
		v := wait(func(v view) bool {
			if len(v.Legion.Operations) == 0 {
				return false
			}
			op := v.Legion.Operations[0]
			if op.Stage == contracts.LegionFailed {
				t.Fatalf("mobile deployment: %s", op.Error)
			}
			return op.Stage == want
		})
		return v.Legion.Operations[0]
	}
	op := stage(contracts.LegionAwaitingPlan)
	if err := c.EditLegion(fmt.Sprintf(`{"action":"confirm","operationId":%q}`, op.ID)); err != nil {
		t.Fatal(err)
	}
	op = stage(contracts.LegionAwaitingAcceptance)
	if len(op.Jobs) != 4 || op.Review != "review passed" || op.Summary != "host task completed" {
		t.Fatalf("incomplete mobile result: %+v", op)
	}
	if err := c.EditLegion(fmt.Sprintf(`{"action":"accept","operationId":%q}`, op.ID)); err != nil {
		t.Fatal(err)
	}
	stage(contracts.LegionAccepted)
}

type testScreen struct{}

func (testScreen) HandleScreen(_ context.Context, d remote.Device, a remote.ScreenAction) ([]byte, error) {
	if d.ID == "" {
		return nil, fmt.Errorf("missing device")
	}
	if a.Action == "open" {
		return []byte("grant"), nil
	}
	if a.Session != "grant" {
		return nil, fmt.Errorf("unexpected session")
	}
	switch a.Action {
	case "frame":
		return []byte("image"), nil
	case "click":
		if a.X == 0.5 && a.Y == 0.25 {
			return nil, nil
		}
	case "close":
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected action")
}

func TestMobileProjectionPreservesWireEncodingAndAllRows(t *testing.T) {
	const body = "报告 <a> & \"b\"\n第二行"
	state := contracts.Snapshot{Messages: map[string][]contracts.Message{"s": {
		{ID: "m", SessionID: "s", Role: "user", Blocks: []contracts.Block{
			{ID: "a", Kind: "text", Text: body},
			{ID: "b", Kind: "text", Text: "第二段"},
			{ID: "c", Kind: "text", Text: "第三段"},
		}},
	}}}
	for _, id := range []string{"", "s"} {
		raw, tick := project(state, id, hostauth.Read, false, false)
		var got view
		if err := json.Unmarshal([]byte(raw), &got); err != nil {
			t.Fatal(err)
		}
		if tick || got.Sessions == nil || got.Projects == nil || got.Messages == nil {
			t.Fatalf("invalid empty collections or live timer for %q", id)
		}
		if id == "s" && (len(got.Messages) != 3 || got.Messages[0].Text != body || got.Messages[2].Text != "第三段") {
			t.Fatalf("lost message blocks: %+v", got.Messages)
		}
		canonical, err := json.Marshal(got)
		if err != nil || raw != string(canonical) {
			t.Fatalf("projection JSON changed for %q: %v", id, err)
		}
	}
}

func TestQueueProjectionSeparatesAttachmentNamesFromEditableText(t *testing.T) {
	files := []contracts.Attachment{{Name: "note.txt", LocalPath: "private-path"}, {Name: "报告.pdf", AssetRef: "private-asset"}}
	names := []string{"note.txt", "报告.pdf"}
	for i := len(files); i < contracts.MaxAttachmentCount; i++ {
		name := fmt.Sprintf("同名文件-%d-补充材料.txt", i/2)
		files = append(files, contracts.Attachment{Name: name})
		names = append(names, name)
	}
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "chat", Status: contracts.Working}},
		Queue: []contracts.QueuedMessage{
			{SessionID: "chat", ID: "file", Delivery: contracts.DeliveryFollowUp, Attachments: files},
			{SessionID: "chat", ID: "steer", Delivery: contracts.DeliverySteer, Text: "check", Attachments: []contracts.Attachment{{Name: "log.txt"}}},
			{SessionID: "chat", ID: "internal", Source: "background", Attachments: []contracts.Attachment{{Name: "hidden.txt"}}},
			{SessionID: "other", ID: "other", Attachments: []contracts.Attachment{{Name: "secret.txt"}}},
		},
	}
	for _, scope := range []hostauth.Scope{hostauth.Control, hostauth.Admin, hostauth.Read, ""} {
		data, _ := project(state, "chat", scope, false, false)
		var frame struct {
			CanControl *bool
			Messages   []struct {
				ID, Role, Text  string
				AttachmentNames []string
			}
		}
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatal(err)
		}
		if frame.CanControl == nil || *frame.CanControl != hostauth.Allows(scope, hostauth.Control) {
			t.Errorf("conversation controls not projected for %q", scope)
		}
		if len(frame.Messages) != 2 || strings.Contains(data, "private-") || strings.Contains(data, "secret.txt") || strings.Contains(data, "hidden.txt") {
			t.Fatalf("wrong queue scope: %+v", frame.Messages)
		}
		file, steer := frame.Messages[0], frame.Messages[1]
		if file.Role != "queue" || file.Text != "" || !slices.Equal(file.AttachmentNames, names) ||
			steer.Role != "user" || steer.Text != "check" || !slices.Equal(steer.AttachmentNames, []string{"log.txt"}) {
			t.Errorf("missing queued attachments: %+v", frame.Messages)
		}
	}
}
