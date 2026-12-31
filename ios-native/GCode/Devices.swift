import SwiftUI
import UserNotifications

@MainActor
final class Devices: NSObject, ObservableObject, UNUserNotificationCenterDelegate {
    @Published private(set) var hosts: [Connection] = []
    @Published private(set) var selection = ComputerSelection(computer: nil)
    var active: UUID? { selection.computer }
    @Published var invitation: String?
    @Published var switching = false
    @Published var banner: DeviceNotice?
    @Published var tab = MobileTab.chats
    var pairing: UUID?
    var background = false
    private var pendingTap: String?
    private let defaults = UserDefaults.standard
    private let center = UNUserNotificationCenter.current()

    override init() {
        super.init()
        center.delegate = self
        for raw in defaults.stringArray(forKey: "computers") ?? [] {
            guard let id = UUID(uuidString: raw) else { continue }
            let host = Connection(id: id, name: defaults.string(forKey: "name." + raw) ?? "电脑", devices: self)
            hosts.append(host)
            if let saved = Keychain.get(host.key) {
                host.connect("", "", "", saved: saved)
            } else { host.problem = "无法读取配对凭据，请解锁后重试。" }
        }
        let saved = hosts.first { $0.id.uuidString == defaults.string(forKey: "activeComputer") }
        selection = ComputerSelection(computer: saved?.id ?? hosts.first?.id)
        if hosts.isEmpty { add() }
    }

    func select(_ host: Connection) {
        if active != host.id {
            UIApplication.shared.sendAction(#selector(UIResponder.resignFirstResponder), to: nil, from: nil, for: nil)
        }
        switching = false
        selection = ComputerSelection(computer: host.id)
        if host.id != pairing { defaults.set(host.id.uuidString, forKey: "activeComputer") }
    }

    func add() {
        if let existing = hosts.first(where: { $0.id == pairing }) { select(existing); return }
        let id = UUID()
        let host = Connection(id: id, name: "电脑 " + String(id.uuidString.prefix(4)), devices: self)
        pairing = id
        hosts.append(host)
        select(host)
    }

    func paired(_ host: Connection) {
        guard pairing == host.id else { return }
        pairing = nil
        save()
        if active == host.id { select(host) }
    }

    func save() {
        let saved = hosts.filter { $0.id != pairing }
        defaults.set(saved.map { $0.id.uuidString }, forKey: "computers")
        for host in saved { defaults.set(host.name, forKey: "name." + host.id.uuidString) }
    }

    func remove(_ host: Connection) {
        guard !host.busy else { return }
        if banner?.host === host { banner = nil }
        clear(host.alerts.seen.map { host.key + ":" + $0 })
        if pendingTap?.hasPrefix(host.key + ":") == true { pendingTap = nil }
        defaults.removeObject(forKey: host.key + ".pending")
        host.forget()
        defaults.removeObject(forKey: "name." + host.id.uuidString)
        hosts.removeAll { $0 === host }
        if pairing == host.id { pairing = nil }
        save()
        if hosts.isEmpty { add() }
        else if active == host.id, let next = hosts.first { select(next) }
    }

    private func clear(_ ids: [String]) {
        center.removeDeliveredNotifications(withIdentifiers: ids)
        center.removePendingNotificationRequests(withIdentifiers: ids)
    }

    func receive(_ snapshot: [HostAlert], on host: Connection) {
        let prior = host.alerts.items
        let seen = host.alerts.seen
        let fresh = host.alerts.update(snapshot)
        if seen != host.alerts.seen || defaults.object(forKey: host.key + ".receipts") == nil {
            defaults.set(host.alerts.seen, forKey: host.key + ".receipts")
        }
        let previous = Set(defaults.stringArray(forKey: host.key + ".pending") ?? [])
        let pending = Set(snapshot.filter(\.Pending).map(\.id))
        if previous != pending { defaults.set(pending.sorted(), forKey: host.key + ".pending") }
        let removed = previous.subtracting(pending).map { host.key + ":" + $0 }
        if !removed.isEmpty {
            clear(removed)
            if let banner, removed.contains(banner.id) { self.banner = nil }
        }
        if prior != host.alerts.items { host.objectWillChange.send() }
        if let pendingTap, pendingTap.hasPrefix(host.key + ":") {
            self.pendingTap = nil
            host.route = snapshot.first { DeviceNotice(host: host, alert: $0).id == pendingTap }
        }
        for alert in fresh.sorted(by: HostAlert.prioritized).reversed() {
            guard !defaults.bool(forKey: "mute." + alert.Kind) else { continue }
            let notice = DeviceNotice(host: host, alert: alert)
            if !background {
                if active == host.id, !alert.SessionID.isEmpty, host.visibleSession == alert.SessionID { continue }
                if !defaults.bool(forKey: "mute.foreground"), alert.Pending || banner?.alert.Pending != true {
                    banner = notice
                }
            } else if defaults.bool(forKey: "notify.background") {
                let content = UNMutableNotificationContent()
                content.title = notice.title
                if defaults.bool(forKey: "notify.preview") { content.body = alert.Title }
                if !defaults.bool(forKey: "mute.sound") { content.sound = .default }
                center.add(UNNotificationRequest(identifier: notice.id, content: content, trigger: nil), withCompletionHandler: nil)
            }
        }
    }

    func open(_ id: String) {
        guard let host = hosts.first(where: { id.hasPrefix($0.key + ":") }) else { return }
        select(host)
        banner = nil
        pendingTap = id
        guard let alert = (host.alerts.items + (host.current?.Alerts ?? [])).first(where: {
            DeviceNotice(host: host, alert: $0).id == id
        }) else { return }
        pendingTap = nil
        host.route = alert
        clear([id])
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        guard response.actionIdentifier == UNNotificationDefaultActionIdentifier else { return }
        await open(response.notification.request.identifier)
    }
}

struct DeviceNotice: Identifiable {
    let host: Connection
    let alert: HostAlert
    var id: String { "device." + host.id.uuidString + ":" + alert.id }
    @MainActor var title: String { host.name + " · " + HostAlert.label(alert.Kind) }
}

struct DeviceRoot: View {
    @EnvironmentObject private var devices: Devices
    @Environment(\.scenePhase) private var phase

