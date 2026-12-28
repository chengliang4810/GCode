package desktop

import (
	"fmt"
	"gcode/internal/automation"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/designsystem"
	"gcode/internal/i18n"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type automationSchedule struct {
	kind, month, day, hour, minute, step string
	weekdays                             [7]bool
}

func fixedSchedules(language string) []settingOption {
	options := []settingOption{}
	for _, minutes := range []int64{1, 2, 3, 4, 5, 6, 10, 12, 15, 20, 30, 60, 120, 180, 240, 360, 480, 720} {
		expr := fmt.Sprintf("*/%d * * * *", minutes)
		if minutes >= 60 {
			expr = fmt.Sprintf("0 */%d * * *", minutes/60)
		}
		options = append(options, settingOption{expr, i18n.Duration(language, minutes*60_000)})
	}
	return options
}

func readAutomationSchedule(d contracts.Automation, now time.Time) automationSchedule {
	if loc, err := time.LoadLocation(d.Timezone); err == nil {
		now = now.In(loc)
	}
	tomorrow := now.AddDate(0, 0, 1)
	s := automationSchedule{kind: "cron", month: strconv.Itoa(int(tomorrow.Month())), day: strconv.Itoa(tomorrow.Day()), hour: "9", minute: "0", step: "0 */1 * * *"}
	for i := 1; i <= 5; i++ {
		s.weekdays[i] = true
	}
	f := strings.Fields(d.Cron)
	if len(f) != 5 {
		return s
	}
	for _, option := range fixedSchedules("en") {
		if option.value == strings.Join(f, " ") {
			s.kind, s.step = "fixed", option.value
			return s
		}
	}
	valid := func(value string, lo, hi int) bool {
		n, err := strconv.Atoi(value)
		return err == nil && n >= lo && n <= hi && strconv.Itoa(n) == value
	}
	if !valid(f[0], 0, 59) || !valid(f[1], 0, 23) {
		return s
	}
	s.minute, s.hour = f[0], f[1]
	switch {
	case f[2] == "*" && f[3] == "*" && f[4] == "*":
		s.kind = "daily"
	case f[2] == "*" && f[3] == "*":
		var days [7]bool
		for day := range strings.SplitSeq(f[4], ",") {
			first, last, span := strings.Cut(day, "-")
			if !span {
				last = first
			}
			if !valid(first, 0, 6) || !valid(last, 0, 6) || first > last {
				return s
			}
			for i := first[0]; i <= last[0]; i++ {
				days[i-'0'] = true
			}
		}
		s.kind, s.weekdays = "weekly", days
	case valid(f[2], 1, 31) && f[3] == "*" && f[4] == "*":
		s.kind, s.day = "monthly", f[2]
	case d.Once && valid(f[2], 1, 31) && valid(f[3], 1, 12) && f[4] == "*":
		s.kind, s.day, s.month = "date", f[2], f[3]
	}
	return s
}

func (s automationSchedule) expression() string {
	prefix := s.minute + " " + s.hour + " "
	switch s.kind {
	case "daily":
		return prefix + "* * *"
	case "weekly":
		var days []string
		for i, selected := range s.weekdays {
			if selected {
				days = append(days, strconv.Itoa(i))
			}
		}
		if len(days) == 0 {
			return ""
		}
		return prefix + "* * " + strings.Join(days, ",")
	case "monthly":
		return prefix + s.day + " * *"
	case "date":
		return prefix + s.day + " " + s.month + " *"
	case "fixed":
		return s.step
	}
	return ""
}

func (s automationSchedule) nextDate(now time.Time, zone string) (time.Time, bool) {
	at, err := automation.Next(contracts.Automation{Timezone: zone, Cron: s.expression()}, now)
	return at, err == nil
}

func (s automationSchedule) apply(d *contracts.Automation) string {
	switch s.kind {
	case "cron":
		d.Cron = strings.TrimSpace(d.Cron)
	default:
		expr := s.expression()
		if expr == "" {
			return "Select at least one weekday."
		}
		if s.kind == "date" {
			if _, ok := s.nextDate(time.Now(), d.Timezone); !ok {
				return "Choose a valid date, time and time zone."
			}
			d.Once = true
		}
		d.Cron = expr
	}
	return ""
}

func automationNumbers(start, end int) []settingOption {
	options := make([]settingOption, 0, end-start+1)
	for n := start; n <= end; n++ {
		options = append(options, settingOption{strconv.Itoa(n), fmt.Sprintf("%02d", n)})
	}
	return options
}

func (a *App) automationScheduleEditor() {
	state := &a.automationUI
	s, d := &state.schedule, &state.Draft
	revision := ui.NewSignal(uint64(0))
	changed := func() { revision.Update(func(n uint64) uint64 { return n + 1 }) }
	field := func(key, label string, value *string, options []settingOption) {
		automationField(105, func() {
			selected := a.automationSelect("automation-"+key, label, value, options)
			ui.Watch(selected.Get, func(_, _ string) { changed() })
		})
	}
	var kind *ui.Signal[string]
	ui.Row().Key("automation-trigger-fields").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
		automationField(155, func() {
			kind = a.automationSelect("automation-mode", "Schedule", &s.kind, []settingOption{
				{"daily", "Daily"}, {"weekly", "Weekly"}, {"monthly", "Monthly"}, {"date", "Specific date"}, {"fixed", "Fixed interval"},
				{"cron", "Custom Cron"},
			})
			ui.Watch(kind.Get, func(current, previous string) {
				if current == "cron" {
					old := *s
					old.kind = previous
					if expr := old.expression(); expr != "" {
						d.Cron = expr
					}
				}
				if previous == "date" {
					d.Once = current == "cron"
				}
				changed()
			})
		})
		ui.DynamicOn(kind.Get, func(mode string) {
			switch mode {
			case "daily", "weekly", "monthly", "date":
				if mode == "date" {
					field("month", "Month", &s.month, automationNumbers(1, 12))
				}
				if mode == "monthly" || mode == "date" {
					field("day", "Day", &s.day, automationNumbers(1, 31))
				}
				field("hour", "Hour", &s.hour, automationNumbers(0, 23))
				field("minute", "Minute", &s.minute, automationNumbers(0, 59))
			case "fixed":
				field("step", "Every", &s.step, fixedSchedules(a.state.Settings.General.Language))
			case "cron":
				automationField(210, func() {
					retainDialogFocus(resourceText("automation-cron", "Cron expression (five fields)", &d.Cron), state.busy)
				})
			}
			automationField(150, func() {
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					ui.Text(tr("Timezone")).Style(style.TextColor(style.Palette.TextMuted))
					zone := designsystem.TextInput(&d.Timezone).Element.Key("automation-timezone").Label(tr("Timezone")).Style(style.Width(style.Fill)).OnChange(changed)
					retainDialogFocus(zone, state.busy)
				})
			})
		})
	})
	ui.Show(func() bool { return kind.Get() == "weekly" }, func() {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
			for i, label := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
				day := (i + 1) % 7
				designsystem.CheckboxOption(&s.weekdays[day], tr(label)).Key("automation-weekday-" + strconv.Itoa(day)).OnChange(changed)
			}
		})
	})
	ui.Show(func() bool { return kind.Get() != "cron" }, func() {
		ui.Text(func() string {
			revision.Get()
			expr := s.expression()
			if expr == "" {
				return tr("Select at least one weekday.")
			}
			if s.kind == "date" {
				at, ok := s.nextDate(time.Now(), d.Timezone)
				if !ok {
					return tr("Choose a valid date, time and time zone.")
				}
				return tr("Next run") + " " + at.Format("2006-01-02 15:04") + "   " + expr
			}
			return tr("Cron") + "   " + expr
		}).Key("automation-cron-preview").Style(style.Width(style.Fill), style.FontFeatures("tnum"), style.TextColor(style.Palette.TextMuted)).Selectable()
	})
	ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12)).Children(func() {
		designsystem.Checkbox(&d.Enabled, tr("Enabled")).Key("automation-enabled")
		ui.Show(func() bool { return kind.Get() != "date" }, func() {
			designsystem.Checkbox(&d.Once, tr("Run once")).Key("automation-once")
		})
	})
}
