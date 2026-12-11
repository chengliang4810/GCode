package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

type projectPicker struct {
	owner     *link
	open      *ui.Signal[bool]
	revision  *ui.Signal[uint64]
	cancel    context.CancelFunc
	places    contracts.DirectoryLocations
	listing   contracts.DirectoryListing
	folder    *ui.Signal[string]
	newFolder bool
	problem   string
}

func (a *app) openNewProject() {
	if !a.link.connected() || a.busy || a.newProject.Peek() != nil {
		return
	}
	a.newProject.Set(&projectPicker{owner: a.link, open: ui.NewSignal(true), revision: ui.NewSignal(uint64(0)), folder: ui.NewSignal("")})
	a.loadProjectPlaces()
}

func (a *app) closeNewProject() {
	p := a.newProject.Peek()
	if p == nil {
		return
	}
	a.newProject.Set(nil)
	if p.cancel != nil {
		p.cancel()
	}
}

func (p *projectPicker) changed() {
	p.revision.Update(func(revision uint64) uint64 { return revision + 1 })
}

func (a *app) newProjectSheet(k tokens) {
	ui.DynamicOn(a.newProject.Get, func(p *projectPicker) {
		if p == nil {
			return
		}
		if p.owner != a.link || a.tab() != tabConversations || a.phone.panelOpen.Peek() {
			a.closeNewProject()
			return
		}
		ui.Watch(p.open.Get, func(open, _ bool) {
			if !open && a.newProject.Peek() == p {
				a.closeNewProject()
			}
		})
		a.showNewProject(k, p)
	})
}

func (a *app) showNewProject(k tokens, p *projectPicker) {
	title := a.t("New project")
	phoneBottomSheet(k, p.open, title, func() {
		ui.DynamicOn(p.revision.Get, func(_ uint64) {
			options := barOptions{Title: title, Trailing: func() {
				// TODO(mygo 1.0): barEntry no longer takes a context: give the key to the element it makes with .Key
				barEntry(k, barEntryOptions{Label: a.t("Cancel"), OnClick: a.closeNewProject})
			}}
			busy := p.cancel != nil
			if p.listing.Path != "" {
				options.Leading = func() {
					// TODO(mygo 1.0): barIcon no longer takes a context: give the key to the element it makes with .Key
					barIcon(k, "alt-arrow-left", a.t("Up"), busy, func() {
						if p.newFolder {
							p.newFolder, p.problem = false, ""
							p.folder.Set("")
							p.changed()
							return
						}
						if p.listing.Parent == "" || p.listing.Parent == p.listing.Path {
							a.loadProjectPlaces()
							return
						}
						a.browseProjectFolder(p.listing.Parent)
					})
				}
			}
			phoneBar(k, options)
			if p.listing.Path != "" {
				filePathHeading(k, p.listing.Path)
			}
			a.projectPickerContent(k, p, busy)
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if p.listing.Path != "" && !p.newFolder {
				// TODO(mygo 1.0): .Padding(k.CardMargin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Row().Style(s.Width(s.Fill), s.NoShrink(true), s.Padding(k.CardMargin), s.Gap(k.GapSmall)).Children(func() {
					// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
					actionButton(k, actionOptions{Label: a.t("New folder"), Disabled: busy || !a.link.connected(), OnClick: func() {
						p.newFolder, p.problem = true, ""
						p.changed()
					}}).Style(s.Grow(1), s.Basis(0))
					// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
					actionButton(k, actionOptions{Label: a.t("Add project"), Primary: true, Disabled: busy || !a.link.connected(), OnClick: a.addProjectFolder}).Style(s.Grow(1), s.Basis(0))
				})
			}
		})
	})
}

