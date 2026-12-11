package workbench

import (
	"testing"

	"gcode/internal/design"

	"github.com/egoist/mygo/style"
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

func TestBrowserInvalidAddressDoesNotReplaceAnOpenPage(t *testing.T) {
	s := linkWorkspace(t)
	const page = "http://localhost:3333/"
	s.OpenBrowser(page)
	id := s.tabs[s.active].id
	b := s.browsers[id]
	b.address = "file:///unsupported"
	s.navigateBrowser(b)
	if b.addressError == "" || b.data.Error != "" || b.data.URL != page {
		t.Fatalf("invalid URL replaced the open page: field=%q page=%+v", b.addressError, b.data)
	}
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.SetTheme(s.palette().UI())
		ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
	}, int(design.RightMin), 440)
	field, ok := tt.AccessByRole(ui.RoleTextField, "Website address")
	if !ok || !field.Invalid || field.Description != b.addressError {
		t.Fatalf("invalid address is not exposed through its input: %+v", field)
	}
	if _, ok := tt.AccessByRole(ui.RoleAlert, b.addressError); !ok {
		t.Fatal("the browser does not show the invalid-address error")
	}
	if err := tt.Click("Website address"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type(page + "#corrected")
	if b.addressError != "" || b.data.URL != page {
		t.Fatalf("editing the address should clear its error and preserve the open page: %q / %q", b.addressError, b.data.URL)
	}
	tt.Key(0, ui.KeyEnter)
	if b.data.URL != page+"#corrected" || b.data.Error != "" {
		t.Fatalf("corrected address did not open: %+v", b.data)
	}
}

func TestBrowserMobileToggleAndAddressFitNarrowPane(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			s := linkWorkspace(t)
			s.snapshot.Settings.Appearance.Mode = mode
			s.OpenBrowser("http://localhost:3333/#/sensor-alarm")
			id := s.tabs[s.active].id
			tt := ui.NewTester(func() {
				c := ui.Current()
				c.SetTheme(s.palette().UI())
				ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.browserView(id) })
			}, int(design.RightMin), 440)

			address, found := tt.Find("Website address")
			if !found || address.W < 120 || address.X+address.W > design.RightMin {
				t.Fatalf("address field is clipped: %+v", address)
			}
			for _, label := range []string{"iPhone SE (375 × 667)", "iPad Air 11″ (820 × 1180)", "Desktop viewport"} {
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
