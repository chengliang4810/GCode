// Adapted from Alma ScreenDisplayMode.kt (MIT).
package dev.gcode.mobile

import androidx.compose.ui.geometry.Size
import kotlin.math.abs

private fun screenStageFit(aspect: Float, room: Size): Size {
    val width = minOf(room.width, room.height * aspect)
    return Size(width, width / aspect)
}

/** How the remote desktop picture is scaled inside the stage's room. */
enum class ScreenScaleMode(
    val key: String,
    val title: String,
    val hint: String,
    val symbol: String?,
) {
    Fit(
        key = "fit",
        title = "Fit",
        hint = "Show the entire screen without cropping.",
        symbol = "aspectratio",
    ),
    Fill(
        key = "fill",
        title = "Fill",
        hint = "Fill the screen edge to edge; drag to pan cropped edges.",
        symbol = "arrow.up.left.and.arrow.down.right",
    ),
    Original(
        key = "original",
        title = "1:1",
        hint = "Show desktop pixels at native 1:1 scale; drag to pan.",
        symbol = null,
    );

    fun next(): ScreenScaleMode = when (this) {
        Fit -> Fill
        Fill -> Original
        Original -> Fit
    }

    /** Base picture size at `zoom.scale == 1f` inside [room] (dp). Always
     *  preserves [aspect] so both JPEG stills and WebRTC video fill the
     *  picture box edge to edge without distortion or inner bars. */
    fun contentSize(aspect: Float, room: Size, displaySize: Size): Size {
        if (room.width <= 0f || room.height <= 0f || aspect <= 0f || !aspect.isFinite()) return Size.Zero
        return when (this) {
            Fit -> screenStageFit(aspect, room)
            Fill -> {
                if (room.width / room.height > aspect) Size(room.width, room.width / aspect)
                else Size(room.height * aspect, room.height)
            }
            Original -> {
                if (displaySize.width <= 0f || displaySize.height <= 0f) {
                    screenStageFit(aspect, room)
                } else {
                    val displayAspect = displaySize.width / displaySize.height
                    if (abs(displayAspect - aspect) <= aspect * 0.02f) displaySize
                    else Size(displaySize.width, displaySize.width / aspect)
                }
            }
        }
    }
}
