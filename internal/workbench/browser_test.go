package workbench

import (
	"testing"

	"gcode/internal/design"

	"github.com/egoist/mygo/ui"
)

func TestBrowserAddressFollowsPageAndPreservesDraft(t *testing.T) {
	s := linkWorkspace(t)
	const initial = "http://localhost:3333/"
	s.OpenBrowser(initial)
	b := s.browsers[s.tabs[s.active].id]

	b.syncPageURL(initial + "#alerts")
	if b.address != initial+"#alerts" || b.data.URL != b.address {
		t.Fatalf("address=%q current page=%q", b.address, b.data.URL)
	}

	const draft = "localhost:3333/#/settings"
	b.address = draft
	b.syncPageURL(initial + "#history")
	if b.address != draft || b.data.URL != initial+"#history" {
		t.Fatalf("address=%q current page=%q", b.address, b.data.URL)
	}
}

func TestBrowserMobileToggleAndAddressFitNarrowPane(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := linkWorkspace(t)
			s.snapshot.Settings.Appearance.Mode = mode
			s.OpenBrowser("http://localhost:3333/#/sensor-alarm")
			id := s.tabs[s.active].id
			tt := ui.NewTester(func(c *ui.Context) {
				c.SetTheme(s.palette().UI())
				ui.Column(c).Fill().Children(func() { s.browserView(c, id) })
			}, int(design.RightMin), 440)

			address, found := tt.Find("Website address")
			if !found || address.W < 120 || address.X+address.W > design.RightMin {
				t.Fatalf("address field is clipped: %+v", address)
			}
			for _, label := range []string{"iPhone SE · 375 × 667", "iPad Air 11″ · 820 × 1180", "Desktop viewport"} {
				if err := tt.Click("Device viewport"); err != nil {
					t.Fatal(err)
				}
				if err := tt.ChooseMenuItem(label); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
