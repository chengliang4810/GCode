package engine

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gcode/internal/agent"
	"gcode/internal/contracts"
	"gcode/internal/mcp"
	"gcode/internal/model"
	"gcode/internal/plugins"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type runtimeSkill struct {
	componentID string
	name        string
	component   plugins.MarkdownComponent
	bundle      *plugins.Bundle
	data        string
	config      map[string]string
}

type runtimeResources struct {
	guard              ToolGuard
	skills             map[string]runtimeSkill
	profiles           []contracts.SubagentProfile
	hooks              []contracts.HookRule
	mcp                []runtimePluginMCP
	warnings           []string
	pluginInstructions []string
	envFile            string
	// configRoot is the configuration directory the user resources were read
	// from. Prompt preparation expands the same catalog, so the runtime
	// expansion can locate the command segment inside a prepared prompt.
	configRoot string
}

type runtimePluginMCP struct {
	mcp.Config
	componentID string
}

type pluginMCPTool struct {
	mcp.RemoteTool
	available func() bool
}

func (t pluginMCPTool) Execute(ctx context.Context, cwd string, args json.RawMessage) (model.ToolOutput, error) {
	if !t.available() {
		return model.ToolOutput{}, errors.New("plugin MCP server is disabled")
	}
	return t.RemoteTool.Execute(ctx, cwd, args)
}

func (e *Engine) pluginMCPTool(tool mcp.RemoteTool, config runtimePluginMCP) agent.Tool {
	return pluginMCPTool{RemoteTool: tool, available: func() bool {
		return e.pluginComponentAvailable(config.componentID)
	}}
}

type forkSkillScope struct {
	hooks      []contracts.HookRule
	disallowed []string
}

type forkSkillScopeKey struct{}

func pluginDataDirectory(root string, b plugins.Bundle) string {
	key := b.ID
	if b.Installation != nil {
		key = b.Installation.ID
	}
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(root, "plugins", "data", hex.EncodeToString(sum[:16]))
}

func clonePluginConfig(config map[string]map[string]string) map[string]map[string]string {
	result := make(map[string]map[string]string, len(config))
	for k, values := range config {
		result[k] = maps.Clone(values)
	}
	return result
}

func (e *Engine) prepareRuntimeResources(configRoot string, session contracts.Session, bundles []plugins.Bundle, config map[string]map[string]string, profiles []contracts.SubagentProfile) (runtimeResources, error) {
	rootID := session.StorageRootID
	if session.ID == "" {
		rootID = e.storage.ActiveRootID()
	}
	runtimeRoot, err := e.storage.Resolve(rootID)
	if err != nil {
		return runtimeResources{}, fmt.Errorf("plugin runtime storage: %w", err)
	}
	resources, err := buildRuntimeResources(configRoot, runtimeRoot, session.CWD, session.ID, bundles, config, profiles)
	resources.guard = e.toolGuard
	return resources, err
}

