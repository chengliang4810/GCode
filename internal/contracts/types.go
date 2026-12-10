// Package contracts defines versioned, framework-independent desktop data.
package contracts

import (
	"context"
	"strings"
	"time"

	"gcode/internal/model"
	"gcode/internal/privacy"
)

const SchemaVersion = 1

// RemoteProtocolVersion is the wire protocol the remote adapter speaks. It is a
// protocol fact, not a storage fact: SchemaVersion keeps the persisted meaning.
// RM4 turned it over from 1 to 2 in one commit with the frame shapes; there is
// deliberately no downgrade branch (AGENTS.md §1, protocol §11.1).
const RemoteProtocolVersion = 2

type SessionStatus string

const (
	Idle          SessionStatus = "idle"
	Working       SessionStatus = "working"
	AwaitingInput SessionStatus = "awaitingInput"
	Errored       SessionStatus = "errored"
)

type Snapshot struct {
	TeamTemplateChoices map[string][]TeamTemplate      `json:"teamTemplateChoices,omitempty"`
	TeamRuns            []TeamRun                      `json:"teamRuns,omitempty"`
	TeamTemplates       []TeamTemplate                 `json:"teamTemplates,omitempty"`
	BackgroundTasks     []BackgroundTask               `json:"backgroundTasks,omitempty"`
	Automations         []Automation                   `json:"automations"`
	AutomationRuns      []AutomationRun                `json:"automationRuns"`
	WorkflowRuns        []WorkflowRun                  `json:"workflowRuns"`
	WorkflowDefinitions []WorkflowDefinition           `json:"workflowDefinitions"`
	PrivacyModels       []privacy.ModelStatus          `json:"privacyModels"`
	Metrics             map[string]ConversationMetrics `json:"metrics"`
	ApplicationUsage    *ApplicationUsage              `json:"applicationUsage,omitempty"`
	Plugins             PluginState                    `json:"plugins"`
	UserResources       UserResourceState              `json:"userResources"`
	SkillImportPreview  *SkillImportPreview            `json:"skillImportPreview,omitempty"`
	Runtime             *RuntimeInfo                   `json:"runtime,omitempty"`
	VirtualRoutes       []VirtualRoute                 `json:"virtualRoutes,omitempty"`
	CustomProviders     []ProviderConfiguration        `json:"customProviders,omitempty"`
	Integrations        IntegrationState               `json:"integrations"`
	ModelCatalog        ModelCatalogState              `json:"modelCatalog"`
	AppshotCapabilities AppshotCapabilities            `json:"appshotCapabilities"`
	ThemeLibrary        []ThemeLibraryEntry            `json:"themeLibrary"`
	ThemeImport         *ThemeImportPreview            `json:"themeImport,omitempty"`
	SchemaVersion       int                            `json:"schemaVersion"`
	Revision            uint64                         `json:"revision"`
	User                User                           `json:"user"`
	Capabilities        Capabilities                   `json:"capabilities"`
	Projects            []Project                      `json:"projects"`
	Devices             []Device                       `json:"devices"`
	Sessions            []Session                      `json:"sessions"`
	SessionGroups       []SessionGroup                 `json:"sessionGroups,omitempty"`
	Messages            map[string][]Message           `json:"messages"`
	Models              []Model                        `json:"models"`
	Providers           []Provider                     `json:"providers"`
	Settings            Settings                       `json:"settings"`
	Files               []File                         `json:"files"`
	Changes             []Change                       `json:"changes"`
	Commits             []Commit                       `json:"commits"`
	RepoRefs            map[string]RepoRefs            `json:"repoRefs,omitempty"`
	Terminals           []Terminal                     `json:"terminals"`
	Queue               []QueuedMessage                `json:"queue"`
	Runs                []Run                          `json:"runs"`
	ModelRequests       []ModelRequest                 `json:"modelRequests"`
	Account             Account                        `json:"account"`
	Appshots            []Attachment                   `json:"appshots"`
	Attachments         []Attachment                   `json:"attachments"`
	Update              Update                         `json:"update"`

	ContextUsage map[string]ContextUsage `json:"contextUsage"`
}

