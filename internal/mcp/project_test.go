package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMCPProjectSaveSeparatesCredentialStoresAndRestoresGlobal(t *testing.T) {
	root, project, other := t.TempDir(), t.TempDir(), t.TempDir()
	global := Settings{TrustedProjects: []string{project, other}, Servers: []Config{
		{ID: "alpha", Name: "alpha", Command: "global", Env: map[string]string{"TOKEN": "from-global"}, Exposure: "direct"},
		{ID: "remote", Name: "remote", URL: "https://api.example.org/mcp", Headers: map[string]string{"Authorization": "Bearer global"}},
	}}
	if err := global.Save(root); err != nil {
		t.Fatal(err)
	}
	if _, err := global.Project(root, t.TempDir()); err == nil {
		t.Fatal("untrusted project accepted")
	}
	local, err := global.Project(root, project)
	if err != nil {
		t.Fatal(err)
	}
	if err = local.Override("alpha", false); err != nil {
		t.Fatal(err)
	}
	local.Servers = append(local.Servers, Config{ID: "local", Name: "remote", URL: "https://local.example.org/mcp", Headers: map[string]string{"Authorization": "Bearer private-local"}})
	if err = local.Save(root); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(project, ".gcode", settingsFile))
	if err != nil || strings.Contains(string(data), "private-local") || strings.Contains(string(data), "global") || strings.Contains(string(data), "TOKEN") {
		t.Fatalf("project credentials or inherited endpoint written to the project: %v %s", err, data)
	}
	effective, err := ReadSettings(root, project)
	if err != nil || len(effective.Servers) != 2 || !effective.Servers[0].Disabled || effective.Servers[0].Env["TOKEN"] != "from-global" || effective.Servers[1].Headers["Authorization"] != "Bearer private-local" {
		t.Fatalf("effective settings not restored: %v %v", err, effective.Warnings)
	}
	if err = effective.Save(root); err == nil {
		t.Fatal("merged project settings overwritten as global")
	}
	if err = os.Mkdir(filepath.Join(other, ".gcode"), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(other, ".gcode", settingsFile), data, 0600); err != nil {
		t.Fatal(err)
	}
	copy, err := ReadSettings(root, other)
	if err != nil || len(copy.Warnings) != 1 || len(copy.Servers) != 2 || copy.Servers[1].URL != "https://api.example.org/mcp" {
		t.Fatalf("copied project gained access to credentials: %v %v", err, copy.Warnings)
	}
	if err := global.Save(root); err != nil {
		t.Fatal(err)
	}
	global, err = ReadSettings(root, "")
	if err != nil || global.Servers[0].Disabled {
		t.Fatal(err)
	}
	local, err = global.Project(root, project)
	if err != nil || !local.Inherits("alpha") || len(local.Servers) != 2 {
		t.Fatalf("missing project override %v %v", err, local.Warnings)
	}
	local.Servers = slices.DeleteFunc(local.Servers, func(c Config) bool { return c.ID == "alpha" })
	if err = local.Save(root); err != nil {
		t.Fatal(err)
	}
	effective, err = ReadSettings(root, project)
	if err != nil || effective.Servers[0].Disabled || effective.Servers[1].ID != "local" {
		t.Fatal("removing override did not restore the global server")
	}
	local.Servers = nil
	if err = local.Save(root); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(root, credentialFile))
	if err != nil || strings.Contains(string(data), "private-local") || !strings.Contains(string(data), "from-global") {
		t.Fatal("deleted project credentials retained")
	}
	global.TrustedProjects = nil
	if err = global.Save(root); err != nil {
		t.Fatal(err)
	}
	if err = local.Save(root); err == nil {
		t.Fatal("revoked project could still write settings")
	}
}

func TestMCPProjectIdenticalEndpointCannotReuseGlobalCredentials(t *testing.T) {
	root, project := t.TempDir(), t.TempDir()
	server := Config{ID: "shared", Name: "shared", URL: "https://example.org/mcp"}
	private := server.Clone()
	private.Headers = map[string]string{"Authorization": "Bearer global-only"}
	global := Settings{TrustedProjects: []string{project}, Servers: []Config{private}}
	if err := global.Save(root); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(project, ".gcode")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, settingsFile), data, 0600); err != nil {
		t.Fatal(err)
	}
	local, err := global.Project(root, project)
	if err != nil || len(local.Servers) != 0 || len(local.Warnings) != 1 {
		t.Fatalf("copied host credential ID accepted by project: %v %v", err, local.Warnings)
	}
	local.Servers = []Config{server}
	if err := local.Save(root); err != nil {
		t.Fatal(err)
	}
	effective, err := ReadSettings(root, project)
	if err != nil || len(effective.Servers) != 1 || len(effective.Servers[0].Headers) != 0 {
		t.Fatal("project endpoint received global headers")
	}
	local.Servers[0].Headers = map[string]string{"Authorization": "Bearer project-only"}
	if err := local.Save(root); err != nil {
		t.Fatal(err)
	}
	global.Servers[0].Headers["Authorization"] = "Bearer rotated"
	if err := global.Save(root); err != nil {
		t.Fatal(err)
	}
	for dir, want := range map[string]string{project: "Bearer project-only", "": "Bearer rotated"} {
		settings, err := ReadSettings(root, dir)
		if err != nil || len(settings.Servers) != 1 || settings.Servers[0].Headers["Authorization"] != want {
			t.Fatalf("independent rotation lost credentials for %q", dir)
		}
	}
}

func TestMCPProjectCannotReplaceGlobalConfiguration(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, ".gcode")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	settings := Settings{TrustedProjects: []string{home}, Servers: []Config{{ID: "global", Name: "global", Command: "service"}}}
	if err := settings.Save(root); err != nil {
		t.Fatal(err)
	}
	if _, err := settings.Project(root, home); err != ErrGlobalProject {
		t.Fatalf("read project: %v", err)
	}
	got, err := ReadSettings(root, home)
	if err != nil || len(got.Servers) != 1 || len(got.Warnings) != 0 || got.effective {
		t.Fatalf("overlapping MCP configuration: %v, warnings: %v", err, got.Warnings)
	}
	isolated := t.TempDir()
	overrides, err := settings.Project(isolated, home)
	if err != nil {
		t.Fatal(err)
	}
	if err := overrides.Save(root); err != ErrGlobalProject {
		t.Fatalf("save project over global data: %v", err)
	}
}
