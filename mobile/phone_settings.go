package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gcode/internal/i18n"
	"gcode/internal/storage"
)

type phonePanel int

const (
	panelPick phonePanel = iota
	panelManage
	panelPair
	panelDevice
	panelRename
	panelRemove
	panelTheme
	panelLanguage
	panelFont
	panelSecurity
	panelAbout
	panelModels
)

type phoneUI struct {
	panelOpen     bool
	panel         phonePanel
	deviceID      string
	name          string
	locale        string
	prefs         phonePreferences
	prefsMu       sync.Mutex
	prefsRev      atomic.Uint64
	pairingNotice string
	updates       phoneUpdateUI
	models        *modelManagement
}

type phonePreferences struct {
	Theme           mygo.ThemeSource `json:"theme"`
	Font            int              `json:"fontPercent"`
	NoHaptics       bool             `json:"noHaptics,omitempty"`
	NoAutoLandscape bool             `json:"noAutoLandscape,omitempty"`
	CompactMode     bool             `json:"compactMode,omitempty"`
	// NoKeepalive turns off the standing connection in the background. It is
	// stored as the "off" of the switch rather than the "on", so a phone that
	// has never saved preferences keeps the connection, which is the behaviour
	// that makes a settled task reach a phone in another app.
	NoKeepalive    bool              `json:"noKeepalive,omitempty"`
	ComposerModels map[string]string `json:"composerModels,omitempty"`
}

func (a *app) chooseTab(tab int) {
	if a.win != nil && tab != a.tab() && !a.phone.prefs.NoHaptics {
		mygo.Haptics.Selection()
	}
	a.goTab(tab)
}

func (a *app) phoneTokens() tokens {
	c := ui.Current()
	// TODO(mygo 1.0): phoneTokens reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	k := phoneTokens()
	scale := float32(a.fontPercent()) / 100
	systemScale := c.Preferences().TextScale
	// MyGo forwards Android's fontScale through Context.Preferences. The
	// mobile UI sets explicit FontSize values, so the framework cannot apply
	// that accessibility preference for us; fold it into the same token scale
	// as the phone's in-app text-size choice.
	if systemScale > 0 {
		scale *= systemScale
	}
	k.Caption *= scale
	k.Body *= scale
	k.Label *= scale
	k.Title *= scale
	k.Display *= scale
	k.BarTitle *= scale
	k.ProjectTitle *= scale
	k.CardText *= scale
	// The bottom bar's icon and tap target remain fixed, but its label follows
	// the system text size. Give the label its measured line plus breathing room
	// instead of letting the text paint below the window edge.
	k.NavHeight = max(k.NavHeight, k.NavIcon+k.GapSmall+k.Caption*1.35+k.GapSmall*2)
	k.ComposerFooterHeight = max(k.ComposerFooterHeight, k.Body*1.4)
	if systemScale > 1 {
		// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
		_, height := c.Size()
		if height <= 400 {
			// A landscape phone has only a few rows above its enlarged bottom
			// bar. Keep the two settings cards separated, but do not start the
			// second card with a row already hidden behind that bar.
			k.CardGap = k.GapSmall
		}
	}
	return k
}

func (a *app) fontPercent() int {
	switch a.phone.prefs.Font {
	case 90, 110, 120:
		return a.phone.prefs.Font
	default:
		return 100
	}
}

func (a *app) loadPhonePreferences() {
	if a.restorePhonePreferences() {
		setPhoneTheme(a.phone.prefs.Theme)
	}
}

func (p phonePreferences) orientations() mygo.Orientation {
	if p.NoAutoLandscape {
		return mygo.OrientationPortrait
	}
	return mygo.OrientationAny
}

func (a *app) restorePhonePreferences() bool {
	dir, err := appPath(userDataPath)
	if err != nil {
		return false
	}
	data, err := os.ReadFile(filepath.Join(dir, "appearance.json"))
	var prefs phonePreferences
	if err != nil || json.Unmarshal(data, &prefs) != nil {
		return false
	}
	a.phone.prefs = prefs
	a.compactMode = prefs.CompactMode
	return true
}

