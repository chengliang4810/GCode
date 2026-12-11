package desktop

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/i18n"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	footerUsageForceInterval = 30 * time.Second
	footerUsagePollInterval  = 5 * time.Minute
)

type composerUsageState struct {
	session, target, provider string
	accountsOpen              bool
	context                   hoverPanelState
	loaded                    bool
	lastForced, nextPoll      time.Time
	errorText                 string
	sequence                  uint64
	refreshes                 map[uint64]bool
	switches                  map[uint64]footerAccountSwitch
	switchVersions            map[string]uint64
}

type footerAccountSwitch struct {
	target, provider, loginProvider string
	selected                        string
	previous                        map[string]bool
}

func (s footerAccountSwitch) group() string {
	return s.target + "\x00" + s.provider + "\x00" + s.loginProvider
}

// Frozen proto/providers.rs signs_in && reports_usage; the local catalog
// retains its original "openai" identifier for Codex.
func footerUsageProvider(id string) bool {
	switch id {
	case "claude", "openai", "codex", "cursor", "grok", "devin", "opencode", "pi", "hermes", "muse":
		return true
	}
	return false
}

func footerAccountFraction(accounts []contracts.ProviderAccount, target, provider string) (float64, bool) {
	if !footerUsageProvider(provider) {
		return 0, false
	}
	for _, account := range accounts {
		if account.TargetID != target || account.ProviderID != provider || !account.InUse {
			continue
		}
		if len(account.Usage) == 0 {
			return 0, false
		}
		fraction := float64(0)
		for _, window := range account.Usage {
			fraction = max(fraction, max(0, min(1, window.UsedPercent/100)))
		}
		return fraction, true
	}
	return 0, false
}

// Agent usage uses Rust f32::round; context labels use formatted precision.
func footerAccountPercent(fraction float64) string {
	return fmt.Sprintf("%.0f%%", math.Round(fraction*100))
}

func footerCount(n uint64) string {
	s := strconv.FormatUint(n, 10)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}

func footerContextDetails(usage contracts.ContextUsage, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	if usage.HasWindow() {
		if usage.Tokens != nil {
			remaining := uint64(0)
			if *usage.Window > *usage.Tokens {
				remaining = *usage.Window - *usage.Tokens
			}
			return i18n.In(lang, "%s / %s Token\n%s Token remaining", footerCount(*usage.Tokens), footerCount(*usage.Window), footerCount(remaining))
		}
		return i18n.In(lang, "%s Token capacity\nWaiting for context usage", footerCount(*usage.Window))
	}
	if usage.Tokens != nil {
		return i18n.In(lang, "%s Token used\nContext limit not reported", footerCount(*usage.Tokens))
	}
	return i18n.In(lang, "Context usage not reported by this harness yet")
}

func footerUsageColor(p design.Tokens, fraction float64, account bool) style.Color {
	warn, danger := .75, .90
	if account {
		warn, danger = .80, .95
	}
	if fraction >= danger {
		return p.Danger
	}
	if fraction >= warn {
		return p.Warning
	}
	if account {
		return p.Accent
	}
	return p.Muted
}

func (a *App) trackFooterUsage(state *composerUsageState, session contracts.Session, provider string, side bool) {
	c := ui.Current()
	target := session.DeviceID
	if target == "" {
		target = a.deviceID
	}
	if target == "" {
		target = "local"
	}
	if side {
		provider = ""
	}
	if state.session != session.ID || state.target != target || state.provider != provider {
		state.accountsOpen, state.context = false, hoverPanelState{}
		state.errorText = ""
	}
	if state.target != target {
		state.loaded = false
		state.lastForced = time.Time{}
	}
	state.session, state.target, state.provider = session.ID, target, provider
	if side || !footerUsageProvider(provider) {
		return
	}
	now := c.Now()
	if state.nextPoll.IsZero() {
		state.nextPoll = now.Add(footerUsagePollInterval)
	}
	if !state.loaded {
		state.loaded = true
		a.refreshFooterUsage(state, now)
	}
	if !now.Before(state.nextPoll) {
		state.nextPoll = now.Add(footerUsagePollInterval)
		a.refreshFooterUsage(state, now)
	}
	// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
	c.After(max(time.Millisecond, state.nextPoll.Sub(now)))
}

