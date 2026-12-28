package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func writeSettings(t *testing.T, path string, data any) {
	t.Helper()
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, settingsFile), wire, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMCPSettingsTrustAndProjectOverrides(t *testing.T) {
	root, project := t.TempDir(), t.TempDir()
	writeSettings(t, root, map[string]any{
		"mcpServers": map[string]any{
			"alpha":  map[string]any{"command": "alpha", "env": map[string]string{"KEY": "private-key"}, "exposure": "direct"},
			"beta":   map[string]any{"url": "https://api.example.org/mcp", "headers": map[string]string{"Authorization": "Bearer private-key"}},
			"broken": map[string]any{"type": "sse", "url": "https://api.example.org/mcp"},
			"gamma":  map[string]any{"command": "gamma", "enabled": false},
		},
		"other": true,
	})
	writeSettings(t, filepath.Join(project, ".gcode"), map[string]any{"mcpServers": map[string]any{
		"alpha": map[string]any{"enabled": false, "env": map[string]string{"OVERRIDE": "invalid"}, "toolExposure": map[string]string{"write*": "hidden", "write_safe": "direct"}},
		"beta":  map[string]any{"url": "https://project.example.org/mcp"},
		"delta": map[string]any{"command": "delta"},
		"gamma": map[string]any{"enabled": true},
	}})
	s, err := ReadSettings(root, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Servers) != 3 || len(s.Warnings) != 2 || !s.Servers[2].Disabled || s.Servers[0].Disabled {
		t.Fatalf("untrusted settings %+v", s)
	}
	s.TrustedProjects = []string{project}
	if err := s.Save(root); err != nil {
		t.Fatal(err)
	}
	s, err = ReadSettings(root, project)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Warnings) != 1 || len(s.Servers) != 4 || s.Servers[2].Disabled || !s.Servers[0].Disabled {
		t.Fatalf("trusted settings %+v", s)
	}
	alpha, beta := s.Servers[0], s.Servers[1]
	if alpha.Env["KEY"] != "private-key" || alpha.Env["OVERRIDE"] != "" || alpha.toolExposure("write_all") != "hidden" || alpha.toolExposure("write_safe") != "direct" {
		t.Fatalf("project override lost server settings %+v", alpha)
	}
	if len(beta.Headers) > 0 || beta.URL != "https://project.example.org/mcp" {
		t.Fatalf("credentials leaked to project %+v", beta)
	}
	body, err := os.ReadFile(filepath.Join(root, settingsFile))
	if err != nil || strings.Contains(string(body), "private-key") || !strings.Contains(string(body), "broken") || !strings.Contains(string(body), "other") {
		t.Fatalf("bad settings round trip %s %v", body, err)
	}
}

func TestMCPCredentialsBoundToIdentityAndEndpoint(t *testing.T) {
	root := t.TempDir()
	original := Config{ID: "source", Name: "source", Transport: "stdio", Command: "source", Env: map[string]string{"TOKEN": "private-value"}, Args: []string{}}
	s := Settings{Servers: []Config{original}}
	if err := s.Save(root); err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadSettings(root, "")
	if err != nil || len(loaded.Servers) != 1 || !reflect.DeepEqual(loaded.Servers[0].Env, original.Env) {
		t.Fatalf("load %+v %v", loaded, err)
	}
	body, err := os.ReadFile(filepath.Join(root, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, settingsFile), []byte(strings.Replace(string(body), `"command": "source"`, `"command": "other"`, 1)), 0600); err != nil {
		t.Fatal(err)
	}
	changed, err := ReadSettings(root, "")
	if err != nil || len(changed.Servers) != 0 || len(changed.Warnings) != 1 {
		t.Fatalf("changed endpoint reused credentials %+v %v", changed, err)
	}
	if err := (Settings{}).Save(root); err != nil {
		t.Fatal(err)
	}
	body, err = os.ReadFile(filepath.Join(root, credentialFile))
	if err != nil || strings.Contains(string(body), "private-value") {
		t.Fatalf("credential cleanup %s %v", body, err)
	}
}

