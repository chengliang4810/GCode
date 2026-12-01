package main

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"gcode/internal/i18n"
	"gcode/internal/mobilegate"
)

// t translates one interface message. The desktop and the phone share the
// catalog in internal/i18n, so the same sentence reads the same on both.
func (a *app) t(message string, args ...any) string {
	return i18n.In(a.language, message, args...)
}

// linkText is what the screen says about the connection right now.
func (a *app) linkText() string {
	phase, problem, frames := a.link.state()
	switch phase {
	case phaseConnecting:
		return a.t("Connecting to the host…")
	case phaseLive:
		return a.t("Connected. %d frames received.", frames)
	case phaseLost:
		// The reason is the sentence: "disconnected" alone says nothing a person
		// can act on, and describing the failure already names what went wrong.
		if problem != nil {
			return a.describe(problem)
		}
		return a.t("Disconnected.")
	default:
		if a.notice != "" {
			return a.notice
		}
		return a.t("Not connected.")
	}
}

func (a *app) connectView(c *ui.Context) {
	t := c.Theme()
	mobile.TopBar(c, mobile.TopBarOptions{Title: a.t("GCode")})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(16).Gap(12).Children(func() {
			ui.Text(c, a.t("Connect to your host")).FontSize(22).Bold()
			ui.Text(c, a.t("This app is a remote client. Conversations, runs and tools stay on the host; the phone only shows what the host sends.")).TextColor(t.TextMuted)
			ui.Text(c, a.t("Host address")).FontSize(13).TextColor(t.TextMuted)
			ui.TextInput(c, &a.host).Placeholder(a.t("wss://relay.example:27656#host-id"))
			ui.Text(c, a.t("Enter the relay address and the host id the host shows you. The relay forwards encrypted bytes: it cannot read your conversations.")).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, a.t("A direct https:// address is a debugging option. It needs the host to open a public port, which it no longer does by default.")).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, a.t("Pairing code")).FontSize(13).TextColor(t.TextMuted)
			ui.TextInput(c, &a.code).Placeholder(a.t("Only when this phone is new to the host"))
			ui.Text(c, a.t("A new phone pairs over the relay too: enter the pairing code the host shows you. The host sets the code and is the only party that accepts it.")).FontSize(13).TextColor(t.TextMuted)
			label := a.t("Connect")
			if a.busy {
				label = a.t("Connecting…")
			}
			if ui.Button(c, label).Clicked() {
				a.connect()
			}
			ui.Text(c, a.linkText()).FontSize(14).TextColor(t.TextMuted)
			ui.Divider(c)
			ui.Text(c, a.t("Frame gate")).FontSize(13).TextColor(t.TextMuted)
			ui.Text(c, a.t("Measures this client's own work per frame without a host. The display's frame times need a device and the measurement script.")).FontSize(14).TextColor(t.TextMuted)
			if ui.Button(c, a.t("Open the frame gate")).Clicked() {
				a.screen = screenGate
				a.repaint()
			}
		})
	})
}

func (a *app) sessionsView(c *ui.Context) {
	t := c.Theme()
	mobile.TopBar(c, mobile.TopBarOptions{
		Title: a.t("Conversations"),
		// Every conversation belongs to the host, so the phone asks the host
		// for a new one (app.create) instead of adding a row of its own. The
		// entry is one word on purpose: at 320 DIP an English "New conversation"
		// squeezes the title between the two ends of the bar.
		Leading: func() {
			label := a.t("New")
			if a.busy {
				label = a.t("Creating…")
			}
			ui.Text(c, label).FontSize(15).TextColor(t.Accent).PaddingX(8).OnClick(a.create)
		},
		Trailing: func() {
			ui.Text(c, a.t("Disconnect")).FontSize(15).TextColor(t.Accent).PaddingX(8).OnClick(a.disconnect)
		},
	})
	rows := a.link.sessions()
	// One connection talks to one host, so the list names that host: a person
	// with a test host and the real one open in turn can tell them apart without
	// going back to the address field (device.md §6.2).
	if label := a.link.hostLabel(); label != "" {
		ui.Row(c).FillWidth().PaddingX(16).PaddingY(4).Children(func() {
			ui.Text(c, a.t("Host %s", label)).FontSize(13).TextColor(t.TextMuted)
		})
	}
	if len(rows) == 0 {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Padding(16).Gap(8).Children(func() {
				ui.Text(c, a.t("No conversations yet")).FontSize(18).Bold()
				ui.Text(c, a.t("Start one on the host; it appears here as soon as the host sends it.")).TextColor(t.TextMuted)
				ui.Text(c, a.linkText()).FontSize(13).TextColor(t.TextMuted)
			})
		})
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Children(func() {
			for _, row := range rows {
				row := row
				mobile.ListRow(c.Key(row.ID), mobile.RowOptions{
					Title:      row.Title,
					Subtitle:   a.subtitleWithTime(row),
					Disclosure: true,
				}).OnClick(func() { a.open(row.ID) })
				ui.Divider(c)
			}
		})
	})
}

