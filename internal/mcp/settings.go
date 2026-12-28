package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gcode/internal/processutil"
	"gcode/internal/storage"
)

const (
	settingsFile   = "mcp.json"
	credentialFile = "mcp-credentials.json"
	configLimit    = 16 << 20
	maxServers     = 500
)

type Settings struct {
	Servers         []Config
	TrustedProjects []string
	Warnings        []string
	invalid         map[string]json.RawMessage
	extra           map[string]json.RawMessage
	project         *projectLayer
	effective       bool
}

type serverEntry struct {
	ID           string            `json:"id,omitempty"`
	Type         string            `json:"type,omitempty"`
	Command      string            `json:"command,omitempty"`
	Args         []string          `json:"args,omitempty"`
	CWD          string            `json:"cwd,omitempty"`
	URL          string            `json:"url,omitempty"`
	Env          map[string]string `json:"env,omitempty"`
	Headers      map[string]string `json:"headers,omitempty"`
	Description  string            `json:"description,omitempty"`
	Protocol     string            `json:"protocol,omitempty"`
	Timeout      int               `json:"timeout,omitempty"`
	Exposure     string            `json:"exposure,omitempty"`
	ToolExposure ExposureRules     `json:"toolExposure,omitempty"`
	Enabled      *bool             `json:"enabled,omitempty"`
	Credentials  string            `json:"credentials,omitempty"`
}

