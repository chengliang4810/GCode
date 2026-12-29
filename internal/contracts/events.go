package contracts

import "context"

type EventResumeService interface {
	SubscribeFrom(context.Context, uint64, ...string) (<-chan Event, error)
}

type EventKind string

const (
	EventAttachmentsImported          EventKind = "attachments.imported"
	EventAttachmentsReleased          EventKind = "attachments.released"
	EventAutomationDefinitionsChanged EventKind = "automation.definitions.changed"
	EventBoardsChanged                EventKind = "boards.changed"
	EventLegionChanged                EventKind = "legion.changed"
	EventMemoryChanged                EventKind = "memory.changed"
	EventAutomationDue                EventKind = "automation.due"
	EventBackgroundAdjust             EventKind = "background.adjust"
	EventBackgroundInstall            EventKind = "background.install"
	EventBackgroundRemove             EventKind = "background.remove"
	EventProjectModelsChanged         EventKind = "project.models.changed"
	EventCatalogChanged               EventKind = "catalog.changed"
	EventCommandApplied               EventKind = "command.applied"
	EventConnectionConnected          EventKind = "connection.connected"
	EventConnectionDisconnected       EventKind = "connection.disconnected"
	EventContextCompacting            EventKind = "context.compacting"
	EventContextCompactionFinished    EventKind = "context.compaction.finished"
	EventDeviceChanged                EventKind = "device.changed"
	EventError                        EventKind = "error"
	EventFileRead                     EventKind = "file.read"
	EventGitRefsChanged               EventKind = "git.refs.changed"
	EventGoalChanged                  EventKind = "goal.changed"
	EventHookFinished                 EventKind = "hook.finished"
	EventInputAnswered                EventKind = "input.answered"
	EventInputRequested               EventKind = "input.requested"
	EventMessageChanged               EventKind = "message.changed"
	EventMessageDelta                 EventKind = "message.delta"
	EventModelRequestRecorded         EventKind = "model.request.recorded"
	EventModelRetryUpdated            EventKind = "model.retry.updated"
	EventProjectFilesChanged          EventKind = "project.files.changed"
	EventProvidersChanged             EventKind = "providers.changed"
	EventQueueChanged                 EventKind = "queue.changed"
	EventRunFailed                    EventKind = "run.failed"
	EventRunFinished                  EventKind = "run.finished"
	EventRunStarted                   EventKind = "run.started"
	EventRunStopping                  EventKind = "run.stopping"
	EventSessionCreated               EventKind = "session.created"
	EventSessionDeleted               EventKind = "session.deleted"
	EventSessionEdited                EventKind = "session.edited"
	EventSessionsReordered            EventKind = "sessions.reordered"
	EventSessionForked                EventKind = "session.forked"
	EventSessionGroupsChanged         EventKind = "session.groups.changed"
	EventSessionNamingFailed          EventKind = "session.naming.failed"
	EventSessionNavigated             EventKind = "session.navigated"
	EventSessionUpdated               EventKind = "session.updated"
	EventSessionsAutoArchived         EventKind = "sessions.auto-archived"
	EventSettingsChanged              EventKind = "settings.changed"
	EventSnapshot                     EventKind = "snapshot"
	EventProjectsChanged              EventKind = "projects.changed"
	EventProviderConfigurationChanged EventKind = "provider.configuration.changed"
	EventSessionStorageRestored       EventKind = "session.storage.restored"
	EventSubagentSettingsChanged      EventKind = "subagent.settings.changed"
	EventStorageChanged               EventKind = "storage.changed"
	EventStorageUnavailable           EventKind = "storage.unavailable"
	EventSubagentFinished             EventKind = "subagent.finished"
	EventSubagentStarted              EventKind = "subagent.started"
	EventTaskChanged                  EventKind = "task.changed"
	EventTerminalAccessChanged        EventKind = "terminal.access.changed"
	EventTerminalChanged              EventKind = "terminal.changed"
	EventTerminalClosed               EventKind = "terminal.closed"
	EventTerminalCreated              EventKind = "terminal.created"
	EventTerminalExited               EventKind = "terminal.exited"
	EventTerminalResized              EventKind = "terminal.resized"
	EventUserResourcesChanged         EventKind = "user.resources.changed"
)

func (event Event) Replaces(domain Domain) bool {
	if event.Update != nil {
		return event.Update.Replaces(domain)
	}
	return event.Snapshot != nil
}

func (event Event) SettlesConversationUsage() bool {
	// 后台命名独立于对话轮次，不会触发 run.finished。
	return event.Kind == EventRunFinished || event.Kind == EventModelRequestRecorded && event.RunID == ""
}
