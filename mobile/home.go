package main

import (
	"context"
	"fmt"
	"gcode/internal/contracts"
	"gcode/internal/relaydial"
	"sort"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type homeDevice struct {
	projects []projectRow
	checked  time.Time
	online   bool
}

type homeState struct {
	filter     string
	revision   *ui.Signal[uint64]
	devices    map[string]homeDevice
	refreshing bool
	jump       homeTarget
}

type homeTarget struct {
	device, project, session string
}

type homeProject struct {
	device pairedDevice
	projectRow
}

type homeConversation struct {
	device pairedDevice
	sessionRow
}

func (h *homeState) changes() *ui.Signal[uint64] {
	if h.revision == nil {
		h.revision = ui.NewSignal(uint64(0))
	}
	return h.revision
}

func (h *homeState) refresh() {
	if h.revision != nil {
		h.revision.Update(func(n uint64) uint64 { return n + 1 })
	}
}

func (a *app) rememberHomeDevice() {
	if _, bound := a.bindings.get(a.deviceAddress); !bound || !a.link.connected() {
		return
	}
	if a.home.devices == nil {
		a.home.devices = make(map[string]homeDevice)
	}
	a.home.devices[a.deviceAddress] = homeDevice{projects: a.link.projects(), online: true}
}

func (a *app) refreshHome() {
	if a.win == nil || a.home.refreshing || a.busy {
		return
	}
	var hosts []credentials
	for _, host := range a.bindings.Hosts {
		if host.Host != a.deviceAddress && time.Since(a.home.devices[host.Host].checked) >= presenceLifetime {
			hosts = append(hosts, host)
		}
	}
	if len(hosts) == 0 {
		return
	}
	a.home.refreshing = true
	passwords := a.bindings.RelayPasswords
	a.deviceWork(func() {
		samples := make([]homeDevice, len(hosts))
		jobs := make(chan int, len(hosts))
		for i := range hosts {
			jobs <- i
		}
		close(jobs)
		var workers sync.WaitGroup
		for range min(len(hosts), presenceWorkers) {
			workers.Go(func() {
				for i := range jobs {
					samples[i] = loadHomeDevice(hosts[i], passwords)
				}
			})
		}
		workers.Wait()
		a.update(func() {
			if a.home.devices == nil {
				a.home.devices = make(map[string]homeDevice)
			}
			for i, sample := range samples {
				host := hosts[i]
				if current, ok := a.bindings.get(host.Host); ok && current.Token == host.Token && host.Host != a.deviceAddress {
					if !sample.online {
						sample.projects = a.home.devices[host.Host].projects
					}
					a.home.devices[host.Host] = sample
				}
			}
			a.home.refreshing = false
			a.home.refresh()
		})
	})
}

func loadHomeDevice(host credentials, passwords map[string]string) (result homeDevice) {
	defer func() { result.checked = time.Now() }()
	ctx, cancel := context.WithTimeout(context.Background(), presenceTimeout)
	defer cancel()
	target, err := contracts.ParseTarget(host.Host)
	if err != nil {
		return result
	}
	target.RelayPassword = passwords[target.RelayURL]
	client, err := relaydial.NewClient(target, host.Token)
	if err != nil {
		return result
	}
	defer client.Close()
	events, err := client.Subscribe(ctx)
	if err != nil {
		return result
	}
	event, err := waitForInitialSnapshot(ctx, ctx, events)
	if err == nil {
		result.online = true
		result.projects = projectRows(*event.Snapshot)
	}
	return result
}

func (a *app) homeRows(devices []pairedDevice) ([]homeProject, []homeConversation) {
	var projects []homeProject
	var pending []homeConversation
	query := strings.ToLower(strings.TrimSpace(a.projectQuery.Peek()))
	for _, device := range devices {
		if a.home.filter != "" && a.home.filter != device.ID {
			continue
		}
		rows := a.home.devices[device.ID].projects
		if device.ID == "" || (device.ID == a.deviceAddress && rows == nil) {
			rows = a.link.projects()
		}
		for _, project := range rows {
			if query == "" || projectMatches(projectRowWithName(project, a.projectName(project)), query) {
				projects = append(projects, homeProject{device, project})
			}
			for _, row := range project.Sessions {
				if row.StatusLabel == "Failed" || row.StatusLabel == "Awaiting input" {
					pending = append(pending, homeConversation{device, row})
				}
			}
		}
	}
	sort.SliceStable(projects, func(i, j int) bool { return projects[i].Updated.After(projects[j].Updated) })
	sort.SliceStable(pending, func(i, j int) bool { return activityBefore(pending[i].sessionRow, pending[j].sessionRow) })
	return projects, pending
}

func homeProjectStatus(project projectRow) string {
	for _, row := range project.Sessions {
		if row.StatusLabel == "Running" || row.StatusLabel == "Stopping…" {
			return "Running"
		}
	}
	return ""
}

func projectRowWithName(row projectRow, name string) projectRow {
	row.Name = name
	return row
}

func (a *app) homeList(k tokens, markOpen bool) {
	c := ui.Current()
	a.rememberHomeDevice()
	a.refreshHome()
	if a.win != nil && len(a.bindings.Hosts) > 1 {
		var refresh func()
		var cancel func()
		refresh = func() {
			a.refreshHome()
			cancel = c.After(presenceLifetime, refresh)
		}
		cancel = c.After(presenceLifetime, refresh)
		ui.OnCleanup(func() { cancel() })
	}
	ui.DynamicOn(a.home.changes().Get, func(uint64) { a.homeContents(k, markOpen) })
}

func (a *app) homeContents(k tokens, markOpen bool) {
	devices := a.devices()
	for i := range devices {
		if devices[i].ID == a.deviceAddress {
			continue
		}
		if sample := a.home.devices[devices[i].ID]; !sample.checked.IsZero() || sample.online {
			devices[i].Phase = phaseLost
			if sample.online {
				devices[i].Phase = phaseLive
			}
		}
	}
	if len(devices) == 0 {
		devices = []pairedDevice{{Phase: a.homeLinkPhase()}}
	} else {
		// TODO(mygo 1.0): homeDeviceStrip no longer takes a context: give the key to the element it makes with .Key
		homeDeviceStrip(k, a.t("All devices"), a.t("Online"), a.t("Offline"), devices, a.home.filter, func(id string) {
			a.home.filter = id
			a.home.refresh()
		})
	}
	_, pending := a.homeRows(devices)
	ui.ScrollView().Key("conversation-projects").Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			if len(pending) > 0 {
				projectListHeading(k, a.t("Needs attention"))
				for i, row := range pending {
					// TODO(mygo 1.0): conversationRow no longer takes a context: give the key to the element it makes with .Key
					conversationRow(k, rowOptions{
						Title: row.Title, StatusReading: a.t(row.StatusLabel), Tag: a.homeDeviceTag(row.device),
						Status: row.StatusLabel, Online: row.device.Phase == phaseLive, Time: a.activityTime(row.Updated),
						Separator: i < len(pending)-1, Selected: markOpen && row.device.ID == a.deviceAddress && row.ID == a.openSession,
						OnClick: func() { a.openHomeTarget(homeTarget{device: row.device.ID, session: row.ID}) },
					})
				}
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					// TODO(mygo 1.0): projectSearch no longer takes a context: give the key to the element it makes with .Key
					projectSearch(k, a.t("Search"), a.projectQuery)
				})
				// TODO(mygo 1.0): feedbackSlot no longer takes a context: give the key to the element it makes with .Key
				ui.DynamicOn(a.feedbackUpdates().Get, func(notice string) { feedbackSlot(k, notice) })
			})
			ui.DynamicOn(a.projectQuery.Get, func(query string) {
				projects, _ := a.homeRows(devices)
				if len(projects) == 0 {
					heading := a.t("No conversations yet")
					if strings.TrimSpace(query) != "" {
						heading = a.t("No matching projects or conversations")
					}
					emptyState(k, emptyOptions{Glyph: icon("chat-round-line"), Heading: heading})
				}
				for i, row := range projects {
					title := a.projectName(row.projectRow)
					if len(row.Sessions) > 0 {
						title = fmt.Sprintf("%s (%d)", title, len(row.Sessions))
					}
					// TODO(mygo 1.0): conversationRow no longer takes a context: give the key to the element it makes with .Key
					conversationRow(k, rowOptions{
						Title: title, Subtitle: row.Preview, Tiles: row.MosaicTitles, Time: a.activityTime(row.Updated), Tag: a.homeDeviceTag(row.device),
						Project: true, Separator: i < len(projects)-1, Status: homeProjectStatus(row.projectRow), Online: row.device.Phase == phaseLive,
						OnClick: func() { a.openHomeTarget(homeTarget{device: row.device.ID, project: row.ID}) },
					})
				}
			})
		})
	})
}

func (a *app) homeLinkPhase() linkPhase {
	phase, _, _ := a.link.state()
	return phase
}

func (a *app) homeDeviceTag(device pairedDevice) string {
	if a.home.filter == "" {
		return device.Name
	}
	return ""
}

func (a *app) openHomeTarget(target homeTarget) {
	if a.busy {
		return
	}
	if target.device == "" || target.device == a.deviceAddress && a.link.connected() {
		a.followHomeTarget(target)
		return
	}
	a.home.jump = target
	a.selectDevice(target.device)
}

func (a *app) followHomeTarget(target homeTarget) {
	if target.session != "" {
		a.open(target.session)
	} else {
		a.openProject(target.project)
	}
}
