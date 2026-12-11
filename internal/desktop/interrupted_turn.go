package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
type messageEditorState struct {
	open, focus                            bool
	session, message, text, requestID, err string
	input                                  composerInputState
	staged                                 *sideComposerState
	annotations                            int
}

func (a *App) canEditUserMessage(m contracts.Message) bool {
	session, ok := a.messageEditorSession(m.SessionID)
	messages := a.state.Messages[m.SessionID]
	at := contracts.UserMessageIndex(messages, messageEditorID(m))
	if !ok || !contracts.CanEditUserMessages(session) || a.hasLocalSend(m.SessionID) || at < 0 {
		return false
	}
	for _, team := range a.state.TeamRuns {
		if team.SessionID == m.SessionID && slices.ContainsFunc(messages[at:], func(message contracts.Message) bool {
			return message.ID == team.MessageID
		}) {
			return false
		}
	}
	return true
}

func messageEditorID(m contracts.Message) string {
	return strings.TrimPrefix(m.ID, "side:"+m.SessionID+":")
}

func (a *App) userMessageEditButton(m contracts.Message) {
	if !a.canEditUserMessage(m) || a.messageEditor.requestID != "" ||
		(a.messageEditor.open && a.messageEditor.session == m.SessionID) {
		return
	}
	// TODO(mygo 1.0): inlineIconButtonBase no longer takes a context: give the key to the element it makes with .Key
	inlineIconButtonBase(tr("Edit message")).
		Children(func() { userMessageActionIcon("pen") }).
		OnClick(func() {
			state := messageEditorState{open: true, focus: true, session: m.SessionID, message: messageEditorID(m),
				text: contracts.MessageText(m), staged: &sideComposerState{}}
			for _, b := range m.Blocks {
				if b.Attachment != nil {
					state.staged.Attachments = append(state.staged.Attachments, *b.Attachment)
				}
				if b.Annotation != nil {
					state.annotations++
				}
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

func (a *App) userMessageEditor(m contracts.Message) bool {
	s := &a.messageEditor
	if !s.open || s.session != m.SessionID || s.message != messageEditorID(m) {
		return false
	}
	staged := s.staged
	session, _ := a.messageEditorSession(s.session)
	busy := s.requestID != "" || staged.Importing > 0
	importFiles := func(request contracts.AttachmentImportRequest, pick bool) {
		if s.requestID == "" {
			a.sideAttachmentWork(m.SessionID, staged, request, pick)
		}
	}
	ui.Column().Key("message-editor:"+m.ID).Style(style.Width(style.Fill), style.Gap(6)).Children(func() {
		a.nativeComposerSurface(composerSurfaceProps{
			keyPrefix: "edit-message:" + m.ID + ":", draft: &s.text, input: &s.input,
			inputLabel: "Message", attachLabel: "Attach files", sendLabel: "Replace and resend",
			controls: a.sideControls(m.SessionID, staged), editing: true,
			action: func(hasText bool) (composerSendMode, bool) {
				staged.stagedUpdates().Get()
				return composerSend, s.requestID == "" && staged.Importing == 0 && a.canEditUserMessage(m) &&
					(hasText || len(staged.Attachments)+s.annotations > 0)
			}, sending: s.requestID != "", focusPending: &s.focus,
			onChooseAttach: func() { importFiles(contracts.AttachmentImportRequest{}, true) },
			onFilesDrop:    func(paths []string) { importFiles(contracts.AttachmentImportRequest{Paths: paths}, false) },
			onPaste: func(services ui.Clipboard) bool {
				return s.requestID == "" && a.pasteSideAttachments(m.SessionID, staged, services)
			},
			renderStaged: func() {
				ui.For(func() []contracts.Attachment {
					staged.stagedUpdates().Get()
					return staged.Attachments
				}, func(item contracts.Attachment) string { return item.ID }, func(item contracts.Attachment) {
					var remove func()
					if s.requestID == "" {
						remove = func() {
							staged.Attachments = slices.DeleteFunc(staged.Attachments, func(x contracts.Attachment) bool { return x.ID == item.ID })
							staged.refreshStaged()
						}
					}
					a.attachmentChipWithRemove(item, remove)
				})
			},
			onSend: func(text string) bool {
				if s.requestID != "" || staged.Importing > 0 || !a.canEditUserMessage(m) || !composerHasContent(text, len(staged.Attachments)+s.annotations) {
					return false
				}
				s.requestID, s.err = rand.Text(), ""
				a.dispatch(contracts.Command{Kind: "message.send", ProjectID: session.ProjectID, Send: &contracts.SendRequest{
					SessionID: s.session, ReplaceMessageID: s.message, Text: strings.TrimSpace(text), RequestID: s.requestID,
					Attachments: slices.Clone(staged.Attachments),
				}})
				return true
			},
		})
		err := s.err
		if err == "" {
			err = staged.Failure
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if err != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr(err)).Style(style.TextColor(a.palette.Muted))
		} else if at := contracts.UserMessageIndex(a.state.Messages[s.session], s.message); at >= 0 && at < len(a.state.Messages[s.session])-1 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Resending replaces the conversation from this message onward.")).Style(style.TextColor(a.palette.Muted))
		}
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Cancel")).Disabled(busy).OnClick(func() {
			*s = messageEditorState{}
		})
	})
	return true
}
