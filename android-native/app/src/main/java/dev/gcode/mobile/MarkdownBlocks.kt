// Adapted from Alma e5e84ba58, MIT. See resources/licenses/alma/MIT.txt.
package dev.gcode.mobile

sealed interface MdKind {
    data object Prose : MdKind
    data class Code(val language: String) : MdKind
    /** `$$…$$` or `\[…\]`; the text is the LaTeX. */
    data object Math : MdKind
    /** `> [!NOTE]`…; the text is the quote's body. */
    data class Alert(val kind: String) : MdKind
    /** `<details>`; the text is what it folds. */
    data class Details(val summary: String) : MdKind {
        val label: String get() = summary.ifBlank { "详情" }
    }
    /** The footnotes, as a markdown ordered list. */
    data object Footnotes : MdKind
}

data class MarkdownBlock(val id: Int, val text: String, val kind: MdKind) {
    val isCode: Boolean get() = kind is MdKind.Code
}

internal class MarkdownLayout(private val source: String) {
    private val blocks = MarkdownSplitter.split(source)

    fun visibleIn(text: String): List<MarkdownBlock>? =
        blocks.takeIf { source === text || text.startsWith(source) }
}

// A fence is a single unit before footnotes, link definitions or prose rewrites run.
internal class MarkdownPart(val source: String, val code: Code? = null) {
    class Code(val language: String, val literal: String)

    companion object {
        private val opener = Regex("""^( {0,3})(`{3,}|~{3,})(.*)$""", RegexOption.DOT_MATCHES_ALL)
        private val closer = Regex("""^ {0,3}(`{3,}|~{3,})[ \t]*$""")

        fun scan(raw: String): List<MarkdownPart> {
            val lines = raw.lines()
            val parts = ArrayList<MarkdownPart>()
            var i = 0
            while (i < lines.size) {
                val start = i
                val line = lines[i++]
                val match = opener.matchEntire(line)
                if (match == null || (match.groupValues[2][0] == '`' && '`' in match.groupValues[3])) {
                    parts.add(MarkdownPart(line))
                    continue
                }
                val (spaces, marker, info) = match.destructured
                while (i < lines.size) {
                    val run = closer.matchEntire(lines[i])?.groupValues?.get(1)
                    if (run != null && run.startsWith(marker)) break
                    i++
                }
                val literal = lines.subList(start + 1, i).joinToString("\n") { body ->
                    var indent = 0
                    while (indent < spaces.length && body.getOrNull(indent) == ' ') indent++
                    body.substring(indent)
                }
                if (i < lines.size) i++
                val source = lines.subList(start, i).joinToString("\n")
                parts.add(MarkdownPart(source, Code(info.trim(' ', '\t'), literal)))
            }
            return parts
        }

        fun transformProse(text: String, transform: (String) -> String): String {
            if ("```" !in text && "~~~" !in text) return transform(text)
            val parts = scan(text)
            val out = mutableListOf<String>()
            var start = 0
            fun appendProse(end: Int) {
                if (start < end) out.add(transform(parts.subList(start, end).joinToString("\n") { it.source }))
            }
            for ((i, part) in parts.withIndex()) {
                if (part.code == null) continue
                appendProse(i)
                out.add(part.source)
                start = i + 1
            }
            appendProse(parts.size)
            return out.joinToString("\n")
        }
    }
}

object MarkdownSplitter {
    private val alertHead = Regex("""^ {0,3}> ?\[!(NOTE|TIP|IMPORTANT|WARNING|CAUTION)\][ \t]*(.*)$""", RegexOption.IGNORE_CASE)
    private val listItem = Regex("""^ {0,3}([-*+]|\d{1,9}[.)])[ \t]""")
    private val summaryTag = Regex("""<summary[^>]*>(.*?)</summary>""", setOf(RegexOption.IGNORE_CASE, RegexOption.DOT_MATCHES_ALL))
    private val detailsTag = Regex("""</?details[^>]*>""", RegexOption.IGNORE_CASE)
    private val anyTag = Regex("""<[^>]+>""")

    private sealed interface Mode {
        data object Prose : Mode
        data class Math(val close: String) : Mode
        data class Details(val depth: Int) : Mode
    }

