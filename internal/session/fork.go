package session

import (
	"gcode/internal/contracts"
	"gcode/internal/model"
	"gcode/internal/session/progress"
	"gcode/internal/session/tree"
	"strings"
)

func ForkSession(parent contracts.Session, request tree.Fork, rootID string) contracts.Session {
	child := contracts.Session{
		StorageRootID: rootID, CreationRequestID: request.RequestID, Title: strings.TrimSpace(request.Title), SideChat: request.SideChat,
		DeviceID: parent.DeviceID, ProjectID: parent.ProjectID, ModelID: parent.ModelID,
		ReasoningLevel: parent.ReasoningLevel, CWD: parent.CWD,
		Branch: parent.Branch, WorktreeID: parent.WorktreeID, WorktreeMissing: parent.WorktreeMissing,
		SourceContext: parent.SourceContext, GroupID: parent.GroupID, GroupOrder: parent.GroupOrder, ProjectOrder: parent.ProjectOrder,
	}
	if child.SideChat {
		child.ParentSessionID = parent.ID
	}
	if child.Title == "" {
		child.Title = "Branch chat"
		if child.SideChat {
			child.Title = "Side chat"
		}
	}
	return child
}

func (t Transcript) Branch(id string, messages []contracts.Message) (Transcript, []contracts.Message) {
	branch := make([]contracts.Message, len(messages))
	ids := make(map[string]string, len(messages))
	for i, m := range messages {
		branch[i] = m.Clone()
		branch[i].ID = contracts.NewID("message")
		branch[i].SessionID = id
		ids[m.ID] = branch[i].ID
	}
	branch = contracts.RemoveBranchTodos(branch)
	SettleJournal(branch)
	return Transcript{History: branchHistory(t.History, ids), Context: branchHistory(t.Context, ids), Prompt: model.ClonePrompt(t.Prompt)}, branch
}

func branchHistory(source []model.Message, ids map[string]string) []model.Message {
	branch := progress.CloneBranch(source)
	for i := range branch {
		branch[i].ReplyID = ids[branch[i].ReplyID]
		for j, inputID := range branch[i].InputIDs {
			if replacement, ok := ids[inputID]; ok {
				branch[i].InputIDs[j] = replacement
			}
		}
	}
	return CloseInterruptedCalls(branch)
}