// subtitleWithTime adds how long ago the conversation moved, in whole seconds
// through the shared duration format (AGENTS.md §4).
func (a *app) subtitleWithTime(row sessionRow) string {
	if row.Updated.IsZero() {
		return row.Subtitle
	}
	ago := time.Since(row.Updated)
	if ago < 0 {
		ago = 0
	}
	elapsed := i18n.Duration(a.language, ago.Milliseconds())
	if row.Subtitle == "" {
		return elapsed
	}
	return fmt.Sprintf("%s, %s", row.Subtitle, elapsed)
}

func (a *app) transcriptView(c *ui.Context) {
	t := c.Theme()
	title := a.t("Conversation")
	if session, ok := a.link.session(a.openSession); ok {
		title = sessionTitle(session)
	}
	mobile.TopBar(c, mobile.TopBarOptions{
		Title: title,
		Leading: func() {
			ui.Text(c, a.t("Back")).FontSize(15).TextColor(t.Accent).PaddingX(8).OnClick(a.back)
		},
		Trailing: func() {
			ui.Text(c, a.t("Disconnect")).FontSize(15).TextColor(t.Accent).PaddingX(8).OnClick(a.disconnect)
		},
	})
	rows := a.link.transcript(a.openSession)
	ui.Scroll(c).Fill().Children(func() {
		// The column fills the width the window gives it, and the composer row
		// fills the column: on a landscape phone (2400x1080) a composer sized by
		// its own content sits in the left corner and leaves half the screen
		// empty (docs/investigations/mobile-shapes-2026-12-01/report.md).
		ui.Column(c).FillWidth().Padding(16).Gap(12).Children(func() {
			if len(rows) == 0 {
				ui.Text(c, a.t("This conversation has no messages yet.")).TextColor(t.TextMuted)
			}
			for _, row := range rows {
				ui.Column(c).Gap(2).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.author(row)).FontSize(13).TextColor(t.TextMuted).Grow(1)
						if row.Text != "" {
							a.copyEntry(c, row)
						}
					})
					if row.Text != "" {
						ui.Text(c, row.Text).Selectable()
					}
					if row.Tool != "" {
						ui.Text(c, row.Tool).FontSize(14).TextColor(t.TextMuted)
					}
				})
			}
			if a.notice != "" {
				// The notice is already phrased for the reader: describe (failure.go)
				// translated it where the failure was caught.
				ui.Text(c, a.notice).FontSize(13).TextColor(t.TextMuted)
			}
			ui.Divider(c)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Row(c).Grow(1).Basis(0).Children(func() {
					ui.TextInput(c, &a.draft).FillWidth().Placeholder(a.t("Message the host"))
				})
				// The stop entry is there exactly while the host is running a
				// turn: a request the host has already settled has nothing to
				// cancel, and a stopped one names the phase it is in
				// (docs/investigations/relay-only-2026-12-01/polish.md §4).
				if running, stopping := a.link.runState(a.openSession); running {
					label := a.t("Stop")
					if stopping {
						label = a.t("Stopping…")
					}
					if ui.Button(c, label).Clicked() && !stopping {
						a.stopRun()
					}
				}
				if ui.Button(c, a.t("Send")).Clicked() {
					a.send()
				}
			})
		})
	})
}

// copyFeedback is how long a message's copy entry shows what the tap did.
const copyFeedback = 1500 * time.Millisecond

// copyState is what one message's copy entry says just after a tap: the label
// it shows in place of "Copy", and until when.
type copyState struct {
	result string
	fresh  bool
	until  time.Time
}

