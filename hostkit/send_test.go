package hostkit

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/hostauth"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

func mobileHost(t *testing.T, wrap func(http.Handler) http.Handler) (*host.Host, *Client) {
	t.Helper()
	store, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { core.Close() })
	devices, err := remote.OpenDevices(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	code, _, err := devices.BootstrapCode()
	if err != nil {
		t.Fatal(err)
	}
	handler, err := (remote.Server{Core: core, Devices: devices, Meta: remote.HostMeta{ID: "mobile", Name: "GCode", TLS: true}}).Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewTLSServer(wrap(handler))
	t.Cleanup(server.Close)
	pin := sha256.Sum256(server.Certificate().RawSubjectPublicKeyInfo)
	client, err := Connect(fmt.Sprintf("%s#sha256=%x", server.URL, pin), code, "", "iPad", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.Close)
	return core, client
}

func TestMobileFollowUpKeepsOriginalRun(t *testing.T) {
	for _, tc := range []struct {
		name               string
		inTransit, replace bool
	}{
		{name: "stop-before-submit"},
		{name: "stop-in-transit", inTransit: true},
		{name: "replacement-in-transit", inTransit: true, replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			provider := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
			}))
			t.Cleanup(provider.Close)
			arrived, proceed := make(chan struct{}, 1), make(chan struct{})
			release := sync.OnceFunc(func() { close(proceed) })
			defer release()
			core, phone := mobileHost(t, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/v1/commands" {
						arrived <- struct{}{}
						<-proceed
					}
					next.ServeHTTP(w, r)
				})
			})
			cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}}}
			if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
				t.Fatal(err)
			}
			if err := core.SendMessage(ctx, contracts.SendMessage{RequestID: "first", ModelID: "test/chat", Text: "start"}); err != nil {
				t.Fatal(err)
			}
			id := nextView(t, phone, phone.Watch("")).Sessions[0].ID
			version := phone.Watch(id)
			run := nextView(t, phone, version).Sessions[0].RunID
			late, err := phone.PrepareSend(id, "", "", "later", contracts.DeliveryFollowUp, run, "details.txt", []byte("example"))
			if err != nil {
				t.Fatal(err)
			}
			result := make(chan error, 1)
			if tc.inTransit {
				go func() { result <- late.Submit() }()
				select {
				case <-arrived:
				case err := <-result:
					t.Fatalf("submission did not reach server: %v", err)
				case <-time.After(10 * time.Second):
					t.Fatal("timed out waiting for the command")
				}
			}
			if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: run}); err != nil {
				t.Fatal(err)
			}
			deadline := time.Now().Add(10 * time.Second)
			for nextView(t, phone, version).Sessions[0].RetryableRunID != run {
				if time.Now().After(deadline) {
					t.Fatal("run did not stop")
				}
			}
			if _, err := phone.PrepareSend(id, "", "", "late", contracts.DeliveryFollowUp, run, "", nil); err == nil {
				t.Fatal("prepared a follow-up for an interrupted run")
			}
			if tc.replace {
				if err := core.SendMessage(ctx, contracts.SendMessage{SessionID: id, RequestID: "second", Text: "new run"}); err != nil {
					t.Fatal(err)
				}
			}
			before, err := core.Snapshot(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			release()
			if tc.inTransit {
				err = <-result
			} else {
				err = late.Submit()
			}
			after, readErr := core.Snapshot(ctx, id)
			if readErr != nil || len(after.Runs) != len(before.Runs) || len(after.Queue) != 0 ||
				late.accepted(after) || contracts.ActiveRunID(after, id) != contracts.ActiveRunID(before, id) {
				t.Fatalf("late delivery: runs=%d->%d queue=%d->%d result=%v read=%v", len(before.Runs), len(after.Runs), len(before.Queue), len(after.Queue), err, readErr)
			}
			if err == nil || err.Error() != controlError(contracts.ErrRunChanged).Error() || late.Pending() || late.Submit() != err || len(arrived) != 0 {
				t.Fatalf("stale submission must settle as refused: %v, pending=%t", err, late.Pending())
			}
		})
	}
}

