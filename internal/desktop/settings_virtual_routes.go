package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"github.com/egoist/mygo/ui"
)

// Built-in route names are part of the user-facing model language. They are
// deliberately rendered in this order even when the host has no members for a
// route yet. A route with no members is useful for subagents and can be filled
// later, but it must never become the main conversation's selected model.
var builtinVirtualRouteIDs = contracts.BuiltinVirtualRouteNames()

var builtinVirtualRouteDescriptions = map[string]string{
	"fable":  "The hardest tasks and highest-capability models.",
	"opus":   "Complex reasoning and difficult investigations.",
	"sonnet": "Everyday coding, review and fixes.",
	"haiku":  "Simple search, classification and summaries.",
}

type virtualRouteEditor struct {
	open, busy, existing bool
	choosing             bool
	query                string
	alias                string
	errorText            string
	draft                contracts.VirtualRoute
}

type virtualRouteMemberDrag struct {
	RouteID, ModelID string
}

func builtinVirtualRoute(id string) bool {
	return slices.Contains(builtinVirtualRouteIDs, id)
}

func routeAlias(route contracts.VirtualRoute) string {
	return route.Alias
}

func setRouteAlias(route *contracts.VirtualRoute, alias string) {
	if route == nil {
		return
	}
	route.Alias = strings.TrimSpace(alias)
}

func (a *App) virtualRouteByID(id string) contracts.VirtualRoute {
	for _, route := range a.state.VirtualRoutes {
		if route.ID == id {
			route.Members = slices.Clone(route.Members)
			return route
		}
	}
	return contracts.VirtualRoute{ID: id, Name: id}
}

func (a *App) editVirtualRoute(route *contracts.VirtualRoute) {
	if a.routeEditor.busy {
		return
	}
	state := virtualRouteEditor{
		open:  true,
		draft: contracts.VirtualRoute{ID: "route-" + rand.Text()},
	}
	if route != nil {
		state.draft = *route
		state.draft.Members = slices.Clone(route.Members)
		state.existing = true
	}
	state.alias = state.draft.Alias
	if builtinVirtualRoute(state.draft.ID) {
		state.draft.Name = state.draft.ID
	}
	a.routeEditor = state
}

func (a *App) virtualRouteSettings(c *ui.Context) {
	ui.Column(c.Key("virtual-route-settings")).FillWidth().Gap(12).Children(func() {
		ui.Row(c.Key("virtual-route-toolbar")).FillWidth().Wrap().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr(c, "Routes choose models in order and fail over when a request fails.")).Grow(1).MinWidth(0).Wrap().TextColor(a.palette.Muted)
			primaryButton(c.Key("add-virtual-route"), tr(c, "Add virtual route")).OnClick(func() { a.editVirtualRoute(nil) })
		})

		ui.Text(c.Key("builtin-routes-heading"), tr(c, "Built-in routes")).FontWeight(600)
		ui.Row(c.Key("builtin-route-cards")).FillWidth().Wrap().Gap(12).AlignItems(ui.Stretch).Children(func() {
			for _, id := range builtinVirtualRouteIDs {
				route := a.virtualRouteByID(id)
				a.virtualRouteCard(c, route, true)
			}
		})

		custom := make([]contracts.VirtualRoute, 0, len(a.state.VirtualRoutes))
		for _, route := range a.state.VirtualRoutes {
			if !builtinVirtualRoute(route.ID) {
				custom = append(custom, route)
			}
		}
		if len(custom) > 0 {
			ui.Text(c.Key("custom-routes-heading"), tr(c, "Custom routes")).FontWeight(600)
			ui.Row(c.Key("custom-route-cards")).FillWidth().Wrap().Gap(12).AlignItems(ui.Stretch).Children(func() {
				for _, route := range custom {
					a.virtualRouteCard(c, route, false)
				}
			})
		}
	})
	a.virtualRouteEditor(c)
}

