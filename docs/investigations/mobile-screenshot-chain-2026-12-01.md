# 移动端截图与双宿主验收

参考来自用户提供的六张 1440×3200 图片。产品范围沿用三栏「对话 / 文件 / 我的」。设置页使用 GCode 已有功能和版本号。参考图上的 Bot 和语音等其他产品功能不属于 GCode 移动端。

## 实测记录

| 项目 | 证据 |
| --- | --- |
| OPPO 真机对话、文件、设置 | `output/mobile-screenshot-goal/paired-reference-comparison.png`，上排参考图，下排最终 APK |
| 未配对三页 | `output/mobile-screenshot-goal/unpaired-reference-comparison.png`，中间构建的真机基线 |
| Windows 桌面同进程核心 | 手机发送 `say hi` 后收到实际供应商回复，`12-windows-live-reply.png`。项目内文本预览见 `09-paired-file-preview-win.png` |
| Linux 无界面宿主 | 手机发送 `say hello` 后收到实际供应商回复，`13-linux-live-reply.png`。项目内文本预览见 `11-paired-file-preview-linux.png` |
| 设备切换 | 最终包在 Linux 子目录打开选择器后切换 Windows，文件页仍在前台并显示 Windows 项目。见 `16-final-picker-from-open-directory.png` 与 `17-final-windows-after-file-switch.png` |
| 订阅与文件范围 | 包级测试覆盖快速切换会话后保留历史、设备令牌隔离、路径约束和 UTF‑8 文件预览 |

两个真实宿主分别使用隔离的中继实例。Windows 宿主是当前 checkout 构建的原生桌面程序，Linux 宿主运行于现有服务器的隔离配置中，真机通过 Wi‑Fi 的 ADB reverse 和 SSH 转发进入该测试中继。生产中继的检查覆盖健康状态。真机回归修复了设备选择面板有时落在视口外、长项目路径把文件页右侧箭头推出屏幕的问题。

第二轮对照使用 Windows 验收宿主上的七个已登记项目及十三条项目会话。真机验证了空闲时居中的搜索提示、键盘输入 `ros` 后只显示 Roslyn 项目、两台已配对宿主同时在线，以及设置页的关于入口与当前版本。三页对照已替换为这一轮截图。项目摘要优先使用已获取的最近会话消息，正文尚未到达时使用会话标题。设备在线统计通过各设备的已认证中继连接探测，当前设备使用实际订阅状态。

第三轮补齐搜索框中央的图标与文字组合，并在配对表单加入「粘贴配对链接」。粘贴只填入表单，用户点连接才发起请求。两台通过 TLS 中继连接的测试宿主覆盖该交互。最新 APK 已安装到 OPPO，配对表单截图见 `28-pairing-link-entry.png`。

公网中继使用现有授权完成 TLS、认证握手、健康检查及快照读取。OPPO 随后通过公网中继消费一次性配对码，建立已认证的订阅，原有两台隔离宿主的绑定仍可见。设备管理取证见 `18-public-relay-paired-computers.png`。现网宿主对新项目文件接口返回 401。真实模型发送和文件预览的完整真机记录来自上述两台隔离宿主。

第四轮在同一台 Linux 服务器上启动了限时的独立验收宿主和公网 TLS 中继。最终 APK 在 OPPO 上完成公网配对、进入「公网验收项目」、打开 `src/acceptance.txt`，无障碍树与截图都确认了服务器文件的内容。该路径直接连接公网中继，不经过 ADB reverse 或 SSH 转发。验收服务与生产服务使用各自的配置和数据。证据见 `30-public-linux-file-preview.png`。

设置页使用本轮参考图重新测得的尺寸。卡片左右边距和内边距调整为 14 DIP，卡间距调整为 22 DIP，行标题和值调整为 15 pt。最终 APK 的真机页见 `31-settings-card-density.png`。

第五轮在同一个公网验收宿主配置真实模型。OPPO 创建会话并提交无副作用的问候测试，收到供应商回复，界面记录用时 6 秒和 4171 Token。软键盘点按产生的问候文字有拼写偏差，回复仍完整到达。截图见 `32-public-linux-model-reply.png`。使用独立包名安装了同源的未配对构建，保留原 APK 内的配对数据，刷新了 `unpaired-reference-comparison.png`。同名设备现在在管理列表显示各自的中继地址及宿主 ID，OPPO 已验证公网生产地址与公网验收地址可区分，见 `36-distinct-device-endpoints.png`。

