package main

import (
	"context"
	"crypto/rand"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

const (
	branchCurrent = iota
	branchWorktree
	branchTargetCount
)

type conversationBranchState struct {
	pending *conversationBranchRequest
	// Reuse the logical creation ID when retrying either choice in this sheet,
	// in case the host created the branch but its response was lost.
	requestIDs [branchTargetCount]string
}

type conversationBranchRequest struct {
	owner     *link
	client    *remote.Client
	panelID   uint64
	panelKind conversationPanel
	command   contracts.ForkSession
}

func canBranchConversation(session contracts.Session) bool {
	return session.ID != "" && !session.Archived && session.TopLevel()
}

func (l *link) branchHasWorktreeChoice(projectID string) bool {
	if projectID == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, project := range l.mirror.state.Projects {
		if project.ID == projectID {
			return project.GitDetected
		}
	}
	return false
}

func (a *app) branchPickerRows(k tokens, session contracts.Session, online bool) {
	p := &a.chatPanel
	panelID := p.panelID
	busy := p.branch.pending != nil
	disabled := busy || !online || !canBranchConversation(session)
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
	cardRow(k, cardRowOptions{
		Glyph: icon("git-branch"), Label: a.t("Current checkout"), Disabled: disabled,
		OnClick: func() { a.submitConversationBranch(panelID, branchCurrent) },
	})
	if a.link.branchHasWorktreeChoice(session.ProjectID) {
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon("folder"), Label: a.t("New worktree"), Disabled: disabled,
			OnClick: func() { a.submitConversationBranch(panelID, branchWorktree) },
		})
	}
	if busy {
		// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
		cardNote(k, a.t("Creating…"), k.Muted)
	}
	if p.notice != "" {
		// TODO(mygo 1.0): cardNote no longer takes a context: give the key to the element it makes with .Key
		cardNote(k, p.notice, k.Danger)
	}
}

func (a *app) submitConversationBranch(panelID uint64, target int) {
	p := &a.chatPanel
	if !a.ownsRelatedConversationPicker(panelID, conversationBranchPicker) || p.branch.pending != nil {
		return
	}
	session, _ := p.owner.session(p.sessionID)
	if !canBranchConversation(session) || target == branchWorktree && !p.owner.branchHasWorktreeChoice(session.ProjectID) {
		return
	}
	command := contracts.ForkSession{
		Action: contracts.ForkBranch, SessionID: session.ID, Name: a.t("Branch of %s", sessionTitle(session)),
	}
	if target == branchWorktree {
		command.Checkout = &contracts.CheckoutPlan{Kind: contracts.CheckoutNew}
	}
	a.submitRelatedConversation(command, &p.branch.requestIDs[target])
}

func (a *app) submitRelatedConversation(command contracts.ForkSession, requestID *string) {
	p := &a.chatPanel
	owner := p.owner
	owner.mu.Lock()
	client, connection, live := owner.client, owner.conn, owner.phase == phaseLive
	owner.mu.Unlock()
	if !live || client == nil || connection == nil {
		p.notice = a.describe(fail("Not connected to a host."))
		a.refreshConversationPanel()
		return
	}
	if *requestID == "" {
		*requestID = "branch:" + rand.Text()
	}
	command.RequestID = *requestID
	request := &conversationBranchRequest{
		owner: owner, client: client, panelID: p.panelID, panelKind: p.kind, command: command,
	}
	p.branch.pending, p.notice = request, ""
	a.refreshConversationPanel()
	a.deviceWork(func() {
		ctx, cancel := context.WithTimeout(connection, 30*time.Second)
		defer cancel()
		err := request.execute(ctx)
		a.update(func() { a.settleRelatedConversation(request, err) })
	})
}

func (a *app) ownsRelatedConversationPicker(panelID uint64, kind conversationPanel) bool {
	p := &a.chatPanel
	activeConversation := a.screen == screenTranscript && !a.drafting && a.openSession == p.sessionID
	return activeConversation && a.chatPanelOpen.Get() && p.kind == kind && p.panelID == panelID && a.link == p.owner
}

func (a *app) settleRelatedConversation(request *conversationBranchRequest, err error) {
	p := &a.chatPanel
	if p.branch.pending != request {
		return
	}
	p.branch.pending = nil
	defer a.refreshConversationPanel()
	if !a.ownsRelatedConversationPicker(request.panelID, request.panelKind) {
		return
	}
	if err == nil {
		var id string
		id, err = request.result()
		if id != "" {
			a.chatPanelOpen.Set(false)
			a.open(id)
			return
		}
		if err == nil {
			err = fail("The new conversation is no longer available.")
		}
	}
	p.notice = a.describe(err)
}

func (r *conversationBranchRequest) execute(ctx context.Context) error {
	if id, err := r.result(); id != "" || err != nil {
		return err
	}
	commandErr := r.client.ForkSession(ctx, r.command)
	// The existing subscription can publish the row before the command response.
	// Wait for it without issuing more network requests or changing the scope.
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		if id, err := r.result(); id != "" || err != nil {
			return err
		}
		if commandErr != nil {
			return commandErr
		}
		select {
		case <-ctx.Done():
			if ctx.Err() == context.Canceled {
				return fail("Not connected to a host.")
			}
			return fail("The host did not answer with the new conversation.")
		case <-ticker.C:
		}
	}
}

func (r *conversationBranchRequest) result() (string, error) {
	l := r.owner
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.client != r.client {
		return "", fail("Not connected to a host.")
	}
	for _, session := range l.mirror.state.Sessions {
		if !r.matches(session) {
			continue
		}
		if session.Archived {
			return "", fail("The new conversation is no longer available.")
		}
		return session.ID, nil
	}
	return "", nil
}

func (r *conversationBranchRequest) matches(session contracts.Session) bool {
	if session.ID == "" || session.ID == r.command.SessionID || session.CreationRequestID != r.command.RequestID {
		return false
	}
	return r.command.Action == contracts.ForkBranch && session.TopLevel()
}
