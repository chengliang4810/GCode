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
	address, code, name, relayPassword *ui.Signal[string]
	inviteAddress, inviteName          *ui.Signal[string]
	visible, busy                      *ui.Signal[bool]
	failure                            *ui.Signal[string]
}

func newConnectionPairing() *connectionPairingState {
	return &connectionPairingState{
		address: ui.NewSignal(""), code: ui.NewSignal(""), name: ui.NewSignal(""), relayPassword: ui.NewSignal(""),
		inviteAddress: ui.NewSignal(""), inviteName: ui.NewSignal(""),
		visible: ui.NewSignal(false), busy: ui.NewSignal(false), failure: ui.NewSignal(""),
	}
}

func (p *connectionPairingState) clearSecrets() {
	p.code.Set("")
	p.relayPassword.Set("")
}

func (a *App) connectionUpdates() *ui.Signal[uint64] {
	if a.connectionRevision == nil {
		a.connectionRevision = ui.NewSignal(uint64(0))
	}
	return a.connectionRevision
}

func (a *App) refreshConnectionView() {
	if revision := a.connectionRevision; revision != nil {
		revision.Update(func(value uint64) uint64 { return value + 1 })
	}
}

func (a *App) setConnectionInfo(info contracts.ConnectionInfo) {
	a.runtimeUI.connection = info
	a.refreshConnectionView()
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
	sectionTitle("Connect to a remote host")
	pairing := newConnectionPairing()
	ui.DynamicOn(a.connectionUpdates().Get, func(uint64) { a.remoteConnectionSettingsBody(pairing) })
	return pairing
}

func (a *App) remoteConnectionSettingsBody(pairing *connectionPairingState) {
	state, info := &a.runtimeUI, a.runtimeUI.connection
	// 配对通道由连接服务提供；未提供时入口禁用，页面不自建 HTTP 交换路径。
	_, canPair := a.connections.(devicePairing)
	address := info.ActiveURL
	if address == "" {
		address = info.URL
	}
	a.settingsCard(func() {
		owner := ui.Column().Key("remote-connection")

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
					Disabled(func() bool { return state.connectionSaving || !canPair || pairing.busy.Get() }).
					OnClick(func() {
						// 每次打开都用当前连接信息和本机名称初始化草稿。
						a.runtimeUI.remoteURL = state.connection.URL
						pairing.address.Set(state.connection.URL)
						pairing.clearSecrets()
						pairing.failure.Set("")
						pairing.name.Set(localDeviceName())
						pairing.inviteName.Set("")
						pairing.inviteAddress.Set("")
						pairing.visible.Set(true)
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
			a.setError(err.Error())
		}
	})
}

// connectionPairingDialog 承载地址、配对码与设备名称。错误由宿主原样报出：
// 配对码无效或过期、限流、指纹不符和网络不可达都是用户要看到的真实原因。
func (a *App) connectionPairingDialog(pairing *connectionPairingState) {
	clipboard := ui.Current().Clipboard()
	ui.Watch(pairing.visible.Get, func(open, _ bool) {
		if !open {
			if pairing.busy.Peek() {
				pairing.visible.Set(true)
				return
			}
			pairing.clearSecrets()
		}
	})
	a.drawSettingsDialogContent("connection-pairing-dialog", func() string { return tr("Connect to another device") },
		pairing.visible, 520, pairing.busy.Get, pairing.failure.Get, func() {
			ui.Column().Style(s.Width(s.Fill), s.Gap(12)).Disabled(pairing.busy.Get).Children(func() {
				address := designsystem.TextInputSignal(pairing.address).OnChange(func() {
					a.runtimeUI.remoteURL = pairing.address.Peek()
				})
				address.Element.Key("pair-address").Label(tr("Device address")).AutoFocus()
				textButton(tr("Paste pairing link")).OnClick(func() {
					link, ok := contracts.ParseConnectLink(strings.TrimSpace(clipboard.Text()))
					if !ok {
						pairing.failure.Set(tr("Copy a GCode pairing link first."))
						return
					}
					target, err := contracts.ParseTarget(link.Host)
					if err != nil {
						pairing.failure.Set(err.Error())
						return
					}
					a.runtimeUI.remoteURL = target.Raw
					pairing.address.Set(target.Raw)
					pairing.code.Set(link.Code)
					pairing.relayPassword.Set("")
					pairing.failure.Set("")
					pairing.inviteAddress.Set(target.Raw)
					pairing.inviteName.Set(link.Name)
				})
				ui.Show(func() bool {
					return pairing.inviteName.Get() != "" && strings.TrimSpace(pairing.address.Get()) == pairing.inviteAddress.Get()
				}, func() { ui.Text(pairing.inviteName.Get) })
				// 配对码在界面上按密码显示，避免落在截图与录屏证据里。
				code := designsystem.TextInputSignal(pairing.code).Password(true)
				code.Element.Key("pair-code").Label(tr("Pairing code"))
				password := designsystem.TextInputSignal(pairing.relayPassword).Password(true)
				password.Element.Key("pair-relay-password").Label(tr("Relay password (optional)"))
				ui.Show(func() bool { return strings.HasPrefix(strings.TrimSpace(pairing.address.Get()), "wss://") }, func() {
					ui.Text(tr("For an already paired device, leave the pairing code empty to update the relay password.")).Style(s.TextColor(a.palette.Muted))
				})
				name := designsystem.TextInputSignal(pairing.name)
				name.Element.Key("pair-device-name").Label(tr("Device name"))
				ui.Text(tr("On the other device, open its sharing window or run gcode-server pair to get a new invitation.")).
					Style(s.FontSize(design.TextSize(design.TextBase)), s.LineHeight(1.5), s.TextColor(a.palette.Muted))
			})
		}, func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.End), s.Gap(8)).Children(func() {
				textButton(tr("Cancel")).Disabled(pairing.busy.Get).OnClick(func() { pairing.visible.Set(false) })
				primaryButton(tr("Connect")).Disabled(pairing.busy.Get).OnClick(func() { a.pairConnectionDevice(pairing) })
			})
		})
}

func (a *App) pairConnectionDevice(pairing *connectionPairingState) {
	if a.connections == nil || pairing.busy.Peek() {
		return
	}
	pairer, ok := a.connections.(devicePairing)
	if !ok {
		return
	}
	address := strings.TrimSpace(pairing.address.Peek())
	code := strings.TrimSpace(pairing.code.Peek())
	name := strings.TrimSpace(pairing.name.Peek())
	password := pairing.relayPassword.Peek()
	if address == "" {
		pairing.failure.Set(tr("Enter the device address."))
		return
	}
	updatingPassword := code == "" && password != "" && strings.HasPrefix(address, "wss://")
	if len(code) != pairingCodeLength && !updatingPassword {
		pairing.failure.Set(tr("Enter the 8-character pairing code."))
		return
	}
	pairing.busy.Set(true)
	pairing.failure.Set("")
	ctx := a.ctx
	a.backgroundTask(func() func() {
		info, err := pairer.PairDevice(ctx, contracts.PairDeviceInput{Address: address, PairingCode: code, DeviceName: name, RelayPassword: password})
		return func() {
			pairing.busy.Set(false)
			if err != nil {
				pairing.failure.Set(err.Error())
				return
			}
			pairing.clearSecrets()
			pairing.visible.Set(false)
			a.setConnectionInfo(info)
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
				a.setError(err.Error())
				return
			}
			if infoErr != nil {
				a.setError(infoErr.Error())
				return
			}
			a.setConnectionInfo(info)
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
