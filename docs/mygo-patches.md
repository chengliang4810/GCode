# MyGo v0.11.1 固定补丁

GCode 固定使用 [MyGo v0.11.1](https://github.com/egoist/mygo/releases/tag/v0.11.1)，
上游提交 `a6b1443931c10e6308c5fec726ec9544ee54bba5`。Go 校验上游模块，
`go.mod` 使用 `./third_party/mygo` 的本地源码，补丁身份为 `rcode-native-ui.42`。
迁移前的 0.10.0 补丁及历史验收可从本次升级的父提交查看。

| 顺序 | 补丁 | 本地行为 |
| --- | --- | --- |
| 1 | [原生 UI](../patches/mygo-v0.11.1-01-native-ui.patch) | 动效偏好、弹层定位、输入快照、富文本编辑、行高、字形与链接绘制、跨行选择、分栏拖动、列表标题和截断提示。公开 API 从新版生成器重新生成。 |
| 2 | [平台](../patches/mygo-v0.11.1-02-platform.patch) | Windows UIA、WebView2 隔离数据目录、Windows 字形定位。保留 Android 表面补帧和导航栏主题。 |
| 3 | [构建与打包](../patches/mygo-v0.11.1-03-build-and-packaging.patch) | 安装包命名与发布配置、Android ABI 筛选、仓库内框架维护说明。 |
| 4 | [版本检查](../patches/mygo-v0.11.1-04-update-check.patch) | 公开桌面更新器使用的版本比较和译文，供手机原生界面复用。 |
| 5 | [系统代理](../patches/mygo-v0.11.1-05-system-proxy.patch) | 优先使用系统代理，未找到系统代理时再使用环境变量。 |

上游已经实现 Android 返回键对现有浮层路由的检查，合并时保留上游的实现。
Windows 无阴影的固定小窗口使用上游的尺寸处理（[#2573](https://github.com/egoist/mygo/pull/2573)）。
Markdown 默认行内代码大小由上游决定（[#2231](https://github.com/egoist/mygo/pull/2231)）。
GCode 对话正文仍显式使用与周围文字相同的字号。
Windows Android 构建使用上游自带的 Gradle 包装器。

## 身份与重放

[源码锁](../third_party/mygo.lock.json)记录上游模块校验和、补丁顺序、各补丁 SHA-256、
文件数量及源码树指纹。[校验代码](../scripts/frameworkpin/pin.go)固定上述身份。
发布构建把这组身份写入 [GCode 自己的构建信息](../internal/appinfo/framework.go)。
包校验同时检查可执行文件内的指纹和 Go 记录的 MyGo 模块版本及替换路径。
树指纹按 UTF-8 路径排序，再逐项哈希路径、NUL、文件 SHA-256 十六进制和换行。

从 Go 校验通过的 v0.11.1 模块源码开始，设定 `core.autocrlf=false`，
按源码锁顺序逐项运行 `git apply --check` 和 `git apply`。
结果需与 `third_party/mygo` 的文件集合和文件字节完全一致。

```sh
go mod download -json github.com/egoist/mygo@v0.11.1
go run ./scripts/check-framework.go
go tool mygo vet .
```