type BackgroundTask struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"sessionId"`
	Title      string    `json:"title"`
	Status     string    `json:"status"`
	Command    string    `json:"command,omitempty"`
	StartedAt  time.Time `json:"startedAt,omitzero"`
	FinishedAt time.Time `json:"finishedAt,omitzero"`
	ExitCode   int       `json:"exitCode,omitempty"`
	Error      string    `json:"error,omitempty"`
}

type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Initials string `json:"initials"`
	SignedIn bool   `json:"signedIn"`
}
type Capabilities struct {
	Appshots bool `json:"appshots"`
	Cloud    bool `json:"cloud"`
	Browser  bool `json:"browser"`
	Voice    bool `json:"voice"`
}
type Project struct {
	FilesState      LoadStatus `json:"filesState,omitempty"`
	FilesError      string     `json:"filesError,omitempty"`
	PullRequestsURL string     `json:"pullRequestsUrl,omitempty"`
	GitDetected     bool       `json:"gitDetected"`
	CloudRepository string     `json:"cloudRepository,omitempty"`
	DefaultBranch   string     `json:"defaultBranch,omitempty"`
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	Path            string     `json:"path"`
	DeviceID        string     `json:"deviceId"`
	Icon            string     `json:"icon"`
	Branch          string     `json:"branch"`
	Branches        []string   `json:"branches"`
	Worktrees       []Worktree `json:"worktrees"`
}
type Worktree struct {
	BaseRef string `json:"baseRef,omitempty"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	Branch  string `json:"branch"`
}
type Device struct {
	Version      string    `json:"version,omitempty"`
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Platform     string    `json:"platform"`
	Architecture string    `json:"architecture"`
	Status       string    `json:"status"`
	Current      bool      `json:"current"`
	LastSeen     time.Time `json:"lastSeen"`
}
type Session struct {
	TeamID            string                     `json:"teamId,omitempty"`
	TeamMemberID      string                     `json:"teamMemberId,omitempty"`
	ModelRetry        *model.RetryStatus         `json:"modelRetry,omitempty"`
	StorageRootID     string                     `json:"storageRootId"`
	StorageError      string                     `json:"storageError,omitempty"`
	Goal              *SessionGoal               `json:"goal,omitempty"`
	ParentRunID       string                     `json:"parentRunId,omitempty"`
	SubagentType      string                     `json:"subagentType,omitempty"`
	CreationRequestID string                     `json:"creationRequestId,omitempty"`
	CWD               string                     `json:"cwd,omitempty"`
	SourceContext     *ConversationSourceContext `json:"sourceContext,omitempty"`
	ParentSessionID   string                     `json:"parentSessionId,omitempty"`
	SideChat          bool                       `json:"sideChat"`
	ID                string                     `json:"id"`
	Title             string                     `json:"title"`
	ProjectID         string                     `json:"projectId"`
	DeviceID          string                     `json:"deviceId"`
	ModelID           string                     `json:"modelId"`
	ReasoningLevel    string                     `json:"reasoningLevel"`
	Branch            string                     `json:"branch"`
	WorktreeID        string                     `json:"worktreeId"`
	WorktreeMissing   bool                       `json:"worktreeMissing,omitempty"`
	Status            SessionStatus              `json:"status"`
	Unread            bool                       `json:"unread"`
	Pinned            bool                       `json:"pinned"`
	Archived          bool                       `json:"archived"`
	PinOrder          int                        `json:"pinOrder"`
	GroupID           string                     `json:"groupId,omitempty"`
	GroupOrder        int                        `json:"groupOrder"`
	ProjectOrder      int                        `json:"projectOrder"`
	CreatedAt         time.Time                  `json:"createdAt"`
	UpdatedAt         time.Time                  `json:"updatedAt"`
	LastOutcome       string                     `json:"lastOutcome"`
	RunningSubagents  int                        `json:"runningSubagents"`
	// WorkflowActivated records that the user turned the workflow feature on
	// for this session. Activation is one way: compacting the conversation
	// does not take it away.
	WorkflowActivated bool `json:"workflowActivated,omitempty"`
	// TitlePlaceholder marks the list label of an unnamed conversation. It is
	// cleared when the host accepts an initial title or the user names it.
	TitlePlaceholder bool `json:"titlePlaceholder,omitempty"`
}