func (a *App) refreshFooterUsage(state *composerUsageState, now time.Time) {
	if !state.lastForced.IsZero() && now.Sub(state.lastForced) < footerUsageForceInterval {
		return
	}
	state.lastForced = now
	state.sequence++
	if state.refreshes == nil {
		state.refreshes = make(map[uint64]bool)
	}
	state.refreshes[state.sequence] = true
	a.dispatch(contracts.Command{Kind: "provider.accounts.refresh", Version: state.sequence, Integration: &contracts.IntegrationRequest{TargetID: state.target, Value: "force"}})
}

func (a *App) footerUsageCommandFinished(command contracts.Command, err error) bool {
	state := &a.footerUsage
	if command.Integration == nil || command.Version == 0 {
		return false
	}
	if command.Kind == "provider.accounts.refresh" && state.refreshes[command.Version] {
		delete(state.refreshes, command.Version)
		// Source account_usage::load retains its previous cache on list errors.
		return true
	}
	pending, ok := state.switches[command.Version]
	if command.Kind != "provider.account.switch" || !ok {
		return false
	}
	delete(state.switches, command.Version)
	nextVersion := uint64(0)
	for version, later := range state.switches {
		if version > command.Version && later.group() == pending.group() && (nextVersion == 0 || version < nextVersion) {
			nextVersion = version
		}
	}
	if nextVersion != 0 && err != nil {
		// The next choice was made against this optimistic choice. If this
		// request failed, its rollback baseline must skip the failed choice.
		next := state.switches[nextVersion]
		next.previous = pending.previous
		state.switches[nextVersion] = next
	}
	if state.switchVersions[pending.group()] > command.Version {
		return true
	}
	if err != nil {
		for i := range a.state.Integrations.Accounts {
			account := &a.state.Integrations.Accounts[i]
			if account.TargetID == pending.target && account.ProviderID == pending.provider && account.LoginProvider == pending.loginProvider {
				if active, exists := pending.previous[account.ID]; exists {
					account.InUse = active
				}
			}
		}
		if state.target == pending.target && state.provider == pending.provider {
			state.errorText = err.Error()
		}
	}
	return true
}

func (a *App) switchFooterAccount(state *composerUsageState, selected contracts.ProviderAccount) {
	if selected.InUse || !selected.Switchable {
		return
	}
	previous := make(map[string]bool)
	for i := range a.state.Integrations.Accounts {
		account := &a.state.Integrations.Accounts[i]
		if account.TargetID == selected.TargetID && account.ProviderID == selected.ProviderID && account.LoginProvider == selected.LoginProvider {
			previous[account.ID] = account.InUse
			account.InUse = account.ID == selected.ID
		}
	}
	state.sequence++
	if state.switches == nil {
		state.switches = make(map[uint64]footerAccountSwitch)
	}
	state.switches[state.sequence] = footerAccountSwitch{target: selected.TargetID, provider: selected.ProviderID, loginProvider: selected.LoginProvider, selected: selected.ID, previous: previous}
	if state.switchVersions == nil {
		state.switchVersions = make(map[string]uint64)
	}
	state.switchVersions[state.switches[state.sequence].group()] = state.sequence
	state.errorText = ""
	a.dispatch(contracts.Command{Kind: "provider.account.switch", Version: state.sequence, Integration: &contracts.IntegrationRequest{TargetID: selected.TargetID, ProviderID: selected.ProviderID, AccountID: selected.ID}})
}

// Preserve a visible optimistic choice when an unrelated snapshot arrives
// before its command response. The cache remains the shared integrations DTO.
func (a *App) projectFooterAccountSwitches(snapshot *contracts.Snapshot) {
	latest := make(map[string]uint64)
	for version, pending := range a.footerUsage.switches {
		key := pending.group()
		latest[key] = max(latest[key], version)
	}
	for _, version := range latest {
		pending := a.footerUsage.switches[version]
		for i := range snapshot.Integrations.Accounts {
			account := &snapshot.Integrations.Accounts[i]
			if account.TargetID == pending.target && account.ProviderID == pending.provider && account.LoginProvider == pending.loginProvider {
				account.InUse = account.ID == pending.selected
			}
		}
	}
}

