package main

import (
	"context"
	"crypto/rand"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

type messageEditTarget struct {
	messageID, projectID, text string
	attachments                []contracts.Attachment
	replacesTail               bool
}

func (l *link) editableTurnTarget(sessionID string) messageEditTarget {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.client != nil && l.historyReceived != sessionID {
		return messageEditTarget{}
	}
	return editableTurnTarget(l.mirror.state, sessionID)
}

func editableTurnTarget(snapshot contracts.Snapshot, sessionID string) messageEditTarget {
	i := slices.IndexFunc(snapshot.Sessions, func(session contracts.Session) bool { return session.ID == sessionID })
	if i < 0 || !contracts.CanEditUserMessages(snapshot.Sessions[i]) {
		return messageEditTarget{}
	}
	session := snapshot.Sessions[i]
	messages := snapshot.Messages[sessionID]
	at := contracts.EditableTurnMessage(session, messages, snapshot.Runs)
	if at < 0 || activeRunStatus(snapshot, sessionID) != "" {
		return messageEditTarget{}
	}
	message := messages[at]
	target := messageEditTarget{
		messageID: message.ID, projectID: session.ProjectID, text: contracts.MessageText(message),
		replacesTail: at < len(messages)-1,
	}
	for _, block := range message.Blocks {
		if block.Attachment != nil {
			target.attachments = append(target.attachments, *block.Attachment)
		}
	}
	return target
}

func (a *app) messageEditEntry(c *ui.Context, k tokens, target messageEditTarget) {
	if target.messageID == "" {
		return
	}
	state := a.chatActions(c)
	disabled := !a.link.connected() || state.retrying || state.acceptedEditMessage == target.messageID
	actionButton(c.Key("edit-message:"+target.messageID), k, actionOptions{
		Label: a.t("Edit message"), Disabled: disabled,
		OnClick: func() {
			current := state.owner.editableTurnTarget(state.sessionID)
			if current.messageID == target.messageID {
				state.sheet = &chatActionSheet{open: true, kind: chatEditMessage, edit: current, text: current.text}
			}
		},
	})
}

func (a *app) messageEditSheet(c *ui.Context, k tokens, state *chatActionState, panel *chatActionSheet) {
	title := a.t("Edit message")
	open := &panel.open
	if panel.busy {
		// DialogBase writes false on Back or a backdrop tap. Keep the editor
		// open until the host answers so a rejected send cannot lose the text.
		modalOpen := true
		open = &modalOpen
	}
	canSend := a.messageEditCanSend(state, panel)
	phoneBottomSheet(c.Key("edit-user-message"), k, open, title, func() {
		phoneBar(c, k, barOptions{Title: title, Trailing: func() {
			barEntry(c.Key("cancel-message-edit"), k, barEntryOptions{
				Label: a.t("Cancel"), Disabled: panel.busy, OnClick: func() { panel.open = false },
			})
		}})
		ui.Scroll(c.Key("edit-message-scroll")).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(k.PagePadding).Gap(k.Gap).Children(func() {
				if panel.edit.replacesTail {
					cardNote(c, k, a.t("Resending replaces the conversation from this message onward."), k.Muted)
				}
				ui.TextArea(c.Key("edit-message-text"), &panel.text).FillWidth().Label(a.t("Message")).Disabled(panel.busy)
				if panel.notice != "" {
					cardNote(c, k, panel.notice, k.Danger)
				}
			})
		})
		ui.Column(c).FillWidth().Shrink(0).Padding(k.PagePadding).Children(func() {
			actionButton(c.Key("resend-edited-message"), k, actionOptions{
				Label: a.t("Replace and resend"), Primary: true, Disabled: !canSend,
				OnClick: func() { a.resendEditedMessage(state, panel) },
			})
		})
	})
}

func (a *app) messageEditCanSend(state *chatActionState, panel *chatActionSheet) bool {
	if panel.busy || state.retrying || state.acceptedEditMessage == panel.edit.messageID {
		return false
	}
	if strings.TrimSpace(panel.text) == "" && len(panel.edit.attachments) == 0 {
		return false
	}
	owner := state.owner
	return owner.connected() && owner.editableTurnTarget(state.sessionID).messageID == panel.edit.messageID
}

func (a *app) resendEditedMessage(state *chatActionState, panel *chatActionSheet) {
	owner, sessionID := state.owner, state.sessionID
	if state.sheet != panel || a.link != owner || a.openSession != sessionID || !a.messageEditCanSend(state, panel) {
		return
	}
	command := panel.replacementCommand(sessionID)
	panel.busy, panel.notice = true, ""
	a.repaint()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := owner.executeConversationAction(ctx, command)
		a.update(func() {
			if state.owner != owner || state.sessionID != sessionID || state.sheet != panel {
				return
			}
			a.settleEditedMessage(state, panel, err)
			a.repaint()
		})
	}()
}

func (panel *chatActionSheet) replacementCommand(sessionID string) contracts.Command {
	text := strings.TrimSpace(panel.text)
	if panel.request.RequestID == "" || panel.request.Text != text {
		// Keep the request ID when retrying identical text after an uncertain
		// response. The host already deduplicates sends with that ID.
		panel.request = contracts.SendRequest{
			SessionID: sessionID, ReplaceMessageID: panel.edit.messageID, Text: text, RequestID: rand.Text(),
			Attachments: slices.Clone(panel.edit.attachments),
		}
	}
	send := panel.request
	return contracts.Command{Kind: "message.send", ProjectID: panel.edit.projectID, Send: &send}
}

func (a *app) settleEditedMessage(state *chatActionState, panel *chatActionSheet, err error) {
	panel.busy = false
	if err != nil {
		panel.notice = a.describe(err)
		return
	}
	// Do not offer a second replacement while the old transcript is still
	// visible and the stream update confirming the first is on its way.
	state.acceptedEditMessage = panel.edit.messageID
	panel.open = false
}
