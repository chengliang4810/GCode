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
				tt := ui.NewTester(func(c *ui.Context) {
					filePathHeading(c, phoneTokens(c.Theme()), path)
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
