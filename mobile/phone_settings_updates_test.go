package main

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
	"gcode/internal/mobileupdate"
)

func TestPhoneAboutChecksForUpdates(t *testing.T) {
	const installer = phoneReleases + "/download/v0.0.11-beta/gcode-0.0.11-beta-arm64.apk"
	const notes = phoneReleases + "/tag/v0.0.11-beta"
	for themeName, theme := range appearances() {
		for _, language := range []string{i18n.Chinese, i18n.English} {
			for _, width := range []int{320, 600} {
				t.Run(fmt.Sprintf("%s/%s/%d", themeName, language, width), func(t *testing.T) {
					a := newApp()
					a.screen, a.language = screenSettings, language
					started, finish := make(chan struct{}, 1), make(chan struct{})
					pending := make(chan func(), 1)
					downloaded := make(chan string, 2)
					install := make(chan string, 2)
					a.phone.updates = phoneUpdateUI{
						lifetime: t.Context(), dispatch: func(fn func()) { pending <- fn },
						download: func(_ context.Context, address, version string) error {
							downloaded <- address + "#" + version
							return nil
						},
						install: func(_ context.Context, version string) error {
							install <- version
							return mobileupdate.ErrInstallPermission
						},
						check: func(ctx context.Context) (phoneUpdateRelease, error) {
							started <- struct{}{}
							select {
							case <-finish:
								return phoneUpdateRelease{"0.0.11-beta", notes, installer}, nil
							case <-ctx.Done():
								return phoneUpdateRelease{}, ctx.Err()
							}
						},
					}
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
					if err := tt.Click(checkLabel); err != nil {
						t.Fatal(err)
					}
					select {
					case <-started:
					case <-time.After(3 * time.Second):
						t.Fatal("update check did not start")
					}
					text := updater.LocalizedStrings(language)
					if _, ok := tt.AccessByRole(ui.RoleStatus, text.Checking); !ok {
						t.Fatalf("checking indicator should have an accessible status label: %v", tt.Texts())
					}
					box := button.Bounds
					tt.ClickAt(ui.Point{X: box.X + box.W/2, Y: box.Y + box.H/2})
					close(finish)
					select {
					case apply := <-pending:
						apply()
					case <-time.After(3 * time.Second):
						t.Fatal("update result did not reach the UI")
					}
					tt.Frame()
					if !tt.HasText(fmt.Sprintf(text.Available, "GCode")) || !tt.HasText("0.0.11-beta") {
						t.Fatalf("missing update version or status: %v", tt.Texts())
					}
					select {
					case <-started:
						t.Fatal("second click started a check while the control was disabled")
					default:
					}
					if err := tt.Click(a.t("Download")); err != nil {
						t.Fatal(err)
					}
					for _, label := range []string{a.t("Download"), a.t("Install update")} {
						if label == a.t("Install update") {
							if err := tt.Click(label); err != nil {
								t.Fatal(err)
							}
						}
						select {
						case apply := <-pending:
							apply()
						case <-time.After(3 * time.Second):
							t.Fatal("installer result did not reach the UI")
						}
						if got := <-install; got != "0.0.11-beta" {
							t.Fatalf("install version = %q", got)
						}
						tt.Frame()
						if !tt.HasText(a.t("Allow GCode to install apps, then try again.")) {
							t.Fatal("missing installation permission feedback")
						}
					}
					if len(tt.OpenedURLs()) != 0 || len(downloaded) != 1 || <-downloaded != installer+"#0.0.11-beta" {
						t.Fatal("installation retry must reuse the downloaded APK without opening a browser")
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
				a.phone.updates.check = func(context.Context) (phoneUpdateRelease, error) { return tc.release, tc.err }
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