func buildRuntimeResources(configRoot, runtimeRoot, cwd, sessionID string, bundles []plugins.Bundle, config map[string]map[string]string, profiles []contracts.SubagentProfile) (runtimeResources, error) {
	r := runtimeResources{skills: map[string]runtimeSkill{}, configRoot: configRoot}
	if err := r.loadBuiltinSkills(); err != nil {
		return r, err
	}
	// Runtime storage belongs to the conversation root, independently of the
	// fixed configuration and immutable plugin installation directories.
	root, err := os.OpenRoot(runtimeRoot)
	if err != nil {
		return r, err
	}
	defer root.Close()
	envDir := filepath.Join(runtimeRoot, "plugins", "sessions")
	if err := rejectResourceLinks(envDir); err != nil {
		return r, err
	}
	if err := root.MkdirAll(filepath.Join("plugins", "sessions"), 0700); err != nil {
		return r, err
	}
	digest := sha256.Sum256([]byte(sessionID))
	r.envFile = filepath.Join(envDir, hex.EncodeToString(digest[:16])+".env")
	if err := rejectResourceLinks(r.envFile); err != nil {
		return r, err
	}
	instructionBudget := contracts.MaxGlobalInstructionsBytes
	for _, b := range bundles {
		if b.Installation != nil && !b.Installation.Enabled {
			continue
		}
		b := b.Clone().FilterComponents()
		data := pluginDataDirectory(runtimeRoot, b)
		if err := rejectResourceLinks(data); err != nil {
			return r, err
		}
		relative, err := filepath.Rel(runtimeRoot, data)
		if err != nil {
			return r, err
		}
		if err := root.MkdirAll(relative, 0700); err != nil {
			return r, err
		}
		var saved map[string]string
		if b.Installation != nil {
			saved = config[b.Installation.ID]
		}
		values, configErr := effectivePluginConfig(b.Manifest.UserConfig, saved)
		if configErr != nil {
			return r, fmt.Errorf("%s: %w", b.ID, configErr)
		}
		configSecrets := pluginConfigSecrets(b.Manifest.UserConfig, values)
		r.addPluginInstructions(b, data, sessionID, values, configSecrets, &instructionBudget)
		for _, warning := range bundleComponentWarnings(b) {
			r.warnings = append(r.warnings, redactPluginConfigText(b.ID+": "+warning, configSecrets))
		}
		for key, option := range b.Manifest.UserConfig {
			if option.Required && values[key] == "" {
				r.warnings = append(r.warnings, b.ID+": configuration required: "+key)
			}
		}
		for _, group := range []struct {
			kind  string
			items []plugins.MarkdownComponent
		}{
			{kind: "commands", items: b.Commands},
			{kind: "skills", items: b.Skills},
		} {
			for _, c := range group.items {
				skill := runtimeSkill{name: c.Name, component: c, bundle: &b, data: data, config: values}
				if b.Installation != nil {
					skill.componentID = b.MarkdownComponentID(group.kind, c)
				}
				r.skills[c.Name] = skill
			}
		}
		for _, c := range b.Agents {
			name := c.Name
			text, err := expandPluginText(c.Content, b, data, c.Path, sessionID, values, false)
			if err != nil {
				r.warnings = append(r.warnings, name+": "+err.Error())
				continue
			}
			profile := markdownAgentProfile(c, contracts.SubagentProfileSourcePlugin)
			if profile.ModelError != "" {
				r.warnings = append(r.warnings, name+": "+profile.ModelError)
			}
			profile.Description = redactPluginConfigText(profile.Description, configSecrets)
			profile.Prompt = redactPluginConfigText(text, configSecrets)
			if b.Installation != nil {
				profile.PluginComponentID = b.MarkdownComponentID("agents", c)
			}
			r.profiles = append(r.profiles, profile)
		}
		r.hooks = append(r.hooks, componentHooks(b.ID, b.Hooks, &b, data, values, "plugin")...)
		for name, server := range b.MCPServers {
			expand := func(text string) string {
				// Expand the original template once. Configuration and environment
				// values are opaque, including any dollar signs they contain.
				return os.Expand(text, func(key string) string {
					switch key {
					case "CLAUDE_PLUGIN_ROOT":
						return b.Root
					case "CLAUDE_PLUGIN_DATA":
						return data
					case "CLAUDE_SESSION_ID":
						return sessionID
					}
					if v, ok := strings.CutPrefix(key, "user_config."); ok {
						return values[v]
					}
					parts := strings.SplitN(key, ":-", 2)
					value := os.Getenv(parts[0])
					if value == "" && len(parts) > 1 {
						return parts[1]
					}
					return value
				})
			}
			c := mcp.Config{SensitiveValues: pluginConfigSecrets(b.Manifest.UserConfig, values), ID: b.ID + ":" + name, Name: name, Plugin: b.Manifest.Name, Transport: server.Type, Command: expand(server.Command), URL: expand(server.URL), Args: slices.Clone(server.Args), Env: map[string]string{}, Headers: map[string]string{}}
			for i := range c.Args {
				c.Args[i] = expand(c.Args[i])
			}
			for k, v := range server.Env {
				c.Env[k] = expand(v)
			}
			for k, v := range server.Headers {
				c.Headers[k] = expand(v)
			}
			config := runtimePluginMCP{Config: c}
			if b.Installation != nil {
				config.componentID = b.MCPComponentID(name)
			}
			r.mcp = append(r.mcp, config)
			if server.HeadersHelper != "" {
				r.warnings = append(r.warnings, b.ID+"/"+name+": headersHelper is not executed")
			}
		}
		for _, issue := range b.Unsupported {
			r.warnings = append(r.warnings, redactPluginConfigText(b.ID+": "+issue.String(), configSecrets))
		}
	}
	user, err := readResourceCatalog(configRoot)
	if err != nil {
		return r, err
	}
	if !user.GlobalSkillsDisabled {
		warnings, err := walkGlobalSkills(user.DisabledGlobalSkills, func(_ string, c plugins.MarkdownComponent) {
			r.skills[c.Name] = runtimeSkill{name: c.Name, component: c}
		})
		r.warnings = append(r.warnings, warnings...)
		if err != nil {
			return r, err
		}
	}
	if !user.GlobalAgentsDisabled {
		warnings, err := walkGlobalMarkdownResources(globalAgentsDirectory(configRoot), "agents", user.DisabledGlobalAgents,
			func(_ string, c plugins.MarkdownComponent) {
				r.addMarkdownAgent(c, contracts.SubagentProfileSourceGlobal)
			})
		r.warnings = append(r.warnings, warnings...)
		if err != nil {
			return r, err
		}
	}
	for _, s := range user.Skills {
		if !s.Enabled {
			continue
		}
		path := filepath.Join(configRoot, "skills", s.ID, "SKILL.md")
		c, err := plugins.ParseMarkdownText(s.Content, path)
		if err != nil {
			return r, err
		}
		if c.Metadata.Description == "" {
			c.Metadata.Description = s.Description
		}
		r.skills[s.ID] = runtimeSkill{name: s.ID, component: c}
		// The app's explicit skill invocation keeps a separate resource kind.
		r.skills["skill:"+s.ID] = runtimeSkill{name: "skill:" + s.ID, component: c}
	}
	for _, c := range user.Commands {
		if !c.Enabled {
			continue
		}
		component, err := plugins.ParseMarkdownText(c.Content, filepath.Join(configRoot, "commands", c.Name+".md"))
		if err != nil {
			return r, err
		}
		if component.Metadata.Description == "" {
			component.Metadata.Description = c.Description
		}
		r.skills[c.Name] = runtimeSkill{name: c.Name, component: component}
	}
	if err := r.loadProjectResources(cwd); err != nil {
		return r, err
	}
	// Built-ins, plugin and disk definitions, then explicit user profiles. The
	// final merge is source-aware: a Settings entry for a file agent only
	// overlays its model choice and never erases the file prompt/tools/skills.
	all := contracts.DefaultSubagentProfiles()
	for _, p := range r.profiles {
		all = contracts.MergeSubagentProfiles(all, []contracts.SubagentProfile{p})
	}
	settings := contracts.CloneSubagentProfiles(profiles)
	settings = slices.DeleteFunc(settings, func(profile contracts.SubagentProfile) bool {
		return contracts.IsFileSubagentProfile(profile) && !slices.ContainsFunc(all, func(discovered contracts.SubagentProfile) bool {
			return discovered.ID == profile.ID && discovered.Source == profile.Source
		})
	})
	for i := range settings {
		settings[i].Source = contracts.SubagentProfileSourceSettings
		if settings[i].Model != nil || settings[i].ModelSet {
			settings[i].ModelSource = contracts.SubagentModelSourceSettings
		}
	}
	r.profiles = contracts.MergeSubagentProfiles(all, settings)
	return r, nil
}

