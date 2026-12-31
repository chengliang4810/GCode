package dev.gcode.mobile

import androidx.compose.foundation.text.input.setTextAndPlaceCursorAtEnd
import org.json.JSONObject
import org.junit.Test

class WorkCommandsTest {
    @Test fun workNavigationSeparatesMemoryAndSessionSubscriptions() {
        check(HostTab.entries.map { it.title } == listOf("对话", "工作台", "文件", "终端", "我的"))
        check(HostTab.entries.filter { it.watchesWork(false, null) } == listOf(HostTab.Work))
        check(HostTab.Me.watchesWork(true, null))
        check(HostTab.entries.none { it.watchesWork(true, "session") })
        check(WorkArea.entries.map { it.title } == listOf("看板", "军团"))
        check(WorkArea.restore(null) == WorkArea.Boards)
        check(WorkArea.restore("unknown") == WorkArea.Boards)
        for (area in WorkArea.entries) check(WorkArea.restore(area.name) == area)
    }

    @Test fun onlyTheSelectedQuestionCarriesItsOwnStopTarget() {
        val frame = JSONObject("""{"SessionID":"a","Question":{"id":"q","stopRunId":"first","pages":[]}}""")
        check(frame.pendingQuestion("a")?.getString("stopRunId") == "first")
        check(frame.pendingQuestion("b") == null)
        check(frame.pendingQuestion("") == null)
        frame.getJSONObject("Question").remove("stopRunId")
        check(frame.pendingQuestion("a")?.optString("stopRunId") == "")
        check(frame.pendingQuestion("a")?.getString("id") == "q")
        frame.remove("Question")
        check(frame.pendingQuestion("a") == null)
    }

    @Test fun projectionAndPermission() {
        val state = JSONObject("""
            {
                "Projects":[{"ID":"p","Title":"甲"},{"ID":"q","Title":"乙"}],
                "Catalog":{"Models":[{"ID":"provider/model","Title":"模型"}],"Preferred":"provider/model","Error":""},
                "Sessions":[{"ID":"s","Project":"q"}],
                "Boards":[{"id":"b","projectId":"q","cards":[{"id":"c","sessionId":"s"}]}],
                "Legion":{"squads":[{"id":"a"}],"operations":[{"id":"old"},{"id":"new"}]},
                "CanManageMemory":true,
                "Memory":{"enabled":true,"entries":[]}
            }
        """)
        val work = WorkData(state, "q")
        check(work.agents.isEmpty())
        check(work.defaultProject == "q" && work.projectName("q") == "乙")
        check(work.catalog("q").names["provider/model"] == "模型")
        check(work.boards.single().rows("cards").single().getString("sessionId") in work.sessions)
        check(work.squads.single().getString("id") == "a")
        check(work.operations.first().getString("id") == "new")
        check(work.memory?.optBoolean("enabled") == true)
        state.remove("CanManageMemory")
        check(WorkData(state, "q").memory == null)
        state.put("CanManageMemory", true)
        state.getJSONObject("Memory").put("restricted", true)
        check(WorkData(state, "missing").memory == null)
        val unselected = WorkData(state, "missing")
        check(unselected.currentProject.isEmpty() && unselected.defaultProject == "p")
        val empty = WorkData(JSONObject("""{"Agents":null,"Boards":null,"Legion":{"squads":null,"operations":null}}"""), "")
        check(empty.agents.isEmpty() && empty.memberAgents("engineer").isEmpty())
        check(empty.memory == null && empty.boards.isEmpty() && empty.squads.isEmpty() && empty.operations.isEmpty())
    }

