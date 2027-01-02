# MyGo v1.0.0-beta.20 固定补丁

GCode 使用 [MyGo v1.0.0-beta.20](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.20)，上游提交 `3d5e7e3b8e27c31eb659361ed9a400709088e0c8`。2027-01-02 已核对发布标签与 Go 模块。上游校验和为 `h1:oETA0KMQhWFNGQ+iAfmQrbnWRAru7eUY9p2+iHohWOI=`。本地修订 `rcode-native-ui.65` 包含 16 份补丁，`go.mod` 指向 `./third_party/mygo`。

## 当前补丁

编号沿用历史顺序，重放顺序以[源码锁](../third_party/mygo.lock.json)为准。

| 编号 | 用途 | 保留原因 |
| --- | --- | --- |
| [02](../patches/mygo-v1.0.0-beta.20-02-build-and-packaging.patch) | 构建与打包 | 桌面安装器、归档与安装脚本的 amd64 产物名使用 x86。沿用新版归档可执行文件清单。上游命名讨论见 [#1900](https://github.com/egoist/mygo/pull/1900)。 |
| [04](../patches/mygo-v1.0.0-beta.20-04-inline-link-input.patch) | 行内链接键盘操作 | 仅允许真正的链接接收焦点，回车和空格优先交给链接自身处理。拖选使用上游 [#3460](https://github.com/egoist/mygo/pull/3460)。 |
| [05](../patches/mygo-v1.0.0-beta.20-05-headless-e2e.patch) | 无头桌面 E2E | 独立测试构建使用内存平台运行完整事件和渲染循环。上游 [apptest](https://github.com/egoist/mygo/pull/1768) 的对话框、通知和徽章测试不能覆盖整个窗口，见 [#2508](https://github.com/egoist/mygo/issues/2508)。 |
| [06](../patches/mygo-v1.0.0-beta.20-06-loading-start.patch) | 加载指示器 | `loading.Options.Start` 以任务开始时间为动画起点，视图重建后相位延续。 |
| [08](../patches/mygo-v1.0.0-beta.20-08-microphone.patch) | Windows 麦克风 | 默认麦克风采集单声道样本供本地离线听写。来源见 [Alma 对照](alma-reference.md)。 |
| [09](../patches/mygo-v1.0.0-beta.20-09-attachment-names.patch) | 引用名称 | 复制富文本为纯文本时保留有名称的附件，跳过匿名对象。富文本格式继续保留引用标识。 |
| [10](../patches/mygo-v1.0.0-beta.20-10-paste-command.patch) | 粘贴处理 | 键盘粘贴、粘贴并匹配样式、右键菜单均经过已有的 `OnCommand`，输入框统一处理图片和结构化引用。普通文字交回编辑器。 |
| [11](../patches/mygo-v1.0.0-beta.20-11-compact-diff.patch) | 工具差异预览 | `DiffState.NoSeparators` 省去折叠条及占位。工具详情只显示变更和相邻上下文，完整 Git 差异视图沿用原有展开操作。 |
| [12](../patches/mygo-v1.0.0-beta.20-12-selection-escape.patch) | 跨行选区取消 | 上游虚拟列表会保留滚出屏幕的已选行。删除应用层复制缓存。Esc 清除活动选区，无选区时继续由应用处理。 |
| [13](../patches/mygo-v1.0.0-beta.20-13-background-webview-capture.patch) | Windows 后台网页截图 | 主窗口最小化时，已离开布局的 WebView2 在取图期间仍须绘制。只对正在取图的页面生效，取图结束后按当前窗口状态恢复。 |
| [14](../patches/mygo-v1.0.0-beta.20-14-release-webview-environment.patch) | Windows 浏览器退出 | 在 UI 线程退出前释放创建 WebView2 环境时持有的引用。多标签、多环境的窗口关闭后，进程应能正常结束。 |
| [15](../patches/mygo-v1.0.0-beta.20-15-webview-clipping-input.patch) | 网页小窗与后台页面 | 按窗口坐标计算原生网页的裁剪和遮挡区域。缩小后的网页能完整显示，同时设置了 `IgnoreInput` 和 `AccessHidden` 的页面会将点击留给上层界面。 |
| [16](../patches/mygo-v1.0.0-beta.20-16-signal-text-history.patch) | 文本输入的变更通知 | Signal 绑定的输入框和多行文本框统一按绑定值判断变更。输入、撤销、重做各通知一次，程序赋值保持静默。回归见 `TestOnChangeSignalTextHistory`。 |
| [17](../patches/mygo-v1.0.0-beta.20-17-updater-activity.patch) | 更新检查状态 | 首次检查和复查时通知桌面开始与结束，状态和可用版本一次读取。 |
| [18](../patches/mygo-v1.0.0-beta.20-18-markdown-math.patch) | 数学环境、行内公式与金额 | `ExtMathEnvironments` 让独立的数学环境保持完整，避免等号、负号被解析为标题或列表。`InlineMathView` 在定界符闭合后挂载原生元素，允许异步排版完成后改变尺寸，保留链接、格式和复制源文。数字开头的金额遇到行内代码时停止配对。回归见 `TestBareMathEnvironments`、`TestDollarMathBoundaries`、`TestInlineMathViewStreaming`、`TestInlineMathViewCopy` 和 `TestMathInlineAndDisplayContexts`。 |
| [19](../patches/mygo-v1.0.0-beta.20-19-markdown-quote.patch) | 引用背景 | 对话主题设置 `QuoteBackground` 后，普通引用使用带内边距的背景。警告块和未设置该字段的工作区保留原样。 |

## 删除记录与取舍

- 最早的 0.6.4 从 `488ec8d2` 的 5 份增加到 `e864970b` 的 14 份。当时支持独立指定应用包名和安装目录名，便于多份应用共存。现在应用、可执行文件和 bundle 均统一为 GCode。
- `4900019d` 的 0.7.3 有 29 份补丁。`620a1703` 升到 0.7.4 后，上游已提供占位符颜色、光标宽度、滚动条、通知上下文、更新版本查询、Markdown 锚点和部分无障碍处理，保留 21 份。`811beb39` 改用上游悬停和文件拖放，减至 19 份。
- `31a98bb0` 升到 0.8.3 后保留 16 份。之后又增加了编辑区裁剪、行内代码字号、工具差异折叠（`0c4da555`）等修复。到 `d7634be9` 的 0.10.0 共 22 份。`50b7e7df` 升级 0.11.1 后合并为原生 UI、平台、打包和框架身份 4 份。文件数量与功能数量不同。
- 2026-12-11，`a484a45a` 按确认去掉标签提示专用字形定位，仍保留其余原生 UI 补丁。随后 `ea1953bb` 同步 MyGo 1.0 beta.10，删除 4,795 行的 `mygo-v0.11.1-01-native-ui.patch`。当时的文档明确留下若干待复核项。1.0 采用挂载后由信号更新的控件树，旧的逐帧构建、句柄和生成包装代码不再适用。
- 本次从 `a484a45a` 恢复 09、10、11 的行为。上游复制纯文本时会丢掉对象名，键盘和右键粘贴会绕过命令回调。原有快捷键单独处理图片的逻辑已移除。工具预览原先用 `ExpandUnchanged` 显示整份文件，单行变更上下各 100 行的测试中高度为 4040，恢复后与上下各 3 行相同。
- `12406340` 升级 beta.11 后，Markdown 代码块制表宽度直接用上游 [TabSize](https://github.com/egoist/mygo/pull/3291)。应用通过[系统代理查询](https://github.com/egoist/mygo/pull/2877)自行决定代理优先级。
- `687afa33` 删除已无调用方的鼠标移动按钮编码。`d31ca509` 改用 WebView2 原生数据目录，`a05ba138` 采用 Android [表面重建](https://github.com/egoist/mygo/pull/2221)，`5de7c213` 移除只剩注释和测试的旧平台补丁。`1616e3d6` 在 beta.14 改用[上游更新器接口](https://github.com/egoist/mygo/pull/3401)和行内链接拖选。
- `f250b6fb` 的 beta.15 升级留在本地备份分支，当前主线由 beta.14 直接升级。02 基于该提交，另同步 AppImage 与 PKGBUILD 的归档名测试。beta.16 的 Markdown 链接由应用处理后返回 true，更新器通过 CheckStatus 同步检查状态与可用版本，首次检查和复查的开始、结束均触发 OnCheckingChange。更新器通过 `updater.SetHTTPClient` 继续使用应用代理。
- 07 原先对无变化帧按固定阈值补等待。beta.16 的 [waitRefresh](../third_party/mygo/internal/gpu/d3d11/d3d11.go) 按显示器实际周期计算上下界，未知刷新率时按 60 Hz 估算，见 `TestWaitRefreshUsesDisplayPeriod`。采用上游实现，移除旧阈值。

| 其余历史修复 | 当前处理 |
| --- | --- |
| 弹层定位、截断提示、跨行选择 | 使用 `AttachTo`、`Placement.EdgeMargin`、`TooltipWhenTruncated` 和列表原生选区。回归见 `TestAttachEdgeMargin`、`TestTooltipTruncated`、`TestSelectionIntoListHoldsAsItScrolls`。 |
| 按键、输入法、编辑区域裁剪 | 使用原生 `ObserveInput`、`EditorBase`、`OnKey` 和滚动剪裁。应用测试覆盖组合输入、撤销、焦点及长草稿绘制边界。 |
| 旧编辑器缓存、选择和列表生命周期 | 新版[编辑器](../third_party/mygo/ui/richtext/editor.go)按文档版本更新，选区由[选择作用域](../third_party/mygo/ui/textselect.go)维护。旧版每帧重建的句柄和无障碍树读取的 `listFrame.s` 均已移除。 |
| 分隔条、折叠与动效 | GCode 工作区自行管理拖动和面板几何。动效使用 `SetMotion` 和应用过渡，滚轮即时响应。旧 Split 命中宽度和滚轮缓动会改变现有交互。 |
| 字号与固定行高 | 对话主题使用字号比例、代码行高及行内代码字号。旧固定 DIP 值没有现行调用方，保留缩放行为。 |
| Windows | 使用上游 [UIA](https://github.com/egoist/mygo/pull/1007) 和[固定小窗口尺寸](https://github.com/egoist/mygo/pull/2573)处理。浏览器使用 `WEBVIEW2_USER_DATA_FOLDER` 隔离数据，内置终端过滤该变量。 |
| 旧移动端 | 旋转补帧、[导航栏对比度](https://github.com/egoist/mygo/pull/3674)与 [ABI 筛选](https://github.com/egoist/mygo/pull/2250)已有上游实现，当前手机端为 Kotlin 和 SwiftUI。 |

## 验证

beta.20 的 16 份补丁从未修改的模块依次重放，4,959 个文件与源码锁逐字节一致。04 通过新版节点的键盘回调处理链接，10 使用已本地化的粘贴菜单，12 在取消选区时停止边缘滚动和触摸拖动。14 保留重复退出保护，在锁外释放 WebView2 环境。15 保留两阶段布局，按全局坐标裁剪。18 沿用上游对金额和变量的边界判断，补充金额后接行内代码的回归。

`go tool mygo migrate-ui` 针对 1.0 以前的接口。此次检查了独立副本中的 29 个改写文件和 52 条提示。GCode 已使用 1.0 的信号和绑定，保留应用方法显式接收的窗口上下文。

以下为 beta.16 时的历史回归。使用 Go `-overlay` 逐组换回 beta.16 的原始实现，保持同一组测试和调用接口。差异预览保留 `NoSeparators` 字段供测试设置，仅换回排版逻辑。下表各项在本地补丁启用时均通过。

| 补丁 | 换回上游行为后的实测结果 | 回归测试 |
| --- | --- | --- |
| 04 | 深浅主题下，空格键都会多打开一次链接 | `TestLinkNativeActivationAndPreference` |
| 09 | 复制两处名为 Review 的附件，纯文本中两处名称都丢失 | `TestAttachmentNamesSurvivePlainTextClipboard` |
| 10 | 四个粘贴入口只有一个触发回调，其余直接插入原始文本 | `TestPasteHookAcrossEntryPoints` |
| 11 | 两个分隔条共占 64 个逻辑像素，预览高度为 204，预期 140 | `TestDiffViewerNoSeparators` |
| 12 | Esc 触发了应用快捷键，原有三行选区仍可复制 | `TestSelectableEscapeCancelsSelection` |
| 13 | 换到另一个对话、最小化、从手机刷新原页后，网页截图调用不返回，手机请求超时 | `TestDesktopBrowserLive`（Windows 原生） |
| 14 | 清理流程已返回，含有多个网页环境的测试进程仍超过 20 秒未退出 | `TestDesktopBrowserPersonal`（Windows 原生，连续关闭和重启） |

[源码校验](../scripts/frameworkpin/pin.go)核对版本、替换目录、补丁顺序、每份补丁 SHA-256 和整棵源码树。树指纹按 UTF-8 路径排序，逐项写入路径、NUL、文件 SHA-256 十六进制和换行。[构建信息](../internal/appinfo/framework.go)把版本、修订号和树指纹写入正式程序。发布验证还检查实际模块和二进制标记。

```sh
go run ./scripts/check-framework.go
go test -tags=integration -count=1 ./scripts/frameworkpin
go test -count=1 github.com/egoist/mygo/ui github.com/egoist/mygo/ui/richtext github.com/egoist/mygo/ui/editor github.com/egoist/mygo/ui/markdown/...
go test -count=1 ./internal/linkui ./internal/desktop -run 'Test(LinkNativeActivationAndPreference|MathInlineAndDisplayContexts)'
go test -count=1 ./internal/desktop -run 'Test(ComposerPromptClipboardReference|ComposerPastesClipboardImageFromItsShortcut|ActivityDiffCollapsesDistantContext|ActivityDiffFillsViewportWidth|TranscriptSelectionCopiesAfterItsRowsScrollOut)'
go tool mygo vet .
go run ./scripts/desktop-e2e
```

[重放测试](../scripts/frameworkpin/replay_test.go)通过 Go 获取锁定版本，核对模块校验和并复制到临时目录。关闭 Git 自动换行转换后，逐项执行 `git apply --check` 与 `git apply`，最后比较文件数和树指纹。常规源码检查无需下载上游。升级时先在未打补丁的版本运行对应回归，确认上游已解决后再移除本地补丁。