第六轮将 Windows 原生桌面实例经独立公网 TLS 中继接入同一部 OPPO。手机通过一次性码配对，使用 SPKI 指纹验证桌面宿主，打开其项目文件并收到真实模型回复。又从 Windows 文件预览内切换到公网 Linux，文件页显示 Linux 项目。证据为 `37-public-windows-file-preview.png`、`39-public-linux-after-windows-switch.png` 和 `41-public-windows-model-reply.png`。两条新增公网路径使用限时中继端口与独立的数据目录。

未配对对话页按参考图重绘像素图案并收紧上下间距。按屏宽归一到 360 DIP，空态图标顶部与参考图的差距从 8.42 DIP 降到 2.42 DIP，按钮宽度为 276 DIP，与参考图相同。更新后的真机证据为 `40-pairing-empty-state.png` 与 `unpaired-reference-comparison.png`。

第七轮按参考图调整了配对、安全、主题和字号图标。配对入口和未配对按钮共用同一个图标。OPPO 对照已更新，见 `42-unpaired-conversations.png`、`43-unpaired-settings.png`、`44-unpaired-files.png`。本轮安装包 SHA-256 为 `92A139886673A71148064C6172B5EF06543E5166F8C6F293579F20C4D3B8F269`。公网模型与文件截图来自此前的构建。复查时 Linux 公网验收服务已达到时限并停止，常驻公网中继保持在线。

同源的 OPPO 隔离包实际点选「深色」并核实选中状态，设置页截图见 `45-settings-dark-native.png`，取证后切回「跟随系统」。桌面设置控件与移动端窄屏回归通过。设计包分隔符检查仍定位到 `internal/workbench/browser.go:364`，该行与当前基线一致。

第八轮将底栏「对话」图标改成参考图的空心气泡，安装包 SHA-256 为 `4A61F1749AEA8F69881FFADB9195A2AB6CAAC06A1B00F4609C412A184D62660F`。未配对对照更新为 `48-unpaired-conversations.png`、`49-unpaired-settings.png` 与 `50-unpaired-files.png`。

Windows 原生桌面宿主的真实模型调用了「读取」工具。OPPO 经隔离中继打开会话，折叠行显示文件路径与行数，展开后显示测试文件正文。测试请求由验收控制台提交，折叠和展开由 OPPO 实际操作。见 `46-native-tool-result-collapsed.png` 和 `47-native-tool-result-expanded.png`。

修复工作台浏览器设备菜单的分隔符后，`CGO_ENABLED=0 go test ./... -timeout=8m` 全仓通过。MyGo 静态检查、桌面设置控件门禁以及原生 `TestDesktopLocalSettingsPersistence` 已通过。Linux 宿主和中继通过静态构建和无界面依赖检查。

第九轮用 Android 36 模拟器以 1440×3200、640 dpi 捕获同源构建，输出 `android-reference-size/unpaired-comparison.png`。每屏先核对无障碍树是否处在对应页面，再取原始截图。与参考图相同分辨率下，两个配对按钮的像素宽度均为 1104。模拟器的配对按钮比参考图下移约 41 像素，图标顶部下移约 46 像素。OPPO 上同样的两个元素归一后略高于参考位置。设备安全区和字体差异仍影响纵向位置。

在 OPPO 上核对第八轮 APK 的安装包哈希后，从手机停止 Windows 桌面宿主上的运行。受控的慢速模型流用于留出点按时间，实际命令经过隔离中继。宿主记录从 `running` 变为 `interrupted`，结束原因为 `userStop`，运行 2.2 秒。证据见 `48-native-running-before-stop.png` 和 `49-native-run-stopped.png`。

实际停止并重启同一隔离中继后，OPPO 保留已打开的会话并自动恢复订阅。之前的文件读取结果仍可查看。手机从原会话发送 `hi` 后收到了真实模型回复，宿主记录正常结束，用时 9.8 秒。证据见 `50-native-relay-disconnected.png`、`51-native-relay-reconnected.png` 和 `52-native-reconnected-new-reply.png`。

## 会话工作区与原位接续

手机对话页可以打开实际会话目录并在抽屉内预览文本。用真实 Git 工作树验证了该接口按会话选择根目录，也验证了读取权限、相对路径和越界阻断。原生组件测试覆盖窄屏和宽屏、会话草稿隔离、按设备恢复目录，以及 scoped 正文加载前保留滚动偏移。

OPPO 经隔离中继打开 Windows 原生桌面宿主的 `src/acceptance.txt`。首轮在应用内点「完成」后保留草稿，Android 系统返回键却把应用退到后台。修复了 MyGo 对抽屉快捷键的事件回执，并加入系统返回事件回归。首轮取证目录为 `output/mobile-screenshot-goal/resume/`。

