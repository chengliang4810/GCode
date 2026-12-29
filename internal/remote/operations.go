package remote

import (
	"bytes"
	"encoding/json"
	"errors"

	"gcode/internal/contracts"
	"gcode/internal/hostauth"
)

type commandSubmission struct {
	CommandID        string
	ExpectedRevision uint64
	Operation        contracts.Operation
}
type submissionEnvelope struct {
	CommandID        string          `json:"commandId"`
	ExpectedRevision uint64          `json:"expectedRevision,omitempty"`
	Command          json.RawMessage `json:"command"`
}

func (s commandSubmission) MarshalJSON() ([]byte, error) {
	data, err := encodeOperation(s.Operation)
	if err != nil {
		return nil, err
	}
	return json.Marshal(submissionEnvelope{CommandID: s.CommandID, ExpectedRevision: s.ExpectedRevision, Command: data})
}

func encodeOperation(op contracts.Operation) (json.RawMessage, error) {
	kind := operationName(op)
	if kind == "" {
		return nil, errors.New("unsupported operation")
	}
	payload, err := json.Marshal(op)
	if err != nil {
		return nil, err
	}
	if len(payload) < 2 || payload[0] != '{' {
		return nil, errors.New("invalid operation")
	}
	header, err := json.Marshal(struct {
		Kind string `json:"kind"`
	}{kind})
	if err != nil {
		return nil, err
	}
	if len(payload) == 2 {
		return header, nil
	}
	header[len(header)-1] = ','
	return append(header, payload[1:]...), nil
}

type routeBinding struct {
	scope  hostauth.Scope
	decode func(map[string]json.RawMessage) (contracts.Operation, error)
}

func bind[T contracts.Operation](scope hostauth.Scope, initial T) routeBinding {
	return routeBinding{scope: scope, decode: func(fields map[string]json.RawMessage) (contracts.Operation, error) {
		delete(fields, "kind")
		data, err := json.Marshal(fields)
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		value := initial
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		return value, nil
	}}
}