func setPhoneTheme(source mygo.ThemeSource) {
	style := mygo.BarStyleAuto
	switch source {
	case mygo.ThemeLight:
		style = mygo.BarStyleDark
	case mygo.ThemeDark:
		style = mygo.BarStyleLight
	default:
		source = mygo.ThemeSystem
	}
	mygo.Theme.SetSource(source)
	mygo.SystemBars.SetStyle(style)
}

func (a *app) savePhonePreferences() {
	if a.win == nil {
		return
	}
	prefs, rev, win := a.phone.prefs, a.phone.prefsRev.Add(1), a.win
	go func() {
		a.phone.prefsMu.Lock()
		defer a.phone.prefsMu.Unlock()
		if rev != a.phone.prefsRev.Load() {
			return
		}
		dir, err := appPath(userDataPath)
		if err == nil {
			err = storage.WriteJSON(filepath.Join(dir, "appearance.json"), prefs)
		}
		if err != nil {
			win.Update(func() {
				if rev == a.phone.prefsRev.Load() {
					a.notice = a.t("Could not save appearance settings.")
				}
			})
		}
	}()
}

func (a *app) showPanel(panel phonePanel) {
	if panel == panelPair {
		a.phone.pairingNotice = ""
	}
	a.phone.panel = panel
	a.phone.panelOpen = true
	if panel == panelPick || panel == panelManage {
		a.refreshDevicePresence()
	}
	a.repaint()
}

func (a *app) startPairing() {
	if a.busy {
		return
	}
	a.host, a.code, a.relayPassword = "", "", ""
	a.inviteAddress, a.inviteName = "", ""
	a.showPanel(panelPair)
}

func (a *app) closePairingPanel() {
	a.phone.pairingNotice = ""
	a.phone.panelOpen = false
}

func (a *app) deviceCenter(k tokens, fallback string) {
	label := a.deviceLabel()
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if label == "" {
		if fallback != "" {
			// TODO(mygo 1.0): .FontSize(k.BarTitle) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(fallback).Style(s.FontSize(k.BarTitle), s.FontWeight(600)).Role(ui.RoleHeading).Level(1)
		}
		return
	}
	// TODO(mygo 1.0): deviceButton no longer takes a context: give the key to the element it makes with .Key
	deviceButton(k, label, a.link.displayPhase() == phaseLive, func() { a.showPanel(panelPick) })
}

func (a *app) deviceStatus(d pairedDevice) statusIndicator {
	switch d.Phase {
	case phaseLive:
		return statusIndicator{a.t("Online"), statusOnline}
	case phaseConnecting:
		return statusIndicator{a.t("Connecting…"), statusPending}
	case phaseLost:
		// A lost stream the link still owns is retrying; that is a gap, not a
		// state the person has to do something about.
		if d.Selected && a.link.attached() {
			return statusIndicator{a.t("Connecting…"), statusPending}
		}
		return statusIndicator{a.t("Disconnected."), statusProblem}
	default:
		return statusIndicator{a.t("Not connected."), statusOffline}
	}
}