func (a *App) virtualRouteCard(c *ui.Context, route contracts.VirtualRoute, builtin bool) {
	id := route.ID
	name := route.Name
	if builtin || strings.TrimSpace(name) == "" {
		name = id
	}
	ui.Column(c.Key("virtual-route-card:"+id)).Role(ui.RoleGroup).Label(name).Basis(232).Grow(1).MaxWidth(260).MinWidth(0).Padding(14).Gap(8).
		Radius(10).Background(a.palette.Card).Border(1, a.palette.Border).Children(func() {
		ui.Row(c.Key("virtual-route-card-title:" + id)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).Grow(1).MinWidth(0).SingleLine().FontWeight(600)
		})
		if description := builtinVirtualRouteDescriptions[id]; description != "" {
			ui.Text(c, tr(c, description)).FillWidth().Wrap().TextColor(a.palette.Muted)
		}
		if alias := routeAlias(route); builtin && alias != "" {
			ui.Text(c, tr(c, "Alias")+": "+alias).FillWidth().SingleLine().Ellipsis("…").TextColor(a.palette.Muted)
		}
		if len(route.Members) == 0 {
			ui.Text(c, tr(c, "Empty route")).FillWidth().Wrap().TextColor(a.palette.Warning)
		} else {
			ui.Column(c.Key("virtual-route-members:" + id)).FillWidth().Gap(4).Children(func() {
				for i, member := range route.Members {
					label := a.routeMemberLabel(c, member.ModelID)
					prefix := ""
					if i == 0 {
						prefix = tr(c, "Primary") + ": "
					}
					ui.Text(c.Key("virtual-route-member:"+id+":"+member.ModelID), prefix+label).FillWidth().SingleLine().Ellipsis("…")
				}
			})
		}
		ui.Spacer(c).Grow(1)
		ui.Row(c.Key("virtual-route-actions:" + id)).FillWidth().Gap(8).Justify(ui.End).Children(func() {
			textButton(c.Key("edit-route-"+id), tr(c, "Edit")).Label(tr(c, "Edit") + " " + name).OnClick(func() {
				copy := route
				a.editVirtualRoute(&copy)
			})
			if !builtin {
				iconButton(c.Key("delete-route-"+id), "trash-bin-minimalistic", tr(c, "Remove")+" "+name).OnClick(func() {
					a.confirmSettingsRemoval("virtualRoute", id, name)
				})
			}
		})
	})
}

func (a *App) virtualRouteEditor(c *ui.Context) {
	state := &a.routeEditor
	if !state.open {
		return
	}
	title := "Add virtual route"
	if state.existing {
		title = "Edit virtual route"
	}
	builtin := builtinVirtualRoute(state.draft.ID)
	a.settingsEditorDialog(c, "virtual-route-dialog", title, &state.open, state.busy, 640, state.errorText, func() {
		if builtin {
			ui.Column(c.Key("route-name-field")).FillWidth().Gap(4).Children(func() {
				ui.Text(c, tr(c, "Route name")).TextColor(c.Theme().TextMuted)
				ui.Text(c, state.draft.ID).FillWidth().Padding(9, 12).Radius(8).Background(c.Theme().Surface).Label(tr(c, "Route name"))
			})
			resourceText(c, "route-alias", "Alias", &state.alias)
		} else {
			resourceText(c, "route-name", "Route name", &state.draft.Name)
		}
		ui.Column(c.Key("route-members-field")).FillWidth().Gap(8).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr(c, "Route members")).FontWeight(600).Grow(1)
				ui.Text(c, tr(c, "First is primary; later models are fallbacks.")).Wrap().TextColor(a.palette.Muted)
			})
			if len(state.draft.Members) == 0 {
				ui.Text(c.Key("route-empty-members"), tr(c, "Empty routes can be saved for subagents, but cannot be selected for a new conversation.")).FillWidth().Wrap().TextColor(a.palette.Muted)
			}
			a.routeMemberList(c, &state.draft)
			a.addRouteMemberPicker(c, &state.draft)
		})
	}, func() {
		ui.Row(c.Key("route-form-actions")).FillWidth().Wrap().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("route-cancel"), tr(c, "Cancel")).Disabled(state.busy).OnClick(func() { state.open = false })
			primaryButton(c.Key("route-save"), tr(c, "Save")).Disabled(state.busy || strings.TrimSpace(state.draft.Name) == "").OnClick(a.saveVirtualRoute)
		})
	})
}

func (a *App) addRouteMemberPicker(c *ui.Context, route *contracts.VirtualRoute) {
	state := &a.routeEditor
	selected := make(map[string]bool, len(route.Members))
	for _, member := range route.Members {
		selected[member.ModelID] = true
	}
	providers := make(map[string]string, len(a.state.Providers))
	for _, provider := range a.state.Providers {
		providers[provider.ID] = provider.Name
	}
	var available []settingOption
	for _, candidate := range a.state.Models {
		if candidate.ProviderID == contracts.VirtualRouteProviderID || selected[candidate.ID] {
			continue
		}
		provider := providers[candidate.ProviderID]
		if provider == "" {
			provider = candidate.ProviderID
		}
		available = append(available, settingOption{candidate.ID, provider + " / " + candidate.Label})
	}
	if len(available) == 0 {
		if len(route.Members) == 0 {
			ui.Text(c, tr(c, "Enable a provider model in Model settings to add a route member.")).FillWidth().Wrap().TextColor(a.palette.Muted)
		}
		return
	}
	label := "Add a model"
	if state.choosing {
		label = "Hide model list"
	}
	textButton(c.Key("route-add-models"), tr(c, label)).OnClick(func() {
		state.choosing = !state.choosing
		state.query = ""
	})
	if !state.choosing {
		return
	}
	if len(available) > 5 || state.query != "" {
		controlMenuSearch(c.Key("route-member-search"), &state.query, tr(c, "Search models"))
	}
	query := strings.ToLower(strings.TrimSpace(state.query))
	matches := make([]settingOption, 0, len(available))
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
			choice := choice
			item := textButton(c.Key("route-add-member:"+choice.value), choice.label).FillWidth().Justify(ui.Start).
				Label(tr(c, "Add a model") + " " + choice.label).Tooltip(choice.label)
			item.Children(func() { ui.Spacer(c).Grow(1); icon(c, "plus", design.Controls().IconSize) })
			item.OnClick(func() {
				if slices.ContainsFunc(route.Members, func(member contracts.VirtualRouteMember) bool { return member.ModelID == choice.value }) {
					return
				}
				route.Members = append(route.Members, contracts.VirtualRouteMember{ModelID: choice.value})
				if len(available) == 1 {
					state.choosing, state.query = false, ""
				}
			})
		}
	})
}

