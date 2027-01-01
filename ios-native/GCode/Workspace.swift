import SwiftUI
import Hostkit
import SwiftTerm
import MarkdownUI

struct MarkdownMessage: View {
    let source: String
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            ForEach(MarkdownSplitter.split(source)) { block in
                switch block.kind {
                case .details(let title):
                    DisclosureGroup(title) { Markdown(CJKStrong.rescue(block.text)).linkMenu(block.text) }
                case .alert(let title):
                    GroupBox(title) { Markdown(CJKStrong.rescue(block.text)).linkMenu(block.text) }
                case .code(let language):
                    Markdown {
                        CodeBlock(language: language.isEmpty ? nil : language, content: block.text)
                    }.contextMenu {
                        WebLinks(urls: WebLinks.detect(block.text).map(\.url))
                        Button("复制代码") { UIPasteboard.general.string = block.text }
                    }
                case .math: Text(block.text).font(.system(.body, design: .monospaced))
                default: Markdown(CJKStrong.rescue(block.text)).linkMenu(block.text)
                }
            }
        }
    }
}

struct ProjectFiles: View {
    @Environment(\.canControlComputer) private var canControl
    struct File: Decodable, Identifiable {
        let name, kind, path, ref: String
        enum CodingKeys: String, CodingKey { case name, kind, path, ref = "id" }
        var id: String { path }
    }
    struct Directory: Decodable { var files: [File]?; var truncated: Bool? }
    let client: HostkitClient
    let project: String
    var path: String = ""
    @State private var items: Directory?
    @State private var search = ""
    @State private var prompt = false
    @State private var removal = false
    @State private var target: File?
    @State private var folder = false
    @State private var name = ""
    @State private var pending = false
    func change(_ operation: @escaping () throws -> Void) {
        guard canControl, !pending else { return }
        pending = true
        Task {
            defer { pending = false }
            do {
                try await Task.detached { try operation() }.value
                retry += 1
            } catch { failure = error.localizedDescription }
        }
    }
    @State private var failure = ""
    @State private var retry = 0
    var body: some View {
        List {
            if !failure.isEmpty { Button(failure + " · 重试") { retry += 1 } }
            else if items == nil { ProgressView() }
            if items?.truncated == true { Text("目录过大，宿主只返回部分文件") }
            ForEach((items?.files ?? []).filter { search.isEmpty || $0.name.localizedCaseInsensitiveContains(search) }) { f in
                NavigationLink {
                    if f.kind == "directory" { ProjectFiles(client: client, project: project, path: f.path) }
                    else { Preview(client: client, project: project, file: f) }
                } label: { Label(f.name, systemImage: f.kind == "directory" ? "folder" : "doc") }
                .contextMenu {
                    if canControl && !f.ref.isEmpty {
                        Button("重命名") { target = f; name = f.name; prompt = true }
                        Button("删除", role: .destructive) { target = f; removal = true }
                    }
                }
            }
        }.disabled(pending).searchable(text: $search).navigationTitle(path.isEmpty ? "文件" : path)
        .toolbar {
            Menu {
                if canControl {
                    Button("新建文件") { target = nil; folder = false; name = ""; prompt = true }
                    Button("新建目录") { target = nil; folder = true; name = ""; prompt = true }
                }
                Button("刷新") { retry += 1 }
            } label: { Image(systemName: "ellipsis.circle") }.disabled(pending).accessibilityLabel("目录操作")
        }
        .alert(target != nil ? "重命名" : (folder ? "新建目录" : "新建文件"), isPresented: $prompt) {
            TextField("名称", text: $name)
            Button("保存") {
                let value = name, isFolder = folder
                if let ref = target?.ref { change { try client.renameFile(ref, name: value) } }
                else { change { try client.createFile(project, directory: path, name: value, folder: isFolder) } }
            }.disabled(!canControl || name.isEmpty)
            Button("取消", role: .cancel) {}
        }
        .confirmDeletion("永久删除 " + (target?.name ?? "") + "？", isPresented: $removal) {
            if let ref = target?.ref { change { try client.deleteFile(ref) } }
        }
        .task(id: retry) {
            failure = ""
            do {
                let c = client, pid = project, dir = path
                items = try await Task.detached {
                    try JSONDecoder().decode(Directory.self, from: c.files(pid, path: dir))
                }.value
            } catch { failure = error.localizedDescription }
        }
    }

