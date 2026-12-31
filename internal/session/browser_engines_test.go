package session

import (
	"strings"
	"testing"

	"gcode/internal/browser"
	"gcode/internal/model"
)

func TestBrowserPromptDescribesOnlyTheSelectedPage(t *testing.T) {
	for engine, scope := range map[browser.Engine]string{
		browser.Embedded: "isolated temporary tab in GCode",
		browser.Isolated: "isolated temporary tab in headless PinchTab",
		browser.Chrome:   "Chrome tab explicitly shared",
	} {
		t.Run(string(engine), func(t *testing.T) {
			p := Prompt{Browser: engine}
			req := model.Request{Tools: []model.Tool{{Name: "browser_read"}}}
			p.Apply(&req, "")
			if strings.Count(req.System, "# Browser") != 1 || !strings.Contains(req.System, scope) || strings.Contains(req.System, "%s") {
				t.Fatalf("incorrect browser scope %s", engine)
			}
			if engine == browser.Chrome && (strings.Contains(req.System, "isolated temporary tab") || !strings.Contains(req.System, "Stay on that origin")) {
				t.Fatal("personal page mistakenly described as disposable")
			}
			if engine != browser.Embedded && strings.Contains(req.System, "Use page scripts") {
				t.Fatal("unavailable page scripts advertised")
			}
			req = model.Request{}
			p.Apply(&req, "")
			if strings.Contains(req.System, "# Browser") {
				t.Fatal("browser prompt remained without tools")
			}
		})
	}
}