// SetInitialTitle replaces an unnamed conversation's list label with up to 48
// characters of display text. An explicit or previously generated title wins.
func (s *Session) SetInitialTitle(text string) bool {
	if !s.TitlePlaceholder {
		return false
	}
	title := []rune(strings.TrimSpace(text))
	if len(title) == 0 {
		return false
	}
	s.Title = string(title[:min(48, len(title))])
	s.TitlePlaceholder = false
	return true
}

// TopLevel reports whether the session is a conversation the user started on
// their own. Forks, side chats, subagent tasks and workflow instances belong to
// another session, so only top-level ones take a place in the conversation list
// and manual ordering.
func (s Session) TopLevel() bool {
	return s.ParentSessionID == "" && !s.SideChat && s.SubagentType == "" && s.TeamID == ""
}

type SessionGroup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Order int    `json:"order"`
}
type Message struct {
	RequestID      string            `json:"requestId,omitempty"`
	ModelID        string            `json:"modelId,omitempty"`
	ContinuationOf string            `json:"continuationOf,omitempty"`
	DurationMS     int64             `json:"durationMs,omitempty"`
	ID             string            `json:"id"`
	SessionID      string            `json:"sessionId"`
	TurnID         string            `json:"turnId"`
	Role           string            `json:"role"`
	CreatedAt      time.Time         `json:"createdAt"`
	Blocks         []Block           `json:"blocks"`
	Streaming      bool              `json:"streaming"`
	Usage          Usage             `json:"usage"`
	FileChanges    []ReplyFileChange `json:"fileChanges,omitempty"`
}

