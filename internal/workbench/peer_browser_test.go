package workbench

import (
	"errors"
	"slices"
	"testing"

	web "gcode/internal/browser"
	"github.com/egoist/mygo/ui"
)

func TestPeerBrowserMapsOnlyVisiblePixels(t *testing.T) {
	for _, test := range []struct {
		width, height, x, y, wantX, wantY float32
		inside                            bool
	}{
		{600, 600, 300, 225, .5, .25, true},
		{600, 600, 300, 149, 0, 0, false},
		{600, 600, 300, 451, 0, 0, false},
		{900, 300, 150, 0, 0, 0, true},
		{900, 300, 600, 225, .75, .75, true},
		{900, 300, 100, 100, 0, 0, false},
		{900, 300, 760, 100, 0, 0, false},
		{0, 300, 0, 0, 0, 0, false},
	} {
		point, _, _, ok := peerPagePoint(test.width, test.height, 1200, 600, test.x, test.y)
		if ok != test.inside || float32(point.X) != test.wantX || float32(point.Y) != test.wantY {
			t.Fatalf("point %+v => %v (%v, %v)", test, ok, point.X, point.Y)
		}
	}
}

func TestPeerBrowserSelectionAndRevision(t *testing.T) {
	one := web.Tab{ID: "one", Revision: 8, URL: "https://example.test/"}
	two := web.Tab{ID: "two", Revision: 9, URL: "https://example.test/next", Active: true}
	tabs := []web.Tab{one, two}
	if currentPeerTab(tabs, one.ID) != one || currentPeerTab(tabs, "missing") != two || currentPeerTab(nil, "missing") != (web.Tab{}) {
		t.Fatal("unexpected remote tab after switching the local workspace")
	}
	if !samePeerPage(one, one) {
		t.Fatal("unchanged page lost its frame")
	}
	for _, change := range []func(*web.Tab){
		func(t *web.Tab) { t.ID = "other" },
		func(t *web.Tab) { t.Revision++ },
		func(t *web.Tab) { t.URL += "#next" },
		func(t *web.Tab) { t.Loading = true },
		func(t *web.Tab) { t.Error = "failed" },
	} {
		tab := one
		change(&tab)
		if samePeerPage(one, tab) || samePeerPage(tab, one) {
			t.Fatalf("accepted stale picture after %+v", tab)
		}
	}
	s := linkWorkspace(t)
	if s.CanViewHostBrowser("root") || s.OpenHostBrowser("root", "https://example.test/") == nil || s.TabCount() != 0 {
		t.Fatal("a local workspace displayed a remote browser")
	}
}

func TestPeerBrowserFailedWriteKeepsDraftUntilNavigation(t *testing.T) {
	tab := web.Tab{ID: "one", Revision: 4, URL: "https://example.test/"}
	v := &peerBrowser{current: ui.NewSignal(tab), text: ui.NewSignal("new draft"), fresh: ui.NewSignal(true), address: ui.NewSignal(tab.URL), tabs: ui.NewSignalFunc([]web.Tab{tab}, slices.Equal[[]web.Tab]), problem: ui.NewSignal(""), image: ui.NewSignal[*ui.Bitmap](nil)}
	v.failed(errors.New("busy"))
	if v.fresh.Peek() || v.text.Peek() != "new draft" {
		t.Fatal("failure discarded text or kept stale frame enabled")
	}
	v.selectPage(tab)
	if v.text.Peek() != "new draft" {
		t.Fatal("same page discarded draft")
	}
	tab.Revision++
	v.selectPage(tab)
	if v.text.Peek() != "" {
		t.Fatal("draft leaked to new page")
	}
}
