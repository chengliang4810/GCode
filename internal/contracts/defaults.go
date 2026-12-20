package contracts

import (
	"errors"
	"math"
	"runtime"
)

var ErrSettingsChanged = errors.New("settings changed elsewhere; review the current settings and try again")

// PrepareUpdate checks a private draft against the current settings while
// the host holds its write lock. Only background.* owns the asset and crop.
func (s *Settings) PrepareUpdate(current Settings) error {
	if s.Revision != current.Revision {
		return ErrSettingsChanged
	}
	if err := s.AdvanceRevision(); err != nil {
		return err
	}
	s.Normalize()
	s.restoreCredentials(current)
	s.Appearance.Background = current.Appearance.Background
	s.Appearance.BackgroundName = current.Appearance.BackgroundName
	s.Appearance.BackgroundAssetRef = current.Appearance.BackgroundAssetRef
	s.Appearance.BackgroundAdjustment = current.Appearance.BackgroundAdjustment
	return nil
}

func (s *Settings) AdvanceRevision() error {
	if s.Revision == math.MaxUint64 {
		return errors.New("settings revision exhausted")
	}
	s.Revision++
	return nil
}

const DefaultAgentConcurrency = 9

// 未设置时采用的选择。默认值只在这两处定义一次，设置页、引擎和读盘归一化
// 都从这里取，避免默认值改了一处、另一处仍留着旧字面量。
const DefaultThreadNamingModel = "current-model"

// Normalize 让从未保存过的选择取当前默认值。旧设置文件里缺字段时读到的是
// 空串，直接显示会让选择器空白；这里把空值和认不出的值补成默认值。已经存下的
// 合法值一律不动："first-message" 和自定义命名模型都是用户做过的选择，即便
// 那个值曾经也是默认值。
func (s *Settings) Normalize() {
	if s.General.Shell == "" {
		s.General.Shell = DefaultShell()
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

func DefaultShell() string {
	if runtime.GOOS == "windows" {
		return "powershell"
	}
	return "bash"
}

func DefaultSettings() Settings {
	settings := Settings{
		Revision:   1,
		Subagents:  DefaultSubagentProfiles(),
		Appearance: AppearanceSettings{ActivityIndicator: DefaultActivityIndicator, RenderMath: true, MathFont: "Fira Math", MathScale: 100, Mode: "dark", ThemeID: "gcode-dark", LightThemeID: "gcode-light", DarkThemeID: "gcode-dark", Accent: "theme", EffortTheme: EffortThemePurple, Surface: "theme", Font: "Geist", FontSize: 14, CodeFont: "Geist Mono", CodeFontSize: 12, TerminalFont: "Geist Mono", TerminalFontSize: 13, TranscriptWidth: 736, BackgroundEffect: "none"},
		General: GeneralSettings{
			Language: "zh-CN", SendBehavior: "enter", ActiveTurnSendBehavior: DeliverySteer, StopWithEscape: true,
			ThreadNamingModel: DefaultThreadNamingModel, SubagentConcurrency: DefaultAgentConcurrency,
		},
		Notifications: NotificationSettings{Errors: true, Enabled: true, Completion: true, Questions: true, Sound: false},
		Files:         FileSettings{Autosave: true, AutosaveDelay: 900, LineNumbers: true},
		Shortcuts: []Shortcut{
			{ID: "newSession", Label: "New session", Keys: "Mod+N", Group: "Navigation"},
			{ID: "commandPalette", Label: "Command palette", Keys: "Mod+K", Group: "Navigation"},
			{ID: "settings", Label: "Open settings", Keys: "Mod+,", Group: "Navigation"},
			{ID: "toggleSidebar", Label: "Toggle sidebar", Keys: "Mod+B", Group: "Panels"},
			{ID: "files", Label: "Toggle files", Keys: "Mod+Shift+E", Group: "Panels"},
			{ID: "terminal", Label: "Toggle terminal", Keys: "Mod+J", Group: "Panels"},
			{ID: "find", Label: "Find in conversation", Keys: "Mod+F", Group: "Conversation"},
			{ID: "stop", Label: "Stop agent", Keys: "Escape", Group: "Conversation"},
		}, SidebarWidth: 256, FilesWidth: 286, RightPaneWidth: 520, SidebarGrouping: "projects", ShowIcons: true,
	}
	settings.Appearance.MotionPreference = "system"
	settings.Appearance.BackgroundAdjustment = BackgroundAdjustment{FocalX: .5, FocalY: .5, Zoom: 1}
	settings.Appearance.ThemeID = ""
	settings.General.StopWithEscape = false
	settings.Files.Autosave = false
	settings.Notifications.Sound = true
	settings.Appearance.PauseInBackground = false
	settings.Normalize()
	return settings
}

func (s Settings) Validate() error {
	switch s.General.Shell {
	case "bash", "powershell":
	default:
		return errors.New("unsupported shell")
	}
	switch s.Appearance.ThinkingDisplay {
	case "hidden", "collapsed", "auto":
	default:
		return errors.New("unsupported thinking display mode")
	}
	if err := s.General.WebSearch.Validate(); err != nil {
		return err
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
