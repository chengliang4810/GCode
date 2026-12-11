package desktop

import (
	"crypto/rand"
	"fmt"
	"slices"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type pluginSettingsState struct {
	query, marketplace          string
	catalogQuery, catalogSource string
	catalogPage                 int
	detailsID                   string
	detailsOpen                 bool
	sourcesOpen, sourceOpen     bool
	source                      contracts.PluginMarketplaceInput
	sourcePending, sourceError  string
	sourceEpoch                 uint64
	configID, configRequestID   string
	configError                 string
	config                      map[string]*string
	removeConfig                []string
}

func (s *pluginSettingsState) closeConfig() {
	s.configID, s.configRequestID, s.configError = "", "", ""
	s.config, s.removeConfig = nil, nil
}

func (a *App) pluginSettings() {
	ui.Row().Style(style.Width(style.Fill), style.Justify(style.End)).Children(func() {
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Browse plugin marketplace")).OnClick(func() {
			a.selectSettingsSection("Marketplace")
		})
	})
	a.pluginOperations()
	a.pluginInstalled()
}

func (a *App) pluginMarketplaceActions() {
	ui.Row().Key("plugin-marketplace-actions").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
		refreshing := slices.ContainsFunc(a.state.Plugins.Operations, func(op contracts.PluginOperation) bool {
			return op.Kind == "plugins.source.refresh-all" && op.State == "running"
		})
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("refresh", tr("Refresh all marketplace sources")).
			Disabled(refreshing || len(a.state.Plugins.Marketplaces) == 0).OnClick(func() {
			a.dispatch(contracts.Command{Kind: "plugins.source.refresh-all"})
		})
		// TODO(mygo 1.0): iconButton no longer takes a context: give the key to the element it makes with .Key
		iconButton("storefront", tr("Manage marketplace sources")).OnClick(func() {
			a.capabilityUI.plugins.sourcesOpen = true
			a.capabilityUI.plugins.sourceOpen = false
		})
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		primaryButton(tr("Add marketplace source")).OnClick(a.openPluginSourceAdd)
	})
}

func (a *App) pluginMarketplaceSettings() {
	a.pluginOperations()
	a.pluginCatalog()
}

func (a *App) pluginOperations() {
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, operation := range a.state.Plugins.Operations {
		if operation.State != "running" && operation.Error == "" {
			continue
		}
		labels := map[string]string{
			"plugins.source.save": "Save marketplace", "plugins.source.refresh": "Refresh marketplace",
			"plugins.source.refresh-all": "Refresh all marketplace sources",
			"plugins.source.remove":      "Remove marketplace", "plugins.install": "Install",
			"plugins.update": "Update", "plugins.uninstall": "Uninstall",
			"plugins.enable": "Enable", "plugins.disable": "Disable", "plugins.configure": "Configure",
			"plugins.component.toggle": "Toggle plugin component",
		}
		stateLabel := "Running"
		if operation.Error != "" {
			stateLabel = "Failed"
		}
		parts := pluginSummaryParts(tr(labels[operation.Kind]), operation.TargetID, tr(stateLabel))
		if operation.Error != "" {
			parts = append(parts, operation.Error)
		}
		color := a.palette.Muted
		if operation.Error != "" {
			color = a.palette.Danger
		}
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
			for _, part := range parts {
				// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(part).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(color)).Selectable()
			}
		})
	}
}

func pluginBusy(state contracts.PluginState, id string) bool {
	for _, operation := range state.Operations {
		if operation.State != "running" {
			continue
		}
		if operation.TargetID == id {
			return true
		}
		if operation.Kind == "plugins.component.toggle" {
			owner, _, _ := strings.Cut(operation.TargetID, "/")
			if owner == id {
				return true
			}
		}
	}
	return false
}

// pluginSummaryParts keeps each metadata value as its own element so the row
// gap divides them.
func pluginSummaryParts(parts ...string) []string {
	return slices.DeleteFunc(parts, func(part string) bool { return strings.TrimSpace(part) == "" })
}

func pluginSummary(parts ...string) string {
	return strings.Join(pluginSummaryParts(parts...), ", ")
}

