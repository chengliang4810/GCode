package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestProjectFileRowKeepsDistinctDirectoryTailsOnNarrowScreens(t *testing.T) {
	const title = "Project"
	for _, tc := range []struct {
		name, prefix, short string
	}{
		{"Windows", `D:\` + strings.Repeat(`shared-workspace\`, 8), `D:\work\checkout-one`},
		{"Linux", "/" + strings.Repeat("shared-workspace/", 8), "/srv/work/checkout-one"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			render := func(path string) (*ui.Tester, ui.Rect) {
				t.Helper()
				tt := ui.NewTester(func() {
					// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
					fileRow(phoneTokens(), fileRowOptions{
						Name: title, Subtitle: path, Directory: true, Project: true, OnClick: func() {},
					})
				}, 320, 120)
				row, found := tt.AccessByRole(ui.RoleButton, title)
				if !found || row.Description != path {
					t.Fatalf("project button did not retain its complete path in accessibility: %+v", row)
				}
				return tt, row.Bounds
			}
			first, firstBounds := render(tc.prefix + "checkout-one")
			second, secondBounds := render(tc.prefix + "checkout-two")
			short, shortBounds := render(tc.short)
			if firstBounds != secondBounds || firstBounds != shortBounds {
				t.Fatalf("path length changed the row bounds: %v %v %v", firstBounds, secondBounds, shortBounds)
			}
			if bytes.Equal(first.Image().Pix, second.Image().Pix) {
				t.Fatal("different directory tails render identically")
			}
			if _, found := short.Find(tc.short); !found {
				t.Fatalf("short path %q is missing", tc.short)
			}
		})
	}
}
