package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/ui"
)

type messageEditorState struct {
	open, hasAttachment                    bool
	session, message, text, requestID, err string
}

func (a *App) userMessageEditButton(c *ui.Context, m contracts.Message) {
	session, ok := a.messageEditorSession(m.SessionID)
	id := strings.TrimPrefix(m.ID, "side:"+m.SessionID+":")
	messages := a.state.Messages[m.SessionID]
	at := contracts.UserMessageIndex(messages, id)
	if !ok || at < 0 || session.Archived || session.SubagentType != "" {
		return
	}
	inlineIconButtonBase(c.Key("edit-message:"+m.ID), tr(c, "Edit message")).
		Children(func() { userMessageActionIcon(c, "pen") }).
		Disabled(!contracts.CanEditUserMessages(session) || a.hasLocalSend(m.SessionID)).
		OnClick(func() {
			state := messageEditorState{open: true, session: m.SessionID, message: id,
				text: contracts.MessageText(m)}
			for _, b := range m.Blocks {
				state.hasAttachment = state.hasAttachment || b.Attachment != nil || b.Annotation != nil
			}
			a.messageEditor = state
		})
}

func (a *App) messageEditorSession(id string) (contracts.Session, bool) {
	at := slices.IndexFunc(a.state.Sessions, func(session contracts.Session) bool { return session.ID == id })
	if at < 0 {
		return contracts.Session{}, false
	}
	return a.state.Sessions[at], true
}

func (a *App) userMessageEditDialog(c *ui.Context) {
	s := &a.messageEditor
	if !s.open {
		return
	}
	session, _ := a.messageEditorSession(s.session)
	a.settingsEditorDialog(c, "edit-user-message", "Edit message", &s.open, s.requestID != "", 560, s.err, func() {
		messages := a.state.Messages[s.session]
		if at := contracts.UserMessageIndex(messages, s.message); at >= 0 && at < len(messages)-1 {
			ui.Text(c, tr(c, "Resending replaces the conversation from this message onward.")).TextColor(a.palette.Muted).
				FontSize(design.TextSize(c, design.TextSmall))
		}
		designsystem.TextArea(c.Key("edit-message-text"), &s.text).FillWidth().Height(160).Label(tr(c, "Message"))
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("cancel-message-edit"), tr(c, "Cancel")).OnClick(func() { s.open = false })
			primaryButton(c.Key("resend-edited-message"), tr(c, "Replace and resend")).
				Disabled(!contracts.CanEditUserMessages(session) || a.hasLocalSend(s.session) ||
					!s.hasAttachment && strings.TrimSpace(s.text) == "").OnClick(func() {
				s.requestID = rand.Text()
				s.err = ""
				a.dispatch(contracts.Command{Kind: "message.send", ProjectID: session.ProjectID, Send: &contracts.SendRequest{
					SessionID: s.session, ReplaceMessageID: s.message, Text: strings.TrimSpace(s.text), RequestID: s.requestID,
				}})
			})
		})
	})
}