func (a *App) routeMemberLabel(c *ui.Context, id string) string {
	for _, candidate := range a.state.Models {
		if candidate.ID != id {
			continue
		}
		for _, provider := range a.state.Providers {
			if provider.ID == candidate.ProviderID {
				return provider.Name + " / " + candidate.Label
			}
		}
		return candidate.Label
	}
	return tr(c, "Unavailable") + " (" + id + ")"
}

func (a *App) routeMemberList(c *ui.Context, route *contracts.VirtualRoute) {
	for i, member := range route.Members {
		index, member := i, member
		label := a.routeMemberLabel(c, member.ModelID)
		row := ui.Row(c.Key("route-member-" + member.ModelID)).FillWidth().Wrap().AlignItems(ui.Center).Gap(4)
		row.Children(func() {
			if len(route.Members) > 1 {
				icon(c, "queue-drag-handle", 14)
			}
			ui.Text(c.Key("route-member-name-"+member.ModelID), label).Grow(1).MinWidth(0).Wrap()
			ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
				iconButton(c.Key("route-member-up-"+member.ModelID), "alt-arrow-up", tr(c, "Move up")+" "+label).Disabled(index == 0).OnClick(func() {
					if index > 0 {
						route.Members[index], route.Members[index-1] = route.Members[index-1], route.Members[index]
					}
				})
				iconButton(c.Key("route-member-down-"+member.ModelID), "alt-arrow-down", tr(c, "Move down")+" "+label).Disabled(index+1 == len(route.Members)).OnClick(func() {
					if index+1 < len(route.Members) {
						route.Members[index], route.Members[index+1] = route.Members[index+1], route.Members[index]
					}
				})
				iconButton(c.Key("route-member-remove-"+member.ModelID), "trash-bin-minimalistic", tr(c, "Remove")+" "+label).OnClick(func() {
					route.Members = slices.Delete(route.Members, index, index+1)
				})
			})
		})
		row = controlReorderRow(c, row, virtualRouteMemberDrag{RouteID: route.ID, ModelID: member.ModelID}, false)
		moved, after, dropped := controlReorderTarget[virtualRouteMemberDrag](c, row, func(value virtualRouteMemberDrag) bool {
			return value.RouteID == route.ID && value.ModelID != member.ModelID
		})
		if dropped {
			a.moveRouteMember(route, moved.ModelID, member.ModelID, after)
		}
	}
}

func (a *App) moveRouteMember(route *contracts.VirtualRoute, source, target string, after bool) {
	if route == nil || source == "" || target == "" || source == target {
		return
	}
	sourceIndex := slices.IndexFunc(route.Members, func(member contracts.VirtualRouteMember) bool { return member.ModelID == source })
	targetIndex := slices.IndexFunc(route.Members, func(member contracts.VirtualRouteMember) bool { return member.ModelID == target })
	if sourceIndex < 0 || targetIndex < 0 {
		return
	}
	member := route.Members[sourceIndex]
	route.Members = slices.Delete(route.Members, sourceIndex, sourceIndex+1)
	if sourceIndex < targetIndex {
		targetIndex--
	}
	if after {
		targetIndex++
	}
	targetIndex = min(max(targetIndex, 0), len(route.Members))
	route.Members = slices.Insert(route.Members, targetIndex, member)
}

func (a *App) saveVirtualRoute() {
	state := &a.routeEditor
	if state.busy {
		return
	}
	state.draft.Name = strings.TrimSpace(state.draft.Name)
	setRouteAlias(&state.draft, state.alias)
	if state.draft.Name == "" {
		state.errorText = a.t("Route name is required")
		return
	}
	state.busy, state.errorText = true, ""
	a.dispatchWithResult(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &state.draft}, func(err error) bool {
		state.busy = false
		if err != nil {
			state.errorText = a.t(err.Error())
			return true
		}
		state.open = false
		return true
	})
}