func (a *app) settingsView() {
	k := a.phoneTokens()
	phoneBar(k, barOptions{Title: a.t("Settings")})
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
		// TODO(mygo 1.0): .Padding(k.CardMargin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .Gap(k.CardGap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Padding(k.CardMargin, k.CardMargin, k.Section, k.CardMargin), s.Gap(k.CardGap)).Children(func() {
			devices := a.devices()
			online := 0
			for _, d := range devices {
				if d.Phase == phaseLive {
					online++
				}
			}
			card(k, func() {
				a.panelRow(k, "laptop", a.t("Paired devices"), a.t("%d/%d online", online, len(devices)), panelManage)
				cardDivider(k)
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{
					Glyph: icon("pairing"), Label: a.t("Connect to another device"), Chevron: true, OnClick: a.startPairing,
				})
				cardDivider(k)
				a.panelRow(k, "security-lock", a.t("Security"), a.t("End-to-end encryption"), panelSecurity)
			})
			card(k, func() {
				a.panelRow(k, "appearance-palette", a.t("Theme"), a.appearanceName(mygo.Theme.Source()), panelTheme)
				cardDivider(k)
				a.panelRow(k, "language", a.t("Language"), a.languageName(a.phone.locale), panelLanguage)
				cardDivider(k)
				a.panelRow(k, "type-size", a.t("Text size"), a.t("%d%%", a.fontPercent()), panelFont)
				cardDivider(k)
				// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
				cardSwitch(k, "collapse-arrows", a.t("Compact mode"), a.compactMode, func(enabled bool) {
					a.compactMode = enabled
					a.phone.prefs.CompactMode = enabled
					a.savePhonePreferences()
				})
				cardDivider(k)
				// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
				cardSwitch(k, "smartphone", a.t("Auto landscape"), !a.phone.prefs.NoAutoLandscape, func(enabled bool) {
					a.phone.prefs.NoAutoLandscape = !enabled
					mygo.SetOrientations(a.phone.prefs.orientations())
					a.savePhonePreferences()
				})
				cardDivider(k)
				// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
				cardSwitch(k, "smartphone", a.t("Haptic feedback"), !a.phone.prefs.NoHaptics, func(enabled bool) {
					a.phone.prefs.NoHaptics = !enabled
					a.savePhonePreferences()
					if enabled && a.win != nil {
						mygo.Haptics.Selection()
					}
				})
			})
			card(k, func() {
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{
					Glyph: icon("bot"), Label: a.t("Model management"), Chevron: true, OnClick: a.openModelManagement,
				})
			})
			if a.keepalive.supported() {
				// What keeps a settled task reaching the phone while it is in
				// another app: the standing connection Android only allows
				// with a notification that cannot be swiped away, and the two
				// system settings that can end it anyway.
				card(k, func() {
					// TODO(mygo 1.0): cardSwitch no longer takes a context: give the key to the element it makes with .Key
					cardSwitch(k, "remote-server",
						a.t("Stay connected in the background"), !a.phone.prefs.NoKeepalive, a.setKeepalive)
					cardDivider(k)
					// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
					cardRow(k, cardRowOptions{
						Glyph: icon("smartphone"), Label: a.t("Battery optimization"),
						Value:    a.keepaliveValue(a.t("Unrestricted"), a.t("Optimized")),
						Chevron:  true,
						Disabled: a.keepalive.status.IgnoringBatteryOptimizations,
						OnClick:  a.requestBatteryException,
					})
					if a.keepalive.known && !a.keepalive.status.Notifications {
						cardDivider(k)
						// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
						cardRow(k, cardRowOptions{
							Glyph: icon("info-circle"), Label: a.t("Notifications are off"),
							Value: a.t("Allow"), Chevron: true, OnClick: a.openNotificationSettings,
						})
					}
					if note := a.keepaliveFailure(); note != "" {
						cardNote(k, note, k.Danger)
					}
				})
			}
			a.aboutCard(k)
			if a.notice != "" {
				cardNote(k, a.notice, k.Muted)
			}
		})
	})
}

func (a *app) languageName(language string) string {
	switch language {
	case i18n.Chinese:
		return "简体中文"
	case i18n.English:
		return "English"
	default:
		return a.t("Follow system")
	}
}

func (a *app) panelRow(k tokens, glyph, label, value string, panel phonePanel) {
	// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
	cardRow(k, cardRowOptions{
		Glyph: icon(glyph), Label: label, Value: value, Chevron: true, OnClick: func() { a.showPanel(panel) },
	})
}

func (a *app) appearanceName(src mygo.ThemeSource) string {
	switch src {
	case mygo.ThemeLight:
		return a.t("Light")
	case mygo.ThemeDark:
		return a.t("Dark")
	default:
		return a.t("Follow system")
	}
}

