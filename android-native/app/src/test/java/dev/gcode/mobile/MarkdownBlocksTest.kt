package dev.gcode.mobile

import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.Text
import org.commonmark.ext.task.list.items.TaskListItemMarker
import org.junit.Assert.*
import org.junit.Test

class MarkdownBlocksTest {
    @Test fun streamingOnlyRetainsAnAlreadyRenderedPrefix() {
        val original = "## 工作区\n\n<details><summary>文件清单</summary>\n\n**甲**\n\n</details>\n\n正在扫描。"
        val layout = MarkdownSplitter.layout(original, null)
        val initial = requireNotNull(layout.visibleIn(original))
        assertEquals("文件清单", (initial[1].kind as MdKind.Details).label)
        assertSame(initial, layout.visibleIn(original + "新内容"))
        assertNull(layout.visibleIn(original.dropLast(1)))
        assertNull(layout.visibleIn(original.replace("甲", "乙")))
        assertNull(layout.visibleIn(""))
        val next = original + "文件。"
        val updated = MarkdownSplitter.layout(next, layout).blocks
        assertEquals(initial[1], updated[1])
        assertEquals("正在扫描。文件。", updated.last().text)
        assertEquals("详情", (MarkdownSplitter.split("<details>内容</details>").single().kind as MdKind.Details).label)
    }

    @Test fun onlyAnAppendCanReuseFinalBlocks() {
        val prefix = "前言".repeat(260) + "\n\n- 第一项\n\n"
        val source = prefix + "后续\n\n末尾\n\n更新\n"
        val original = MarkdownSplitter.layout(source, null)
        val next = MarkdownSplitter.layout(source + "正文", original)
        assertSame(original.blocks.first(), next.blocks.first())
        assertEquals(MarkdownSplitter.split(source + "正文"), next.blocks)
        for (text in listOf(
            prefix + "  补充说明\n\n末尾\n\n后续\n",
            source.dropLast(4), source + "\n[^a]: 脚注", source + "\n[标题]: /doc",
            source.replace("\n", "\r\n"), "其他消息", "",
        )) {
            assertEquals(MarkdownSplitter.split(text), MarkdownSplitter.layout(text, original).blocks)
        }
    }

    @Test fun taskMarkersAreDistinctFromOrdinaryListItemsAndBodyText() {
        val list = MarkdownParse.parse("- [x] 构建已通过\n- [ ] 复核回归测试\n- 普通事项").firstChild
        val done = list.firstChild.firstChild as TaskListItemMarker
        val pending = list.firstChild.next.firstChild as TaskListItemMarker
        assertTrue(done.isChecked)
        assertFalse(pending.isChecked)
        assertEquals("构建已通过", (done.next.firstChild as Text).literal)
        assertEquals("复核回归测试", (pending.next.firstChild as Text).literal)
        assertEquals("普通事项", (list.lastChild.firstChild.firstChild as Text).literal)
    }

    @Test fun codePanelGetsLiteralTextAndOnlyProseGetsRewritten() {
        val prose = "**示例。**后续"
        val literal = "$prose\nC:\\Users\\me\\.config\n表格\n|a|b|\n|---|---|\n\n"
        for (marker in listOf("~~~", "```", "````", "~~~~")) {
            val source = marker + "md\n" + literal + "\n" + marker
            // The raw parser is also used inside disclosures and alerts.
            val parsed = MarkdownParse.parse("$source\n$prose")
            val code = parsed.firstChild as FencedCodeBlock
            assertEquals("md", code.info)
            assertEquals("$literal\n", code.literal)
            val strong = code.next.firstChild as StrongEmphasis
            assertEquals("示例", (strong.firstChild as Text).literal)
            assertEquals("。后续", (strong.next as Text).literal)
            assertEquals(MarkdownBlock(0, literal, MdKind.Code("md")), MarkdownSplitter.split(source).single())
        }
    }

