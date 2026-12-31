// Alma e5e84ba58, MIT. See resources/licenses/alma/MIT.txt.
import Foundation
struct MarkdownBlock: Identifiable, Equatable {
    enum Kind: Equatable {
        case prose
        case code(language: String)
        /// `$$…$$` or `\[…\]`; the text is the LaTeX.
        case math
        /// `> [!NOTE]`…; the text is the quote's body.
        case alert(String)
        /// `<details>`; the text is what it folds.
        case details(summary: String)
        /// The footnotes, as a markdown ordered list.
        case footnotes
    }

    let id: Int
    let text: String
    let kind: Kind
    var isCode: Bool {
        if case .code = kind { return true }
        return false
    }
}

// A fence is a single unit before footnotes, link definitions or prose rewrites run.
private struct MarkdownPart {
    struct Code {
        let language: String
        let literal: String
    }

    let source: Substring
    var code: Code?

    nonisolated(unsafe) private static let opener = #/^( {0,3})(`{3,}|~{3,})(.*)$/#
    nonisolated(unsafe) private static let closer = #/^ {0,3}(`{3,}|~{3,})[ \t]*$/#

    static func scan(_ raw: String) -> [MarkdownPart] {
        let text = raw.utf8.contains(0x0D)
            ? raw.replacingOccurrences(of: "\r\n", with: "\n").replacingOccurrences(of: "\r", with: "\n")
            : raw
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false)
        var parts: [MarkdownPart] = []
        var i = 0
        while i < lines.count {
            let line = lines[i]
            i += 1
            guard let match = line.wholeMatch(of: opener),
                  match.output.2.first != "`" || !match.output.3.contains("`") else {
                parts.append(MarkdownPart(source: line))
                continue
            }
            let (_, spaces, marker, info) = match.output
            let start = i
            while i < lines.count {
                if let close = lines[i].wholeMatch(of: closer), close.output.1.hasPrefix(marker) { break }
                i += 1
            }
            let indent = spaces.count
            let literal = lines[start..<i].map { body in
                body.dropFirst(body.prefix(indent).prefix(while: { $0 == " " }).count)
            }.joined(separator: "\n")
            if i < lines.count { i += 1 }
            let source = text[line.startIndex..<lines[i - 1].endIndex]
            let code = Code(language: info.trimmingCharacters(in: .whitespaces), literal: literal)
            parts.append(MarkdownPart(source: source, code: code))
        }
        return parts
    }

    static func transformProse(_ text: String, _ transform: (String) -> String) -> String {
        guard text.contains("```") || text.contains("~~~") else { return transform(text) }
        let parts = scan(text)
        var out: [String] = []
        var start = 0
        func appendProse(_ end: Int) {
            if start < end { out.append(transform(parts[start..<end].map(\.source).joined(separator: "\n"))) }
        }
        for (i, part) in parts.enumerated() where part.code != nil {
            appendProse(i)
            out.append(String(part.source))
            start = i + 1
        }
        appendProse(parts.count)
        return out.joined(separator: "\n")
    }
}

enum MarkdownSplitter {
    nonisolated(unsafe) private static let alertHead = #/^ {0,3}> ?\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(.*)$/#.ignoresCase()
    nonisolated(unsafe) private static let listItem = #/^ {0,3}([-*+]|\d{1,9}[.)])[ \t]/#
    nonisolated(unsafe) private static let summary = #/(?is)<summary[^>]*>(.*?)<\/summary>/#
    nonisolated(unsafe) private static let detailsTag = #/(?i)<\/?details[^>]*>/#

    /// Split on blank lines outside fenced code. Fences stay intact even
    /// while the closing ``` has not streamed in yet; so do `$$` math and
    /// `<details>`, which may hold blank lines. A list's indented
    /// continuation after a blank line stays with its list.
    static func split(_ raw: String) -> [MarkdownBlock] {
        split(raw, onCut: nil)
    }