func (a *App) pluginAction(key, label, kind, id string) {
	// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
	textButton(tr(label)).Label(tr(label) + " " + id).
		Disabled(pluginBusy(a.state.Plugins, id)).
		OnClick(func() { a.dispatch(contracts.Command{Kind: kind, ID: id}) })
}

func (a *App) pluginCatalog() {
	c := ui.Current()
	s := &a.capabilityUI.plugins
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	designsystem.TextInput(c.Key("plugin-search"), &s.query).FillWidth().Label(tr("Search plugins")).Placeholder(tr("Search plugins"))
	if s.marketplace != "" && !slices.ContainsFunc(a.state.Plugins.Marketplaces, func(source contracts.PluginMarketplace) bool {
		return source.ID == s.marketplace
	}) {
		s.marketplace = ""
	}
	ui.Row().Key("plugin-marketplace-tabs").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
		// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
		controlNavButton(tr("All marketplaces"), s.marketplace == "").
			Children(func() { ui.Text(tr("All marketplaces")) }).OnClick(func() { s.marketplace = "" })
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, source := range a.state.Plugins.Marketplaces {
			// TODO(mygo 1.0): controlNavButton no longer takes a context: give the key to the element it makes with .Key
			controlNavButton(source.Name, s.marketplace == source.ID).
				Children(func() { ui.Text(source.Name).Style(style.SingleLine(true)) }).OnClick(func() { s.marketplace = source.ID })
		}
	})
	query := strings.ToLower(strings.TrimSpace(s.query))
	if query != s.catalogQuery || s.marketplace != s.catalogSource {
		s.catalogPage = 0
		s.catalogQuery, s.catalogSource = query, s.marketplace
	}
	filterName := s.marketplace
	for _, source := range a.state.Plugins.Marketplaces {
		if source.ID == s.marketplace {
			filterName = source.Name
		}
	}
	var items []contracts.PluginCatalogItem
	for _, item := range a.state.Plugins.Catalog {
		if s.marketplace != "" && item.Marketplace != s.marketplace && item.Marketplace != filterName {
			continue
		}
		// Catalog search matches plugin names only. Description words repeat across a
		// marketplace ("code review", "workflow"), so matching them buries the plugin
		// whose name actually matches under hundreds of unrelated results.
		if matchesResource(query, item.Name) {
			items = append(items, item)
		}
	}
	if len(items) == 0 {
		s.catalogPage = 0
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No plugins. Refresh a marketplace source to load its catalog.")).Style(style.TextColor(a.palette.Muted))
		return
	}
	// Bound the native tree even when a marketplace contains thousands of plugins.
	const pageSize = 30
	s.catalogPage = min(s.catalogPage, (len(items)-1)/pageSize)
	start := s.catalogPage * pageSize
	end := min(start+pageSize, len(items))
	if len(items) > pageSize {
		ui.Row().Key("plugin-catalog-pagination").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8), style.Align(style.Center)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Previous page")).Disabled(start == 0).
				OnClick(func() { s.catalogPage-- })
			ui.Textf(tr("%d–%d of %d plugins"), start+1, end, len(items))
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Next page")).Disabled(end == len(items)).
				OnClick(func() { s.catalogPage++ })
		})
	}
	ui.Row().Key("plugin-catalog-grid").Style(style.Width(style.Fill), style.Wrap(true), style.Gap(12), style.Align(style.Stretch)).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, item := range items[start:end] {
			// TODO(mygo 1.0): controlTileButton no longer takes a context: give the key to the element it makes with .Key
			controlTileButton(false).Style(style.Basis(280), style.Grow(1), style.MinWidth(0)).
				Label(tr("Plugin details") + " " + item.Name).Children(func() {
				ui.Column().Style(style.Width(style.Fill), style.MinWidth(0), style.Gap(8)).Children(func() {
					ui.Text(item.Name).Style(style.Width(style.Fill), style.SingleLine(true), style.FontWeight(600))
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(item.Description).Style(style.Width(style.Fill), style.SingleLine(true), style.TextColor(a.palette.Muted))
					ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
						for _, part := range pluginSummaryParts(item.Marketplace, item.Version) {
							// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
							ui.Text(part).Style(style.SingleLine(true), style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
						}
					})
				})
			}).OnClick(func() { s.detailsID, s.detailsOpen = item.ID, true })
		}
	})
}