复测安装包 SHA-256 为 `5010FA4577DA747E9F822697526F59C6189C6B97B48ED1ACEC5068471C26630B`，与 OPPO 已装包一致。无障碍树先确认 Windows 宿主的测试文件正文，按 Android 系统返回后确认相同的会话标题和未发送草稿 `draft`，前台应用仍为 GCode。复测截图为 `resume/06-session-working-file-preview.png` 和 `resume/11-android-back-restores-conversation.png`。当前源码全仓 Go 测试及 MyGo 静态检查通过。

在 OPPO 文件页依次浏览 Windows、Linux 两台宿主的 `src` 子目录。往返切换后，设备选择器与文件列表均显示目标宿主，并恢复各自目录。无障碍树确认显示 `acceptance.txt`。对照见 `resume/09-windows-files-remembered-directory.png`、`resume/12-linux-files-before-switch.png`、`resume/13-windows-files-restored.png` 和 `resume/14-linux-files-restored.png`。

同一 APK 经隔离中继打开 Linux 无界面宿主的项目会话，在工作区预览 `src/acceptance.txt`，无障碍树和截图均显示正文 `Linux headless host file content`。证据见 `resume/15-linux-session-working-file-preview.png`。

配对态三栏使用同一 APK 重新采集，对照见 `resume/paired-comparison.png`，上排为参考图，下排为 OPPO。列顺序为对话、文件、设置。文件页中的较长 Windows 路径仍容易截断成相同的前缀。新版新增工作区由隔离链路验收，前述真实模型和公网验收证据对应此前的 APK。

## 2026-12-02 同分辨率对照与公网复测

项目路径按可用宽度从开头省略，保留末级目录。短路径完整显示，无障碍描述使用完整路径。设置页语言入口换成参考图中的「文/A」类图标，顶栏内边距由 4 调整为 12 DIP。按屏宽归一后，新建对话图标中心在参考图为 326.75 DIP，前版 OPPO 为 333.83 DIP，本轮 OPPO 为 325.83 DIP，同源模拟器为 325.88 DIP。状态栏与系统导航区仍存在设备差异。

使用 Android 36 模拟器在 1440×3200、640 dpi 重拍本轮同源 x86_64 构建。测量按 360 DIP 归一，分辨率与参考图相同。取证覆盖配对前后三栏，配对态读取 Windows 验收项目。对照见 `fidelity-next/visual/unpaired-comparison.png` 和 `fidelity-next/visual/paired-comparison.png`，上排参考图，下排模拟器。各有实际无障碍树校验。三栏导航与设置内容按 GCode 业务范围呈现。

OPPO 上公网复测的 ARM64 安装包 SHA-256 为 `5C9DF0ADA917FB44AA49A79E48CD3022BFFB5390B4D4E83BA64597AD9FBF8B17`。手机直接通过公网 TLS 中继进入 Windows 桌面验收宿主，在会话工作区读取 `src/acceptance.txt`，返回后以手机键盘发送 `hi` 并收到真实模型回复。截图见 `fidelity-next/public/02-windows-workspace-preview.png` 和 `fidelity-next/public/03-windows-model-reply.png`。

手机在文件页从 Windows 切到 Linux，界面仍在文件页，并显示目标设备的项目。随后在 Linux 无界面宿主的会话工作区读到 `src/acceptance.txt`，按 Android 返回键回到对话，发送 `hi` 并在真机收到真实模型回复。截图见 `fidelity-next/public/05-public-host-switcher.png`、`fidelity-next/public/06-linux-files-root.png`、`fidelity-next/public/07-linux-workspace-preview.png` 和 `fidelity-next/public/08-linux-model-reply.png`。两条公网路径均使用限时验收中继和隔离宿主配置。

本轮 `CGO_ENABLED=0 go test ./... -timeout=8m`、桌面共享设置控件检查、`go tool mygo vet .` 和 `git diff --check` 均通过。

## 2026-12-02 系统栏与列表密度

移动窗口根背景跟随应用主题，Android 的状态栏和导航栏继续使用系统控件。应用指定浅色或深色时，系统图标随页面改用反向明度。选择「跟随系统」时恢复 Android 的自动外观。组件回归覆盖同一窗口中切换主题后的上下安全区背景。

对话项目列表在搜索框下增加 8 DIP 留白。项目文件行统一使用 7 DIP 行内竖向间距，并在原图标框内调整文件夹的形状。按 1440×3200 截图测量，文件夹图形高由 88 增至 105 像素，参考为 107。项目文件行间距由 234 降至 226 像素，参考为 227.5。模拟器浅色状态栏的背景采样从 `#FFFFFF` 变为与参考图相同的 `#F5F5F5`。本轮双态六屏对照见 `chrome-density/visual/paired-comparison.png` 和 `chrome-density/visual/unpaired-comparison.png`。

