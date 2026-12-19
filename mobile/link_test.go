package main

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"gcode/internal/contracts"
	"gcode/internal/engine"
	"gcode/internal/model"
	"gcode/internal/remote"
	"gcode/internal/storage"
)

// recordingHost wraps the host's handler and records the event-stream scope the
// phone asked for: the scope is the one thing this test cannot see from the
// mirror, because an unscoped stream and a scoped one both fold frames.
type recordingHost struct {
	next    http.Handler
	mu      sync.Mutex
	streams []string
}

func (h *recordingHost) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/events" {
		h.mu.Lock()
		h.streams = append(h.streams, r.URL.RawQuery)
		h.mu.Unlock()
	}
	h.next.ServeHTTP(w, r)
}

func (h *recordingHost) scopes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.streams...)
}

// 打开会话就是把订阅切到这台会话上：宿主只把正文发给 scope 里点名了它的订阅者，
// 所以在列表页（无 scope）收不到正文帧、也看不到回复——这是手机经中继跑真实任务
// 时“发送后对话变空、要返回列表再点开才看得到回复”的另一半成因
// （docs/investigations/relay-only-2026-12-01/device.md §6.1）。
func TestOpeningAConversationPointsTheSubscriptionAtIt(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	previousRoots := testRoots
	testRoots = roots
	t.Cleanup(func() { testRoots = previousRoots })

	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	prepareMobileHost(t, core, "Relay first", "Relay second")
	handler, err := remote.Server{
		Core:    core,
		Devices: fixture.devices,
		Meta:    remote.HostMeta{ID: fixture.hostID, Name: "Mobile test host"},
		BootID:  "test-boot",
	}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	recorded := &recordingHost{next: handler}
	serveHost(t, fixture, recorded, certificate)

	directory := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return directory, nil }
	t.Cleanup(func() { appPath = previousPath })
	address := fixture.wsURL + "#" + fixture.hostID
	if err := saveCredentials(credentials{Host: address, Token: fixture.clientToken, Name: "phone"}); err != nil {
		t.Fatal(err)
	}

	link := newLink()
	defer link.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := link.connect(ctx, address, "", "GCode test phone", ""); err != nil {
		t.Fatalf("connect through the relay: %v", err)
	}
	rows := link.sessions()
	if len(rows) == 0 {
		t.Fatal("the host sent no conversations")
	}
	// The list subscription states no scope: bodies do not belong on that screen.
	if scopes := recorded.scopes(); len(scopes) != 1 || scopes[0] != "" {
		t.Fatalf("the list subscribed with %v", scopes)
	}

	sessionID := rows[0].ID
	if err := link.watch(sessionID); err != nil {
		t.Fatalf("subscribe to the open conversation: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		scopes := recorded.scopes()
		if len(scopes) >= 2 && scopes[len(scopes)-1] == "sessionId="+sessionID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the conversation subscription never named its session: %v", scopes)
		}
		time.Sleep(20 * time.Millisecond)
	}

	// The scoped stream's own snapshot is authoritative for that conversation,
	// so the phone holds its transcript once the frame lands.
	for {
		if len(link.transcript(sessionID)) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the scoped subscription delivered no transcript")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Going back widens the subscription again; the transcript the person was
	// reading stays in the projection instead of being cleared.
	if err := link.watch(""); err != nil {
		t.Fatalf("widen the subscription: %v", err)
	}
	kept := link.transcript(sessionID)
	if len(kept) == 0 {
		t.Fatal("going back to the list cleared the conversation")
	}
	if scopes := recorded.scopes(); scopes[len(scopes)-1] != "" {
		t.Fatalf("the list subscription carried a scope: %v", scopes)
	}
}