func (r *runtimeResources) loadProjectResources(cwd string) error {
	if cwd == "" {
		return nil
	}
	homeWorkspace := isHomeWorkspace(cwd)
	// Keep existing skill precedence. Native agent files override Claude imports.
	for _, source := range []struct{ root, kind string }{
		{".agents", "skills"},
		{".claude", "skills"},
		{".claude", "commands"},
		{".claude", "agents"},
		{".agents", "agents"},
	} {
		if homeWorkspace && source.kind == "skills" {
			continue
		}
		directory := filepath.Join(cwd, source.root, source.kind)
		if err := r.loadMarkdownResources(directory, source.kind, true); err != nil {
			return err
		}
	}
	return nil
}

func (r *runtimeResources) loadMarkdownResources(directory, kind string, project bool) error {
	return walkMarkdownResources(directory, kind, project, nil, func(_ string, c plugins.MarkdownComponent) {
		if kind == "agents" {
			r.addMarkdownAgent(c, contracts.SubagentProfileSourceProject)
		} else {
			r.skills[c.Name] = runtimeSkill{name: c.Name, component: c}
		}
	}, &r.warnings)
}

func walkMarkdownResources(directory, kind string, project bool, skip func(string) bool, visit func(string, plugins.MarkdownComponent), warnings *[]string) error {
	if info, err := os.Lstat(filepath.Dir(directory)); err == nil && info.Mode()&os.ModeSymlink != 0 {
		if !project {
			return nil
		}
		return fmt.Errorf("project resource symbolic links are not allowed: %s", filepath.Dir(directory))
	}
	err := filepath.WalkDir(directory, func(path string, entry os.DirEntry, walkErr error) error {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			if !project {
				return nil
			}
			return errors.New("project resource symbolic links are not allowed")
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() || kind == "skills" && entry.Name() != "SKILL.md" || kind != "skills" && !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		relative, err := filepath.Rel(directory, path)
		if err != nil {
			return err
		}
		if skip != nil && skip(relative) {
			return nil
		}
		c, err := plugins.ParseMarkdown(path)
		if err != nil {
			if !project {
				*warnings = append(*warnings, err.Error())
				return nil
			}
			return err
		}
		pathIdentity := strings.TrimSuffix(filepath.ToSlash(relative), ".md")
		if kind == "skills" {
			pathIdentity = filepath.Base(filepath.Dir(relative))
		}
		c.Name = plugins.ComponentName(kind, "", pathIdentity, c.Metadata.Name)
		visit(relative, c)
		return nil
	})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func markdownAgentProfile(c plugins.MarkdownComponent, sources ...contracts.SubagentProfileSource) contracts.SubagentProfile {
	omitClaudeMd, _ := c.Frontmatter["omitClaudeMd"].(bool)
	source := contracts.SubagentProfileSourceProject
	if len(sources) > 0 && sources[0] != "" {
		source = sources[0]
	}
	profile := contracts.SubagentProfile{
		ID: c.Name, Name: c.Name, Description: c.Metadata.Description, Prompt: c.Content,
		Tools:                   frontmatterNames(c.Frontmatter["tools"]),
		DisallowedTools:         frontmatterNames(c.Frontmatter["disallowedTools"]),
		Skills:                  frontmatterNames(c.Frontmatter["skills"]),
		SkipProjectInstructions: omitClaudeMd, Source: source, SourcePath: c.Path,
	}
	modelName, modelErr := frontmatterSubagentString(c.Frontmatter["model"], "model")
	effort, effortErr := frontmatterSubagentString(c.Frontmatter["effort"], "effort")
	if modelErr != nil {
		profile.ModelError = "model: " + modelErr.Error()
	}
	if effortErr != nil {
		if profile.ModelError != "" {
			profile.ModelError += "; "
		}
		profile.ModelError += "effort: " + effortErr.Error()
	}
	selection := &contracts.ModelSelection{}
	if modelName != "" {
		if normalized, err := contracts.NormalizeSubagentModelName(modelName); err != nil {
			if profile.ModelError != "" {
				profile.ModelError += "; "
			}
			profile.ModelError += "model: " + err.Error()
		} else {
			selection.ModelID = normalized
		}
	}
	if effort != "" {
		if normalized, err := contracts.NormalizeSubagentEffort(effort); err != nil {
			if profile.ModelError != "" {
				profile.ModelError += "; "
			}
			profile.ModelError += "effort: " + err.Error()
		} else {
			selection.Reasoning = normalized
		}
	}
	if selection.ModelID != "" || selection.Reasoning != "" {
		profile.Model = selection
		fileSelection := *selection
		profile.FileModel = &fileSelection
		profile.ModelSource = contracts.SubagentModelSourceFile
	}
	return profile
}

func frontmatterSubagentString(value any, field string) (string, error) {
	if value == nil {
		return "", nil
	}
	text, ok := value.(string)
	if !ok {
		return "", fmt.Errorf("%s declaration must be text", field)
	}
	return text, nil
}

func frontmatterNames(value any) []string {
	var result []string
	switch value := value.(type) {
	case string:
		start, depth := 0, 0
		for i, ch := range value {
			if ch == '(' {
				depth++
			}
			if ch == ')' {
				depth--
			}
			if depth == 0 && (ch == ',' || unicode.IsSpace(ch)) {
				if tool := strings.TrimSpace(value[start:i]); tool != "" {
					result = append(result, tool)
				}
				start = i + 1
			}
		}
		if tool := strings.TrimSpace(value[start:]); tool != "" {
			result = append(result, tool)
		}
	case []any:
		for _, tool := range value {
			if text, ok := tool.(string); ok {
				result = append(result, text)
			}
		}
	case []string:
		result = slices.Clone(value)
	}
	return result
}

func componentHooks(prefix string, hooks map[string][]plugins.HookMatcher, bundle *plugins.Bundle, data string, config map[string]string, source string) []contracts.HookRule {
	var rules []contracts.HookRule
	for _, event := range slices.Sorted(maps.Keys(hooks)) {
		for group, match := range hooks[event] {
			for index, handler := range match.Hooks {
				input, _ := json.Marshal(handler.Input)
				if handler.Input == nil {
					input = nil
				}
				rule := contracts.HookRule{
					ID: fmt.Sprintf("%s/%s/%d/%d", prefix, event, group, index), Name: prefix,
					Event: contracts.HookEvent(event), Matcher: match.Matcher, Type: handler.Type,
					Command: handler.Command, Args: slices.Clone(handler.Args), Shell: handler.Shell,
					Async: handler.Async, AsyncRewake: handler.AsyncRewake, TimeoutSeconds: handler.Timeout,
					StatusMessage: handler.StatusMessage, Once: handler.Once, If: handler.If, OnFailure: handler.OnFailure,
					URL: handler.URL, Headers: maps.Clone(handler.Headers), AllowedEnvVars: slices.Clone(handler.AllowedEnvVars),
					Prompt: handler.Prompt, Model: handler.Model, MCPServer: handler.Server,
					ToolName: handler.Tool, ToolInput: input, Source: source, UserConfig: maps.Clone(config), Enabled: true,
				}
				if bundle != nil {
					rule.PluginRoot, rule.PluginData, rule.PluginID = bundle.Root, data, bundle.ID
					for key, option := range bundle.Manifest.UserConfig {
						if option.Sensitive {
							rule.SensitiveConfigKeys = append(rule.SensitiveConfigKeys, key)
						}
					}
					slices.Sort(rule.SensitiveConfigKeys)
				}
				if index < len(match.ComponentIDs) {
					rule.ID = match.ComponentIDs[index]
				}
				if bundle != nil && bundle.MCPServerDeclared(handler.Server) {
					if _, enabled := bundle.MCPServers[handler.Server]; !enabled && handler.Type == "mcp_tool" {
						continue
					}
					rule.MCPServer = "plugin_" + bundle.Manifest.Name + "_" + handler.Server
					rule.PluginMCPID = bundle.MCPComponentID(handler.Server)
				}
				rules = append(rules, rule)
			}
		}
	}
	return rules
}

func expandPluginText(text string, b plugins.Bundle, data, skillPath, sessionID string, config map[string]string, secrets bool) (string, error) {
	replacements := []string{"${CLAUDE_PLUGIN_ROOT}", b.Root, "${CLAUDE_PLUGIN_DATA}", data, "${CLAUDE_SESSION_ID}", sessionID}
	if skillPath != "" {
		replacements = append(replacements, "${CLAUDE_SKILL_DIR}", filepath.Dir(skillPath))
	}
	for key, value := range config {
		token := "${user_config." + key + "}"
		if b.Manifest.UserConfig[key].Sensitive && !secrets && strings.Contains(text, token) {
			return "", fmt.Errorf("sensitive plugin configuration %q cannot enter model content", key)
		}
		replacements = append(replacements, token, value)
	}
	return strings.NewReplacer(replacements...).Replace(text), nil
}

var invocationArgument = regexp.MustCompile(`\\?\$(?:ARGUMENTS(?:\[[0-9]+\])?|[0-9]+|[A-Za-z_][A-Za-z0-9_]*)`)

func parseInvocationArguments(text string) ([]string, error) {
	var result []string
	var current strings.Builder
	var quote rune
	escaped, started := false, false
	for _, ch := range text {
		if escaped {
			current.WriteRune(ch)
			escaped = false
			started = true
			continue
		}
		if ch == '\\' && quote != '\'' {
			escaped = true
			started = true
			continue
		}
		if quote != 0 {
			if ch == quote {
				quote = 0
			} else {
				current.WriteRune(ch)
			}
			started = true
			continue
		}
		if ch == '\'' || ch == '"' {
			quote = ch
			started = true
			continue
		}
		if unicode.IsSpace(ch) {
			if started {
				result = append(result, current.String())
				current.Reset()
				started = false
			}
		} else {
			current.WriteRune(ch)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated argument quote")
	}
	if escaped {
		current.WriteRune('\\')
	}
	if started {
		result = append(result, current.String())
	}
	return result, nil
}

func substituteInvocation(text, arguments string, names []string) (string, error) {
	var values []string
	var parseErr error
	parsed := false
	parseValues := func() bool {
		if !parsed {
			values, parseErr = parseInvocationArguments(arguments)
			parsed = true
		}
		return parseErr == nil
	}
	received := false
	text = invocationArgument.ReplaceAllStringFunc(text, func(token string) string {
		if strings.HasPrefix(token, `\`) {
			return token[1:]
		}
		name := strings.TrimPrefix(token, "$")
		if name == "ARGUMENTS" {
			received = true
			return arguments
		}
		if strings.HasPrefix(name, "ARGUMENTS[") {
			name = strings.TrimSuffix(strings.TrimPrefix(name, "ARGUMENTS["), "]")
		}
		if index, err := strconv.Atoi(name); err == nil {
			if !parseValues() {
				return token
			}
			if index < len(values) {
				received = true
				return values[index]
			}
			return token
		}
		for index, key := range names {
			if key == name {
				if !parseValues() {
					return token
				}
				received = true
				if index < len(values) {
					return values[index]
				}
				return ""
			}
		}
		return token
	})
	if parseErr != nil {
		return "", parseErr
	}
	if !received && strings.TrimSpace(arguments) != "" {
		text += "\n\nARGUMENTS: " + arguments
	}
	return text, nil
}

var inlineDynamic = regexp.MustCompile("(?m)(^|[\\t ])!`([^`\\n]+)`")
var fencedDynamic = regexp.MustCompile("(?ms)^```!\\s*\\n(.*?)\\n```")

func (s runtimeSkill) redactor() func(string) string {
	var variants []string
	if s.bundle != nil {
		variants = pluginConfigSecrets(s.bundle.Manifest.UserConfig, s.config)
	}
	return func(text string) string {
		return redactPluginConfigText(text, variants)
	}
}

func (r runtimeResources) expand(ctx context.Context, skill runtimeSkill, arguments, cwd, sessionID string, invoke func(context.Context, agent.HookInput) (agent.HookResult, error), policies ...func(string) bool) (string, error) {
	text, err := substituteInvocation(skill.component.Content, arguments, skill.component.Metadata.Arguments)
	if err != nil {
		return "", err
	}
	env := map[string]string{"CLAUDE_SESSION_ID": sessionID, "CLAUDE_SKILL_DIR": filepath.Dir(skill.component.Path), "CLAUDE_PROJECT_DIR": cwd, "GCODE_CONFIG_DIR": r.configRoot, "GCODE_SESSION_ENV_FILE": r.envFile}
	if skill.bundle != nil {
		env["CLAUDE_PLUGIN_ROOT"], env["CLAUDE_PLUGIN_DATA"] = skill.bundle.Root, skill.data
	}
	execute := func(script string) (string, error) {
		for _, allowed := range policies {
			if allowed != nil && !allowed("Bash") {
				return "", errors.New("Bash is disabled by the active execution policy")
			}
		}
		if deniedSubagentTool(skill.component.Metadata.DisallowedTools, "Bash") {
			return "", errors.New("Bash is disabled by the active skill")
		}
		shell := skill.component.Metadata.Shell
		if shell == "" {
			shell = "bash"
		}
		for key, value := range skill.config {
			sum := sha256.Sum256([]byte(key))
			envKey := "GCODE_PLUGIN_OPTION_" + strings.ToUpper(hex.EncodeToString(sum[:8]))
			env[envKey] = value
			reference := "${" + envKey + "}"
			if shell == "powershell" {
				reference = "${env:" + envKey + "}"
			}
			script = strings.ReplaceAll(script, "${user_config."+key+"}", reference)
		}
		if shell == "powershell" {
			delete(env, "GCODE_SESSION_ENV_FILE")
			for _, name := range []string{"CLAUDE_SESSION_ID", "CLAUDE_SKILL_DIR", "CLAUDE_PROJECT_DIR", "CLAUDE_PLUGIN_ROOT", "CLAUDE_PLUGIN_DATA"} {
				script = strings.ReplaceAll(script, "${"+name+"}", "${env:"+name+"}")
			}
		}
		tool := dynamicContextTool{shell: shell, env: env, redact: skill.redactor(), guard: r.guard}
		raw, _ := json.Marshal(map[string]any{"command": script})
		output, err := agent.ExecuteHookedTool(ctx, tool, cwd, raw, invoke, id("dynamic-context"))
		return output.Text, err
	}
	for _, pattern := range []*regexp.Regexp{fencedDynamic, inlineDynamic} {
		var expandErr error
		text = pattern.ReplaceAllStringFunc(text, func(match string) string {
			if expandErr != nil {
				return match
			}
			parts := pattern.FindStringSubmatch(match)
			script, prefix := parts[1], ""
			if pattern == inlineDynamic {
				script, prefix = parts[2], parts[1]
			}
			value, err := execute(script)
			if err != nil {
				expandErr = err
				return match
			}
			return prefix + strings.TrimSpace(value)
		})
		if expandErr != nil {
			return "", expandErr
		}
	}
	return r.renderSkillText(skill, text, cwd, sessionID)
}

func (r runtimeResources) renderSkillText(skill runtimeSkill, text, cwd, sessionID string) (string, error) {
	if skill.bundle != nil {
		expanded, err := expandPluginText(text, *skill.bundle, skill.data, skill.component.Path, sessionID, skill.config, false)
		return skill.redactor()(expanded), err
	}
	return strings.NewReplacer(
		"${CLAUDE_SKILL_DIR}", filepath.Dir(skill.component.Path),
		"${CLAUDE_SESSION_ID}", sessionID,
		"${CLAUDE_PROJECT_DIR}", cwd,
		"${GCODE_CONFIG_DIR}", r.configRoot,
	).Replace(text), nil
}

type dynamicContextTool struct {
	guard  ToolGuard
	shell  string
	env    map[string]string
	redact func(string) string
}

func (t dynamicContextTool) Definition() model.Tool { return model.Tool{Name: "Bash"} }
func (t dynamicContextTool) Concurrent() bool       { return false }
func (t dynamicContextTool) Execute(ctx context.Context, cwd string, raw json.RawMessage) (model.ToolOutput, error) {
	var args struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return model.ToolOutput{}, err
	}
	if t.guard != nil {
		if err := t.guard(ctx, cwd, "Bash", slices.Clone(raw)); err != nil {
			return model.ToolOutput{}, err
		}
	}
	output, err := agent.RunShell(ctx, cwd, t.shell, args.Command, t.env, 120*time.Second, nil)
	if t.redact != nil {
		output.Text = t.redact(output.Text)
		if data, ok := output.Data.(map[string]any); ok {
			cloned := maps.Clone(data)
			for key, value := range cloned {
				if text, ok := value.(string); ok {
					cloned[key] = t.redact(text)
				}
			}
			output.Data = cloned
		}
		if err != nil {
			err = errors.New(t.redact(err.Error()))
		}
	}
	return output, err
}

func (r runtimeResources) instructions() string {
	var out strings.Builder
	out.WriteString("\n\nSkills are invoked through the Skill tool using their exact names. Read supporting files relative to each skill directory. Model role aliases inherit the effective execution model; user-selected subagent models take precedence.")
	for _, name := range slices.Sorted(maps.Keys(r.skills)) {
		s := r.skills[name]
		if s.component.Metadata.DisableModelInvocation || strings.HasPrefix(name, "skill:") {
			continue
		}
		fmt.Fprintf(&out, "\n- %s: %s", name, s.redactor()(s.component.Metadata.Description))
		if out.Len() > 32000 {
			break
		}
	}
	if len(r.pluginInstructions) > 0 {
		out.WriteString("\n\nApply enabled plugin instructions when consistent with user and project instructions.")
		for _, instruction := range r.pluginInstructions {
			out.WriteString(instruction)
		}
	}
	for _, warning := range r.warnings {
		out.WriteString("\nPlugin diagnostic: " + warning)
	}
	return out.String()
}

func (e *Engine) runtimeSkillTool(session contracts.Session, run *activeRun, r runtimeResources, invoke func(context.Context, agent.HookInput) (agent.HookResult, error), activate func(runtimeSkill) (func(), error)) agent.Tool {
	return delegationTool{
		definition: model.Tool{
			Name: "Skill", Description: "Invoke an available skill by its exact name, including plugin:name. Skills provide instructions and may run dynamic context or a separate subagent.",
			Parameters: map[string]any{"type": "object", "properties": map[string]any{
				"skill": map[string]any{"type": "string"}, "args": map[string]any{"type": "string"},
			}, "required": []string{"skill"}, "additionalProperties": false},
		},
		execute: func(ctx context.Context, raw json.RawMessage) (model.ToolOutput, error) {
			var input struct {
				Skill string `json:"skill"`
				Args  string `json:"args"`
			}
			decoder := json.NewDecoder(strings.NewReader(string(raw)))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&input); err != nil {
				return model.ToolOutput{}, err
			}
			s, exists := r.skills[input.Skill]
			if !exists {
				return model.ToolOutput{}, errors.New("skill not found: " + input.Skill)
			}
			if s.component.Metadata.DisableModelInvocation {
				return model.ToolOutput{}, errors.New("skill is only available through an explicit user invocation")
			}
			return e.executeRuntimeSkill(ctx, session, run, r, s, input.Args, invoke, activate)
		},
	}
}

func (s runtimeSkill) hookRules() []contracts.HookRule {
	rules := componentHooks(s.name, s.component.Metadata.Hooks, s.bundle, s.data, s.config, "skill")
	for i := range rules {
		rules[i].PluginOwnerID = s.componentID
	}
	return rules
}

func (e *Engine) executeRuntimeSkill(ctx context.Context, session contracts.Session, run *activeRun, r runtimeResources, skill runtimeSkill, arguments string, invoke func(context.Context, agent.HookInput) (agent.HookResult, error), activate func(runtimeSkill) (func(), error)) (model.ToolOutput, error) {
	if !e.pluginComponentAvailable(skill.componentID) {
		return model.ToolOutput{}, errors.New("plugin skill or command is disabled")
	}
	if activate != nil {
		cleanup, err := activate(skill)
		if err != nil {
			return model.ToolOutput{}, err
		}
		if cleanup != nil {
			defer cleanup()
		}
	}
	var allowed func(string) bool
	if run != nil {
		allowed = run.toolAllowed
	}
	text, err := r.expand(ctx, skill, arguments, session.CWD, session.ID, invoke, allowed)
	if err != nil {
		return model.ToolOutput{}, err
	}
	if skill.component.Metadata.Context == "fork" {
		scope := forkSkillScope{
			hooks:      skill.hookRules(),
			disallowed: slices.Clone(skill.component.Metadata.DisallowedTools),
		}
		// A fork's Stop hooks govern the child completion boundary.
		for i := range scope.hooks {
			if scope.hooks[i].Event == contracts.HookStop {
				scope.hooks[i].Event = contracts.HookSubagentStop
			}
		}
		ctx = context.WithValue(ctx, forkSkillScopeKey{}, scope)
		agentType := skill.component.Metadata.Agent
		if agentType == "" {
			agentType = "general-purpose"
		} else if skill.bundle != nil && !strings.Contains(agentType, ":") {
			qualified := skill.bundle.Manifest.Name + ":" + agentType
			for _, profile := range r.profiles {
				if profile.ID == qualified {
					agentType = qualified
					break
				}
			}
		}
		tool := e.guardTool(e.delegationTool(session.ID, run, contracts.EnabledSubagentProfiles(r.profiles)))
		input, _ := json.Marshal(map[string]any{"description": "Skill " + skill.name, "prompt": text, "subagent_type": agentType})
		output, err := tool.Execute(ctx, session.CWD, input)
		if err == nil {
			e.skillInvoked(session.ID, run.id, skill)
		}
		return output, err
	}
	e.skillInvoked(session.ID, run.id, skill)
	header := "Skill " + skill.name
	if skill.component.Path != "" {
		header += "\nBase directory: " + filepath.Dir(skill.component.Path)
	}
	return model.ToolOutput{Text: header + "\n\n" + text}, nil
}

func (e *Engine) skillInvoked(sessionID, runID string, skill runtimeSkill) {
	event := contracts.Event{Kind: "skill.invoked", SessionID: sessionID, RunID: runID, ResourceID: skill.name, ComponentID: skill.name}
	if skill.bundle != nil {
		event.PluginID = skill.bundle.ID
	}
	e.mu.Lock()
	e.publishLocked(event)
	e.mu.Unlock()
}

func (e *Engine) prepareRuntimeInput(ctx context.Context, message model.Message, session contracts.Session, run *activeRun, r runtimeResources, invoke func(context.Context, agent.HookInput) (agent.HookResult, error), activate func(runtimeSkill) (func(), error)) (model.Message, error) {
	raw := message.SourceText
	if raw == "" {
		raw = message.Text
	}
	raw = strings.TrimSpace(contracts.PlainPrompt(raw))
	name, token, ok := parseCommandInvocation(raw)
	if !ok {
		return message, nil
	}
	s, exists := r.skills[name]
	if !exists || !e.pluginComponentAvailable(s.componentID) {
		// Unregistered names stay plain prose instead of blocking the send.
		return message, nil
	}
	if !s.component.Metadata.UserInvocable {
		return message, errors.New("skill cannot be invoked as a user command: " + name)
	}
	arguments := strings.TrimSpace(strings.TrimPrefix(raw, token))
	if invoke != nil {
		result, err := invoke(ctx, agent.HookInput{Event: contracts.HookUserPromptExpansion, Prompt: raw, Source: name})
		if err != nil {
			return message, err
		}
		if result.Deny || result.Continue != nil && !*result.Continue {
			return message, errors.New(firstRuntimeText(result.Reason, "command expansion blocked"))
		}
	}
	if s.component.Metadata.Context == "fork" {
		// An explicit command forks before the first model step. Record an
		// actual Skill invocation so the child has a stable parent activity.
		e.mu.Lock()
		toolID := id("skill")
		args, _ := json.Marshal(map[string]any{"skill": name, "args": arguments})
		e.state.Messages[session.ID] = append(e.state.Messages[session.ID], contracts.Message{
			ID: id("message"), SessionID: session.ID, TurnID: run.id, Role: "assistant", CreatedAt: time.Now(),
			Blocks: []contracts.Block{{ID: toolID, Kind: "tool", Tool: &contracts.ToolCall{
				ID: toolID, Name: "Skill", Kind: contracts.ToolSkill, Summary: name, Command: arguments,
				Args: string(args), Status: "running",
			}}},
		})
		e.publishLocked(contracts.Event{Kind: "message.changed", SessionID: session.ID, RunID: run.id})
		e.mu.Unlock()
	}
	output, err := e.executeRuntimeSkill(ctx, session, run, r, s, arguments, invoke, activate)
	if err != nil {
		return message, err
	}
	// The runtime expansion replaces the command segment only. Prompt
	// preparation already appended the expanded text of the user-selected
	// references after the command, so replacing the whole prompt would drop
	// them.
	message.Text = output.Text + promptReferenceTail(r.configRoot, session.CWD, message)
	return message, nil
}

// promptReferenceTail returns the text that follows the command expansion in an
// already prepared prompt. Prompt preparation expands the command first and
// appends the expanded user-selected references after it, so a runtime command
// expansion must keep that tail instead of replacing the whole prompt. The
// returned text keeps the separator that prompt preparation used.
func promptReferenceTail(root, cwd string, message model.Message) string {
	if message.SourceText == "" {
		return ""
	}
	plain := contracts.PlainPrompt(message.SourceText)
	command, err := expandCommand(root, cwd, plain)
	if err == nil && command != "" && strings.HasPrefix(message.Text, command) {
		return strings.TrimPrefix(message.Text, command)
	}
	// The prepared prompt no longer starts with the same command segment, for
	// example because the resource catalog changed after preparation. Expand
	// the references again so a selected skill is never dropped silently.
	_, additions, err := promptResources(root, message.SourceText)
	if err != nil || additions == "" {
		return ""
	}
	return "\n\n" + additions
}

func firstRuntimeText(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

//go:embed builtin_skills/*/SKILL.md
var builtinSkillFiles embed.FS

var builtinSkillNames = []string{"skill-creator", "plugin-creator", "agent-creator"}

func (r *runtimeResources) loadBuiltinSkills() error {
	for _, name := range builtinSkillNames {
		source := "builtin_skills/" + name + "/SKILL.md"
		data, err := builtinSkillFiles.ReadFile(source)
		if err != nil {
			return err
		}
		component, err := plugins.ParseMarkdownText(string(data), source)
		if err != nil {
			return fmt.Errorf("load built-in skill %s: %w", name, err)
		}
		component.Path = ""
		r.skills[name] = runtimeSkill{name: name, component: component}
	}
	return nil
}

func (r *runtimeResources) addPluginInstructions(bundle plugins.Bundle, data, sessionID string, values map[string]string, secrets []string, budget *int) {
	for _, instruction := range bundle.Instructions {
		name := redactPluginConfigText(instruction.Name, secrets)
		text, err := expandPluginText(instruction.Content, bundle, data, instruction.Path, sessionID, values, false)
		if err != nil {
			r.warnings = append(r.warnings, name+": "+redactPluginConfigText(err.Error(), secrets))
			continue
		}
		text = strings.TrimSpace(redactPluginConfigText(text, secrets))
		if text == "" {
			continue
		}
		entry := fmt.Sprintf("\n\nPlugin instructions (%s)\n%s", name, text)
		if len(entry) > *budget {
			r.warnings = append(r.warnings, name+": plugin instruction size limit reached")
			continue
		}
		r.pluginInstructions = append(r.pluginInstructions, entry)
		*budget -= len(entry)
	}
}
