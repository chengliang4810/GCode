package remote

import (
	"errors"
	"math"
	"slices"
	"testing"

	"gcode/internal/browser"
)

func TestBrowserPeerTabs(t *testing.T) {
	tabs, err := decodeBrowserTabs([]byte(`[]`))
	if err != nil || tabs == nil || len(tabs) != 0 {
		t.Fatalf("empty list: %v, %v", tabs, err)
	}
	tabs, err = decodeBrowserTabs([]byte(`[
		{"id":"b","revision":18446744073709551615,"active":true,"pinned":true,"title":"页面"},
		{"id":"a","revision":2,"automated":true,"paused":true,"canGoBack":true}
	]`))
	want := []browser.Tab{
		{ID: "b", Revision: math.MaxUint64, Active: true, Pinned: true, Title: "页面"},
		{ID: "a", Revision: 2, Automated: true, Paused: true, CanGoBack: true},
	}
	if err != nil || !slices.Equal(tabs, want) {
		t.Fatalf("tabs: %+v, %v", tabs, err)
	}
	for _, tc := range []struct{ name, raw string }{
		{"null", `null`},
		{"not a list", `{}`},
		{"invalid id", `[{"id":"a b","revision":1}]`},
		{"missing version", `[{"id":"a"}]`},
		{"zero version", `[{"id":"a","revision":0}]`},
		{"duplicate id", `[{"id":"a","revision":1},{"id":"a","revision":2}]`},
		{"invalid second tab", `[{"id":"a","revision":1},null]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeBrowserTabs([]byte(tc.raw))
			if got != nil || err == nil || errors.Is(err, ErrBrowserOutcomeUnknown) {
				t.Fatalf("invalid list: %+v, %v", got, err)
			}
		})
	}
}

func TestBrowserPeerInputRoundTrip(t *testing.T) {
	for _, in := range []browser.Input{
		{Revision: math.MaxUint64, Kind: "click"},
		{Revision: 2, Kind: "scroll", Y: 1, DX: -0.25},
		{Revision: 3, Kind: "type", Text: " 测试 <a>🙂 "},
		{Revision: 4, Kind: "key", Key: "Enter"},
	} {
		t.Run(in.Kind, func(t *testing.T) {
			data, err := encodeBrowserInput(in)
			if err != nil {
				t.Fatal(err)
			}
			got, err := decodeBrowserInput(data)
			if err != nil || got != in {
				t.Fatalf("input %s: %+v, %v", data, got, err)
			}
		})
	}
}

func TestBrowserPeerWriteResult(t *testing.T) {
	const reply = `{"id":"t","revision":9007199254740993,"active":true}`
	want := browser.Tab{ID: "t", Revision: 9007199254740993, Active: true}
	for _, req := range []browserRequest{
		{Action: "open"},
		{Action: string(browser.Select), TabID: "t"},
		{Action: "input", TabID: "t"},
	} {
		got, err := req.decodeTab([]byte(reply))
		if err != nil || got != want {
			t.Fatalf("%s: %+v, %v", req.Action, got, err)
		}
	}
	closeTab := browserRequest{Action: string(browser.Close), TabID: "t"}
	if got, err := closeTab.decodeTab([]byte("{}\n")); err != nil || got != (browser.Tab{}) {
		t.Fatalf("close: %+v, %v", got, err)
	}
	for _, tc := range []struct{ name, action, id, raw string }{
		{"truncated", "input", "t", `{"id":"t"`},
		{"wrong target", "open", "other", reply},
		{"invalid new id", "open", "", `{"id":"bad id","revision":1}`},
		{"zero version", "select", "t", `{"id":"t","revision":0}`},
		{"missing tab", "reload", "t", `{}`},
		{"invalid close", "close", "t", reply},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := browserRequest{Action: tc.action, TabID: tc.id}
			got, err := req.decodeTab([]byte(tc.raw))
			if got != (browser.Tab{}) || !errors.Is(err, ErrBrowserOutcomeUnknown) {
				t.Fatalf("write result: %+v, %v", got, err)
			}
		})
	}
}

func TestBrowserPeerRequestBoundary(t *testing.T) {
	var peer browser.Peer = openTestClient(t, openTestHost(t))
	ctx := t.Context()
	if _, err := peer.ListBrowserTabs(ctx, "s"); !errors.Is(err, ErrScope) {
		t.Fatalf("list without grant: %v", err)
	}
	if _, err := peer.OpenBrowserTab(ctx, "s", "", "https://example.org/"); !errors.Is(err, ErrScope) {
		t.Fatalf("open without grant: %v", err)
	}
	for _, action := range []browser.Navigation{browser.Select, browser.Close, browser.Reload} {
		if _, err := peer.ControlBrowserTab(ctx, "s", "t", action); !errors.Is(err, ErrScope) {
			t.Fatalf("%s without grant: %v", action, err)
		}
	}
	click := browser.Input{Kind: "click", Revision: 1}
	if _, err := peer.SendBrowserInput(ctx, "s", "t", click); !errors.Is(err, ErrScope) {
		t.Fatalf("click without grant: %v", err)
	}
	if _, err := peer.ControlBrowserTab(ctx, "s", "t", "ticket"); !errors.Is(err, errBrowserRequest) {
		t.Fatalf("invalid navigation: %v", err)
	}
	for _, tc := range []struct {
		name string
		in   browser.Input
	}{
		{"selector", browser.Input{Revision: 1, Kind: "click", Selector: "#save"}},
		{"press enter", browser.Input{Revision: 1, Kind: "type", Text: "a", PressEnter: true}},
		{"no version", browser.Input{Kind: "click"}},
		{"nonfinite", browser.Input{Revision: 1, Kind: "click", X: math.NaN()}},
		{"outside viewport", browser.Input{Revision: 1, Kind: "click", Y: 1.1}},
		{"mixed fields", browser.Input{Revision: 1, Kind: "key", Key: "Enter", X: 1}},
		{"empty scroll", browser.Input{Revision: 1, Kind: "scroll"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := peer.SendBrowserInput(t.Context(), "s", "t", tc.in); !errors.Is(err, errBrowserRequest) {
				t.Fatalf("invalid input: %v", err)
			}
		})
	}
}
