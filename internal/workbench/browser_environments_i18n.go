package workbench

import (
	"gcode/internal/i18n"
	"gcode/internal/i18n/view"
)

type environmentLabels struct {
	title, open, create, edit, remove, clear, clearAction string
	deleteWarning, clearWarning, invalidName, failed      string
	colors                                                [8]string
}

func browserEnvironmentLabels() environmentLabels {
	if i18n.Normalize(view.Language()) == i18n.Chinese {
		return environmentLabels{
			title: "浏览器环境", open: "在新标签中打开", create: "新建环境", edit: "编辑环境", remove: "删除环境",
			clear: "清除站点数据", clearAction: "清除",
			deleteWarning: "将关闭此环境的全部标签（含固定标签），并清除登录状态、Cookie、缓存和站点数据。此操作无法撤销。",
			clearWarning:  "将清除此环境的登录状态、Cookie、缓存和站点数据，并重新加载其中的网页。此操作无法撤销。",
			invalidName:   "请输入 1 至 40 个字符的名称，不能与已有环境或默认环境重名。",
			failed:        "浏览器环境操作失败",
			colors:        [8]string{"蓝色", "绿色", "橙色", "红色", "紫色", "粉色", "青色", "黄色"},
		}
	}
	return environmentLabels{
		title: "Browser environments", open: "Open in a new tab", create: "New environment", edit: "Edit environment", remove: "Delete environment",
		clear: "Clear site data", clearAction: "Clear",
		deleteWarning: "All tabs in this environment, including pinned tabs, will close. Sign-ins, cookies, cache and site data will be erased. This cannot be undone.",
		clearWarning:  "Sign-ins, cookies, cache and site data in this environment will be erased. Its pages will reload. This cannot be undone.",
		invalidName:   "Use a unique name of 1–40 characters. Default is reserved.",
		failed:        "Browser environment operation failed",
		colors:        [8]string{"Blue", "Green", "Orange", "Red", "Purple", "Pink", "Teal", "Yellow"},
	}
}
