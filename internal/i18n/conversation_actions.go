package i18n

// Queue editor messages supplement the shared conversation action labels.
const (
	MessageNoLongerQueued    = "This message is no longer queued."
	ClearCurrentDraft        = "Send or clear your current draft first."
	MoveToComposer           = "Move to composer"
	EditAnnotationsOnDesktop = "Edit this message on the desktop to keep its annotations."
)

func init() {
	chinese[MessageNoLongerQueued] = "这条消息已不在队列中。"
	chinese[ClearCurrentDraft] = "请先发送或清空当前草稿。"
	chinese[MoveToComposer] = "移到输入框"
	chinese[EditAnnotationsOnDesktop] = "请在桌面端编辑这条消息以保留批注。"
}
