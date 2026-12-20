package desktop

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"gcode/internal/appusage"
	"gcode/internal/contracts"
)

func usageApp(t *testing.T) *App {
	t.Helper()
	return projectApp(t, t.TempDir(), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Complete."},"finish_reason":"stop"}],"usage":{"prompt_tokens":20,"completion_tokens":5,"total_tokens":25}}

data: [DONE]

`)
	})
}

func TestRefreshAppUsageReportsClosedHost(t *testing.T) {
	app := testApp(t)
	if err := app.service.Close(); err != nil {
		t.Fatal(err)
	}
	app.refreshAppUsage()
	if app.appUsage.errorText == "" {
		t.Fatal("closed host was not reported")
	}
}

func TestRefreshAppUsageUsesCoreReportWithoutReadingResidentMessages(t *testing.T) {
	app := usageApp(t)
	first, second := app.state.Sessions[0].ID, app.state.Sessions[1].ID
	sendDesktopMessage(t, app, first, "First question")
	sendDesktopMessage(t, app, second, "Another question")
	sendDesktopMessage(t, app, first, "Follow-up")
	app.state.Messages = nil
	app.refreshAppUsage()
	if app.appUsage.errorText != "" {
		t.Fatal(app.appUsage.errorText)
	}
	if got := app.appUsage.report.Summary.Total; got != 75 {
		t.Fatalf("tokens across conversations=%d, want 75", got)
	}
}

func TestRefreshAppUsagePreservesCalendarTimeFromRead(t *testing.T) {
	app := usageApp(t)
	sendDesktopMessage(t, app, app.state.Sessions[0].ID, "Today")
	app.appUsage.report.GeneratedAt = time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC)
	report, err := app.service.(contracts.ApplicationUsageService).ReadApplicationUsage(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	app.refreshAppUsage()
	if appusage.Date(app.appUsage.report.GeneratedAt) != appusage.Date(report.GeneratedAt) || app.appUsage.report.Days[appusage.Date(report.GeneratedAt)].Tokens != 25 {
		t.Fatalf("wrong calendar day: generated=%v want=%v", app.appUsage.report.GeneratedAt, report.GeneratedAt)
	}
}
