package main

import (
	"fmt"
	"strings"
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
	k := phoneTokens(c.Theme())
	mobile.TopBar(c, mobile.TopBarOptions{Title: a.t("GCode")})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
			ui.Text(c, a.t("Connect to your host")).FontSize(k.Large).Bold()
			ui.Text(c, a.t("This app is a remote client. Conversations, runs and tools stay on the host; the phone only shows what the host sends.")).FontSize(k.Body).TextColor(k.Muted)
			ui.Text(c, a.t("Host address")).FontSize(k.Caption).TextColor(k.Muted)
			ui.TextInput(c, &a.host).Placeholder(a.t("wss://relay.example:27656#host-id"))
			ui.Text(c, a.t("Enter the relay address and the host id the host shows you. The relay forwards encrypted bytes: it cannot read your conversations.")).FontSize(k.Caption).TextColor(k.Muted)
			ui.Text(c, a.t("A direct https:// address is a debugging option. It needs the host to open a public port, which it no longer does by default.")).FontSize(k.Caption).TextColor(k.Muted)
			ui.Text(c, a.t("Pairing code")).FontSize(k.Caption).TextColor(k.Muted)
			ui.TextInput(c, &a.code).Placeholder(a.t("Only when this phone is new to the host"))
			ui.Text(c, a.t("A new phone pairs over the relay too: enter the pairing code the host shows you. The host sets the code and is the only party that accepts it.")).FontSize(k.Caption).TextColor(k.Muted)
			label := a.t("Connect")
			if a.busy {
				// One attempt at a time: the entry says it is working and
				// stops taking taps until the answer arrives.
				label = a.t("Connecting…")
			}
			actionButton(c, k, actionOptions{Label: label, Primary: true, Disabled: a.busy, OnClick: a.connect})
			ui.Text(c, a.linkText()).FontSize(k.Body).TextColor(k.Muted)
			ui.Divider(c)
			ui.Text(c, a.t("Frame gate")).FontSize(k.Caption).TextColor(k.Muted)
			ui.Text(c, a.t("Measures this client's own work per frame without a host. The display's frame times need a device and the measurement script.")).FontSize(k.Body).TextColor(k.Muted)
			actionButton(c, k, actionOptions{Label: a.t("Open the frame gate"), OnClick: func() {
				a.screen = screenGate
				a.repaint()
			}})
		})
	})
}

