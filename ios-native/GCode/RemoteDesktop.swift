import Combine
import SwiftUI
import UIKit
import Hostkit

struct RemoteDesktop: View {
    let client: HostkitClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @State private var grant = ""
    @State private var image: UIImage?
    @State private var failure = ""
    @State private var inputError = ""
    @State private var pointer = true
    @State private var mode = ScreenScaleMode.fit
    @State private var pad = HostkitScreenPad()
    @State private var reset = 0
    @State private var attempt = 0
    @State private var settings = false
    @State private var keyboard = false
    @State private var collapsed = false

    var body: some View {
        Group {
            if let image, phase == .active {
                VStack(spacing: 0) {
                    GeometryReader { view in
                        let room = view.size
                        let extra = room.height - room.width * image.size.height / image.size.width
                        let showPad = pointer && !collapsed && !keyboard && mode == .fit && extra >= 200
                        let height = showPad ? min(extra - 24, room.height * 0.48) : 0
                        DesktopCanvas(image: image, pad: pad, mode: mode, pointer: pointer,
                                      reset: reset, padHeight: height, flush: flush)
                            .accessibilityLabel(pointer ? "远程桌面，指针模式" : "远程桌面，触控模式")
                            .overlay(alignment: .bottom) {
                                if showPad { touchpad.frame(height: height) }
                            }
                    }
                    if keyboard { keyBar }
                    else if !collapsed { toolbar.padding(.vertical, 8) }
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .background(Color.black.ignoresSafeArea())
                .overlay(alignment: .bottomTrailing) {
                    if collapsed {
                        Button { collapsed = false } label: { icon("ellipsis", "展开工具栏") }
                            .background(Theme.Surface.cell, in: Circle()).padding(8)
                    }
                }
                .overlay(alignment: .top) {
                    if !inputError.isEmpty {
                        Text(inputError).padding(12).background(Theme.Surface.cell, in: RoundedRectangle(cornerRadius: 12))
                            .padding(8).allowsHitTesting(false)
                    }
                }
            } else {
                VStack(spacing: 16) {
                    if failure.isEmpty { ProgressView("正在连接远程桌面…") }
                    else {
                        Image(systemName: "desktopcomputer").font(.largeTitle)
                        Text("未连接到远程桌面").font(.headline)
                        Text(failure)
                        Button("重新连接") { attempt += 1 }.buttonStyle(.borderedProminent)
                    }
                    Button("返回") { dismiss() }
                }.padding()
            }
        }
        .tint(Theme.accent)
        .sheet(isPresented: $settings) { options }
        .onChange(of: phase) { _, state in
            if state != .active { image = nil; settings = false; dismiss() }
        }
        .task(id: attempt) { await connect() }
        .task(id: inputError) {
            if !inputError.isEmpty {
                do { try await Task.sleep(for: .seconds(3)); inputError = "" } catch {}
            }
        }
    }

    private var touchpad: some View {
        VStack(spacing: 0) {
            Canvas { context, size in
                var dots = Path()
                for x in stride(from: CGFloat(16), to: size.width - 8, by: 16) {
                    for y in stride(from: CGFloat(16), to: size.height - 8, by: 16) {
                        dots.addEllipse(in: CGRect(x: x, y: y, width: 1.8, height: 1.8))
                    }
                }
                context.fill(dots, with: .color(Theme.Palette.control))
            }.allowsHitTesting(false)
            HStack(spacing: 8) {
                ForEach(["click", "right"], id: \.self) { action in
                    Button { pad.key(action, value: ""); flush() } label: {
                        Text(action == "click" ? "左键" : "右键")
                            .frame(maxWidth: .infinity, minHeight: 44)
                            .foregroundStyle(Theme.Text.primary).background(Theme.Palette.secondary, in: Capsule())
                    }
                }
            }
        }.padding(.horizontal, 12).frame(maxWidth: 560)
    }

    private func icon(_ symbol: String, _ label: String) -> some View {
        Image(systemName: symbol).frame(width: 44, height: 44)
            .contentShape(Rectangle()).accessibilityLabel(label)
    }

    private var toolbar: some View {
        HStack(spacing: 0) {
            Button { dismiss() } label: { icon("xmark", "退出远程桌面") }
            Button { pointer.toggle() } label: {
                Label(pointer ? "指针" : "触控", systemImage: pointer ? "cursorarrow" : "hand.point.up.left")
                    .font(.subheadline.weight(.medium)).lineLimit(1).padding(.horizontal, 12)
                    .frame(minHeight: 44).background(Theme.Palette.secondary, in: Capsule())
            }
            Button { keyboard = true } label: { icon("keyboard", "键盘") }
            Button { settings = true } label: { icon("gearshape", "画面与手势") }
            Button { collapsed = true } label: { icon("chevron.down", "收起工具栏") }
        }
        .foregroundStyle(Theme.Text.primary).padding(4).background(Theme.Surface.cell, in: Capsule())
    }

    private var options: some View {
        NavigationStack {
            Form {
                Section("画面") {
                    Picker("显示比例", selection: $mode) {
                        ForEach(ScreenScaleMode.allCases) { Text($0.title).tag($0) }
                    }.pickerStyle(.segmented).onChange(of: mode) { _, _ in reset += 1; settings = false }
                    Button("恢复完整画面") { mode = .fit; reset += 1; settings = false }
                }
                Section(pointer ? "指针模式" : "触控模式") {
                    Text(pointer ? "单指滑动移动指针，轻点任意位置点击指针所在处。" : "轻点画面直接点击，单指滑动平移放大的画面。")
                    Text("双指轻点或单指长按松开可点右键，按住再滑动可拖拽。")
                    Text("双指上下滑动滚动页面，捏合或张开放大缩小。")
                }
            }.navigationTitle("画面与手势").navigationBarTitleDisplayMode(.inline)
                .toolbar { Button("完成") { settings = false } }
        }
    }

    private static let keys = [
        ("delete.left", "退格", "backspace"), ("return", "回车", "enter"),
        ("arrow.left", "向左", "arrow_left"), ("arrow.up", "向上", "arrow_up"),
        ("arrow.down", "向下", "arrow_down"), ("arrow.right", "向右", "arrow_right")
    ]

    private var keyBar: some View {
        HStack(spacing: 0) {
            Button { keyboard = false } label: { icon("keyboard.chevron.compact.down", "收起键盘") }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 0) {
                    Button { pad.key("escape", value: ""); flush() } label: {
                        Text("Esc").frame(minWidth: 44, minHeight: 44)
                    }
                    Button { pad.key("tab", value: ""); flush() } label: {
                        Text("Tab").frame(minWidth: 44, minHeight: 44)
                    }
                    ForEach(Self.keys, id: \.2) { item in
                        Button { pad.key(item.2, value: ""); flush() } label: {
                            icon(item.0, item.1)
                        }
                    }
                }
            }
        }.padding(.horizontal, 8).background(Theme.Surface.cell)
            .onReceive(NotificationCenter.default.publisher(for: UIResponder.keyboardDidHideNotification)) { _ in
                keyboard = false
            }
            .background {
                DesktopKeyReceiver { action, value in
                    pad.key(action, value: value)
                    flush()
                }
                .frame(width: 1, height: 1).clipped().allowsHitTesting(false).accessibilityHidden(true)
            }
    }

    private func connect() async {
        let host = client
        failure = ""
        pad = HostkitScreenPad()
        do {
            let token = try await Task.detached {
                var error: NSError?
                let token = host.openScreen(&error)
                if let error { throw error }
                return token
            }.value
            grant = token
            defer {
                grant = ""
                image = nil
                Task.detached { try? host.input(token, action: "close", x: 0, y: 0, text: "") }
            }
            while !Task.isCancelled {
                let start = ContinuousClock.now
                let picture = try await Task.detached {
                    let data = try host.frame(token)
                    guard let picture = UIImage(data: data) else {
                        throw CocoaError(.fileReadCorruptFile)
                    }
                    return picture
                }.value
                try Task.checkCancellation()
                image = picture
                try await Task.sleep(for: max(.milliseconds(16), .milliseconds(80) - (ContinuousClock.now - start)))
            }
        } catch is CancellationError {
        } catch { failure = error.localizedDescription }
    }

    private func flush() {
        let host = client, token = grant, sender = pad
        guard !token.isEmpty, sender.beginFlush() else { return }
        Task {
            do {
                try await Task.detached { try host.flushScreen(token, pad: sender) }.value
            } catch {
                guard grant == token else { return }
                inputError = error.localizedDescription
            }
        }
    }
}
