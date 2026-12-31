package dev.gcode.mobile

import android.net.Uri
import org.json.JSONObject
import java.util.UUID

data class Computer(val key:String,val name:String)

object Computers {
    private const val activeKey="activeComputer"
    val active get()=mobilePrefs.getString(activeKey,null)?:"device"

    private fun describe(key:String):Computer? {
        val credential=Keychain.get(key)?:return null
        val address=runCatching { JSONObject(credential).getString("Address") }.getOrNull() ?: return null
        val label=Keychain.get("$key.label")?:Uri.parse(address).host?:"电脑"
        return Computer(key,label)
    }

    fun list():List<Computer> = Keychain.accounts().filter{it=="device" || it.startsWith("computer:") && !it.endsWith(".label")}
        .mapNotNull(::describe).sortedBy{it.name}

    fun save(credential:String, invitation:String):Computer {
        val address=JSONObject(credential).getString("Address")
        val key=list().firstOrNull{
            Keychain.get(it.key)?.let{raw->JSONObject(raw).getString("Address")==address}==true
        }?.key ?: "computer:"+UUID.randomUUID()
        val uri=Uri.parse(invitation)
        val label=if(uri.scheme=="gcode")uri.getQueryParameter("name") else null
        Keychain.set(credential,key)
        if(!label.isNullOrBlank())Keychain.set(label.take(80),"$key.label")
        return requireNotNull(describe(key))
    }

    fun select(key:String){mobilePrefs.edit().putString(activeKey,key).apply()}
    fun forget(key:String){
        Keychain.remove(key)
        Keychain.remove("$key.label")
    }
}
