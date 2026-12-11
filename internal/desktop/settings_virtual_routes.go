package desktop

import (
	"crypto/rand"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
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
	open           *ui.Signal[bool]
	updates        *ui.Signal[uint64]
	busy, existing bool
	alias          string
	errorText      string
	draft          contracts.VirtualRoute
}

func (state *virtualRouteEditor) visibility() *ui.Signal[bool] {
	if state.open == nil {
		state.open = ui.NewSignal(false)
	}
	return state.open
}

func (state *virtualRouteEditor) changes() *ui.Signal[uint64] {
	if state.updates == nil {
		state.updates = ui.NewSignal(uint64(0))
	}
	return state.updates
}

func (state *virtualRouteEditor) refresh() {
	state.changes().Update(func(revision uint64) uint64 { return revision + 1 })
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
		open:  a.routeEditor.visibility(),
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
	state.open.Set(true)
}

func (a *App) virtualRouteSettings() {
	ui.Column().Key("virtual-route-settings").Style(s.Width(s.Fill), s.Gap(12)).Children(func() {
		ui.Row().Key("virtual-route-toolbar").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(8), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Routes choose models in order and fail over when a request fails.")).Style(s.Grow(1), s.MinWidth(0), s.TextColor(a.palette.Muted))
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Add virtual route")).OnClick(func() { a.editVirtualRoute(nil) })
		})

		ui.Dynamic(func() {
			a.transcriptUpdates().Get()
			ui.Text(tr("Built-in routes")).Key("builtin-routes-heading").Style(s.FontWeight(600))
			ui.Row().Key("builtin-route-cards").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Stretch)).Children(func() {
				for _, id := range builtinVirtualRouteIDs {
					route := a.virtualRouteByID(id)
					a.virtualRouteCard(route, true)
				}
			})

			custom := make([]contracts.VirtualRoute, 0, len(a.state.VirtualRoutes))
			for _, route := range a.state.VirtualRoutes {
				if !builtinVirtualRoute(route.ID) {
					custom = append(custom, route)
				}
			}
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(custom) > 0 {
				ui.Text(tr("Custom routes")).Key("custom-routes-heading").Style(s.FontWeight(600))
				ui.Row().Key("custom-route-cards").Style(s.Width(s.Fill), s.Wrap(true), s.Gap(12), s.Align(s.Stretch)).Children(func() {
					for _, route := range custom {
						a.virtualRouteCard(route, false)
					}
				})
			}
		})
	})
	a.virtualRouteEditor()
}

func (a *App) virtualRouteCard(route contracts.VirtualRoute, builtin bool) {
	id := route.ID
	name := route.Name
	if builtin || strings.TrimSpace(name) == "" {
		name = id
	}
	// TODO(mygo 1.0): .Background(a.palette.Card) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Column().Key("virtual-route-card:"+id).Role(ui.RoleGroup).Label(name).Style(s.Basis(232), s.Grow(1), s.MaxWidth(260), s.MinWidth(0), s.Padding(14), s.Gap(8), s.Radius(10), s.Background(a.palette.Card), s.BorderWidth(1), s.BorderColor(a.palette.Border)).Children(func() {
		ui.Row().Key("virtual-route-card-title:"+id).Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(name).Style(s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.FontWeight(600))
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if description := builtinVirtualRouteDescriptions[id]; description != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr(description)).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
		}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if alias := routeAlias(route); builtin && alias != "" {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Alias")+": "+alias).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(a.palette.Muted))
		}
		if len(route.Members) == 0 {
			// TODO(mygo 1.0): .TextColor(a.palette.Warning) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("Empty route")).Style(s.Width(s.Fill), s.TextColor(a.palette.Warning))
		} else {
			ui.Column().Key("virtual-route-members:"+id).Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
				for i, member := range route.Members {
					label := a.routeMemberLabel(member.ModelID)
					prefix := ""
					if i == 0 {
						prefix = tr("Primary") + ": "
					}
					ui.Text(prefix+label).Key("virtual-route-member:"+id+":"+member.ModelID).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"))
				}
			})
		}
		ui.Spacer().Style(s.Grow(1))
		ui.Row().Key("virtual-route-actions:"+id).Style(s.Width(s.Fill), s.Gap(8), s.Justify(s.End)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Edit")).Label(tr("Edit") + " " + name).OnClick(func() {
				copy := route
				a.editVirtualRoute(&copy)
			})
			if !builtin {
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("trash-bin-minimalistic", tr("Remove")+" "+name).OnClick(func() {
					a.confirmSettingsRemoval("virtualRoute", id, name)
				})
			}
		})
	})
}