    @Test fun projectCatalogControlsChatBoardsAndMembers() {
        val frame = JSONObject("""
            {
                "Catalog":{"Models":[{"ID":"p/global","Title":"全局"}],"Preferred":"p/global","Error":""},
                "Projects":[
                    {"ID":"inherit","Title":"继承"},
                    {"ID":"local","Title":"替换","Catalog":{"Models":[{"ID":"p/local","Title":"专用"}],"Preferred":"p/local","Error":""}},
                    {"ID":"empty","Title":"空","Catalog":{"Models":[],"Preferred":"","Error":""}},
                    {"ID":"bad","Title":"失败","Catalog":{"Models":[],"Preferred":"","Error":"failed"}}
                ],
                "Boards":[{"id":"b","projectId":"local"}],
                "Legion":{"squads":[{"id":"s","projectId":"local"}]}
            }
        """)
        val work = WorkData(frame, "inherit")
        check(frame.catalog("").selection("") == "p/global")
        check(frame.catalog("inherit").selection("") == "p/global")
        val local = frame.catalog("local")
        check(local.selection("") == "p/local" && local.selection("p/global").isEmpty())
        check(work.boardCatalog("b").names == mapOf("p/local" to "专用"))
        val members = work.catalog(work.squads.single().getString("projectId"))
        check(members.allowsOverride("") && members.allowsOverride("p/local") && !members.allowsOverride("p/global"))
        check(!frame.catalog("empty").failed && frame.catalog("empty").names.isEmpty())
        for (id in listOf("bad", "missing")) {
            val catalog = frame.catalog(id)
            check(catalog.failed && catalog.names.isEmpty() && !catalog.allowsOverride("p/global"))
            check(catalog.selection("").isEmpty() && catalog.allowsOverride(""))
        }
        frame.getJSONObject("Catalog").put("Models", org.json.JSONArray()).put("Preferred", "")
        check(frame.catalog("inherit").selection("").isEmpty())
        check(frame.catalog("local").selection("") == "p/local")
    }

    @Test fun retryBelongsToTheSubmittedDraftAndKeepsItsDefaultModel() {
        val catalog = JSONObject("""
            {"Preferred":"p/a","Models":[{"ID":"p/a","Title":"甲"},{"ID":"p/b","Title":"乙"}]}
        """)
        val intent = SendIntent(Any(), "", "project", "", "同文", "steer", ChatAttachment("a.txt", byteArrayOf(1)).id)
        val command = java.util.UUID.randomUUID()
        val pending = PreparedSend(intent, ModelCatalog(catalog).selection(intent.model), command)
        catalog.put("Preferred", "p/b")
        check(ModelCatalog(catalog).selection(intent.model) == "p/b")
        val retry = checkNotNull(pending.retryFor(intent.copy()))
        check(retry.submission == command && retry.modelID == "p/a")
        val reselected = intent.copy(attachment = ChatAttachment("a.txt", byteArrayOf(1)).id)
        check(pending.retryFor(reselected)?.submission == command)
        for (other in listOf(
            intent.copy(composer = Any()), intent.copy(session = "another"), intent.copy(model = "p/b"),
            intent.copy(project = "other"), intent.copy(text = "修改"), intent.copy(delivery = "follow-up"),
            intent.copy(attachment = ChatAttachment("a.txt", byteArrayOf(2)).id),
            intent.copy(attachment = ChatAttachment("b.txt", byteArrayOf(1)).id),
        )) check(pending.retryFor(other) == null)
    }

    @Test fun reopeningQueuedDraftRetainsTheSubmissionEvenIfTheResponseArrivesAfterLeaving() {
        val drafts = mutableMapOf<String, ChatDraft<java.util.UUID>>()
        val page = ChatDraft<java.util.UUID>()
        page.editor.setTextAndPlaceCursorAtEnd("排队")
        page.followUp.value = true
        page.file.value = ChatAttachment("a.txt", byteArrayOf(3))
        val sent = page.intent("session", "", "")
        val command = java.util.UUID.randomUUID()
        page.save("session", drafts)
        page.unconfirmed.value = PreparedSend(sent, "", command)
        val restored = drafts.getValue("session")
        val current = restored.intent("session", "", "")
        check(current.delivery == "follow-up" && current.attachment === sent.attachment)
        check(restored.unconfirmed.value?.retryFor(current)?.submission == command)
        page.save("", drafts)
        check("" !in drafts)
        restored.editor.setTextAndPlaceCursorAtEnd("")
        check(restored.hasInput)
        restored.file.value = null
        restored.save("session", drafts)
        check(drafts["session"] === page && restored.hasDraft)
        restored.unconfirmed.value = null
        restored.save("session", drafts)
        check(drafts.isEmpty())
    }

