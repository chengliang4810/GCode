package desktop

import (
	"fmt"

	"gcode/internal/contracts"
	"gcode/internal/design"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (a *App) billingSettings() {
	revision := a.integrationUI.pageUpdates()
	ui.Dynamic(func() {
		revision.Get()
		a.billingSettingsContent()
	})
}

func (a *App) billingSettingsContent() {
	a.integrationSubtitle("Credits run your Cloud sessions.")
	b := a.state.Integrations.Billing
	if b.LoadState == contracts.LoadLoading {
		a.integrationLoading("Loading billing")
		return
	}
	if b.LoadState == contracts.LoadError {
		a.settingsCard(func() { a.integrationError(tr("Couldn't load billing: ")+b.Error, "billing.refresh", nil) })
		return
	}
	if !b.Available {
		a.settingsCard(func() {
			a.settingsRow("Billing isn't set up on this server yet, so plans and credits can't be bought here.", "", func() {})
		})
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if b.Notice != "" {
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Success)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(b.Notice).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Readable(a.palette.Success)), s.Padding(8, 16))
	}
	if b.Checkout != nil && b.Checkout.State == "waiting" {
		a.settingsCard(func() {
			a.settingsRow("Finish in your browser — this page updates when it's done.", "", func() {
				textButton(tr("Dismiss")).OnClick(func() { a.dispatch(contracts.Command{Kind: "billing.checkout.dismiss"}) })
			})
		})
	}
	sectionTitle(tr("Credits"))
	a.settingsCard(func() {
		credits := b.Credits
		ui.Column().Style(s.Width(s.Fill), s.Padding(16), s.Gap(14)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.End)).Children(func() {
				ui.Text(integrationCredits(credits.Total)).Style(s.FontSize(design.TextSize(design.TextTitleLarge)), s.FontWeight(500))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("credits")).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.Margin(0, 0, 3, 5))
				ui.Spacer()
				label := integrationHours(credits.Total, a.state.Settings.General.Language)
				if credits.Total <= 0 {
					label = "Choose a plan or buy credits to run Cloud"
				}
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr(label)).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.Margin(0, 0, 3, 0))
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if credits.Monthly+credits.Extra > 0 {
				ui.Box().Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Overflow(s.Clip)).Draw(func(p *ui.Painter, r ui.Rect) {
					fraction := float32(credits.Monthly / max(1, credits.Monthly+credits.Extra))
					p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * fraction, H: r.H}, a.palette.Text.Alpha(.7), 0)
					p.Fill(ui.Rect{X: r.X + r.W*fraction, Y: r.Y, W: r.W * (1 - fraction), H: r.H}, a.palette.Text.Alpha(.3), 0)
				})
			}
		})
		line()
		description, value := "No plan yet — choose one below", "—"
		if credits.MonthlyTotal > 0 {
			description = fmt.Sprintf(tr("Of %s"), integrationCredits(credits.MonthlyTotal))
			if !credits.MonthlyEndsAt.IsZero() {
				description = fmt.Sprintf(tr("Of %s, resets on %s"), integrationCredits(credits.MonthlyTotal), date(credits.MonthlyEndsAt.Local(), "Jan 2"))
			}
			value = integrationCredits(credits.Monthly)
		}
		a.settingsRow("Plan credits", description, func() { ui.Text(value).Style(s.FontSize(design.TextSize(design.TextBase))) })
		line()
		a.settingsRow("Extra credits", "Never expires. Used once plan credits run out.", func() {
			ui.Text(integrationCredits(credits.Extra)).Style(s.FontSize(design.TextSize(design.TextBase)))
		})
	})
	sectionTitle(tr("Plan"))
	ui.Row().Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		for _, plan := range b.Plans {
			a.billingPlanCard(b, plan)
		}
	})
	if b.Subscription != nil {
		plan := contracts.BillingPlan{}
		for _, p := range b.Plans {
			if p.ID == b.Subscription.PlanID {
				plan = p
			}
		}
		detail := fmt.Sprintf(tr("Renews %s."), date(b.Subscription.PeriodEnd.Local(), "Jan 2"))
		if b.Subscription.CancelAtPeriodEnd {
			detail = fmt.Sprintf(tr("Ends %s. You keep its credits until then."), date(b.Subscription.PeriodEnd.Local(), "Jan 2"))
		}
		if b.Subscription.Status == "past_due" {
			detail = "Your last payment didn't go through — update your card to keep your plan."
		}
		a.settingsCard(func() {
			a.settingsRow(fmt.Sprintf(tr("%s, %s a month"), plan.Name, integrationPrice(plan.PriceCents)), detail, func() {
				textButton(tr("Manage subscription")).Disabled(b.Checkout != nil && b.Checkout.State == "waiting").OnClick(func() { a.dispatch(contracts.Command{Kind: "billing.manage"}) })
			})
		})
	}
	sectionTitle(tr("Extra credits"))
	if a.integrationUI.Packs < 1 {
		a.integrationUI.Packs = 1
	}
	packs := a.integrationUI.Packs
	a.settingsCard(func() {
		a.settingsRow(fmt.Sprintf(tr("%s credits"), integrationCredits(b.Pack.Credits*float64(packs))), fmt.Sprintf(tr("Never expires: %s"), integrationHours(b.Pack.Credits*float64(packs), a.state.Settings.General.Language)), func() {
			// TODO(mygo 1.0): .Background(a.palette.Text.Alpha(.04)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Height(32), s.Radius(8), s.Background(a.palette.Text.Alpha(.04)), s.Align(s.Center)).Children(func() {
				iconButton("minus", tr("Fewer packs")).Disabled(packs <= 1).OnClick(func() {
					a.integrationUI.Packs = max(1, packs-1)
					a.integrationUI.refreshPage()
				})
				ui.Text(integrationCredits(float64(packs))).Style(s.MinWidth(24), s.TextAlign(s.Center), s.FontSize(design.TextSize(design.TextBase)))
				iconButton("plus", tr("More packs")).Disabled(packs >= 20).OnClick(func() {
					a.integrationUI.Packs = min(20, packs+1)
					a.integrationUI.refreshPage()
				})
			})
			textButton(fmt.Sprintf(tr("Buy for %s"), integrationPrice(b.Pack.PriceCents*packs))).Style(s.MinWidth(96)).Disabled(!b.Available || b.Checkout != nil && b.Checkout.State == "waiting").OnClick(func() {
				a.dispatch(contracts.Command{Kind: "billing.buy", Integration: &contracts.IntegrationRequest{Packs: packs}})
			})
		})
	})
}