// copyEntry copies one message's body. The phone draws its own text, so it has
// no system selection menu: a long press selects nothing and nothing offers
// "Copy", which left the reader unable to take a reply off the screen
// (docs/investigations/relay-only-2026-12-01/polish.md §4). One tap on the
// message's own entry writes that one body to the system clipboard and says so
// where the tap landed, rather than in a toast that would cover the composer.
func (a *app) copyEntry(c *ui.Context, row transcriptRow) {
	t := c.Theme()
	button := ui.ButtonBase(c.Key("copy:"+row.ID)).Padding(12, 16).Radius(8)
	state := ui.Local(button, "copied", func() copyState { return copyState{} })
	if state.fresh {
		state.fresh = false
		state.until = c.Now().Add(copyFeedback)
	}
	label, color := a.t("Copy"), t.Accent
	if state.result != "" {
		if c.Now().Before(state.until) {
			label = a.t(state.result)
			if state.result != "Copied" {
				color = t.Danger
			}
			c.After(state.until.Sub(c.Now()))
		} else {
			state.result = ""
		}
	}
	// The button paints its own label: Label only names it for assistive
	// technology, so a button with no children is read out and drawn as
	// nothing (the first build of this entry shipped exactly that way).
	button.Label(label).Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(color)
	})
	if !button.Clicked() {
		return
	}
	text := row.Text
	c.WriteClipboardThen(text, func(err error) {
		state.result = "Copied"
		if err != nil {
			state.result = "Copy failed. Try again."
		}
		state.fresh = true
	})
}

// milliseconds states a sub-second budget without rounding it to "0s".
func milliseconds(d time.Duration) string {
	return fmt.Sprintf("%.1f ms", float64(d)/float64(time.Millisecond))
}

func (a *app) author(row transcriptRow) string {
	switch row.Author {
	case "You":
		return a.t("You")
	case "GCode":
		return a.t("GCode")
	}
	return row.Author
}

func (a *app) paintGate(c *ui.Context) {
	t := c.Theme()
	mobile.TopBar(c, mobile.TopBarOptions{
		Title: a.t("Frame gate"),
		Leading: func() {
			ui.Text(c, a.t("Back")).FontSize(15).TextColor(t.Accent).PaddingX(8).OnClick(func() {
				a.screen = screenConnect
				a.repaint()
			})
		},
	})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(16).Gap(12).Children(func() {
			// The budget is a fraction of a frame, so it is stated in milliseconds:
			// the whole-second duration format would round it to zero and say nothing.
			ui.Text(c, a.t("One frame is %s at %d Hz. This client's own work on a frame must stay under %s, a quarter of it.",
				milliseconds(mobilegate.FrameBudget), mobilegate.RefreshHz,
				milliseconds(mobilegate.WorkBudget))).TextColor(t.TextMuted)
			ui.Text(c, a.t("The run folds one streamed delta per frame and projects %d messages, which is what a screen costs while a turn streams.", gateMessages)).TextColor(t.TextMuted)
			label := a.t("Start a %s run", i18n.Duration(a.language, gateDuration.Milliseconds()))
			if a.gate.running {
				label = a.t("Running…")
			}
			if ui.Button(c, label).Clicked() && !a.gate.running {
				a.startGate()
			}
			ui.Text(c, a.t("Frames measured: %d", a.gate.stats.Count())).FontSize(14)
			ui.Text(c, a.t("p50 %s", milliseconds(a.gate.stats.Percentile(0.5)))).FontSize(14)
			ui.Text(c, a.t("p99 %s", milliseconds(a.gate.stats.Percentile(0.99)))).FontSize(14)
			ui.Text(c, a.t("Screens built: %d, p99 %s", a.frames.Count(), milliseconds(a.frames.Percentile(0.99)))).FontSize(14)
			if ok, worst := a.gate.stats.Verdict(); a.gate.stats.Count() > 0 {
				verdict := a.t("Over budget")
				if ok {
					verdict = a.t("Within budget")
				}
				ui.Text(c, a.t("%s: p99 %s against %s", verdict, roundMicro(worst), milliseconds(mobilegate.WorkBudget))).FontSize(14)
			}
			ui.Text(c, a.t("This is the Go side only. Display frame times and dropped frames need a device: run scripts/mobile-frame-gate and record its report.")).FontSize(13).TextColor(t.TextMuted)
			if a.notice != "" {
				// The notice is already phrased for the reader: describe (failure.go)
				// translated it where the failure was caught.
				ui.Text(c, a.notice).FontSize(13).TextColor(t.TextMuted)
			}
		})
	})
}