func (a *App) pluginCatalogDialog() {
	s := &a.capabilityUI.plugins
	if !s.detailsOpen {
		s.detailsID = ""
		return
	}
	index := slices.IndexFunc(a.state.Plugins.Catalog, func(item contracts.PluginCatalogItem) bool { return item.ID == s.detailsID })
	if index < 0 {
		s.detailsID, s.detailsOpen = "", false
		return
	}
	item := a.state.Plugins.Catalog[index]
	a.settingsDialogWithFooter("plugin-details-dialog", "Plugin details", &s.detailsOpen, 680, func() {
		ui.Text(item.Name).Style(style.Width(style.Fill), style.FontWeight(600)).Selectable()
		ui.Text(item.Description).Key("plugin-description").Label(tr("Description") + ": " + item.Description).Style(style.Width(style.Fill)).Selectable()
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for _, field := range []struct{ label, value string }{
			{"Marketplace", item.Marketplace}, {"Version", item.Version}, {"Author", item.Author},
			{"Category", item.Category}, {"Homepage", item.Homepage},
		} {
			if field.value != "" {
				ui.Column().Style(style.Width(style.Fill), style.Gap(4)).Children(func() {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(tr(field.label)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
					ui.Text(field.value).Style(style.Width(style.Fill)).Selectable()
				})
			}
		}
		a.pluginDetails(item.Components, item.Issues)
	}, func() {
		already := slices.ContainsFunc(a.state.Plugins.Installed, func(installed contracts.InstalledPlugin) bool {
			return installed.CatalogID == item.ID
		})
		label := "Install"
		if already {
			label = "Installed"
		}
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		primaryButton(tr(label)).Label(tr(label) + " " + item.Name).
			Disabled(already || pluginBusy(a.state.Plugins, item.ID)).OnClick(func() {
			input := contracts.PluginInstallInput{Marketplace: item.Marketplace, Name: item.Name}
			a.dispatch(contracts.Command{Kind: "plugins.install", Plugin: &contracts.PluginInput{Install: &input}})
		})
	})
}

func (a *App) pluginDetails(components []string, issues []contracts.PluginIssue) {
	if len(components) > 0 {
		ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(6)).Children(func() {
			for _, component := range components {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(component).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
			}
		})
	}
	for _, issue := range issues {
		location := issue.Component
		if issue.Path != "" {
			if location != "" {
				location += ": "
			}
			location += issue.Path
		}
		text := tr(issue.Message)
		if location != "" {
			text = location + ": " + text
		}
		// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Warning)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Readable(a.palette.Warning))).Selectable()
	}
}

func (a *App) pluginSourcesDialog() {
	s := &a.capabilityUI.plugins
	title := "Manage marketplace sources"
	if s.sourceOpen {
		title = "Add plugin marketplace"
		if s.source.ID != "" {
			title = "Edit marketplace source"
		}
	}
	a.settingsDialog("plugin-sources-dialog", title, &s.sourcesOpen, 680, func() {
		if s.sourceOpen && s.source.ID == "" {
			a.pluginSourceAddForm()
		} else {
			a.pluginOperations()
			a.pluginSources()
		}
	})
	if !s.sourcesOpen {
		s.sourceOpen = false
		s.source = contracts.PluginMarketplaceInput{}
		s.sourcePending, s.sourceError = "", ""
	}
}