    struct Preview: View {
        @Environment(\.canControlComputer) private var canControl
        let client: HostkitClient
        let project: String
        let file: File
        @State private var text: String?
        @State private var document = ""
        @State private var editing = false
        @State private var draft = ""
        @State private var problem = ""
        @State private var saving = false
        @State private var preview = false
        var body: some View {
            VStack {
                if text != nil && ["htm", "html"].contains((file.name as NSString).pathExtension.lowercased()) {
                    Picker("查看方式", selection: $preview) {
                        Text("源码").tag(false)
                        Text("静态预览").tag(true)
                    }.pickerStyle(.segmented).padding(.horizontal)
                }
                if preview, let text { HTMLPreview(html: text) }
                else {
                    ScrollView([.horizontal,.vertical]) {
                        if !problem.isEmpty && !editing { Text(problem) }
                        else if let text { Text(verbatim: text).font(.system(size: 13, design: .monospaced)).textSelection(.enabled).padding() }
                        else { ProgressView() }
                    }
                }
            }.navigationTitle(file.name).toolbar {
                if canControl, let text, !file.ref.isEmpty {
                    Button("编辑") {
                        let c = client, ref = file.ref
                        saving = true
                        Task {
                            defer { saving = false }
                            do {
                                if document.isEmpty {
                                    document = try await Task.detached {
                                        var error: NSError?
                                        let id = c.openEditor(ref, original: text, error: &error)
                                        if let error { throw error }
                                        return id
                                    }.value
                                }
                                draft = text
                                problem = ""
                                editing = true
                            } catch { problem = error.localizedDescription }
                        }
                    }.disabled(saving)
                }
            }.sheet(isPresented: $editing) {
                NavigationStack {
                    VStack {
                        if !problem.isEmpty { Text(problem).foregroundStyle(.red) }
                        TextEditor(text: $draft).font(.code).autocorrectionDisabled().textInputAutocapitalization(.never)
                    }.navigationTitle(file.name).toolbar {
                        ToolbarItem(placement: .cancellationAction) { Button("取消") { editing = false } }
                        ToolbarItem(placement: .confirmationAction) {
                            Button("保存") {
                                guard canControl, !saving, let old = text else { return }
                                let value = draft, ref = file.ref, binding = document, c = client
                                saving = true
                                Task {
                                    defer { saving = false }
                                    do {
                                        try await Task.detached { try c.saveFile(ref, documentID: binding, original: old, text: value) }.value
                                        text = value
                                        editing = false
                                    } catch { problem = error.localizedDescription }
                                }
                            }.disabled(!canControl)
                        }
                    }
                }.disabled(saving).interactiveDismissDisabled(saving || draft != text)
            }.task {
                let c = client, pid = project, path = file.path
                do { text = try await Task.detached { String(decoding: try c.preview(pid, path: path), as: UTF8.self) }.value }
                catch { problem = error.localizedDescription }
            }
        }
    }
}

struct MessageHistory: View {
    let client: HostkitClient
    let session: String
    @State private var history = HistoryPages()
    @State private var picture: PictureSelection?
    var body: some View {
        List {
            ForEach(history.rows) { message in
                MessageContent(client: client, item: message, preview: { picture = $0 }).textSelection(.enabled)
            }
            switch history.phase {
            case .loading:
                ProgressView()
            case .more:
                Button("下一页") { history.requestNext() }
            case .failed(_, let message):
                Text(message)
                Button("重试") { history.requestNext() }
            case .complete:
                EmptyView()
            }
        }
        .picturePreview($picture, client: client, session: session, rows: history.rows)
        .navigationTitle("历史消息").task(id: history.phase) {
            guard case .loading(let after) = history.phase else { return }
            let c = client, id = session
            do {
                let page = try await Task.detached {
                    try JSONDecoder().decode(HistoryPages.Page.self, from: c.history(id, after: after))
                }.value
                if !Task.isCancelled { history.append(page, after: after) }
            } catch {
                if !Task.isCancelled { history.fail(error.localizedDescription, after: after) }
            }
        }
    }
}

