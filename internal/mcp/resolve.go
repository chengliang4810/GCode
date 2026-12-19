package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"gcode/internal/processutil"
)

var envVariable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

func (c Config) resolve(ctx context.Context, cwd string) (Config, string, error) {
	config := c.Clone()
	if config.CWD != "" {
		dir := config.CWD
		if dir == "~" || strings.HasPrefix(dir, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return Config{}, "", err
			}
			dir = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(dir, "~"), "/"))
		}
		if !filepath.IsAbs(dir) {
			dir = filepath.Join(cwd, dir)
		}
		cwd = filepath.Clean(dir)
	}
	for _, values := range []map[string]string{config.Env, config.Headers} {
		for k, v := range values {
			value, err := config.resolveValue(ctx, cwd, v)
			if err != nil {
				return Config{}, "", fmt.Errorf("MCP setting %q: %w", k, err)
			}
			if value != v && value != "" {
				config.SensitiveValues = append(config.SensitiveValues, value)
			}
			values[k] = value
		}
	}
	if err := config.Validate(); err != nil {
		return Config{}, "", err
	}
	return config, cwd, nil
}

func (c Config) resolveValue(ctx context.Context, cwd, value string) (string, error) {
	if !strings.HasPrefix(value, "!") {
		var missing string
		resolved := envVariable.ReplaceAllStringFunc(value, func(match string) string {
			name := match[2 : len(match)-1]
			if v, ok := c.ProcessEnv[name]; ok {
				return v
			}
			v, ok := os.LookupEnv(name)
			if !ok {
				missing = name
			}
			return v
		})
		if missing != "" {
			return "", fmt.Errorf("undefined environment variable %s", missing)
		}
		return resolved, nil
	}
	command := strings.TrimSpace(value[1:])
	if command == "" {
		return "", errors.New("empty credential command")
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", command)
	} else {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", command)
	}
	cmd.Dir = cwd
	cmd.Env = processutil.Environment(processutil.ToolEnvironment(os.Environ()), c.ProcessEnv)
	cmd.WaitDelay = 2 * time.Second
	processutil.CancelProcessTree(cmd)
	processutil.HideConsole(cmd)
	var buf limitedValue
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("credential command failed")
	}
	text := strings.TrimSpace(buf.data.String())
	if text == "" {
		return "", errors.New("credential command returned an empty value")
	}
	return text, nil
}

type limitedValue struct{ data bytes.Buffer }

func (v *limitedValue) Write(data []byte) (int, error) {
	if v.data.Len()+len(data) > 64<<10 {
		return 0, errors.New("MCP credential exceeds 64 KiB")
	}
	return v.data.Write(data)
}

func ConnectServer(ctx context.Context, config Config, cwd string) (*Client, error) {
	return connectServer(ctx, ctx, config, cwd)
}

func connectServer(ctx, lifetime context.Context, config Config, cwd string) (*Client, error) {
	if config.Disabled {
		return nil, errors.New("MCP server is disabled")
	}
	if err := config.Validate(); err != nil {
		return nil, err
	}
	resolved, cwd, err := config.resolve(ctx, cwd)
	if err != nil {
		return nil, err
	}
	protocol := resolved.Protocol
	if protocol == "" {
		protocol = "auto"
	}
	return connect(ctx, lifetime, resolved, cwd, Options{
		ProtocolVersion: protocol,
		RequestTimeout:  time.Duration(resolved.TimeoutSeconds) * time.Second,
	})
}
