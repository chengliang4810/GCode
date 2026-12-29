package host

import "gcode/internal/contracts"

var (
	sessionState = []contracts.Domain{contracts.DomainSessions}
	runState     = []contracts.Domain{contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainContextUsage}
	messageState = []contracts.Domain{contracts.DomainMessages, contracts.DomainSessions}
)

var eventDomains = map[contracts.EventKind][]contracts.Domain{
	contracts.EventSessionCreated:       sessionState,
	contracts.EventSessionForked:        {contracts.DomainSessions, contracts.DomainMessages},
	contracts.EventSessionEdited:        {contracts.DomainSessions, contracts.DomainQueue},
	contracts.EventSessionsReordered:    {contracts.DomainSessions},
	contracts.EventSessionDeleted:       {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainChanges, contracts.DomainQueue, contracts.DomainAutomations, contracts.DomainTerminals, contracts.DomainBackgroundTasks, contracts.DomainContextUsage, contracts.DomainMetrics},
	contracts.EventSessionGroupsChanged: {contracts.DomainSessionGroups, contracts.DomainSessions},
	contracts.EventQueueChanged:         {contracts.DomainQueue, contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},
	contracts.EventSettingsChanged:      {contracts.DomainSettings},
	contracts.EventDeviceChanged:        {contracts.DomainDevices},

	contracts.EventRunStarted:       runState,
	contracts.EventRunFinished:      runState,
	contracts.EventRunFailed:        {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},
	contracts.EventRunStopping:      runState,
	contracts.EventSubagentStarted:  runState,
	contracts.EventSubagentFinished: {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns},

	contracts.EventAutomationDefinitionsChanged: {contracts.DomainAutomations},
	contracts.EventBoardsChanged:                {contracts.DomainBoards},
	contracts.EventLegionChanged:                {contracts.DomainLegion},
	contracts.EventMemoryChanged:                {contracts.DomainMemory},
	contracts.EventAutomationDue: {
		contracts.DomainAutomations,
		contracts.DomainSessions, contracts.DomainRuns, contracts.DomainQueue, contracts.DomainMessages,
	},

	contracts.EventProjectsChanged:              {contracts.DomainProjects},
	contracts.EventProviderConfigurationChanged: {contracts.DomainCustomProviders, contracts.DomainProviders, contracts.DomainModels, contracts.DomainModelCatalog, contracts.DomainSettings, contracts.DomainProjects, contracts.DomainUserResources},
	contracts.EventSessionStorageRestored:       {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainRuns, contracts.DomainContextUsage, contracts.DomainQueue, contracts.DomainChanges, contracts.DomainTerminals},
	contracts.EventSubagentSettingsChanged:      {contracts.DomainSettings, contracts.DomainUserResources},
	contracts.EventUserResourcesChanged:         {contracts.DomainUserResources},
	contracts.EventStorageChanged:               {contracts.DomainRuntime},
	contracts.EventProvidersChanged:             {contracts.DomainCustomProviders, contracts.DomainModelCatalog},
	contracts.EventProjectModelsChanged:         {contracts.DomainProjects},
	contracts.EventCatalogChanged:               {contracts.DomainModelCatalog},

	contracts.EventSessionUpdated: sessionState,

	contracts.EventGoalChanged: sessionState,

	contracts.EventModelRetryUpdated: sessionState,

	contracts.EventMessageChanged: messageState,
	contracts.EventMessageDelta:   messageState,

	contracts.EventContextCompacting:         {contracts.DomainRuns, contracts.DomainMessages},
	contracts.EventContextCompactionFinished: {contracts.DomainRuns, contracts.DomainMessages, contracts.DomainContextUsage},

	contracts.EventTaskChanged: {contracts.DomainBackgroundTasks},

	contracts.EventHookFinished: messageState,
	contracts.EventFileRead:     {contracts.DomainFiles},

	contracts.EventAttachmentsImported: {contracts.DomainAttachments},
	contracts.EventAttachmentsReleased: {contracts.DomainAttachments},

	contracts.EventTerminalAccessChanged: {contracts.DomainTerminals},
	contracts.EventTerminalCreated:       {contracts.DomainTerminals},
	contracts.EventTerminalClosed:        {contracts.DomainTerminals},
	contracts.EventTerminalExited:        {contracts.DomainTerminals},
	contracts.EventTerminalResized:       {contracts.DomainTerminals},

	contracts.EventBackgroundInstall: {contracts.DomainSettings},
	contracts.EventBackgroundAdjust:  {contracts.DomainSettings},
	contracts.EventBackgroundRemove:  {contracts.DomainSettings},

	contracts.EventSessionNavigated: {contracts.DomainSessions, contracts.DomainMessages, contracts.DomainContextUsage, contracts.DomainChanges, contracts.DomainRuns},

	contracts.EventStorageUnavailable: sessionState,

	contracts.EventInputRequested: messageState,
	contracts.EventInputAnswered:  messageState,

	contracts.EventSessionsAutoArchived: sessionState,

	contracts.EventGitRefsChanged:       {contracts.DomainProjects, contracts.DomainRepoRefs, contracts.DomainSessions},
	contracts.EventProjectFilesChanged:  {contracts.DomainProjects, contracts.DomainFiles, contracts.DomainRepoRefs},
	contracts.EventSessionNamingFailed:  {},
	contracts.EventModelRequestRecorded: {},
	contracts.EventTerminalChanged:      {},
}

func changedDomains(kind contracts.EventKind) []contracts.Domain { return eventDomains[kind] }