func TestMCPConfigResolveTrustedEnvironmentAndSecretCommand(t *testing.T) {
	t.Setenv("GCODE_MCP_EXAMPLE", "private-value")
	command := `!printf '%s' "$MCP_TEST_VALUE"`
	if runtime.GOOS == "windows" {
		command = `![Console]::WriteLine($env:MCP_TEST_VALUE)`
	}
	c := Config{
		Name: "env", ID: "env", Command: "example", CWD: "tools",
		ProcessEnv: map[string]string{"MCP_TEST_VALUE": "from-command"},
		Env:        map[string]string{"TOKEN": "prefix-${GCODE_MCP_EXAMPLE}", "GCODE_CUSTOM": command},
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "tools"), 0700); err != nil {
		t.Fatal(err)
	}
	config, cwd, err := c.resolve(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if cwd != filepath.Join(root, "tools") || config.Env["TOKEN"] != "prefix-private-value" || config.Env["GCODE_CUSTOM"] != "from-command" {
		t.Fatalf("unexpected config %+v %q", config, cwd)
	}
	if c.Env["GCODE_CUSTOM"] != command || strings.Contains(SanitizeText("from-command", config), "from-command") {
		t.Fatal("credential resolution mutated settings or leaked output")
	}
	for _, invalid := range []Config{
		{Name: "test", ID: "test", URL: "https://demo.example/mcp?api_key=secret"},
		{Name: "test", ID: "test", Command: "server", Args: []string{"--token", "secret"}},
		{Name: "test", ID: "test", Command: "server", Transport: "sse"},
	} {
		if invalid.Validate() == nil {
			t.Fatalf("accepted invalid configuration %+v", invalid)
		}
	}
}

func TestMCPExposurePatternsRetainFileOrder(t *testing.T) {
	root := t.TempDir()
	raw := `{"mcpServers":{"repo":{"command":"repo","toolExposure":{"read_*":"direct","*":"hidden","read_private":"hidden"}}}}`
	if err := os.WriteFile(filepath.Join(root, settingsFile), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		settings, err := ReadSettings(root, "")
		if err != nil || len(settings.Servers) != 1 {
			t.Fatal(err, settings.Warnings)
		}
		c := settings.Servers[0]
		if c.toolExposure("read_public") != "direct" || c.toolExposure("read_private") != "hidden" || c.toolExposure("update") != "hidden" {
			t.Fatalf("wrong order %+v", c.ToolExposure)
		}
		if err := settings.Save(root); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSettingsRejectServerOverflowBeforeWriting(t *testing.T) {
	root := t.TempDir()
	s := Settings{}
	for i := range maxServers {
		name := fmt.Sprintf("s%d", i)
		s.Servers = append(s.Servers, Config{Name: name, ID: name, Transport: "stdio", Command: "cmd"})
	}
	if err := s.Save(root); err != nil {
		t.Fatal(err)
	}
	s.Servers = append(s.Servers, Config{Name: "one-more", ID: "extra", Transport: "stdio", Command: "cmd", Env: map[string]string{"K": "val"}})
	if err := s.Save(root); err == nil {
		t.Fatal("wrote unreadable settings")
	}
	got, err := ReadSettings(root, "")
	if err != nil || len(got.Servers) != maxServers {
		t.Fatalf("servers=%d err=%v", len(got.Servers), err)
	}
	if _, err := os.Stat(filepath.Join(root, credentialFile)); !os.IsNotExist(err) {
		t.Fatalf("wrote credentials despite validation failure: %v", err)
	}
}

func TestInvalidServerKeepsBoundCredentialsOnUnrelatedSave(t *testing.T) {
	root := t.TempDir()
	one := Config{ID: "one", Name: "one", Transport: "stdio", Command: "cmd", Env: map[string]string{"K": "value"}}
	two := Config{ID: "two", Name: "two", Transport: "stdio", Command: "cmd", Env: map[string]string{"TWO": "value"}}
	if err := (Settings{Servers: []Config{one, two}}).Save(root); err != nil {
		t.Fatal(err)
	}
	setExposure := func(exposure string) {
		var data struct {
			Servers map[string]serverEntry `json:"mcpServers"`
		}
		if err := readConfig(root, settingsFile, &data); err != nil {
			t.Fatal(err)
		}
		c := data.Servers["one"]
		c.Exposure = exposure
		data.Servers["one"] = c
		writeSettings(t, root, data)
	}
	setExposure("typo")
	loaded, err := ReadSettings(root, "")
	if err != nil || len(loaded.Servers) != 1 || loaded.Servers[0].Name != "two" {
		t.Fatalf("expected only second server: %v", err)
	}
	loaded.Servers = nil
	if err := loaded.Save(root); err != nil {
		t.Fatal(err)
	}
	setExposure("")
	got, err := ReadSettings(root, "")
	if err != nil || len(got.Servers) != 1 || !reflect.DeepEqual(got.Servers[0].Env, one.Env) {
		t.Fatalf("lost original binding on repair: %v", err)
	}
	var secrets map[string]credentials
	if err := readConfig(root, credentialFile, &secrets); err != nil || len(secrets) != 1 {
		t.Fatalf("stale credentials: %d, %v", len(secrets), err)
	}
}
