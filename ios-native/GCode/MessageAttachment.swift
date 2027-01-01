import Hostkit
import ImageIO
import SwiftUI

struct PictureSelection: Identifiable {
    let title: String
    let picture: MessagePicture
    var id: String { picture.Ref }
}

struct MessageAttachment: View {
    let item: Message
    let preview: (PictureSelection) -> Void

    var body: some View {
        if let picture = item.imagePreview {
            let title = item.Text.isEmpty ? "图片" : item.Text
            Button {
                preview(PictureSelection(title: title, picture: picture))
            } label: {
                HStack {
                    Image(systemName: "photo").accessibilityHidden(true)
                    VStack(alignment: .leading) {
                        Text(verbatim: title).font(.subheadline).lineLimit(2)
                        Text(verbatim: "\(picture.Width) × \(picture.Height)").font(.caption).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Image(systemName: "chevron.forward").font(.caption).foregroundStyle(.secondary).accessibilityHidden(true)
                }
                .frame(minHeight: 44)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityHint("查看图片")
        } else {
            Label(item.Text.isEmpty ? "附件" : item.Text, systemImage: "paperclip")
        }
    }
}

extension View {
    func picturePreview(_ selected: Binding<PictureSelection?>, client: HostkitClient, session: String, rows: [Message]) -> some View {
        let available = selected.wrappedValue.map { selection in
            rows.contains { $0.imagePreview?.Ref == selection.id }
        } ?? true
        return fullScreenCover(item: selected) { PicturePreview(client: client, selection: $0) }
            .onChange(of: ObjectIdentifier(client)) { selected.wrappedValue = nil }
            .onChange(of: session) { selected.wrappedValue = nil }
            .onChange(of: available) { if !available { selected.wrappedValue = nil } }
    }
}

// The Go request is immutable. Cancel only signals the context used by Load.
private struct PictureRequest: @unchecked Sendable {
    private let resource: HostkitResourceRequest

    init?(_ client: HostkitClient, ref: String) {
        guard let resource = client.prepareResource(ref) else { return nil }
        self.resource = resource
    }

    func load() throws -> Data? { try resource.load() }
    func cancel() { resource.cancel() }
}

private struct PicturePreview: View {
    let client: HostkitClient
    let selection: PictureSelection
    @EnvironmentObject private var devices: Devices
    @Environment(\.dismiss) private var dismiss
    @State private var image: UIImage?
    @State private var failed = false
    @State private var attempt = 0

    var body: some View {
        NavigationStack {
            Group {
                if let image {
                    AttachmentCanvas(image: image, title: selection.title)
                } else if failed {
                    VStack {
                        Text("图片加载失败")
                        Button { attempt += 1 } label: { Text("重试") }.buttonStyle(ComposerPressStyle())
                    }
                } else {
                    ProgressView().accessibilityLabel("正在加载图片")
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(Theme.Surface.background)
            .navigationTitle(Text(verbatim: selection.title))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .topBarLeading) {
                    Button { dismiss() } label: { Image(systemName: "xmark") }
                        .buttonStyle(ComposerPressStyle())
                        .accessibilityLabel("关闭图片")
                }
            }
        }
        .onChange(of: devices.selection.id) { dismiss() }
        .task(id: attempt) {
            failed = false
            guard let request = PictureRequest(client, ref: selection.picture.Ref) else {
                failed = true
                return
            }
            let worker = Task.detached {
                let data = try request.load()
                try Task.checkCancellation()
                return try Self.decode(data)
            }
            do {
                let result = try await withTaskCancellationHandler {
                    try await worker.value
                } onCancel: {
                    worker.cancel()
                    request.cancel()
                }
                if !Task.isCancelled { image = result }
            } catch {
                if !Task.isCancelled { failed = true }
            }
        }
    }

    nonisolated private static func decode(_ data: Data?) throws -> UIImage {
        let options: [CFString: Any] = [
            kCGImageSourceCreateThumbnailFromImageAlways: true,
            kCGImageSourceCreateThumbnailWithTransform: true,
            kCGImageSourceShouldCacheImmediately: true,
            kCGImageSourceThumbnailMaxPixelSize: 4096,
        ]
        guard let data, let source = CGImageSourceCreateWithData(data as CFData, nil),
              let raster = CGImageSourceCreateThumbnailAtIndex(source, 0, options as CFDictionary) else {
            throw CocoaError(.fileReadCorruptFile)
        }
        return UIImage(cgImage: raster)
    }
}

private struct AttachmentCanvas: UIViewRepresentable {
    let image: UIImage
    let title: String

    func makeUIView(context: Context) -> ZoomableImageView { ZoomableImageView(frame: .zero) }

    func updateUIView(_ view: ZoomableImageView, context: Context) {
        view.picture.image = image
        view.picture.isAccessibilityElement = true
        view.picture.accessibilityLabel = title
        view.setNeedsLayout()
    }
}
