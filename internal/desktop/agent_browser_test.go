package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gcode/internal/assets"
	"gcode/internal/browser"
	"gcode/internal/contracts"
	"gcode/internal/host"
	"gcode/internal/i18n"
	"gcode/internal/storage"

	"github.com/egoist/mygo/ui"
)

func clickAgentBrowser(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("cannot click %q", label)
	}
	tt.Advance(250 * time.Millisecond)
}

func openBrowserSettings(t *testing.T, app *App, tt *ui.Tester) {
	t.Helper()
	if app.route != "settings" {
		app.OpenRoute("settings/General")
		tt.Advance(300 * time.Millisecond)
	}
	label := app.t("Manage browsers")
	if err := tt.Focus(label); err != nil {
		t.Fatal(err)
	}
	tt.Advance(300 * time.Millisecond)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(300 * time.Millisecond)
	if !app.agentBrowser.open.Peek() {
		t.Fatal("settings did not open browser management")
	}
}

func openAgentBrowserConversations(t *testing.T) (*App, *host.Host) {
	t.Helper()
	core := desktopCore(t)
	for _, title := range []string{"本地页面检查", "检查网页预览"} {
		desktopExecute(t, core, contracts.CreateSession{Name: title})
	}
	app, _ := settingsAppForCore(t, core)
	t.Cleanup(core.BindBrowser(app.workspace.BrowserController(core.HasBrowserSession)))
	app.selectSession(app.state.Sessions[0].ID)
	return app, core
}

func TestAgentBrowserSelectsOnlyThisConversation(t *testing.T) {
	app, core := openAgentBrowserConversations(t)
	id, other := app.state.Sessions[0].ID, app.state.Sessions[1].ID
	tt := ui.NewTester(app.View, 1080, 840)
	t.Cleanup(tt.Close)
	openBrowserSettings(t, app, tt)
	check := func(engine browser.Engine, name string) {
		t.Helper()
		status := core.BrowserStatus(id)
		option, ok := tt.AccessByRole(ui.RoleRadio, name)
		if !ok || !option.Checked || option.Disabled || status.Selected != engine || core.BrowserStatus(other).Selected != browser.Automatic {
			t.Fatalf("incorrect %s selection or session isolation", name)
		}
	}
	check(browser.Automatic, "Automatic")
	clickAgentBrowser(t, tt, "Built-in browser")
	check(browser.Embedded, "Built-in browser")
	if err := core.SelectBrowser(id, browser.Automatic); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	check(browser.Automatic, "Automatic")
	clickAgentBrowser(t, tt, "Built-in browser")
	clickAgentBrowser(t, tt, "Automatic")
	check(browser.Automatic, "Automatic")
	clickAgentBrowser(t, tt, "Close dialog")
	if err := core.SelectBrowser(id, browser.Embedded); err != nil {
		t.Fatal(err)
	}
	tt.Advance(3 * time.Second)
	if app.agentBrowser.open.Peek() || app.agentBrowser.status.Peek() != (browser.EngineStatus{}) {
		t.Fatal("closed dialog retained or reloaded session state")
	}
	openBrowserSettings(t, app, tt)
	check(browser.Embedded, "Built-in browser")
	desktopExecute(t, core, contracts.ArchiveSession{ID: id, Enabled: true})
	tt.Advance(time.Second)
	if node, ok := tt.AccessByRole(ui.RoleRadio, "Automatic"); !ok || !node.Disabled ||
		!tt.HasText("This conversation cannot switch browsers") {
		t.Fatal("archiving the session did not disable selection while the dialog was open")
	}
	app.selectSession(other)
	tt.Advance(time.Second)
	if _, visible := tt.AccessByRole(ui.RoleDialog, "Agent browser"); visible || app.agentBrowser.open.Peek() {
		t.Fatal("dialog followed the user into a different conversation")
	}
}