    /**
     * Split on blank lines outside fenced code. Fences stay intact even
     * while the closing ``` has not streamed in yet; so do `$$` math and
     * `<details>`, which may hold blank lines. A list's indented
     * continuation after a blank line stays with its list.
     */
    fun split(raw: String): List<MarkdownBlock> = split(raw, null)

    private fun split(raw: String, onCut: ((Int, Int) -> Unit)?): List<MarkdownBlock> {
        val parts = MarkdownPart.scan(raw)
        val (content, notes) = if ("[^" in raw) Footnotes.extract(parts) else parts to ""
        val definitions = if ("]:" in raw) LinkDefinitions.collect(content) else emptyList()
        val blocks = mutableListOf<MarkdownBlock>()
        val current = mutableListOf<String>()
        var mode: Mode = Mode.Prose

        fun add(kind: MdKind, body: String) { blocks.add(MarkdownBlock(blocks.size, body, kind)) }
        /** The block's text with the link definitions it may need. */
        fun linked(body: String): String =
            if (definitions.isEmpty() || !body.contains(']')) body else body + "\n\n" + definitions.joinToString("\n")
        // The last prose block's text before `linked` appended definitions,
        // so a merged continuation lands above them, inside the list.
        var lastProse = ""
        fun flushProse() {
            val joined = current.joinToString("\n").trim { it == '\n' || it == '\r' }
            current.clear()
            if (joined.isEmpty()) return
            val lines = joined.split("\n")
            if (lines.all { LinkDefinitions.isDefinition(it) }) return
            alertHead.matchEntire(lines.first())?.let { head ->
                val inline = head.groupValues[2].trim()
                val rest = lines.drop(1).map { l ->
                    val t = l.trimStart(' ')
                    if (!t.startsWith(">")) l else t.substring(1).let { if (it.startsWith(" ")) it.substring(1) else it }
                }
                add(MdKind.Alert(head.groupValues[1].uppercase()), linked(((if (inline.isEmpty()) emptyList() else listOf(inline)) + rest).joinToString("\n")))
                return
            }
            // An indented paragraph after a blank line, under a list, is that
            // list item's next paragraph (commonmark would read it as an
            // indented code block if it stood alone).
            val last = blocks.lastOrNull()
            if ((lines.first().startsWith("  ") || lines.first().startsWith("\t")) && last != null && last.kind == MdKind.Prose &&
                last.text.split("\n").any { listItem.containsMatchIn(it) }
            ) {
                lastProse += "\n\n" + joined
                blocks[blocks.size - 1] = MarkdownBlock(last.id, linked(lastProse), MdKind.Prose)
                return
            }
            lastProse = joined
            add(MdKind.Prose, linked(joined))
        }
        fun flushMath() {
            var latex = current.joinToString("\n").trim()
            current.clear()
            for ((open, close) in listOf("$$" to "$$", "\\[" to "\\]")) {
                if (!latex.startsWith(open)) continue
                latex = latex.substring(open.length)
                if (latex.endsWith(close)) latex = latex.dropLast(close.length)
                break
            }
            add(MdKind.Math, latex.trim())
        }
        fun flushDetails() {
            val source = current.joinToString("\n")
            current.clear()
            var title: String? = null
            val joined = MarkdownPart.transformProse(source) { prose ->
                var body = prose
                if (title == null) summaryTag.find(body)?.let { m ->
                    title = m.groupValues[1].replace(anyTag, "").trim()
                    body = body.removeRange(m.range)
                }
                body.replace(detailsTag, "")
            }
            add(MdKind.Details(title.orEmpty()), linked(joined.trim()))
        }
        fun detailsDepth(line: String): Int = detailsTag.findAll(line).sumOf { if (it.value.startsWith("</")) -1 else 1 }.toInt()

        var offset = 0
        for (part in content) {
            val line = part.source
            offset += line.length + 1
            if (part.code != null) {
                if (mode == Mode.Prose) {
                    flushProse()
                    add(MdKind.Code(part.code.language), part.code.literal)
                } else {
                    current.add(line)
                }
                continue
            }
            val trimmed = line.trimStart(' ')
            when (val m = mode) {
                is Mode.Math -> {
                    current.add(line)
                    if (trimmed.trim().endsWith(m.close)) { mode = Mode.Prose; flushMath() }
                    continue
                }
                is Mode.Details -> {
                    current.add(line)
                    val d = m.depth + detailsDepth(line)
                    if (d <= 0) { mode = Mode.Prose; flushDetails() } else mode = Mode.Details(d)
                    continue
                }
                Mode.Prose -> {}
            }
            val bare = trimmed.trim { it == ' ' || it == '\t' }
            if (bare.startsWith("$$") || TeXProse.opensBracketMath(bare)) {
                val close = if (bare.startsWith("$$")) "$$" else "\\]"
                flushProse()
                current.add(line)
                if (bare.length >= 4 && bare.substring(2).endsWith(close)) flushMath() else mode = Mode.Math(close)
                continue
            }
            if (trimmed.lowercase().startsWith("<details")) {
                flushProse()
                current.add(line)
                val d = detailsDepth(line)
                if (d <= 0) flushDetails() else mode = Mode.Details(d)
                continue
            }
            if (bare.isEmpty()) {
                flushProse()
                if (onCut != null && offset < raw.length && raw[offset] !in " \t\n") {
                    onCut(offset, blocks.size)
                }
            } else current.add(line)
        }
        when (mode) {
            Mode.Prose -> flushProse()
            is Mode.Math -> flushMath()
            is Mode.Details -> flushDetails()
        }
        if (notes.isNotEmpty()) add(MdKind.Footnotes, notes)
        return blocks
    }

