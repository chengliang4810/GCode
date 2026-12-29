package desktop

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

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
	command   contracts.SendMessage
	message   contracts.Message
	draftText string
	epoch     uint64
	failure   string
	expired   bool
	completed bool
	presented bool
}

func (a *App) stageLocalSend(command contracts.SendMessage, draftText string) {
	req := command.Clone()
	message := req.UserMessage(pendingMessagePrefix+req.RequestID, time.Now().UTC())
	a.localSends = append(a.localSends, &localSend{command: req, message: message, draftText: draftText, epoch: a.draftEpoch})
	a.publishTranscriptUpdates()
}

func (a *App) dispatchLocalSend(cmd contracts.SendMessage, side *sideComposerState, text string, clear bool) {
	if a.localMessageDraft(cmd.SessionID) {
		a.messageDrafts.enqueue(cmd, text, clear)
	}
	if clear {
		a.replaceDraft(cmd.SessionID, side, composerDraft{})
	}
	a.dispatch(cmd)
}

func (send *localSend) matchesMessageID(id string) bool {
	return id == send.message.ID || strings.HasSuffix(id, ":"+send.message.ID)
}

// Only a freshly submitted draft enters. History, retries and virtualized rows
// must not animate when mounted again.
func (a *App) beginMessageArrival(message contracts.Message) bool {
	if message.RequestID == "" {
		return false
	}
	send := a.localSendByRequest(message.RequestID)
	if send == nil || send.presented || !send.matchesMessageID(message.ID) {
		return false
	}
	send.presented = true
	return send.failure == "" && time.Since(send.message.CreatedAt) < time.Second && !a.reduceMotion()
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
		if queued.SessionID != sessionID || !isUserQueuedMessage(queued) || queued.Delivery != contracts.DeliverySteer ||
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
	return queued.UserMessage(steeringMessageID(queued.ID), queued.CreatedAt)
}

// steeringMessageID marks a projected steering message, so the conversation
// can tell it apart from the core's own copy of the same input once the queue
// row is handed over.
func steeringMessageID(queuedID string) string {
	return "steering:" + queuedID
}

func (a *App) localSendFinished(operation contracts.Operation, err error) {
	command, ok := operation.(contracts.SendMessage)
	if !ok || err == nil {
		return
	}
	if send := a.localSendByRequest(command.RequestID); send != nil {
		send.failure = a.serviceError(err)
		send.expired = errors.Is(err, contracts.ErrRunChanged)
		a.publishTranscriptUpdates()
	}
}

func (a *App) localSendSnapshotApplied(operation contracts.Operation, err error) {
	command, ok := operation.(contracts.SendMessage)
	if err != nil || !ok {
		return
	}
	if send := a.localSendByRequest(command.RequestID); send != nil {
		send.completed = true
		a.reconcileLocalSends()
		a.publishTranscriptUpdates()
	}
}

func (a *App) reconcileLocalSends() {
	var discarded []contracts.Attachment
	a.localSends = slices.DeleteFunc(a.localSends, func(send *localSend) bool {
		req := send.command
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
			if send.failure != "" {
				discarded = append(discarded, req.Attachments...)
			}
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
	a.releaseAttachments(discarded)
}

func (a *App) retryLocalSend(id string) {
	send := a.localSendByRequest(id)
	if send == nil || send.failure == "" || send.expired {
		return
	}
	req := send.command
	busy := false
	for _, session := range a.state.Sessions {
		if session.ID == req.SessionID {
			busy = session.Status == contracts.Working || session.Status == contracts.AwaitingInput
			break
		}
	}
	var side *sideComposerState
	if strings.HasPrefix(req.RequestID, "side:") {
		side = a.sideComposers[req.SessionID]
		if side == nil || side.Pending != nil || side.Importing > 0 {
			return
		}
		side.Pending = &sidePendingSend{RequestID: id, Queued: busy}
		side.setFailure("")
	} else {
		if _, pending := a.pendingSends[req.SessionID]; pending || a.pendingNew ||
			a.composerFooterGitBusy() || a.attachmentImports[a.attachmentScope()] > 0 {
			return
		}
		if a.pendingSends == nil {
			a.pendingSends = make(map[string]primaryPendingSend)
		}
		a.pendingSends[req.SessionID] = primaryPendingSend{RequestID: id, DraftEpoch: send.epoch, StartedAt: time.Now().UTC(), Queued: busy}
		if req.SessionID == "" {
			a.pendingNew, a.launchingNewSession = true, true
			a.pendingNewRequestID, a.pendingNewEpoch = id, send.epoch
		}
	}
	original := composerDraft{send.draftText, req.Attachments, req.Annotations}
	clear := a.draftContent(req.SessionID, side).matches(original)
	send.failure = ""
	send.completed = false
	a.publishTranscriptUpdates()
	a.dispatchLocalSend(req, side, send.draftText, clear)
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
		if send == nil || !send.matchesMessageID(message.ID) {
			return ""
		}
		return send.failure
	}, func(failure string) {
		if failure == "" {
			return
		}
		ui.Row().Key("send-status:"+message.RequestID).Style(s.Margin(4, 0, 0, 0), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(tr("Send failed")).Tooltip(failure).
				Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Readable(a.palette.Danger)))
			if send := a.localSendByRequest(message.RequestID); send != nil && !send.expired {
				textButton(tr("Retry")).Key("retry-send:" + message.RequestID).OnClick(func() { a.retryLocalSend(message.RequestID) })
			}
			iconButton("close", tr("Dismiss")).Key("dismiss-send:" + message.RequestID).OnClick(func() {
				send := a.localSendByRequest(message.RequestID)
				if send == nil || send.failure == "" {
					return
				}
				a.localSends = slices.DeleteFunc(a.localSends, func(candidate *localSend) bool {
					return candidate == send
				})
				a.releaseAttachments(send.command.Attachments)
				a.publishTranscriptUpdates()
			})
		})
	})
}
