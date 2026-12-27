package main

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gcode/internal/contracts"
	gcodehost "gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/remote"
	"gcode/internal/testenv/relaytest"
)

// phoneOnRelay is a phone already connected to a host behind a relay, built the
// same way the opening test builds it: a real relay, a real host end, a real
// device token. Stability tests start from here instead of from a live host.
func phoneOnRelay(t *testing.T) *link {
	t.Helper()
	address, store := preparePhoneRelay(t, nil)
	return connectTestPhone(t, address, store)
}

func connectTestPhone(t *testing.T, address string, store *phoneStore) *link {
	t.Helper()
	phone := newLink()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := phone.connect(ctx, store, address, "", "GCode test phone", ""); err != nil {
		phone.stop()
		t.Fatalf("connect through the relay: %v", err)
	}
	t.Cleanup(phone.stop)
	return phone
}

func preparePhoneRelay(t *testing.T, wrap func(http.Handler) http.Handler) (string, *phoneStore) {
	t.Helper()
	core := openMobileHost(t)
	prepareMobileHost(t, core, "Relay first", "Relay second")
	return servePhoneRelay(t, core, wrap)
}

func servePhoneRelay(t *testing.T, core *gcodehost.Host, wrap func(http.Handler) http.Handler) (string, *phoneStore) {
	t.Helper()
	fixture := relaytest.New(t)
	certificate, _ := relaytest.Certificate(t, "127.0.0.1")

	handler, err := remote.Server{
		Core:    core,
		Devices: fixture.Devices,
		Meta:    remote.HostMeta{ID: fixture.Identity.ID, Name: "Mobile test host"},
		BootID:  "test-boot",
	}.Handler()
	if err != nil {
		t.Fatal(err)
	}
	if wrap != nil {
		handler = wrap(handler)
	}
	fixture.Serve(t, handler, certificate, nil)

	store := &phoneStore{dir: t.TempDir()}

	address := fixture.Address(t, certificate)
	if err := store.saveBinding(credentials{Host: address, Token: fixture.Token, Name: "phone"}, "", ""); err != nil {
		t.Fatal(err)
	}
	return address, store
}

