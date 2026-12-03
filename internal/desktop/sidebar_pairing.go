package desktop

import (
	"image"
	"image/draw"
	"strings"
	"time"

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

func (a *App) openLocalPairing() {
	a.sidebarUI.mobileOpen = true
	a.refreshLocalInvitation()
}

func (a *App) refreshLocalInvitation() {
	view := &a.sidebarUI.pairing
	if a.issuePairingInvitation == nil || view.busy {
		return
	}
	*view = invitationView{busy: true}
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
			view.busy = false
			if err != nil {
				view.err = err.Error()
				return
			}
			view.invitation, view.bitmap = invite, bitmap
		}
	})
}

func (a *App) sidebarMobileDialog(c *ui.Context) {
	clipboard := c.Services()
	view := &a.sidebarUI.pairing
	a.settingsDialog(c, "sidebar-mobile-dialog", "Allow other devices to connect", &a.sidebarUI.mobileOpen, 480, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			if a.localSharing != nil {
				textButton(c.Key("pairing-configure-sharing"), tr(c, "Configure remote access")).OnClick(func() {
					a.sidebarUI.mobileOpen = false
					a.editLocalSharing()
				})
			}
			if a.issuePairingInvitation == nil {
				ui.Text(c, tr(c, "Remote access is disabled for this device.")).Wrap()
				return
			}
			if view.busy {
				ui.Text(c, tr(c, "Generating pairing invitation…"))
			}
			if view.err != "" {
				ui.Text(c, tr(c, view.err)).Wrap()
			}
			if view.bitmap != nil {
				ui.Text(c, view.invitation.Name)
				mode := "HTTPS direct connection"
				if strings.HasPrefix(view.invitation.Address, "ws") {
					mode = "Relay connection"
				}
				ui.Text(c, tr(c, mode))
				ui.Image(c.Key("pairing-qr"), view.bitmap).Width(pairingQRSize).Height(pairingQRSize).Label(tr(c, "Pairing QR code"))
				ui.Text(c, tr(c, "Expires at")+" "+view.invitation.ExpiresAt.Local().Format(time.TimeOnly))
				link := view.invitation.Link
				textButton(c.Key("copy-pairing-link"), tr(c, "Copy pairing link")).
					Disabled(!time.Now().Before(view.invitation.ExpiresAt)).
					OnClick(func() {
						if time.Now().Before(view.invitation.ExpiresAt) {
							clipboard.WriteClipboard(link)
						}
					})
			}
			textButton(c.Key("refresh-pairing-invite"), tr(c, "Refresh pairing invitation")).
				Disabled(view.busy).OnClick(a.refreshLocalInvitation)
		})
	})
}