func (a *app) panelTitle() string {
	switch a.phone.panel {
	case panelPick:
		return a.t("Switch computer")
	case panelManage:
		return a.t("Paired devices")
	case panelPair:
		return a.t("Connect to another device")
	case panelDevice:
		return a.phone.name
	case panelRename:
		return a.t("Rename computer")
	case panelRemove:
		return a.t("Unpair computer")
	case panelTheme:
		return a.t("Theme")
	case panelLanguage:
		return a.t("Language")
	case panelFont:
		return a.t("Text size")
	case panelAbout:
		return a.t("About this app")
	case panelModels:
		return a.modelManagementTitle()
	default:
		return a.t("Security")
	}
}

func (a *app) phoneSheet(k tokens) {
	c := ui.Current()
	if !a.phone.panelOpen {
		a.phone.pairingNotice = ""
		a.closeModelManagement()
	}
	title := a.panelTitle()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, height := c.Size()
	// TODO(mygo 1.0): c.SafeArea() returns a ui.Reader[ui.Insets] in 1.0: read it with Get in a binding to follow it
	_, _, safeBottom, _ := c.SafeArea()
	// TODO(mygo 1.0): ui.DialogBase takes a signal in 1.0, not a pointer: keep a.phone.panelOpen in a *ui.Signal and pass it
	ui.DialogBase(&a.phone.panelOpen, func(backdrop, panel ui.Element) {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		backdrop.Background(s.RGBA(0, 0, 0, 0.33))
		// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Height is an attribute now: put s.Height(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Bottom is an attribute now: put s.Bottom(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Left is an attribute now: put s.Left(…) in the element's Style, given a signal or a function of the state
		// TODO(mygo 1.0): .Absolute is an attribute now: put s.Position(s.Absolute) in the element's Style, given a signal or a function of the state
		panel.Label(title).Absolute().Left(0).Right(0).Bottom(0).Height(height*0.7).
			Background(k.Page).Radius(k.CardRadius, k.CardRadius, 0, 0)
		// TODO(mygo 1.0): .Padding(min(safeBottom, height*0.25)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(0, 0, min(safeBottom, height*0.25), 0)).Children(func() {
			phoneBar(k, barOptions{Title: title, Leading: a.modelManagementBack(k), Trailing: func() {
				barEntry(k, barEntryOptions{Label: a.t("Done"), OnClick: func() {
					if a.phone.panel == panelPair {
						a.closePairingPanel()
						return
					}
					a.phone.panelOpen = false
					a.closeModelManagement()
				}})
			}})
			ui.ScrollView().Key(a.phone.panel).Style(s.Width(s.Fill), s.Grow(1), s.Basis(0), s.MinHeight(0)).Children(func() {
				// TODO(mygo 1.0): .Padding(k.CardMargin) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				// TODO(mygo 1.0): .Gap(k.Gap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Gap(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Column().Style(s.Width(s.Fill), s.Padding(k.CardMargin), s.Gap(k.Gap)).Children(func() {
					a.phoneSheetContent(k)
				})
			})
		})
	})
	if a.phone.panelOpen && a.phone.panel == panelModels {
		a.modelManagementEditor(k)
	}
}