func TestAgentBrowserChromeInvitation(t *testing.T) {
	app, core := openAgentBrowserConversations(t)
	id, other := app.state.Sessions[0].ID, app.state.Sessions[1].ID
	tt := ui.NewTester(app.View, 1100, 880)
	t.Cleanup(tt.Close)
	tt.SetClipboard("previous")
	const invite = "Generate and copy one-time code"
	if tt.HasExactText("Agent browser") {
		t.Fatal("conversation header still exposes browser configuration")
	}
	openBrowserSettings(t, app, tt)
	clickAgentBrowser(t, tt, "Personal Chrome")
	if original, ok := tt.AccessByRole(ui.RoleRadio, "Automatic"); !ok || !original.Checked {
		t.Fatal("previewing Chrome changed the selected browser")
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, "Revoke access"); ok {
		t.Fatal("unconnected Chrome offered a revoke button")
	}
	if tt.Clipboard() != "previous" || core.BrowserStatus(id).Pending {
		t.Fatal("previewing Chrome initiated an invitation")
	}
	tt.FailClipboard(errors.New("clipboard unavailable"))
	clickAgentBrowser(t, tt, invite)
	if tt.Clipboard() != "previous" || !tt.HasText("Copy failed.") || core.BrowserStatus(id).Selected != browser.Automatic {
		t.Fatal("clipboard failure left an invitation armed")
	}
	tt.FailClipboard(nil)
	clickAgentBrowser(t, tt, invite)
	status := core.BrowserStatus(id)
	if status.Selected != browser.Chrome || !status.Pending || !chromeInvitation.MatchString(tt.Clipboard()) ||
		!tt.HasText("Code copied.") || tt.HasText("Copy failed.") || !tt.HasText("Clear the clipboard") {
		t.Fatal("invitation did not enter the pending state")
	}
	if button, ok := tt.AccessByRole(ui.RoleButton, invite); !ok || !button.Disabled {
		t.Fatal("pending invitation allows a duplicate click")
	}
	if option, ok := tt.AccessByRole(ui.RoleRadio, "Personal Chrome"); !ok || !option.Checked {
		t.Fatal("pending invitation did not select the Chrome option")
	}
	if strings.Contains(strings.Join(tt.Texts(), " "), tt.Clipboard()) {
		t.Fatal("invitation appeared in the rendered UI")
	}
	if (composerSurfaceProps{onSend: app.send}).submit("message "+tt.Clipboard(), "") {
		t.Fatal("a one-time code was submitted without a clipboard command")
	}
	for _, item := range tt.AccessAll() {
		if strings.Contains(item.Name+item.Value+item.Description, tt.Clipboard()) {
			t.Fatal("invitation appeared in the accessibility tree")
		}
	}
	app.agentBrowser.installing.Set(true)
	tt.Frame()
	clickAgentBrowser(t, tt, "Cancel authorization")
	app.agentBrowser.installing.Set(false)
	if status := core.BrowserStatus(id); status.Selected != browser.Automatic || status.Pending || tt.HasText("Code copied.") {
		t.Fatal("cancel did not release the invitation and clear the pending instructions")
	}
	clickAgentBrowser(t, tt, invite)
	clickAgentBrowser(t, tt, "Close dialog")
	if !core.BrowserStatus(id).Pending {
		t.Fatal("closing the dialog revoked the code before the user could switch to Chrome")
	}
	app.selectSession(other)
	tt.Advance(300 * time.Millisecond)
	if core.BrowserStatus(other).Selected != browser.Automatic || core.BrowserStatus(id).Pending || tt.HasText("Code copied.") {
		t.Fatal("invitation survived a conversation change")
	}
	clickAgentBrowser(t, tt, "Message")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if app.draft != "" || !tt.HasText("Paste the one-time code in the Chrome extension only.") {
		t.Fatal("a Chrome invitation could be pasted into another conversation")
	}
	tt.SetClipboard("ordinary text")
	tt.Key(ui.Cmd, ui.KeyV)
	tt.Frame()
	if app.draft != "ordinary text" {
		t.Fatal("ordinary text paste stopped working")
	}
}

func TestAgentBrowserDiscardsLateInvitation(t *testing.T) {
	app, core := openAgentBrowserConversations(t)
	id, other := app.state.Sessions[0].ID, app.state.Sessions[1].ID
	tt := ui.NewTester(app.View, 1100, 850)
	t.Cleanup(tt.Close)
	tt.SetClipboard("previous")
	openBrowserSettings(t, app, tt)
	epoch := app.agentBrowser.epoch
	manager := app.startBrowserAction(browserInviting)
	if manager == nil || app.startBrowserAction(browserInviting) != nil {
		t.Fatal("concurrent invitations were not excluded")
	}
	code, err := manager.InviteChrome(id)
	if err != nil {
		t.Fatal("could not create an isolated invitation")
	}
	app.selectSession(other)
	tt.Advance(300 * time.Millisecond)
	openBrowserSettings(t, app, tt)
	app.copyChromeInvitation(manager, id, epoch, code)
	tt.Frame()
	if tt.Clipboard() != "previous" || core.BrowserStatus(id).Selected != browser.Automatic ||
		core.BrowserStatus(other).Selected != browser.Automatic || app.agentBrowser.failure.Peek() != "" ||
		tt.HasText("Code copied.") || app.agentBrowser.session != other {
		t.Fatal("a delayed invitation affected the new conversation or clipboard")
	}
	info := app.runtimeUI.connection
	info.ActiveURL = "https://127.0.0.1"
	app.setConnectionInfo(info)
	tt.Advance(300 * time.Millisecond)
	if _, ok := tt.AccessNamed("Agent browser"); ok || app.agentBrowser.open.Peek() {
		t.Fatal("switching to a remote device did not dismiss the local dialog and remove its entry")
	}
}

