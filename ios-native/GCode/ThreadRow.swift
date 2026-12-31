import SwiftUI

struct ThreadRow: View {
    let item: ThreadSummary
    let pinned: Bool
    let draft: Bool
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let heading = typeSize.isAccessibilitySize
            ? AnyLayout(VStackLayout(alignment: .leading, spacing: 4))
            : AnyLayout(HStackLayout())
        VStack(alignment: .leading, spacing: 4) {
            heading {
                Text(item.title)
                    .lineLimit(typeSize.isAccessibilitySize ? nil : 2)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
                HStack(spacing: 6) {
                    if pinned { Label("已置顶", systemImage: "pin.fill") }
                    if draft { Label("有草稿", systemImage: "pencil.line") }
                    switch item.row.Status {
                    case "working": Label("执行中", systemImage: "gearshape.2.fill")
                    case "awaitingInput": Label("等待输入", systemImage: "questionmark.bubble.fill")
                    case "errored": Label("执行失败", systemImage: "exclamationmark.circle")
                    default: EmptyView()
                    }
                }
                .labelStyle(.iconOnly)
                .font(.subheadline)
                .fixedSize()
            }
            ViewThatFits(in: .horizontal) {
                HStack {
                    project
                    Spacer()
                    timestamp
                }
                VStack(alignment: .leading, spacing: 4) {
                    project
                    timestamp
                }
            }
            .font(.subheadline)
            .foregroundStyle(Theme.Palette.foreground2)
        }
        .accessibilityElement(children: .combine)
    }

    private var project: some View {
        HStack(spacing: 4) {
            Image(systemName: "folder").accessibilityHidden(true)
            Text(item.project)
                .lineLimit(typeSize.isAccessibilitySize ? nil : 2)
                .multilineTextAlignment(.leading)
        }
    }

    @ViewBuilder private var timestamp: some View {
        if let date = item.row.updated {
            Text(date, format: .relative(presentation: .numeric, unitsStyle: .abbreviated))
        }
    }
}