// Block is a tagged union. Exactly the payload matching Kind is populated.
type Block struct {
	Hook       *HookRecord `json:"hook,omitempty"`
	Annotation *Annotation `json:"annotation,omitempty"`
	ID         string      `json:"id"`
	Kind       string      `json:"kind"`
	Text       string      `json:"text,omitempty"`
	Language   string      `json:"language,omitempty"`
	Tool       *ToolCall   `json:"tool,omitempty"`
	Question   *Question   `json:"question,omitempty"`
	Todos      []Todo      `json:"todos,omitempty"`
	Subagent   *Subagent   `json:"subagent,omitempty"`
	Attachment *Attachment `json:"attachment,omitempty"`
	Artifact   *Artifact   `json:"artifact,omitempty"`
}
type ToolCall struct {
	Kind       ToolKind   `json:"kind,omitempty"`
	Args       string     `json:"args,omitempty"`
	Language   string     `json:"language,omitempty"`
	IsError    bool       `json:"isError"`
	ExitCode   *int       `json:"exitCode,omitempty"`
	Diff       *Change    `json:"diff,omitempty"`
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Summary    string     `json:"summary"`
	Command    string     `json:"command"`
	Path       string     `json:"path"`
	Status     string     `json:"status"`
	Output     string     `json:"output"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	// ReadLines is how many text lines a Read returned. It stays zero for
	// image reads and failed reads, which have no line window.
	ReadLines int `json:"readLines,omitempty"`
	// SessionReadPage counts pages from the newest page of a linked conversation.
	SessionReadPage int `json:"sessionReadPage,omitempty"`
	// TaskID and TaskStatus describe the task being inspected, independently
	// of whether the TaskOutput call itself completed successfully.
	TaskID       string       `json:"taskId,omitempty"`
	TaskStatus   string       `json:"taskStatus,omitempty"`
	GoalSnapshot *SessionGoal `json:"goalSnapshot,omitempty"`
}
type Question struct {
	ID       string           `json:"id"`
	Pages    []QuestionPage   `json:"pages"`
	Answers  []QuestionAnswer `json:"answers,omitempty"`
	Resolved bool             `json:"resolved"`
}
type QuestionPage struct {
	Question    string           `json:"question"`
	Header      string           `json:"header"`
	Options     []QuestionOption `json:"options"`
	MultiSelect bool             `json:"multiSelect"`
}
type QuestionOption struct {
	Label       string `json:"label"`
	Description string `json:"description"`
	Preview     string `json:"preview,omitempty"`
}
type QuestionAnswer struct {
	Options []string `json:"options,omitempty"`
	Text    string   `json:"text,omitempty"`
}
type Todo struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	Status     string `json:"status"`
	WaitReason string `json:"waitReason,omitempty"`
}
type Subagent struct {
	Background     bool                   `json:"background,omitempty"`
	ID             string                 `json:"id"`
	SessionID      string                 `json:"sessionId"`
	Name           string                 `json:"name"`
	Task           string                 `json:"task"`
	Status         string                 `json:"status"`
	Summary        string                 `json:"summary"`
	ModelID        string                 `json:"modelId,omitempty"`
	ReasoningLevel string                 `json:"reasoningLevel,omitempty"`
	ModelDecision  *SubagentModelDecision `json:"modelDecision,omitempty"`
}

// SubagentModelDecision records the requested selection and the model that
// actually served the task. A reason explains a substitution or fallback.
type SubagentModelDecision struct {
	RequestedModel  string `json:"requestedModel,omitempty"`
	RequestedEffort string `json:"requestedEffort,omitempty"`
	ActualModel     string `json:"actualModel,omitempty"`
	ActualEffort    string `json:"actualEffort,omitempty"`
	Reason          string `json:"reason,omitempty"`
}
type Attachment struct {
	LocalPath     string `json:"localPath,omitempty"`
	StorageRootID string `json:"storageRootId,omitempty"`
	ID            string `json:"id"`
	Name          string `json:"name"`
	MIME          string `json:"mime"`
	Size          int64  `json:"size"`
	Width         int    `json:"width"`
	Height        int    `json:"height"`
	AssetRef      string `json:"assetRef"`
	Status        string `json:"status"`
	SourceApp     string `json:"sourceApp,omitempty"`
	WindowTitle   string `json:"windowTitle,omitempty"`
}
type Artifact struct {
	Source   string  `json:"source"`
	AssetRef string  `json:"assetRef"`
	Width    float64 `json:"width"`
	Height   float64 `json:"height"`
	Baseline float64 `json:"baseline"`
}
type Usage struct {
	InputTokens   int     `json:"inputTokens"`
	OutputTokens  int     `json:"outputTokens"`
	CachedTokens  int     `json:"cachedTokens"`
	ContextTokens int     `json:"contextTokens"`
	ContextLimit  int     `json:"contextLimit"`
	Cost          float64 `json:"cost"`
}

// Run status values. Stopping is transient: it only exists between an accepted
// stop request and the run settling, so clients must not assume they observe it.
const (
	RunStatusRunning     = "running"
	RunStatusStopping    = "stopping"
	RunStatusCompleted   = "completed"
	RunStatusFailed      = "failed"
	RunStatusInterrupted = "interrupted"
)

// Finish reasons explain why a run settled. Canceled covers every cancellation
// the user did not request for that run, such as host shutdown or archive.
const (
	FinishReasonStop     = "stop"
	FinishReasonUserStop = "userStop"
	FinishReasonCanceled = "canceled"
	FinishReasonError    = "error"
)

type Run struct {
	TeamID               string          `json:"teamId,omitempty"`
	RequestID            string          `json:"requestId,omitempty"`
	DurationMS           int64           `json:"durationMs"`
	Summary              ActivitySummary `json:"summary"`
	ID                   string          `json:"id"`
	SessionID            string          `json:"sessionId"`
	Status               string          `json:"status"`
	Compacting           bool            `json:"compacting,omitempty"`
	CompactionDiagnostic string          `json:"compactionDiagnostic,omitempty"`
	FinishReason         string          `json:"finishReason"`
	Error                string          `json:"error,omitempty"`
	OutputFile           string          `json:"outputFile,omitempty"`
	StartedAt            time.Time       `json:"startedAt"`
	FinishedAt           *time.Time      `json:"finishedAt,omitempty"`
}
type QueuedMessage struct {
	RequestID      string       `json:"requestId,omitempty"`
	Prompt         string       `json:"prompt"`
	Source         string       `json:"source,omitempty"`
	Delivery       string       `json:"delivery"`
	Annotations    []Annotation `json:"annotations,omitempty"`
	ModelID        string       `json:"modelId,omitempty"`
	ReasoningLevel string       `json:"reasoningLevel,omitempty"`
	DeviceID       string       `json:"deviceId,omitempty"`
	Branch         string       `json:"branch,omitempty"`
	WorktreeID     string       `json:"worktreeId,omitempty"`
	ID             string       `json:"id"`
	SessionID      string       `json:"sessionId"`
	Text           string       `json:"text"`
	Attachments    []Attachment `json:"attachments"`
	CreatedAt      time.Time    `json:"createdAt"`
}
type Model struct {
	ID              string        `json:"id"`
	ProviderID      string        `json:"providerId"`
	Label           string        `json:"label"`
	Description     string        `json:"description"`
	ReasoningLevels []string      `json:"reasoningLevels"`
	ContextLimit    int           `json:"contextLimit"`
	Options         []ModelOption `json:"options"`
}
type ModelOption struct {
	ID            string            `json:"id"`
	Label         string            `json:"label"`
	Choices       []string          `json:"choices"`
	ChoiceLabels  map[string]string `json:"choiceLabels,omitempty"`
	DefaultChoice string            `json:"defaultChoice"`
}
type Provider struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Logo    string   `json:"logo"`
	Status  string   `json:"status"`
	Account string   `json:"account"`
	Enabled bool     `json:"enabled"`
	Models  []string `json:"models"`
}

// AgentIslandSettings contains only user preferences; task state remains in the core.
type AgentIslandSettings struct {
	SubtleReminders bool   `json:"subtleReminders"`
	DisplayTarget   string `json:"displayTarget"`
	Mascot          string `json:"mascot"`
	SoundEnabled    bool   `json:"soundEnabled"`
	StartSound      string `json:"startSound"`
	AttentionSound  string `json:"attentionSound"`
	CompleteSound   string `json:"completeSound"`
	ErrorSound      string `json:"errorSound"`
	SelectSound     string `json:"selectSound"`
}

type Settings struct {
	PromptOptimizer PromptOptimizerSettings `json:"promptOptimizer"`
	MenuBar         bool                    `json:"menuBar"`
	Island          AgentIslandSettings     `json:"island"`
	AgentIsland     bool                    `json:"agentIsland"`
	Privacy         privacy.Settings        `json:"privacy"`
	Hooks           []HookRule              `json:"hooks"`
	Subagents       []SubagentProfile       `json:"subagents"`
	ModelPicker     ModelPickerSettings     `json:"modelPicker"`
	Appearance      AppearanceSettings      `json:"appearance"`
	General         GeneralSettings         `json:"general"`
	Personalization PersonalizationSettings `json:"personalization"`
	Notifications   NotificationSettings    `json:"notifications"`
	Files           FileSettings            `json:"files"`
	Appshots        AppshotSettings         `json:"appshots"`
	Shortcuts       []Shortcut              `json:"shortcuts"`
	// WorkflowMode is the global workflow mode: disabled, onDemand or
	// alwaysOn. It is the default for new sessions, not a ceiling.
	WorkflowMode    string  `json:"workflowMode"`
	SidebarWidth    float64 `json:"sidebarWidth"`
	FilesWidth      float64 `json:"filesWidth"`
	RightPaneWidth  float64 `json:"rightPaneWidth"`
	TerminalHeight  float64 `json:"terminalHeight"`
	SidebarGrouping string  `json:"sidebarGrouping"`
	ShowIcons       bool    `json:"showIcons"`
}

// PersonalizationSettings holds opt-in agent-behavior features. Memory stays
// off by default: it persists facts about the user across sessions, so it only
// runs after an explicit choice in Settings.
type PersonalizationSettings struct {
	MemoryEnabled bool `json:"memoryEnabled"`
}

// EffortTheme names the device-local palette of the reasoning-effort slider.
// Design owns the colors; the typed values keep settings persistence and the
// appearance page on one vocabulary.
type EffortTheme string

const (
	EffortThemeAccent     EffortTheme = "accent"
	EffortThemePurple     EffortTheme = "purple"
	EffortThemeTerracotta EffortTheme = "terracotta"
	EffortThemeDeepBlue   EffortTheme = "deepBlue"
	EffortThemeSkyBlue    EffortTheme = "skyBlue"
	EffortThemeAurora     EffortTheme = "aurora"
	EffortThemeSilver     EffortTheme = "silver"
	EffortThemeGold       EffortTheme = "gold"
)

// EffortThemeValues lists the presets in appearance-page order.
func EffortThemeValues() []EffortTheme {
	return []EffortTheme{
		EffortThemeAccent, EffortThemePurple, EffortThemeTerracotta, EffortThemeDeepBlue,
		EffortThemeSkyBlue, EffortThemeAurora, EffortThemeSilver, EffortThemeGold,
	}
}

// NormalizeEffortTheme returns the selected preset or the default for an
// unsupported value.
func NormalizeEffortTheme(theme EffortTheme) EffortTheme {
	switch theme {
	case EffortThemeAccent, EffortThemePurple, EffortThemeTerracotta, EffortThemeDeepBlue,
		EffortThemeSkyBlue, EffortThemeAurora, EffortThemeSilver, EffortThemeGold:
		return theme
	}
	return EffortThemePurple
}

const DefaultActivityIndicator = "Slide"

type AppearanceSettings struct {
	MotionPreference     string               `json:"motionPreference"`
	PauseInBackground    bool                 `json:"pauseInBackground"`
	WallpaperColors      bool                 `json:"wallpaperColors"`
	RenderMath           bool                 `json:"renderMath"`
	MathFont             string               `json:"mathFont"`
	MathScale            float64              `json:"mathScale"`
	Mode                 string               `json:"mode"`
	ThemeID              string               `json:"themeId"`
	LightThemeID         string               `json:"lightThemeId"`
	DarkThemeID          string               `json:"darkThemeId"`
	Accent               string               `json:"accent"`
	EffortTheme          EffortTheme          `json:"effortTheme"`
	Surface              string               `json:"surface"`
	Font                 string               `json:"font"`
	FontSize             float64              `json:"fontSize"`
	CodeFont             string               `json:"codeFont"`
	CodeFontSize         float64              `json:"codeFontSize"`
	TerminalFont         string               `json:"terminalFont"`
	TerminalFontSize     float64              `json:"terminalFontSize"`
	TranscriptWidth      float64              `json:"transcriptWidth"`
	Background           string               `json:"background"`
	BackgroundName       string               `json:"backgroundName"`
	BackgroundAssetRef   string               `json:"backgroundAssetRef"`
	BackgroundAdjustment BackgroundAdjustment `json:"backgroundAdjustment"`
	BackgroundEffect     string               `json:"backgroundEffect"`
	ReduceMotion         bool                 `json:"reduceMotion"`
	// ActivityIndicator names the loading plugin indicator shown in front of
	// a running tool group, by its Spinner.Name. The default is Slide.
	ActivityIndicator string `json:"activityIndicator"`
}

// WebSearchSettings configures the WebSearch tool's backend. The endpoint and
// token are separate from model providers on purpose: a search credential is
// never inherited from a model provider. An empty endpoint uses the built-in
// free service; an empty token sends no authorization header.
type WebSearchSettings struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint,omitempty"`
	Token    string `json:"token,omitempty"`
}

