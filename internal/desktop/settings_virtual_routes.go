package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

type virtualRouteEditor struct {
	open, busy, existing bool
	choosing             bool
	query                string
	errorText            string
	draft                contracts.VirtualRoute
}

var routeStrategies = []settingOption{
	{string(contracts.RouteOrder), "In order"},
	{string(contracts.RouteRotate), "Round robin"},
	{string(contracts.RouteWeight), "Weighted round robin"},
	{string(contracts.RouteManual), "Manual selection"},
	{string(contracts.RouteFit), "Context fit"},
	{string(contracts.RouteFast), "Fastest response"},
}

func routeStrategyLabel(strategy contracts.RouteStrategy) string {
	for _, option := range routeStrategies {
		if option.value == string(strategy) {
			return option.label
		}
	}
	return string(strategy)
}

func (a *App) editVirtualRoute(r *contracts.VirtualRoute) {
	if a.routeEditor.busy {
		return
	}
	state := virtualRouteEditor{open: true, draft: contracts.VirtualRoute{ID: rand.Text(), Strategy: contracts.RouteOrder}}
	if r != nil {
		state.draft = *r
		state.draft.Members = slices.Clone(r.Members)
		state.existing = true
	}
	a.routeEditor = state
}

func (a *App) virtualRouteSettings(c *ui.Context) {
	ui.Row(c).FillWidth().Justify(ui.End).Children(func() {
		primaryButton(c.Key("add-virtual-route"), tr(c, "Add virtual route")).OnClick(func() { a.editVirtualRoute(nil) })
	})
	if len(a.state.VirtualRoutes) == 0 {
		ui.Text(c, tr(c, "Add a route to choose a group of models by one name.")).FillWidth().Wrap().TextColor(a.palette.Muted)
	}
	if len(a.state.VirtualRoutes) > 0 {
		a.settingsCard(c, func() {
			for i, r := range a.state.VirtualRoutes {
				if i > 0 {
					line(c)
				}
				detail := fmt.Sprintf(tr(c, "%s (%d members)"), tr(c, routeStrategyLabel(r.Strategy)), len(r.Members))
				a.settingsRowWithText(c, r.ID, r.Name, detail, func() {
					textButton(c.Key("edit-route-"+r.ID), tr(c, "Edit")).Label(tr(c, "Edit") + " " + r.Name).OnClick(func() { a.editVirtualRoute(&r) })
					iconButton(c.Key("delete-route-"+r.ID), "trash-bin-minimalistic", tr(c, "Remove")+" "+r.Name).OnClick(func() { a.confirmSettingsRemoval("virtualRoute", r.ID, r.Name) })
				})
			}
		})
	}
	s := &a.routeEditor
	if !s.open {
		return
	}
	title := "Add virtual route"
	if s.existing {
		title = "Edit virtual route"
	}
	a.settingsEditorDialog(c, "virtual-route-dialog", title, &s.open, s.busy, 600, s.errorText, func() {
		r := &s.draft
		resourceText(c, "route-name", "Route name", &r.Name)
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, tr(c, "Routing strategy"))
			a.resourceSelect(c, "route-strategy", "Routing strategy", (*string)(&r.Strategy), routeStrategies)
		})
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, tr(c, "Route members")).FontWeight(500)
			if r.Strategy == contracts.RouteWeight {
				ui.Text(c, tr(c, "Higher weights give a model more turns.")).Wrap().TextColor(a.palette.Muted)
			}
			if r.Strategy == contracts.RouteManual && len(r.Members) > 0 {
				options := make([]settingOption, 0, len(r.Members))
				for _, m := range r.Members {
					options = append(options, settingOption{m.ModelID, a.routeMemberLabel(c, m.ModelID)})
				}
				ui.Text(c, tr(c, "Active member"))
				a.resourceSelect(c, "route-active-model", "Active member", &r.ManualModelID, options)
			}
			a.routeMemberList(c, r)
			a.addRouteMemberPicker(c, r)
		})
	}, func() {
		ui.Row(c).FillWidth().Wrap().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("route-cancel"), tr(c, "Cancel")).OnClick(func() { s.open = false })
			primaryButton(c.Key("route-save"), tr(c, "Save")).Disabled(s.draft.Validate() != nil).OnClick(a.saveVirtualRoute)
		})
	})
}

