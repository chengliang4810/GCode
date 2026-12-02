package main

import (
	"context"
	"errors"

	"gcode/internal/mobileqrscan"
)

func (a *app) scanInvitation() {
	scan := a.scanPairingCode
	if scan == nil || a.scanningPairingCode || a.busy {
		return
	}
	a.scanningPairingCode, a.notice = true, ""
	labels := mobileqrscan.Labels{
		Title:  a.t("Scan pairing QR code"),
		Hint:   a.t("Point the camera at the GCode pairing QR code."),
		Cancel: a.t("Cancel"),
	}
	a.repaint()
	a.deviceWork(func() {
		link, err := scan(context.Background(), labels)
		a.update(func() {
			a.scanningPairingCode = false
			defer a.repaint()
			if !a.phone.panelOpen || a.phone.panel != panelPair {
				return
			}
			switch {
			case errors.Is(err, mobileqrscan.ErrPermission):
				a.notice = a.t("Camera access is denied. Allow camera access in Android settings or paste the pairing link.")
			case err != nil:
				a.notice = a.t("Could not open the pairing scanner. You can paste the pairing link.")
			case link != "":
				a.prefillPairingLink(link)
			}
		})
	})
}