    /**
     * Incremental streaming split: caches the finalized prefix of top-level
     * blocks (leaving the last 2 blocks unfrozen so list continuations and
     * open fences stay exact) and only re-splits the small tail when a new
     * delta appends to the same reply without footnotes or reference links.
     */
    private class StreamState(
        val prefix: String,
        val safeBlocks: List<MarkdownBlock>,
    )

    @Volatile
    private var lastStream: StreamState? = null

    fun splitStreaming(raw: String): List<MarkdownBlock> {
        if (raw.length < 512 || '\r' in raw || "[^" in raw || "]:" in raw) {
            lastStream = null
            return split(raw)
        }
        val prev = lastStream?.takeIf { raw.startsWith(it.prefix) }
        val start = prev?.prefix?.length ?: 0
        val frozen = prev?.safeBlocks.orEmpty()
        val cuts = ArrayDeque<Pair<Int, Int>>()
        val tail = split(raw.substring(start)) { end, count ->
            cuts.addLast(end to count)
            if (cuts.size > 3) cuts.removeFirst()
        }
        val blocks = if (frozen.isEmpty()) tail else frozen + tail.map { it.copy(id = it.id + frozen.size) }
        if (cuts.size == 3) {
            val (end, count) = cuts.first()
            lastStream = StreamState(raw.substring(0, start + end), blocks.take(frozen.size + count))
        } else {
            lastStream = prev
        }
        return blocks
    }
}

/**
 * CommonMark refuses to close a `**` run whose inner edge is punctuation
 * and whose outer neighbour is a letter — the shape of most CJK sentences:
 * `**…下注。**这是` renders with literal asterisks. The desktop re-emphasizes
 * the leftovers after parsing (cjkStrongFallback.ts); before parsing the edge
 * punctuation steps outside the markers, which makes the run flank legally.
 * Code spans are left alone.
 */