struct Terminals: View {
    @ObservedObject var host: Connection
    @Environment(\.canControlComputer) private var canControl
    let client: HostkitClient
    @State private var project = ""
    @State private var ending: String?
    @State private var errorMessage = ""
    var body: some View {
        List {
            Picker("项目", selection: $project) {
                Text("全部").tag("")
                ForEach(host.frame?.Projects ?? []) { Text($0.Title).tag($0.id) }
            }
            if !errorMessage.isEmpty { Text(errorMessage).foregroundStyle(.red) }
            ForEach((host.frame?.Terminals ?? []).filter { project.isEmpty || $0.Project == project }) { term in
                NavigationLink(term.Title.isEmpty ? term.id : term.Title) {
                    TerminalSession(client: client, id: term.id).navigationTitle(term.Title)
                        .browserLinks(client, choices: (host.frame?.Sessions ?? []).filter { !$0.Archived && !$0.id.isEmpty })
                }.disabled(!canControl)
                .swipeActions { Button("结束", role: .destructive) { ending = term.id }.disabled(!canControl) }
            }
        }.navigationTitle("终端")
        .toolbar {
            Button("新建") {
                let pid = project
                run { try client.createTerminal(pid, sessionID: "") }
            }.disabled(!canControl)
        }
        .confirmationDialog("结束宿主上的终端进程？", isPresented: Binding(get: { ending != nil }, set: { if !$0 { ending = nil } }), presenting: ending) { id in
            Button("结束", role: .destructive) { run { try client.endTerminal(id) } }.disabled(!canControl)
        }
    }
    private func run(_ body: @escaping () throws -> Void) {
        guard canControl, host.client === client else { return }
        Task {
            errorMessage = ""
            do { try await Task.detached { try body() }.value }
            catch { errorMessage = error.localizedDescription }
        }
    }
}

struct TerminalSession: View {
    let client: HostkitClient
    let id: String
    @State private var stream: HostkitTerminal?
    @State private var failure = ""
    @State private var retry = 0
    var body: some View {
        VStack {
            if !failure.isEmpty { Button(failure + " · 重连") { retry += 1 } }
            if let stream { Console(stream: stream, failure: $failure).id(retry) }
            else if failure.isEmpty { ProgressView() }
        }.task(id: retry) {
            stream?.detach()
            stream = nil
            failure = ""
            let c = client, target = id
            do {
                let result = try await Task.detached { try c.attach(target) }.value
                if Task.isCancelled { result.detach() } else { stream = result }
            } catch { failure = error.localizedDescription }
        }.onDisappear { stream?.detach(); stream = nil }
    }

    struct Console: UIViewRepresentable {
        let stream: HostkitTerminal
        @Binding var failure: String
        @Environment(\.openURL) private var openURL
        func makeCoordinator() -> Coordinator { Coordinator(stream, $failure, openURL) }
        func makeUIView(context: Context) -> TerminalView {
            let view = TerminalView(frame: .zero)
            view.terminalDelegate = context.coordinator
            context.coordinator.read(view)
            return view
        }
        func updateUIView(_ view: TerminalView, context: Context) {}
        static func dismantleUIView(_ view: TerminalView, coordinator: Coordinator) {
            view.terminalDelegate = nil
            coordinator.stream.detach()
        }

        final class Coordinator: NSObject, TerminalViewDelegate {
            let stream: HostkitTerminal
            let output = DispatchQueue(label: "dev.gcode.terminal.input")
            let failure: Binding<String>
            let openURL: OpenURLAction
            init(_ stream: HostkitTerminal, _ failure: Binding<String>, _ openURL: OpenURLAction) {
                self.stream = stream; self.failure = failure; self.openURL = openURL
            }
            func read(_ view: TerminalView) {
                DispatchQueue.global(qos: .userInitiated).async { [weak view, stream, failure] in
                    do {
                        while view != nil {
                            let data = try stream.receive()
                            if data.isEmpty { break }
                            DispatchQueue.main.sync { view?.feed(byteArray: Array(data)[...]) }
                        }
                        DispatchQueue.main.async { if view != nil { failure.wrappedValue = "终端已断开" } }
                    } catch { DispatchQueue.main.async { if view != nil { failure.wrappedValue = error.localizedDescription } } }
                }
            }
            func send(source: TerminalView, data: ArraySlice<UInt8>) {
                let bytes = Data(data)
                output.async { [stream, failure] in
                    do { try stream.sendBytes(bytes) }
                    catch { DispatchQueue.main.async { failure.wrappedValue = error.localizedDescription } }
                }
            }
            func sizeChanged(source: TerminalView, newCols: Int, newRows: Int) {
                output.async { [stream] in try? stream.fit(newCols, rows: newRows) }
            }
            func setTerminalTitle(source: TerminalView, title: String) {}
            func hostCurrentDirectoryUpdate(source: TerminalView, directory: String?) {}
            func scrolled(source: TerminalView, position: Double) {}
            func requestOpenLink(source: TerminalView, link: String, params: [String:String]) {
                if let url = WebAddress.parse(link) { openURL(url) }
            }
            func bell(source: TerminalView) { UINotificationFeedbackGenerator().notificationOccurred(.warning) }
            func clipboardCopy(source: TerminalView, content: Data) { UIPasteboard.general.string = String(data: content, encoding: .utf8) }
            func clipboardRead(source: TerminalView) -> Data? { nil }
            func iTermContent(source: TerminalView, content: ArraySlice<UInt8>) {}
            func rangeChanged(source: TerminalView, startY: Int, endY: Int) {}
        }
    }
}

