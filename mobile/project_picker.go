package main

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"gcode/internal/contracts"
	"gcode/internal/remote"
)

type projectPicker struct {
	owner     *link
	open      bool
	cancel    context.CancelFunc
	places    contracts.DirectoryLocations
	listing   contracts.DirectoryListing
	folder    string
	newFolder bool
	problem   string
}

func (a *app) openNewProject() {
	if !a.link.connected() || a.busy || a.newProject != nil {
		return
	}
	a.newProject = &projectPicker{owner: a.link, open: true}
	a.loadProjectPlaces()
}

func (a *app) closeNewProject() {
	if p := a.newProject; p != nil && p.cancel != nil {
		p.cancel()
	}
	if a.newProject != nil {
		a.newProject.open = false
		a.newProject = nil
	}
	a.repaint()
}

func (a *app) newProjectSheet(c *ui.Context, k tokens) {
	p := a.newProject
	if p == nil {
		return
	}
	if p.owner != a.link || a.tab() != tabConversations || a.phone.panelOpen {
		a.closeNewProject()
		return
	}
	title := a.t("New project")
	phoneBottomSheet(c.Key("new-project-dialog"), k, &p.open, title, func() {
		options := barOptions{Title: title, Trailing: func() {
			barEntry(c.Key("project-cancel"), k, barEntryOptions{Label: a.t("Cancel"), OnClick: a.closeNewProject})
		}}
		busy := p.cancel != nil
		if p.listing.Path != "" {
			options.Leading = func() {
				barIcon(c.Key("project-folder-up"), k, "alt-arrow-left", a.t("Up"), busy, func() {
					if p.newFolder {
						p.newFolder, p.folder, p.problem = false, "", ""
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
		phoneBar(c, k, options)
		if p.listing.Path != "" {
			filePathHeading(c, k, p.listing.Path)
		}
		a.projectPickerContent(c, k, p, busy)
		if p.listing.Path != "" && !p.newFolder {
			ui.Row(c).FillWidth().Shrink(0).Padding(k.CardMargin).Gap(k.GapSmall).Children(func() {
				actionButton(c.Key("project-new-folder"), k, actionOptions{Label: a.t("New folder"), Disabled: busy || !a.link.connected(), OnClick: func() {
					p.newFolder, p.problem = true, ""
				}}).Grow(1).Basis(0)
				actionButton(c.Key("project-add"), k, actionOptions{Label: a.t("Add project"), Primary: true, Disabled: busy || !a.link.connected(), OnClick: a.addProjectFolder}).Grow(1).Basis(0)
			})
		}
	})
	if !p.open && a.newProject == p {
		a.closeNewProject()
	}
}

func (a *app) projectPickerContent(c *ui.Context, k tokens, p *projectPicker, busy bool) {
	ui.Scroll(c.Key(p.listing.Path)).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column(c).FillWidth().Padding(k.CardMargin).Gap(k.GapSmall).Children(func() {
			if busy {
				cardNote(c, k, a.t("Working"), k.Muted)
			}
			if p.problem != "" {
				cardNote(c, k, p.problem, k.Danger)
			}
			if p.newFolder {
				card(c, k, func() {
					cardField(c.Key("project-folder-name"), k, a.t("Folder name"), "", &p.folder, "")
				})
				actionButton(c.Key("project-create-folder"), k, actionOptions{
					Label: a.t("Create folder"), Primary: true,
					Disabled: busy || !a.link.connected() || strings.TrimSpace(p.folder) == "", OnClick: a.createProjectFolder,
				})
				return
			}
			if p.listing.Path == "" {
				if !busy && len(p.places.Locations) == 0 {
					if p.problem == "" {
						cardNote(c, k, a.t("No locations found"), k.Muted)
					}
					actionButton(c.Key("project-retry"), k, actionOptions{Label: a.t("Refresh"), Disabled: !a.link.connected(), OnClick: a.loadProjectPlaces})
				}
				for i, place := range p.places.Locations {
					fileRow(c.Key(i), k, fileRowOptions{Name: place.Name, Subtitle: place.Path, Directory: true, Disabled: busy, OnClick: func() { a.browseProjectFolder(place.Path) }})
				}
			} else {
				if !busy && len(p.listing.Entries) == 0 {
					cardNote(c, k, a.t("No folders here"), k.Muted)
				}
				for _, entry := range p.listing.Entries {
					fileRow(c.Key(entry.Path), k, fileRowOptions{Name: entry.Name, Directory: true, Disabled: busy, OnClick: func() { a.browseProjectFolder(entry.Path) }})
				}
			}
			if p.listing.Truncated || p.listing.Path == "" && p.places.Truncated {
				cardNote(c, k, a.t("Folder list is incomplete"), k.Muted)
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
	p := a.newProject
	if p == nil || !p.newFolder || p.listing.Path == "" || strings.TrimSpace(p.folder) == "" {
		return
	}
	request := contracts.DirectoryCreateRequest{DeviceID: "local", Parent: p.listing.Path, Name: strings.TrimSpace(p.folder)}
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (contracts.DirectoryListing, error) {
		return client.CreateDirectory(ctx, request)
	}, func(p *projectPicker, result contracts.DirectoryListing) {
		p.listing, p.newFolder, p.folder = result, false, ""
	})
}

func (a *app) addProjectFolder() {
	p := a.newProject
	if p == nil || p.listing.Path == "" {
		return
	}
	request := contracts.ProjectCreate{DeviceID: "local", Path: p.listing.Path}
	runProjectPickerJob(a, func(ctx context.Context, client *remote.Client) (struct{}, error) {
		return struct{}{}, client.Execute(ctx, contracts.Command{Kind: "project.create", ProjectCreate: &request})
	}, func(_ *projectPicker, _ struct{}) {
		a.projectQuery = ""
		a.closeNewProject()
	})
}

func runProjectPickerJob[T any](a *app, work func(context.Context, *remote.Client) (T, error), apply func(*projectPicker, T)) {
	p := a.newProject
	if p == nil || p.owner != a.link || !p.open || p.cancel != nil {
		return
	}
	p.owner.mu.Lock()
	client := p.owner.client
	p.owner.mu.Unlock()
	if client == nil {
		p.problem = a.t("Not connected to a host.")
		a.repaint()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	p.cancel, p.problem = cancel, ""
	a.repaint()
	job := func() {
		defer cancel()
		result, err := work(ctx, client)
		a.update(func() {
			if a.newProject != p || a.link != p.owner || !p.open {
				return
			}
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
