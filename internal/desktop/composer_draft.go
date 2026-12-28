package desktop

import (
	"slices"

	"gcode/internal/contracts"
)

type composerDraft struct {
	text        string
	attachments []contracts.Attachment
	annotations []contracts.Annotation
}

func (d composerDraft) empty() bool {
	return d.text == "" && len(d.attachments) == 0 && len(d.annotations) == 0
}

func (d composerDraft) matches(other composerDraft) bool {
	return d.text == other.text && slices.Equal(d.attachments, other.attachments) &&
		slices.EqualFunc(d.annotations, other.annotations, func(x, y contracts.Annotation) bool {
			return x.Link() == y.Link()
		})
}

// The selected primary draft lives in the composer. Only inactive conversations
// park their drafts alongside the panel and scroll state.
func (a *App) draftContent(id string, side *sideComposerState) composerDraft {
	if side != nil {
		return composerDraft{text: side.Draft, attachments: side.Attachments}
	}
	if id == a.sessionID {
		return composerDraft{a.draft, a.attachments, a.annotations}
	}
	view := a.sessionStates[id]
	return composerDraft{a.sessionDraft(id), view.Attachments, view.Annotations}
}

// A split can remember its scroll before the composer has ever been opened.
// Only a parked draft owns the text, including an explicitly cleared draft.
func (a *App) sessionDraft(id string) string {
	text := a.sessionStates[id].Draft
	if _, parked := a.drafts[id]; !parked && text == "" && a.localMessageDraft(id) {
		return a.messageDrafts.get(id)
	}
	return text
}

func (a *App) storeSessionDraft(id, text string) {
	if a.sessionStates == nil {
		a.sessionStates = make(map[string]sessionViewState)
	}
	view := a.sessionStates[id]
	view.Draft = text
	a.sessionStates[id] = view
	if a.drafts == nil {
		a.drafts = make(map[string]string)
	}
	a.drafts[id] = text
	a.saveMessageDraft(id, text)
	a.refreshStagedComposer()
}

// Replace the document in place so the next focus or selection event reads
// the same content as the draft. Do not touch a different session's editor.
func (a *App) replaceDraft(id string, side *sideComposerState, next composerDraft) {
	prompt := &a.prompt
	switch {
	case side != nil:
		prompt = &side.prompt
		side.Draft, side.Attachments = next.text, next.attachments
		a.saveMessageDraft(id, next.text)
		side.refreshStaged()
	case id != a.sessionID:
		a.storeSessionDraft(id, next.text)
		view := a.sessionStates[id]
		view.Attachments, view.Annotations = next.attachments, next.annotations
		a.sessionStates[id] = view
		return
	default:
		a.draft, a.attachments, a.annotations = next.text, next.attachments, next.annotations
		a.saveMessageDraft(id, next.text)
		a.refreshStagedComposer()
		if len(next.annotations) > 0 {
			indices := make([]uint32, len(next.annotations))
			for i, annotation := range next.annotations {
				indices[i] = annotation.Index
			}
			a.workspace.ReserveAnnotationIndices(indices)
			a.workspace.KeepAnnotations(indices)
		} else {
			a.workspace.ResetAnnotations()
		}
	}
	if prompt.doc != nil && prompt.scope == id {
		a.syncPrompt(prompt, next.text)
	}
}

func (a *App) restoreRejectedDraft(cmd contracts.SendMessage, side *sideComposerState) {
	if !a.draftContent(cmd.SessionID, side).empty() {
		return
	}
	text := cmd.Text
	if send := a.localSendByRequest(cmd.RequestID); send != nil {
		text = send.draftText
	}
	a.replaceDraft(cmd.SessionID, side, composerDraft{text, slices.Clone(cmd.Attachments), slices.Clone(cmd.Annotations)})
}