type GeneralSettings struct {
	PromptPrediction      bool           `json:"promptPrediction"`
	PredictionModel       ModelSelection `json:"predictionModel"`
	WorktreeBranchPrefix  string         `json:"worktreeBranchPrefix,omitempty"`
	AutoArchiveAfter      string         `json:"autoArchiveAfter,omitempty"`
	CallTrajectoryEnabled bool           `json:"callTrajectoryEnabled"`
	RecordModelWire       bool           `json:"recordModelWire"`
	// HierarchicalContext enables session-local, recoverable context folding.
	HierarchicalContext bool              `json:"hierarchicalContext"`
	WebSearch           WebSearchSettings `json:"webSearch"`
	OpenLinksExternally bool              `json:"openLinksExternally"`
	Language            string            `json:"language"`
	SendBehavior        string            `json:"sendBehavior"`
	// ActiveTurnSendBehavior is what a send does while the agent runs:
	// "steer" injects it into the live response, "queue" holds it for the
	// next turn. Empty reads as steer, the reference's default.
	ActiveTurnSendBehavior string `json:"activeTurnSendBehavior"`
	CompactMode            bool   `json:"compactMode"`
	AutoExpandToolGroups   bool   `json:"autoExpandToolGroups"`
	StopWithEscape         bool   `json:"stopWithEscape"`
	ThreadNamingModel      string `json:"threadNamingModel"`
	SubagentConcurrency    int    `json:"subagentConcurrency"`
}
type NotificationSettings struct {
	Errors      bool `json:"errors"`
	Enabled     bool `json:"enabled"`
	Completion  bool `json:"completion"`
	Questions   bool `json:"questions"`
	Sound       bool `json:"sound"`
	WhenFocused bool `json:"whenFocused"`
}
type FileSettings struct {
	Autosave      bool    `json:"autosave"`
	AutosaveDelay int     `json:"autosaveDelay"`
	ShowHidden    bool    `json:"showHidden"`
	WordWrap      bool    `json:"wordWrap"`
	LineNumbers   bool    `json:"lineNumbers"`
	FontSize      float64 `json:"fontSize"`
}
type AppshotSettings struct {
	Enabled       bool   `json:"enabled"`
	Destination   string `json:"destination"`
	Shortcut      string `json:"shortcut"`
	IncludeCursor bool   `json:"includeCursor"`
	Sound         bool   `json:"sound"`
}
type Shortcut struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Keys  string `json:"keys"`
	Group string `json:"group"`
}

