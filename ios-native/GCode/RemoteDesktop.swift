import SwiftUI
import Hostkit

struct RemoteDesktop: View {
    let client: HostkitClient
    @Environment(\.dismiss) private var dismiss
    @Environment(\.scenePhase) private var phase
    @State private var grant = ""
    @State private var image: UIImage?
    @State private var error = ""
    @State private var text = ""
    @State private var right = false
    @State private var mode = ScreenScaleMode.fit
    @State private var pan = CGSize.zero
    @GestureState private var dragging = CGSize.zero

    var body: some View {
        VStack {
            HStack {
                Button("结束") { dismiss() }
                Spacer()
                Button(mode.title) { mode = mode.next; pan = .zero }
                Button(right ? "右键" : "左键") { right.toggle() }
                Button("退格") { send("backspace") }
                Button("回车") { send("enter") }
            }
            if !error.isEmpty { Text(error).foregroundStyle(.red) }
            GeometryReader { view in
                if let image {
                    let room = view.size
                    let size = mode.contentSize(aspect: image.size.width / image.size.height, in: room, displaySize: image.size)
                    let offset = constrain(CGSize(width: pan.width + dragging.width, height: pan.height + dragging.height), size, room)
                    Image(uiImage: image).resizable()
                        .frame(width: size.width, height: size.height)
                        .contentShape(Rectangle())
                        .onTapGesture { point in
                            guard size.width > 0, size.height > 0 else { return }
                            send(right ? "right" : "click", x: point.x / size.width, y: point.y / size.height)
                        }
                        .gesture(DragGesture().updating($dragging) { value, state, _ in
                            state = value.translation
                        }.onEnded { value in
                            pan = constrain(CGSize(width: pan.width + value.translation.width,
                                height: pan.height + value.translation.height), size, room)
                        })
                        .position(x: room.width / 2 + offset.width, y: room.height / 2 + offset.height)
                } else if error.isEmpty {
                    ProgressView("正在连接远程桌面…").frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }.clipped()
            HStack {
                TextField("向电脑输入文字", text: $text).textFieldStyle(.roundedBorder)
                Button("输入") { send("text", value: text) }.disabled(image == nil || text.isEmpty)
            }
        }
        .padding()
        .onChange(of: phase) { _, state in if state != .active { image = nil; dismiss() } }
        .task {
            let host = client
            do {
                let token = try await Task.detached {
                    var failure: NSError?
                    let token = host.openScreen(&failure)
                    if let failure { throw failure }
                    return token
                }.value
                grant = token
                defer {
                    grant = ""
                    image = nil
                    Task.detached { try? host.input(token, action: "close", x: 0, y: 0, text: "") }
                }
                while !Task.isCancelled {
                    let data = try await Task.detached { try host.frame(token) }.value
                    try Task.checkCancellation()
                    guard let picture = UIImage(data: data) else { throw CocoaError(.fileReadCorruptFile) }
                    image = picture
                    try await Task.sleep(for: .milliseconds(160))
                }
            } catch { self.error = error.localizedDescription }
        }
    }

    private func constrain(_ p: CGSize, _ size: CGSize, _ room: CGSize) -> CGSize {
        let dx = max(0, (size.width - room.width) / 2)
        let dy = max(0, (size.height - room.height) / 2)
        return CGSize(width: min(dx, max(-dx, p.width)), height: min(dy, max(-dy, p.height)))
    }

    private func send(_ action: String, x: Double = 0, y: Double = 0, value: String = "") {
        guard !grant.isEmpty, image != nil else { return }
        let host = client, token = grant
        Task {
            do {
                try await Task.detached { try host.input(token, action: action, x: x, y: y, text: value) }.value
                if action == "text" && text == value { text = "" }
                error = ""
            } catch { self.error = error.localizedDescription }
        }
    }
}
