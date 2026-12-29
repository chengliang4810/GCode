package desktop

import (
	"errors"
	"image"
	"image/draw"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/designsystem"
	"gcode/internal/pairinvite"
)

const pairingQRSize = 224

type invitationView struct {
	invitation pairinvite.Invitation
	bitmap     *ui.Bitmap
	busy       bool
	err        string
}

func (s *sidebarState) pairingVisibility() *ui.Signal[bool] {
	if s.mobileOpen == nil {
		s.mobileOpen = ui.NewSignal(false)
	}
	return s.mobileOpen
}

func (s *sidebarState) invitation() *ui.Signal[invitationView] {
	if s.pairing == nil {
		s.pairing = ui.NewSignal(invitationView{})
	}
	return s.pairing
}

func (a *App) openLocalPairing() {
	a.sidebarUI.pairingVisibility().Set(true)
	a.hidePairingCode()
	if status := a.sharingStatus().Peek(); status.enabled && !status.pending &&
		(a.localSharing == nil || len(a.sharingForm.devices.items.Peek()) == 0) {
		a.refreshLocalInvitation()
	}
}

func (a *App) hidePairingCode() {
	a.sidebarUI.pairingVersion++
	a.sidebarUI.invitation().Set(invitationView{})
}

func (a *App) refreshLocalInvitation() {
	view := a.sidebarUI.invitation()
	if a.issuePairingInvitation == nil || view.Peek().busy {
		return
	}
	view.Set(invitationView{busy: true})
	a.sidebarUI.pairingVersion++
	version := a.sidebarUI.pairingVersion
	issue := a.issuePairingInvitation
	a.backgroundTask(func() func() {
		invite, err := issue()
		var bitmap *ui.Bitmap
		if err == nil {
			var matrix [][]bool
			matrix, err = pairinvite.QR(invite.Link)
			if err == nil {
				// Center whole-pixel modules in the display bitmap.
				code := image.NewGray(image.Rect(0, 0, pairingQRSize, pairingQRSize))
				draw.Draw(code, code.Bounds(), image.White, image.Point{}, draw.Src)
				moduleSize := pairingQRSize / len(matrix)
				offset := (pairingQRSize - len(matrix)*moduleSize) / 2
				for y, row := range matrix {
					for x, dark := range row {
						if dark {
							left, top := offset+x*moduleSize, offset+y*moduleSize
							bounds := image.Rect(left, top, left+moduleSize, top+moduleSize)
							draw.Draw(code, bounds, image.Black, image.Point{}, draw.Src)
						}
					}
				}
				bitmap = ui.NewBitmap(code).Pixelated()
			}
		}
		return func() {
			if version != a.sidebarUI.pairingVersion {
				return
			}
			if err != nil {
				message := err.Error()
				if errors.Is(err, pairinvite.ErrDisabled) {
					message = "Remote access is disabled for this device."
				}
				view.Set(invitationView{err: message})
				return
			}
			view.Set(invitationView{invitation: invite, bitmap: bitmap})
		}
	})
}

func (a *App) sharingControls(status sharingStatus, settings bool) {
	key := "pairing"
	if settings {
		key = "settings-local"
	}
	if a.localSharing != nil {
		a.settingsRow("Allow other devices to connect", "", func() {
			if status.enabled && !status.pending && a.issuePairingInvitation != nil {
				if settings {
					a.pairingButton("settings-local-pairing")
				} else {
					ui.Show(func() bool { return a.sidebarUI.invitation().Get() == (invitationView{}) }, func() {
						a.pairingButton("pairing-show-code")
					})
				}
			}
			iconButton("settings", tr("Advanced settings")).Key(key + "-configure-sharing").Disabled(status.pending).OnClick(a.editLocalSharing)
			enabled := status.enabled
			a.controlSwitch(&enabled, tr("Allow other devices to connect"), status.pending, a.toggleSharing).Key(key + "-switch")
		})
	}
	if status.failure != "" {
		inlineError(a.palette, key+"-toggle-error", status.failure, 72)
	}
	if settings && status.enabled && !status.pending && a.localSharing == nil {
		a.pairingButton("settings-local-pairing")
	}
}

func (a *App) pairingButton(key string) {
	buttonWithIcon(tr("Pair new device"), "add-circle", designsystem.ButtonPlain).
		Key(key).Tooltip(tr("Show pairing QR code")).OnClick(func() {
		a.sidebarUI.pairingVisibility().Set(true)
		a.refreshLocalInvitation()
	})
}

func (a *App) sidebarMobileDialog() {
	clipboard := ui.Current()
	visible := a.sidebarUI.pairingVisibility()
	invitation := a.sidebarUI.invitation()
	state := a.sharingStatus()
	a.drawSettingsDialogContent("sidebar-mobile-dialog", func() string { return tr("Remote access") }, visible, 600,
		func() bool { return state.Get().pending }, nil, func() {
			ui.DynamicOn(state.Get, func(status sharingStatus) {
				if a.localSharing != nil {
					a.settingsCard(func() { a.sharingControls(status, false) })
				}
				if !status.enabled || status.pending || a.issuePairingInvitation == nil {
					return
				}
				ui.DynamicOn(invitation.Get, func(view invitationView) {
					if view == (invitationView{}) {
						return
					}
					ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
						if view.busy {
							ui.Text(tr("Generating pairing invitation…"))
							return
						}
						if view.err != "" {
							inlineError(a.palette, "pairing-failure", tr(view.err), 72)
						}
						if view.bitmap != nil {
							ui.Text(tr("Scan with GCode on your phone"))
							ui.Image(view.bitmap).Key("pairing-qr").Style(s.Width(pairingQRSize), s.Height(pairingQRSize)).Label(tr("Pairing QR code"))
							ui.Text(view.invitation.Name)
							mode := "HTTPS direct connection"
							if strings.HasPrefix(view.invitation.Address, "ws") {
								mode = "Relay connection"
							}
							ui.Text(tr(mode) + "  " + tr("Expires at") + " " + view.invitation.ExpiresAt.Local().Format(time.TimeOnly)).Style(s.TextColor(s.Palette.TextMuted))
						}
						ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
							if view.bitmap != nil {
								textButton(tr("Copy pairing link")).Key("copy-pairing-link").Disabled(!time.Now().Before(view.invitation.ExpiresAt)).OnClick(func() {
									if time.Now().Before(view.invitation.ExpiresAt) {
										clipboard.WriteClipboard(view.invitation.Link)
									}
								})
							}
							iconButton("refresh", tr("Refresh pairing invitation")).Key("refresh-pairing-invite").OnClick(a.refreshLocalInvitation)
							if a.localSharing != nil {
								iconButton("close", tr("Hide pairing QR code")).Key("pairing-hide-code").OnClick(a.hidePairingCode)
							}
						})
					})
				})
			})
			a.pairedDevices("")
		}, nil)
}
