package desktop

import (
	"fmt"
	"gcode/internal/model"
	"testing"
	"time"

	"gcode/internal/appusage"
	"github.com/egoist/mygo/ui"
)

func TestSidebarUsageOpensApplicationStatisticsSettings(t *testing.T) {
	a := testApp(t)
	now := time.Date(2026, 10, 28, 8, 0, 0, 0, time.UTC)
	ledger := appusage.Ledger{
		"one": {Requests: []appusage.Record{{At: now, ModelID: "provider/model-a", Usage: model.Usage{Known: true, Input: 100, Output: 30, Cached: 60}}}},
		"two": {Requests: []appusage.Record{{At: now.AddDate(0, 0, -8), ModelID: "provider/model-b", Usage: model.Usage{Known: true, Input: 50, Output: 20, Cached: 10}}}},
	}
	tt := ui.NewTester(a.View, 1320, 1200)
	if err := tt.Click(a.t("Usage statistics")); err != nil {
		t.Fatal(err)
	}
	a.appUsage.report = ledger.Report(now).Report
	a.appUsage.generated = now
	a.appUsage.invalidateDerivedUsage()
	a.appUsage.publish()
	tt.Frame()
	if a.route != "settings" || a.section != "Usage statistics" {
		t.Fatalf("usage entry did not open settings: %s/%s", a.route, a.section)
	}
	for _, value := range []string{"200", a.t("Token activity"), a.t("Daily model usage"), a.t("Model usage"), "provider/model-a"} {
		if !tt.HasText(value) {
			t.Fatalf("usage page is missing %q", value)
		}
	}
	if tt.HasText("provider/model-b") {
		t.Fatal("default 7-day chart included an older request")
	}
	if err := tt.Click(a.t("Last 30 days")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("provider/model-b") || !tt.HasText("200") {
		t.Fatal("30-day filter lost the older model or changed lifetime totals")
	}
	heatmap := a.appUsage.usageHeatmap()
	first, last := heatmap[len(heatmap)-7], heatmap[len(heatmap)-1]
	var weekly, cumulative int64
	for i, day := range heatmap {
		cumulative += day.Tokens
		if i >= len(heatmap)-7 {
			weekly += day.Tokens
		}
	}
	hint := func(tokens int64) string {
		return fmt.Sprintf("%s – %s, %d %s", appusage.Date(first.Date), appusage.Date(last.Date), tokens, a.t("Tokens"))
	}
	for _, mode := range []struct {
		label  string
		tokens int64
	}{{"Weekly", weekly}, {"Cumulative", cumulative}} {
		if err := tt.Click(a.t(mode.label)); err != nil {
			t.Fatal(err)
		}
		if _, ok := tt.Find(hint(mode.tokens)); !ok {
			t.Fatalf("%s heatmap did not display %q", mode.label, hint(mode.tokens))
		}
	}
	if err := tt.Click(a.t("Daily")); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find(hint(cumulative)); ok {
		t.Fatal("daily heatmap retained the cumulative value")
	}
	now = now.AddDate(0, 0, 7)
	a.appUsage.report = ledger.Report(now).Report
	a.appUsage.generated = now
	a.appUsage.invalidateDerivedUsage()
	a.appUsage.publish()
	heatmap = a.appUsage.usageHeatmap()
	if !heatmap[len(heatmap)-1].Date.Equal(last.Date.AddDate(0, 0, 7)) {
		t.Fatal("refresh did not rebuild calendar bounds")
	}
	if err := tt.Click(a.t("Back to conversations")); err != nil {
		t.Fatal(err)
	}
	if a.route != "chat" {
		t.Fatal("cannot return to conversations from usage settings")
	}
}