// Event is one frame on a subscription. It does not repeat the protocol
// version: the client states it on every request and the handshake agrees on it,
// while Snapshot.SchemaVersion keeps the persisted-shape meaning.
type Event struct {
	ResourceID  string   `json:"resourceId,omitempty"`
	PluginID    string   `json:"pluginId,omitempty"`
	ComponentID string   `json:"componentId,omitempty"`
	ExitCode    *int     `json:"exitCode,omitempty"`
	Error       string   `json:"error,omitempty"`
	Message     *Message `json:"message,omitempty"`
	MessageID   string   `json:"messageId,omitempty"`
	BlockKind   string   `json:"blockKind,omitempty"`
	// Patch 是元数据事件的类型化增量。设了 Patch 就不要再带 Snapshot：
	// 一个事件只允许一种权威形状，客户端按帧种类选择应用路径。
	Patch     *PatchSet `json:"patch,omitempty"`
	EventID   string    `json:"eventId"`
	Sequence  uint64    `json:"sequence"`
	Revision  uint64    `json:"revision"`
	Kind      string    `json:"kind"`
	SessionID string    `json:"sessionId,omitempty"`
	RunID     string    `json:"runId,omitempty"`
	RequestID string    `json:"requestId,omitempty"`
	Text      string    `json:"text,omitempty"`
	Snapshot  *Snapshot `json:"snapshot,omitempty"`
	// FilesUnchanged makes this event's snapshot a partial projection: retain
	// the subscriber's existing Files. Initial/recovery snapshots are complete.
	FilesUnchanged          bool `json:"filesUnchanged,omitempty"`
	WorkflowRunsUnchanged   bool `json:"workflowRunsUnchanged,omitempty"`
	AutomationRunsUnchanged bool `json:"automationRunsUnchanged,omitempty"`
	// MessagesUnchanged 声明这一帧不携带任何会话正文：订阅没有会话 scope 时，
	// 快照里的 Messages 必然为空，而"空"在折叠语义里等于"所有会话都没有消息"。
	// 有 scope 的订阅者收到的正文只覆盖 scope 内的会话，两个订阅者的同一个空 map
	// 含义不同，所以由宿主说清楚哪一种是"没带"，客户端据此保留已持有的正文
	// （docs/contracts.md，帧折叠）。
	MessagesUnchanged bool `json:"messagesUnchanged,omitempty"`
	// CommandID 与 OK 只服务于 command.applied 送达回执帧（协议 §4.3）：回执回答
	// "客户端提交的那条命令有结果了"，它不描述任何状态，所以这类帧既没有 Patch
	// 也没有 Snapshot。OK 用指针而不是 bool，是因为其余每一种事件都为 nil 且不
	// 上线——否则每一帧都要多付 10 字节常量字段（R1/D1 按帧字节计）。
	CommandID string `json:"commandId,omitempty"`
	OK        *bool  `json:"ok,omitempty"`
}