func (a *app) projectPickerContent(k tokens, p *projectPicker, busy bool) {
	ui.ScrollView().Key(p.listing.Path).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		// TODO(mygo 1.0): .Padding(k.CardMargin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.GapSmall) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Padding(k.CardMargin), s.Gap(k.GapSmall)).Children(func() {
			if busy {
				cardNote(k, a.t("Working"), k.Muted)
			}
			if p.problem != "" {
				cardNote(k, p.problem, k.Danger)
			}
			if p.newFolder {
				card(k, func() {
					// TODO(mygo 1.0): cardField no longer takes a context: give the key to the element it makes with .Key
					ui.Field(a.t("Folder name"), func() { ui.TextInput(p.folder).Style(s.Width(s.Fill)) }).Style(s.Padding(k.GapMid, k.CardPadX))
				})
				// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
				actionButton(k, actionOptions{
					Label: a.t("Create folder"), Primary: true,
					OnClick: a.createProjectFolder,
				}).Disabled(func() bool { return busy || !a.link.connected() || strings.TrimSpace(p.folder.Get()) == "" })
				return
			}
			if p.listing.Path == "" {
				if !busy && len(p.places.Locations) == 0 {
					if p.problem == "" {
						cardNote(k, a.t("No locations found"), k.Muted)
					}
					// TODO(mygo 1.0): actionButton no longer takes a context: give the key to the element it makes with .Key
					actionButton(k, actionOptions{Label: a.t("Refresh"), Disabled: !a.link.connected(), OnClick: a.loadProjectPlaces})
				}
				for _, place := range p.places.Locations {
					// TODO(mygo 1.0): fileRow no longer takes a context: give the key to the element it makes with .Key
					fileRow(k, fileRowOptions{Name: place.Name, Subtitle: place.Path, Directory: true, Disabled: busy, OnClick: func() { a.browseProjectFolder(place.Path) }}).Key(place.Path)
				}
			} else {
				if !busy && len(p.listing.Entries) == 0 {
					cardNote(k, a.t("No folders here"), k.Muted)
				}
				for _, entry := range p.listing.Entries {
					// TODO(mygo 1.0): fileRow no longer takes a context: give the key to the element it makes with .Key
					fileRow(k, fileRowOptions{Name: entry.Name, Directory: true, Disabled: busy, OnClick: func() { a.browseProjectFolder(entry.Path) }})
				}
			}
			if p.listing.Truncated || p.listing.Path == "" && p.places.Truncated {
				cardNote(k, a.t("Folder list is incomplete"), k.Muted)
			}
		})
	})
}

func (a *app) loadProjectPlaces() {
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (contracts.DirectoryLocations, error) {
		return client.ListDirectoryLocations(ctx, contracts.DirectoryRequest{DeviceID: "local"})
	}, func(p *projectPicker, result contracts.DirectoryLocations) {
		p.places, p.listing = result, contracts.DirectoryListing{}
	})
}

func (a *app) browseProjectFolder(path string) {
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (contracts.DirectoryListing, error) {
		return client.ListDirectories(ctx, contracts.DirectoryRequest{DeviceID: "local", Path: path})
	}, func(p *projectPicker, result contracts.DirectoryListing) {
		p.listing = result
	})
}

func (a *app) createProjectFolder() {
	p := a.newProject.Peek()
	if p == nil || !p.newFolder || p.listing.Path == "" || strings.TrimSpace(p.folder.Peek()) == "" {
		return
	}
	request := contracts.DirectoryCreateRequest{DeviceID: "local", Parent: p.listing.Path, Name: strings.TrimSpace(p.folder.Peek())}
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (contracts.DirectoryListing, error) {
		return client.CreateDirectory(ctx, request)
	}, func(p *projectPicker, result contracts.DirectoryListing) {
		p.listing, p.newFolder = result, false
		p.folder.Set("")
	})
}

func (a *app) addProjectFolder() {
	p := a.newProject.Peek()
	if p == nil || p.listing.Path == "" {
		return
	}
	request := contracts.ProjectCreate{DeviceID: "local", Path: p.listing.Path}
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (struct{}, error) {
		return struct{}{}, client.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &request})
	}, func(_ *projectPicker, _ struct{}) {
		a.projectQuery.Set("")
		a.closeNewProject()
	})
}

func runProjectPickerJob[T any](a *app, work func(context.Context, *remote.Client) (T, error), apply func(*projectPicker, T)) {
	p := a.newProject.Peek()
	if p == nil || p.owner != a.link || !p.open.Get() || p.cancel != nil {
		return
	}
	p.owner.mu.Lock()
	client := p.owner.client
	p.owner.mu.Unlock()
	if client == nil {
		p.problem = a.t("Not connected to a host.")
		p.changed()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	p.cancel, p.problem = cancel, ""
	p.changed()
	job := func() {
		defer cancel()
		result, err := work(ctx, client)
		a.update(func() {
			if a.newProject.Peek() != p || a.link != p.owner || !p.open.Get() {
				return
			}
			defer p.changed()
			p.cancel = nil
			if err != nil {
				p.problem = a.describe(err)
				return
			}
			apply(p, result)
		})
	}
	if a.win == nil {
		job()
		return
	}
	go job()
}
