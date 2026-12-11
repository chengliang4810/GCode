package desktop

import (
	"os"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
	"gcode/internal/designsystem"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// pairingCodeLength 是宿主签发的一次性配对码长度。码的字母表、有效期与限流
// 都由宿主判定，桌面只拒绝明显不可能的输入，不复制宿主的校验规则。
const pairingCodeLength = 8

// devicePairing 是配对交换的强类型命令通道。桌面只说“地址 + 配对码 + 设备名称”，
// 由连接服务完成与宿主的交换并把设备令牌写进 connection.json：令牌不进 UI 状态，
// 也不经过日志或错误文案。契约定义在 internal/contracts，实现方无需导入 desktop。
type devicePairing = contracts.DevicePairing

// connectionPairingState 是配对弹窗的草稿。草稿归 UI 所有，只有宿主接受配对后
// 才改动保存的连接；配对码在提交成功、关闭或配对失败重试之外不会留存。
type connectionPairingState struct {
	relayPassword             string
	inviteAddress, inviteName string
	open                      bool
	code, name                string
	busy                      bool
	err                       string
}

func (a *App) runtimeDeviceSettings() {
	// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	for _, device := range a.state.Devices {
		if device.Current {
			continue
		}
		a.settingsCard(func() {
			a.settingsRow(device.Name, devicePlatform(device.Platform), func() {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Online")).Style(s.TextColor(a.palette.Muted))
			})
		})
	}
	if a.connections == nil {
		return
	}
	pairing := a.remoteConnectionSettings()
	a.connectionPairingDialog(pairing)
}

// remoteConnectionSettings 显示已保存的远程连接状态与两个操作入口。
// 配对需要宿主的一次性配对码，因此表单由模态弹窗承载（AGENTS.md §4），
// 页面只保留状态、按钮和“重启生效”的说明。
func (a *App) remoteConnectionSettings() *connectionPairingState {
	state, info := &a.runtimeUI, a.runtimeUI.connection
	// 配对通道由连接服务提供；未提供时入口禁用，页面不自建 HTTP 交换路径。
	_, canPair := a.connections.(devicePairing)
	address := info.ActiveURL
	if address == "" {
		address = info.URL
	}
	sectionTitle("Connect to a remote host")
	var pairing *connectionPairingState
	a.settingsCard(func() {
		owner := ui.Column().Key("remote-connection")
		// TODO(mygo 1.0): ui.Local is gone: make the state in the component with ui.NewSignal, and clean up with ui.OnCleanup
		pairing = ui.Local(owner, "pairing", func() connectionPairingState {
			return connectionPairingState{name: localDeviceName()}
		})
		owner.Children(func() {
			if address != "" {
				status := "Not connected"
				if info.Pending {
					status = "Pending"
				} else if info.ActiveURL != "" {
					status = "Connected"
				}
				a.settingsRow(status, address, func() {})
				line()
			}
			ui.Row().Style(s.Width(s.Fill), s.Padding(12, 16), s.Gap(8)).Children(func() {
				// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
				primaryButton(tr("Connect device")).
					Disabled(state.connectionSaving || !canPair || pairing.busy).
					OnClick(func() {
						// 每次打开都用当前连接信息和本机名称初始化草稿。
						a.runtimeUI.remoteURL = info.URL
						pairing.open, pairing.code, pairing.err = true, "", ""
						pairing.name, pairing.inviteName = localDeviceName(), ""
					})
				if info.Enabled || info.ActiveURL != "" {
					// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
					textButton(tr("Disconnect")).
						Disabled(state.connectionSaving || !info.Enabled && info.ActiveURL == "").
						OnClick(func() {
							if a.switchDevice != nil {
								a.requestDeviceSwitch("")
							} else {
								a.disconnectConnection()
							}
						})
				}
			})
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if info.Pending && a.switchDevice == nil {
				// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(tr("Restart the desktop app to apply the connection change. Host tasks continue running.")).
					Style(s.FontSize(design.TextSize(design.TextBase)), s.TextColor(a.palette.Muted), s.Margin(0, 16, 12, 16))
			}
		})
	})
	if a.switchDevice != nil && (info.ActiveURL != "" || len(info.Devices) > 0) {
		a.pairedConnectionSettings()
	}
	return pairing
}

func (a *App) pairedConnectionSettings() {
	info := a.runtimeUI.connection
	sectionTitle("Paired devices")
	a.settingsCard(func() {
		a.settingsRow("This device", "", func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Open device")).
				Disabled(info.ActiveURL == "" || a.runtimeUI.connectionSaving).
				OnClick(func() { a.requestDeviceSwitch("") })
		})
		for _, device := range info.Devices {
			name := device.Name
			if name == "" {
				name = device.URL
			}
			a.settingsRow(name, device.URL, func() {
				// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
				textButton(tr("Open device")).
					Disabled(info.ActiveURL == device.URL || a.runtimeUI.connectionSaving).
					OnClick(func() { a.requestDeviceSwitch(device.URL) })
			})
		}
	})
}

func (a *App) requestDeviceSwitch(address string) {
	if a.runtimeUI.connectionSaving || a.switchDevice == nil {
		return
	}
	a.runtimeUI.connectionSaving = true
	a.switchDevice(address, func(err error) {
		a.runtimeUI.connectionSaving = false
		if err != nil {
			a.errorText = err.Error()
		}
	})
}

