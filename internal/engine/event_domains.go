package engine

import "gcode/internal/contracts"

var (
	patchSessions = []contracts.PatchDomain{contracts.DomainSessions}
	patchRuns     = []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainContextUsage}
	patchMessage  = []contracts.PatchDomain{contracts.DomainMessages, contracts.DomainSessions}
)

var patchDomainTable = buildPatchDomainTable()

func buildPatchDomainTable() map[string][]contracts.PatchDomain {
	table := map[string][]contracts.PatchDomain{
		"session.created":        patchSessions,
		"session.forked":         {contracts.DomainSessions, contracts.DomainMessages},
		"session.edited":         {contracts.DomainSessions, contracts.DomainQueue},
		"session.deleted":        {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainChanges, contracts.DomainQueue},
		"session.groups.changed": {contracts.DomainSessionGroups, contracts.DomainSessions},
		"queue.changed":          {contracts.DomainQueue, contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},
		"settings.changed":       {contracts.DomainSettings},
		"device.changed":         {contracts.DomainDevices},

		"run.started":       patchRuns,
		"run.finished":      patchRuns,
		"run.failed":        []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},
		"run.stopping":      patchRuns,
		"subagent.started":  patchRuns,
		"subagent.finished": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},

		"automation.definitions.changed": []contracts.PatchDomain{contracts.DomainAutomations, contracts.DomainAutomationRuns},
		"automation.due": []contracts.PatchDomain{
			contracts.DomainAutomations, contracts.DomainAutomationRuns,
			contracts.DomainSessions, contracts.DomainRuns, contracts.DomainQueue, contracts.DomainMessages,
		},
		"automation.runs.changed": []contracts.PatchDomain{contracts.DomainAutomationRuns, contracts.DomainAutomations},

		"catalog.changed": []contracts.PatchDomain{contracts.DomainModelCatalog},

		"session.updated": patchSessions,

		"goal.changed": patchSessions,

		"model.retry.updated": patchSessions,

		"message.changed": patchMessage,
		"message.delta":   patchMessage,

		"context.compacting":          []contracts.PatchDomain{contracts.DomainRuns, contracts.DomainMessages},
		"context.compaction.finished": []contracts.PatchDomain{contracts.DomainRuns, contracts.DomainMessages, contracts.DomainContextUsage},

		"task.changed": []contracts.PatchDomain{contracts.DomainBackgroundTasks},

		"hook.finished": patchMessage,
		"file.read":     []contracts.PatchDomain{contracts.DomainFiles},

		"attachments.imported": []contracts.PatchDomain{contracts.DomainAttachments},
		"attachments.released": []contracts.PatchDomain{contracts.DomainAttachments},

		"terminal.created": []contracts.PatchDomain{contracts.DomainTerminals},
		"terminal.closed":  []contracts.PatchDomain{contracts.DomainTerminals},
		"terminal.exited":  []contracts.PatchDomain{contracts.DomainTerminals},
		"terminal.resized": []contracts.PatchDomain{contracts.DomainTerminals},

		"background.install": []contracts.PatchDomain{contracts.DomainSettings},
		"background.adjust":  []contracts.PatchDomain{contracts.DomainSettings},
		"background.remove":  []contracts.PatchDomain{contracts.DomainSettings},

		"session.navigated": []contracts.PatchDomain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainContextUsage, contracts.DomainChanges, contracts.DomainRuns},

		"storage.unavailable": patchSessions,

		"input.requested": patchMessage,
		"input.answered":  patchMessage,

		"sessions.auto-archived": patchSessions,

		"project.files.changed": []contracts.PatchDomain{contracts.DomainProjects, contracts.DomainFiles, contracts.DomainRepoRefs},
	}
	return table
}

var emptyPatchDomains = []contracts.PatchDomain{}

var patchEmptyDomains = map[string]string{
	"session.naming.failed":  "标题保持原样，只带失败文案",
	"model.request.recorded": "只追加请求记账行（modelRequests 与 statistics 未进补丁词汇表）",
	"terminal.changed":       "终端输入与清屏只写 PTY，快照区段未变",
}

var patchSnapshotOnly = map[string]string{
	"state.changed":          "provider changes, project files and reloaded session bodies span several snapshot sections",
	"user.resources.changed": "userResources has no patch domain",
	"storage.changed":        "Runtime has no patch domain",
	"git.refs.changed":       "Git refs can update multiple project scopes and session source rows",
	"providers.changed":      "customProviders (model checks and fetch progress) has no patch domain",
}

func patchDomains(kind string) []contracts.PatchDomain {
	if domains, ok := patchDomainTable[kind]; ok {
		return domains
	}
	if _, ok := patchEmptyDomains[kind]; ok {
		return emptyPatchDomains
	}
	return nil
}