OPPO 安装包 SHA-256 为 `992BB78BC14D5318F620B59B3EAFBF88B0ED253B832F43CF858653ECE181DEFB`。Android 保持浅色时，在应用内分别选择浅色和深色。浅色页面与顶部状态栏均为 `#F5F5F5`，深色均为 `#121212`，图标分别为深色和浅色。OPPO 的三键系统导航区仍有单独的底色，浅色采样为 `#FEFEFE`、深色为 `#0B0B0B`。真机证据见 `chrome-density/oppo/paired-comparison.png` 和 `chrome-density/oppo/04-dark-settings.png`。本轮全仓 Go 测试、桌面共享控件检查、MyGo 静态检查通过。

## 2026-12-02 三键导航与配对位置

GCode APK 在 Android 10 及以上使用项目级主题配置关闭三键导航栏的额外底色。状态栏与底部导航区由窗口页面背景承托，按键仍由 Android 绘制。OPPO 的浅色背景实测为 `#F5F5F5`、导航图标笔画为 `#626262`，深色背景为 `#121212`、笔画为 `#A0A0A0`。软键盘弹出时系统接管该区域，Android 返回键可正常收起键盘，之后导航区恢复页面颜色。应用已恢复「跟随系统」。见 `balanced-layout/oppo/03-light-settings.png`、`balanced-layout/oppo/04-dark-settings.png` 和 `balanced-layout/oppo/05-light-ime.png`。

竖屏配对空态根据上、下系统安全区的差抵消内容组的纵向漂移。按 1440×3200 比较配对按钮绿色矩形的顶边，参考图为 1809 像素，上一轮模拟器为 1850 像素，当前模拟器和 OPPO 等比归一后均为 1807 像素。配对位置的对照见 `balanced-layout/oppo/pairing-position.png`，从左至右为参考图、模拟器和独立未配对构建在 OPPO 上的截图。对话项目拼图也调整了内边距和格间距，320 DIP 渲染测试覆盖两列和三列组合。

本轮 ARM64 APK SHA-256 为 `1B45A26CB4C34FAE07B94BC1A2FD1F9899482A54BBCA6607A61DA80374EF19CD`，与 OPPO 已装包一致。OPPO 上的配对态对话、文件、设置取自该包，并连到本机 Windows 原生隔离宿主。`balanced-layout/visual/paired-comparison.png` 和 `balanced-layout/visual/unpaired-comparison.png` 是同源 1440×3200 六屏对照。全仓 Go 测试、桌面共享控件检查、MyGo vet、Android 主题资源生成定向测试均通过。

## 六屏共有布局复核

配对态头部用设备在线圆点作纵向锚点，以分辨应用布局与系统安全区。参考图圆点覆盖 y=201–229，模拟器覆盖 y=253–284。模拟器坐标减 52 像素后，四项共有布局如下。区间为左闭右开，原图均为 1440×3200。

| 元素 | 参考图 | 同源 Android 模拟器 |
| --- | --- | --- |
| 搜索框顶边 | 306 px | 305 px |
| 首个对话项目拼图 | y=490–658 px | y=493–661 px |
| 首个蓝色文件夹图形 | y=352–459 px | y=356–461 px |
| 文件项目间距 | 227.5 px | 226 px |

未配对页按全屏坐标，配对按钮顶边相差 2 像素。参考图的项目名、会话数量、时间和路径与 Windows 验收数据不同，三栏导航和设置项也有已定的产品差异。搜索、时间和文件路径使用对比度更高的 `#6E6E6E` 文本，参考图相应文字接近 `#A8A8A8`。这些结果只用于核对共有控件，不计算整图像素相似率。

同一份 ARM64 APK `1B45A26C…` 已在 OPPO 经两个限时公网 TLS 中继复测。Windows 原生桌面与 Linux 无界面宿主均打开了真实 `src/acceptance.txt`，两端显示不同的测试文件正文。手机分别返回原会话、发送 `hi` 并收到真实模型回复。Windows 显示约 3 秒，Linux 显示约 4 秒。文件页也在这次复测中实际完成了 Windows 到 Linux 的切换。截图在 `balanced-layout/public/02-public-windows-workspace.png`、`03-public-windows-model-reply.png`、`04-public-host-switcher.png`、`06-public-linux-workspace.png` 和 `07-public-linux-model-reply.png`。生产中继只读健康探测通过。