func (a *App) virtualRouteEditor() {
	state := &a.routeEditor
	title := func() string {
		if state.existing {
			return tr("Edit virtual route")
		}
		return tr("Add virtual route")
	}
	busy := func() bool { state.changes().Get(); return state.busy }
	errorText := func() string { state.changes().Get(); return state.errorText }
	ui.Watch(state.visibility().Get, func(open, _ bool) {
		if !open && state.busy && a.section == "Virtual routes" {
			state.visibility().Set(true)
		}
	})
	var name *ui.Signal[string]
	a.drawSettingsDialogContent("virtual-route-dialog", title, state.visibility(), 640, busy, errorText, func() {
		name = nil
		ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(busy).Children(func() {
			builtin := builtinVirtualRoute(state.draft.ID)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if builtin {
				ui.Column().Key("route-name-field").Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(tr("Route name")).Style(s.TextColor(s.Palette.TextMuted))
					ui.Text(state.draft.ID).Style(s.Width(s.Fill), s.Padding(9, 12), s.Radius(8), s.Background(s.Palette.Surface)).Label(tr("Route name"))
				})
				resourceText("route-alias", "Alias", &state.alias)
			} else {
				name = ui.NewSignal(state.draft.Name)
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Text(tr("Route name")).Style(s.TextColor(s.Palette.TextMuted))
					input := designsystem.TextInputSignal(name)
					input.OnChange(func() { state.draft.Name = name.Peek() })
					input.Element.Key("route-name").Style(s.Width(s.Fill)).Label(tr("Route name"))
				})
			}
			ui.Column().Key("route-members-field").Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
					ui.Text(tr("Route members")).Style(s.FontWeight(600), s.Grow(1))
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("First is primary; later models are fallbacks.")).Style(s.TextColor(a.palette.Muted))
				})
				ui.Dynamic(func() {
					state.changes().Get()
					if len(state.draft.Members) == 0 {
						ui.Text(tr("Empty routes can be saved for subagents, but cannot be selected for a new conversation.")).Key("route-empty-members").Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
					}
					a.routeMemberList(&state.draft)
				})
				a.addRouteMemberPicker(&state.draft)
			})
		})
	}, func() {
		ui.Row().Key("route-form-actions").Style(s.Width(s.Fill), s.Wrap(true), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).Disabled(busy).OnClick(func() { state.visibility().Set(false) })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Disabled(func() bool { return busy() || (name != nil && strings.TrimSpace(name.Get()) == "") }).OnClick(a.saveVirtualRoute)
		})
	})
}