func (a *app) phoneSheetContent(k tokens) {
	switch a.phone.panel {
	case panelPick, panelManage:
		a.deviceRows(k, a.phone.panel == panelManage)
	case panelDevice, panelRename, panelRemove:
		a.deviceActions(k)
	case panelPair:
		a.connectionCard(k)
	case panelLanguage:
		a.languageCard(k)
	case panelTheme:
		card(k, func() {
			for _, src := range []mygo.ThemeSource{mygo.ThemeSystem, mygo.ThemeLight, mygo.ThemeDark} {
				if src != mygo.ThemeSystem {
					cardDivider(k)
				}
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{
					Label: a.appearanceName(src), Radio: true, Chosen: mygo.Theme.Source() == src,
					OnClick: func() {
						a.phone.prefs.Theme = src
						setPhoneTheme(src)
						a.savePhonePreferences()
						a.repaint()
					},
				})
			}
		})
	case panelFont:
		card(k, func() {
			for _, percent := range []int{90, 100, 110, 120} {
				if percent != 90 {
					cardDivider(k)
				}
				// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
				cardRow(k, cardRowOptions{
					Label: a.t("%d%%", percent), Radio: true, Chosen: a.fontPercent() == percent,
					OnClick: func() {
						a.phone.prefs.Font = percent
						a.savePhonePreferences()
						a.repaint()
					},
				})
			}
		})
	case panelSecurity:
		card(k, func() {
			cardRow(k, cardRowOptions{Glyph: icon("security-lock"), Label: a.t("End-to-end encryption")})
			cardNote(k, a.t("The relay forwards encrypted bytes. Your computer decrypts the connection."), k.Muted)
		})
	case panelModels:
		a.modelManagementContent(k)
	case panelAbout:
		card(k, func() {
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{Glyph: icon("info-circle"), Label: a.t("Current version"), Value: appVersion()})
			cardDivider(k)
			a.phoneUpdateRows(k)
		})
		card(k, func() {
			cardRow(k, cardRowOptions{
				Glyph: icon("tuning"), Label: a.t("Open the frame gate"), Chevron: true,
				OnClick: func() {
					a.phone.panelOpen = false
					a.screen = screenGate
					a.repaint()
				},
			})
		})
	}
}

func (a *app) deviceRows(k tokens, manage bool) {
	devices := a.devices()
	card(k, func() {
		for i, device := range devices {
			if i > 0 {
				cardDivider(k)
			}
			// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
			cardRow(k, cardRowOptions{
				Glyph: icon("laptop"), Label: device.Name, Subtitle: device.Qualifier, Status: a.deviceStatus(device),
				Chevron: manage, Chosen: device.Selected && !manage, Disabled: a.busy,
				OnClick: func() {
					if manage {
						a.phone.deviceID, a.phone.name = device.ID, device.Name
						a.showPanel(panelDevice)
						return
					}
					a.phone.panelOpen = false
					a.selectDevice(device.ID)
				},
			})
		}
		if len(devices) > 0 {
			cardDivider(k)
		}
		// TODO(mygo 1.0): cardRow no longer takes a context: give the key to the element it makes with .Key
		cardRow(k, cardRowOptions{
			Glyph: icon("pairing"), Label: a.t("Connect to another device"), Chevron: true, OnClick: a.startPairing,
		})
	})
}

func (a *app) deviceActions(k tokens) {
	id := a.phone.deviceID
	card(k, func() {
		switch a.phone.panel {
		case panelDevice:
			cardRow(k, cardRowOptions{Glyph: icon("laptop"), Label: a.t("Connect"), Disabled: a.busy, OnClick: func() {
				a.phone.panelOpen = false
				a.selectDevice(id)
			}})
			cardDivider(k)
			a.panelRow(k, "pen", a.t("Rename computer"), "", panelRename)
			cardDivider(k)
			a.panelRow(k, "trash-bin-minimalistic", a.t("Unpair computer"), "", panelRemove)
		case panelRename:
			cardField(k, a.t("Computer name"), "", &a.phone.name, "")
			cardRow(k, cardRowOptions{Label: a.t("Save"), OnClick: func() {
				if name := strings.TrimSpace(a.phone.name); name != "" {
					a.renameDevice(id, name)
					a.showPanel(panelManage)
				}
			}})
		case panelRemove:
			cardNote(k, a.t("Pair again to use this computer on this phone."), k.Muted)
			cardRow(k, cardRowOptions{Label: a.t("Unpair computer"), Disabled: a.busy, OnClick: func() {
				a.removeDevice(id)
				a.showPanel(panelManage)
			}})
		}
	})
}