    @Test fun projectDraftKeepsInputAndResetsModelOnlyWhenProjectChanges() {
        val draft = ChatDraft<java.util.UUID>()
        draft.selectProject("p")
        draft.editor.setTextAndPlaceCursorAtEnd("尚未发送")
        draft.model.value = "p/model"
        draft.selectProject("p")
        check(draft.model.value == "p/model")
        draft.selectProject("q")
        check(draft.project.value == "q" && draft.model.value.isEmpty())
        check(draft.editor.text.toString() == "尚未发送")
    }

    @Test fun swipeWithinProjectUsesListOrderAndAnUnsentPage() {
        val threads = JSONObject("""
            {"Sessions":[
                {"ID":"second","Project":"p","TopLevel":true},
                {"ID":"other","Project":"q","TopLevel":true},
                {"ID":"first","Project":"p","TopLevel":true,"Pinned":true},
                {"ID":"old","Project":"p","TopLevel":true,"Archived":true},
                {"ID":"child","Project":"p","TopLevel":false}
            ]}
        """).rows("Sessions").mainThreads()
        check(threads.swipeTarget("second", "p", true) == "first")
        check(threads.swipeTarget("first", "p", false) == "second")
        check(threads.swipeTarget("first", "p", true) == "")
        check(threads.swipeTarget("", "p", false) == "first")
        check(threads.swipeTarget("", "p", true) == null)
        check(threads.swipeTarget("second", "p", false) == null)
        check(threads.swipeTarget("old", "p", true) == null)
        check(threads.swipeTarget("other", "p", false) == null)
        check(threads.swipeTarget("", "", false) == null)
    }

    @Test fun onlyTopLevelThreadsAreListedAndManagedDetailRemainsReachable() {
        val frame = JSONObject("""
            {"SessionID":"agent","CanControl":true,"Sessions":[
                {"ID":"parent","TopLevel":true,"CanSend":true},
                {"ID":"branch","TopLevel":true,"CanSend":true,"Archived":true},
                {"ID":"side","TopLevel":false,"CanSend":true},
                {"ID":"agent","TopLevel":false,"CanSend":false,"Status":"idle"}
            ]}
        """)
        val sessions = frame.rows("Sessions")
        check(sessions.mainThreads().map { it.getString("ID") } == listOf("parent", "branch"))
        check("agent" in WorkData(frame, "").sessions && !frame.canCompose("agent", sessions.last()))
        check(!frame.canCompose("parent", sessions.first()) && !frame.canCompose("missing", null))
        frame.put("SessionID", "side")
        check(frame.canCompose("side", sessions[2]))
        frame.getJSONArray("Sessions").getJSONObject(2).put("CanSend", false)
        check(!frame.canCompose("side", sessions[2]) && frame.canCompose("", null))
        frame.put("CanControl", false)
        check(!frame.canCompose("", null))
        check(!frame.canCompose("side", sessions[2].put("CanSend", true)))
        frame.put("CanControl", true)
        frame.put("SessionID", "parent").put("AnswerTargets", org.json.JSONArray().put(sessions.last()))
        check(frame.answerTargets("parent").single().getString("ID") == "agent")
        check(frame.answerTargets("another").isEmpty() && frame.answerTargets("").isEmpty())
        frame.remove("AnswerTargets")
        check(frame.answerTargets("parent").isEmpty())
    }