var operationRoutes = map[string]routeBinding{
	"session.create":                bind(hostauth.Control, contracts.CreateSession{}),
	"session.branch":                bind(hostauth.Control, contracts.ForkSession{Action: contracts.ForkBranch}),
	"session.sidechat":              bind(hostauth.Control, contracts.ForkSession{Action: contracts.ForkSideChat}),
	"session.update":                bind(hostauth.Control, contracts.UpdateSession{}),
	"session.acknowledge":           bind(hostauth.Control, contracts.AcknowledgeSession{}),
	"session.archive":               bind(hostauth.Control, contracts.ArchiveSession{}),
	"session.delete":                bind(hostauth.Control, contracts.DeleteSession{}),
	"session.storage.retry":         bind(hostauth.Control, contracts.RetrySessionStorage{}),
	"session.reorder":               bind(hostauth.Control, contracts.ReorderSession{}),
	"session.project.reorder":       bind(hostauth.Control, contracts.ReorderProjectSession{}),
	"group.create":                  bind(hostauth.Control, contracts.CreateGroup{}),
	"group.rename":                  bind(hostauth.Control, contracts.RenameGroup{}),
	"group.delete":                  bind(hostauth.Control, contracts.DeleteGroup{}),
	"group.reorder":                 bind(hostauth.Control, contracts.ReorderGroup{}),
	"message.send":                  bind(hostauth.Control, contracts.SendMessage{}),
	"message.stop":                  bind(hostauth.Control, contracts.StopMessage{}),
	"message.retry":                 bind(hostauth.Control, contracts.RetryMessage{}),
	"request.answer":                bind(hostauth.Control, contracts.AnswerQuestion{}),
	"queue.remove":                  bind(hostauth.Control, contracts.RemoveQueuedMessage{}),
	"queue.steer":                   bind(hostauth.Control, contracts.SteerQueuedMessage{}),
	"queue.run":                     bind(hostauth.Control, contracts.RunQueuedMessage{}),
	"queue.resume":                  bind(hostauth.Control, contracts.ResumeQueue{}),
	"queue.edit":                    bind(hostauth.Control, contracts.EditQueuedMessage{}),
	"queue.move":                    bind(hostauth.Control, contracts.MoveQueuedMessage{}),
	"task.stop":                     bind(hostauth.Control, contracts.StopTask{}),
	"attachment.release":            bind(hostauth.Control, contracts.ReleaseAttachment{}),
	"goal.set":                      bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalSet}),
	"goal.replace":                  bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalReplace}),
	"goal.edit":                     bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalEdit}),
	"goal.pause":                    bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalPause}),
	"goal.resume":                   bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalResume}),
	"goal.clear":                    bind(hostauth.Control, contracts.UpdateGoal{Action: contracts.GoalClear}),
	"project.create":                bind(hostauth.Control, contracts.CreateProject{}),
	"project.rename":                bind(hostauth.Control, contracts.RenameProject{}),
	"project.delete":                bind(hostauth.Control, contracts.DeleteProject{}),
	"project.files.refresh":         bind(hostauth.Control, contracts.RefreshProjectFiles{}),
	"file.open":                     bind(hostauth.Control, contracts.ChangeFile{Action: contracts.FileOpen}),
	"file.create":                   bind(hostauth.Control, contracts.ChangeFile{Action: contracts.FileCreate}),
	"file.save":                     bind(hostauth.Control, contracts.ChangeFile{Action: contracts.FileSave}),
	"file.rename":                   bind(hostauth.Control, contracts.ChangeFile{Action: contracts.FileRename}),
	"file.delete":                   bind(hostauth.Control, contracts.ChangeFile{Action: contracts.FileDelete}),
	"terminal.create":               bind(hostauth.Control, contracts.CreateTerminal{}),
	"terminal.close":                bind(hostauth.Control, contracts.CloseTerminal{}),
	"terminal.input":                bind(hostauth.Control, contracts.UpdateTerminal{Action: contracts.TerminalWrite}),
	"terminal.resize":               bind(hostauth.Control, contracts.UpdateTerminal{Action: contracts.TerminalResize}),
	"terminal.clear":                bind(hostauth.Control, contracts.UpdateTerminal{Action: contracts.TerminalClear}),
	"git.refs.load":                 bind(hostauth.Control, contracts.ChangeGitRef{Action: contracts.GitListRefs}),
	"git.ref.switch":                bind(hostauth.Control, contracts.ChangeGitRef{Action: contracts.GitSwitchRef}),
	"settings.update":               bind(hostauth.Admin, contracts.UpdateSettings{}),
	"provider.save":                 bind(hostauth.Admin, contracts.SaveProvider{}),
	"provider.delete":               bind(hostauth.Admin, contracts.DeleteProvider{}),
	"provider.test":                 bind(hostauth.Admin, contracts.TestProvider{}),
	"provider.models.fetch":         bind(hostauth.Admin, contracts.FetchProviderModels{}),
	"provider.reorder":              bind(hostauth.Admin, contracts.ReorderProvider{Action: contracts.MoveProvider}),
	"provider.models.reorder":       bind(hostauth.Admin, contracts.ReorderProvider{Action: contracts.MoveModel}),
	"storage.change":                bind(hostauth.Admin, contracts.ChangeStorage{}),
	"catalog.retry":                 bind(hostauth.Control, contracts.RefreshModelCatalog{}),
	"device.rename":                 bind(hostauth.Admin, contracts.RenameDevice{}),
	"background.install":            bind(hostauth.Admin, contracts.ChangeBackground{Action: contracts.InstallBackground}),
	"background.adjust":             bind(hostauth.Admin, contracts.ChangeBackground{Action: contracts.AdjustBackground}),
	"background.remove":             bind(hostauth.Admin, contracts.ChangeBackground{Action: contracts.RemoveBackground}),
	"automation.save":               bind(hostauth.Admin, contracts.EditAutomation{Action: contracts.SaveAutomation}),
	"board.edit":                    bind(hostauth.Control, contracts.EditBoard{}),
	"legion.edit":                   bind(hostauth.Control, contracts.EditLegion{}),
	"memory.edit":                   bind(hostauth.Admin, contracts.EditMemory{}),
	"automation.toggle":             bind(hostauth.Admin, contracts.EditAutomation{Action: contracts.ToggleAutomation}),
	"automation.delete":             bind(hostauth.Admin, contracts.EditAutomation{Action: contracts.DeleteAutomation}),
	"resource.refresh":              bind(hostauth.Control, contracts.RefreshResources{Action: contracts.ListResources}),
	"resource.fileAgents.list":      bind(hostauth.Control, contracts.RefreshResources{Action: contracts.ListFileAgents}),
	"resource.mcp.save":             bind(hostauth.Admin, contracts.EditResource{Action: contracts.SaveMCP}),
	"resource.global-agent.toggle":  bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleGlobalAgent}),
	"resource.mcp.delete":           bind(hostauth.Admin, contracts.EditResource{Action: contracts.DeleteMCP}),
	"resource.mcp.toggle":           bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleMCP}),
	"resource.mcp.test":             bind(hostauth.Admin, contracts.EditResource{Action: contracts.TestMCP}),
	"resource.global-agents.toggle": bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleGlobalAgents}),
	"resource.skill-root.toggle":    bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleSkillRoot}),
	"resource.hook-root.toggle":     bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleHookRoot}),
	"resource.mcp-project.toggle":   bind(hostauth.Admin, contracts.EditResource{Action: contracts.ToggleMCPProject}),
}