struct MessageAttachments: View {
    let item: Message

    var body: some View {
        let files = item.AttachmentNames ?? []
        ForEach(files.indices, id: \.self) { i in
            Label(files[i], systemImage: "paperclip")
                .font(.subheadline).lineLimit(1).truncationMode(.middle)
                .accessibilityLabel("附件 " + files[i])
        }
    }
}

struct QueueCard: View {
    @ObservedObject var host: Connection
    let client: HostkitClient
    let session: String
    let runID, pauseID: String?
    let item: Message
    let queue: [Message]
    let canManage, live: Bool
    let edit: () -> Void
    @State private var pending = false
    @State private var removing = false
    private var key: String { String(item.id.dropFirst(6)) }
    private func run(_ work: @escaping () throws -> Void) {
        guard canManage, live, !pending, host.client === client, host.liveSubscription == .session(session),
              host.frame?.canCompose(session) == true,
              host.frame?.queuedMessage(item.id, in: session) != nil else { return }
        pending = true
        Task {
            defer { pending = false }
            do { try await Task.detached { try work() }.value }
            catch { host.problem = error.localizedDescription }
        }
    }
    var body: some View {
        VStack(alignment: .leading) {
            if canManage, let pauseID, item.id == queue.first?.id {
                Button { run { try client.resumeQueue(session, pauseID: pauseID) } } label: {
                    Label("恢复队列", systemImage: "pause.fill")
                }.disabled(!live || pending || runID != nil)
            }
            HStack {
                if let index = queue.firstIndex(where: { $0.id == item.id }) {
                    Label(String(index + 1), systemImage: "clock")
                        .font(.caption.weight(.medium)).monospacedDigit().foregroundStyle(Theme.Text.secondary)
                        .accessibilityLabel("排队中，第 \(index + 1) 条")
                }
                Spacer()
                if canManage {
                    if let runID {
                        Button("插话") { run { try client.steerQueued(session, id_: key, runID: runID) } }
                    } else {
                        Button("单独执行") { run { try client.runQueued(session, id_: key) } }
                    }
                    Menu {
                        Button("编辑", action: edit)
                        if let n = queue.firstIndex(where: { $0.id == item.id }) {
                            if n > 0 {
                                Button("上移") { run { try client.moveQueued(session, id_: key, target: String(queue[n-1].id.dropFirst(6)), after: false) } }
                            }
                            if n+1 < queue.count {
                                Button("下移") { run { try client.moveQueued(session, id_: key, target: String(queue[n+1].id.dropFirst(6)), after: true) } }
                            }
                        }
                        Button("移除", role: .destructive) { removing = true }
                    } label: { Image(systemName: "ellipsis.circle") }.accessibilityLabel("队列操作")
                }
            }
            .disabled(!live || pending)
            if !item.Text.isEmpty { LinkedText(item.Text) }
            MessageAttachments(item: item)
        }
        .padding(12)
        .background(.thinMaterial, in: RoundedRectangle(cornerRadius: Theme.Radius.chip, style: .continuous))
        .confirmationDialog("移除排队消息？", isPresented: $removing) {
            Button("移除", role: .destructive) { run { try client.removeQueued(session, id_: key) } }
        }
    }
}

struct QueueEditor: View {
    @ObservedObject var host: Connection
    let client: HostkitClient
    let session: String
    let item: Message
    @Environment(\.dismiss) private var dismiss
    @State private var draft: String
    @State private var expected: String
    @State private var pending = false
    @State private var failure: Failure?

    private struct Failure: Identifiable {
        let id = UUID()
        let reason: String
        let latest: String?
    }

    init(host: Connection, client: HostkitClient, session: String, item: Message) {
        self.host = host
        self.client = client
        self.session = session
        self.item = item
        _draft = State(initialValue: item.Text)
        _expected = State(initialValue: item.Text)
    }