func (a *App) pluginSources() {
	s := &a.capabilityUI.plugins
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if s.sourceOpen {
		resourceText("plugin-source-name", "Marketplace name", &s.source.Name)
		resourceText("plugin-source-location", "Marketplace source", &s.source.Source)
		a.resourceSelect("plugin-source-kind", "Source type", &s.source.Kind,
			[]settingOption{{"github", "GitHub"}, {"git", "Git"}, {"directory", "Directory"}, {"file", "File"}, {"url", "URL"}})
		resourceText("plugin-source-ref", "Git reference", &s.source.Ref)
		ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).OnClick(func() { s.sourceOpen = false })
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Save")).Disabled(strings.TrimSpace(s.source.Source) == "").
				OnClick(func() {
					source := s.source
					a.dispatch(contracts.Command{Kind: "plugins.source.save", Plugin: &contracts.PluginInput{Marketplace: &source}})
					s.sourceOpen = false
				})
		})
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(a.state.Plugins.Marketplaces) == 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No marketplace sources")).Style(style.TextColor(a.palette.Muted))
	}

	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, source := range a.state.Plugins.Marketplaces {
		// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("plugin-source-"+source.ID).Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 0), style.BorderColor(a.palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(source.Name).Style(style.FontWeight(600))
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(source.Source).Style(style.TextColor(a.palette.Muted)).Selectable()
			ui.Row().Style(style.Gap(6)).Children(func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(source.State).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(fmt.Sprint(source.PluginCount)).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted))
			})
			if source.Error != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Readable(a.palette.Danger)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(source.Error).Style(style.TextColor(a.palette.Readable(a.palette.Danger))).Selectable()
			}
			ui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
				a.pluginAction("refresh", "Refresh", "plugins.source.refresh", source.ID)
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Edit")).Label(tr("Edit") + " " + source.ID).
					Disabled(pluginBusy(a.state.Plugins, source.ID)).OnClick(func() {
					s.source = contracts.PluginMarketplaceInput{ID: source.ID, Name: source.Name, Source: source.Source, Kind: source.Kind, Ref: source.Ref}
					s.sourceOpen = true
				})
				a.pluginAction("remove", "Remove", "plugins.source.remove", source.ID)
			})
		})
	}
}

func (a *App) pluginInstalled() {
	s := &a.capabilityUI.plugins
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if len(a.state.Plugins.Installed) == 0 {
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("No installed plugins")).Style(style.TextColor(a.palette.Muted))
	}
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, installed := range a.state.Plugins.Installed {
		// TODO(mygo 1.0): .BorderColor(a.palette.Border) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Key("plugin-installed-"+installed.ID).Style(style.Width(style.Fill), style.Gap(8), style.Padding(12, 0), style.BorderColor(a.palette.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			ui.Text(installed.Name).Style(style.FontWeight(600))
			ui.Row().Style(style.Width(style.Fill), style.Wrap(true), style.Gap(8)).Children(func() {
				for _, part := range pluginSummaryParts(installed.Marketplace, installed.Version) {
					// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(part).Style(style.FontSize(design.TextSize(design.TextSmall)), style.TextColor(a.palette.Muted)).Selectable()
				}
			})
			a.pluginDetails(installed.Components, installed.Issues)
			ui.Row().Style(style.Width(style.Fill), style.Gap(8)).Children(func() {
				enabled := installed.Enabled
				// TODO(mygo 1.0): controlSwitch no longer takes a context: give the key to the element it makes with .Key
				a.controlSwitch(&enabled, tr("Enable")+" "+installed.ID, pluginBusy(a.state.Plugins, installed.ID), func(value bool) {
					kind := "plugins.disable"
					if value {
						kind = "plugins.enable"
					}
					a.dispatch(contracts.Command{Kind: kind, ID: installed.ID})
				})
				a.pluginAction("update", "Update", "plugins.update", installed.ID)
				a.pluginAction("uninstall", "Uninstall", "plugins.uninstall", installed.ID)
				if len(installed.Config) > 0 {
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Configure")).Label(tr("Configure") + " " + installed.ID).OnClick(func() {
						s.closeConfig()
						s.configID, s.config = installed.ID, make(map[string]*string)
					})
				}
			})
			if s.configID == installed.ID {
				a.pluginConfig(installed)
			}
		})
	}
}