func (a *App) billingPlanCard(b contracts.BillingState, plan contracts.BillingPlan) {
	current := b.Subscription != nil && b.Subscription.PlanID == plan.ID
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("billing-plan-"+plan.ID).Style(s.Grow(1), s.MinWidth(0), s.Padding(16), s.Gap(8), s.Radius(12), s.Background(a.palette.Card), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
			ui.Text(plan.Name).Style(s.FontSize(design.TextSize(design.TextBase)), s.FontWeight(500))
			ui.Spacer()
			if current {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Current")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
			}
		})
		ui.Row().Style(s.Align(s.End), s.Gap(3)).Children(func() {
			ui.Text(integrationPrice(plan.PriceCents)).Style(s.FontSize(design.TextSize(design.TextTitle)), s.FontWeight(500))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("/ month")).Style(s.FontSize(design.TextSize(design.TextSmall)), s.TextColor(a.palette.Muted))
		})
		ui.Textf(tr("%s credits"), integrationCredits(plan.MonthlyCredits)).Style(s.FontSize(design.TextSize(design.TextBase)))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(integrationHours(plan.MonthlyCredits, a.state.Settings.General.Language)).Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted))
		label := tr("Choose ") + plan.Name
		if current {
			label = "Current plan"
		} else if b.Subscription != nil {
			label = "Switch"
		}
		textButton(tr(label)).Label(tr(label) + " " + plan.Name).Style(s.Width(s.Fill)).Disabled(!b.Available || current || b.Checkout != nil && b.Checkout.State == "waiting").OnClick(func() {
			a.dispatch(contracts.Command{Kind: "billing.subscribe", Integration: &contracts.IntegrationRequest{Value: plan.ID}})
		})
	})
}
