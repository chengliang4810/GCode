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

	"gcode/internal/mobileupdate"
)

type phoneUpdateUI struct {
	current     string
	downloadErr error
	installErr  error
	working     bool
	ready       bool
	dispatch    func(func())
	lifetime    context.Context
	checking    bool
	checked     bool
	release     phoneUpdateRelease
	err         error
	revision    *ui.Signal[uint64]
}

func (a *app) initPhoneUpdateCheck() {
	current := mygo.App.Version()
	if mygo.IsDev() || current == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.win.OnClosed(cancel)
	a.phone.updates = phoneUpdateUI{current: current, lifetime: ctx, dispatch: a.win.Update}
}

func (u *phoneUpdateUI) viewUpdates() *ui.Signal[uint64] {
	if u.revision == nil {
		u.revision = ui.NewSignal(uint64(0))
	}
	return u.revision
}

func (u *phoneUpdateUI) refreshView() {
	if u.revision != nil {
		u.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (u *phoneUpdateUI) startDownload() {
	if u.working || u.checking || u.release.downloadURL == "" {
		return
	}
	u.working = true
	u.downloadErr, u.installErr = nil, nil
	u.refreshView()
	release, ready := u.release, u.ready
	lifetime, dispatch := u.lifetime, u.dispatch
	go func() {
		var downloadErr, installErr error
		if !ready {
			ctx, cancel := context.WithTimeout(lifetime, 8*time.Minute)
			downloadErr = mobileupdate.Download(ctx, release.downloadURL, release.version)
			cancel()
			ready = downloadErr == nil
		}
		if ready && lifetime.Err() == nil {
			installErr = mobileupdate.Install(lifetime, release.version)
			if errors.Is(installErr, mobileupdate.ErrInvalidAPK) {
				ready = false
			}
		}
		if lifetime.Err() != nil {
			return
		}
		dispatch(func() {
			if lifetime.Err() != nil {
				return
			}
			u.working, u.ready = false, ready
			u.downloadErr, u.installErr = downloadErr, installErr
			u.refreshView()
		})
	}()
}

func (u *phoneUpdateUI) start() {
	if u.checking || u.working {
		return
	}
	u.release, u.err = phoneUpdateRelease{}, nil
	u.ready, u.downloadErr, u.installErr = false, nil, nil
	u.checked = true
	defer u.refreshView()
	if u.current == "" {
		return
	}
	u.checking = true
	current, dispatch, lifetime := u.current, u.dispatch, u.lifetime
	go func() {
		ctx, cancel := context.WithTimeout(lifetime, 40*time.Second)
		defer cancel()
		release, err := checkPhoneRelease(ctx, current)
		if lifetime.Err() != nil {
			return
		}
		dispatch(func() {
			if lifetime.Err() == nil {
				u.checking, u.release, u.err = false, release, err
				u.refreshView()
			}
		})
	}()
}

func (a *app) phoneUpdateRows(k tokens) {
	ui.DynamicOn(a.phone.updates.viewUpdates().Get, func(uint64) { a.phoneUpdateStatus(k) })
}

func (a *app) phoneUpdateStatus(k tokens) {
	c := ui.Current()
	u := &a.phone.updates
	cardRow(k, cardRowOptions{
		Glyph: icon("tag"), Label: a.t("Check for updates…"), Disabled: u.checking || u.working, OnClick: u.start,
	})
	if !u.checked {
		return
	}

	text := updater.LocalizedStrings(a.language)
	role := ui.RoleStatus
	var message string
	var progress statusIndicator
	switch {
	case u.checking:
		progress = statusIndicator{text.Checking, statusPending}
	case u.working && u.ready:
		progress = statusIndicator{a.t("Opening installer…"), statusPending}
	case u.working:
		progress = statusIndicator{a.t("Downloading…"), statusPending}
	case u.downloadErr != nil:
		message, role = a.t("Could not download or verify the update. Try again."), ui.RoleAlert
	case errors.Is(u.installErr, mobileupdate.ErrInstallPermission):
		message, role = a.t("Allow GCode to install apps, then try again."), ui.RoleAlert
	case u.installErr != nil:
		message, role = a.t("Could not open the installer. Try again."), ui.RoleAlert
	case u.ready:
		message = a.t("Update downloaded.")
	case u.current == "":
		message = text.DevelopmentBuild
	case u.err != nil:
		message, role = text.CheckError, ui.RoleAlert
	case u.release.version == "":
		message = text.UpToDate
	case u.release.downloadURL == "":
		message = text.Unavailable
	default:
		message = fmt.Sprintf(text.Available, "GCode")
	}
	switch {
	case progress.label != "":
		cardStatus(k, progress)
	case role == ui.RoleAlert:
		cardError(k, message)
	default:
		cardNote(k, message, k.Muted).Role(role).Label(message)
	}

	release := u.release
	if release.downloadURL != "" {
		label := a.t("Download")
		if u.ready {
			label = a.t("Install update")
		}
		cardDivider(k)
		cardRow(k, cardRowOptions{
			Label: label, Chevron: true, Disabled: u.working, OnClick: u.startDownload,
		})
	}
	if release.notesURL != "" {
		cardDivider(k)
		cardRow(k, cardRowOptions{
			Label: strings.TrimRight(text.ReleaseNotes, ":："), Value: release.version, Chevron: true,
			OnClick: func() { c.OpenURL(release.notesURL) },
		})
	}
}
