package desktop

import (
	"os"
	"strings"

	"gcode/internal/contracts"
	"gcode/internal/design"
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
	open       bool
	code, name string
	busy       bool
	err        string
}

func (a *App) runtimeDeviceSettings(c *ui.Context) {
	for _, device := range a.state.Devices {
		a.settingsCard(c, func() {
			a.settingsRow(c, device.Name, devicePlatform(device.Platform), func() { ui.Text(c, tr(c, "Online")).TextColor(a.palette.Muted) })
		})
	}
	if a.connections == nil {
		return
	}
	pairing := a.remoteConnectionSettings(c)
	a.connectionPairingDialog(c, pairing)
}

// remoteConnectionSettings 显示已保存的远程连接状态与两个操作入口。
// 配对需要宿主的一次性配对码，因此表单由模态弹窗承载（AGENTS.md §4），
// 页面只保留状态、按钮和“重启生效”的说明。
func (a *App) remoteConnectionSettings(c *ui.Context) *connectionPairingState {
	state, info := &a.runtimeUI, a.runtimeUI.connection
	// 配对通道由连接服务提供；未提供时入口禁用，页面不自建 HTTP 交换路径。
	_, canPair := a.connections.(devicePairing)
	address := info.ActiveURL
	if address == "" {
		address = info.URL
	}
	if address == "" {
		address = "Not connected"
	}
	enabled := "Disabled"
	if info.Enabled {
		enabled = "Enabled"
	}
	credentials := "Not connected"
	if info.HasToken {
		credentials = "Saved"
	}
	var pairing *connectionPairingState
	a.settingsCard(c, func() {
		owner := ui.Column(c.Key("remote-connection"))
		pairing = ui.Local(owner, "pairing", func() connectionPairingState {
			return connectionPairingState{name: localDeviceName()}
		})
		owner.Children(func() {
			a.settingsRow(c, "Remote host", address, func() {
				ui.Text(c, tr(c, enabled)).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
			})
			a.settingsRow(c, "Credentials", credentials, func() {
				if info.Pending {
					ui.Text(c, tr(c, "Pending")).FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted)
				}
			})
			line(c)
			ui.Row(c).FillWidth().Padding(12, 16).Gap(8).Children(func() {
				primaryButton(c.Key("connection-pair"), tr(c, "Pair this device")).
					Disabled(state.connectionSaving || !canPair || pairing.busy).
					OnClick(func() {
						// 打开时把地址草稿重置为已保存的地址，取消不会留下脏草稿。
						a.runtimeUI.remoteURL = info.URL
						pairing.open, pairing.code, pairing.err = true, "", ""
					})
				textButton(c.Key("connection-disconnect"), tr(c, "Disconnect")).
					Disabled(state.connectionSaving || !info.Enabled && info.ActiveURL == "").
					OnClick(func() { a.disconnectConnection() })
			})
			if info.Pending {
				ui.Text(c, tr(c, "Restart the desktop app to apply the connection change. Host tasks continue running.")).
					FontSize(design.TextSize(c, design.TextBase)).TextColor(a.palette.Muted).Margin(0, 16, 12, 16)
			}
		})
	})
	return pairing
}

// connectionPairingDialog 承载地址、配对码与设备名称。错误由宿主原样报出：
// 配对码无效或过期、限流、指纹不符和网络不可达都是用户要看到的真实原因。
func (a *App) connectionPairingDialog(c *ui.Context, pairing *connectionPairingState) {
	a.settingsEditorDialog(c, "connection-pairing-dialog", "Pair this device", &pairing.open, pairing.busy, 520, pairing.err, func() {
		controlTextInput(c.Key("pair-address"), &a.runtimeUI.remoteURL).
			Label(tr(c, "Remote host")).Placeholder("wss://relay.example:27656#host-id").AutoFocus()
		// 配对码在界面上按密码显示，避免落在截图与录屏证据里。
		controlTextInput(c.Key("pair-code"), &pairing.code).
			Label(tr(c, "Pairing code")).Placeholder(tr(c, "Enter the code the host prints")).Password()
		controlTextInput(c.Key("pair-device-name"), &pairing.name).Label(tr(c, "Device name"))
		ui.Text(c, tr(c, "The host shows the pairing code in its console or writes it to the pairing-code file beside its configuration. It works once and expires after 10 minutes.")).
			FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(a.palette.Muted)
		ui.Text(c, tr(c, "Only the first device pairs with --pair. Later devices are approved by an admin device.")).
			FontSize(design.TextSize(c, design.TextBase)).LineHeight(1.5).TextColor(a.palette.Muted)
	}, func() {
		ui.Row(c).FillWidth().Justify(ui.End).Gap(8).Children(func() {
			textButton(c.Key("connection-pair-cancel"), tr(c, "Cancel")).Disabled(pairing.busy).OnClick(func() {
				pairing.open, pairing.code, pairing.err = false, "", ""
			})
			primaryButton(c.Key("connection-pair-submit"), tr(c, "Pair this device")).Disabled(pairing.busy).OnClick(func() {
				a.pairConnectionDevice(c, pairing)
			})
		})
	})
}

func (a *App) pairConnectionDevice(c *ui.Context, pairing *connectionPairingState) {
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
	if address == "" {
		pairing.err = tr(c, "Enter the host address.")
		return
	}
	if len(code) != pairingCodeLength {
		pairing.err = tr(c, "Enter the 8-character pairing code.")
		return
	}
	pairing.busy, pairing.err = true, ""
	ctx := a.ctx
	a.backgroundTask(func() func() {
		info, err := pairer.PairDevice(ctx, contracts.PairDeviceInput{Address: address, PairingCode: code, DeviceName: name})
		return func() {
			pairing.busy = false
			if err != nil {
				pairing.err = err.Error()
				return
			}
			pairing.open, pairing.code, pairing.err = false, "", ""
			a.runtimeUI.connection = info
			a.runtimeUI.remoteURL = info.URL
			a.notification(toastSuccess, a.t("Connection successful"))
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