func (a *App) addRouteMemberPicker(c *ui.Context, r *contracts.VirtualRoute) {
	state := &a.routeEditor
	selected := make(map[string]bool, len(r.Members))
	for _, m := range r.Members {
		selected[m.ModelID] = true
	}
	providers := make(map[string]string, len(a.state.Providers))
	for _, p := range a.state.Providers {
		providers[p.ID] = p.Name
	}
	var available []settingOption
	for _, m := range a.state.Models {
		if m.ProviderID == contracts.VirtualRouteProviderID || selected[m.ID] {
			continue
		}
		available = append(available, settingOption{m.ID, providers[m.ProviderID] + " / " + m.Label})
	}
	if len(available) == 0 {
		if len(r.Members) == 0 {
			ui.Text(c, tr(c, "Enable a provider model in Model settings to add a route member.")).Wrap().TextColor(a.palette.Muted)
		}
		return
	}
	label := "Add a model"
	if state.choosing {
		label = "Hide model list"
	}
	ui.Row(c).FillWidth().Children(func() {
		textButton(c.Key("route-add-models"), tr(c, label)).OnClick(func() { state.choosing = !state.choosing; state.query = "" })
	})
	if !state.choosing {
		return
	}
	// Keep multi-selection inside the form so the changing rows never move a floating
	// picker underneath the pointer or cover the dialog actions.
	if len(available) > 5 || state.query != "" {
		controlMenuSearch(c.Key("route-member-search"), &state.query, tr(c, "Search models"))
	}
	query := strings.ToLower(strings.TrimSpace(state.query))
	var matches []settingOption
	for _, choice := range available {
		if strings.Contains(strings.ToLower(choice.label), query) {
			matches = append(matches, choice)
		}
	}
	if len(matches) == 0 {
		ui.Text(c, tr(c, "No models found")).TextColor(a.palette.Muted)
		return
	}
	height := float32(min(5, len(matches))) * (design.Controls().ButtonHeight + 4)
	ui.Scroll(c.Key("route-member-choices")).FillWidth().Height(height).Gap(4).Children(func() {
		for _, choice := range matches {
			item := textButton(c.Key("route-add-member:"+choice.value), choice.label).FillWidth().Justify(ui.Start).Label(tr(c, "Add a model") + " " + choice.label).Tooltip(choice.label)
			item.Children(func() { ui.Spacer(c).Grow(1); icon(c, "plus", design.Controls().IconSize) })
			item.OnClick(func() {
				if slices.ContainsFunc(r.Members, func(m contracts.VirtualRouteMember) bool { return m.ModelID == choice.value }) {
					return
				}
				r.Members = append(r.Members, contracts.VirtualRouteMember{ModelID: choice.value, Weight: 1})
				if r.ManualModelID == "" {
					r.ManualModelID = choice.value
				}
				if len(available) == 1 {
					state.choosing = false
					state.query = ""
				}
			})
		}
	})
}

func (a *App) routeMemberLabel(c *ui.Context, id string) string {
	for _, m := range a.state.Models {
		if m.ID != id {
			continue
		}
		for _, p := range a.state.Providers {
			if p.ID == m.ProviderID {
				return p.Name + " / " + m.Label
			}
		}
		return m.Label
	}
	return tr(c, "Unavailable") + " (" + id + ")"
}

func (a *App) routeMemberList(c *ui.Context, r *contracts.VirtualRoute) {
	for i, member := range r.Members {
		label := a.routeMemberLabel(c, member.ModelID)
		ui.Row(c.Key("route-member-" + member.ModelID)).FillWidth().Wrap().AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Text(c.Key("route-member-name-"+member.ModelID), label).Grow(1).Width(150).MinWidth(0).Wrap()
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				switch r.Strategy {
				case contracts.RouteWeight:
					w := max(1, member.Weight)
					iconButton(c.Key("decrease-weight-"+member.ModelID), "minus", tr(c, "Decrease weight")+" "+label).Disabled(w <= 1).OnClick(func() { r.Members[i].Weight = w - 1 })
					ui.Text(c.Key("route-member-weight-"+member.ModelID), strconv.Itoa(w)).Label(tr(c, "Weight") + " " + strconv.Itoa(w))
					iconButton(c.Key("increase-weight-"+member.ModelID), "plus", tr(c, "Increase weight")+" "+label).Disabled(w >= 100).OnClick(func() { r.Members[i].Weight = w + 1 })

				}
				iconButton(c.Key("route-member-up-"+member.ModelID), "alt-arrow-up", tr(c, "Move up")+" "+label).Disabled(i == 0).OnClick(func() { r.Members[i], r.Members[i-1] = r.Members[i-1], r.Members[i] })
				iconButton(c.Key("route-member-down-"+member.ModelID), "alt-arrow-down", tr(c, "Move down")+" "+label).Disabled(i+1 == len(r.Members)).OnClick(func() { r.Members[i], r.Members[i+1] = r.Members[i+1], r.Members[i] })
				iconButton(c.Key("route-member-remove-"+member.ModelID), "trash-bin-minimalistic", tr(c, "Remove")+" "+label).OnClick(func() {
					r.Members = slices.Delete(r.Members, i, i+1)
					if r.ManualModelID == member.ModelID {
						r.ManualModelID = ""
						if len(r.Members) > 0 {
							r.ManualModelID = r.Members[0].ModelID
						}
					}
				})
			})
		})
	}
}

func (a *App) saveVirtualRoute() {
	s := &a.routeEditor
	if s.busy {
		return
	}
	s.busy, s.errorText = true, ""
	a.dispatchWithResult(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &s.draft}, func(err error) bool {
		s.busy = false
		if err != nil {
			s.errorText = a.t(err.Error())
			return true
		}
		s.open = false
		return true
	})
}
