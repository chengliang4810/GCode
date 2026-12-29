package dev.gcode.mobile

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.runtime.*
import androidx.compose.ui.*
import androidx.compose.ui.unit.dp

object Appearance {
    var mode by mutableIntStateOf(mobilePrefs.getInt("mode",0).coerceIn(0,2))
        private set
    fun select(value:Int){
        mode=value
        mobilePrefs.edit().putInt("mode",value).apply()
    }
}

@Composable
fun SettingsView(peer:Boolean,offline:Boolean,deviceID:String,computers:List<Computer>,switch:(Computer?)->Unit,desktop:()->Unit,forget:()->Unit,openWork:()->Unit){
    var confirm by remember { mutableStateOf(false) }
    Column(Modifier.fillMaxSize().background(Theme.Surface.grouped)){
        NavBar(title={NavTitle("我的")})
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(bottom=32.dp)){
            val active = computers.find { it.key == Computers.active }
            IosSection {
                IosRow {
                    Box(Modifier.size(44.dp).background(Theme.Surface.card, androidx.compose.foundation.shape.CircleShape),
                        contentAlignment=Alignment.Center) { Sym("desktopcomputer", 24.dp, Theme.accent) }
                    Column(Modifier.weight(1f), verticalArrangement=Arrangement.spacedBy(4.dp)) {
                        T(active?.name ?: "当前电脑", IosFont.headline, maxLines=1)
                        Row(verticalAlignment=Alignment.CenterVertically, horizontalArrangement=Arrangement.spacedBy(6.dp)) {
                            BreathingDot(if (offline) Theme.Status.failed else Theme.Status.done, 7.dp, false)
                            T(if(offline)"离线" else if(peer)"WebRTC 直连" else "已连接", IosFont.footnote, Sys.secondaryLabel)
                        }
                        if (deviceID.isNotEmpty()) {
                            T("本机配对编号 $deviceID", IosFont.footnote, Sys.secondaryLabel)
                        }
                    }
                }
                IosRow(onClick=desktop,separator=false){
                    IosLabel("远程桌面","desktopcomputer")
                    Spacer(Modifier.weight(1f))
                    Disclosure()
                }
            }
            IosSection {
                IosRow(onClick = openWork, separator = false) {
                    IosLabel("工作台", "circle.grid.2x2")
                    Spacer(Modifier.weight(1f))
                    T("看板 · 军团", IosFont.subheadline, Sys.secondaryLabel, maxLines = 1)
                    Spacer(Modifier.width(SettingsGrid.accessoryGapX))
                    Disclosure()
                }
            }
            IosSection("外观"){
                IosRow {
                    SegmentedPicker(listOf(0,1,2),Appearance.mode,{listOf("跟随系统","浅色","深色")[it]},Appearance::select,Modifier.fillMaxWidth())
                }
                Preference("系统字体",SystemFont.on,SystemFont::set)
                Preference("视觉效果",VisualEffects.on,VisualEffects::set)
                if(VisualEffects.on) Preference("聊天水波纹",ChatWater.on,ChatWater::set)
            }
            IosSection("文字大小"){
                IosRow{
                    SegmentedPicker(TextSize.entries,TextSizePref.current,{listOf("小","标准","大","特大")[it.ordinal]},TextSizePref::set,Modifier.fillMaxWidth())
                }
                IosRow(separator=false){T("你好，GCode",IosFont.body)}
            }
            IosSection("设备"){
                computers.filterNot { it.key == Computers.active }.forEach{pc->
                    IosRow(onClick={switch(pc)}){
                        IosLabel(pc.name,"desktopcomputer")
                        Spacer(Modifier.weight(1f))
                        Disclosure()
                    }
                }
                IosRow(onClick={switch(null)}){IosLabel("添加电脑","plus")}
                IosRow(onClick={confirm=true},separator=false){T("解除本机配对",color=Theme.Palette.destructive)}
            }
        }
    }
    if(confirm) IosAlert("解除配对？","此手机将删除连接凭据，重新连接需要扫码。",listOf(
        AlertButton("取消",AlertButton.Role.Cancel){confirm=false},
        AlertButton("解除配对",AlertButton.Role.Destructive){confirm=false;forget()}
    ),onDismiss={confirm=false})
}

@Composable
private fun Preference(title:String,value:Boolean,set:(Boolean)->Unit,separator:Boolean=true){
    IosRow(separator=separator){
        T(title,modifier=Modifier.weight(1f))
        IosToggle(value,set)
    }
}
