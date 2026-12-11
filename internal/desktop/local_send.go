package desktop

import (
	"reflect"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pendingMessageProjection struct {
	source, pending, messages []contracts.Message
}

const pendingMessagePrefix = "pending:"

// localSend is a display projection, never an accepted core message. Keep the
// original command so a failure remains recoverable even after further typing.
type localSend struct {
	command   contracts.Command
	message   contracts.Message
	epoch     uint64
	failure   string
	completed bool
}

func (a *App) stageLocalSend(command contracts.Command) {
	command = command.Clone()
	req := command.Send
	message := contracts.Message{
		ID: pendingMessagePrefix + req.RequestID, RequestID: req.RequestID, SessionID: req.SessionID,
		Role: "user", CreatedAt: a.now().UTC(),
		Blocks: []contracts.Block{{ID: req.RequestID + ":text", Kind: "text", Text: req.Text}},
	}
	for _, item := range req.Attachments {
		attachment := item
		message.Blocks = append(message.Blocks, contracts.Block{
			ID: req.RequestID + ":attachment:" + item.ID, Kind: "attachment", Attachment: &attachment,
		})
	}
	for i := range req.Annotations {
		annotation := req.Annotations[i]
		message.Blocks = append(message.Blocks, contracts.Block{
			ID: req.RequestID + ":" + annotation.Link(), Kind: "annotation", Annotation: &annotation,
		})
	}
	a.localSends = append(a.localSends, &localSend{command: command, message: message, epoch: a.draftEpoch})
	a.publishTranscriptUpdates()
}

func (a *App) localSendByRequest(id string) *localSend {
	for _, send := range a.localSends {
		if send.message.RequestID == id {
			return send
		}
	}
	return nil
}

func (a *App) hasLocalSend(sessionID string) bool {
	for _, send := range a.localSends {
		if send.message.SessionID == sessionID {
			return true
		}
	}
	return false
}

func (a *App) projectedMessages(sessionID string) []contracts.Message {
	messages := a.state.Messages[sessionID]
	pending := make([]contracts.Message, 0, len(a.localSends))
	for _, send := range a.localSends {
		if send.message.SessionID != sessionID {
			continue
		}
		// A core event can precede the command acknowledgment.
		if slices.ContainsFunc(messages, func(m contracts.Message) bool { return m.RequestID == send.message.RequestID }) ||
			slices.ContainsFunc(a.state.Queue, func(q contracts.QueuedMessage) bool { return q.RequestID == send.message.RequestID }) {
			continue
		}
		pending = append(pending, send.message)
	}
	// A steering input is already accepted: it takes over at the next step
	// boundary instead of waiting for the next turn, so it reads as a message
	// in the conversation rather than as a row waiting in the queue.
	for _, queued := range a.state.Queue {
		if queued.SessionID != sessionID || !isUserQueuedMessage(queued) || queued.Delivery != "steer" ||
			slices.ContainsFunc(messages, func(m contracts.Message) bool { return m.ID == queued.ID }) {
			continue
		}
		pending = append(pending, steeringMessage(queued))
	}
	slices.SortStableFunc(pending, func(x, y contracts.Message) int { return x.CreatedAt.Compare(y.CreatedAt) })
	if len(pending) == 0 {
		delete(a.messageProjections, sessionID)
		return messages
	}
	if cached, ok := a.messageProjections[sessionID]; ok && sameTranscriptSource(cached.source, messages) && reflect.DeepEqual(cached.pending, pending) {
		return cached.messages
	}
	projected := append(slices.Clip(messages), pending...)
	if a.messageProjections == nil {
		a.messageProjections = make(map[string]pendingMessageProjection)
	}
	a.messageProjections[sessionID] = pendingMessageProjection{source: messages, pending: pending, messages: projected}
	return projected
}

// steeringMessage projects a steering queue row as the user message it
// already is. The core keeps the row until the next step boundary hands it
// over; the conversation shows it right away.
func steeringMessage(queued contracts.QueuedMessage) contracts.Message {
	message := contracts.Message{
		ID: steeringMessageID(queued.ID), RequestID: queued.RequestID, SessionID: queued.SessionID,
		Role: "user", CreatedAt: queued.CreatedAt,
		Blocks: []contracts.Block{{ID: queued.ID + ":text", Kind: "text", Text: queued.Text}},
	}
	for _, item := range queued.Attachments {
		attachment := item
		message.Blocks = append(message.Blocks, contracts.Block{ID: queued.ID + ":attachment:" + item.ID, Kind: "attachment", Attachment: &attachment})
	}
	for _, item := range queued.Annotations {
		annotation := item
		message.Blocks = append(message.Blocks, contracts.Block{ID: queued.ID + ":" + annotation.Link(), Kind: "annotation", Annotation: &annotation})
	}
	return message
}

// steeringMessageID marks a projected steering message, so the conversation
// can tell it apart from the core's own copy of the same input once the queue
// row is handed over.
func steeringMessageID(queuedID string) string {
	return "steering:" + queuedID
}

func (a *App) localSendFinished(command contracts.Command, err error) {
	if command.Kind != "message.send" || command.Send == nil {
		return
	}
	if send := a.localSendByRequest(command.Send.RequestID); send != nil {
		if err != nil {
			send.failure = err.Error()
			a.publishTranscriptUpdates()
		}
	}
}

func (a *App) localSendSnapshotApplied(command contracts.Command, err error) {
	if err != nil || command.Kind != "message.send" || command.Send == nil {
		return
	}
	if send := a.localSendByRequest(command.Send.RequestID); send != nil {
		send.completed = true
		a.reconcileLocalSends()
		a.publishTranscriptUpdates()
	}
}

func (a *App) reconcileLocalSends() {
	a.localSends = slices.DeleteFunc(a.localSends, func(send *localSend) bool {
		req := send.command.Send
		if req.SessionID == "" && send.epoch != a.draftEpoch {
			return true
		}
		for _, run := range a.state.Runs {
			if run.RequestID == req.RequestID {
				send.message.SessionID = run.SessionID
				break
			}
		}
		sessionID := send.message.SessionID
		if sessionID != "" && !a.hasSession(sessionID) {
			return true
		}
		for _, message := range a.state.Messages[sessionID] {
			if message.RequestID == req.RequestID {
				return true
			}
		}
		for _, queued := range a.state.Queue {
			if queued.RequestID == req.RequestID {
				return true
			}
		}
		// Once the command's snapshot is applied, an existing session's core
		// state is authoritative even for commands that add no message. A new
		// session keeps its projection until its scoped history arrives.
		_, loaded := a.state.Messages[sessionID]
		return send.completed && (req.SessionID != "" || sessionID != "" && loaded)
	})
}

func (a *App) retryLocalSend(id string) {
	send := a.localSendByRequest(id)
	if send == nil || send.failure == "" {
		return
	}
	req := send.command.Send
	busy := false
	for _, session := range a.state.Sessions {
		if session.ID == req.SessionID {
			busy = session.Status == contracts.Working || session.Status == contracts.AwaitingInput
			break
		}
	}
	side := strings.HasPrefix(req.RequestID, "side:")
	if side {
		state := a.sideComposer(req.SessionID)
		if state.Pending != nil || state.Importing > 0 {
			return
		}
		state.Pending = &sidePendingSend{RequestID: id, Draft: req.Text, Attachments: req.Attachments, Queued: busy}
		state.Failure = ""
		if state.Draft == req.Text && slices.Equal(state.Attachments, req.Attachments) {
			state.Draft, state.Attachments = "", nil
		}
	} else {
		if _, pending := a.pendingSends[req.SessionID]; pending || a.pendingNew ||
			a.composerFooterGitBusy() || a.attachmentImports[a.attachmentScope()] > 0 {
			return
		}
		if a.pendingSends == nil {
			a.pendingSends = make(map[string]primaryPendingSend)
		}
		a.pendingSends[req.SessionID] = primaryPendingSend{RequestID: id, DraftEpoch: send.epoch, StartedAt: a.now().UTC(), Queued: busy}
		if req.SessionID == "" {
			a.pendingNew, a.launchingNewSession = true, true
			a.pendingNewRequestID, a.pendingNewEpoch = id, send.epoch
		}
		text := req.Text
		for i := len(req.Annotations) - 1; i >= 0; i-- {
			text = strings.TrimSuffix(text, "\n\n"+req.Annotations[i].Link())
		}
		if a.sessionID == req.SessionID && a.draft == text && slices.Equal(a.attachments, req.Attachments) &&
			slices.EqualFunc(a.annotations, req.Annotations, func(x, y contracts.Annotation) bool { return x.Link() == y.Link() }) {
			a.draft, a.attachments = "", nil
			a.annotations = nil
			a.refreshStagedComposer()
			a.workspace.ResetAnnotations()
			a.drafts[a.sessionID] = ""
			a.saveMessageDraft(a.sessionID, "")
		}
	}
	send.failure = ""
	send.completed = false
	a.publishTranscriptUpdates()
	a.dispatch(send.command)
}

// localSendActions renders the actions a sent message still needs. A message
// that the core accepted needs none: it stays in the conversation as written.
// A correction is already on its way into the running reply, so it carries no
// cancel button either. Only a failed send keeps a row.
func (a *App) localSendActions(message contracts.Message) {
	if message.RequestID == "" {
		return
	}
	ui.DynamicOn(func() string {
		a.transcriptUpdates().Get()
		send := a.localSendByRequest(message.RequestID)
		if send == nil || message.ID != send.message.ID && !strings.HasSuffix(message.ID, ":"+send.message.ID) {
			return ""
		}
		return send.failure
	}, func(failure string) {
		if failure == "" {
			return
		}
		ui.Row().Key("send-status:"+message.RequestID).Style(s.Margin(4, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Send failed")).Tooltip(failure).
				Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Retry")).OnClick(func() { a.retryLocalSend(message.RequestID) })
			// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
			iconButton("close", tr("Dismiss")).OnClick(func() {
				a.localSends = slices.DeleteFunc(a.localSends, func(candidate *localSend) bool {
					return candidate.message.RequestID == message.RequestID
				})
				a.publishTranscriptUpdates()
			})
		})
	})
}