    private var live: Bool {
        host.client === client && host.liveSubscription == .session(session) && host.frame?.SessionID == session
    }
    private var current: Message? { host.frame?.queuedMessage(item.id, in: session) }
    private var latest: String? {
        guard let text = current?.Text, !text.utf8.elementsEqual(expected.utf8) else { return nil }
        return text
    }
    private var canSave: Bool {
        live && !pending && host.frame?.canCompose(session) == true && current?.canSaveQueuedText(draft) == true
    }
    private var showNotice: Bool {
        live && !pending && (current == nil || host.frame?.canCompose(session) != true)
    }

    private func save() {
        guard canSave else { return }
        let key = String(item.id.dropFirst(6)), basis = expected, text = draft
        pending = true
        Task {
            defer { pending = false }
            do {
                try await Task.detached { [client, session] in
                    try client.editQueued(session, id_: key, expectedText: basis, text: text)
                }.value
                dismiss()
            } catch {
                failure = Failure(reason: error.localizedDescription, latest: latest)
            }
        }
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    TextField("消息", text: $draft, axis: .vertical)
                        .lineLimit(3...12).accessibilityLabel("消息")
                } footer: {
                    Text(current == nil ? "消息已离开队列，仍可复制草稿。" : "当前不可再编辑，仍可复制草稿。")
                        .foregroundStyle(Theme.Palette.foreground2)
                        .opacity(showNotice ? 1 : 0).accessibilityHidden(!showNotice)
                }
                MessageAttachments(item: item)
            }
            .scrollDismissesKeyboard(.interactively)
            .navigationTitle("编辑排队消息")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button("取消") { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    if live {
                        Button("保存", action: save).disabled(!canSave)
                    } else {
                        Button("重新连接") { host.reconnect() }.disabled(host.client !== client)
                    }
                }
            }
        }
        .disabled(pending)
        .interactiveDismissDisabled(pending || !draft.utf8.elementsEqual(item.Text.utf8))
        .onChange(of: latest != nil) { _, changed in
            guard changed, let failure, failure.latest == nil else { return }
            self.failure = Failure(reason: failure.reason, latest: latest)
        }
        .alert(item: $failure) { failure in
            let title = Text("未能保存排队消息")
            guard let shown = failure.latest else {
                return Alert(title: title, message: Text(verbatim: failure.reason), dismissButton: .cancel(Text("好")))
            }
            let message = failure.reason + "\n\n当前正文\n" + (shown.isEmpty ? "（空）" : shown)
            return Alert(title: title, message: Text(verbatim: message),
                         primaryButton: .default(Text("基于此版本继续")) { expected = shown },
                         secondaryButton: .cancel(Text("取消")))
        }
    }
}

struct MessageContent: View {
    let client: HostkitClient
    let item: Message
    let preview: (PictureSelection) -> Void
    @Environment(\.computerBrowser) private var browser
    var body: some View {
        switch item.Role {
        case "html-render":
            if let ref = item.VisualRef {
                ConversationVisual(client: client, ref: ref, title: item.Text, initialHeight: item.VisualHeight ?? 360)
            }
        case "activity":
            ActivityDisclosure(automaticallyExpanded: item.Expanded == true) {
                ForEach(item.Activity ?? []) { step in MessageContent(client: client, item: step, preview: preview) }
            } label: { Text(verbatim: item.Text) }
        case "user": LinkedText(item.Text)
        case "reasoning": Label(item.Text, systemImage: "brain").foregroundStyle(.secondary)
        case "attachment":
            MessageAttachment(item: item, preview: preview)
        case "tool", "tool-error", "agent":
            let title = Label([item.Text, item.Caption ?? ""].filter { !$0.isEmpty }.joined(separator: " "), systemImage: item.toolSymbol)
                .font(.subheadline).foregroundStyle(item.Role == "tool-error" ? Color.red : .secondary)
            if let detail = item.Detail, !detail.isEmpty {
                ActivityDisclosure(automaticallyExpanded: false) {
                    ScrollView(.horizontal) {
                        LinkedText(detail).font(.code).textSelection(.enabled)
                    }
                } label: { title }
            } else { title }
            if item.Browser == true, let browser {
                Button("查看电脑浏览器", systemImage: "globe") { browser(.agent(nil)) }
                    .buttonStyle(.borderless)
            }
        default: MarkdownMessage(source: item.Text)
        }
    }
}