    private static func split(_ raw: String, onCut: ((String.Index, Int) -> Void)?) -> [MarkdownBlock] {
        let parts = MarkdownPart.scan(raw)
        let (content, notes) = raw.contains("[^") ? Footnotes.extract(parts) : (parts, "")
        let definitions = raw.contains("]:") ? LinkDefinitions.collect(content) : []
        var blocks: [MarkdownBlock] = []
        var current: [Substring] = []
        enum Mode { case prose, math(String), details(Int) }
        var mode = Mode.prose

        func add(_ kind: MarkdownBlock.Kind, _ body: String) {
            blocks.append(MarkdownBlock(id: blocks.count, text: body, kind: kind))
        }
        /// The block's text with the link definitions it may need.
        func linked(_ body: String) -> String {
            guard !definitions.isEmpty, body.contains("]") else { return body }
            return body + "\n\n" + definitions.joined(separator: "\n")
        }
        // The last prose block's text before `linked` appended definitions,
        // so a merged continuation lands above them, inside the list.
        var lastProse = ""
        func flushProse() {
            defer { current = [] }
            let joined = current.joined(separator: "\n").trimmingCharacters(in: .newlines)
            guard !joined.isEmpty else { return }
            let lines = joined.split(separator: "\n", omittingEmptySubsequences: false)
            if lines.allSatisfy({ LinkDefinitions.isDefinition($0) }) { return }
            if let head = lines.first?.wholeMatch(of: alertHead) {
                let inline = head.output.2.trimmingCharacters(in: .whitespaces)
                let rest = lines.dropFirst().map { l -> Substring in
                    let t = l.drop(while: { $0 == " " })
                    guard t.hasPrefix(">") else { return l }
                    let rest = t.dropFirst()
                    return rest.hasPrefix(" ") ? rest.dropFirst() : rest
                }
                let body = ((inline.isEmpty ? [] : [Substring(inline)]) + rest).joined(separator: "\n")
                add(.alert(head.output.1.uppercased()), linked(body))
                return
            }
            // An indented paragraph after a blank line, under a list, is
            // that list item's next paragraph (cmark would read it as an
            // indented code block if it stood alone).
            if let first = lines.first, first.hasPrefix("  ") || first.hasPrefix("\t"),
               let last = blocks.last, last.kind == .prose,
               last.text.split(separator: "\n").contains(where: { $0.firstMatch(of: listItem) != nil }) {
                lastProse += "\n\n" + joined
                blocks[blocks.count - 1] = MarkdownBlock(id: last.id, text: linked(lastProse), kind: .prose)
                return
            }
            lastProse = joined
            add(.prose, linked(joined))
        }
        func flushMath() {
            var latex = current.joined(separator: "\n").trimmingCharacters(in: .whitespacesAndNewlines)
            current = []
            for (open, close) in [("$$", "$$"), ("\\[", "\\]")] where latex.hasPrefix(open) {
                latex.removeFirst(open.count)
                if latex.hasSuffix(close) { latex.removeLast(close.count) }
                break
            }
            add(.math, latex.trimmingCharacters(in: .whitespacesAndNewlines))
        }
        func flushDetails() {
            let source = current.joined(separator: "\n")
            current = []
            var title: String?
            let joined = MarkdownPart.transformProse(source) { prose in
                var body = prose
                if title == nil, let m = body.firstMatch(of: summary) {
                    title = m.output.1.replacing(#/<[^>]+>/#, with: "").trimmingCharacters(in: .whitespacesAndNewlines)
                    body.removeSubrange(m.range)
                }
                return body.replacing(detailsTag, with: "")
            }
            let label = title ?? ""
            add(.details(summary: label.isEmpty ? "详情" : label), linked(joined.trimmingCharacters(in: .whitespacesAndNewlines)))
        }
        func detailsDepth(_ line: Substring) -> Int {
            line.matches(of: detailsTag).reduce(0) { $0 + ($1.output.hasPrefix("</") ? -1 : 1) }
        }

        for part in content {
            let line = part.source
            if let code = part.code {
                if case .prose = mode {
                    flushProse()
                    add(.code(language: code.language), code.literal)
                } else {
                    current.append(line)
                }
                continue
            }
            let trimmed = line.drop(while: { $0 == " " })
            switch mode {
            case .math(let close):
                current.append(line)
                if trimmed.trimmingCharacters(in: .whitespaces).hasSuffix(close) {
                    mode = .prose
                    flushMath()
                }
                continue
            case .details(let depth):
                current.append(line)
                let d = depth + detailsDepth(line)
                if d <= 0 { mode = .prose; flushDetails() } else { mode = .details(d) }
                continue
            case .prose:
                break
            }
            let bare = trimmed.trimmingCharacters(in: .whitespaces)
            if bare.hasPrefix("$$") || TeXProse.opensBracketMath(bare) {
                let close = bare.hasPrefix("$$") ? "$$" : "\\]"
                flushProse()
                current.append(line)
                if bare.count >= 4, bare.dropFirst(2).hasSuffix(close) { flushMath() } else { mode = .math(close) }
                continue
            }
            if trimmed.lowercased().hasPrefix("<details") {
                flushProse()
                current.append(line)
                let d = detailsDepth(line)
                if d <= 0 { flushDetails() } else { mode = .details(d) }
                continue
            }
            if bare.isEmpty {
                flushProse()
                if let onCut, line.endIndex < raw.endIndex {
                    let next = raw.index(after: line.endIndex)
                    if next < raw.endIndex, !" \t\n".contains(raw[next]) { onCut(next, blocks.count) }
                }
            } else {
                current.append(line)
            }
        }
        switch mode {
        case .prose: flushProse()
        case .math: flushMath()
        case .details: flushDetails()
        }
        if !notes.isEmpty { add(.footnotes, notes) }
        return blocks
    }

    /// Incremental streaming split: freezes finalized top-level blocks (leaving
    /// the last 2 blocks unfrozen so indented list continuations and open fences
    /// stay exact) and only re-splits the small tail when a delta appends to the
    /// same reply without footnotes, link definitions, or CRLF.
    private struct StreamState {
        let prefix: String
        let prefixUTF8Count: Int
        let safeBlocks: [MarkdownBlock]
    }
    nonisolated(unsafe) private static var lastStream: StreamState?

    static func splitStreaming(_ raw: String) -> [MarkdownBlock] {
        guard raw.utf8.count >= 512, !raw.utf8.contains(0x0D), !raw.contains("[^"), !raw.contains("]:") else {
            lastStream = nil
            return split(raw)
        }
        let previous = lastStream.flatMap { raw.utf8.starts(with: $0.prefix.utf8) ? $0 : nil }
        let start = raw.utf8.index(raw.startIndex, offsetBy: previous?.prefixUTF8Count ?? 0)
        let tail = String(raw[start...])
        var blocks = previous?.safeBlocks ?? []
        let offset = blocks.count
        var cuts: [(end: String.Index, count: Int)] = []
        let next = split(tail) { end, count in
            cuts.append((end, count))
            if cuts.count > 3 { cuts.removeFirst() }
        }
        for b in next {
            blocks.append(MarkdownBlock(id: offset + b.id, text: b.text, kind: b.kind))
        }
        if cuts.count == 3 {
            let cut = cuts[0]
            let prefix = (previous?.prefix ?? "") + tail[..<cut.end]
            lastStream = StreamState(prefix: prefix, prefixUTF8Count: prefix.utf8.count,
                                     safeBlocks: Array(blocks.prefix(offset + cut.count)))
        } else {
            lastStream = previous
        }
        return blocks
    }
}

/// CommonMark refuses to close a `**` run whose inner edge is punctuation
/// and whose outer neighbour is a letter — the shape of most CJK sentences:
/// `**…下注。**这是` renders with literal asterisks. The desktop re-emphasizes
/// the leftovers after parsing (cjkStrongFallback.ts); MarkdownUI gives no
/// hook there, so before parsing the edge punctuation steps outside the
/// markers, which makes the run flank legally. Code spans are left alone.
enum CJKStrong {
    /// Single-pass UTF-8 byte scanner equivalent to `/\*\*([^\n*`]+?)\*\*/` over
    /// even backtick segments. Scans raw ASCII bytes (`0x60`, `0x2A`, `0x0A` never
    /// occur inside multi-byte UTF-8 sequences) to bypass per-character ICU grapheme
    /// segmentation, and returns `text` untouched with zero allocations when no
    /// flanking punctuation needs adjustment.
    static func rescue(_ text: String) -> String {
        guard text.contains("**") else { return text }
        return MarkdownPart.transformProse(text, rescueProse)
    }