func (a *App) composerUsage(session contracts.Session, state *composerUsageState, side bool) {
	c := ui.Current()
	provider := a.selectedModel().ProviderID
	a.trackFooterUsage(state, session, provider, side)
	now := c.Now()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("composer-usage:" + session.ID)
	ui.Row().Style(style.NoShrink(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		if fraction, exists := footerAccountFraction(a.state.Integrations.Accounts, state.target, state.provider); exists {
			color := footerUsageColor(a.palette, fraction, true)
			textColor := color
			if fraction < .8 {
				textColor = a.palette.Muted
			}
			trigger := a.footerRing("Account usage", footerAccountPercent(fraction), fraction, color, textColor, state.accountsOpen)
			trigger.OnClick(func() {
				state.accountsOpen = !state.accountsOpen
				state.context = hoverPanelState{}
				if state.accountsOpen {
					a.refreshFooterUsage(state, now)
				}
			})
			a.footerPopover(trigger, &state.accountsOpen, "Account usage menu", 400, false, func() { a.footerAccountsCard(state) })
		} else {
			state.accountsOpen = false
		}
		usage := a.state.ContextUsage[session.ID]
		// An empty conversation, and a turn whose first reply has not reported
		// any context yet, has nothing to paint: the ring and its card only
		// appear once the core supplies a count or a capacity.
		if !usage.HasWindow() && usage.Tokens == nil {
			state.context = hoverPanelState{}
			return
		}
		fraction, known := usage.Fraction()
		color := a.palette.Faint
		if known {
			color = footerUsageColor(a.palette, fraction, false)
		}
		contextLabel := tr("Context usage")
		if side {
			contextLabel += tr(" in ") + session.Title
		}
		// TODO(mygo 1.0): footerRing no longer takes a context: give the key to the element it makes with .Key
		trigger := a.footerRing(contextLabel, "", fraction, color, color, state.context.open)
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		pointer := trigger.Hovered()
		hovered := pointer
		if pointer && !state.context.suppressed && !state.context.open {
			state.context.open, state.context.keyboard, state.accountsOpen = true, false, false
			// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
			c.Invalidate()
		}
		trigger.OnClick(func() {
			state.context.open, state.context.suppressed, state.context.keyboard = true, false, !pointer
			state.accountsOpen = false
		})
		if state.context.open {
			panel := a.footerPopover(trigger, &state.context.open, "Context window menu", 360, false, func() {
				a.footerContextCard(usage)
			})
			// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
			hovered = panel.Hovered() || hovered
			if !state.context.open {
				state.context.suppressed, state.context.keyboard = true, false
			}
		}
		state.context.finish(hovered)
	})
}

// Context counts follow the active language; unknown usage remains unknown.
func footerContextSummary(usage contracts.ContextUsage, language string) string {
	count := func(n uint64) string {
		if language == "zh-CN" && n >= 10000 {
			return strings.TrimSuffix(strconv.FormatFloat(float64(n)/10000, 'f', 1, 64), ".0") + "万"
		}
		return footerCount(n)
	}
	if !usage.HasWindow() {
		// A reported count without a capacity is still a real reading; only a
		// completely unreported usage is unknown. The used/capacity shape keeps
		// the unknown denominator explicit.
		if usage.Tokens == nil {
			return "—"
		}
		return count(*usage.Tokens) + "/—"
	}
	if usage.Tokens == nil {
		return "—/" + count(*usage.Window)
	}
	fraction, _ := usage.Fraction()
	return fmt.Sprintf("%s/%s (%.1f%%)", count(*usage.Tokens), count(*usage.Window), fraction*100)
}

func (a *App) footerContextCard(usage contracts.ContextUsage) {
	fraction, known := usage.Fraction()
	ui.Column().Style(style.Width(style.Fill), style.Padding(8), style.Gap(16)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(24), style.Align(style.Center), style.Gap(12)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Context window")).Style(style.FontSize(design.TextSize(design.TextBase)), style.FontWeight(500), style.TextColor(a.palette.Text))
			ui.Box().Style(style.Grow(1))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(footerContextSummary(usage, a.state.Settings.General.Language)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted), style.SingleLine(true), style.FontFeatures("tnum"))
		})
		// TODO(mygo 1.0): .Background(a.palette.Faint.Alpha(.12)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Key("context-capacity-progress").Label("context-capacity-progress").Style(style.Width(style.Fill), style.Height(8), style.Radius(4), style.Background(a.palette.Faint.Alpha(.12)), style.Overflow(style.Clip)).Tooltip(footerContextDetails(usage, a.state.Settings.General.Language)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			if !known || fraction <= 0 {
				return
			}
			bounds.W *= float32(min(1, max(0, fraction)))
			p.FillGradient(bounds, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{{At: 0, Color: a.palette.Accent}, {At: .72, Color: a.palette.Accent}, {At: 1, Color: a.palette.Accent.Alpha(.6)}}}, 4)
		})
	})
}

