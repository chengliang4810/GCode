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
	link, ok := contracts.ParseConnectLink(strings.TrimSpace(text))
	if !ok {
		a.notice = a.t("Copy a GCode pairing link first.")
		a.repaint()
		return
	}
	target, err := parseTarget(link.Host)
	if err != nil {
		a.notice = a.describe(err)
		a.repaint()
		return
	}
	if _, known := a.bindings.get(target.raw); !known && link.Code == "" {
		a.notice = a.t("This link has no pairing code. Copy a new pairing link from the computer.")
		a.repaint()
		return
	}
	a.host, a.code, a.relayPassword = target.raw, link.Code, ""
	a.inviteAddress, a.inviteName = target.raw, link.Name
	a.notice = ""
	a.repaint()
}
