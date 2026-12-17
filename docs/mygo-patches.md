# MyGo v1.0.0-beta.13 固定补丁

GCode 固定使用 [MyGo v1.0.0-beta.13](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.13)，
上游提交 `fbcf77d06fc99d7571974b5dc8e1c98bbdc32995`。Go 校验上游模块，
`go.mod` 使用 `./third_party/mygo` 的本地源码，补丁身份为 `rcode-native-ui.52`。

| 顺序 | 补丁 | 本地行为 | 上游状态（2026-12-17 核查） |
| --- | --- | --- | --- |
| 1 | [构建与打包](../patches/mygo-v1.0.0-beta.13-02-build-and-packaging.patch) | 安装包命名与发布配置、Android 导航栏对比度主题。 | 导航栏选项已合并进 `main`（[#3674](https://github.com/egoist/mygo/pull/3674)，2026-12-13）但未发布；产物统一命名的 [#1900](https://github.com/egoist/mygo/pull/1900) 仍在审阅。 |
| 2 | [版本检查](../patches/mygo-v1.0.0-beta.13-03-update-check.patch) | 手机原生界面复用版本比较和译文（`mobile/` 的设置页与更新检查调用）。 | [#3401](https://github.com/egoist/mygo/pull/3401) 未合并。 |
| 3 | [行内链接输入](../patches/mygo-v1.0.0-beta.13-04-inline-link-input.patch) | 保留点击打开、跨链接拖选以及链接自己的键盘处理。本地同步了该 PR 的审阅修复和三项拖选回归。 | [#3460](https://github.com/egoist/mygo/pull/3460) 已审阅通过并推送修复（`4f2167a6`），未合并。 |
| 4 | [无头桌面 E2E](../patches/mygo-v1.0.0-beta.13-05-headless-e2e.patch) | 测试构建在内存平台运行事件和渲染。 | 上游 [issue #2508](https://github.com/egoist/mygo/issues/2508) 仍开放；[#1768](https://github.com/egoist/mygo/pull/1768) 的 `apptest` 只覆盖对话框、通知和徽章。 |

四个补丁在上游都没有可直接替代的已发布实现，升级时仍需逐项重放。
上游合并并发布后，删除对应补丁并把行为交回上游；每次核查先看这些条目的状态。
2026-12-17 已在上述 [#3460](https://github.com/egoist/mygo/pull/3460)、
[#3401](https://github.com/egoist/mygo/pull/3401) 与
[#2508](https://github.com/egoist/mygo/issues/2508) 留言跟进，等上游回应。

2026-12-17 移除原「平台」补丁：它只改 `AccessNode.Bounds` 的注释并附带框架内部的
Windows UIA 回归测试，GCode 没有代码读取该注释表达的差异，构建与运行不受影响。
移除后源码树指纹与补丁身份随之更新。

Markdown 代码块制表宽度直接使用上游 [#3291](https://github.com/egoist/mygo/pull/3291)。
GCode 的 GitHub 下载和应用更新通过上游 [#2877](https://github.com/egoist/mygo/pull/2877)
提供的原生查询继续优先采用系统代理。

上游已经实现 Android 返回键对现有浮层路由的检查，合并时保留上游的实现。
Windows 无阴影的固定小窗口使用上游的尺寸处理（[#2573](https://github.com/egoist/mygo/pull/2573)）。
Markdown 默认行内代码大小由上游决定（[#2231](https://github.com/egoist/mygo/pull/2231)）。
GCode 对话正文仍显式使用与周围文字相同的字号。
Windows Android 构建使用上游自带的 Gradle 包装器。
Android ABI 筛选直接使用上游 `android.abis`（[#2250](https://github.com/egoist/mygo/pull/2250)）。
Windows UIA 服务端提供者的标志已由上游修复（[#1007](https://github.com/egoist/mygo/pull/1007)）。
已删除 Windows 鼠标移动事件的本地按钮编码。MyGo 1.0 的输入观察器只接收
按下和释放，鼠标移动使用框架自身记录的按键，GCode 已没有该编码的调用方。
Android 旋转使用上游 [#2221](https://github.com/egoist/mygo/pull/2221) 的 EGL 表面重建。2026-12-14，移除本地补帧的独立构建在 OPPO PDKM00 未配对首页连续三次横竖屏往返，无需触摸即可重新显示。

Windows 使用上游支持的 `WEBVIEW2_USER_DATA_FOLDER` 隔离浏览器数据。外部显式设置优先，否则使用运行目录下的 browser。内置终端过滤该变量，防止其他应用共享浏览器数据。

桌面更新清单沿用 MyGo 的生成流程。beta.13 为新版本校验 `signature2`，绑定应用、平台、版本与文件摘要。构建仍生成现有版本使用的摘要签名。[MyGo 更新文档](https://github.com/egoist/mygo/blob/v1.0.0-beta.13/docs/updates.md)

旧的原生 UI 补丁保存在 `a484a45a`。标签页提示的 Windows 专用字形定位
已按确认移除。截断提示、点状下划线、链接字重和列表文本选择可采用
新版的原生能力。迁移期间需逐项复核旧补丁中的弹层定位、输入快照、
富文本编辑状态、固定行高、分栏拖动和动效偏好。相关调用仍需按 1.0 的
挂载与响应式状态模型改写。

## 身份与重放

[源码锁](../third_party/mygo.lock.json)记录上游模块校验和、补丁顺序、各补丁 SHA-256、
文件数量及源码树指纹。[校验代码](../scripts/frameworkpin/pin.go)固定上述身份。
发布构建把这组身份写入 [GCode 自己的构建信息](../internal/appinfo/framework.go)。
包校验同时检查可执行文件内的指纹和 Go 记录的 MyGo 模块版本及替换路径。
树指纹按 UTF-8 路径排序，再逐项哈希路径、NUL、文件 SHA-256 十六进制和换行。

从 Go 校验通过的 v1.0.0-beta.13 模块源码开始，设定 `core.autocrlf=false`，
按源码锁顺序逐项运行 `git apply --check` 和 `git apply`。
结果需与 `third_party/mygo` 的文件集合和文件字节完全一致。

```sh
go mod download -json github.com/egoist/mygo@v1.0.0-beta.13
go run ./scripts/check-framework.go
go tool mygo vet .
```

## 上游版本核查

2026-12-17 核查：模块代理可得的最新发布版仍是 v1.0.0-beta.13，与本节锁定版本一致，
`scripts/check-framework.go` 校验通过。上游 `main` 另有 215 个提交未发版，最新为
`bf8c9b5604e8`（2026-12-17），伪版本 `v1.0.0-beta.13.0.20261217031910-bf8c9b5604e8`。
GCode 不跟进未发布提交：五个补丁中只有
[构建与打包](../patches/mygo-v1.0.0-beta.13-02-build-and-packaging.patch) 在 `main` 上冲突，
因为它与上游同期合并的 Android 导航栏对比度改动（[#3674](https://github.com/egoist/mygo/pull/3674)）
和命名、打包区域重叠，跟进需重做这部分并重新验证。待上游发版后按下表流程整体升级。

复查可用 `https://goproxy.cn/github.com/egoist/mygo/@v/main.info` 取 `main` 伪版本，
`@v/list` 取已发布版本；`github.com` 直连与 `proxy.golang.org` 在本机网络下不可用。