func (a *App) footerRing(label, value string, fraction float64, arc, text style.Color, open bool) ui.Element {
	// TODO(mygo 1.0): .Radius(design.Controls().ButtonRadius) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Radius(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	button := ui.ButtonBase().Style(style.Height(max(24, design.TextSize(design.TextSmall)*1.5)), style.Padding(0, 6), style.Radius(design.Controls().ButtonRadius), style.Gap(5), style.Align(style.Center), style.TextColor(text)).Label(tr(label))
	if value != "" {
		button.Tooltip(tr(label) + ": " + tr(value))
	}
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if open || button.Hovered() {
		ink := style.Hex("#000000")
		if a.palette.Dark {
			ink = style.Hex("#ffffff")
		}
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		button.Background(ink.Alpha(.05))
	}
	track := a.palette.Faint.Alpha(.25)
	button.Children(func() {
		ui.Box().Style(style.Width(16), style.Height(16)).Draw(func(p *ui.Painter, bounds ui.Rect) {
			paintFooterArc(p, bounds, 1, track)
			paintFooterArc(p, bounds, max(0, min(1, fraction)), arc)
		})
		if value != "" {
			ui.Text(value).Style(style.FontSize(design.TextSize(design.TextSmall)), style.SingleLine(true), style.FontFeatures("tnum"))
		}
	})
	return button
}

func paintFooterArc(p *ui.Painter, bounds ui.Rect, fraction float64, color style.Color) {
	if fraction <= 0 {
		return
	}
	steps := max(2, int(math.Ceil(64*fraction)))
	path := ui.Path{}
	for i := 0; i <= steps; i++ {
		angle := -math.Pi/2 + 2*math.Pi*fraction*float64(i)/float64(steps)
		x, y := bounds.X+bounds.W/2+6*float32(math.Cos(angle)), bounds.Y+bounds.H/2+6*float32(math.Sin(angle))
		if i == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	p.StrokePath(&path, 1.8, color)
}

func (a *App) footerPopover(anchor ui.Element, open *bool, label string, width float32, alignStart bool, body func()) ui.Element {
	return ui.PopoverBase(anchor, open, func(panel ui.Element) {
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		panel.Label(tr(label)).Margin(0, 0, 6, 0).Padding(4).Gap(2).Radius(12)
		if alignStart {
			// TODO(mygo 1.0): .AttachTo is not in 1.0: see docs/ui/migration.md
			panel.AttachTo(anchor, style.AnchorTopStart, style.AnchorBottomStart)
		} else {
			// TODO(mygo 1.0): .SnapToWindow is not in 1.0: see docs/ui/migration.md
			panel.AttachTo(anchor, style.AnchorTopEnd, style.AnchorBottomEnd).SnapToWindow(8)
		}
		if !a.frosted() {
			panel = design.OverlayShadow(panel)
		}
		a.floatingSurface(panel, 12)
		if width > 0 {
			// TODO(mygo 1.0): .Width is an attribute now: put s.Width(…) in the element's Style, given a signal or a function of the state
			panel.Width(width)
		}
		panel.Children(body)
	})
}

func (a *App) footerHeading(label string) {
	size := design.TextSize(design.TextSmall)
	// TODO(mygo 1.0): .FixedLineHeight(a.footerTextHeight(size)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FixedLineHeight(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(trackedHeading(tr(label))).Style(style.Padding(6, 8, 4, 8), style.FontSize(size), style.FixedLineHeight(a.footerTextHeight(size)), style.TextColor(a.palette.Muted), style.FontWeight(500))
}

// GPUI's inherited phi leading is snapped to physical pixels before the
// column is sized. Unattached fixtures use their explicitly validated 1x grid.
func (a *App) footerTextHeight(size float32) float32 {
	scale := float32(1)
	if a.win != nil {
		scale = max(1, float32(mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor))
	}
	return float32(math.Ceil(float64(size*1.618034*scale)-.5)) / scale
}

// A tracked heading is gone: the interface tells hierarchy through weight and
// gray, and an all-caps micro label with widened letters only imitates it.
func trackedHeading(label string) string {
	return strings.TrimSpace(label)
}

func (a *App) footerAccountsCard(state *composerUsageState) {
	c := ui.Current()
	name := "Agent"
	for _, provider := range a.state.Providers {
		if provider.ID == state.provider {
			name = provider.Name
			break
		}
	}
	a.footerHeading(name + tr(" accounts"))
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, account := range a.state.Integrations.Accounts {
		if account.TargetID != state.target || account.ProviderID != state.provider {
			continue
		}
		account := account
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("footer-account:" + account.TargetID + ":" + account.ID)
		// TODO(mygo 1.0): .TextColor(a.palette.Text.Alpha(.9)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		row := ui.ButtonBase().Style(style.Width(style.Fill), style.Padding(6, 8), style.Radius(7), style.Gap(10), style.Align(style.Center), style.Justify(style.Start), style.TextColor(a.palette.Text.Alpha(.9))).Label(tr("Use account: ") + footerAccountName(account))
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if account.InUse || row.Hovered() {
			// TODO(mygo 1.0): .TextColor is an attribute now: put s.TextColor(…) in the element's Style, given a signal or a function of the state
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(modelSelectionColor(a.centralControls().modelPopupPalette())).TextColor(a.palette.Text)
		}
		if !account.InUse && account.Switchable {
			row.OnClick(func() { a.switchFooterAccount(state, account) })
		}
		row.Children(func() {
			ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				ui.Text(footerAccountName(account)).Style(style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5), style.FontWeight(500), style.SingleLine(true))
				if account.Plan != "" || account.InUse || len(account.Usage) == 0 && account.UsageError != "" {
					ui.Row().Style(style.Wrap(true), style.GapX(8), style.GapY(2), style.FontSize(design.TextSize(design.TextBase)), style.LineHeight(1.5)).Children(func() {
						if account.Plan != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(account.Plan).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
						}
						if account.InUse {
							// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Accent)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(tr("In use")).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Accent)))
						} else if len(account.Usage) == 0 && account.UsageError != "" {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(account.UsageError).Style(style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
						}
					})
				}
			})
			ui.Column().Style(style.NoShrink(true), style.Gap(2)).Tooltip(tr(footerAccountResets(account.Usage, a.now(), a.state.Settings.General.Language))).Children(func() {
				for i, window := range account.Usage {
					if i == 2 {
						break
					}
					a.footerUsageMeter(window)
				}
			})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if state.errorText != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(state.errorText).Style(style.Padding(4, 8), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Readable(a.palette.Danger)))
	}
}

