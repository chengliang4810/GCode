package dev.gcode.mobile

import org.json.JSONArray
import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class BrowserPageTest {
    @Test fun transportDetailsNeverReachThePage() {
        assertEquals("此设备未获浏览器访问权限", browserMessage("HTTP 403: 此设备未获浏览器访问权限", "连接失败"))
        assertEquals("连接失败", browserMessage("HTTP 502: network exception", "连接失败"))
    }

    @Test fun navigationOnlyAcceptsWebAddresses() {
        assertEquals("http://localhost:8080/demo", browserAddress(" localhost:8080/demo "))
        assertEquals("http://[::1]:3000/", browserAddress("[::1]:3000/"))
        assertEquals("https://example.org/path", browserAddress("example.org/path"))
        assertEquals("HTTP://example.org", webAddress("HTTP://example.org"))
        for (url in listOf("", "  ", "data:text/html,test", "file:///a", "javascript:alert(1)",
            "https://a@b", "http://", "//host/path", "gcode://connect", "https://x:66666", "https://x:")) {
            assertNull(url, browserAddress(url))
        }
    }

    @Test fun tabsFollowHostState() {
        val page = browserTabs("""[{"id":"t1","revision":4,"url":"https://example.org","automated":true,"active":true,"canGoBack":true}]""").single()
        assertTrue(page.active && page.needsControl && page.back)
        assertFalse(page.copy(paused = true).needsControl)
        assertFalse(page.copy(automated = false).needsControl)
        assertTrue(browserTabs("[]").isEmpty())
    }

    @Test fun terminalLinksOfferOnlyExplicitSameProjectDestinations() {
        val snapshot = JSONObject("""{
            "SessionID":"other",
            "Terminals":[{"ID":"term","Project":"p"},{"ID":"unknown"}],
            "Sessions":[{"ID":"other","Project":"q"},{"ID":"a","Project":"p","Title":"同名"},
                {"ID":"b","Project":"p","Title":"同名"},{"ID":"old","Project":"p","Archived":true},
                {"ID":"","Project":"p"}]
        }""")
        assertEquals(listOf("a", "b"), terminalBrowserSessions(snapshot, "term").map { it.getString("ID") })
        assertTrue(terminalBrowserSessions(snapshot, "unknown").isEmpty())
        assertTrue(terminalBrowserSessions(snapshot, "closed").isEmpty())
    }

    @Test fun draftsBelongToLiveDocumentsAndNotTabIds() {
        val pages = browserTabs("""[{"id":"a","revision":1},{"id":"b","revision":1}]""")
        val inputs = BrowserInputs()
        val a = pages.first()
        val b = pages.last()
        inputs.drafts[a.key] = "first"
        inputs.drafts[b.key] = "second"
        inputs.editor = BrowserAddress("https://example.org", a.key)
        inputs.reconcile(listOf(a.copy(title = "new title"), b))
        assertEquals("first", inputs.drafts[a.key])
        inputs.reconcile(listOf(a.copy(revision = 2uL), b))
        assertNull(inputs.editor)
        assertEquals(mapOf(b.key to "second"), inputs.drafts.toMap())
        inputs.reconcile(emptyList())
        inputs.reconcile(pages)
        assertTrue(inputs.drafts.isEmpty())
        inputs.drafts[b.key] = "third"
        inputs.reconcile(listOf(b.copy(loading = true)))
        assertTrue(inputs.drafts.isEmpty())
    }

    @Test fun reconnectCanConsumeOnlyAnUnsentAddressOnce() {
        val inputs = BrowserInputs()
        val address = BrowserAddress("https://example.org")
        inputs.queue(address)
        assertEquals(address, inputs.pending)
        inputs.reconcile(emptyList())
        assertEquals(address, inputs.takePending())
        // The request may have reached the host even when the reply did not reach the phone.
        repeat(3) {
            inputs.reconcile(emptyList())
            assertNull(inputs.takePending())
            assertEquals(address, inputs.attempted)
        }
        inputs.queue(address)
        assertNull(inputs.attempted)
        assertEquals(address, inputs.takePending())
        inputs.clearAddress()
        assertNull(inputs.attempted)
        assertNull(inputs.takePending())
    }

    @Test fun reconnectCannotRetargetAClosedOrChangedPage() {
        val page = browserResult("""{"id":"a","revision":1}""")!!
        val inputs = BrowserInputs()
        val address = BrowserAddress("https://example.org", page.key)
        for (replacement in listOf(page.copy(id = "b"), page.copy(revision = 2uL))) {
            inputs.queue(address)
            inputs.reconcile(listOf(replacement))
            assertNull(inputs.takePending())
            assertNull(inputs.attempted)
        }
        inputs.queue(address)
        inputs.reconcile(listOf(page))
        assertEquals(address, inputs.takePending())
        inputs.reconcile(emptyList())
        assertNull(inputs.attempted)
    }

    @Test fun revocationDropsUnsentAndAttemptedAddressesAndLocalInput() {
        val inputs = BrowserInputs()
        val address = BrowserAddress("https://example.org")
        for (dispatched in listOf(false, true)) {
            inputs.drafts[PageKey("a", 1uL)] = "private"
            inputs.editor = address
            inputs.queue(address)
            if (dispatched) inputs.takePending()
            inputs.clear()
            assertTrue(inputs.drafts.isEmpty())
            assertNull(inputs.editor)
            assertNull(inputs.attempted)
            assertNull(inputs.takePending())
        }
    }

    @Test fun tapsWaitForACaptureStartedAfterTheLastScrollAcknowledgement() {
        val frames = BrowserScroll()
        val before = frames.acknowledged
        frames.acknowledge()
        val during = frames.acknowledged
        frames.frameReceived(before)
        assertTrue(frames.waiting)
        frames.acknowledge()
        frames.frameReceived(during)
        assertTrue(frames.waiting)
        frames.frameReceived(frames.acknowledged)
        assertFalse(frames.waiting)
    }

    @Test fun unchangedFramesReuseTheDecodedImageUntilTheTagChanges() {
        val frames = BrowserFrames<Any>()
        val key = PageKey("a", 1uL)
        var decodes = 0
        fun receive(tag: String, data: ByteArray?) = frames.accept(PageFrame(frames.request(key), tag, data) {
            decodes++
            Any()
        })

        assertEquals("", frames.request(key).previous)
        assertTrue(receive("first", byteArrayOf(1)))
        val original = requireNotNull(frames.image(key))
        assertEquals("first", frames.request(key).previous)
        assertTrue(receive("first", null))
        assertTrue(receive("first", byteArrayOf()))
        assertSame(original, frames.image(key))
        assertEquals(1, decodes)
        assertTrue(receive("second", byteArrayOf(2)))
        assertNotSame(original, frames.image(key))
        assertEquals("second", frames.request(key).previous)
        assertEquals(2, decodes)
    }

    @Test fun otherTabsRevisionsAndSessionsNeedTheirOwnFullFrame() {
        val key = PageKey("a", 1uL)
        for (other in listOf(key.copy(id = "b"), key.copy(revision = 2uL))) {
            val frames = BrowserFrames<Any>()
            assertTrue(frames.accept(PageFrame(frames.request(key), "same", byteArrayOf(1)) { Any() }))
            val old = frames.request(key)
            val next = frames.request(other)
            assertEquals("", next.previous)
            assertNull(frames.image(other))
            assertFalse(frames.accept(PageFrame(next, "same", null) { error("无图不应解码") }))
            assertTrue(frames.accept(PageFrame(next, "same", byteArrayOf(1)) { Any() }))
            assertFalse(frames.accept(PageFrame(old, "same", null) { error("无图不应解码") }))
            assertEquals("", frames.request(key).previous)
            assertNull(frames.image(key))
        }
        val otherSession = BrowserFrames<Any>()
        assertEquals("", otherSession.request(key).previous)
        assertNull(otherSession.image(key))
    }

    @Test fun clearingOnRevocationOrHideInvalidatesEvenAnInFlightUnchangedReply() {
        val frames = BrowserFrames<Any>()
        val key = PageKey("a", 1uL)
        val original = Any()
        val first = frames.request(key)
        assertTrue(frames.accept(PageFrame(first, "tag", byteArrayOf(1)) { original }))
        val previous = frames.request(key)
        assertFalse(frames.accept(PageFrame(first, "tag", null) { error("无图不应解码") }))
        assertFalse(frames.accept(PageFrame(previous, "other", null) { error("无图不应解码") }))
        frames.clear()
        assertFalse(frames.accept(PageFrame(previous, "tag", null) { error("无图不应解码") }))
        assertNull(frames.image(key))
        val retry = frames.request(key)
        assertEquals("", retry.previous)
        val replacement = Any()
        assertTrue(frames.accept(PageFrame(retry, "tag", byteArrayOf(1)) { replacement }))
        assertSame(replacement, frames.image(key))
    }

    @Test fun unchangedFrameConfirmsOnlyARequestStartedAfterScrolling() {
        val frames = BrowserFrames<Any>()
        val key = PageKey("a", 1uL)
        assertTrue(frames.accept(PageFrame(frames.request(key), "edge", byteArrayOf(1)) { Any() }))
        val before = frames.request(key)
        frames.scroll.acknowledge()
        assertTrue(frames.accept(PageFrame(before, "edge", null) { error("无图不应解码") }))
        assertTrue(frames.scroll.waiting)
        val after = frames.request(key)
        assertEquals("edge", after.previous)
        assertTrue(frames.scroll.waiting)
        assertTrue(frames.accept(PageFrame(after, "edge", byteArrayOf()) { error("无图不应解码") }))
        assertFalse(frames.scroll.waiting)
    }

    @Test fun previewRequiresCurrentRunningBrowserTool() {
        val user = JSONObject().put("Role", "user")
        val step = JSONObject().put("ID", "tool").put("Browser", true).put("Status", "running")
        val row = JSONObject().put("Activity", JSONArray().put(step)).put("Browser", true)
        assertEquals("tool", browserActivity(listOf(user, step)))
        assertEquals("tool", browserActivity(listOf(user, row)))
        assertNull(browserActivity(listOf(row, user)))
        step.put("Status", "completed")
        assertNull(browserActivity(listOf(user, row)))
        step.put("Status", "running").remove("Browser")
        assertNull(browserActivity(listOf(user, row)))
    }

    @Test fun previewDoesNotFallThroughToPersonalOrPausedTabs() {
        val pages = browserTabs("""[{"id":"user","revision":1,"active":true},{"id":"agent","revision":2,"automated":true,"paused":true}]""")
        assertNull(pages.agentPage())
        val running = pages.last().copy(paused = false)
        assertEquals("agent", (pages + running).agentPage()?.id)
        assertNull((pages + running + running.copy(id = "second")).agentPage())
        assertEquals("second", (pages + running + running.copy(id = "second", active = true)).agentPage()?.id)
    }

    @Test fun inputUsesExactUnsignedPageRevision() {
        val page = browserResult("""{"id":"p","revision":18446744073709551615}""")!!
        assertEquals(ULong.MAX_VALUE, page.revision)
        assertNotEquals(page.key, page.copy(revision = 1uL).key)
        assertNotEquals(page.key, page.copy(id = "q").key)
        assertFalse(page.copy(loading = true).ready)
        assertFalse(page.copy(revision = 0uL).ready)
        for (kind in listOf("click", "scroll", "type", "key")) {
            val encoded = page.encodeInput(JSONObject().put("kind", kind))
            assertTrue(JSONObject(encoded).get("revision") is Number)
            assertEquals("18446744073709551615", JSONObject(encoded).get("revision").toString())
        }
    }

    @Test fun historyBoundsAndPrioritizesAddresses() {
        val page = browserResult("""{"id":"p","revision":1,"url":"https://www.example.org"}""")!!
        var history = listOf(page)
        for (i in 1..301) history = history.noteVisit(page.copy(url = "https://site.test/$i"))
        assertEquals(300, history.size)
        history = history.noteVisit(page).noteVisit(page.copy(title = "页面"))
        assertEquals(1, history.count { it.url == page.url })
        history = history.noteVisit(page.copy(url = "https://test.org/example", title = "example"))
        assertEquals("页面", history.suggestions("example", "").first().title)
        assertEquals(8, history.suggestions("", page.url).size)
        assertTrue(history.suggestions("", page.url).none { it.url == page.url })
        assertEquals(history, history.noteVisit(page.copy(automated = true)))
    }

    @Test fun letterboxIsNotInteractive() {
        val page = PageRect.fit(400, 800, 1600, 800, 1f, 0f, 0f)
        assertNull(page.pointer(100f, 299f))
        val click = page.pointer(300f, 350f)!!
        assertEquals("click", click.getString("kind"))
        assertEquals(.75, click.getDouble("x"), .0001)
        assertEquals(.25, click.getDouble("y"), .0001)
    }

    @Test fun scrollAndZoomUseEffectivePageSize() {
        val page = PageRect.fit(400, 800, 1600, 800, 2f, -800f, 200f)
        val scroll = page.pointer(0f, 400f, 80f, -40f)!!
        assertEquals("scroll", scroll.getString("kind"))
        assertEquals(.5, scroll.getDouble("x"), .0001)
        assertEquals(.5, scroll.getDouble("y"), .0001)
        assertEquals(-.1, scroll.getDouble("dx"), .0001)
        assertEquals(.1, scroll.getDouble("dy"), .0001)
    }
}
