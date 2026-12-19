package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStdioMCPChildTemporaryEnvironment(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	temporary, proof := t.TempDir(), filepath.Join(t.TempDir(), "environment.json")
	before := os.Getenv("TEMP")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := Connect(ctx, Config{Name: "temp-proof", Command: executable,
		Args: []string{"-test.run=^TestMCPHelper$"}, Env: map[string]string{
			"GCODE_TEST_MCP_HELPER": "1", "GCODE_TEST_MCP_ENV_PROOF": proof,
			"TEMP": temporary, "TMP": temporary, "TMPDIR": temporary,
		}}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	data, err := os.ReadFile(proof)
	if err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if err := json.Unmarshal(data, &values); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"TEMP", "TMP", "TMPDIR"} {
		if values[key] != temporary {
			t.Fatalf("%s = %q", key, values[key])
		}
	}
	if os.Getenv("TEMP") != before {
		t.Fatal("MCP child changed host TEMP")
	}
}

func TestMCPProcessEnvironmentKeepsExplicitUserPriority(t *testing.T) {
	defaults := map[string]string{"TEMP": "host-scratch", "TMP": "host-scratch", "TMPDIR": "host-scratch"}
	original := Config{
		Env:        map[string]string{"TEMP": "user-directory", "CUSTOM": "user", "CUSTOM_TOKEN": "private-token"},
		ProcessEnv: map[string]string{"HOST_SETTING": "host-setting"},
	}
	merged := original.WithEnvironment(defaults)
	if merged.Env["TEMP"] != "user-directory" || merged.Env["TMP"] != "" || merged.ProcessEnv["TMP"] != "host-scratch" || merged.ProcessEnv["HOST_SETTING"] != "host-setting" {
		t.Fatalf("wrong environment layers: %+v", merged)
	}
	merged.Env["CUSTOM"] = "modified"
	merged.ProcessEnv["HOST_SETTING"] = "modified"
	merged.ProcessEnv["TMP"] = "modified"
	if original.Env["CUSTOM"] != "user" || len(original.Env) != 3 {
		t.Fatal("runtime defaults mutated persistent MCP configuration")
	}
	if original.ProcessEnv["HOST_SETTING"] != "host-setting" || defaults["TMP"] != "host-scratch" {
		t.Fatal("runtime defaults retain mutable map aliases")
	}
	if got := SanitizeText("host-scratch/artifact.json user-directory private-token", merged); got != "host-scratch/artifact.json user-directory [redacted]" {
		t.Fatalf("host scratch and explicit credentials were conflated: %s", got)
	}
	wire, err := json.Marshal(merged)
	if err != nil || strings.Contains(string(wire), "host-scratch") || strings.Contains(string(wire), "host-setting") || strings.Contains(string(wire), "ProcessEnv") {
		t.Fatalf("host runtime metadata escaped configuration JSON: %s %v", wire, err)
	}
}
