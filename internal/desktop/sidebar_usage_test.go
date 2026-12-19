package desktop

import (
	"fmt"
	"testing"
	"time"

	"gcode/internal/appusage"

	"gcode/internal/contracts"
	"github.com/egoist/mygo/ui"
)

func TestSidebarUsageOpensApplicationStatisticsSettings(t *testing.T) {
	a := testApp(t)
	now := a.now()
	messages := map[string][]contracts.Message{
		"one": {{ID: "one", ModelID: "provider/model-a", CreatedAt: now, Usage: contracts.Usage{InputTokens: 100, OutputTokens: 30, CachedTokens: 60}}},
		"two": {{ID: "two", ModelID: "provider/model-b", CreatedAt: now.AddDate(0, 0, -8), Usage: contracts.Usage{InputTokens: 50, OutputTokens: 20, CachedTokens: 10}}},
	}
	a.state.Messages = messages
	a.state.Runs = nil
	usage := contracts.ApplicationUsage{Records: make(map[string][]contracts.UsageRecord, len(messages))}
	for sessionID, sessionMessages := range messages {
		usage.Records[sessionID] = contracts.UsageRecordsFromMessages(sessionMessages)
	}

	tt := ui.NewTester(a.View, 1320, 1200)
	if err := tt.Click(a.t("Usage statistics")); err != nil {
		t.Fatal(err)
	}
	a.appUsage.report = appusage.BuildWithRecords(usage.Records, messages, nil, now)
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
	a.now = func() time.Time { return now.AddDate(0, 0, 7) }
	a.appUsage.report = appusage.BuildWithRecords(usage.Records, messages, nil, a.now())
	a.appUsage.generated = a.now()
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
