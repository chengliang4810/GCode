package desktop

import (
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

func (a *App) sidebarMobileDialog() {
	c := ui.Current()
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	clipboard := c.Services()
	view := &a.sidebarUI.pairing
	a.settingsDialog("sidebar-mobile-dialog", "Allow other devices to connect", &a.sidebarUI.mobileOpen, 480, func() {
		ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
			if a.localSharing != nil {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Configure remote access")).OnClick(func() {
					a.sidebarUI.mobileOpen = false
					a.editLocalSharing()
				})
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if a.issuePairingInvitation == nil {
				ui.Text(tr("Remote access is disabled for this device."))
				return
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if view.busy {
				ui.Text(tr("Generating pairing invitation…"))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if view.err != "" {
				ui.Text(tr(view.err))
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if view.bitmap != nil {
				ui.Text(view.invitation.Name)
				mode := "HTTPS direct connection"
				if strings.HasPrefix(view.invitation.Address, "ws") {
					mode = "Relay connection"
				}
				ui.Text(tr(mode))
				ui.Image(view.bitmap).Key("pairing-qr").Style(s.Width(pairingQRSize), s.Height(pairingQRSize)).Label(tr("Pairing QR code"))
				ui.Text(tr("Expires at") + " " + view.invitation.ExpiresAt.Local().Format(time.TimeOnly))
				link := view.invitation.Link
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Copy pairing link")).
					Disabled(!time.Now().Before(view.invitation.ExpiresAt)).
					OnClick(func() {
						if time.Now().Before(view.invitation.ExpiresAt) {
							clipboard.WriteClipboard(link)
						}
					})
			}
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Refresh pairing invitation")).
				Disabled(view.busy).OnClick(a.refreshLocalInvitation)
		})
	})
}
