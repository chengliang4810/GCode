package dev.gcode.mobile

import androidx.compose.foundation.*
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.selection.SelectionContainer
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.*
import androidx.compose.ui.text.font.*
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import org.commonmark.node.BlockQuote
import org.commonmark.node.Code
import org.commonmark.node.Emphasis
import org.commonmark.node.FencedCodeBlock
import org.commonmark.node.HardLineBreak
import org.commonmark.node.Heading
import org.commonmark.node.HtmlBlock
import org.commonmark.node.HtmlInline
import org.commonmark.node.IndentedCodeBlock
import org.commonmark.node.Link
import org.commonmark.node.ListBlock
import org.commonmark.node.Node
import org.commonmark.node.OrderedList
import org.commonmark.node.SoftLineBreak
import org.commonmark.node.StrongEmphasis
import org.commonmark.node.ThematicBreak
import org.commonmark.ext.gfm.strikethrough.Strikethrough
import org.commonmark.ext.gfm.tables.*
import org.commonmark.ext.task.list.items.TaskListItemMarker
import kotlinx.coroutines.*

private fun Node.children()=generateSequence(firstChild){it.next}.toList()

@Composable
fun MarkdownMessage(source: String, loadingHeightPx: Int = 0) {
    val latest by rememberUpdatedState(source)
    val layout by produceState<MarkdownLayout?>(null) {
        snapshotFlow { latest }.collect { text ->
            val previous = value
            value = withContext(Dispatchers.Default) { MarkdownSplitter.layout(text, previous) }
        }
    }
    val blocks = layout?.visibleIn(source)
    Column(verticalArrangement = Arrangement.spacedBy(Theme.Spacing.inline)) {
        // 空行低于已保存的滚动偏移时，列表首帧就会跳过正在恢复的回复。
        if (blocks == null && loadingHeightPx > 0) {
            Spacer(Modifier.height(with(LocalDensity.current) { loadingHeightPx.toDp() }))
        }
        blocks?.forEach { block ->
            key(block.id){
                when(val kind=block.kind){
                    is MdKind.Details -> {
                        var open by remember(kind.summary) { mutableStateOf(false) }
                        DisclosureButton(kind.label, open) { open = !open }
                        if (open) ParsedBlock(block.text)
                    }
                    is MdKind.Alert -> Surface(shape=RoundedCornerShape(10.dp),color=MaterialTheme.colorScheme.secondaryContainer){
                        Column(Modifier.padding(10.dp)){Text(kind.kind,fontWeight=FontWeight.Bold);ParsedBlock(block.text)}
                    }
                    is MdKind.Code -> SelectionContainer { CodePanel(kind.language, block.text) }
                    MdKind.Math -> CodePanel("LaTeX",block.text)
                    else -> ParsedBlock(block.text)
                }
            }
        }
    }
}

@Composable
private fun ParsedBlock(text:String){
    val doc=remember(text){MarkdownParse.parse(text)}
    SelectionContainer { Column(verticalArrangement=Arrangement.spacedBy(5.dp)){doc.children().forEach{Block(it)}} }
}

@Composable
private fun Block(n:Node){
    val colors=MaterialTheme.colorScheme
    when(n){
        is Heading -> WebText(inline(n,colors.primary,colors.surfaceVariant),fontSize=(23-n.level).sp,fontWeight=FontWeight.Bold)
        is FencedCodeBlock -> CodePanel(n.info.orEmpty(),n.literal.removeSuffix("\n"))
        is IndentedCodeBlock -> CodePanel("",n.literal)
        is ThematicBreak -> HorizontalDivider()
        is BlockQuote -> Row{
            Text("┃ ",color=colors.primary)
            Column{n.children().forEach{Block(it)}}
        }
        is ListBlock -> n.children().forEachIndexed { i, li ->
            val task = li.firstChild as? TaskListItemMarker
            Row(Modifier.padding(vertical = 2.dp), horizontalArrangement = Arrangement.spacedBy(Theme.Spacing.inline)) {
                if (task != null) {
                    val line = with(LocalDensity.current) { IosFont.body.lineHeight.toDp() }
                    Box(Modifier.height(line), contentAlignment = Alignment.Center) {
                        Sym(if (task.isChecked) "checkmark.square.fill" else "square",
                            IosFont.subheadline, Theme.Text.primary,
                            contentDescription = if (task.isChecked) "已完成" else "未完成")
                    }
                } else {
                    Text(if (n is OrderedList) "${(n.markerStartNumber ?: 1) + i}." else "•",
                        style = IosFont.body, color = Theme.Text.primary)
                }
                Column { li.children().forEach { if (it !== task) Block(it) } }
            }
        }
        is TableBlock -> {
            val rows=n.children().flatMap{it.children()}
            Column(Modifier.horizontalScroll(rememberScrollState())){
                rows.forEachIndexed { index,row -> Row{
                    row.children().forEach { cell ->
                        WebText(inline(cell,colors.primary,colors.surfaceVariant),Modifier.width(155.dp).border(1.dp,colors.outlineVariant).padding(8.dp),
                            fontWeight=if(index==0)FontWeight.Bold else FontWeight.Normal)
                    }
                }}
            }
        }
        else -> WebText(inline(n,colors.primary,colors.surfaceVariant))
    }
}

