package desktop

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) editHook(hook *contracts.HookRule) {
	s := &a.capabilityUI
	s.setEditorError("")
	s.hook = contracts.HookRule{ID: "hook-" + rand.Text(), Event: contracts.HookPreToolUse, Type: "command", Enabled: true, TimeoutSeconds: 30}
	if hook != nil {
		s.hook = contracts.CloneHookRules([]contracts.HookRule{*hook})[0]
	}
	s.hookExec = s.hook.Args != nil
	s.hookEvent = string(s.hook.Event)
	args, _ := json.Marshal(s.hook.Args)
	s.hookArgs = string(args)
	if s.hook.Args == nil {
		s.hookArgs = "[]"
	}
	s.hookTimeout = strconv.FormatFloat(s.hook.TimeoutSeconds, 'g', -1, 64)
	headers, _ := json.Marshal(s.hook.Headers)
	s.hookHeaders = string(headers)
	if s.hook.Headers == nil {
		s.hookHeaders = "{}"
	}
	allowed, _ := json.Marshal(s.hook.AllowedEnvVars)
	s.hookAllowedEnv = string(allowed)
	if s.hook.AllowedEnvVars == nil {
		s.hookAllowedEnv = "[]"
	}
	s.hookInput = string(s.hook.ToolInput)
	resourceEditorVisibility(&s.hookOpen).Set(true)
}

func (a *App) hookSettings() {
	search := a.capabilityToolbar("Hooks", "Add hook", func() { a.editHook(nil) })
	ui.Dynamic(func() {
		a.transcriptUpdates().Get()
		query := search()
		found := 0
		for _, hook := range a.state.Settings.Hooks {
			title := hook.Name
			if title == "" {
				title = string(hook.Event)
			}
			if !matchesResource(query, title, string(hook.Event), hook.Command, hook.Matcher) {
				continue
			}
			found++
			detail := string(hook.Event) + ", " + hook.Type
			a.resourceRow("hook-"+hook.ID, title, detail, hook.Enabled, func() { a.editHook(&hook) }, func() {
				a.state.Settings.Hooks = contracts.CloneHookRules(a.state.Settings.Hooks)
				for i := range a.state.Settings.Hooks {
					if a.state.Settings.Hooks[i].ID == hook.ID {
						a.state.Settings.Hooks[i].Enabled = !hook.Enabled
					}
				}
				a.saveSettings()
			}, func() {
				a.confirmSettingsRemoval("hook", hook.ID, title)
			}, nil)
		}
		found += a.pluginComponentSettings("hooks", query)
		if found == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("No hooks")).Style(style.TextColor(a.palette.Muted))
		}
	})
	a.hookSettingsForm()
}

