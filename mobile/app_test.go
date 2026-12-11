package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
)

func TestSystemBackReturnsThroughMobileScreens(t *testing.T) {
	tests := []struct {
		name    string
		setup   func(*app)
		want    int
		project string
	}{
		{
			name: "conversation",
			setup: func(a *app) {
				a.screen = screenTranscript
				a.openSession = "s1"
				a.link.mirror.state.Sessions = []contracts.Session{{ID: "s1"}}
			},
			want: screenSessions,
		},
		{
			name: "project sessions",
			setup: func(a *app) {
				a.screen = screenSessions
				a.projectID = "books"
				a.link.mirror.state.Projects = []contracts.Project{{ID: "books", Name: "Books"}}
			},
			want: screenSessions,
		},
		{
			name:  "frame gate",
			setup: func(a *app) { a.screen = screenGate },
			want:  screenSettings,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			a := newApp()
			test.setup(a)
			tt := build(t, a)

			tt.Key(0, ui.KeyBack)
			if a.screen != test.want || a.projectID != test.project {
				t.Fatalf("system Back left screen=%d project=%q, want screen=%d project=%q", a.screen, a.projectID, test.want, test.project)
			}
		})
	}
}

func TestSystemBackWalksUpTheFilesDestination(t *testing.T) {
	a := newApp()
	a.screen = screenFiles
	a.fileProjectID = "books"
	a.fileDir = "src"
	a.filePreview = filePreviewState{path: "src/main.go"}
	tt := build(t, a)

	tt.Key(0, ui.KeyBack)
	if a.filePreview.path != "" || a.fileProjectID != "books" || a.fileDir != "src" {
		t.Fatalf("first system Back changed files to project=%q dir=%q preview=%q", a.fileProjectID, a.fileDir, a.filePreview.path)
	}
	tt.Key(0, ui.KeyBack)
	if a.fileDir != "" || a.fileProjectID != "books" {
		t.Fatalf("second system Back changed files to project=%q dir=%q", a.fileProjectID, a.fileDir)
	}
	tt.Key(0, ui.KeyBack)
	if a.fileProjectID != "" || a.screen != screenFiles {
		t.Fatalf("third system Back did not leave the file project: screen=%d project=%q", a.screen, a.fileProjectID)
	}
}

func TestSystemBackDoesNotCompeteWithOpenPanels(t *testing.T) {
	a := newApp()
	a.screen = screenTranscript
	a.openSession = "s1"
	a.link.mirror.state.Sessions = []contracts.Session{{ID: "s1"}}
	a.phone.panelOpen.Set(true)
	tt := build(t, a)

	tt.Key(0, ui.KeyBack)
	if a.screen != screenTranscript || !a.phone.panelOpen.Get() {
		t.Fatalf("system Back bypassed the open phone panel: screen=%d panel=%v", a.screen, a.phone.panelOpen.Get())
	}
}

func TestSystemBackLeavesTheConversationRootForAndroid(t *testing.T) {
	a := newApp()
	a.screen = screenSessions
	tt := build(t, a)

	tt.Key(0, ui.KeyBack)
	if a.screen != screenSessions {
		t.Fatalf("system Back changed the root screen to %d", a.screen)
	}
}
