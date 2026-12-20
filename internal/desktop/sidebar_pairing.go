package desktop

import (
	"errors"
	"image"
	"image/draw"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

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
	a.refreshLocalInvitation()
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

func (a *App) sidebarMobileDialog() {
	clipboard := ui.Current()
	visible := a.sidebarUI.pairingVisibility()
	invitation := a.sidebarUI.invitation()
	a.drawSettingsDialogSignal("sidebar-mobile-dialog", "Allow other devices to connect", visible, 480, false, "", func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			if a.localSharing != nil {
				textButton(tr("Configure remote access")).Key("pairing-configure-sharing").OnClick(func() {
					visible.Set(false)
					a.editLocalSharing()
				})
			}
			if a.issuePairingInvitation == nil {
				ui.Text(tr("Remote access is disabled for this device."))
				return
			}
			ui.DynamicOn(invitation.Get, func(view invitationView) {
				if view.busy {
					ui.Text(tr("Generating pairing invitation…"))
				}
				if view.err != "" {
					ui.Text(tr(view.err))
				}
				if view.bitmap != nil {
					ui.Text(view.invitation.Name)
					mode := "HTTPS direct connection"
					if strings.HasPrefix(view.invitation.Address, "ws") {
						mode = "Relay connection"
					}
					ui.Text(tr(mode))
					ui.Image(view.bitmap).Key("pairing-qr").Style(s.Width(pairingQRSize), s.Height(pairingQRSize)).Label(tr("Pairing QR code"))
					ui.Text(tr("Expires at") + " " + view.invitation.ExpiresAt.Local().Format(time.TimeOnly))
					textButton(tr("Copy pairing link")).Key("copy-pairing-link").
						Disabled(!time.Now().Before(view.invitation.ExpiresAt)).
						OnClick(func() {
							if time.Now().Before(view.invitation.ExpiresAt) {
								clipboard.WriteClipboard(view.invitation.Link)
							}
						})
				}
			})
			textButton(tr("Refresh pairing invitation")).Key("refresh-pairing-invite").
				Disabled(func() bool { return invitation.Get().busy }).OnClick(a.refreshLocalInvitation)
		})
	}, nil)
}
