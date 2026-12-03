package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"
)

type phoneUpdateUI struct {
	check    func(context.Context) (phoneUpdateRelease, error)
	dispatch func(func())
	lifetime context.Context
	checking bool
	checked  bool
	release  phoneUpdateRelease
	err      error
}

func (a *app) initPhoneUpdateCheck(platform, arch string) {
	current := mygo.App.Version()
	if mygo.IsDev() || current == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.win.OnClosed(cancel)
	client := &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	a.phone.updates = phoneUpdateUI{
		lifetime: ctx, dispatch: a.win.Update,
		check: func(ctx context.Context) (phoneUpdateRelease, error) {
			return checkPhoneRelease(ctx, client, current, platform, arch)
		},
	}
}

func (u *phoneUpdateUI) start() {
	if u.checking {
		return
	}
	u.release, u.err = phoneUpdateRelease{}, nil
	u.checked = true
	if u.check == nil {
		return
	}
	u.checking = true
	check, dispatch, lifetime := u.check, u.dispatch, u.lifetime
	go func() {
		ctx, cancel := context.WithTimeout(lifetime, 15*time.Second)
		defer cancel()
		release, err := check(ctx)
		if lifetime.Err() != nil {
			return
		}
		dispatch(func() {
			if lifetime.Err() == nil {
				u.checking, u.release, u.err = false, release, err
			}
		})
	}()
}

func (a *app) phoneUpdateRows(c *ui.Context, k tokens) {
	u := &a.phone.updates
	cardRow(c.Key("check-for-updates"), k, cardRowOptions{
		Glyph: icon("tag"), Label: a.t("Check for updates…"), Disabled: u.checking, OnClick: u.start,
	})
	if !u.checked {
		return
	}

	text := updater.LocalizedStrings(a.language)
	role, tone := ui.RoleStatus, k.Muted
	var message string
	switch {
	case u.checking:
		message = text.Checking
	case u.check == nil:
		message = text.DevelopmentBuild
	case u.err != nil:
		message, role, tone = text.CheckError, ui.RoleAlert, k.Danger
	case u.release.version == "":
		message = text.UpToDate
	case u.release.downloadURL == "":
		message = text.Unavailable
	default:
		message = fmt.Sprintf(text.Available, "GCode")
	}
	cardNote(c.Key("update-status"), k, message, tone).Role(role).Label(message)

	services, release := c.Services(), u.release
	if release.downloadURL != "" {
		cardDivider(c, k)
		cardRow(c.Key("download-update"), k, cardRowOptions{
			Label: a.t("Download"), Chevron: true,
			OnClick: func() { services.OpenURL(release.downloadURL) },
		})
	}
	if release.notesURL != "" {
		cardDivider(c, k)
		cardRow(c.Key("update-release-notes"), k, cardRowOptions{
			Label: strings.TrimRight(text.ReleaseNotes, ":："), Value: release.version, Chevron: true,
			OnClick: func() { services.OpenURL(release.notesURL) },
		})
	}
}