func TestAgentBrowserManagementWithoutConversation(t *testing.T) {
	if err := assets.RegisterFonts(); err != nil {
		t.Fatal(err)
	}
	options := storage.Options{Home: t.TempDir()}
	first, err := storage.Open(options)
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(options.Home, "data")
	if err := errors.Join(first.RequestDirectory(data), first.Close()); err != nil {
		t.Fatal(err)
	}
	store, err := storage.Open(options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if store.ConfigDirectory() != filepath.Join(options.Home, ".gcode") || store.Directory() != data {
		t.Fatal("expected separate configuration and data directories")
	}
	core, err := host.Open(host.Options{Storage: store})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = core.Close() })
	app, _ := settingsAppForCore(t, core)
	app.OpenRoute("settings/General")
	tt := ui.NewTester(app.View, 1200, 1260)
	t.Cleanup(tt.Close)
	clickAgentBrowser(t, tt, "Manage browsers")
	for _, name := range []string{"Automatic", "Built-in browser", "Isolated PinchTab", "Personal Chrome", "Generate and copy one-time code"} {
		if node, ok := tt.AccessNamed(name); !ok || !node.Disabled {
			t.Fatalf("%q is available without a conversation", name)
		}
	}
	if !tt.HasText("chrome://extensions") || !tt.HasText("Load unpacked") || !tt.HasText("Chrome or Chromium") {
		t.Fatal("missing setup steps")
	}
	path := filepath.Join(store.ConfigDirectory(), "chrome-extension", "manifest.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("extension was exported without a click")
	}
	if !core.BrowserStatus("").Installed {
		t.Setenv("GCODE_PINCHTAB", filepath.Join(t.TempDir(), "missing.exe"))
		clickAgentBrowser(t, tt, "Install PinchTab")
		if !tt.HasText("PinchTab installation failed.") || app.agentBrowser.installing.Peek() {
			t.Fatal("installation failure left the dialog busy or silent")
		}
	}
	clickAgentBrowser(t, tt, "Export extension and open folder")
	if _, err := os.Stat(path); err != nil || tt.HasText("PinchTab installation failed.") {
		t.Fatal("explicit export did not create the unpacked extension or clear old feedback")
	}
	if _, err := os.Stat(filepath.Join(data, "chrome-extension")); !os.IsNotExist(err) {
		t.Fatal("extension followed the data directory instead of the fixed configuration directory")
	}
}

func TestAgentBrowserLocalOnly(t *testing.T) {
	app, _ := openAgentBrowserConversations(t)
	app.state.Runtime = &contracts.RuntimeInfo{Remote: true}
	tt := ui.NewTester(app.View, 1200, 1260)
	t.Cleanup(tt.Close)
	if _, ok := tt.AccessNamed("Agent browser"); ok || app.localBrowserManager() != nil {
		t.Fatal("remote conversation exposed the host browser manager")
	}
	app.OpenRoute("settings/General")
	tt.Frame()
	if _, ok := tt.AccessNamed("Manage browsers"); ok {
		t.Fatal("remote settings exposed local installation")
	}
}

func TestAgentBrowserNarrowChinese(t *testing.T) {
	for _, mode := range []string{"light", "dark"} {
		t.Run(mode, func(t *testing.T) {
			app, core := openAgentBrowserConversations(t)
			app.state.Settings.Appearance.Mode = mode
			app.state.Settings.Appearance.ThemeID = "gcode-" + mode
			app.state.Settings.Appearance.FontSize = 17
			app.state.Settings.General.Language = i18n.Chinese
			tt := ui.NewTester(app.View, 420, 740)
			t.Cleanup(tt.Close)
			tt.SetLocale(i18n.Native(i18n.Chinese))
			tt.Frame()
			openBrowserSettings(t, app, tt)
			if app.palette.Dark != (mode == "dark") || app.theme.FontSize != 17 {
				t.Fatal("requested theme or font size was not applied")
			}
			captureTitlebarImage(t, "agent-browser-"+mode, tt)
			dialog, ok := tt.AccessByRole(ui.RoleDialog, "智能体浏览器")
			if !ok || dialog.Bounds.W > 380 || dialog.Bounds.H > 700 || !tt.HasText("同源") || !tt.HasText("2 分钟") || !tt.HasText("当前对话的模型") {
				t.Fatal("narrow dialog bounds or localized authorization instructions are incorrect")
			}
			for _, label := range []string{"自动", "内置浏览器", "隔离 PinchTab", "个人 Chrome", "导出并打开文件夹", "生成并复制一次性授权码"} {
				r, ok := tt.Find(label)
				if !ok || r.X < dialog.Bounds.X || r.X+r.W > dialog.Bounds.X+dialog.Bounds.W+1 {
					t.Fatalf("%s outside dialog: %+v in %+v", label, r, dialog.Bounds)
				}
			}
			clickAgentBrowser(t, tt, "个人 Chrome")
			if tt.Clipboard() != "" || core.BrowserStatus(app.sessionID).Selected != browser.Automatic {
				t.Fatal("Chrome preview issued a code without explicit confirmation")
			}
			clickAgentBrowser(t, tt, "生成并复制一次性授权码")
			if !core.BrowserStatus(app.sessionID).Pending || !tt.HasText("等待授权") {
				t.Fatal("narrow dialog could not start Chrome authorization")
			}
			tt.Scroll(dialog.Bounds.Center(), 0, 10000)
			tt.Frame()
			captureTitlebarImage(t, "agent-browser-pending-"+mode, tt)
			clickAgentBrowser(t, tt, "取消授权请求")
			if core.BrowserStatus(app.sessionID).Selected != browser.Automatic {
				t.Fatal("narrow dialog could not cancel Chrome authorization")
			}
		})
	}
}

