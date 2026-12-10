# Open Vetta 的设计功能

Open Vetta `0125d00d` 将「设计」做成可编辑、可运行、可交付的项目。用户可以从一句话生成多屏界面，选中某个按钮让智能体只改它，再把设计交给另一人继续编辑。此次按磁盘源码核查，未在 Open Vetta 中启动引擎或实际出图。GCode 对照点为 `ba75cece`。智能体档案和团队运行见[智能体调查](agents.md)。

## 从画廊到交付

| 环节 | 用户能做什么 | 持久状态或触发条件 |
| --- | --- | --- |
| 发现 | 侧栏「设计」进入画廊。刷新、查看进行中项目、从卡片回会话、在文件管理器中显示、归档或导出 | 只扫未归档项目的根目录一层。按项目聚合、按最近改动排序。封面来自画布，刚克隆的项目可能没有封面。 |
| 开始 | 命名新设计、从风格库挑起点、选择或拖入分享包 | 新建会创建对应项目并把设计能力带入新对话。风格库依赖远端目录。空白设计能独立进行。 |
| 回到已有稿件 | 会话顶栏、消息底部卡片、文件树右键都能打开 | 多份设计先选目标。普通切换会话不会强制展开。在当前会话新建或从画廊进入才主动展开。 |
| 在画布作业 | 说出产品和页面。画框出现后选择、调整或备注 | 状态区分浏览、创作、修改、更新、构建错误。实际画面来自渲染引擎。 |
| 试用与交付 | 切交互模式点导航，返回设计调整，查看历史、导出、分享或继续编辑 | 可交付单张位图、整套画框、排版渲染图/PDF，或保留源码和可离线预览的分享包。 |

入口由同一插件向宿主注册工作区、活动标签、顶栏、文件树、预览器、回合卡片、工具、钩子和 designer 人设。插件清单要求文件读写、命令/常驻进程、网络、截图及会话能力。[用户流程](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/apps/docs-site/content/docs/product/design.mdx)、[插件清单](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/plugin.json)、[界面注册](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/index.tsx)、[画廊数据](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/gallery/gallery-model.ts)。

## 一份稿件如何落盘

```text
示例.vetd/
  design.json          画布位置、视口、画框现状。插件写入
  frames/index.tsx     首页
  frames/login.tsx     /login 的真实路由
  frames/_layout.tsx   页面共用外壳
  components/  assets/ theme.css
  package.json         本稿依赖声明
  DESIGN.md            应用的设计规范
  .notes.json          批注、锚点和往返消息
  .history/            该稿独立的 Git 历史
```

当前工作态是一个 `.vetd/` **目录**，分享态是一个 `.vetdz` 文件。仓库根 `CONTEXT.md` 的早期词条仍写「清单＋旁挂 .vetd.d」及只有三个工具。当前格式、工具注册表和较晚 ADR 已覆盖这些描述。引擎供应基础 React 等依赖，设计本身可声明和安装额外 npm 包。node_modules、构建缓存与工作批注不随分享包分发。[当前清单定义](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/manifest-types.ts)、[单目录决策](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0066-vetd-design-document-as-a-single-bundle-directory.md)、[逐设计依赖](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/design-package.ts)、[分享打包](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/export/export-design.ts)。

每个 frame 的 TSX 可导出宽、高、标题和圆角。文件名提供稳定路由。清单保留相对文件、坐标、尺寸、标题、上次同步的 meta，以及可选的内容展开状态、圆角。发现新文件时读取声明并排位。手动拖动只改变清单现状。当源码中的 meta 再次改变才重新同步相应属性。移动视口保存 x、y、zoom。单画框变更只刷新那一屏，共享组件、布局、资源或主题变更会影响多屏，拖画框或写批注不应触发全量重新截图。[路由约定](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0055-vetd-frames-as-real-routes-not-canvas-addressing.md)、[文件影响分类](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/bundle-paths.ts)、[画框声明](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/frame-meta.ts)。

## 画布、批注与预览

