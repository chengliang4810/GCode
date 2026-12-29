# 桌面端原生数学公式

主会话、侧会话和用户消息共用外观设置。开启「Render math」后，`$…$` 和 `\(…\)` 使用行内排版，`$$…$$` 和 `\[…\]` 使用独立排版。`math`、`latex` 和 `tex` 围栏闭合后按独立公式处理，允许内容再带一对定界符。独占整段的矩阵、方程组、分段函数和对齐环境可以省略外层定界符。普通代码和金额按原文显示。

- 「Math font」选择下面六种字体。「Math size」缩放字形和间距。行内和独立公式的运算符上下限、分数和基线分别排版。宽公式可横向滚动。
- 消息仍在生成时，未闭合的定界符和代码块保留源码。公式与链接、HTML 格式、脚注、列表或表格混排时，MyGo 保留 Markdown 结构。选中行内公式复制时保留原来的定界符。独立公式的复制菜单提供公式内容。
- 关闭渲染或遇到不完整、不支持的语法时保留可读源码。消息存储始终保留原始 Markdown。

## 语法和边界

`internal/mathrender` 使用 `github.com/caelyreth/untie v0.5.3` 解析 TeX 和排版 OpenType MATH 字形。应用补充常用数学记法、伸缩符号和排版选项。覆盖范围以 [回归样例](../internal/mathrender/testdata/formulas.txt) 为准。

| 类型 | 写法 |
| --- | --- |
| 分式和微积分 | `\frac13`、`\frac{12}{34}`、`\dfrac`、`\cfrac[l]`、`\sqrt[n]{x}`、积分、极限、级数、偏导和混合导数 |
| 矩阵和方程 | `matrix`、`bmatrix`、`pmatrix`、`smallmatrix`、`array`、`cases`、`aligned`、`alignat`、`gather`、`multline`、`split` 和嵌套环境 |
| 对齐和间距 | `\limits`、`\nolimits`、`\displaylimits`、`\adjustlimits`、`\multicolumn`、`\cline`、`\MoveEqLeft`、`\Aboxed` |
| 样式 | `\displaystyle`、`\textstyle`、`\scriptstyle`、`\scriptscriptstyle`、`\mathchoice`、`\symbb`、`\symbfsfit` 等数学字母 |
| 符号和修饰 | 希腊字母、集合、逻辑、关系、重音、箭头、`\left…\middle…\right`、`\llbracket` 和 `\rrbracket`、有向曲面积分、平均积分 |
| 颜色和边框 | `\color`、`\textcolor`、`\fcolorbox`、`\bbox`、`\enclose`、`\scalebox` 和 `empheq` 方程组边框 |
| 其他记法 | `\text{中文}`、物理量、常用 SI 单位、`\ce`、`\pu`、直链化学式、`CD` 交换图及 `prooftree` 推导树 |

- 无花括号的分数参数只取一个符号，`\frac13` 与 `\frac{1}{3}` 相同。`\mathchoice` 根据当前位置选择样式，包括上下标、分数和根指数。
- 撇号和指数可同用，如 `f''^2`。数值和单位支持 `\num{1.23(4)e-5}`、`\ang{12;34;56}`、`\qty[per-mode=fraction]{9.81}{\metre\per\second\squared}` 和 `\pu{75.3 J // mol K}`。`\require{mhchem}` 等声明仅识别已内置的扩展。
- 用 `&` 分列、`\\` 换行。公式最外层直接换行时，有对齐点就按方程组对齐，否则逐行居中。`array`、`aligned`、`alignedat`、`gathered` 支持 `[t]`、`[c]`、`[b]` 三种垂直定位。
- 颜色可以用名称、十六进制或 `rgb`、`RGB`、`HTML`、`gray`、`cmyk` 指定。`\bbox` 支持底色、留白和实线边框，`\enclose` 支持圈注、方框和划线。`multlined` 中相对于页宽的尺寸采用公式自然宽度。
- 单独成行的 `\begin{bmatrix}` 等数学环境优先于 Markdown 标题和列表解析。相邻矩阵和独占一行的等号归入同一公式。行内引用源码时用反引号，明确排版时用公式定界符。
- `\eqref` 在同一公式内优先使用同一行的显式 `\label` 和 `\tag`，没有对应标记时显示原引用名。各消息之间不共享计数器或命令。

仅处理数学内容。自定义宏、导言区、动态加载宏包、外部图片或文件、任意绘图和网页行为不在此范围内。公式中的链接只显示内容。各类扩展支持表中常用写法，未实现完整 TeX 文档排版或每个宏包的所有选项。中文、其他文字和部分符号依赖操作系统可用字形。独立输入上限为 8192 字节、64 层嵌套，并限制展开量、单元格数及矢量数据量。

## 实现与验收

字体和排版工作在单个可取消的后台任务中完成。复用缓存按内容、字体和模式区分，最多 256 项和约 8 MiB。挂载中的公式单独保留结果，完成后停止订阅，卸载时释放引用。MyGo 直接绘制可见的字形轮廓和线条，长公式无需分配整幅位图。该路径不需要 WebView、JavaScript、外部 TeX 程序或在线服务。

`go test ./internal/mathrender` 将回归集的每个公式分别用六种字体做行内和独立排版，并单独校验字形、分式、矩阵、上下标、重音、对齐和错误输入。`go test ./internal/desktop -run Math` 验证原生消息、流式闭合、选择复制、横向滚动及缓存。`go run ./scripts/desktop-e2e -run TestDesktopLocalMathRendering` 验证矩阵接收期间前文的排版、无定界符的行列式、完整回复落盘和重启后切换主题回读。MyGo 的解析和渲染改动见 [补丁目录](mygo-patches.md)。

## 字体来源

六个未修改的 OTF 从冻结上游
`Zeron@ab189159f10cf8e63c0502be75a59bbc487e0eaf/crates/zatex/fonts/`
导入，运行时按需解析。独立的计算包 `internal/mathrender` 不依赖 MyGo；
其来源与哈希在 `internal/assets/manifest.json` 的 `runtimeMathFonts` 中，
许可原文随 `resources/licenses/fonts/` 离线分发：

| 选项 | 文件 | SHA-256 |
| --- | --- | --- |
| Fira Math | FiraMath-Regular.otf | `2028cbd3dd4d8c0cf1608520eb4759956a83a67931d7b6d8e7c313520186e35b` |
| STIX Two | STIXTwoMath-Regular.otf | `f2076b9f1676438439dd41e23676f5ab99056e83d6b8f8c27841591ef2ccfa72` |
| Computer Modern | NewCMMath-Book.otf | `2ea09ebc9167b1e1a66f31390dc917f2d4004ecfca72d51b28010e4ad6becd95` |
| Libertinus | LibertinusMath-Regular.otf | `ded714b0d3808af527438ed7a85f16933133f66a12104c4a83db4cc248888011` |
| Palatino | texgyrepagella-math.otf | `1f9e010f60e947d0e925910009b2ea85ad54edc7cefb106f8cdefb9ffd1d5f2f` |
| Euler | Euler-Math.otf | `d6faf2b5f507aab84990b5fb144675a57dbd6b2b3c216947b99fb1dc9b140529` |

`TestMathFontChangesActualMessageGlyphsAndSize` 对真实 Markdown 输入验证
六种字体的渲染差异、缩放、深浅主题和窄宽度。
`TestMathDisplayIntegralAndMatrixProduct` 验证积分、欧拉恒等式、求和、
矩阵乘法和求导在同一条消息里的排版。设置 `GCODE_MATH_EVIDENCE`
可保存原生组件截图。