// For a replacement, Attachments is the complete new list (nil or empty clears it).
// Annotations are carried forward from the original message.
type SendRequest struct {
	ReplaceMessageID string        `json:"replaceMessageId,omitempty"`
	Delivery         string        `json:"delivery"`
	Checkout         *CheckoutPlan `json:"checkout,omitempty"`
	Annotations      []Annotation  `json:"annotations,omitempty"`
	DeviceID         string        `json:"deviceId,omitempty"`
	Branch           string        `json:"branch,omitempty"`
	WorktreeID       string        `json:"worktreeId,omitempty"`
	ProjectID        string        `json:"projectId,omitempty"`
	SessionID        string        `json:"sessionId"`
	Text             string        `json:"text"`
	ModelID          string        `json:"modelId"`
	ReasoningLevel   string        `json:"reasoningLevel"`
	Attachments      []Attachment  `json:"attachments"`
	RequestID        string        `json:"requestId"`
}
type SessionUpdate struct {
	ReasoningLevel *string `json:"reasoningLevel,omitempty"`
	Branch         *string `json:"branch,omitempty"`
	DeviceID       *string `json:"deviceId,omitempty"`
	WorktreeID     *string `json:"worktreeId,omitempty"`
	ID             string  `json:"id"`
	Title          *string `json:"title,omitempty"`
	Pinned         *bool   `json:"pinned,omitempty"`
	Archived       *bool   `json:"archived,omitempty"`
	Unread         *bool   `json:"unread,omitempty"`
	PinOrder       *int    `json:"pinOrder,omitempty"`
	GroupID        *string `json:"groupId,omitempty"`
	GroupOrder     *int    `json:"groupOrder,omitempty"`
	ModelID        *string `json:"modelId,omitempty"`
}