| 交互 | 实现细节与边界 |
| --- | --- |
| 组织画框 | 无限画布支持选择、平移、缩放、多选、拖动、拉伸、对齐吸附、调整圆角，按列自动排列和统一间距。可拖出新框或按尺寸预设在视口中心创建，长页可展开内容高度并收回设计尺寸。右键重命名、复制图片、导出或删除。 |
| 产品尺寸 | 创建时支持手机 390×844、手表 208×248、桌面 1440×900、落地页 1440×2400、幻灯片 1920×1080、海报 1080×1440。尺寸库另含手机、桌面、手表、纸张、iPad 和横竖屏选择。 |
| 选中并修改 | 选整个 frame 或其内部元素。开发期插桩提供文件与行号，选择载荷含 DOM 路径、标签、文本等线索。「让 Vetta 去做」把目标送进对话。模型通过普通文件工具改 TSX，保存后热更新。 |
| 稍后处理 | C 工具钉备注，可锚在元素、画框局部坐标或自由画布。元素快照保存定位数据。读回时重新解析，失效则标记 stale。画框删除后备注可退为自由锚点并记原画框。最后一条用户消息表示待办，智能体回复后已处理，再留言即可重开。抽屉可分组、批量交办或隐藏标记。 |
| 风格与整稿重设 | 设计体系目录提供配色、排版和规范。新建前选风格，已有稿件重设前备份，可恢复应用前内容。DESIGN.md 和主题令牌参与后续生成。方向提案与已确认的用户偏好可供后续页面复用。 |
| 交互预览 | 设计/交互切换后可真正点击、前进、后退、刷新、回首页、按路由跳页、选择设备或沿用设计尺寸、在外部浏览器打开。设备边框、状态栏和触控呈现由预览层管理。 |
| 大画布性能 | 活动画框可承担真实交互，空闲画框使用按需生成的位图。按视口、失效范围和资源队列更新。开发服务器按设计持有，同一稿并发启动共享一次，画布与后台工具各持自己的使用权，全部释放后才回收。 |
| 失败与隔离 | 每份设计独立目标和构建错误。选目标依次取显式 design、该会话关联、当前可见且同项目的画布、目录里唯一的稿件。仍有歧义就要求指定。后台会话不能误操作前台另一份稿件。没有可用离屏捕获能力时，工具报告限制。占满捕获窗口时可等资源释放。 |

[画布控制器](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/canvas/DesignCanvas.tsx)、[选中元素载荷](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/canvas/bridge-client.ts)、[备注类型和状态](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/notes/types.ts)、[风格应用](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/design-systems/apply.ts)、[交互预览](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/interaction/InteractionView.tsx)、[引擎生命周期](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/engine/server-holds.ts)、[会话目标解析](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/design-target.ts)。

画布的键盘行为随焦点变化。按住空格临时平移，松开恢复。焦点在画布时，Esc 依次放弃未提交的备注、关闭备注对话、退出备注工具、清除画框选择。在渲染页面里检查元素时，Esc 先向上选父元素。重命名和备注输入框自行处理文本按键。尺寸也有优先级，例如指定方图 1080×1080 时，显式像素值优先于产品类型，A4 竖版可查到 96 dpi 下的 794×1123。[画布键盘处理](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/canvas/DesignCanvas.tsx)、[尺寸选择顺序](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/product-size.ts)、[设备与纸张尺寸库](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/size-presets.ts)。

## 智能体实际拿到的工具

| 工具 | 何时使用及返回什么 |
| --- | --- |
| `vetd_create`、`vetd_sizes` | 创建骨架、登记产品类型/设计偏好、查询设备尺寸。两者均有注册，均未列入 DESIGN_ONLY_TOOLS。 |
| `vetd_direction`、`vetd_assets` | 前者支持 deal、propose、choose、show、redraw。后者搜索、获取素材和查看署名，来源可选照片、Openverse、Wikimedia、NASA。依赖网络的操作会受可用性影响。 |
| `vetd_status`、`vetd_install` | 查看画框、引擎状态、源码或构建诊断。在目标设计目录安装它声明或需要的包。 |
| `vetd_screenshot` | 渲染目标画框并返回图像证据，可配合元素定位及布局探测。区分源码存在、编译成功、真实画面可捕获三个状态。 |
| `vetd_notes` | 读取待处理批注、定位快照，按备注 ID 回复。批注数据由插件单点写入。 |
| `vetd_history`、`vetd_restore` | 读取可恢复版本。恢复前留存当前内容。历史恢复与单次画布撤销分别维护。 |
| `vetd_export` | 导出目标画框为图片集或 PDF。画廊的分享包和带外观排版的渲染图另有 UI 流程。 |