func (a *App) pluginConfig(installed contracts.InstalledPlugin) {
	c := ui.Current()
	s := &a.capabilityUI.plugins
	pending := s.configRequestID != ""
	ui.Column().Key("plugin-config-fields").Style(style.Width(style.Fill), style.Gap(8)).Disabled(pending).Children(func() {
		for _, field := range installed.Config {
			if s.config[field.Key] == nil {
				s.config[field.Key] = new(string)
			}
			value := s.config[field.Key]
			label := field.Title
			if label == "" {
				label = field.Key
			}
			format := ""
			switch {
			case field.Multiple:
				format = "JSON string[]"
			case field.Type == "number":
				format = tr("Number")
				if field.Min != nil {
					format += fmt.Sprintf(" ≥ %g", *field.Min)
				}
				if field.Max != nil {
					format += fmt.Sprintf(" ≤ %g", *field.Max)
				}
			case field.Type == "boolean":
				format = "true / false"
			}
			title := label
			if format != "" {
				title += " (" + format + ")"
			}
			ui.Text(title).Style(style.FontWeight(500))
			if field.Description != "" {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(field.Description).Style(style.TextColor(a.palette.Muted), style.FontSize(design.TextSize(design.TextSmall)))
			}
			placeholder := ""
			if field.Configured {
				placeholder = tr("Configured; leave blank to keep")
			}
			if field.Saved {
				remove := slices.Contains(s.removeConfig, field.Key)
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				designsystem.Checkbox(c.Key("plugin-config-remove-"+field.Key), &remove, tr("Remove saved value")+" "+label).
					OnClick(func() {
						if remove {
							s.removeConfig = append(s.removeConfig, field.Key)
						} else {
							s.removeConfig = slices.DeleteFunc(s.removeConfig, func(key string) bool { return key == field.Key })
						}
					})
			}
			if format != "" {
				placeholder = pluginSummary(placeholder, format)
			}
			inputLabel := tr("Plugin configuration") + " " + label
			if field.Sensitive {
				// TODO(mygo 1.0): controlSecretInput no longer takes a context: give the key to the element it makes with .Key
				controlSecretInput(value, false, false, func(input *ui.TextInputElement) {
					// TODO(mygo 1.0): .FillWidth is an attribute now: put s.Width(s.Fill) in the element's Style, given a signal or a function of the state
					input.Placeholder(placeholder).Style(style.Width(style.Fill)).Label(inputLabel)
				}, nil)
			} else if !field.Multiple && (field.Type == "boolean" || len(field.Options) > 0) {
				options := []settingOption{{"", "Leave unchanged"}}
				values := field.Options
				if field.Type == "boolean" {
					values = []string{"true", "false"}
				}
				for _, option := range values {
					options = append(options, settingOption{option, option})
				}
				a.resourceSelect("plugin-config-"+field.Key, inputLabel, value, options)
			} else {
				designsystem.TextInput(c.Key("plugin-config-"+field.Key), value).FillWidth().Label(inputLabel).Placeholder(placeholder)
			}
		}
	})
	if s.configError != "" {
		a.settingsInlineError("plugin-config-error", s.configError, 126)
	}
	ui.Row().Style(style.Gap(8)).Children(func() {
		cancel, save := "Cancel", "Save"
		if pending {
			cancel, save = "Close", "Saving…"
		}
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr(cancel)).OnClick(s.closeConfig)
		// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
		primaryButton(tr(save)).Label(tr("Save plugin configuration")).
			Disabled(pluginBusy(a.state.Plugins, installed.ID) || pending).OnClick(func() {
			if s.configRequestID != "" {
				return
			}
			values := make(map[string]string)
			for key, value := range s.config {
				if *value != "" && !slices.Contains(s.removeConfig, key) {
					values[key] = *value
				}
			}
			requestID := "plugin-config-" + rand.Text()
			s.configRequestID, s.configError = requestID, ""
			a.dispatchWithResult(contracts.Command{Kind: "plugins.configure", RequestID: requestID, ID: installed.ID,
				Plugin: &contracts.PluginInput{Configuration: values, RemoveConfigKeys: s.removeConfig}}, func(err error) bool {
				if s.configRequestID != requestID {
					return true
				}
				if err != nil {
					s.configRequestID, s.configError = "", err.Error()
				} else {
					s.closeConfig()
				}
				return true
			})
		})
	})
}
