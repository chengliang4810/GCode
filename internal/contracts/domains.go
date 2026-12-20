package contracts

type Domain string

const (
	DomainSessions        Domain = "sessions"
	DomainSessionGroups   Domain = "sessionGroups"
	DomainMessages        Domain = "messages"
	DomainRuns            Domain = "runs"
	DomainQueue           Domain = "queue"
	DomainAutomations     Domain = "automations"
	DomainContextUsage    Domain = "contextUsage"
	DomainBackgroundTasks Domain = "backgroundTasks"
	DomainTerminals       Domain = "terminals"
	DomainProjects        Domain = "projects"
	DomainFiles           Domain = "files"
	DomainChanges         Domain = "changes"
	DomainCommits         Domain = "commits"
	DomainRepoRefs        Domain = "repoRefs"
	DomainModels          Domain = "models"
	DomainProviders       Domain = "providers"
	DomainSettings        Domain = "settings"
	DomainMetrics         Domain = "metrics"
	DomainAttachments     Domain = "attachments"
	DomainModelCatalog    Domain = "modelCatalog"
	DomainDevices         Domain = "devices"
	DomainCustomProviders Domain = "customProviders"
	DomainUserResources   Domain = "userResources"
	DomainRuntime         Domain = "runtime"
)

var AllDomains = []Domain{
	DomainSessions, DomainSessionGroups, DomainMessages, DomainRuns, DomainQueue,
	DomainAutomations, DomainContextUsage, DomainBackgroundTasks,
	DomainTerminals, DomainProjects, DomainFiles, DomainChanges, DomainCommits, DomainRepoRefs,
	DomainModels, DomainProviders, DomainSettings, DomainMetrics, DomainAttachments,
	DomainModelCatalog, DomainDevices, DomainCustomProviders, DomainUserResources, DomainRuntime,
}
