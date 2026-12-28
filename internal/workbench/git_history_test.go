package workbench

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/gitworkspace"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestGitHistorySurfaceLoadsRefreshesAndScopes(t *testing.T) {
	s, core, _ := testWorkspace(t)
	one := standaloneSession(t, core, "one")
	two := standaloneSession(t, core, "two")
	empty := standaloneSession(t, core, "empty")
	git := func(dir string, args ...string) {
		t.Helper()
		if _, err := gitworkspace.Output(t.Context(), dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{one.CWD, two.CWD} {
		git(dir, "init", "-b", "main")
		git(dir, "config", "user.name", "host author")
		git(dir, "config", "user.email", "author@example.invalid")
		git(dir, "config", "commit.gpgSign", "false")
	}
	git(one.CWD, "commit", "--allow-empty", "-m", "real host commit")
	git(two.CWD, "commit", "--allow-empty", "-m", "second repository")
	snapshot := projectSnapshot(t, core)
	s.Update(snapshot)
	s.SwitchSession(one.ID)
	s.OpenSurface("history")
	tt := ui.NewTester(s.historyView, 900, 600)
	if !tt.HasText("real host commit") || !tt.HasText("host author") {
		t.Fatalf("missing real data: %v", tt.Texts())
	}
	git(one.CWD, "branch", "topic,HEAD")
	git(one.CWD, "tag", "v1,stable")
	git(one.CWD, "switch", "-c", "topic,a")
	git(one.CWD, "commit", "--allow-empty", "-m", "after refresh")
	if err := tt.Click("Refresh"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("after refresh") {
		t.Fatal("refresh did not query host")
	}
	commits := s.gitHistory.result.Commits
	if len(commits) != 2 || !commitIsHead(commits[0]) || commitIsHead(commits[1]) {
		t.Fatalf("only the current commit should be HEAD: %+v", commits)
	}
	if !tt.HasText("topic,HEAD") || !tt.HasText("tag: v1,stable") || !tt.HasText("HEAD -> topic,a") {
		t.Fatalf("split ref labels: %v", tt.Texts())
	}
	if err := tt.Click("real host commit"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText(strings.Join(commits[1].Refs, ", ")) {
		t.Fatalf("missing original ref names in details: %v", tt.Texts())
	}
	if err := tt.Click("Close"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	generation := s.gitHistory.generation
	s.Update(snapshot)
	if s.gitHistory.generation != generation {
		t.Fatal("unrelated snapshot reloaded git")
	}
	s.historySearch.Set("not present")
	tt.Frame()
	if !tt.HasText("No matching commits.") {
		t.Fatal("missing search empty state")
	}
	s.SwitchSession(two.ID)
	s.OpenSurface("history")
	tt.Frame()
	if !tt.HasText("second repository") || tt.HasText("real host commit") {
		t.Fatalf("switch retained previous repository: %v", tt.Texts())
	}
	if err := os.Remove(empty.CWD); err != nil {
		t.Fatal(err)
	}
	s.SwitchSession(empty.ID)
	s.OpenSurface("history")
	tt.Frame()
	if !tt.HasText("Could not load Git history") || s.gitHistory.error == "" || !tt.HasText(s.gitHistory.error) {
		t.Fatalf("load error hidden: %v", tt.Texts())
	}
	if err := os.Mkdir(empty.CWD, 0700); err != nil {
		t.Fatal(err)
	}
	s.refreshGitHistory(true)
	tt.Frame()
	if !tt.HasText("The current directory is not a Git repository.") {
		t.Fatal("non-repo state missing")
	}
	git(empty.CWD, "init", "-b", "main")
	s.refreshGitHistory(true)
	tt.Frame()
	if !tt.HasText("This repository has no commits yet.") {
		t.Fatal("empty repo state missing")
	}
}

func TestGitHistoryThemesWidthsAndDetails(t *testing.T) {
	for _, dark := range []bool{false, true} {
		for _, width := range []int{420, 1100} {
			for _, language := range []string{"en", "zh-CN"} {
				t.Run(fmt.Sprintf("dark=%t/%d/%s", dark, width, language), func(t *testing.T) {
					s, _, _ := testWorkspace(t)
					s.gitHistory.result = contracts.GitHistoryResult{Repository: true, Commits: []contracts.Commit{{SHA: "1234567890abcdef", Subject: "真实提交标题", Author: "提交作者", AuthoredAt: time.Now(), Refs: []string{"HEAD -> main"}}}}
					tt := ui.NewTester(func() {
						c := ui.Current()
						theme := ui.LightTheme()
						if dark {
							theme = ui.DarkTheme()
						}
						c.SetTheme(theme)
						ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() { s.historyView() })
					}, float32(width), 600)
					tt.SetLocale(language)
					if !tt.HasText("真实提交标题") || !tt.HasText("提交作者") {
						t.Fatalf("history not rendered: %v", tt.Texts())
					}
					if err := tt.Click("真实提交标题"); err != nil {
						t.Fatal(err)
					}
					tt.Frame()
					if s.commitID.Peek() == "" || !tt.HasText("1234567890abcdef") {
						t.Fatal("commit details did not open")
					}
					if dir := os.Getenv("GCODE_HISTORY_EVIDENCE"); dir != "" {
						if err := os.MkdirAll(dir, 0755); err != nil {
							t.Fatal(err)
						}
						f, err := os.Create(filepath.Join(dir, fmt.Sprintf("history-%t-%d-%s.png", dark, width, language)))
						if err != nil {
							t.Fatal(err)
						}
						defer f.Close()
						if err := png.Encode(f, tt.Image()); err != nil {
							t.Fatal(err)
						}
					}
				})
			}
		}
	}
}

func TestGitHistoryCompactToolsKeepsSubjectAndMovesMetadataToDetails(t *testing.T) {
	s, _, _ := testWorkspace(t)
	const subject = "A commit subject that must remain readable"
	const author = "compact author"
	const sha = "1234567890abcdef"
	s.gitHistory.result = contracts.GitHistoryResult{
		Repository: true,
		Commits: []contracts.Commit{{
			SHA:        sha,
			Subject:    subject,
			Author:     author,
			AuthoredAt: time.Now(),
			Refs:       []string{"HEAD -> main", "tag: v1", "topic/long-running"},
		}},
	}

	tt := ui.NewTester(s.historyView, 360, 600)
	tt.Frame()
	if !tt.HasText(subject) {
		t.Fatalf("compact history hid the commit subject: %v", tt.Texts())
	}
	if tt.HasText(author) || tt.HasText(shortSHA(sha)) || tt.HasText("topic/long-running") {
		t.Fatalf("compact history still spent list space on metadata: %v", tt.Texts())
	}
	if err := tt.Click(subject); err != nil {
		t.Fatal(err)
	}
	if s.commitID.Peek() == "" || !tt.HasText(author) || !tt.HasText(sha) || !tt.HasText("topic/long-running") {
		t.Fatalf("commit details did not restore metadata: %v", tt.Texts())
	}
}

func TestGitHistoryCompactToolsScrollsToOlderCommits(t *testing.T) {
	s, _, _ := testWorkspace(t)
	commits := make([]contracts.Commit, 50)
	for i := range commits {
		commits[i] = contracts.Commit{SHA: fmt.Sprintf("%040x", i+1), Subject: fmt.Sprintf("History entry %d", i+1)}
	}
	s.gitHistory.result = contracts.GitHistoryResult{Repository: true, Commits: commits}
	tt := ui.NewTester(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill)).Children(func() {
			ui.Box().Style(style.Grow(1))
			ui.Column().Style(style.Width(360), style.Height(style.Fill)).Children(func() { s.historyView() })
		})
	}, 900, 600)
	tt.Frame()
	tt.Scroll(ui.Point{X: 800, Y: 320}, 0, 2500)
	if err := tt.Click(commits[len(commits)-1].Subject); err != nil {
		t.Fatal(err)
	}
	if s.commitID.Peek() != commits[len(commits)-1].SHA || s.commitID.Peek() == "" {
		t.Fatal("scrolling to an older commit did not open its details")
	}
}