// Command is a typed action envelope used by the application coordinator.
type Command struct {
	Team            *TeamCommand          `json:"team,omitempty"`
	Automation      *Automation           `json:"automation,omitempty"`
	QuestionAnswers []QuestionAnswer      `json:"questionAnswers,omitempty"`
	Plugin          *PluginInput          `json:"plugin,omitempty"`
	Resource        *ResourceInput        `json:"resource,omitempty"`
	Goal            *GoalInput            `json:"goal,omitempty"`
	GoalEdit        *GoalEditInput        `json:"goalEdit,omitempty"`
	VirtualRoute    *VirtualRoute         `json:"virtualRoute,omitempty"`
	Provider        *ProviderInput        `json:"provider,omitempty"`
	Reorder         *ReorderInput         `json:"reorder,omitempty"`
	Workflow        *WorkflowCommand      `json:"workflow,omitempty"`
	RequestID       string                `json:"requestId,omitempty"`
	Git             *GitRequest           `json:"git,omitempty"`
	ProjectCreate   *ProjectCreate        `json:"projectCreate,omitempty"`
	Integration     *IntegrationRequest   `json:"integration,omitempty"`
	Adjustment      *BackgroundAdjustment `json:"adjustment,omitempty"`
	TerminalSize    *TerminalSize         `json:"terminalSize,omitempty"`
	Kind            string                `json:"kind"`
	ID              string                `json:"id,omitempty"`
	SessionID       string                `json:"sessionId,omitempty"`
	ProjectID       string                `json:"projectId,omitempty"`
	Text            string                `json:"text,omitempty"`
	Name            string                `json:"name,omitempty"`
	Path            string                `json:"path,omitempty"`
	Enabled         bool                  `json:"enabled"`
	Version         uint64                `json:"version,omitempty"`
	Send            *SendRequest          `json:"send,omitempty"`
	Settings        *Settings             `json:"settings,omitempty"`
	Session         *SessionUpdate        `json:"session,omitempty"`
	Attachment      *Attachment           `json:"attachment,omitempty"`
	Checkout        *CheckoutPlan         `json:"checkout,omitempty"`
}

type TerminalSize struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}
type Service interface {
	Bootstrap(context.Context) (Snapshot, error)
	Snapshot(context.Context, ...string) (Snapshot, error)
	Execute(context.Context, Command) error
	Subscribe(context.Context, ...string) (<-chan Event, error)
	Close() error
}
