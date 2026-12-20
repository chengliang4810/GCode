package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
	"gcode/internal/mobileupdate"
)

func TestPhoneAboutChecksForUpdates(t *testing.T) {
	release, err := readPhoneRelease(strings.NewReader(`{"tag_name":"v0.0.11-beta","assets":[{"name":"gcode-0.0.11-beta.apk"}]}`), "0.0.10-beta", "android", "arm64")
	if err != nil || release.downloadURL == "" {
		t.Fatalf("expected installable release: %v %v", release, err)
	}
	for themeName, theme := range appearances() {
		for _, language := range []string{i18n.Chinese, i18n.English} {
			for _, width := range []int{320, 600} {
				t.Run(fmt.Sprintf("%s/%s/%d", themeName, language, width), func(t *testing.T) {
					a := newApp()
					a.screen, a.language = screenSettings, language
					u := &a.phone.updates
					u.current = "0.0.10-beta"
					tt := ui.NewTester(func() {
						c := ui.Current()
						c.SetTheme(theme)
						a.view()
					}, float32(width), 800)
					if err := tt.Click(a.t("About this app")); err != nil {
						t.Fatal(err)
					}
					checkLabel := a.t("Check for updates…")
					button, found := tt.AccessByRole(ui.RoleButton, checkLabel)
					if !found || button.Bounds.X < 0 || button.Bounds.X+button.Bounds.W > float32(width) {
						t.Fatalf("update button overflows or is missing: %+v", button)
					}
					if a.phone.updates.checked {
						t.Fatal("opening About started an update check")
					}
					u.checked, u.checking = true, true
					u.refreshView()
					tt.Frame()
					text := updater.LocalizedStrings(language)
					if _, ok := tt.AccessByRole(ui.RoleStatus, text.Checking); !ok {
						t.Fatalf("checking indicator should have an accessible status label: %v", tt.Texts())
					}
					box := button.Bounds
					tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
					if !u.checking {
						t.Fatal("checking button should be disabled")
					}
					u.release, u.checking = release, false
					u.refreshView()
					tt.Frame()
					if !tt.HasText(fmt.Sprintf(text.Available, "GCode")) || !tt.HasText("0.0.11-beta") {
						t.Fatalf("missing update version or status: %v", tt.Texts())
					}
					if !tt.HasText(a.t("Download")) {
						t.Fatalf("missing download action: %v", tt.Texts())
					}
					u.working = true
					u.refreshView()
					tt.Frame()
					if _, ok := tt.AccessByRole(ui.RoleStatus, a.t("Downloading…")); !ok {
						t.Fatal("missing download progress")
					}
					u.working, u.ready, u.installErr = false, true, mobileupdate.ErrInstallPermission
					u.refreshView()
					tt.Frame()
					if !tt.HasText(a.t("Allow GCode to install apps, then try again.")) || !tt.HasText(a.t("Install update")) || tt.HasText(a.t("Download")) {
						t.Fatalf("missing retry after permission denial: %v", tt.Texts())
					}
					if err := tt.Click(strings.TrimRight(text.ReleaseNotes, ":：")); err != nil {
						t.Fatal(err)
					}
					if urls := tt.OpenedURLs(); len(urls) != 1 || urls[0] != release.notesURL {
						t.Fatalf("notes = %v", urls)
					}

				})
			}
		}
	}
}

func TestPhoneAboutUpdateFeedback(t *testing.T) {
	text := updater.LocalizedStrings(i18n.Chinese)
	for _, tc := range []struct {
		name, message string
		release       phoneUpdateRelease
		err           error
		dev           bool
	}{
		{name: "current", message: text.UpToDate},
		{name: "no mobile artifact", message: text.Unavailable, release: phoneUpdateRelease{"0.0.11-beta", phoneReleases + "/tag/v0.0.11-beta", ""}},
		{name: "failed", message: text.CheckError, err: errors.New("offline")},
		{name: "development", message: text.DevelopmentBuild, dev: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newApp()
			a.screen, a.language = screenSettings, i18n.Chinese
			a.showPanel(panelAbout)
			if !tc.dev {
				a.phone.updates.current = "0.0.10-beta"
				a.phone.updates.checked, a.phone.updates.release, a.phone.updates.err = true, tc.release, tc.err
			}
			tt := build(t, a)
			if tc.dev {
				if err := tt.Click(a.t("Check for updates…")); err != nil {
					t.Fatal(err)
				}
			}
			if !tt.HasText(tc.message) || tt.HasText(a.t("Download")) {
				t.Fatalf("expected %q with no download action: %v", tc.message, tt.Texts())
			}
		})
	}
}