object CJKStrong {
    /** Single-pass scanner equivalent to regex `\*\*([^\n*`]+?)\*\*` over even
     *  backtick segments; returns `text` untouched with zero allocations when
     *  no flanking punctuation needs adjustment. */
    fun rescue(text: String): String {
        val len = text.length
        if (len < 5 || text.indexOf("**") < 0) return text
        var out: StringBuilder? = null
        var emitCursor = 0
        var inCode = false
        var segStart = 0
        var i = 0
        while (i < len) {
            val ch = text[i]
            if (ch == '`') {
                inCode = !inCode
                i += 1
                if (!inCode) segStart = i
                continue
            }
            if (!inCode && ch == '*' && i + 1 < len && text[i + 1] == '*') {
                val openStart = i
                val innerStart = i + 2
                var j = innerStart
                var closed = false
                while (j < len) {
                    val cj = text[j]
                    if (cj == '\n' || cj == '`') {
                        i = j
                        break
                    }
                    if (cj == '*') {
                        if (j > innerStart && j + 1 < len && text[j + 1] == '*') {
                            closed = true
                            val closeEnd = j + 2
                            val f = text[innerStart]
                            val l = text[j - 1]
                            if (!f.isWhitespace() && !l.isWhitespace()) {
                                val before = if (openStart > segStart) text[openStart - 1] else null
                                val after = if (closeEnd < len && text[closeEnd] != '`') text[closeEnd] else null
                                var inStart = innerStart
                                var inEnd = j
                                if (isPunct(text[inEnd - 1]) && isLetter(after)) {
                                    var cut = inEnd
                                    while (cut > inStart && isPunct(text[cut - 1])) cut -= 1
                                    inEnd = cut
                                }
                                if (inStart < inEnd && isPunct(text[inStart]) && isLetter(before)) {
                                    var cut = inStart
                                    while (cut < inEnd && isPunct(text[cut])) cut += 1
                                    inStart = cut
                                }
                                if ((inStart > innerStart || inEnd < j) && inStart < inEnd &&
                                    !text[inStart].isWhitespace() && !text[inEnd - 1].isWhitespace()
                                ) {
                                    val sb = out ?: StringBuilder(len).also { out = it }
                                    sb.append(text, emitCursor, openStart)
                                    if (inStart > innerStart) sb.append(text, innerStart, inStart)
                                    sb.append("**")
                                    sb.append(text, inStart, inEnd)
                                    sb.append("**")
                                    if (inEnd < j) sb.append(text, inEnd, j)
                                    emitCursor = closeEnd
                                }
                            }
                            i = closeEnd
                        } else if (j == innerStart) {
                            i = openStart + 1
                        } else {
                            i = j + 1
                        }
                        break
                    }
                    j += 1
                }
                if (!closed && j >= len) break
                continue
            }
            i += 1
        }
        val sb = out ?: return text
        sb.append(text, emitCursor, len)
        return sb.toString()
    }

    private fun isPunct(c: Char?): Boolean {
        if (c == null) return false
        return when (Character.getType(c).toByte()) {
            Character.CONNECTOR_PUNCTUATION, Character.DASH_PUNCTUATION, Character.START_PUNCTUATION,
            Character.END_PUNCTUATION, Character.INITIAL_QUOTE_PUNCTUATION, Character.FINAL_QUOTE_PUNCTUATION,
            Character.OTHER_PUNCTUATION, Character.MATH_SYMBOL, Character.CURRENCY_SYMBOL,
            Character.MODIFIER_SYMBOL, Character.OTHER_SYMBOL -> true
            else -> false
        }
    }

    private fun isLetter(c: Char?): Boolean = c != null && !c.isWhitespace() && !isPunct(c)
}

/** [transform] applied to the parts of [line] outside `code spans`. */
internal fun outsideCode(line: String, transform: (String) -> String): String {
    if (line.indexOf('`') < 0) return transform(line)
    return line.split("`").mapIndexed { i, s -> if (i % 2 == 0) transform(s) else s }.joinToString("`")
}

/**
 * Footnotes: `[^id]` becomes a superscript number and the `[^id]: …` lines
 * move to a list at the end, numbered in order of first mention. A
 * reference with no definition (yet, while streaming) stays as written,
 * the way GitHub leaves it.
 */
private object Footnotes {
    private val definition = Regex("""^ {0,3}\[\^([^\]\s]+)\]:[ \t]?(.*)$""")
    private val reference = Regex("""\[\^([^\]\s]+)\](?!:)""")

