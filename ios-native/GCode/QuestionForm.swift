import SwiftUI

struct QuestionForm: View {
    enum Decision {
        case answer(String)
        case stop(String)
    }

    @Bindable var draft: Prompt.Draft
    let stopRunID: String?
    let submit: (Decision) -> Void
    @FocusState private var focused: Int?
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        GeometryReader { viewport in
            let short = viewport.size.height < 132 || typeSize.isAccessibilitySize
            VStack(spacing: 0) {
                ScrollViewReader { scroll in
                    ScrollView {
                        VStack(alignment: .leading, spacing: Theme.Spacing.messageGap) {
                            ForEach(draft.fields.indices, id: \.self) { index in
                                field(index)
                            }
                            if short { actions }
                        }.padding(.vertical, 6)
                    }
                    .scrollDismissesKeyboard(.interactively)
                    .onChange(of: focused) { _, index in
                        if let index { scroll.scrollTo("answer-\(index)", anchor: .center) }
                    }
                    .onChange(of: viewport.size.height) { old, new in
                        if new < old, let focused { scroll.scrollTo("answer-\(focused)", anchor: .center) }
                    }
                }
                if !short { actions }
            }
        }
        .padding(.horizontal, Theme.Spacing.gutter)
        .frame(maxHeight: 300)
        .readableColumn()
        .layoutPriority(1)
    }

    private func field(_ index: Int) -> some View {
        let field = draft.fields[index]
        let page = field.page
        let options = page.options ?? []
        let custom = !field.custom.isEmpty
        return VStack(alignment: .leading) {
            Text(page.header).font(.headline).accessibilityAddTraits(.isHeader)
            Text(page.question)
            ForEach(options.indices, id: \.self) { option in
                choice(options[option], multiple: page.multiSelect,
                       selected: !custom && field.selected.contains(option)) {
                    draft.fields[index].choose(option)
                }
                .disabled(custom)
            }
            TextField(options.isEmpty ? "回答" : "自定义回答", text: $draft.fields[index].text, axis: .vertical)
                .textFieldStyle(.roundedBorder)
                .controlSize(.large)
                .lineLimit(1...4)
                .frame(minHeight: 44)
                .contentShape(Rectangle())
                .onTapGesture { focused = index }
                .focused($focused, equals: index)
                .accessibilityLabel(page.header + (options.isEmpty ? "，回答" : "，自定义回答"))
                .id("answer-\(index)")
            if !options.isEmpty {
                Text("填写后只提交文字，清空可恢复选项。")
                    .font(.footnote).foregroundStyle(Theme.Palette.foreground2)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    private func choice(_ option: Prompt.Page.Option, multiple: Bool, selected: Bool,
                        select: @escaping () -> Void) -> some View {
        let symbol = multiple ? (selected ? "checkmark.square.fill" : "square")
                              : (selected ? "largecircle.fill.circle" : "circle")
        let kind = multiple ? "多选" : "单选"
        return Button(action: select) {
            HStack {
                Image(systemName: symbol).accessibilityHidden(true)
                VStack(alignment: .leading) {
                    Text(option.label).font(.body.weight(.medium))
                    Text(option.description).font(.callout).foregroundStyle(Theme.Palette.foreground2)
                    if let preview = option.preview, !preview.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty {
                        Text(verbatim: preview).font(.code).accessibilityLabel("预览，" + preview)
                    }
                }
                .fixedSize(horizontal: false, vertical: true)
                .multilineTextAlignment(.leading)
            }
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .combine)
        .accessibilityValue(selected ? kind : kind + "，未选中")
        .accessibilityAddTraits(selected ? .isSelected : [])
    }

    private var actions: some View {
        let payload = draft.payload
        return HStack {
            if let runID = stopRunID, !runID.isEmpty {
                ComposerButton(title: "停止当前任务", symbol: "stop.circle.fill") { submit(.stop(runID)) }
            }
            Spacer(minLength: 0)
            if focused != nil {
                ComposerButton(title: "收起键盘", symbol: "keyboard.chevron.compact.down") { focused = nil }
            }
            Button {
                if let payload { submit(.answer(payload)) }
            } label: {
                ViewThatFits(in: .horizontal) {
                    Text("提交回答").fixedSize()
                    Image(systemName: "checkmark.circle.fill")
                }
            }
            .buttonStyle(ComposerPressStyle())
            .accessibilityLabel("提交回答")
            .disabled(payload == nil)
        }
    }
}