func (a *App) addRouteMemberPicker(route *contracts.VirtualRoute) {
	state := &a.routeEditor
	choosing := ui.NewSignal(false)
	search := ui.NewSignal("")
	availableModels := func() []settingOption {
		state.changes().Get()
		a.transcriptUpdates().Get()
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
		return available
	}
	ui.Show(func() bool { return len(availableModels()) == 0 && len(route.Members) == 0 }, func() {
		ui.Text(tr("Enable a provider model in Model settings to add a route member.")).Style(s.Width(s.Fill), s.TextColor(a.palette.Muted))
	})
	ui.DynamicOn(func() bool { return len(availableModels()) != 0 }, func(anyAvailable bool) {
		if !anyAvailable {
			return
		}
		ui.DynamicOn(choosing.Get, func(shown bool) {
			label := "Add a model"
			if shown {
				label = "Hide model list"
			}
			textButton(tr(label)).OnClick(func() {
				search.Set("")
				choosing.Set(!shown)
			})
		})
		ui.Show(choosing.Get, func() {
			ui.Show(func() bool { return len(availableModels()) > 5 || search.Get() != "" }, func() {
				controlMenuSearchSignal(search, tr("Search models"))
			})
			ui.Dynamic(func() {
				available := availableModels()
				query := strings.ToLower(strings.TrimSpace(search.Get()))
				matches := make([]settingOption, 0, len(available))
				for _, choice := range available {
					if strings.Contains(strings.ToLower(choice.label), query) {
						matches = append(matches, choice)
					}
				}
				// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				if len(matches) == 0 {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr("No models found")).Style(s.TextColor(a.palette.Muted))
					return
				}
				height := float32(min(5, len(matches))) * (design.Controls().ButtonHeight + 4)
				// TODO(mygo 1.0): .Height(height) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.ScrollView().Key("route-member-choices").Style(s.Width(s.Fill), s.Height(height), s.Gap(4)).Children(func() {
					// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
					for _, choice := range matches {
						choice := choice
						// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
						item := textButton(choice.label).Style(s.Width(s.Fill), s.Justify(s.Start)).
							Label(tr("Add a model") + " " + choice.label).Tooltip(choice.label)
						item.Children(func() { ui.Spacer().Style(s.Grow(1)); icon("plus", design.Controls().IconSize) })
						item.OnClick(func() {
							if slices.ContainsFunc(route.Members, func(member contracts.VirtualRouteMember) bool { return member.ModelID == choice.value }) {
								return
							}
							route.Members = append(route.Members, contracts.VirtualRouteMember{ModelID: choice.value})
							state.refresh()
							if len(available) == 1 {
								choosing.Set(false)
								search.Set("")
							}
						})
					}
				})
			})
		})
	})
}

func (a *App) routeMemberLabel(id string) string {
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
	return tr("Unavailable") + " (" + id + ")"
}

func (a *App) routeMemberList(route *contracts.VirtualRoute) {
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for i, member := range route.Members {
		index, member := i, member
		label := a.routeMemberLabel(member.ModelID)
		row := ui.Row().Key("route-member-"+member.ModelID).Style(s.Width(s.Fill), s.Wrap(true), s.Align(s.Center), s.Gap(4))
		row.Children(func() {
			if len(route.Members) > 1 {
				icon("queue-drag-handle", 14)
			}
			ui.Text(label).Key("route-member-name-"+member.ModelID).Style(s.Grow(1), s.MinWidth(0))
			ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("alt-arrow-up", tr("Move up")+" "+label).Disabled(index == 0).OnClick(func() {
					if index > 0 {
						route.Members[index], route.Members[index-1] = route.Members[index-1], route.Members[index]
						a.routeEditor.refresh()
					}
				})
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("alt-arrow-down", tr("Move down")+" "+label).Disabled(index+1 == len(route.Members)).OnClick(func() {
					if index+1 < len(route.Members) {
						route.Members[index], route.Members[index+1] = route.Members[index+1], route.Members[index]
						a.routeEditor.refresh()
					}
				})
				// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
				iconButton("trash-bin-minimalistic", tr("Remove")+" "+label).OnClick(func() {
					route.Members = slices.Delete(route.Members, index, index+1)
					a.routeEditor.refresh()
				})
			})
		})
		row = controlReorderRow(row, virtualRouteMemberDrag{RouteID: route.ID, ModelID: member.ModelID}, false)
		controlReorderTarget(row, func(value virtualRouteMemberDrag) bool {
			return value.RouteID == route.ID && value.ModelID != member.ModelID
		}, func(moved virtualRouteMemberDrag, after bool) {
			a.moveRouteMember(route, moved.ModelID, member.ModelID, after)
			a.routeEditor.refresh()
		})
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
		state.refresh()
		return
	}
	state.busy, state.errorText = true, ""
	state.refresh()
	a.dispatchWithResult(contracts.Command{Kind: "virtualRoute.save", VirtualRoute: &state.draft}, func(err error) bool {
		state.busy = false
		if err != nil {
			state.errorText = a.t(err.Error())
			state.refresh()
			return true
		}
		state.visibility().Set(false)
		state.refresh()
		return true
	})
}