// connectionPairingDialog 承载地址、配对码与设备名称。错误由宿主原样报出：
// 配对码无效或过期、限流、指纹不符和网络不可达都是用户要看到的真实原因。
func (a *App) connectionPairingDialog(pairing *connectionPairingState) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Services is gone: take c := ui.Current() before a goroutine starts and change signals in c.Post
	clipboard := c.Services()
	a.settingsEditorDialog("connection-pairing-dialog", "Connect to another device", &pairing.open, pairing.busy, 520, pairing.err, func() {
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		designsystem.TextInput(c.Key("pair-address"), &a.runtimeUI.remoteURL).
			Label(tr("Device address")).AutoFocus()
		// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
		textButton(tr("Paste pairing link")).Disabled(pairing.busy).OnClick(func() {
			link, ok := contracts.ParseConnectLink(strings.TrimSpace(clipboard.ReadClipboard()))
			if !ok {
				pairing.err = tr("Copy a GCode pairing link first.")
				return
			}
			target, err := contracts.ParseTarget(link.Host)
			if err != nil {
				pairing.err = err.Error()
				return
			}
			a.runtimeUI.remoteURL = target.Raw
			pairing.code, pairing.relayPassword, pairing.err = link.Code, "", ""
			pairing.inviteAddress, pairing.inviteName = target.Raw, link.Name
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if pairing.inviteName != "" && strings.TrimSpace(a.runtimeUI.remoteURL) == pairing.inviteAddress {
			ui.Text(pairing.inviteName)
		}
		// 配对码在界面上按密码显示，避免落在截图与录屏证据里。
		designsystem.TextInput(c.Key("pair-code"), &pairing.code).
			Label(tr("Pairing code")).Password()
		designsystem.TextInput(c.Key("pair-relay-password"), &pairing.relayPassword).Label(tr("Relay password (optional)")).Password()
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if strings.HasPrefix(a.runtimeUI.remoteURL, "wss://") {
			// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(tr("For an already paired device, leave the pairing code empty to update the relay password.")).Style(s.TextColor(a.palette.Muted))
		}
		designsystem.TextInput(c.Key("pair-device-name"), &pairing.name).Label(tr("Device name"))
		// TODO(mygo 1.0): .TextColor(a.palette.Muted) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(tr("On the other device, open its sharing window or run gcode-server pair to get a new invitation.")).
			Style(s.FontSize(design.TextSize(design.TextBase)), s.LineHeight(1.5), s.TextColor(a.palette.Muted))
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
			// TODO(mygo 1.0): textButton no longer takes a context: give the key to the element it makes with .Key
			textButton(tr("Cancel")).Disabled(pairing.busy).OnClick(func() {
				pairing.open, pairing.code, pairing.err, pairing.relayPassword = false, "", "", ""
			})
			// TODO(mygo 1.0): primaryButton no longer takes a context: give the key to the element it makes with .Key
			primaryButton(tr("Connect")).Disabled(pairing.busy).OnClick(func() {
				a.pairConnectionDevice(pairing)
			})
		})
	})
}

func (a *App) pairConnectionDevice(pairing *connectionPairingState) {
	if a.connections == nil || pairing.busy {
		return
	}
	pairer, ok := a.connections.(devicePairing)
	if !ok {
		return
	}
	address := strings.TrimSpace(a.runtimeUI.remoteURL)
	code := strings.TrimSpace(pairing.code)
	name := strings.TrimSpace(pairing.name)
	password := pairing.relayPassword
	if address == "" {
		pairing.err = tr("Enter the device address.")
		return
	}
	updatingPassword := code == "" && password != "" && strings.HasPrefix(address, "wss://")
	if len(code) != pairingCodeLength && !updatingPassword {
		pairing.err = tr("Enter the 8-character pairing code.")
		return
	}
	pairing.busy, pairing.err = true, ""
	ctx := a.ctx
	a.backgroundTask(func() func() {
		info, err := pairer.PairDevice(ctx, contracts.PairDeviceInput{Address: address, PairingCode: code, DeviceName: name, RelayPassword: password})
		return func() {
			pairing.busy = false
			if err != nil {
				pairing.err = err.Error()
				return
			}
			pairing.open, pairing.code, pairing.err, pairing.relayPassword = false, "", "", ""
			a.runtimeUI.connection = info
			a.runtimeUI.remoteURL = info.URL
			if a.switchDevice != nil {
				a.requestDeviceSwitch(info.URL)
			} else {
				a.notification(toastSuccess, a.t("Connection successful"))
			}
		}
	})
}

// disconnectConnection 停用已保存的远程连接。地址与设备令牌保留在
// connection.json；再次连接要重新配对（静态共享令牌已取消）。
func (a *App) disconnectConnection() {
	if a.connections == nil || a.runtimeUI.connectionSaving {
		return
	}
	input := contracts.ConnectionInput{URL: a.runtimeUI.connection.URL, Enabled: false, PreserveToken: true}
	service, ctx := a.connections, a.ctx
	a.runtimeUI.connectionSaving = true
	a.backgroundTask(func() func() {
		err := service.ConfigureConnection(ctx, input)
		info, infoErr := service.ConnectionInfo(ctx)
		return func() {
			a.runtimeUI.connectionSaving = false
			if err != nil {
				a.errorText = err.Error()
				return
			}
			if infoErr != nil {
				a.errorText = infoErr.Error()
				return
			}
			a.runtimeUI.connection = info
		}
	})
}

// localDeviceName 是本机在宿主设备列表里的默认名称。
func localDeviceName() string {
	name, err := os.Hostname()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(name)
}
