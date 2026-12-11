package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestFilePathHeadingKeepsDistinctTailsOnNarrowScreens(t *testing.T) {
	prefix := `D:\` + strings.Repeat(`shared-workspace\`, 8)
	for name, dark := range map[string]bool{"light": false, "dark": true} {
		t.Run(name, func(t *testing.T) {
			render := func(path string) *ui.Tester {
				tt := ui.NewTester(func() {
					// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
					filePathHeading(phoneTokens(), path)
				}, 320, 120)
				tt.SetDark(dark)
				tt.Frame()
				return tt
			}
			first := render(prefix + "checkout-one")
			second := render(prefix + "checkout-two")
			if bytes.Equal(first.Image().Pix, second.Image().Pix) {
				t.Fatal("different directory tails render identically")
			}
		})
	}
}