func footerAccountName(account contracts.ProviderAccount) string {
	if account.Email != "" {
		return account.Email
	}
	if account.DisplayName != "" {
		return account.DisplayName
	}
	return "Unknown account"
}

func footerAccountResets(windows []contracts.UsageWindow, now time.Time, language ...string) string {
	lang := "en"
	if len(language) > 0 {
		lang = language[0]
	}
	parts := make([]string, 0, len(windows))
	for _, window := range windows {
		label := i18n.In(lang, window.Label)
		if !window.ResetsAt.IsZero() {
			format := "Jan 2"
			hours := int64(window.ResetsAt.Sub(now) / time.Hour)
			if hours < 22 {
				format = "3:04 PM"
			} else if hours < 24*7 {
				format = "Mon"
			}
			label += i18n.In(lang, ": resets ") + i18n.Date(lang, window.ResetsAt.Local(), format)
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, ", ")
}

func (a *App) footerUsageMeter(window contracts.UsageWindow) {
	fraction := max(0, min(1, window.UsedPercent/100))
	color, alpha := footerUsageColor(a.palette, fraction, true), float32(.8)
	if fraction >= .8 {
		alpha = .9
	}
	textColor := a.palette.Muted
	if fraction >= .8 {
		textColor = color
	}
	wash := style.Hex("#000000")
	if a.palette.Dark {
		wash = style.Hex("#ffffff")
	}
	ui.Row().Style(style.Height(16), style.Gap(8), style.Align(style.Center)).Children(func() {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(window.Label).Style(style.Width(52), style.NoShrink(true), style.SingleLine(true), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(a.palette.Muted))
		// TODO(mygo 1.0): .Background(wash.Alpha(.08)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(style.Width(88), style.Height(4), style.NoShrink(true), style.Radius(2), style.Background(wash.Alpha(.08)), style.Overflow(style.Clip)).Children(func() {
			if fraction > 0 {
				// TODO(mygo 1.0): .Width(88 * float32(max(.015, fraction))) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Background(color.Alpha(alpha)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Box().Style(style.Width(88*float32(max(.015, fraction))), style.Height(4), style.Radius(2), style.Background(color.Alpha(alpha)))
			}
		})
		// TODO(mygo 1.0): .TextColor(textColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(footerAccountPercent(fraction)).Style(style.Width(34), style.NoShrink(true), style.TextAlign(style.End), style.FontSize(design.TextSize(design.TextBase)), style.TextColor(textColor), style.FontFeatures("tnum"))
	})
}
