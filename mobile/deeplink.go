package main

import (
	"strings"

	"gcode/internal/contracts"
)

// prefillPairingLink handles an explicit clipboard action. The person can
// verify the address before connecting. Invalid clipboard text leaves both
// fields intact and is never echoed in a notice.
func (a *app) prefillPairingLink(text string) {
	if a.busy {
		return
	}
	defer a.refreshPairing()
	link, ok := contracts.ParseConnectLink(strings.TrimSpace(text))
	if !ok {
		a.phone.pairingNotice = a.t("Copy a GCode pairing link first.")
		a.repaint()
		return
	}
	target, err := contracts.ParseTarget(link.Host)
	if err != nil {
		a.phone.pairingNotice = a.describe(err)
		a.repaint()
		return
	}
	if _, known := a.bindings.get(target.Raw); !known && link.Code == "" {
		a.phone.pairingNotice = a.t("This link has no pairing code. Copy a new pairing link from the computer.")
		a.repaint()
		return
	}
	a.host, a.code, a.relayPassword = target.Raw, link.Code, ""
	a.inviteAddress, a.inviteName = target.Raw, link.Name
	a.phone.pairingNotice = ""
	a.repaint()
}