## OPPO 帧率门禁采集

运行器已核对 APK 哈希并自动采集 GCode BLAST 图层的呈现时间戳。诊断界面在运行结束后再排序计算百分位。诊断构建 APK 哈希为 `2E963B3425212F5924C6F3A303CDECE712BD267083282C283E05204A2E1F9FBF`。OPPO 首次运行记录到 120 Hz 与 60 Hz 的 SurfaceFlinger 周期变化，证据保留在 `frame-validation/physical-frame-gate.json`。

复测采集到 908 次呈现、907 个间隔，Go 工作 p99 为 1.427 ms，显示间隔 p99 为 16.528 ms，平均呈现率约 60.41 fps。采集期间有一次读失败，后续采样找回了重叠时间戳。面板报告刷新率约 120 Hz，采集到的 SurfaceFlinger 周期稳定在 16.667 ms。按面板预算，907 个间隔全部超预算。采用 60 Hz 比较时，仍有 3 个间隔超过 16.667 ms。实测和复评均退出 1。原始报告见 `frame-validation/physical-frame-gate-rerun.json`。复测后已将完成公网验收的 APK `1B45A26C…` 恢复到 OPPO 并核对已装包哈希。

## 本次交付验收

原会话 `7rw632gp4vfd` 的 2026-11-30 22:13 消息将高刷与平板安排在后续。22:17 明确 Linux 无桌面宿主通过中继验收。2026-12-01 17:42 确定两个居中设备选择器、对话页右上新建按钮、文件页无侧边操作、设置页添加设备。验收按这些产品行为与六张参考图交叉核对。

| 验收项 | 实测或检查 |
| --- | --- |
| 三栏配对前后共六屏 | `balanced-layout/visual/unpaired-comparison.png`、`balanced-layout/visual/paired-comparison.png`。同为 1440×3200，使用该工作树同源原生构建。配对按钮绿色区域宽度均为 1104 px。未配对文件页的标题水平中心差 1 px，按相邻屏的系统区锚点校正后纵向中心差 2 px。设置卡片横向边界均为 x=56 与 x=1384，共有行距约 184–186 px。 |
| 真机与界面行为 | OPPO 上核对安装包 `1B45A26C…`，检查对话、文件、我的、浅色、深色和系统返回键。配对、设备隔离、窄屏和宽屏回归由移动端 Go 测试覆盖。 |
| Windows 桌面端 | 同一 APK 通过公网 TLS 公共地址接入隔离的 Windows 原生桌面宿主，读取会话目录文件后返回会话并从手机发起真实模型请求。 |
| Linux 无界面端与中继 | 同一 APK 在文件页切换到 Linux，读取该宿主文件并收到真实模型回复。宿主依赖树不含 MyGo 或桌面 UI。两端验收链路通过公网中继，未经过 ADB reverse 或 SSH 转发。 |
| 源码与回归 | 全仓 Go 测试、桌面共享控件检查及 MyGo vet 通过。复查移动端、远程协议、宿主中继、Windows 和 Linux 入口的定向 Go 测试通过。 |

视觉对照的系统图标、导航方式、字体渲染和示例内容仍有差异。三栏和设置项按 GCode 产品要求实现。公网测试使用限时隔离环境，常驻生产环境只做健康检查。高刷与实体平板验收沿用原会话的后续安排，保留真机帧率门禁未通过的原始结果。

## 2026-12-02 BaoCode 对话详情真机复核

在同一台 OPPO A92s 5G 上打开 BaoCode 的项目会话、空对话和已有对话，实际点开工具输出、回复原文、更多菜单、工作区、全部改动、重命名、添加来源、模式、审批、模型和上下文面板。截图位于 `output/mobile-screenshot-goal/baocode-live-audit/`。`conversation-comparison.png` 并排展示两款应用的对话与「选择文本」。两端使用各自的会话数据和系统导航区样式。

GCode ARM64 调试包 `136FDFD5AE986CCFCB5B148346567BED99DE8AD2A959605DB278F0A13E956D21` 已在该手机安装。新包连接本机隔离 Windows 宿主，确认项目子列表、Markdown、完成回复原文弹层、模型列表、上下文实际计数和系统键盘输入。前一版同轮 APK 还验证了工具输出展开和手机文件选择。临时文本经远程附件接口进入草稿，发送按钮随附件出现，之后移除了草稿附件。

BaoCode 的远程桌面、全部改动、模式与审批面板、拍照入口仍有功能差异。GCode 顶栏的文件夹打开会话的真实工作目录。模型和上下文用量取自宿主。重命名与归档在当前会话上以模态方式呈现。
