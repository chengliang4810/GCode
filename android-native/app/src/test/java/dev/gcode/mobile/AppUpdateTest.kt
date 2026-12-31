package dev.gcode.mobile

import org.json.JSONObject
import org.junit.Assert.*
import org.junit.Test

class AppUpdateTest {
    @Test fun versionOrder() {
        assertTrue(newerVersion("0.0.10-beta", "0.0.9-beta"))
        assertTrue(newerVersion("1.0.0", "1.0.0-beta"))
        assertFalse(newerVersion("1.0.0-beta", "1.0.0"))
        assertFalse(newerVersion("0.0.16-beta", "0.0.16-beta"))
        assertFalse(newerVersion("0.9.9", "1.0.0"))
    }

    @Test fun onlyPublishedMatchingApk() {
        val repo = BuildConfig.REPOSITORY
        val name = "gcode-0.0.16-beta.apk"
        val url = "https://github.com/$repo/releases/download/v0.0.16-beta/$name"
        val json = JSONObject("""{"tag_name":"v0.0.16-beta","draft":false,"prerelease":false,
            "assets":[{"name":"$name","size":327033066,"browser_download_url":"$url"}]}""")
        fun parse() = parseUpdate(json, "0.0.15-beta", repo)
        assertEquals(Update("0.0.16-beta", 327033066, url), parse())
        assertNull(parseUpdate(json, "0.0.16-beta", repo))
        json.put("prerelease", true)
        assertThrows(IllegalArgumentException::class.java) { parse() }
        json.put("prerelease", false)
        json.getJSONArray("assets").getJSONObject(0).put("browser_download_url", "$url.other")
        assertThrows(IllegalArgumentException::class.java) { parse() }
    }
}