func operationName(op contracts.Operation) string {
	switch input := op.(type) {
	case contracts.CreateSession:
		return "session.create"
	case contracts.ForkSession:
		switch input.Action {
		case contracts.ForkBranch:
			return "session.branch"
		case contracts.ForkSideChat:
			return "session.sidechat"
		}
	case contracts.UpdateSession:
		return "session.update"
	case contracts.AcknowledgeSession:
		return "session.acknowledge"
	case contracts.ArchiveSession:
		return "session.archive"
	case contracts.DeleteSession:
		return "session.delete"
	case contracts.RetrySessionStorage:
		return "session.storage.retry"
	case contracts.ReorderSession:
		return "session.reorder"
	case contracts.ReorderProjectSession:
		return "session.project.reorder"
	case contracts.CreateGroup:
		return "group.create"
	case contracts.RenameGroup:
		return "group.rename"
	case contracts.DeleteGroup:
		return "group.delete"
	case contracts.ReorderGroup:
		return "group.reorder"
	case contracts.SendMessage:
		return "message.send"
	case contracts.StopMessage:
		return "message.stop"
	case contracts.RetryMessage:
		return "message.retry"
	case contracts.AnswerQuestion:
		return "request.answer"
	case contracts.RemoveQueuedMessage:
		return "queue.remove"
	case contracts.SteerQueuedMessage:
		return "queue.steer"
	case contracts.RunQueuedMessage:
		return "queue.run"
	case contracts.ResumeQueue:
		return "queue.resume"
	case contracts.EditQueuedMessage:
		return "queue.edit"
	case contracts.MoveQueuedMessage:
		return "queue.move"
	case contracts.StopTask:
		return "task.stop"
	case contracts.ReleaseAttachment:
		return "attachment.release"
	case contracts.UpdateGoal:
		switch input.Action {
		case contracts.GoalSet:
			return "goal.set"
		case contracts.GoalReplace:
			return "goal.replace"
		case contracts.GoalEdit:
			return "goal.edit"
		case contracts.GoalPause:
			return "goal.pause"
		case contracts.GoalResume:
			return "goal.resume"
		case contracts.GoalClear:
			return "goal.clear"
		}
	case contracts.CreateProject:
		return "project.create"
	case contracts.RenameProject:
		return "project.rename"
	case contracts.DeleteProject:
		return "project.delete"
	case contracts.RefreshProjectFiles:
		return "project.files.refresh"
	case contracts.ChangeFile:
		switch input.Action {
		case contracts.FileOpen:
			return "file.open"
		case contracts.FileCreate:
			return "file.create"
		case contracts.FileSave:
			return "file.save"
		case contracts.FileRename:
			return "file.rename"
		case contracts.FileDelete:
			return "file.delete"
		}
	case contracts.CreateTerminal:
		return "terminal.create"
	case contracts.CloseTerminal:
		return "terminal.close"
	case contracts.UpdateTerminal:
		switch input.Action {
		case contracts.TerminalWrite:
			return "terminal.input"
		case contracts.TerminalResize:
			return "terminal.resize"
		case contracts.TerminalClear:
			return "terminal.clear"
		}
	case contracts.ChangeGitRef:
		switch input.Action {
		case contracts.GitListRefs:
			return "git.refs.load"
		case contracts.GitSwitchRef:
			return "git.ref.switch"
		}
	case contracts.UpdateSettings:
		return "settings.update"
	case contracts.SaveProvider:
		return "provider.save"
	case contracts.DeleteProvider:
		return "provider.delete"
	case contracts.TestProvider:
		return "provider.test"
	case contracts.FetchProviderModels:
		return "provider.models.fetch"
	case contracts.ReorderProvider:
		switch input.Action {
		case contracts.MoveProvider:
			return "provider.reorder"
		case contracts.MoveModel:
			return "provider.models.reorder"
		}
	case contracts.ChangeStorage:
		return "storage.change"
	case contracts.RefreshModelCatalog:
		return "catalog.retry"
	case contracts.RenameDevice:
		return "device.rename"
	case contracts.ChangeBackground:
		switch input.Action {
		case contracts.InstallBackground:
			return "background.install"
		case contracts.AdjustBackground:
			return "background.adjust"
		case contracts.RemoveBackground:
			return "background.remove"
		}
	case contracts.EditBoard:
		return "board.edit"
	case contracts.EditLegion:
		return "legion.edit"
	case contracts.EditMemory:
		return "memory.edit"
	case contracts.EditAutomation:
		switch input.Action {
		case contracts.SaveAutomation:
			return "automation.save"
		case contracts.ToggleAutomation:
			return "automation.toggle"
		case contracts.DeleteAutomation:
			return "automation.delete"
		}
	case contracts.RefreshResources:
		switch input.Action {
		case contracts.ListResources:
			return "resource.refresh"
		case contracts.ListFileAgents:
			return "resource.fileAgents.list"
		}
	case contracts.EditResource:
		switch input.Action {
		case contracts.SaveMCP:
			return "resource.mcp.save"
		case contracts.ToggleGlobalAgent:
			return "resource.global-agent.toggle"
		case contracts.DeleteMCP:
			return "resource.mcp.delete"
		case contracts.ToggleMCP:
			return "resource.mcp.toggle"
		case contracts.TestMCP:
			return "resource.mcp.test"
		case contracts.ToggleGlobalAgents:
			return "resource.global-agents.toggle"
		case contracts.ToggleSkillRoot:
			return "resource.skill-root.toggle"
		case contracts.ToggleHookRoot:
			return "resource.hook-root.toggle"
		case contracts.ToggleMCPProject:
			return "resource.mcp-project.toggle"
		}
	}
	return ""
}