    @Test fun agentChoicesAndUnlistedIds() {
        val work = WorkData(JSONObject("""
            {
                "Agents":[{"ID":"audit","Title":"审查","ReadOnly":true},{"ID":"code","Title":"开发","ReadOnly":false}],
                "Boards":[{"id":"b","agent":"old-board","cards":[{"id":"c","agent":"old-card","assignedAgent":"code"}]}]
            }
        """), "")
        check(work.agents == mapOf("audit" to "审查", "code" to "开发"))
        for (role in listOf("commander", "scout", "reviewer")) check(work.memberAgents(role) == work.agents)
        check(work.memberAgents("engineer") == mapOf("code" to "开发"))
        check(!work.canAssign("engineer", "audit") && work.canAssign("engineer", "old-member"))
        val board = work.boards.single()
        val card = board.rows("cards").single()
        val saved = BoardEdit.save("b", "p", "名称", board.optString("agent"), "", false, 1, "")
        val task = BoardEdit.saveCard("b", "c", "任务", "", card.optString("agent"), "", "")
        check(saved.getJSONObject("board").getString("agent") == "old-board")
        check(task.getJSONObject("card").getString("agent") == "old-card")
        check(!task.getJSONObject("card").has("assignedAgent"))
    }

    @Test fun boardAndCardEdits() {
        val create = BoardEdit.save("", "p", " 看板 ", "", "", true, 5, "")
        check(create.getString("action") == "saveBoard")
        check(create.getJSONObject("board").getString("id").isEmpty())
        check(create.getJSONObject("board").getString("agent").isEmpty())
        val update = BoardEdit.save("b", "p", " 名称 ", "code", "provider/model", false, 20, "22:00-08:00")
            .getJSONObject("board")
        check(update.getString("id") == "b" && update.getString("projectId") == "p")
        check(update.getString("agent") == "code")
        check(update.getString("name") == "名称" && update.getString("modelId") == "provider/model")
        check(!update.getBoolean("autoRun") && update.getInt("parallel") == 20 && update.getString("pause") == "22:00-08:00")
        check(!update.has("cards"))
        val inherit = BoardEdit.saveCard("b", "c", "任务", "", "", "", "")
        check(inherit.getJSONObject("card").getString("agent").isEmpty())
        val task = BoardEdit.saveCard("b", "c", " 标题 ", "多行\n说明", "audit", "provider/model", "high")
        check(task.getString("action") == "saveCard" && task.getString("boardId") == "b")
        val card = JSONObject(task.toString()).getJSONObject("card")
        check(card.getString("agent") == "audit" && card.getString("modelId") == "provider/model")
        check(card.getString("id") == "c" && card.getString("title") == "标题" && card.getString("body") == "多行\n说明")
        check(card.getString("reasoningLevel") == "high" && !card.has("result") && !card.has("column"))
        val move = BoardEdit.move("b", "c", "todo", 0)
        check(move.getString("action") == "moveCard" && move.getString("column") == "todo" && move.getInt("index") == 0)
        check(!BoardEdit.move("b", "c", "review").has("index"))
        val reject = BoardEdit.reject("b", "c", " 补测试 ")
        check(reject.getString("feedback") == "补测试")
        val actions = listOf(BoardEdit.start("b", "c"), BoardEdit.accept("b", "c"), reject, BoardEdit.deleteCard("b", "c"))
        check(actions.all { it.getString("boardId") == "b" && it.getString("cardId") == "c" })
        check(actions.map { it.getString("action") } == listOf("startCard", "acceptCard", "rejectCard", "deleteCard"))
        check(BoardEdit.delete("b").getString("action") == "deleteBoard")
    }