    private static func rescueProse(_ text: String) -> String {
        let utf8 = text.utf8
        guard utf8.count >= 5 else { return text }
        let end = utf8.endIndex
        var out: String?
        var emitCursor = utf8.startIndex
        var inCode = false
        var segStart = utf8.startIndex
        var i = utf8.startIndex

        while i < end {
            let b = utf8[i]
            if b == 0x60 { // '`'
                inCode.toggle()
                i = utf8.index(after: i)
                if !inCode { segStart = i }
                continue
            }
            if !inCode && b == 0x2A { // '*'
                let n1 = utf8.index(after: i)
                if n1 < end && utf8[n1] == 0x2A {
                    let openStart = i
                    let innerStart = utf8.index(after: n1)
                    var j = innerStart
                    var closed = false
                    while j < end {
                        let bj = utf8[j]
                        if bj == 0x0A || bj == 0x60 { // '\n' or '`'
                            i = j
                            break
                        }
                        if bj == 0x2A { // '*'
                            let j1 = utf8.index(after: j)
                            if j > innerStart && j1 < end && utf8[j1] == 0x2A {
                                closed = true
                                let closeEnd = utf8.index(after: j1)
                                var inner = text[innerStart..<j]
                                if let f = inner.first, let l = inner.last, !f.isWhitespace, !l.isWhitespace {
                                    let before: Character? = openStart > segStart ? text[text.index(before: openStart)] : nil
                                    let after: Character? = (closeEnd < end && utf8[closeEnd] != 0x60) ? text[closeEnd] : nil
                                    var lead = Substring("")
                                    var trail = Substring("")
                                    var movedImage = false
                                    if isPunct(inner.last), isLetter(after) {
                                        var cut = inner.endIndex
                                        var movedPunct = false
                                        while cut > inner.startIndex {
                                            let prev = inner.index(before: cut)
                                            let ch = inner[prev]
                                            guard isPunct(ch) else { break }
                                            if ch == ")", let span = markdownSpanEnding(at: cut, in: inner) {
                                                if movedPunct {
                                                    // Already stepped past trailing punctuation (e.g. `，` after `![math](...)`).
                                                    // Closing `**` sits between `)` and `，`, which is valid right-flanking.
                                                    break
                                                }
                                                if span.isImage {
                                                    // Move the whole `![...](...)` image (plus preceding spaces) outside `**`
                                                    // instead of splitting inside its URL.
                                                    cut = span.start
                                                    while cut > inner.startIndex {
                                                        let sp = inner.index(before: cut)
                                                        if inner[sp] == " " || inner[sp] == "\t" { cut = sp } else { break }
                                                    }
                                                    movedImage = true
                                                }
                                                break
                                            }
                                            cut = prev
                                            movedPunct = true
                                        }
                                        if cut < inner.endIndex {
                                            trail = inner[cut...]
                                            inner = inner[..<cut]
                                        }
                                    }
                                    if !inner.isEmpty, isPunct(inner.first), isLetter(before) {
                                        var cut = inner.startIndex
                                        var movedPunct = false
                                        while cut < inner.endIndex {
                                            let ch = inner[cut]
                                            guard isPunct(ch) else { break }
                                            if (ch == "!" || ch == "["), let span = markdownSpanStarting(at: cut, in: inner) {
                                                if movedPunct {
                                                    break
                                                }
                                                if span.isImage {
                                                    cut = span.end
                                                    while cut < inner.endIndex, inner[cut] == " " || inner[cut] == "\t" {
                                                        cut = inner.index(after: cut)
                                                    }
                                                    movedImage = true
                                                }
                                                break
                                            }
                                            cut = inner.index(after: cut)
                                            movedPunct = true
                                        }
                                        if cut > inner.startIndex {
                                            lead = inner[..<cut]
                                            inner = inner[cut...]
                                        }
                                    }
                                    if (!lead.isEmpty || !trail.isEmpty) {
                                        if !inner.isEmpty,
                                           inner.first?.isWhitespace == false, inner.last?.isWhitespace == false {
                                            if out == nil {
                                                var buf = ""
                                                buf.reserveCapacity(utf8.count)
                                                out = buf
                                            }
                                            out!.append(contentsOf: text[emitCursor..<openStart])
                                            out!.append(contentsOf: lead)
                                            out!.append("**")
                                            out!.append(contentsOf: inner)
                                            out!.append("**")
                                            out!.append(contentsOf: trail)
                                            emitCursor = closeEnd
                                        } else if inner.isEmpty, movedImage {
                                            // Bold span contained only inline image(s) (e.g. `**$H$**这样`):
                                            // drop the non-flanking `**` so the image renders instead of literal `**`.
                                            if out == nil {
                                                var buf = ""
                                                buf.reserveCapacity(utf8.count)
                                                out = buf
                                            }
                                            out!.append(contentsOf: text[emitCursor..<openStart])
                                            out!.append(contentsOf: lead)
                                            out!.append(contentsOf: trail)
                                            emitCursor = closeEnd
                                        }
                                    }
                                }
                                i = closeEnd
                            } else if j == innerStart {
                                i = n1
                            } else {
                                i = j1
                            }
                            break
                        }
                        j = utf8.index(after: j)
                    }
                    if !closed && j >= end { break }
                    continue
                }
            }
            i = utf8.index(after: i)
        }

        guard var result = out else { return text }
        result.append(contentsOf: text[emitCursor...])
        return result
    }

