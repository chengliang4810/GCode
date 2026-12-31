package dev.gcode.mobile

import org.json.JSONObject
import org.junit.Test

class MessagePictureTest {
    @Test fun onlyProjectedPicturesOfferAnAction() {
        val message = JSONObject().put("Role", "attachment").put("Text", "截图.png")
        check(message.messagePicture() == null)
        val image = JSONObject().put("Ref", "resource://managed/home/image").put("Width", 784).put("Height", 1696)
        message.put("Picture", image)
        check(message.messagePicture() == MessagePicture("resource://managed/home/image", 784, 1696))
        for (role in listOf("html-render", "queue", "user", "assistant")) {
            check(message.put("Role", role).messagePicture() == null)
        }
    }

    @Test fun missingRefOrSizeKeepsTheNameOnly() {
        val image = JSONObject().put("Width", 2).put("Height", 3)
        val message = JSONObject().put("Role", "attachment").put("Picture", image)
        check(message.messagePicture() == null)
        image.put("Ref", "resource://managed/home/image").put("Height", 0)
        check(message.messagePicture() == null)
        image.put("Height", 2).put("Width", -1)
        check(message.messagePicture() == null)
    }
}
