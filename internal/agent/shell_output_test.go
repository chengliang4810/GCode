package agent

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestShellForegroundPersistsLineOverflow(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "log.txt")
	tools, taskSet := NewToolSet(t.Context(), RunToolOptions{Shell: resolveShell("bash"), OpenOutput: func(context.Context) (io.WriteCloser, string, error) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		return f, path, err
	}})
	defer taskSet.Close()
	args, _ := json.Marshal(map[string]string{"command": `for ((i=0;i<2300;i++)); do printf 'one\n'; done; printf 'done'`})
	out, err := ownedTool(t, tools, "shell").Execute(t.Context(), dir, args)
	if err != nil || out.OutputFile != path || !strings.HasSuffix(out.Text, "done") || strings.Count(out.Text, "one\n") != maxToolLines-1 {
		t.Fatalf("tail bytes=%d file=%q err=%v", len(out.Text), out.OutputFile, err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != strings.Repeat("one\n", 2300)+"done" {
		t.Fatalf("stored bytes=%d err=%v", len(data), err)
	}
}

func TestShellPreservesOutputAcrossBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, full, tail string
		persist          bool
	}{
		{"line limit", strings.Repeat("a\n", maxToolLines), strings.Repeat("a\n", maxToolLines), false},
		{"byte limit", strings.Repeat("x", maxToolBytes), strings.Repeat("x", maxToolBytes), false},
		{"first line omitted", strings.Repeat("a", maxToolBytes) + "\ncomplete\n", "complete\n", true},
		{"blank terminal", strings.Repeat("测", maxToolBytes) + "\n\n", strings.Repeat("测", (maxToolBytes-2)/3) + "\n\n", true},
		{"line tail", "old\n" + strings.Repeat("a\n", maxToolLines-1) + "tail", strings.Repeat("a\n", maxToolLines-1) + "tail", true},
		{"byte tail", strings.Repeat("验", maxToolBytes), strings.Repeat("验", maxToolBytes/3), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "full.log")
			b := boundedOutput{ctx: t.Context(), openOutput: func(context.Context) (io.WriteCloser, string, error) {
				file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				return file, path, err
			}}
			for rest := tc.full; len(rest) > 0; {
				n := min(len(rest), 857)
				if _, err := b.Write([]byte(rest[:n])); err != nil {
					t.Fatal(err)
				}
				rest = rest[n:]
			}
			if b.OutputPath() != "" {
				t.Fatal("published incomplete file")
			}
			if err := b.Close(); err != nil {
				t.Fatal(err)
			}
			if tc.persist {
				if b.OutputPath() != path {
					t.Fatal("output path missing")
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != tc.full {
					t.Fatalf("saved %d bytes: %v", len(data), err)
				}
			} else if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("stored short output: %v", err)
			}
			tail := strings.TrimPrefix(b.String(), "[Earlier output omitted]\n")
			if !utf8.ValidString(tail) || tail != tc.tail {
				t.Fatalf("tail %d bytes, want %d", len(tail), len(tc.tail))
			}
		})
	}
}

func TestShellRejectsInvalidEnvironmentKeys(t *testing.T) {
	for _, key := range []string{"", "BAD=NAME", "BAD\x00NAME"} {
		if _, err := newShellCommand(t.Context(), t.TempDir(), resolveShell("bash"), "echo ok", map[string]string{key: "value"}); err == nil {
			t.Fatalf("accepted key %q", key)
		}
	}
}