    var body: some View {
        ZStack {
            ForEach(devices.hosts) { host in
                let active = devices.active == host.id
                HostView(host: host, tab: $devices.tab)
                    .opacity(active ? 1 : 0)
                    .allowsHitTesting(active)
                    .accessibilityHidden(!active)
            }
        }
        .overlay(alignment: .top) {
            if let notice = devices.banner {
                HStack {
                    Button { devices.open(notice.id) } label: {
                        VStack(alignment: .leading) {
                            Text(notice.title).font(.headline)
                            Text(notice.alert.Title).lineLimit(2)
                        }.frame(maxWidth: .infinity, alignment: .leading)
                    }
                    Button("关闭", systemImage: "xmark.circle") { devices.banner = nil }.labelStyle(.iconOnly)
                }.padding().background(.regularMaterial)
                .task(id: notice.id) {
                    try? await Task.sleep(for: .seconds(5))
                    if !Task.isCancelled, devices.banner?.id == notice.id { devices.banner = nil }
                }
            }
        }
        .sheet(isPresented: $devices.switching) { DeviceList() }
        .onChange(of: phase, initial: true) { _, phase in devices.background = phase == .background }
        .onOpenURL { url in
            guard url.scheme == "gcode", url.host == "connect" else { return }
            devices.add()
            devices.invitation = url.absoluteString
        }
    }
}

struct ReconnectButton: View {
    @ObservedObject var host: Connection

    var body: some View {
        Button(action: host.reconnect) {
            Image(systemName: "wifi.slash")
        }
        .buttonStyle(ComposerPressStyle())
        .accessibilityLabel("已离线，重新连接")
    }
}

struct HostProblem: ViewModifier {
    @ObservedObject var host: Connection
    let active: Bool