func (a *app) sessionsView(c *ui.Context) {
	k := phoneTokens(c.Theme())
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
			barEntry(c, k, barEntryOptions{Label: label, Disabled: a.busy, OnClick: a.create})
		},
		Trailing: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Disconnect"), OnClick: a.disconnect})
		},
	})
	rows := a.link.sessions()
	// One connection talks to one host, so the list names that host: a person
	// with a test host and the real one open in turn can tell them apart without
	// going back to the address field (device.md §6.2).
	if label := a.link.hostLabel(); label != "" {
		ui.Row(c).FillWidth().PaddingX(k.PagePadding).PaddingY(k.GapSmall).Children(func() {
			ui.Text(c, a.t("Host %s", label)).FontSize(k.Caption).TextColor(k.Muted)
		})
	}
	if len(rows) == 0 {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
				ui.Text(c, a.t("No conversations yet")).FontSize(k.Title).Bold()
				ui.Text(c, a.t("Start one on the host; it appears here as soon as the host sends it.")).FontSize(k.Body).TextColor(k.Muted)
				ui.Text(c, a.linkText()).FontSize(k.Caption).TextColor(k.Muted)
			})
		})
		return
	}
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Children(func() {
			for i, row := range rows {
				row := row
				conversationRow(c.Key(row.ID), k, rowOptions{
					Title:    row.Title,
					Subtitle: a.subtitleWithTime(row),
					// The hairline goes between rows, not under the last one:
					// the list ends where its last row does.
					Separator: i < len(rows)-1,
					OnClick:   func() { a.open(row.ID) },
				})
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
	k := phoneTokens(c.Theme())
	title := a.t("Conversation")
	if session, ok := a.link.session(a.openSession); ok {
		title = sessionTitle(session)
	}
	mobile.TopBar(c, mobile.TopBarOptions{
		Title: title,
		Leading: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Back"), OnClick: a.back})
		},
		Trailing: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Disconnect"), OnClick: a.disconnect})
		},
	})
	rows := a.link.transcript(a.openSession)
	ui.Scroll(c).Fill().Children(func() {
		// The column fills the width the window gives it, and the composer row
		// fills the column: on a landscape phone (2400x1080) a composer sized by
		// its own content sits in the left corner and leaves half the screen
		// empty (docs/investigations/mobile-shapes-2026-12-01/report.md).
		ui.Column(c).FillWidth().Padding(k.PagePadding).Gap(k.Gap).Children(func() {
			if len(rows) == 0 {
				ui.Text(c, a.t("This conversation has no messages yet.")).FontSize(k.Body).TextColor(k.Muted)
			}
			for _, row := range rows {
				// The author line and the copy entry stay on the page, above
				// the bubble: a tap target on a tinted face would have to fight
				// the tint for its own contrast, and a finger looks for the
				// copy in the same place on every message.
				ui.Column(c).Gap(k.GapSmall).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.author(row)).FontSize(k.Caption).TextColor(k.Muted).Grow(1)
						if row.Text != "" {
							a.copyEntry(c, row)
						}
					})
					messageBubble(c, k, bubbleOptions{
						Body: row.Text,
						Tool: row.Tool,
						// "You" is the reader's own side (model.go authorLabel).
						Mine: row.Author == "You",
					})
				})
			}
			if a.notice != "" {
				// The notice is already phrased for the reader: describe (failure.go)
				// translated it where the failure was caught.
				ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
			}
			ui.Divider(c)
			ui.Row(c).FillWidth().Gap(k.GapSmall).AlignItems(ui.Center).Children(func() {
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
					actionButton(c, k, actionOptions{Label: label, Disabled: stopping, OnClick: a.stopRun})
				}
				// A send with nothing in the field cannot do anything, so the
				// button says so: half opacity and no tap, instead of a tap
				// that quietly returns.
				actionButton(c, k, actionOptions{
					Label:    a.t("Send"),
					Primary:  true,
					Disabled: strings.TrimSpace(a.draft) == "",
					OnClick:  a.send,
				})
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
	k := phoneTokens(c.Theme())
	button := ui.ButtonBase(c.Key("copy:" + row.ID)).Height(k.TapTarget).PaddingX(k.ButtonPadX).Radius(k.ButtonRadius)
	if button.Pressed() {
		button.Background(k.Hit)
	}
	state := ui.Local(button, "copied", func() copyState { return copyState{} })
	if state.fresh {
		state.fresh = false
		state.until = c.Now().Add(copyFeedback)
	}
	label, color := a.t("Copy"), k.Accent
	if state.result != "" {
		if c.Now().Before(state.until) {
			label = a.t(state.result)
			if state.result != "Copied" {
				color = k.Danger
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
		ui.Text(c, label).FontSize(k.Caption).TextColor(color)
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
	k := phoneTokens(c.Theme())
	mobile.TopBar(c, mobile.TopBarOptions{
		Title: a.t("Frame gate"),
		Leading: func() {
			barEntry(c, k, barEntryOptions{Label: a.t("Back"), OnClick: func() {
				a.screen = screenConnect
				a.repaint()
			}})
		},
	})
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(k.PagePadding).Gap(k.Gap).Children(func() {
			// The budget is a fraction of a frame, so it is stated in milliseconds:
			// the whole-second duration format would round it to zero and say nothing.
			ui.Text(c, a.t("One frame is %s at %d Hz. This client's own work on a frame must stay under %s, a quarter of it.",
				milliseconds(mobilegate.FrameBudget), mobilegate.RefreshHz,
				milliseconds(mobilegate.WorkBudget))).FontSize(k.Body).TextColor(k.Muted)
			ui.Text(c, a.t("The run folds one streamed delta per frame and projects %d messages, which is what a screen costs while a turn streams.", gateMessages)).FontSize(k.Body).TextColor(k.Muted)
			label := a.t("Start a %s run", i18n.Duration(a.language, gateDuration.Milliseconds()))
			if a.gate.running {
				label = a.t("Running…")
			}
			actionButton(c, k, actionOptions{Label: label, Primary: true, Disabled: a.gate.running, OnClick: a.startGate})
			ui.Text(c, a.t("Frames measured: %d", a.gate.stats.Count())).FontSize(k.Body)
			ui.Text(c, a.t("p50 %s", milliseconds(a.gate.stats.Percentile(0.5)))).FontSize(k.Body)
			ui.Text(c, a.t("p99 %s", milliseconds(a.gate.stats.Percentile(0.99)))).FontSize(k.Body)
			ui.Text(c, a.t("Screens built: %d, p99 %s", a.frames.Count(), milliseconds(a.frames.Percentile(0.99)))).FontSize(k.Body)
			if ok, worst := a.gate.stats.Verdict(); a.gate.stats.Count() > 0 {
				verdict := a.t("Over budget")
				if ok {
					verdict = a.t("Within budget")
				}
				ui.Text(c, a.t("%s: p99 %s against %s", verdict, roundMicro(worst), milliseconds(mobilegate.WorkBudget))).FontSize(k.Body)
			}
			ui.Text(c, a.t("This is the Go side only. Display frame times and dropped frames need a device: run scripts/mobile-frame-gate and record its report.")).FontSize(k.Caption).TextColor(k.Muted)
			if a.notice != "" {
				// The notice is already phrased for the reader: describe (failure.go)
				// translated it where the failure was caught.
				ui.Text(c, a.notice).FontSize(k.Caption).TextColor(k.Muted)
			}
		})
	})
}
