package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"gcode/internal/githubaccess"
	"gcode/internal/mobileupdate"
)

type phoneUpdateUI struct {
	download    func(context.Context, string, string) error
	install     func(context.Context, string) error
	downloadErr error
	installErr  error
	working     bool
	ready       bool
	check       func(context.Context) (phoneUpdateRelease, error)
	dispatch    func(func())
	lifetime    context.Context
	checking    bool
	checked     bool
	release     phoneUpdateRelease
	err         error
}

func (a *app) initPhoneUpdateCheck(platform, arch string) {
	current := mygo.App.Version()
	if mygo.IsDev() || current == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.win.OnClosed(cancel)
	a.phone.updates = phoneUpdateUI{
		lifetime: ctx, dispatch: a.win.Update,
		check: func(ctx context.Context) (phoneUpdateRelease, error) {
			return checkPhoneRelease(ctx, githubaccess.Download, current, platform, arch)
		},
	}
	if platform == "android" {
		a.phone.updates.download = mobileupdate.Download
		a.phone.updates.install = mobileupdate.Install
	}
}

func (u *phoneUpdateUI) startDownload() {
	if u.working || u.checking || u.release.downloadURL == "" || u.download == nil || u.install == nil {
		return
	}
	u.working = true
	u.downloadErr, u.installErr = nil, nil
	release, ready := u.release, u.ready
	download, install, lifetime, dispatch := u.download, u.install, u.lifetime, u.dispatch
	go func() {
		var downloadErr, installErr error
		if !ready {
			ctx, cancel := context.WithTimeout(lifetime, 8*time.Minute)
			downloadErr = download(ctx, release.downloadURL, release.version)
			cancel()
			ready = downloadErr == nil
		}
		if ready && lifetime.Err() == nil {
			installErr = install(lifetime, release.version)
			if errors.Is(installErr, mobileupdate.ErrInvalidAPK) {
				ready = false
			}
		}
		if lifetime.Err() == nil {
			dispatch(func() {
				if lifetime.Err() == nil {
					u.working, u.ready = false, ready
					u.downloadErr, u.installErr = downloadErr, installErr
				}
			})
		}
	}()
}

func (u *phoneUpdateUI) start() {
	if u.checking || u.working {
		return
	}
	u.release, u.err = phoneUpdateRelease{}, nil
	u.ready, u.downloadErr, u.installErr = false, nil, nil
	u.checked = true
	if u.check == nil {
		return
	}
	u.checking = true
	check, dispatch, lifetime := u.check, u.dispatch, u.lifetime
	go func() {
		ctx, cancel := context.WithTimeout(lifetime, 40*time.Second)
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
		Glyph: icon("tag"), Label: a.t("Check for updates…"), Disabled: u.checking || u.working, OnClick: u.start,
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
	case u.working && u.ready:
		message = a.t("Opening installer…")
	case u.working:
		message = a.t("Downloading…")
	case u.downloadErr != nil:
		message, role, tone = a.t("Could not download or verify the update. Try again."), ui.RoleAlert, k.Danger
	case errors.Is(u.installErr, mobileupdate.ErrInstallPermission):
		message, role, tone = a.t("Allow GCode to install apps, then try again."), ui.RoleAlert, k.Danger
	case u.installErr != nil:
		message, role, tone = a.t("Could not open the installer. Try again."), ui.RoleAlert, k.Danger
	case u.ready:
		message = a.t("Update downloaded.")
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
	if release.downloadURL != "" && u.download != nil {
		label := a.t("Download")
		if u.ready {
			label = a.t("Install update")
		}
		cardDivider(c, k)
		cardRow(c.Key("download-update"), k, cardRowOptions{
			Label: label, Chevron: true, Disabled: u.working, OnClick: u.startDownload,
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
