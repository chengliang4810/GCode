package dev.gcode.mobile

import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.snapshotFlow
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.flow.filterNotNull
import kotlinx.coroutines.launch
import org.json.JSONObject

internal class QuestionFrames {
    val drafts = QuestionDrafts(mutableStateMapOf())
    private var observing = false

    fun observe(scope: CoroutineScope, session: () -> JSONObject, work: () -> JSONObject?) {
        if (observing) return
        observing = true
        scope.launch { snapshotFlow(session).collect(drafts::receive) }
        // 首次打开提问时，缓存的工作台帧可能比当前会话旧。
        scope.launch { snapshotFlow(work).drop(1).filterNotNull().collect(drafts::receive) }
    }
}