func TestPhoneWaitsForTheFirstSnapshotThroughRelay(t *testing.T) {
	var attempts atomic.Int32
	retrying := make(chan struct{})
	release := make(chan struct{})
	address, store := preparePhoneRelay(t, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/events" {
				switch attempts.Add(1) {
				case 1:
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = w.Write([]byte("data: {\"kind\":\"snapshot\",\"snapshot\":"))
					return
				case 2:
					close(retrying)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	})
	phone := newLink()
	t.Cleanup(phone.stop)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() { result <- phone.connect(ctx, store, address, "", "GCode test phone", "") }()
	select {
	case <-retrying:
	case err := <-result:
		t.Fatalf("connect returned before the first usable snapshot: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if phase, _ := phone.state(); phase != phaseConnecting {
		t.Fatalf("phase before a complete snapshot = %v, want connecting", phase)
	}
	close(release)
	select {
	case err := <-result:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if !phone.connected() || len(phone.sessions()) == 0 {
		t.Fatal("the recovered subscription did not make the session list available")
	}
}

// eventually waits for a state the host reaches on its own schedule.
func eventually(t *testing.T, timeout time.Duration, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if ok() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// 反复在两台会话之间来回切订阅，转到的会话要拿到正文，离开的会话的正文
// 不能因此被清空：手机在列表与对话页之间来回点是日常操作，不是边界情况。
func TestSwitchingBetweenConversationsRepeatedlyKeepsBothTranscripts(t *testing.T) {
	phone := phoneOnRelay(t)
	rows := phone.sessions()
	if len(rows) < 2 {
		t.Fatalf("the host sent %d conversations, want at least 2", len(rows))
	}
	first, second := rows[0].ID, rows[1].ID
	var opened []string
	for round := 1; round <= 10; round++ {
		for _, id := range []string{first, second} {
			if err := phone.watch(id); err != nil {
				t.Fatalf("round %d: subscribe to %s: %v", round, id, err)
			}
			eventually(t, 10*time.Second, "a fresh snapshot for "+id, func() bool {
				phone.mu.Lock()
				defer phone.mu.Unlock()
				return phone.historyReceived == id
			})
			if round == 1 {
				opened = append(opened, id)
			}
			for _, loaded := range opened {
				if len(phone.transcript(loaded)) == 0 {
					t.Fatalf("round %d: opening %s dropped the transcript of %s", round, id, loaded)
				}
			}
		}
	}
	// 回到列表把订阅放宽：屏幕上留下的正文不因此消失，连接也没有报问题。
	if err := phone.watch(""); err != nil {
		t.Fatalf("widen the subscription: %v", err)
	}
	if len(phone.transcript(first)) == 0 || len(phone.transcript(second)) == 0 {
		t.Fatal("going back to the list cleared a conversation")
	}
	if phase, problem := phone.state(); phase != phaseLive || problem != nil {
		t.Fatalf("after switching: phase %v, problem %v", phase, problem)
	}
}

func TestTheLatestConversationScopeWinsWhenWorkersStartOutOfOrder(t *testing.T) {
	phone := phoneOnRelay(t)
	rows := phone.sessions()
	if len(rows) < 2 {
		t.Fatalf("the host sent %d conversations, want at least 2", len(rows))
	}
	earlier := phone.prepareWatch(rows[0].ID, 0)
	later := phone.prepareWatch(rows[1].ID, 0)
	if err := later(); err != nil {
		t.Fatal(err)
	}
	if err := earlier(); err != nil {
		t.Fatal(err)
	}
	phone.mu.Lock()
	defer phone.mu.Unlock()
	if len(phone.scope) != 1 || phone.scope[0] != rows[1].ID {
		t.Fatalf("stream scope = %v, want only the last selection %s", phone.scope, rows[1].ID)
	}
}

// 断开要彻底：阶段回到未连接、没有遗留问题、下一次连接不必等旧连接收尾，
// 而屏幕上的列表还在（断开不是清空投影）。
func TestDisconnectEndsTheStreamAndKeepsTheList(t *testing.T) {
	phone := phoneOnRelay(t)
	rows := phone.sessions()
	if len(rows) == 0 {
		t.Fatal("the host sent no conversations")
	}
	before := len(phone.sessions())

	phone.stop()

	phase, problem := phone.state()
	if phase != phaseIdle {
		t.Fatalf("phase after stop = %v, want idle", phase)
	}
	if problem != nil {
		t.Fatalf("stop reported a problem: %v", problem)
	}
	if after := len(phone.sessions()); after != before {
		t.Fatalf("stop dropped the conversation list: %d -> %d", before, after)
	}
	// 断开之后不再有帧进入：再一次 stop 也只应是无操作，不 panic、不重复关闭。
	phone.stop()
	if phase, _ := phone.state(); phase != phaseIdle {
		t.Fatalf("a second stop changed the phase to %v", phase)
	}
}

// 没有连接时打开会话会失败，但失败的形状要是可翻译的句子，而不是英文原文
// 直接糊在中文界面上（failure.go）。
func TestOpeningWithoutAConnectionExplainsItself(t *testing.T) {
	phone := newLink()
	err := phone.watch("session")
	if err == nil {
		t.Fatal("opening a conversation without a connection succeeded")
	}
	var failure *failure
	if !errors.As(err, &failure) {
		t.Fatalf("the error is not a translatable failure: %v", err)
	}
	if err := phone.sendRequest(t.Context(), contracts.SendMessage{SessionID: "session", Text: "hello"}); err == nil {
		t.Fatal("sending without a connection succeeded")
	} else if !errors.As(err, &failure) {
		t.Fatalf("the send error is not a translatable failure: %v", err)
	}
	app := newApp()
	app.language = i18n.Chinese
	if got := app.describe(err); !strings.Contains(got, "未连接") {
		t.Fatalf("describe = %q", got)
	}
}

// 一次连接还没结束时不接受第二次：连点两次"连接"不该开两条流。
func TestConnectRefusesASecondAttempt(t *testing.T) {
	phone := newLink()
	phone.phase = phaseConnecting
	err := phone.connect(t.Context(), &phoneStore{dir: t.TempDir()}, "wss://relay.example:27656#abc123", "", "GCode test phone", "")
	if err == nil {
		t.Fatal("a second connection attempt was accepted")
	}
	if !strings.Contains(err.Error(), "already running") {
		t.Fatalf("error = %v", err)
	}
	if phone.phase != phaseConnecting {
		t.Fatalf("the refusal changed the phase to %v", phone.phase)
	}
}
