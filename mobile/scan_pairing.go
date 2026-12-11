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
	a.scanningPairingCode = true
	a.phone.pairingNotice = ""
	labels := mobileqrscan.Labels{
		Title:       a.t("Scan pairing QR code"),
		Hint:        a.t("Point the camera at the GCode pairing QR code."),
		Cancel:      a.t("Cancel"),
		Photo:       a.t("Choose from photos"),
		PickerError: a.t("Could not open the photo picker."),
		PhotoError:  a.t("No GCode pairing QR code found in the selected photo."),
		CameraError: a.t("Camera unavailable. You can choose a photo instead."),
	}
	a.refreshPairing()
	a.deviceWork(func() {
		link, err := scan(context.Background(), labels)
		a.update(func() {
			a.scanningPairingCode = false
			defer a.refreshPairing()
			if !a.phone.panelOpen.Get() || a.phone.panel.Get() != panelPair {
				return
			}
			switch {
			case errors.Is(err, mobileqrscan.ErrPermission):
				a.phone.pairingNotice = a.t("Camera access is denied. Allow camera access in Android settings or paste the pairing link.")
			case err != nil:
				a.phone.pairingNotice = a.t("Could not open the pairing scanner. You can paste the pairing link.")
			case link != "":
				a.prefillPairingLink(link)
			}
		})
	})
}
