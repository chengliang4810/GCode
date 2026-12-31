package contracts

import "errors"

var ErrSettingsChanged = errors.New("settings changed elsewhere; review the current settings and try again")

const DefaultAgentConcurrency = 9

const DefaultTranscriptWidth = 800

const DefaultGlassSurface = "Frosted"

const DefaultThreadNamingModel = "current-model"

// Normalize fills unset choices and bounds the conversation font size.
func (s *Settings) Normalize() {
	p := &s.Appearance
	if p.TranscriptFont == "" {
		p.TranscriptFont = "system"
	}
	if p.TranscriptFontSize == 0 {
		p.TranscriptFontSize = 15
	}
	p.TranscriptFontSize = min(22, max(13, p.TranscriptFontSize))
	switch p.TranscriptDensity {
	case "compact", "relaxed", "comfortable":
	default:
		p.TranscriptDensity = "comfortable"
	}
	if p.TranscriptWidth <= 0 {
		p.TranscriptWidth = DefaultTranscriptWidth
	}
	if s.Appearance.Surface == "" {
		s.Appearance.Surface = DefaultGlassSurface
	}
	if s.Appearance.ThinkingDisplay == "" {
		s.Appearance.ThinkingDisplay = "hidden"
	}
	if s.Revision == 0 {
		s.Revision = 1
	}
	if s.General.ThreadNamingModel == "" {
		s.General.ThreadNamingModel = DefaultThreadNamingModel
	}
}

func (g GeneralSettings) SubagentConcurrencyLimit() int {
	if g.SubagentConcurrency < 1 {
		return DefaultAgentConcurrency
	}
	return g.SubagentConcurrency
}

func DefaultSettings() Settings {
	settings := Settings{
		Subagents: DefaultSubagentProfiles(),
		Appearance: AppearanceSettings{
			ActivityIndicator: DefaultActivityIndicator, RenderMath: true, MathFont: "Fira Math", MathScale: 100,
			Mode: "dark", LightThemeID: "gcode-light", DarkThemeID: "gcode-dark", Accent: "theme", EffortTheme: EffortThemePurple,
			Font: "system", FontSize: 13, CodeFont: "Ioskeley Mono", CodeFontSize: 13, TerminalFont: "system", TerminalFontSize: 13,
			MotionPreference: "system", BackgroundEffect: "none",
			BackgroundAdjustment: BackgroundAdjustment{FocalX: .5, FocalY: .5, Zoom: 1},
		},
		General: GeneralSettings{
			Language: "zh-CN", SendBehavior: "enter", ActiveTurnSendBehavior: DeliverySteer,
			SubagentConcurrency: DefaultAgentConcurrency,
		},
		Notifications: NotificationSettings{Errors: true, Enabled: true, Completion: true, Questions: true, Sound: true},
		Files:         FileSettings{AutosaveDelay: 900, LineNumbers: true},
		Shortcuts: []Shortcut{
			{ID: "newSession", Label: "New session", Keys: "Mod+N", Group: "Navigation"},
			{ID: "commandPalette", Label: "Command palette", Keys: "Mod+K", Group: "Navigation"},
			{ID: "settings", Label: "Open settings", Keys: "Mod+,", Group: "Navigation"},
			{ID: "toggleSidebar", Label: "Toggle sidebar", Keys: "Mod+B", Group: "Panels"},
			{ID: "files", Label: "Toggle files", Keys: "Mod+Shift+E", Group: "Panels"},
			{ID: "terminal", Label: "Toggle terminal", Keys: "Mod+J", Group: "Panels"},
			{ID: "find", Label: "Find in conversation", Keys: "Mod+F", Group: "Conversation"},
			{ID: "stop", Label: "Stop agent", Keys: "Escape", Group: "Conversation"},
		},
		SidebarWidth: 256, FilesWidth: 286, RightPaneWidth: 520, SidebarGrouping: "projects", ShowIcons: true,
	}
	settings.Normalize()
	return settings
}

func (s Settings) Validate() error {
	switch s.Appearance.ThinkingDisplay {
	case "hidden", "collapsed", "auto":
	default:
		return errors.New("unsupported thinking display mode")
	}
	if err := ValidateHookRules(s.Hooks); err != nil {
		return err
	}
	if s.General.SubagentConcurrency < 0 {
		return errors.New("subagent concurrency cannot be negative")
	}
	if err := ValidateWorktreeBranchPrefix(s.General.WorktreeBranchPrefix); err != nil {
		return err
	}
	if err := s.General.ValidateRetention(); err != nil {
		return err
	}
	return ValidateSubagentProfiles(s.Subagents)
}