    fun extract(parts: List<MarkdownPart>): Pair<List<MarkdownPart>, String> {
        val defs = mutableListOf<Pair<String, String>>()
        val kept = mutableListOf<MarkdownPart>()
        var lastWasDef = false
        for (part in parts) {
            val line = part.source
            val m = if (part.code == null) definition.matchEntire(line) else null
            if (m != null) {
                defs.add(m.groupValues[1] to m.groupValues[2])
                lastWasDef = true
                continue
            }
            // An indented line right under a definition continues it.
            if (lastWasDef && part.code == null && line.startsWith("  ") && line.isNotBlank()) {
                val (id, body) = defs.last()
                defs[defs.size - 1] = id to "$body ${line.trim()}"
                continue
            }
            lastWasDef = false
            kept.add(part)
        }
        if (defs.isEmpty()) return parts to ""
        val known = defs.map { it.first }.toSet()
        val order = mutableListOf<String>()
        val out = kept.map { part ->
            if (part.code != null || "[^" !in part.source) return@map part
            MarkdownPart(outsideCode(part.source) { seg ->
                reference.replace(seg) { m ->
                    val id = m.groupValues[1]
                    if (id !in known) m.value
                    else {
                        if (id !in order) order.add(id)
                        superscript(order.indexOf(id) + 1)
                    }
                }
            })
        }
        for ((id, _) in defs) if (id !in order) order.add(id)
        val bodies = LinkedHashMap<String, String>()
        for ((id, body) in defs) bodies.putIfAbsent(id, body)
        val notes = order.mapIndexed { i, id -> "${i + 1}. ${bodies[id] ?: ""}" }.joinToString("\n")
        return out to notes
    }

    fun superscript(n: Int): String {
        val digits = "⁰¹²³⁴⁵⁶⁷⁸⁹"
        return n.toString().map { digits[it - '0'] }.joinToString("")
    }
}

/**
 * `[label]: url` definitions. The text is split at blank lines before
 * commonmark sees it, so a definition sits in a block of its own and every
 * `[text][label]` elsewhere printed as brackets: each block that might use
 * one gets the definitions appended (they draw nothing).
 */
private object LinkDefinitions {
    private val line = Regex("""^ {0,3}\[[^\]^\n][^\]\n]*\]:[ \t]*\S+.*$""")

    fun isDefinition(s: String): Boolean = line.matches(s)

    fun collect(parts: List<MarkdownPart>): List<String> =
        parts.mapNotNull { part -> part.source.takeIf { part.code == null && isDefinition(it) } }
}
object TeXProse {
    private val spaceless = setOf(
        Character.UnicodeScript.HAN, Character.UnicodeScript.HIRAGANA,
        Character.UnicodeScript.KATAKANA, Character.UnicodeScript.HANGUL,
    )

    fun isProse(s: CharSequence): Boolean {
        if (s.any { it in "\\^_{}=+<>|&\$" }) return false
        var run = 0
        var i = 0
        while (i < s.length) {
            val cp = Character.codePointAt(s, i)
            if (Character.isLetter(cp) && Character.UnicodeScript.of(cp) in spaceless) {
                if (++run >= 2) return true
            } else {
                run = 0
            }
            i += Character.charCount(cp)
        }
        var words = 0
        var three = false
        for (field in s.split(Regex("\\s+"))) {
            val w = trimPunct(field)
            var letters = 0
            var j = 0
            while (j < w.length) {
                val cp = Character.codePointAt(w, j)
                if (Character.isLetter(cp)) {
                    letters++
                } else if (cp != '\''.code && cp != '-'.code && cp != 0x2019) {
                    letters = 0 // sin(x), 2x: no word
                    break
                }
                j += Character.charCount(cp)
            }
            if (letters >= 4) return true
            if (letters >= 2) {
                words++
                three = three || letters == 3
            }
        }
        return words >= 2 && three
    }

    /** Whether a line beginning \\[ opens display math: not when prose follows the bracket. */
    fun opensBracketMath(bare: String): Boolean {
        if (!bare.startsWith("\\[")) return false
        val body = bare.substring(2)
        val end = body.indexOf("\\]")
        return !isProse(if (end >= 0) body.substring(0, end) else body)
    }

    private fun isPunct(cp: Int): Boolean = when (Character.getType(cp).toByte()) {
        Character.CONNECTOR_PUNCTUATION, Character.DASH_PUNCTUATION, Character.START_PUNCTUATION,
        Character.END_PUNCTUATION, Character.INITIAL_QUOTE_PUNCTUATION, Character.FINAL_QUOTE_PUNCTUATION,
        Character.OTHER_PUNCTUATION -> true
        else -> false
    }

    private fun trimPunct(s: String): String {
        var a = 0
        var b = s.length
        while (a < b && isPunct(Character.codePointAt(s, a))) a += Character.charCount(Character.codePointAt(s, a))
        while (b > a && isPunct(Character.codePointBefore(s, b))) b -= Character.charCount(Character.codePointBefore(s, b))
        return s.substring(a, b)
    }
}