    private static func isPunct(_ c: Character?) -> Bool { c.map { $0.isPunctuation || $0.isSymbol } ?? false }
    private static func isLetter(_ c: Character?) -> Bool { c.map { !$0.isWhitespace && !isPunct($0) } ?? false }

    /// Matches a Markdown inline image `![alt](url)` or link `[label](url)` ending
    /// at `end` inside `s`, respecting balanced parentheses inside the URL.
    private static func markdownSpanEnding(at end: String.Index, in s: Substring) -> (start: String.Index, isImage: Bool)? {
        guard end > s.startIndex else { return nil }
        var p = s.index(before: end)
        guard s[p] == ")" else { return nil }
        var depth = 1
        while p > s.startIndex && depth > 0 {
            p = s.index(before: p)
            let c = s[p]
            if c == "\n" { return nil }
            if c == ")" { depth += 1 } else if c == "(" { depth -= 1 }
        }
        guard depth == 0, p > s.startIndex else { return nil }
        var b = s.index(before: p)
        guard s[b] == "]" else { return nil }
        while b > s.startIndex {
            b = s.index(before: b)
            let c = s[b]
            if c == "\n" || c == "]" { return nil }
            if c == "[" {
                if b > s.startIndex {
                    let before = s.index(before: b)
                    if s[before] == "!" { return (before, true) }
                }
                return (b, false)
            }
        }
        return nil
    }