    func body(content: Content) -> some View {
        content.alert(host.online ? "操作失败" : "连接中断", isPresented: Binding(
            get: { active && !host.problem.isEmpty },
            set: { if active && !$0 { host.problem = "" } }
        )) {
            if !host.online { Button("重新连接", action: host.reconnect) }
            Button("好", role: .cancel) {}
        } message: {
            Text(verbatim: host.problem)
        }
    }
}

struct DeviceBar: View {
    @ObservedObject var host: Connection
    @EnvironmentObject private var devices: Devices
    var body: some View {
        let retry = host.client != nil && !host.online
        HStack(spacing: 0) {
            if retry { ReconnectButton(host: host) }
            Button { devices.switching = true } label: {
                HStack(spacing: 0) {
                    if !retry {
                        Image(systemName: host.online ? "desktopcomputer" : "wifi.slash")
                            .frame(minWidth: 44, minHeight: 44)
                            .accessibilityLabel(host.online ? "在线" : "离线")
                    }
                    Text(devices.pairing == host.id ? "添加电脑" : host.name).lineLimit(1)
                    Image(systemName: "chevron.up.chevron.down").padding(.leading, 6).accessibilityHidden(true)
                }.frame(minWidth: 44, minHeight: 44)
            }.accessibilityHint("切换电脑")
        }
    }
}

private struct DeviceList: View {
    @EnvironmentObject private var devices: Devices
    var body: some View {
        NavigationStack {
            List {
                ForEach(devices.hosts) { host in DeviceRow(host: host) }
                if devices.pairing == nil {
                    Button("添加电脑", systemImage: "plus") { devices.add() }
                }
                NavigationLink { NotificationSettings() } label: { Label("通知", systemImage: "bell") }
            }.navigationTitle("切换电脑")
            .toolbar { Button("完成") { devices.switching = false } }
        }
    }
}

private struct DeviceRow: View {
    @ObservedObject var host: Connection
    @EnvironmentObject private var devices: Devices
    @State private var name = ""
    @State private var editing = false
    @State private var removing = false
    var body: some View {
        Section {
            HStack {
                Button { devices.select(host) } label: {
                    HStack {
                        Image(systemName: host.online ? "desktopcomputer" : "wifi.slash")
                            .accessibilityLabel(host.online ? "在线" : "离线")
                        Text(devices.pairing == host.id ? "添加电脑" : host.name)
                        Spacer()
                        if devices.active == host.id { Image(systemName: "checkmark").accessibilityLabel("当前电脑") }
                    }
                }.buttonStyle(.borderless)
                Menu {
                    Button("重命名") { name = host.name; editing = true }
                    Button("移除", role: .destructive) { removing = true }
                } label: { Label("管理", systemImage: "ellipsis.circle").labelStyle(.iconOnly) }.disabled(host.busy)
            }
            ForEach(host.alerts.items.filter(\.Pending)) { alert in notice(alert) }
            let history = host.alerts.items.filter { !$0.Pending }
            if !history.isEmpty {
                DisclosureGroup("最近动态") {
                    ForEach(history) { alert in notice(alert) }
                }
            }
        }
        .alert("重命名电脑", isPresented: $editing) {
            TextField("名称", text: $name)
            Button("保存") { host.name = name.trimmingCharacters(in: .whitespacesAndNewlines); devices.save() }
                .disabled(name.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            Button("取消", role: .cancel) {}
        }
        .confirmationDialog("从本机移除「\(host.name)」？", isPresented: $removing, titleVisibility: .visible) {
            Button("移除", role: .destructive) { devices.remove(host) }
        }
    }

    private func notice(_ alert: HostAlert) -> some View {
        Button { devices.open(DeviceNotice(host: host, alert: alert).id) } label: {
            let kind = HostAlert.label(alert.Kind)
            Label(alert.Title.isEmpty ? kind : kind + " · " + alert.Title,
                  systemImage: alert.Pending ? "bell.badge" : "bell")
        }
        .accessibilityValue(alert.Pending ? "待处理" : "最近动态")
    }
}
