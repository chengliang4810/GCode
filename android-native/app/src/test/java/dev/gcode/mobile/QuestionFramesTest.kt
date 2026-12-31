package dev.gcode.mobile

import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.snapshots.Snapshot
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.yield
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class QuestionFramesTest {
    @Test fun onlyNewWorkFramesCanCloseAnAnswerWhileAway() = runBlocking {
        val pending = JSONObject("""
            {"SessionID":"a","CanControl":true,"Question":{"id":"q","pages":[
                {"header":"备注","question":"备注内容","multiSelect":false,"options":null}]}}
        """)
        val ended = JSONObject("""{"SessionID":"","CanControl":true,"Sessions":[{"ID":"a","Status":"idle"}]}""")
        val session = mutableStateOf(pending)
        val work = mutableStateOf<JSONObject?>(ended)
        val owner = CoroutineScope(coroutineContext + Job())
        val questions = QuestionFrames()
        val drafts = questions.drafts
        suspend fun publish() {
            Snapshot.sendApplyNotifications()
            yield()
        }
        try {
            questions.observe(owner, { session.value }, { work.value })
            publish()
            drafts.edit("a", "q", 0) { it.copy(text = "保留") }
            val draft = requireNotNull(drafts["a"])
            work.value = JSONObject("""{"SessionID":"","CanControl":true,"Sessions":[{"ID":"a","Status":"awaitingInput"}]}""")
            publish()
            assertSame(draft, drafts["a"])
            work.value = ended
            publish()
            assertNull(drafts["a"])
            session.value = JSONObject(pending.toString())
            publish()
            assertNull(drafts["a"])
        } finally {
            owner.cancel()
        }
    }
}