func (a *App) hookSettingsForm() {
	s := &a.capabilityUI
	title := func() string {
		title := "Add hook"
		if slices.ContainsFunc(a.state.Settings.Hooks, func(hook contracts.HookRule) bool { return hook.ID == s.hook.ID }) {
			title = "Edit hook"
		}
		return tr(title)
	}
	a.resourceEditor("hook-editor", title, resourceEditorVisibility(&s.hookOpen), func() bool { return s.pendingHookSave != nil }, func() {
		resourceText("hook-name", "Hook name", &s.hook.Name)
		options := make([]settingOption, 0, len(contracts.HookEvents()))
		for _, candidate := range contracts.HookEvents() {
			options = append(options, settingOption{string(candidate), string(candidate)})
		}
		event := ui.NewSignal(s.hookEvent)
		sel := designsystem.SelectSignal(event)
		sel.Trigger.Key("hook-event").Style(style.Width(style.Fill)).Label(tr("Hook event")).OnChange(func() {
			s.hookEvent = event.Peek()
			s.hook.Event = contracts.HookEvent(s.hookEvent)
		}).Children(func() {
			ui.Text(event.Get).Style(style.Grow(1))
			icon("alt-arrow-down", 13)
		})
		sel.Popup(func(panel ui.Element) {
			designsystem.SelectPopup(panel).Children(func() {
				// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				for _, option := range options {
					designsystem.SelectItem(sel.Item(option.value)).Label(tr("Hook event") + " " + option.value).Children(func() { ui.Text(option.label) })
				}
			})
		})
		resourceText("hook-matcher", "Matcher (regular expression)", &s.hook.Matcher)
		executionType := a.resourceSelect("hook-type", "Execution type", &s.hook.Type, []settingOption{
			{"command", "Command"}, {"http", "HTTP"}, {"prompt", "Prompt"}, {"agent", "Agent"}, {"mcp_tool", "MCP tool"},
		})
		ui.Dynamic(func() {
			switch executionType.Get() {
			case "command":
				direct := ui.NewSignal(s.hookExec)
				designsystem.Checkbox(&s.hookExec, tr("Execute program directly")).Key("hook-exec").OnChange(func() {
					direct.Set(s.hookExec)
				})
				ui.Dynamic(func() {
					if direct.Get() {
						resourceText("hook-command", "Executable", &s.hook.Command)
						resourceText("hook-args", "Arguments (JSON array)", &s.hookArgs)
					} else {
						resourceText("hook-command", "Shell command", &s.hook.Command)
						a.resourceSelect("hook-shell", "Shell", &s.hook.Shell, []settingOption{{"", "Default"}, {"bash", "Bash"}, {"powershell", "PowerShell"}})
					}
				})
				designsystem.Checkbox(&s.hook.Async, tr("Run asynchronously")).Key("hook-async")
				designsystem.Checkbox(&s.hook.AsyncRewake, tr("Wake agent after asynchronous hook")).Key("hook-async-rewake")
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Hooks execute local commands with your user permissions.")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
			case "http":
				resourceText("hook-url", "Hook URL", &s.hook.URL)
				resourceText("hook-headers", "Headers (JSON object)", &s.hookHeaders)
				resourceText("hook-allowed-env", "Allowed environment variables (JSON array)", &s.hookAllowedEnv)
			case "prompt", "agent":
				designsystem.TextArea(&s.hook.Prompt).Element.Key("hook-prompt").Style(style.Width(style.Fill), style.Height(120)).Label(tr("Hook prompt"))
				resourceText("hook-model", "Model alias", &s.hook.Model)
				designsystem.Checkbox(&s.hook.ContinueOnBlock, tr("Continue after block")).Key("hook-continue-block")
			case "mcp_tool":
				resourceText("hook-mcp-server", "MCP server", &s.hook.MCPServer)
				resourceText("hook-mcp-tool", "MCP tool name", &s.hook.ToolName)
				designsystem.TextArea(&s.hookInput).Element.Key("hook-mcp-input").Style(style.Width(style.Fill), style.Height(100)).Label(tr("MCP input (JSON)"))
			}
		})
		resourceText("hook-timeout", "Timeout seconds (0 = default)", &s.hookTimeout)
		resourceText("hook-status", "Status message", &s.hook.StatusMessage)
		resourceText("hook-condition", "Condition", &s.hook.If)
		a.resourceSelect("hook-on-failure", "On failure", &s.hook.OnFailure, []settingOption{{"", "Default"}, {"continue", "Continue"}, {"block", "Block"}})
		if s.hook.Source == "skill" {
			designsystem.Checkbox(&s.hook.Once, tr("Run once")).Key("hook-once")
		}
		ui.Show(func() bool {
			return !contracts.HookTypeSupported(contracts.HookEvent(event.Get()), executionType.Get())
		}, func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("This event does not support the selected hook type; execution will skip it.")).Style(style.TextColor(a.palette.Readable(a.palette.Warning)))
		})
	}, func() {
		hook, err := a.hookDraft()
		if err != nil {
			s.setEditorError(err.Error())
			return
		}
		hooks := contracts.CloneHookRules(a.state.Settings.Hooks)
		index := slices.IndexFunc(hooks, func(rule contracts.HookRule) bool { return rule.ID == hook.ID })
		if index < 0 {
			hooks = append(hooks, hook)
		} else {
			hooks[index] = hook
		}
		if err := contracts.ValidateHookRules(hooks); err != nil {
			s.setEditorError(err.Error())
			return
		}
		a.state.Settings.Hooks = hooks
		s.pendingHookSave = &contracts.CloneHookRules([]contracts.HookRule{hook})[0]
		s.setEditorError("")
		a.saveSettings()
	})
}

func (a *App) hookDraft() (contracts.HookRule, error) {
	s := &a.capabilityUI
	hook := s.hook
	timeout, err := strconv.ParseFloat(strings.TrimSpace(s.hookTimeout), 64)
	if err != nil || timeout < 0 || math.IsNaN(timeout) || math.IsInf(timeout, 0) {
		return hook, errors.New(a.t("Timeout must be a finite nonnegative number."))
	}
	hook.TimeoutSeconds = timeout
	hook.Args = nil
	switch hook.Type {
	case "command":
		if s.hookExec {
			hook.Args, err = parseStringArgs(s.hookArgs)
			if err != nil {
				return hook, err
			}
			if hook.Args == nil {
				hook.Args = []string{}
			}
			hook.Shell = ""
		}
	case "http":
		hook.Headers, err = parseStringMap(s.hookHeaders)
		if err == nil {
			hook.AllowedEnvVars, err = parseStringArgs(s.hookAllowedEnv)
		}
	case "mcp_tool":
		hook.ToolInput = json.RawMessage(strings.TrimSpace(s.hookInput))
	}
	if hook.Type != "command" {
		hook.Command, hook.Shell, hook.Async, hook.AsyncRewake = "", "", false, false
	}
	if hook.Type != "http" {
		hook.URL, hook.Headers, hook.AllowedEnvVars = "", nil, nil
	}
	if hook.Type != "prompt" && hook.Type != "agent" {
		hook.Prompt, hook.Model, hook.ContinueOnBlock = "", "", false
	}
	if hook.Type != "mcp_tool" {
		hook.MCPServer, hook.ToolName, hook.ToolInput = "", "", nil
	}
	return hook, err
}