普通编码项目只应暴露可进入设计语境的通用入口。每轮根据当前 cwd 有没有稿件、该项目画布是否打开来启停专属工具。创建成功后可在同一轮重新开启。designer 是可选人设，普通智能体进入设计语境也可取得对应提示。[工具实际注册](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/tools.ts)、[逐轮工具门控](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/tool-gate.ts)、[设计师档案](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/agent/agents/designer.md)。

## 历史与三种交付物

- **手动撤销**恢复拖动、尺寸、排列、圆角、增删或重命名等画布操作。后续源码已改动时要识别冲突。
- **会话版本**存入稿件内独立的标准 Git 数据，由托管 Node 上的 isomorphic-git 维护。自然结束取 Stop 钩子，用户中止的遗留修改在下一次提交提示时补记。没有内容变化、只有清单移动、正在查看旧版时跳过自动提交。查看是临时只读，恢复先保留当前版本。[自动提交条件](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/history/turn-history.ts)、[版本存储](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/docs/adr/0069-vetd-design-history-as-in-bundle-git-repository.md)、[画布撤销](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/vetd/undo-history.ts)。
- **像素交付**支持单框复制、整框图片及 PDF。长框按内容高度捕获，必要时分块拼接。**排版交付**可选多个画框、顺序、每页数量、倍率、间距、圆角、背景、阴影和标识，输出 PNG、长图或 PDF。**可编辑交付**先构建，再打包 manifest.json、design/ 源码、离线 snapshot.html 和可用的设计历史。导入落到新目录，同名加后缀。[画框素材导出](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/materials/export-materials.ts)、[渲染图参数](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/mockup/options.ts)、[构建分享包](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/export/export-design.ts)、[导入](https://github.com/openvetta/open-vetta/blob/0125d00df08f15459e8f7ba236692eba1f455e21/packages/plugins/presets/vetta-ui-design/src/export/import-design.ts)。

## GCode 的边界与落地顺序

| 顺序 | 可以直接复用 | 需要的新能力 | 建议的验收 |
| --- | --- | --- | --- |
| 1. 打通一份稿件 | 宿主项目目录、工作区标签、现有文件预览、普通文件工具、工作流产物 | 稳定设计 ID 和目录/路由约定、项目级发现、会话关联、真实构建结果和错误投影 | 新建双屏稿、编辑其中一屏、预览更新。两个会话切换不串稿。构建故障可定位并修复。 |
| 2. 让用户指得准 | 既有注释附件、会话草稿、浏览器面板展示网页正文 | 原生画框布局、当前渲染与源码定位关系、备注持久化、失效锚点 | 选同屏两个相似按钮应分别定位。布局移动后保留备注。模型后台改另一稿时当前画布保持原位。 |
| 3. 可退可交付 | 已有文件下载、产物查看、远程鉴权与宿主事件 | 设计版本、检查点、导入导出、实际渲染/截图执行环境、资源回收 | 恢复前可找回当前稿。分享包离线可看且可继续编辑。无图形 Linux 宿主须能准确说明能力，不能用空白截图报成功。 |

实现选择关系到两个独立环境。GCode 的菜单、侧栏、画布操作及设置由原生 MyGo 所有，WebView 只承载浏览器面板的外部网页正文。Open Vetta 的 React、iframe 和 Electron IPC 因而不能直接移作应用外壳。可先让宿主管理稿件及构建，再由现有浏览器面板打开经鉴权的产物预览。元素定位、远程截图和权限边界单独验证。手机保持远程客户端角色。这里尚未决定引入 Node 工具链、沿用 .vetd 格式、增加工具名或提供包导入能力。[项目边界](../../../AGENTS.md)、[工作区浏览器](../../../internal/workbench/browser.go)、[远程预览入口](../../../internal/remote/loopback_preview.go)、[工作流产物面板](../../../internal/desktop/workflow_artifact_pane.go)。