func TestAgentBrowserInstalledAndAuthorizedDisplay(t *testing.T) {
	app, core := openAgentBrowserConversations(t)
	app.state.Settings.Appearance.Mode = "light"
	app.state.Settings.Appearance.ThemeID = "gcode-light"
	app.state.Settings.General.Language = i18n.Chinese
	for i := range app.state.Devices {
		app.state.Devices[i].Name = "This device"
	}
	tt := ui.NewTester(app.View, 1240, 800)
	t.Cleanup(tt.Close)
	tt.SetLocale(i18n.Native(i18n.Chinese))
	tt.Frame()
	captureTitlebarImage(t, "agent-browser-entry", tt)
	openBrowserSettings(t, app, tt)
	status := core.BrowserStatus(app.sessionID)
	status.Installed, status.NeedsChrome = true, true
	app.agentBrowser.status.Set(status)
	tt.Frame()
	const hint = "安装 Chrome 或 Chromium 后重启 GCode"
	pinch, ok := tt.AccessByRole(ui.RoleRadio, "隔离 PinchTab")
	if !ok || !pinch.Disabled || !tt.HasText(hint) || !tt.HasText("已安装 PinchTab "+status.Version) || tt.HasExactText("安装 PinchTab") {
		t.Fatal("installed PinchTab without Chrome did not show the prerequisite and version")
	}
	captureTitlebarImage(t, "agent-browser-requirements", tt)
	status.NeedsChrome = false
	status.Selected, status.Effective = browser.Isolated, browser.Isolated
	app.agentBrowser.status.Set(status)
	tt.Frame()
	if pinch, ok := tt.AccessByRole(ui.RoleRadio, "隔离 PinchTab"); !ok || pinch.Disabled || !pinch.Checked || tt.HasText(hint) || tt.HasText("需安装 Chrome") {
		t.Fatal("working PinchTab retained the missing-Chrome warning")
	}
	captureTitlebarImage(t, "agent-browser-installed", tt)
	clickAgentBrowser(t, tt, "个人 Chrome")
	if !tt.HasText("点下方按钮") || tt.Clipboard() != "" || app.agentBrowser.status.Peek().Selected != browser.Isolated {
		t.Fatal("Chrome preview did not preserve the previous choice and prompt for confirmation")
	}
	captureTitlebarImage(t, "agent-browser-prepare", tt)
	status.Selected, status.Effective = browser.Chrome, browser.Chrome
	status.ChromeOrigin = "http://127.0.0.1:8080"
	app.agentBrowser.status.Set(status)
	tt.Frame()
	if invite, ok := tt.AccessByRole(ui.RoleButton, "生成并复制一次性授权码"); !ok || !invite.Disabled || !tt.HasText("已授权 "+status.ChromeOrigin) {
		t.Fatal("active tab did not display the origin or disabled invitation")
	}
	if revoke, ok := tt.AccessByRole(ui.RoleButton, "撤销授权"); !ok || revoke.Disabled {
		t.Fatal("active authorization cannot be revoked")
	}
	if option, ok := tt.AccessByRole(ui.RoleRadio, "个人 Chrome"); !ok || !option.Checked {
		t.Fatal("authorized Chrome tab did not select the Chrome option")
	}
	captureTitlebarImage(t, "agent-browser-connected", tt)
	status.ChromeOrigin = ""
	app.agentBrowser.status.Set(status)
	tt.Frame()
	if !tt.HasText("Chrome 授权已失效") || tt.HasText("127.0.0.1") {
		t.Fatal("disconnected tab retained the old origin")
	}
}