type credentials struct {
	Env     map[string]string `json:"env,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

func (c Config) Clone() Config {
	c.SensitiveValues = slices.Clone(c.SensitiveValues)
	c.Args = slices.Clone(c.Args)
	c.Env = maps.Clone(c.Env)
	c.ProcessEnv = maps.Clone(c.ProcessEnv)
	c.Headers = maps.Clone(c.Headers)
	c.ToolExposure = slices.Clone(c.ToolExposure)
	return c
}

func (c Config) WithEnvironment(defaults map[string]string) Config {
	c.ProcessEnv = processutil.EnvironmentMap(defaults, c.ProcessEnv)
	c.Env = maps.Clone(c.Env)
	return c
}

var serverName = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (c Config) Validate() error {
	if !serverName.MatchString(c.Name) || !serverName.MatchString(c.ID) {
		return errors.New("MCP name and ID must contain 1–64 letters, numbers, underscores or hyphens")
	}
	if (strings.TrimSpace(c.Command) == "") == (strings.TrimSpace(c.URL) == "") {
		return errors.New("MCP server requires exactly one executable or HTTP URL")
	}
	if len(argumentSecrets(c.Args)) != 0 {
		return errors.New("MCP credentials belong in environment variables or headers")
	}
	if len(c.Args) > 100 || len(c.Env) > 100 || len(c.Headers) > 100 {
		return errors.New("MCP server configuration exceeds the item limit")
	}
	switch c.Transport {
	case "", "stdio", "http", "streamable-http":
	default:
		return errors.New("MCP requires stdio or streamable HTTP")
	}
	if c.URL != "" {
		u, err := url.Parse(c.URL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Fragment != "" {
			return errors.New("MCP URL must be HTTP(S) without user credentials or a fragment")
		}
		for key := range u.Query() {
			if credentialName(key) {
				return errors.New("MCP credentials belong in headers")
			}
		}
		if c.Transport == "stdio" || len(c.Args) > 0 || len(c.Env) > 0 || c.CWD != "" {
			return errors.New("HTTP MCP servers cannot use stdio settings")
		}
	} else if (c.Transport != "" && c.Transport != "stdio") || len(c.Headers) > 0 {
		return errors.New("stdio MCP servers cannot use HTTP settings")
	}
	if c.Protocol != "" && c.Protocol != "auto" && c.Protocol != ModernProtocolVersion {
		return errors.New("unsupported MCP protocol")
	}
	if c.TimeoutSeconds < 0 || c.TimeoutSeconds > 86400 {
		return errors.New("MCP timeout must be 1 to 86400 seconds")
	}
	if !validExposure(c.Exposure) {
		return errors.New("invalid MCP tool exposure")
	}
	for _, rule := range c.ToolExposure {
		if rule.Pattern == "" || rule.Mode == "" || !validExposure(rule.Mode) {
			return errors.New("invalid MCP tool exposure override")
		}
	}
	for k, v := range c.Env {
		if k == "" || strings.ContainsAny(k, "=\x00") || strings.ContainsRune(v, 0) {
			return errors.New("invalid MCP environment variable")
		}
	}
	for k, v := range c.Headers {
		if !headerToken.MatchString(k) || strings.ContainsAny(v, "\r\n") {
			return errors.New("invalid MCP HTTP header")
		}
	}
	return nil
}

func validExposure(exposure string) bool {
	switch exposure {
	case "", "codemode", "deferred", "direct", "hidden":
		return true
	}
	return false
}

type ExposureRule struct {
	Pattern string
	Mode    string
}

// Pi applies the first matching wildcard in file order. A Go map loses that order.
type ExposureRules []ExposureRule

func (rules *ExposureRules) UnmarshalJSON(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return errors.New("toolExposure requires an object")
	}
	ordered := ExposureRules{}
	seen := map[string]bool{}
	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return err
		}
		pattern, ok := token.(string)
		if !ok || seen[pattern] {
			return errors.New("invalid or duplicate toolExposure pattern")
		}
		seen[pattern] = true
		var mode string
		if err := decoder.Decode(&mode); err != nil {
			return err
		}
		ordered = append(ordered, ExposureRule{pattern, mode})
	}
	if _, err := decoder.Token(); err != nil {
		return err
	}
	*rules = ordered
	return nil
}

func (rules ExposureRules) MarshalJSON() ([]byte, error) {
	var out bytes.Buffer
	out.WriteByte('{')
	for i, rule := range rules {
		if i > 0 {
			out.WriteByte(',')
		}
		key, _ := json.Marshal(rule.Pattern)
		value, _ := json.Marshal(rule.Mode)
		out.Write(key)
		out.WriteByte(':')
		out.Write(value)
	}
	out.WriteByte('}')
	return out.Bytes(), nil
}

func (c Config) toolExposure(tool string) string {
	first := ""
	for _, rule := range c.ToolExposure {
		if rule.Pattern == tool {
			return rule.Mode
		}
		if first != "" || !strings.Contains(rule.Pattern, "*") {
			continue
		}
		parts := strings.Split(rule.Pattern, "*")
		for i := range parts {
			parts[i] = regexp.QuoteMeta(parts[i])
		}
		if match, _ := regexp.MatchString("^"+strings.Join(parts, ".*")+"$", tool); match {
			first = rule.Mode
		}
	}
	if first != "" {
		return first
	}
	return c.Exposure
}

func readConfig(root, name string, dst any) error {
	file := filepath.Join(root, name)
	stat, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !stat.Mode().IsRegular() || stat.Size() > configLimit {
		return fmt.Errorf("%s requires a regular file under 16 MiB", name)
	}
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(stat, opened) {
		return fmt.Errorf("%s changed while opening", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, configLimit+1))
	if err != nil {
		return err
	}
	if len(data) > configLimit || json.Unmarshal(data, dst) != nil {
		return fmt.Errorf("invalid JSON in %s", name)
	}
	return nil
}

func ReadSettings(root, cwd string) (Settings, error) {
	var settings Settings
	if err := settings.read(root, root); err != nil {
		return settings, err
	}
	dir := storage.ProjectConfigDirectory(root, cwd)
	if dir == "" {
		return settings, nil
	}
	if _, err := os.Lstat(filepath.Join(dir, settingsFile)); errors.Is(err, os.ErrNotExist) {
		return settings, nil
	}
	project, err := settings.Project(root, cwd)
	if err != nil {
		settings.Warnings = append(settings.Warnings, err.Error())
		return settings, nil
	}
	settings.effective = true
	settings.Warnings = append(settings.Warnings, project.Warnings...)
	for _, server := range project.Servers {
		i := slices.IndexFunc(settings.Servers, func(c Config) bool { return c.Name == server.Name })
		if i < 0 {
			settings.Servers = append(settings.Servers, server)
		} else {
			settings.Servers[i] = server
		}
	}
	return settings, nil
}

func (s *Settings) read(configRoot, credentialsRoot string) error {
	if err := readConfig(configRoot, settingsFile, &s.extra); err != nil {
		return err
	}
	if data := s.extra["trustedProjects"]; s.project == nil && data != nil {
		if err := json.Unmarshal(data, &s.TrustedProjects); err != nil {
			return errors.New("invalid MCP trustedProjects")
		}
	}
	var secrets map[string]credentials
	if err := readConfig(credentialsRoot, credentialFile, &secrets); err != nil {
		return err
	}
	s.invalid = map[string]json.RawMessage{}
	return s.merge(s.extra["mcpServers"], secrets)
}

func (s Settings) Trusts(cwd string) bool {
	path, err := os.Stat(cwd)
	if err != nil || !path.IsDir() {
		return false
	}
	for _, dir := range s.TrustedProjects {
		info, err := os.Stat(dir)
		if filepath.IsAbs(dir) && err == nil && os.SameFile(path, info) {
			return true
		}
	}
	return false
}

func (s *Settings) merge(data json.RawMessage, secrets map[string]credentials) error {
	if data == nil {
		return nil
	}
	var servers map[string]json.RawMessage
	if json.Unmarshal(data, &servers) != nil || servers == nil {
		return errors.New("mcpServers must be an object keyed by server name")
	}
	if len(servers) > maxServers {
		return errors.New("MCP configuration exceeds 500 servers")
	}
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		raw := servers[name]
		if err := s.mergeServer(name, raw, secrets); err != nil {
			s.Warnings = append(s.Warnings, fmt.Sprintf("MCP %q skipped: %s", name, err))
			s.invalid[name] = raw
		}
	}
	return nil
}

func (s *Settings) mergeServer(name string, raw json.RawMessage, secrets map[string]credentials) error {
	var entry serverEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return errors.New("invalid MCP server entry")
	}
	c := Config{ID: entry.ID, Name: name, Transport: entry.Type, Command: entry.Command, Args: entry.Args, CWD: entry.CWD, URL: entry.URL, Env: entry.Env, Headers: entry.Headers, Description: entry.Description, Protocol: entry.Protocol, TimeoutSeconds: entry.Timeout}
	inherits := s.project != nil && entry.Command == "" && entry.Type == "" && entry.URL == ""
	if inherits {
		base, ok := s.inherit(name)
		if !ok {
			return errors.New("MCP project override has no matching global server")
		}
		c = base
	}
	if c.ID == "" {
		c.ID = c.Name
	}
	if c.Transport == "" {
		c.Transport = "stdio"
		if c.URL != "" {
			c.Transport = "http"
		}
	}
	if entry.Enabled != nil {
		c.Disabled = !*entry.Enabled
	}
	if entry.Exposure != "" {
		c.Exposure = entry.Exposure
	}
	if entry.ToolExposure != nil {
		c.ToolExposure = entry.ToolExposure
	}
	if entry.Credentials != "" {
		secret, found := secrets[s.credentialScope()+entry.Credentials]
		if inherits || !found || credentialID(c, secret) != entry.Credentials {
			return errors.New("MCP credentials unavailable for this endpoint")
		}
		c.Env = secret.Env
		c.Headers = secret.Headers
	}
	if err := c.Validate(); err != nil {
		return err
	}
	if s.projectCollision(c) || slices.ContainsFunc(s.Servers, func(other Config) bool { return NormalizeName(other.Name) == NormalizeName(c.Name) || c.ID == other.ID }) {
		return errors.New("MCP server name or ID collision")
	}
	if inherits {
		s.project.overrides[c.ID] = entry
	}
	s.Servers = append(s.Servers, c)
	return nil
}

func credentialID(c Config, secret credentials) string {
	args := append([]string(nil), c.Args...)
	data, _ := json.Marshal([]any{c.ID, c.Name, c.Command, args, c.CWD, c.URL, secret})
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func (s Settings) Save(root string) error {
	if s.effective {
		return errors.New("choose the global or project MCP settings before saving")
	}
	config := maps.Clone(s.extra)
	if config == nil {
		config = map[string]json.RawMessage{}
	}
	entries := map[string]json.RawMessage{}
	maps.Copy(entries, s.invalid)
	secrets := map[string]credentials{}
	names := map[string]bool{}
	ids := map[string]bool{}
	for _, c := range s.Servers {
		if err := c.Validate(); err != nil {
			return err
		}
		if names[NormalizeName(c.Name)] || ids[c.ID] || s.projectCollision(c) {
			return errors.New("MCP server name collision")
		}
		names[NormalizeName(c.Name)] = true
		ids[c.ID] = true
		if s.Inherits(c.ID) {
			entry, err := s.overrideEntry(c)
			if err != nil {
				return err
			}
			entries[c.Name], _ = json.Marshal(entry)
			continue
		}
		entry := serverEntry{ID: c.ID, Type: c.Transport, Command: c.Command, Args: c.Args, CWD: c.CWD, URL: c.URL, Description: c.Description, Protocol: c.Protocol, Timeout: c.TimeoutSeconds, Exposure: c.Exposure, ToolExposure: c.ToolExposure}
		if c.ID == c.Name {
			entry.ID = ""
		}
		if c.Disabled {
			disabled := false
			entry.Enabled = &disabled
		}
		if len(c.Env) > 0 || len(c.Headers) > 0 {
			secret := credentials{Env: c.Env, Headers: c.Headers}
			entry.Credentials = credentialID(c, secret)
			secrets[s.credentialScope()+entry.Credentials] = secret
		}
		entries[c.Name], _ = json.Marshal(entry)
	}
	if len(entries) > maxServers {
		return errors.New("MCP configuration exceeds 500 servers")
	}
	config["mcpServers"], _ = json.Marshal(entries)
	if len(s.TrustedProjects) > 0 {
		config["trustedProjects"], _ = json.Marshal(s.TrustedProjects)
	} else {
		delete(config, "trustedProjects")
	}
	secretDir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer secretDir.Close()
	dir := secretDir
	if s.project != nil {
		global, readErr := ReadSettings(root, "")
		if readErr != nil {
			return readErr
		}
		if storage.ProjectConfigDirectory(root, s.project.cwd) == "" {
			return ErrGlobalProject
		}
		if !global.Trusts(s.project.cwd) {
			return errors.New("MCP project trust was revoked")
		}
		dir, err = openProjectConfig(s.project.cwd)
		if err != nil {
			return err
		}
		defer dir.Close()
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if len(data) > configLimit {
		return errors.New("MCP configuration exceeds 16 MiB")
	}
	var previous map[string]credentials
	if err := readConfig(root, credentialFile, &previous); err != nil {
		return err
	}
	scope := s.credentialScope()
	// A temporarily invalid server still owns its credential reference.
	// Loading it later revalidates the endpoint binding in mergeServer.
	for name := range s.invalid {
		var ref struct{ Credentials string }
		if json.Unmarshal(entries[name], &ref) == nil && ref.Credentials != "" {
			id := scope + ref.Credentials
			if secret, ok := previous[id]; ok {
				secrets[id] = secret
			}
		}
	}
	for id, secret := range previous {
		if !strings.HasPrefix(id, scope) {
			secrets[id] = secret
		}
	}
	merged := maps.Clone(secrets)
	maps.Copy(merged, previous)
	var final []byte
	if len(merged) > len(secrets) {
		final, err = json.Marshal(secrets)
		if err != nil {
			return err
		}
		if len(final) > configLimit {
			return errors.New("MCP credentials exceed 16 MiB")
		}
	}
	// Retain the old credentials until the new endpoint bindings are durable.
	if len(merged) > len(previous) {
		encoded, err := json.Marshal(merged)
		if err != nil {
			return err
		}
		if len(encoded) > configLimit {
			return errors.New("MCP credentials exceed 16 MiB")
		}
		if err := storage.WriteJSONBytesRoot(secretDir, credentialFile, encoded); err != nil {
			return err
		}
	}
	if err := storage.WriteJSONBytesRoot(dir, settingsFile, data); err != nil {
		return err
	}
	if final != nil {
		if err := storage.WriteJSONBytesRoot(secretDir, credentialFile, final); err != nil {
			return err
		}
	}
	return nil
}