    /// Matches a Markdown inline image `![alt](url)` or link `[label](url)` starting
    /// at `start` inside `s`, respecting balanced parentheses inside the URL.
    private static func markdownSpanStarting(at start: String.Index, in s: Substring) -> (end: String.Index, isImage: Bool)? {
        guard start < s.endIndex else { return nil }
        let isImage: Bool
        let bracket: String.Index
        if s[start] == "!" {
            let next = s.index(after: start)
            guard next < s.endIndex, s[next] == "[" else { return nil }
            isImage = true
            bracket = next
        } else if s[start] == "[" {
            isImage = false
            bracket = start
        } else {
            return nil
        }
        var p = s.index(after: bracket)
        while p < s.endIndex {
            let c = s[p]
            if c == "\n" || c == "[" { return nil }
            if c == "]" { break }
            p = s.index(after: p)
        }
        guard p < s.endIndex, s[p] == "]" else { return nil }
        let openParen = s.index(after: p)
        guard openParen < s.endIndex, s[openParen] == "(" else { return nil }
        var depth = 1
        var q = s.index(after: openParen)
        while q < s.endIndex && depth > 0 {
            let c = s[q]
            if c == "\n" { return nil }
            if c == "(" { depth += 1 } else if c == ")" { depth -= 1 }
            q = s.index(after: q)
        }
        guard depth == 0 else { return nil }
        return (q, isImage)
    }
}
private enum Footnotes {
    nonisolated(unsafe) private static let definition = #/^ {0,3}\[\^([^\]\s]+)\]:[ \t]?(.*)$/#
    nonisolated(unsafe) private static let reference = #/\[\^([^\]\s]+)\](?!:)/#

    static func extract(_ parts: [MarkdownPart]) -> ([MarkdownPart], String) {
        var defs: [(id: String, body: String)] = []
        var kept: [MarkdownPart] = []
        var lastWasDef = false
        for part in parts {
            let line = part.source
            if part.code == nil, let m = line.wholeMatch(of: definition) {
                defs.append((String(m.output.1), String(m.output.2)))
                lastWasDef = true
                continue
            }
            // An indented line right under a definition continues it.
            if lastWasDef, part.code == nil, line.hasPrefix("  "), !line.trimmingCharacters(in: .whitespaces).isEmpty {
                defs[defs.count - 1].body += " " + line.trimmingCharacters(in: .whitespaces)
                continue
            }
            lastWasDef = false
            kept.append(part)
        }
        guard !defs.isEmpty else { return (parts, "") }
        let known = Set(defs.map(\.id))
        var order: [String] = []
        let out = kept.map { part -> MarkdownPart in
            guard part.code == nil, part.source.contains("[^") else { return part }
            let numbered = InlineHTML.outsideCode(String(part.source)) { seg in
                seg.replacing(reference) { m in
                    let id = String(m.output.1)
                    guard known.contains(id) else { return String(m.output.0) }
                    if !order.contains(id) { order.append(id) }
                    return superscript(order.firstIndex(of: id)! + 1)
                }
            }
            return MarkdownPart(source: Substring(numbered))
        }
        for d in defs where !order.contains(d.id) { order.append(d.id) }
        let bodies = Dictionary(defs.map { ($0.id, $0.body) }, uniquingKeysWith: { a, _ in a })
        let notes = order.enumerated().map { "\($0.offset + 1). \(bodies[$0.element] ?? "")" }.joined(separator: "\n")
        return (out, notes)
    }