    @Test fun shortMixedAndDecoratedLinesStayInTheOpenFenceAtEveryPrefix() {
        for (c in listOf('`', '~')) {
            val marker = c.toString().repeat(4)
            val other = if (c == '`') "~~~~" else "````"
            val lines = listOf("甲", marker.dropLast(1), "[^one]: 内部", other, "[^two]: 内部",
                marker + other, "$marker $c", "$marker suffix", "    $marker", "乙")
            var source = marker + "text"
            val body = mutableListOf<String>()
            var layout = MarkdownSplitter.layout(source, null)
            for (line in lines) {
                body.add(line)
                source += "\n$line"
                layout = MarkdownSplitter.layout(source, layout)
                val streamed = layout.blocks.single()
                assertTrue(streamed.isCode)
                assertEquals(body.joinToString("\n"), streamed.text)
            }
            for (close in listOf(marker, "   $marker$c\t ")) {
                val complete = "$source\n$close"
                val only = MarkdownSplitter.split(complete).single()
                assertTrue(only.isCode)
                assertEquals(lines.joinToString("\n"), only.text)
                assertEquals(listOf(only), MarkdownSplitter.layout(complete, layout).blocks)
                val crlf = MarkdownSplitter.split("$complete\n结束".replace("\n", "\r\n"))
                assertEquals(listOf(only, MarkdownBlock(1, "结束", MdKind.Prose)), crlf)
            }
        }
    }

    @Test fun onlyExternalDefinitionsAndReferencesParticipate() {
        val body = "甲\n~~~\n[^out] [x][id]\n[^in]: 内部\n[id]: /inside\n乙"
        val source = "~~~~\n$body\n~~~~\n正文[^out] [x][id]\n\n[^out]: 外部\n[id]: /outside"
        val blocks = MarkdownSplitter.split(source)
        assertEquals(listOf(body, "正文¹ [x][id]\n\n[id]: /outside", "1. 外部"), blocks.map { it.text })
        assertTrue(blocks.first().isCode)
        assertEquals(MdKind.Footnotes, blocks.last().kind)
    }

    @Test fun streamingCannotFreezeBlankLinesInsideLongCode() {
        for (m in listOf("````", "~~~~")) {
            val prefix = "p".repeat(520) + "\n\n前文\n\n段落\n\n"
            val body = "甲\n" + m.dropLast(1) + "\n\n一\n\n二\n\n三\n\n四\n\n乙"
            val open = prefix + m + "\n" + body
            var layout = MarkdownSplitter.layout(prefix, null)
            for (suffix in listOf("", "\n尾", "\n尾\n$m", "\n尾\n$m\n正文")) {
                layout = MarkdownSplitter.layout(open + suffix, layout)
                val stream = layout.blocks
                assertEquals(MarkdownSplitter.split(open + suffix), stream)
                assertEquals(body + if (suffix.isEmpty()) "" else "\n尾", stream.single { it.isCode }.text)
            }
        }
    }

    @Test fun respectsIndentAndRejectsBackticksInBacktickInfo() {
        val code = MarkdownSplitter.split("  ```kotlin\n a\n   b  \n```").single()
        assertEquals("a\n b  ", code.text)
        assertTrue(code.isCode)
        assertFalse(MarkdownSplitter.split("```a`b\n正文").single().isCode)
        assertFalse(MarkdownSplitter.split("    ~~~\n正文").single().isCode)
        assertEquals("", MarkdownSplitter.split("~~~\n~~~").single().text)
    }

    @Test fun nestedCodeInDetailsKeepsTagsPathsAndTableRows() {
        val literal = "~~~\n<summary>保留</summary>\n</details>\n**示例。**后续\nC:\\Users\\me\\.config\n表格\n|a|b|\n|---|---|"
        val code = "~~~~\n$literal\n~~~~"
        val source = "<details><summary> <b>标题</b> </summary>\n$code\n</details>"
        val details = MarkdownSplitter.split(source).single()
        assertEquals(MarkdownBlock(0, code, MdKind.Details("标题")), details)
        val parsed = MarkdownParse.parse(details.text).firstChild as FencedCodeBlock
        assertEquals("$literal\n", parsed.literal)
    }
}