    @Test fun squadAndOperationEdits() {
        for (template in listOf("light", "standard", "assault")) {
            val cmd = LegionEdit.squad("", "p", "队", template, "指令", "标准", emptyList())
            check(cmd.getString("action") == "create_squad" && cmd.getString("template") == template)
            check(cmd.getString("projectId") == "p" && !cmd.has("squadId") && !cmd.has("members"))
        }
        val member = MemberDraft(JSONObject("""{"id":"m","role":"engineer","name":"Alpha","agent":"old-member"}"""))
        check(member.toJson().getString("agent") == "old-member")
        member.agent = "code"
        val edit = LegionEdit.squad("a", "p", "队", "standard", "", "", listOf(member.toJson()))
        check(edit.getString("action") == "update_squad" && edit.getString("squadId") == "a")
        check(edit.rows("members").single().getString("id") == "m")
        check(edit.rows("members").single().getString("agent") == "code")
        val deploy = LegionEdit.deploy("a", " 做事 ")
        check(deploy.getString("action") == "deploy" && deploy.getString("squadId") == "a" && deploy.getString("task") == "做事")
        check(LegionEdit.delete("a").getString("action") == "delete_squad")
        check(!LegionEdit.rework("op", "修改计划", "").has("memberId"))
        val rework = LegionEdit.rework("op", " 补测试 ", "m")
        check(rework.getString("operationId") == "op" && rework.getString("memberId") == "m")
        check(rework.getString("feedback") == "补测试")
        for (action in listOf("confirm", "accept", "stop", "retry")) {
            val command = LegionEdit.operation(action, "op")
            check(command.getString("action") == action && command.getString("operationId") == "op")
        }
    }

    @Test fun legionStages() {
        val op = JSONObject()
        fun actions(stage: String) = op.put("stage", stage).operationActions()
        check(actions("awaiting_plan") == listOf("confirm", "rework", "stop"))
        check(actions("changes_requested") == listOf("rework", "stop"))
        check(actions("awaiting_acceptance") == listOf("accept", "rework", "stop"))
        check(actions("failed") == listOf("retry", "stop"))
        for (status in listOf("starting", "running")) {
            op.put("jobs", org.json.JSONArray().put(JSONObject().put("status", status)))
            check(actions("failed") == listOf("stop"))
        }
        for (stage in listOf("scouting", "planning", "implementing", "reviewing", "finalizing")) {
            check(actions(stage) == listOf("stop"))
        }
        check(actions("stopping").isEmpty() && op.activeOperation())
        for (stage in listOf("stopped", "accepted")) check(actions(stage).isEmpty() && !op.activeOperation())
    }

    @Test fun memoryScopesAndEdits() {
        val global = MemoryEntry(JSONObject("""{"id":"g","content":"使用 Kotlin"}"""))
        val local = MemoryEntry(JSONObject("""{"id":"l","projectId":"p","content":"偏好中文"}"""))
        val all = listOf(global, local)
        check(all.inScope(null, "") == all && all.inScope("", "") == listOf(global))
        check(all.inScope("p", "中文") == listOf(local) && all.inScope(null, "kotlin") == listOf(global))
        check(local.copy(updatedAt = "changed") !in all)
        val clearAll = MemoryEdit.clear(null, all)
        check(clearAll.getString("expected") == "g@\nl@")
        check(!MemoryEdit.save("", null, "new").has("expected"))
        check(clearAll.getString("action") == "clear_all" && !clearAll.has("projectId"))
        for (project in listOf("", "p")) {
            val entry = local.copy(id = "m", project = project, updatedAt = "2026-01-01T00:00:00Z")
            val clear = MemoryEdit.clear(project, listOf(entry))
            check(clear.getString("expected") == "m@2026-01-01T00:00:00Z")
            check(clear.getString("action") == "clear" && clear.getString("projectId") == project)
            val save = MemoryEdit.save(project, entry, " 事先确认 ")
            check(save.getString("expected") == entry.revision)
            check(save.getString("action") == "save")
            check(save.getString("projectId") == project && save.getString("id") == "m" && save.getString("content") == "事先确认")
            val delete = MemoryEdit.delete(entry)
            check(delete.getString("expected") == entry.revision)
            check(delete.getString("action") == "delete")
            check(delete.getString("projectId") == project && delete.getString("id") == "m" && !delete.has("content"))
        }
        check(MemoryEdit.toggle(false).getString("action") == "toggle" && !MemoryEdit.toggle(false).getBoolean("enabled"))
        check(MemoryEdit.toggle(true, capture = true).getString("action") == "toggle_capture")
        check(MemoryEdit.length("  ") == 0)
        check(MemoryEdit.length("😀".repeat(500)) == MemoryEdit.limit)
        check(MemoryEdit.length("文".repeat(500) + "😀") > MemoryEdit.limit)
    }
}