private fun inline(root:Node,accent:Color,wash:Color)=buildAnnotatedString {
    fun emit(n:Node){
        fun children(){n.children().forEach{emit(it)}}
        when(n){
            is org.commonmark.node.Text->append(n.literal)
            is SoftLineBreak,is HardLineBreak->append("\n")
            is Code->withStyle(SpanStyle(fontFamily=FontFamily.Monospace,background=wash)){
                if(n.parent !is Link && webAddress(n.literal) != null) withLink(LinkAnnotation.Url(n.literal,TextLinkStyles(SpanStyle(color=accent)))){append(n.literal)}
                else append(n.literal)
            }
            is StrongEmphasis->withStyle(SpanStyle(fontWeight=FontWeight.Bold)){children()}
            is Emphasis->withStyle(SpanStyle(fontStyle=FontStyle.Italic)){children()}
            is Strikethrough->withStyle(SpanStyle(textDecoration=androidx.compose.ui.text.style.TextDecoration.LineThrough)){children()}
            is Link -> if(webAddress(n.destination) != null){
                withLink(LinkAnnotation.Url(n.destination,TextLinkStyles(SpanStyle(color=accent)))){children()}
            }else children()
            is HtmlInline->append(n.literal)
            is HtmlBlock->append(n.literal)
            else->children()
        }
    }
    emit(root)
}

@Composable
internal fun CodePanel(language: String, text: String) {
    val clipboard = androidx.compose.ui.platform.LocalContext.current.getSystemService(android.content.ClipboardManager::class.java)
    Surface(
        shape = RoundedCornerShape(Theme.Radius.code),
        color = Theme.Surface.codeBlock,
        contentColor = Theme.Text.primary,
        border = BorderStroke(1.dp, Theme.Surface.codeEdge),
    ) {
        Column(Modifier.fillMaxWidth()) {
            Row(Modifier.padding(start = Theme.Spacing.group), verticalAlignment = Alignment.CenterVertically) {
                T(language, IosFont.footnote.medium, Theme.Text.detail, Modifier.weight(1f), maxLines = 1)
                IconButton(
                    onClick = { clipboard.setPrimaryClip(android.content.ClipData.newPlainText("代码", text)) },
                    modifier = Modifier.size(Theme.Spacing.action),
                ) {
                    Sym("doc.on.doc", tint = Theme.Text.primary, contentDescription = "复制代码")
                }
            }
            Text(text, Modifier.horizontalScroll(rememberScrollState()).padding(horizontal = Theme.Spacing.group)
                .padding(bottom = Theme.Spacing.group), fontFamily = TerminalFont.Jetbrains.fontFamily,
                fontSize = 13.sp, softWrap = false)
        }
    }
}

@Composable
internal fun MessageContent(host: hostkit.Client, message: org.json.JSONObject, preview: (String) -> Unit, loadingHeightPx: Int) {
    val role=message.getString("Role")
    val text=message.getString("Text")
    val symbol=when(role){
        "html-render" -> { ConversationVisual(host, message); return }
        "activity" -> { ActivityGroup(message); return }
        "agent"->"person.2"
        "attachment" -> { MessageAttachment(message, preview); return }
        "reasoning"->"brain"
        else -> {
            key(host, message.getString("ID")) { MarkdownMessage(text, loadingHeightPx) }
            return
        }
    }
    val detail=message.optString("Detail")
    var open by remember(message.getString("ID")){mutableStateOf(false)}
    Column {
        Row(Modifier.fillMaxWidth().clickable(enabled=detail.isNotEmpty()){open=!open}.padding(vertical=8.dp),
            verticalAlignment=androidx.compose.ui.Alignment.CenterVertically){
            val tint=Theme.Palette.mutedForeground
            Sym(symbol,tint=tint)
            Text(text,Modifier.weight(1f).padding(horizontal=8.dp),color=tint,style=IosFont.subheadline,maxLines=if(open)Int.MAX_VALUE else 2)
            if(detail.isNotEmpty()) Sym(if(open)"chevron.up" else "chevron.down",14.dp)
        }
        if(open&&detail.isNotEmpty()) SelectionContainer{CodePanel("详情",detail)}
    }
}

@Composable
fun UserMessage(source:String){
    val parts=remember(source){UserCode.parts(source)}
    Column(Modifier.padding(12.dp),verticalArrangement=Arrangement.spacedBy(6.dp)){
        parts.forEach{part->
            when(part){
                is UserCode.Part.Fence -> CodePanel("",part.code)
                is UserCode.Part.Text -> WebText(buildAnnotatedString{
                    UserCode.runs(part.text).forEach{run->
                        val start = length
                        if(run.code)withStyle(SpanStyle(fontFamily=Mono,background=Theme.Text.primary.copy(alpha=0.06f))){append(run.text)}
                        else append(run.text)
                        val matches = android.util.Patterns.WEB_URL.matcher(run.text)
                        while(matches.find()){
                            val url = webAddress(matches.group().trimEnd('.', ',', ')', ']', '。', '，')) ?: continue
                            val offset = start + matches.start()
                            addLink(LinkAnnotation.Url(url, TextLinkStyles(SpanStyle(textDecoration=androidx.compose.ui.text.style.TextDecoration.Underline))), offset, offset+url.length)
                        }
                    }
                },color=Theme.Palette.chatUserForeground)
            }
        }
    }
}
