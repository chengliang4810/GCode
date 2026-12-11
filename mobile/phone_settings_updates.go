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
	revision    *ui.Signal[uint64]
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
	if u.working || u.checking || u.release.downloadURL == "" || u.download == nil || u.install == nil {
		return
	}
	u.working = true
	u.downloadErr, u.installErr = nil, nil
	u.refreshView()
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
					u.refreshView()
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
	defer u.refreshView()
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
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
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
	case u.check == nil:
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
		// TODO(mygo 1.0): cardStatus no longer takes a context: give the key to the element it makes with .Key
		cardStatus(k, progress)
	case role == ui.RoleAlert:
		// TODO(mygo 1.0): cardError no longer takes a context: give the key to the element it makes with .Key
		cardError(k, message)
	default:
		// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
		cardNote(k, message, k.Muted).Role(role).Label(message)
	}

	release := u.release
	if release.downloadURL != "" && u.download != nil {
		label := a.t("Download")
		if u.ready {
			label = a.t("Install update")
		}
		cardDivider(k)
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: label, Chevron: true, Disabled: u.working, OnClick: u.startDownload,
		})
	}
	if release.notesURL != "" {
		cardDivider(k)
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Label: strings.TrimRight(text.ReleaseNotes, ":："), Value: release.version, Chevron: true,
			OnClick: func() { c.OpenURL(release.notesURL) },
		})
	}
}