func TestMobileSendTruncatedReceipt(t *testing.T) {
	ctx := t.Context()
	const (
		cutBefore = 1
		cutAfter  = 2
	)
	var cut, uploads atomic.Int32
	bodies := make(chan []byte, 20)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		<-r.Context().Done()
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/attachments":
				uploads.Add(1)
			case "/v1/commands":
				body, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
					return
				}
				bodies <- body
				r.Body = io.NopCloser(bytes.NewReader(body))
				mode := cut.Swap(0)
				if mode != 0 {
					if mode == cutAfter {
						rec := httptest.NewRecorder()
						next.ServeHTTP(rec, r)
						if rec.Code != http.StatusAccepted {
							t.Errorf("expected accepted command: %d %s", rec.Code, rec.Body.String())
						}
					}
					w.WriteHeader(http.StatusAccepted)
					io.WriteString(w, `{"commandId":`)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}, {ID: "second"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	refresh := func(scope ...string) contracts.Snapshot {
		t.Helper()
		state, err := phone.client.Snapshot(ctx, scope...)
		if err != nil {
			t.Fatal(err)
		}
		return state
	}
	refresh()
	prepare := func(session, content string) *Submission {
		t.Helper()
		target := contracts.ActiveRunID(phone.client.LocalSnapshot(), session)
		delivery := ""
		if target != "" {
			delivery = contracts.DeliveryFollowUp
		}
		p, err := phone.PrepareSend(session, "", "", "same text", delivery, target, "a.txt", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// No event subscription. The HTTP response is cut after durable acceptance,
	// leaving the mirror stale until the user explicitly retries.
	cut.Store(cutAfter)
	firstSend := prepare("", "one")
	if err := firstSend.Submit(); err == nil || !firstSend.Pending() {
		t.Fatal("truncated receipt reported as delivered")
	}
	if err := firstSend.Submit(); err != nil || firstSend.Pending() {
		t.Fatal(err)
	}
	state := refresh()
	if len(state.Sessions) != 1 || len(state.Runs) != 1 || uploads.Load() != 1 || len(bodies) != 1 {
		t.Fatalf("new session repeated: sessions=%d runs=%d uploads=%d commands=%d", len(state.Sessions), len(state.Runs), uploads.Load(), len(bodies))
	}
	first := <-bodies
	if err := prepare("", "one").Submit(); err != nil {
		t.Fatal(err)
	}
	state = refresh()
	if len(state.Sessions) != 2 || len(state.Runs) != 2 || state.Runs[0].RequestID == state.Runs[1].RequestID || len(bodies) != 1 || bytes.Equal(first, <-bodies) {
		t.Fatal("confirmed identical message was not a new submission")
	}

	id := state.Sessions[0].ID
	cut.Store(cutAfter)
	queued := prepare(id, "queue")
	if err := queued.Submit(); err == nil {
		t.Fatal("queue receipt should be missing")
	}
	if err := queued.Submit(); err != nil {
		t.Fatal(err)
	}
	state = refresh(id)
	if len(state.Queue) != 1 || len(bodies) != 1 || uploads.Load() != 3 {
		t.Fatalf("queue repeated: %d entries, %d commands, %d uploads", len(state.Queue), len(bodies), uploads.Load())
	}
	<-bodies
	if err := prepare(id, "queue").Submit(); err != nil {
		t.Fatal(err)
	}
	state = refresh(id)
	if len(state.Queue) != 2 || state.Queue[0].RequestID == state.Queue[1].RequestID || len(bodies) != 1 {
		t.Fatal("intentional new queued message was swallowed")
	}
	<-bodies
	if err := phone.EditQueued(id, state.Queue[0].ID, state.Queue[0].Text, ""); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 1 || uploads.Load() != 4 {
		t.Fatal("editing queued text should send one command without uploading the attachment again")
	}
	<-bodies
	state = refresh(id)
	if len(state.Queue) != 2 || state.Queue[0].Text != "" || len(state.Queue[0].Attachments) != 1 || state.Queue[0].Attachments[0].Name != "a.txt" {
		t.Fatal("clearing the body must retain the queued attachment")
	}
	data, _ := project(state, id, hostauth.Control, false, false)
	var frame view
	if err := json.Unmarshal([]byte(data), &frame); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(frame.Messages, func(m item) bool {
		return m.ID == "queue:"+state.Queue[0].ID && m.Text == "" && slices.Equal(m.AttachmentNames, []string{"a.txt"})
	}) {
		t.Fatal("the attachment-only queue item was not projected")
	}

	// A cut before dispatch leaves no host state. A retry must send the exact
	// original request even after the run stops and delivery would now differ.
	id = state.Sessions[1].ID
	cut.Store(cutBefore)
	replay := prepare(id, "replay")
	if err := replay.Submit(); err == nil || len(bodies) != 1 {
		t.Fatalf("missing first request: %v", err)
	}
	before := <-bodies
	if err := core.StopMessage(ctx, contracts.StopMessage{SessionID: id, RunID: contracts.ActiveRunID(state, id)}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		state = refresh()
		if state.Sessions[state.SessionIndex(id)].Status != contracts.Working {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("run did not stop")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := replay.Submit(); err == nil || err.Error() != controlError(contracts.ErrRunChanged).Error() || replay.Pending() || len(bodies) != 1 {
		t.Fatalf("retry after stop did not settle as refused: %v", err)
	}
	after := <-bodies
	if uploads.Load() != 5 || !bytes.Equal(before, after) || !bytes.Contains(after, []byte("follow-up")) {
		t.Fatalf("changed retry, uploads=%d\n%s\n%s", uploads.Load(), before, after)
	}
	if got := refresh(id); len(got.Runs) != len(state.Runs) || contracts.ActiveRunID(got, id) != "" {
		t.Fatal("replaying a refused follow-up started another run")
	}
	cut.Store(cutBefore)
	if err := prepare(id, "draft-A").Submit(); err == nil || len(bodies) != 1 {
		t.Fatalf("expected unconfirmed draft: %v", err)
	}
	if err := prepare(id, "draft-B").Submit(); err != nil || uploads.Load() != 7 || len(bodies) != 2 {
		t.Fatalf("file changed under same name: err=%v uploads=%d", err, uploads.Load())
	}
	var previous, changed struct{ CommandID string }
	if json.Unmarshal(<-bodies, &previous) != nil || json.Unmarshal(<-bodies, &changed) != nil || previous.CommandID == changed.CommandID {
		t.Fatal("changed attachment reused the unresolved command")
	}
	// Another device changes the default after acceptance. Reconcile the original
	// submission even though a newly prepared message would now select "second".
	cut.Store(cutAfter)
	original := prepare("", "default")
	if err := original.Submit(); err == nil || !original.Pending() {
		t.Fatal("need unconfirmed send")
	}
	settings := refresh().Settings
	settings.ModelPicker = contracts.ModelPickerSettings{ProviderID: "test", Selections: map[string]contracts.ModelSelection{
		"test": {ModelID: "test/second"},
	}}
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	state = refresh()
	if got := state.ChoicesFor("").Preferred(state.Settings.ModelPicker).ModelID; got != "test/second" {
		t.Fatalf("default did not change: %q", got)
	}
	if err := original.Submit(); err != nil || original.command.ModelID != "test/chat" || len(bodies) != 1 || uploads.Load() != 8 {
		t.Fatalf("default changed retry: %v, commands=%d uploads=%d", err, len(bodies), uploads.Load())
	}
	<-bodies
	cut.Store(cutBefore)
	retry := prepare("", "default")
	if err := retry.Submit(); err == nil || len(bodies) != 1 {
		t.Fatal("expected lost submission")
	}
	before = <-bodies
	settings = refresh().Settings
	settings.ModelPicker = contracts.ModelPickerSettings{}
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &settings}); err != nil {
		t.Fatal(err)
	}
	state = refresh()
	if got := state.ChoicesFor("").Preferred(state.Settings.ModelPicker).ModelID; got != "test/chat" {
		t.Fatalf("default did not revert: %q", got)
	}
	if err := retry.Submit(); err != nil || len(bodies) != 1 || !bytes.Equal(before, <-bodies) || !bytes.Contains(before, []byte("test/second")) || uploads.Load() != 9 {
		t.Fatalf("default changed frozen request before replay: %v", err)
	}
}

func TestMobileProjectCatalogAndSessionScope(t *testing.T) {
	ctx := t.Context()
	ask := make(chan struct{})
	var calls, commands, uploads atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Model != "private" {
			t.Errorf("wrong project model: %q (%v)", req.Model, err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		switch calls.Add(1) {
		case 1:
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"child\",\"function\":{\"name\":\"subagent\",\"arguments\":%q}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", `{"agent":"Explore","task":"Inspect"}`)
		case 2:
			select {
			case <-ask:
			case <-r.Context().Done():
				return
			}
			question := `{"questions":[{"question":"Proceed?","header":"Choice","options":[{"label":"Yes","description":"Accept"},{"label":"No","description":"Decline"}],"multiSelect":false}]}`
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"ask\",\"function\":{\"name\":\"request_user_input\",\"arguments\":%q}}]},\"finish_reason\":\"tool_calls\"}]}\n\n", question)
		default:
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	core, phone := mobileHost(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/commands":
				commands.Add(1)
			case "/v1/attachments":
				uploads.Add(1)
			}
			next.ServeHTTP(w, r)
		})
	})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	local, inherit := t.TempDir(), t.TempDir()
	dir := filepath.Join(local, ".gcode")
	must(os.Mkdir(dir, 0700))
	cfg := model.Provider{ID: "p", Name: "Provider", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "private"}}}
	raw, err := json.Marshal([]model.Provider{cfg})
	must(err)
	path := filepath.Join(dir, "models.json")
	must(os.WriteFile(path, raw, 0600))
	must(os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"general":{"threadNamingModel":"first-message"}}`), 0600))
	for _, folder := range []string{local, inherit} {
		must(core.CreateProject(ctx, contracts.CreateProject{ProjectCreate: &contracts.ProjectCreate{Path: folder}}))
	}
	clientView := func(version int64, ready func(view) bool) view {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			v := nextView(t, phone, version)
			if ready(v) {
				return v
			}
		}
		t.Fatal("mobile projection did not settle")
		return view{}
	}
	version := phone.WatchWork()
	work := nextView(t, phone, version)
	if len(work.Projects) != 2 || len(work.Catalog.Models) != 0 || work.Projects[0].Catalog == nil || work.Projects[0].Catalog.Preferred != "p/private" || work.Projects[1].Catalog != nil {
		t.Fatalf("project-only and inherited choices: %+v", work)
	}
	pid := work.Projects[0].ID
	must(core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}))
	work = clientView(version, func(v view) bool { return v.Catalog.Preferred == "p/private" })
	if work.Projects[0].Catalog == nil {
		t.Error("equal global and project providers erased the explicit project scope")
	}
	previous := contracts.ProviderConfigurationVersion(cfg, false)
	cfg.Models = []model.Model{{ID: "global"}}
	must(core.SaveProvider(ctx, contracts.SaveProvider{Version: previous, Provider: &contracts.ProviderInput{Provider: cfg}}))
	work = clientView(version, func(v view) bool { return v.Catalog.Preferred == "p/global" })
	if work.Projects[1].Catalog != nil || work.Projects[0].Catalog == nil || len(work.Projects[0].Catalog.Models) != 1 || work.Projects[0].Catalog.Models[0].ID != "p/private" {
		t.Fatal("project override mixed with global choices")
	}
	blocked := func(session, project, model string) {
		t.Helper()
		n := commands.Load()
		if _, err := phone.PrepareSend(session, project, model, "blocked", "", "", "file.txt", []byte("data")); err == nil || commands.Load() != n || uploads.Load() != 0 {
			t.Fatalf("invalid send crossed the mobile boundary: %v", err)
		}
	}
	blocked("", pid, "p/global")
	blocked("", "missing", "p/global")
	must(os.WriteFile(path, []byte("["), 0600))
	must(core.RefreshModelCatalog(ctx, contracts.RefreshModelCatalog{ProjectID: pid}))
	work = clientView(version, func(v view) bool { return v.Projects[0].Catalog != nil && v.Projects[0].Catalog.Error != "" })
	if len(work.Projects[0].Catalog.Models) != 0 || work.Projects[0].Catalog.Preferred != "" {
		t.Fatal("failed catalog offered models")
	}
	blocked("", pid, "")
	must(os.WriteFile(path, raw, 0600))
	must(core.RefreshModelCatalog(ctx, contracts.RefreshModelCatalog{ProjectID: pid}))
	version = phone.Watch("")
	chat := nextView(t, phone, version)
	if chat.Projects[0].Catalog.Preferred != "p/private" {
		t.Fatal("chat lost project model")
	}
	submission, err := phone.PrepareSend("", pid, "", "start", "", "", "", nil)
	must(err)
	must(submission.Submit())
	chat = clientView(version, func(v view) bool { return len(v.Sessions) == 2 })
	var parent, child string
	for _, row := range chat.Sessions {
		if row.TopLevel && row.CanSend {
			parent = row.ID
		}
		if !row.TopLevel && !row.CanSend {
			child = row.ID
		}
	}
	if parent == "" || child == "" {
		t.Fatalf("delegation: %+v calls=%d", chat.Sessions, calls.Load())
	}
	version = phone.Watch(parent)
	if v := nextView(t, phone, version); len(v.AnswerTargets) != 0 {
		t.Fatal("offered a child with no pending question")
	}
	close(ask)
	updated := clientView(version, func(v view) bool {
		return slices.ContainsFunc(v.Sessions, func(r sessionRow) bool { return r.ID == child && r.Status == string(contracts.AwaitingInput) })
	})
	initial := nextView(t, phone, phone.Watch(parent))
	for _, v := range []view{updated, initial} {
		if v.Question != nil || len(v.AnswerTargets) != 1 || v.AnswerTargets[0].ID != child || v.AnswerTargets[0].Title == "" {
			t.Fatalf("parent cannot open the waiting child: targets=%+v, sessions=%+v", v.AnswerTargets, v.Sessions)
		}
	}
	version = phone.Watch(initial.AnswerTargets[0].ID)
	question := clientView(version, func(v view) bool {
		return v.Question != nil || !slices.ContainsFunc(v.Sessions, func(r sessionRow) bool { return r.ID == child && r.Status == string(contracts.Working) })
	})
	if question.Question == nil || question.Question.StopRunID != "" {
		t.Fatal("a managed question must allow answers without exposing a stop action")
	}
	blocked(child, "", "")
	must(phone.Answer(child, question.Question.ID, `[{"options":["Yes"]}]`))
	clientView(version, func(v view) bool {
		return v.Question == nil && !slices.ContainsFunc(v.Sessions, func(r sessionRow) bool { return r.Status == string(contracts.Working) })
	})
	if v := nextView(t, phone, phone.Watch(parent)); len(v.AnswerTargets) != 0 || v.Question != nil {
		t.Fatal("stale question link after answering")
	}
	version = phone.Watch("")
	nextView(t, phone, version)
	for _, action := range []contracts.ForkSessionAction{contracts.ForkBranch, contracts.ForkSideChat} {
		must(core.ForkSession(ctx, contracts.ForkSession{SessionID: parent, Action: action, Name: "fork", RequestID: fmt.Sprint("fork-", action)}))
	}
	chat = clientView(version, func(v view) bool { return len(v.Sessions) == 4 })
	check := func(v view) {
		t.Helper()
		var top, writable int
		for _, r := range v.Sessions {
			if r.TopLevel {
				top++
			}
			if r.CanSend {
				writable++
			}
			if r.ID == child && (r.TopLevel || r.CanSend) {
				t.Fatal("managed execution became a conversation")
			}
		}
		if len(v.Sessions) != 4 || top != 2 || writable != 3 {
			t.Fatalf("session classification: %+v", v.Sessions)
		}
	}
	check(chat)
	check(nextView(t, phone, phone.WatchWork()))
	detail := nextView(t, phone, phone.Watch(child))
	check(detail)
	if detail.SessionID != child || len(detail.Messages) == 0 {
		t.Fatal("work detail is no longer reachable")
	}
	blocked(child, "", "")
}

type delayedEventStream struct {
	http.ResponseWriter
	delay   *atomic.Bool
	release <-chan struct{}
}

func (w delayedEventStream) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w delayedEventStream) Write(data []byte) (int, error) {
	if w.delay.Load() {
		<-w.release
	}
	return w.ResponseWriter.Write(data)
}

func TestMobileSendReceiptCorrelation(t *testing.T) {
	ctx := t.Context()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	var commands atomic.Int32
	var delay atomic.Bool
	release := make(chan struct{})
	accepted, respond := make(chan struct{}), make(chan struct{})
	finishResponse := sync.OnceFunc(func() { close(respond) })
	core, phone := mobileHost(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/events" {
				w = delayedEventStream{w, &delay, release}
			}
			if r.URL.Path == "/v1/commands" && commands.Add(1) == 1 {
				rec := httptest.NewRecorder()
				next.ServeHTTP(rec, r)
				if rec.Code != http.StatusAccepted {
					t.Errorf("failed command: %s", rec.Body.String())
				}
				close(accepted)
				<-respond
				w.WriteHeader(http.StatusAccepted)
				io.WriteString(w, `{"commandId":`)
				return
			}
			next.ServeHTTP(w, r)
		})
	})
	t.Cleanup(finishResponse)
	t.Cleanup(func() {
		if delay.Swap(false) {
			close(release)
		}
	})
	cfg := model.Provider{ID: "test", Name: "Test", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "chat"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: cfg}}); err != nil {
		t.Fatal(err)
	}
	version := phone.Watch("")
	nextView(t, phone, version)
	delay.Store(true)
	prepare := func() *Submission {
		t.Helper()
		p, err := phone.PrepareSend("", "", "test/chat", "identical message", "", "", "", nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := prepare()
	result := make(chan error, 1)
	go func() { result <- first.Submit() }()
	select {
	case <-accepted:
	case err := <-result:
		t.Fatalf("submission ended before acceptance: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("host did not receive the submission")
	}
	if err := first.Submit(); err == nil || commands.Load() != 1 {
		t.Fatalf("duplicate in-flight submission: err=%v commands=%d", err, commands.Load())
	}
	finishResponse()
	if err := <-result; err == nil || !first.Pending() {
		t.Fatal("expected missing receipt")
	}
	delay.Store(false)
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for {
		phone.mu.Lock()
		receipt, listening := first.receipt, phone.pending[""]
		phone.mu.Unlock()
		if receipt != nil {
			if !*receipt.OK || listening != nil {
				t.Fatal("late confirmation still owns the composer")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("watch lost the delayed command.applied receipt")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Open the list after the failure and start another composer with identical content.
	if v := nextView(t, phone, version); len(v.Sessions) != 1 || !v.Sessions[0].TopLevel {
		t.Fatalf("original session unavailable: %+v", v.Sessions)
	}
	fresh := prepare()
	if err := fresh.Submit(); err != nil || commands.Load() != 2 || fresh.command.RequestID == first.command.RequestID {
		t.Fatalf("late receipt swallowed a new message: err=%v commands=%d", err, commands.Load())
	}
	if err := first.Submit(); err != nil || first.Pending() || commands.Load() != 2 {
		t.Fatal("late confirmation failed to settle the original")
	}
	state, err := phone.client.Snapshot(ctx)
	if err != nil || len(state.Sessions) != 2 || len(state.Runs) != 2 {
		t.Fatalf("sessions=%d runs=%d err=%v", len(state.Sessions), len(state.Runs), err)
	}
}

func TestMobileSendSettledRejection(t *testing.T) {
	ctx := t.Context()
	core, phone := mobileHost(t, func(h http.Handler) http.Handler { return h })
	if err := core.CreateSession(ctx, contracts.CreateSession{}); err != nil {
		t.Fatal(err)
	}
	id := nextView(t, phone, phone.Watch("")).Sessions[0].ID
	p, err := phone.PrepareSend(id, "", "", "stale draft", "", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.DeleteSession(ctx, contracts.DeleteSession{ID: id}); err != nil {
		t.Fatal(err)
	}
	var refused *remote.SendRejected
	if err := p.Submit(); !errors.As(err, &refused) || p.Pending() {
		t.Fatalf("expected settled HTTP 400: %v", err)
	}
	if err := phone.client.SendMessage(ctx, p.command); !errors.As(err, &refused) {
		t.Fatalf("expected settled HTTP 200 replay: %v", err)
	}
	if err := p.Submit(); !errors.As(err, &refused) {
		t.Fatalf("settled refusal not retained: %v", err)
	}
}

func TestMobileSteeringIsBoundBeforePreparingAttachments(t *testing.T) {
	state := contracts.Snapshot{Sessions: []contracts.Session{{ID: "s", Status: contracts.Working}}, Runs: []contracts.Run{{SessionID: "s", ID: "first", Status: contracts.RunStatusRunning}}}
	var frame view
	data, _ := project(state, "s", hostauth.Control, false, false)
	if err := json.Unmarshal([]byte(data), &frame); err != nil {
		t.Fatal(err)
	}
	runID := frame.Sessions[0].RunID
	if runID != "first" {
		t.Fatal("current run was missing from the frame")
	}
	cmd, err := prepareCommand(state, "s", "", "", "correct", contracts.DeliverySteer, runID)
	if err != nil || cmd.RunID != runID {
		t.Fatalf("steering target=%q: %v", cmd.RunID, err)
	}
	state.Runs[0].Status = contracts.RunStatusCompleted
	state.Sessions[0].Status = contracts.Idle
	for _, busy := range []bool{false, true} {
		if busy {
			state.Sessions[0].Status = contracts.Working
			state.Runs = append(state.Runs, contracts.Run{SessionID: "s", ID: "second", Status: contracts.RunStatusRunning})
		}
		if _, err := prepareCommand(state, "s", "", "", "correct", contracts.DeliverySteer, runID); !errors.Is(err, contracts.ErrRunChanged) {
			t.Fatalf("expired steering accepted when busy=%v: %v", busy, err)
		}
	}
}

func TestMobileQuestionStopRequiresSelectedLiveControl(t *testing.T) {
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "one", Status: contracts.AwaitingInput}},
		Runs:     []contracts.Run{{ID: "run", SessionID: "one", Status: contracts.RunStatusRunning}},
		Messages: map[string][]contracts.Message{"one": {{ID: "m", Role: "assistant", SessionID: "one", TurnID: "run", Blocks: []contracts.Block{{
			Kind: "question", Question: &contracts.Question{ID: "q", Pages: []contracts.QuestionPage{{Question: "Proceed?"}}},
		}}}}},
	}
	for _, tc := range []struct {
		scope           hostauth.Scope
		offline, answer bool
		stop            string
	}{
		{hostauth.Control, false, true, "run"}, {hostauth.Admin, false, true, "run"},
		{hostauth.Control, true, true, ""}, {hostauth.Read, false, false, ""}, {"", false, false, ""},
	} {
		var frame view
		data, _ := project(state, "one", tc.scope, tc.offline, false)
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatal(err)
		}
		showSummary := !tc.answer || tc.offline
		if showSummary && (len(frame.Messages) != 1 || frame.Messages[0].Text != "Proceed?") ||
			!showSummary && len(frame.Messages) != 0 || (frame.Question != nil) != tc.answer ||
			frame.Question != nil && (frame.Question.StopRunID != tc.stop || frame.Question.ID != "q") || frame.Sessions[0].CanSend != tc.answer {
			t.Fatalf("invalid prompt actions for %+v: %+v", tc, frame)
		}
	}
}

func TestMobilePromptHidesOnlyItsOwnRowUntilResolved(t *testing.T) {
	current := &contracts.Question{ID: "q", Pages: []contracts.QuestionPage{{Question: "Next?"}, {Question: "Also?"}}}
	const prompt = "Next?\nAlso?"
	state := contracts.Snapshot{
		Sessions: []contracts.Session{{ID: "one", Status: contracts.AwaitingInput}},
		Messages: map[string][]contracts.Message{"one": {{ID: "m", Role: "assistant", SessionID: "one", Blocks: []contracts.Block{
			{ID: "earlier", Kind: "question", Question: &contracts.Question{ID: "old", Resolved: true, Pages: current.Pages}},
			{ID: "before", Kind: "text", Text: "Context"},
			{ID: "current", Kind: "question", Question: current},
			{ID: "after", Kind: "text", Text: "Details"},
		}}}},
	}
	check := func(label string, messages []item, want []string) {
		t.Helper()
		var got []string
		for _, row := range messages {
			got = append(got, row.ID+"="+row.Text)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: got %q, want %q", label, got, want)
		}
	}
	full := []string{"m:earlier=" + prompt, "m:before=Context", "m:current=" + prompt, "m:after=Details"}
	projected := func() view {
		t.Helper()
		data, _ := project(state, "one", hostauth.Control, false, false)
		var frame view
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			t.Fatal(err)
		}
		return frame
	}
	var history view
	history.appendMessages(state.Messages["one"], false, false)
	check("history", history.Messages, full)
	frame := projected()
	if frame.Question == nil || frame.Question.ID != "q" || len(frame.Question.Pages) != 2 {
		t.Fatal("missing active form")
	}
	check("form", frame.Messages, []string{full[0], full[1], full[3]})
	current.Resolved = true
	check("resolved", projected().Messages, full)
	current.Resolved = false
	state.Sessions[0].Status = contracts.Idle
	check("interrupted", projected().Messages, full)
}