    static func superscript(_ n: Int) -> String {
        let digits: [Character] = ["⁰", "¹", "²", "³", "⁴", "⁵", "⁶", "⁷", "⁸", "⁹"]
        return String(String(n).compactMap { $0.wholeNumberValue.map { digits[$0] } })
    }
}

/// `[label]: url` definitions. The text is split at blank lines before
/// cmark sees it, so a definition sits in a block of its own and every
/// `[text][label]` elsewhere printed as brackets: each block that might
/// use one gets the definitions appended (they draw nothing).
private enum LinkDefinitions {
    nonisolated(unsafe) private static let line = #/^ {0,3}\[[^\]\^\n][^\]\n]*\]:[ \t]*\S+.*$/#

    static func isDefinition(_ s: Substring) -> Bool { s.wholeMatch(of: line) != nil }

    static func collect(_ parts: [MarkdownPart]) -> [String] {
        parts.compactMap { part in
            guard part.code == nil, isDefinition(part.source) else { return nil }
            return String(part.source)
        }
    }
}
enum TeXProse {
    static func isProse(_ text: some StringProtocol) -> Bool {
        let s = String(text)
        if s.contains(where: { "\\^_{}=+<>|&$".contains($0) }) { return false }
        var run = 0
        for u in s.unicodeScalars {
            if spaceless(u) {
                run += 1
                if run >= 2 { return true }
            } else {
                run = 0
            }
        }
        var words = 0, three = false
        for field in s.split(whereSeparator: { $0.isWhitespace }) {
            var letters = 0
            for u in trimPunct(field.unicodeScalars) {
                if isLetter(u) {
                    letters += 1
                } else if u != "'" && u != "-" && u != "\u{2019}" {
                    letters = 0 // sin(x), 2x: no word
                    break
                }
            }
            if letters >= 4 { return true }
            if letters >= 2 { words += 1; three = three || letters == 3 }
        }
        return words >= 2 && three
    }

    /// Whether a line beginning \\[ opens display math: not when prose
    /// follows the bracket.
    static func opensBracketMath(_ bare: String) -> Bool {
        guard bare.hasPrefix("\\[") else { return false }
        var body = bare.dropFirst(2)
        if let r = body.range(of: "\\]") { body = body[..<r.lowerBound] }
        return !isProse(body)
    }

    private static func isLetter(_ u: Unicode.Scalar) -> Bool {
        switch u.properties.generalCategory {
        case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter: return true
        default: return false
        }
    }

    private static func isPunct(_ u: Unicode.Scalar) -> Bool {
        switch u.properties.generalCategory {
        case .connectorPunctuation, .dashPunctuation, .openPunctuation, .closePunctuation,
             .initialPunctuation, .finalPunctuation, .otherPunctuation: return true
        default: return false
        }
    }

    private static func trimPunct(_ s: Substring.UnicodeScalarView) -> Substring.UnicodeScalarView {
        var s = s
        while let f = s.first, isPunct(f) { s.removeFirst() }
        while let l = s.last, isPunct(l) { s.removeLast() }
        return s
    }

    /// Han, kana and Hangul: scripts written without spaces between words.
    private static func spaceless(_ u: Unicode.Scalar) -> Bool {
        guard isLetter(u) else { return false }
        switch u.value {
        case 0x3040...0x30FF, 0x31F0...0x31FF, 0xFF66...0xFF9F, // kana
             0x3400...0x4DBF, 0x4E00...0x9FFF, 0xF900...0xFAFF, 0x20000...0x323AF, // Han
             0x1100...0x11FF, 0x3130...0x318F, 0xAC00...0xD7AF: // Hangul
            return true
        default:
            return false
        }
    }
}

private enum InlineHTML {
    static func outsideCode(_ line: String, _ transform: (String) -> String) -> String {
        guard line.contains("`") else { return transform(line) }
        return line.split(separator: "`", omittingEmptySubsequences: false).enumerated()
            .map { $0.offset.isMultiple(of: 2) ? transform(String($0.element)) : String($0.element) }
            .joined(separator: "`")
    }

}