// 正文帧也只发给 scope 里点了名的订阅者：这是“回复能流到手机上”的机制本身。
func TestConversationSubscriptionCarriesItsBodies(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	previousRoots := testRoots
	testRoots = roots
	t.Cleanup(func() { testRoots = previousRoots })

	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	prepareMobileHost(t, core, "Relay first", "Relay second")
	handler, err := remote.Server{
		Core:    core,
		Devices: fixture.devices,
		Meta:    remote.HostMeta{ID: fixture.hostID, Name: "Mobile test host"},
		BootID:  "test-boot",
	}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	serveHost(t, fixture, handler, certificate)

	directory := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return directory, nil }
	t.Cleanup(func() { appPath = previousPath })
	address := fixture.wsURL + "#" + fixture.hostID
	if err := saveCredentials(credentials{Host: address, Token: fixture.clientToken, Name: "phone"}); err != nil {
		t.Fatal(err)
	}
	link := newLink()
	defer link.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := link.connect(ctx, address, "", "GCode test phone", ""); err != nil {
		t.Fatalf("connect through the relay: %v", err)
	}
	rows := link.sessions()
	if len(rows) == 0 {
		t.Fatal("the host sent no conversations")
	}
	sessionID := rows[0].ID
	if err := link.watch(sessionID); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for len(link.transcript(sessionID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the scoped subscription delivered no transcript")
		}
		time.Sleep(20 * time.Millisecond)
	}
	before := len(link.transcript(sessionID))
	if err := core.SendMessage(context.Background(), contracts.SendMessage{Send: &contracts.SendRequest{
		SessionID: sessionID,
		Text:      "hello from the phone",
		ModelID:   "phone/assistant",
	}}); err != nil {
		t.Fatalf("send through the host's core: %v", err)
	}
	for {
		rows := link.transcript(sessionID)
		if len(rows) > before {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the reply never reached the phone: %d rows", len(rows))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 兜底那一半：连接被重建之后，手机重新进入它正在显示的那个会话。客户端的重连
// 循环会把 scope 留在请求里，但新连接是一条新订阅，而宿主只在“这个订阅者要它”
// 期间才把会话正文留在内存投影里——上一条订阅释放就可能把它卸掉
// （internal/engine/session_views.go 的 evictSessionLocked）。重新 open 才让宿主
// 重新加载并带上正文。
func TestReopeningAfterAReconnectResubscribesToTheOpenConversation(t *testing.T) {
	fixture := newRelayFixture(t)
	certificate, roots := selfSigned(t, "127.0.0.1")
	previousRoots := testRoots
	testRoots = roots
	t.Cleanup(func() { testRoots = previousRoots })

	hostStore, err := storage.Open(storage.Options{Home: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	core, err := engine.Open(engine.Options{Storage: hostStore})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	prepareMobileHost(t, core, "Relay first", "Relay second")
	handler, err := remote.Server{
		Core:    core,
		Devices: fixture.devices,
		Meta:    remote.HostMeta{ID: fixture.hostID, Name: "Mobile test host"},
		BootID:  "test-boot",
	}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	recorded := &recordingHost{next: handler}
	serveHost(t, fixture, recorded, certificate)

	directory := t.TempDir()
	previousPath := appPath
	appPath = func(mygo.PathName) (string, error) { return directory, nil }
	t.Cleanup(func() { appPath = previousPath })
	address := fixture.wsURL + "#" + fixture.hostID
	if err := saveCredentials(credentials{Host: address, Token: fixture.clientToken, Name: "phone"}); err != nil {
		t.Fatal(err)
	}

	link := newLink()
	defer link.stop()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := link.connect(ctx, address, "", "GCode test phone", ""); err != nil {
		t.Fatalf("connect through the relay: %v", err)
	}
	rows := link.sessions()
	if len(rows) == 0 {
		t.Fatal("the host sent no conversations")
	}
	sessionID := rows[0].ID
	if err := link.watch(sessionID); err != nil {
		t.Fatalf("open the conversation: %v", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for len(link.transcript(sessionID)) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the scoped subscription delivered no transcript")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// 列表页的订阅没有 scope：重连不该凭空打开一条会话订阅。
	if err := link.watch(""); err != nil {
		t.Fatalf("widen the subscription: %v", err)
	}
	quiet := len(recorded.scopes())
	link.reopen(link.streamVersion)
	time.Sleep(200 * time.Millisecond)
	if got := len(recorded.scopes()); got != quiet {
		t.Fatalf("a reconnect on the list opened %d streams, want none", got-quiet)
	}

	// 回到会话页，然后重连：手机必须重新订阅这一条会话。
	if err := link.watch(sessionID); err != nil {
		t.Fatalf("reopen the conversation: %v", err)
	}
	before := len(recorded.scopes())
	link.reopen(link.streamVersion)
	for {
		scopes := recorded.scopes()
		if len(scopes) > before && scopes[len(scopes)-1] == "sessionId="+sessionID {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the rebuilt connection never re-opened the conversation: %v", scopes)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(link.transcript(sessionID)) == 0 {
		t.Fatal("re-opening the conversation lost the history it was showing")
	}
}

func prepareMobileHost(t *testing.T, core *engine.Engine, seeds ...string) {
	t.Helper()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if bytes.Contains(body, []byte("keep working until I stop you")) {
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
			case <-t.Context().Done():
			}
			return
		}
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Received.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(provider.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	state, err := core.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	state.Settings.General.ThreadNamingModel = "first-message"
	if err := core.UpdateSettings(ctx, contracts.UpdateSettings{Settings: &state.Settings}); err != nil {
		t.Fatal(err)
	}
	config := model.Provider{ID: "phone", Name: "Phone", Protocol: model.Chat, BaseURL: provider.URL, Models: []model.Model{{ID: "assistant"}}}
	if err := core.SaveProvider(ctx, contracts.SaveProvider{Provider: &contracts.ProviderInput{Provider: config}}); err != nil {
		t.Fatal(err)
	}
	updates, err := core.Subscribe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range seeds {
		msg := contracts.SendRequest{Text: text, ModelID: "phone/assistant"}
		if err := core.SendMessage(ctx, contracts.SendMessage{Send: &msg}); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case event, ok := <-updates:
				if !ok {
					t.Fatal("host subscription closed")
				}
				if event.Kind != "run.finished" {
					continue
				}
				if event.SessionID == "" {
					t.Fatal("missing session ID")
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			break
		}
	}
}
