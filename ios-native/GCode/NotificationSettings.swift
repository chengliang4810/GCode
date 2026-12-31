import SwiftUI
import UserNotifications

struct NotificationSettings: View {
    @Environment(\.scenePhase) private var phase
    @AppStorage("mute.foreground") private var quiet = false
    @AppStorage("notify.background") private var background = false
    @AppStorage("mute.sound") private var silent = false
    @AppStorage("notify.preview") private var preview = false
    @State private var blocked = false
    @State private var requesting = false
    @State private var failure = false

    var body: some View {
        Form {
            Section {
                Toggle("应用内提示", isOn: Binding(get: { !quiet }, set: { quiet = !$0 }))
                Toggle("后台本地通知", isOn: Binding(get: { background }, set: setBackground))
                    .disabled(requesting)
                if blocked {
                    Button("前往系统设置允许通知") {
                        if let url = URL(string: UIApplication.openNotificationSettingsURLString) {
                            UIApplication.shared.open(url)
                        }
                    }
                }
                if background {
                    Toggle("声音", isOn: Binding(get: { !silent }, set: { silent = !$0 }))
                    Toggle("显示任务标题", isOn: $preview)
                }
            } footer: {
                Text("仅在应用仍能接收宿主事件时发送本地通知。系统挂起或退出应用后无法实时提醒。")
            }
            Section("事件") {
                ForEach(HostAlert.kinds, id: \.self) { kind in
                    EventToggle(kind: kind)
                }
            }
        }
        .navigationTitle("通知")
        .task(id: phase) {
            guard phase == .active else { return }
            let settings = await UNUserNotificationCenter.current().notificationSettings()
            blocked = settings.authorizationStatus == .denied
            if blocked { background = false }
        }
        .alert("无法获取通知权限", isPresented: $failure) { Button("好") {} }
    }

    private func setBackground(_ enabled: Bool) {
        guard enabled else { background = false; return }
        requesting = true
        Task {
            defer { requesting = false }
            do {
                background = try await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound])
                blocked = !background
            } catch { failure = true }
        }
    }
}

private struct EventToggle: View {
    let kind: String
    @AppStorage private var muted: Bool
    init(kind: String) {
        self.kind = kind
        _muted = AppStorage(wrappedValue: false, "mute." + kind)
    }

    var body: some View {
        Toggle(HostAlert.label(kind), isOn: Binding(get: { !muted }, set: { muted = !$0 }))
    }
}
