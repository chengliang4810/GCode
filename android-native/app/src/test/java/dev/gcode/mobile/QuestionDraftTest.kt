package dev.gcode.mobile

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class QuestionDraftTest {
    private val frame = JSONObject("""
        {"SessionID":"a","CanControl":true,"Offline":false,"Error":"",
         "Question":{"id":"q","stopRunId":"run","resolved":false,"pages":[
          {"header":"方案","question":"选择方案","multiSelect":false,"options":[
           {"label":"A","description":"快速","preview":"示例 A"},{"label":"B","description":"完整"}]},
          {"header":"特性","question":"选择特性","multiSelect":true,"options":[
           {"label":"X","description":"特性 X"},{"label":"Y","description":"特性 Y"}]},
          {"header":"说明","question":"备注","multiSelect":false,"options":null}]}}
    """)
    private val drafts = QuestionDrafts(mutableMapOf())

    @Test fun textWinsPerPageAndClearingItRestoresPicksInPromptOrder() {
        drafts.receive(frame)
        val pages = requireNotNull(drafts["a"]).pages
        assertEquals("方案", pages[0].header)
        assertEquals("快速", pages[0].options[0].description)
        assertEquals("示例 A", pages[0].options[0].preview)
        assertTrue(pages[0].options[1].preview.isEmpty())
        assertTrue(pages[2].options.isEmpty())
        drafts.edit("a", "q", 0) { it.choose(1).choose(0).choose(0).copy(text = "　另一个方案  ") }
        drafts.edit("a", "q", 1) { it.choose(1).choose(0).copy(text = "\u0085\u00a0") }
        assertNull(drafts["a"]?.answers())
        drafts.edit("a", "q", 2) { it.copy(text = " \n\t　") }
        assertNull(drafts["a"]?.answers())
        drafts.edit("a", "q", 2) { it.copy(text = "  备注  ") }
        assertEquals("""[{"text":"另一个方案"},{"options":["X","Y"]},{"text":"备注"}]""",
            drafts["a"]?.answers().toString())
        drafts.edit("a", "q", 0) { it.copy(text = " \r") }
        drafts.edit("a", "q", 1) { it.choose(0) }
        assertEquals("""[{"options":["A"]},{"options":["Y"]},{"text":"备注"}]""",
            drafts["a"]?.answers().toString())
        drafts.edit("a", "q", 1) { it.choose(1) }
        assertNull(drafts["a"]?.answers())
    }

    @Test fun rejectsEmptyInvalidAndDuplicateSelectionsAndEscapesFreeText() {
        drafts.receive(frame)
        val page = requireNotNull(drafts["a"]).pages.first()
        assertNull(QuestionDraft("q", emptyList()).answers())
        assertNull(page.copy(selected = setOf(0, 1)).answer())
        assertNull(page.copy(selected = setOf(-1)).answer())
        assertNull(page.copy(selected = setOf(0, 1), multiple = true, options = List(2) { page.options.first() }).answer())
        val value = "换行\n\"引号\"与\\路径"
        val answer = requireNotNull(page.choose(0).copy(text = "\u0085$value　").answer())
        assertEquals(value, JSONObject(answer.toString()).getString("text"))
        assertFalse(answer.has("options"))
    }

    @Test fun draftsSurviveSwitchesButStayLocalToTheComputerAndSession() {
        drafts.receive(frame)
        drafts.edit("a", "q", 0) { it.choose(1) }
        drafts.edit("a", "q", 2) { it.copy(text = " 草稿 ") }
        val original = drafts["a"]
        val other = QuestionDrafts(mutableMapOf())
        other.receive(frame)
        assertTrue(requireNotNull(other["a"]).pages[0].selected.isEmpty())
        drafts.receive(JSONObject(frame.toString()).put("SessionID", "b"))
        drafts.edit("b", "q", 0) { it.choose(0) }
        drafts.receive(JSONObject("""{"SessionID":"","CanControl":true,"Question":null}"""))
        drafts.receive(JSONObject("""{"SessionID":"a","CanControl":true,"Offline":true}"""))
        drafts.receive(JSONObject("""{"SessionID":"a","CanControl":true,"Error":"中断"}"""))
        drafts.receive(JSONObject("""{"SessionID":"a","CanControl":false}"""))
        drafts.receive(JSONObject(frame.toString()))
        assertSame(original, drafts["a"])
        assertEquals(setOf(1), drafts["a"]?.pages?.first()?.selected)
        assertEquals(" 草稿 ", drafts["a"]?.pages?.last()?.text)
        assertEquals(setOf(0), drafts["b"]?.pages?.first()?.selected)
    }

    @Test fun lateFramesAndReceiptsCannotReopenOrOverwriteAQuestion() {
        drafts.receive(frame)
        drafts.edit("a", "q", 0) { it.choose(1) }
        val previous = JSONObject(frame.toString())
        frame.getJSONObject("Question").put("id", "next")
        drafts.receive(frame)
        drafts.finish("a", "q")
        drafts.edit("a", "q", 0) { it.choose(0) }
        assertTrue(requireNotNull(drafts["a"]).pages[0].selected.isEmpty())
        drafts.edit("a", "next", 0) { it.choose(1) }
        val next = drafts["a"]
        drafts.receive(previous)
        assertSame(next, drafts["a"])
        drafts.finish("a", "next")
        assertNull(drafts["a"])
        drafts.receive(frame)
        assertNull(drafts["a"])
    }

    @Test fun hostResolutionStopAndOtherSessionUpdatesRetireThePrompt() {
        val resolved = JSONObject(frame.toString())
        resolved.getJSONObject("Question").put("resolved", true)
        for (closed in listOf(
            resolved,
            JSONObject("""{"SessionID":"a","CanControl":true,"Question":null}"""),
            JSONObject("""{"SessionID":"b","CanControl":true,"Sessions":[{"ID":"a","Status":"working"}]}"""),
        )) {
            val computer = QuestionDrafts(mutableMapOf())
            computer.receive(frame)
            computer.edit("a", "q", 0) { it.choose(1) }
            computer.receive(closed)
            assertNull(computer["a"])
            computer.receive(frame)
            assertNull(computer["a"])
        }
    }
}
