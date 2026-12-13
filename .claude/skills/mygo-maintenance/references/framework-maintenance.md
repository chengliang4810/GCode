# MyGo 专项维护

## 验证环境

改框架时按架构文档的 Testing 小节验证受影响平台，桌面构建和 vet 覆盖 macOS、Linux、Windows。按改动补跑无 inspector、Wasm（排除 CLI）及移动端检查。iOS 使用 Xcode clang，Android 使用 NDK clang。真实 Linux GUI 用带 WebKitGTK 和 Xvfb 的容器。Windows GUI 需要 WebView2 Runtime。

## 原生模块和插件

- Objective-C: `alloc`/`init` objects are owned and must be released; wrap
  temporary objects in `withPool`; copy blocks you call later.
- Native modules (`native`, `internal/nativegen`, docs/native-modules.md):
  keep the generated example (`examples/native-module`) up to date, which
  `TestExampleUpToDate` checks, and change the Swift glue in
  `internal/nativegen/support.go` with `TestScaffoldBuilds` passing
  without warnings. The Rust and Zig glue (`rustsupport.go`,
  `zigsupport.go`) is checked by the roundtrip module built in each
  language: `go run ./cmd/mygo native build -target host -lang <swift|rust|zig>
  native/internal/roundtrip && go test ./native/internal/roundtrip`. On
  phones the same checks (`native/internal/roundtrip/check`) run in the app
  `native/internal/roundtrip/app`, with its Swift on the iOS simulator and
  its Kotlin (the runtime in `internal/mobile/android/.../Native.kt`) on
  Android's emulator, which CI's phone jobs launch and read the log of;
  `TestKotlinUpToDate` checks the committed Kotlin.

- 插件保持按导入启用。原生库使用框架的 ffi 与模块清单。改多平台实现时保留既有版本、编译选项和行为对照。Glass 的 GPU 着色器与 CPU 实现要绘制相同像素。加载指示器应与 loading.dev 的绘制一致。
- 自动化入口随 inspector 构建开关启用。由测试 socket 经 surface.Automate 驱动，CLI 只依赖 socket 和 Go 标准库。同步维护 CLI 嵌入的技能。
- Render 插件通过 GPU 或 CPU 逐帧绘制，检查 CPU 帧对照和编码轨道。Media Foundation 与 GStreamer 的验证分别使用合适的 Windows runner 和容器。

## 生成与发布

- The `dist/` of npm packages is not committed: run `bun run build` after
  `bun install` (CI and releases do). Commit `internal/bridge/bridge.js`
  whenever its sources change, and keep the generated clients of examples
  (`examples/*/src/mygo.ts`) up to date. Built frontends are not
  committed: `mygo build` embeds them.
- `mygo-runtime` (`packages/runtime`) and `mygo-cli` (`packages/cli`, with
  its per-platform packages in `packages/cli/npm`) are released to npm with
  the same version as the Go module (`mygo.Version`, also the CLI's
  `version`), which `bun scripts/version.ts <version>` sets everywhere; the
  template depends on both. Pushing a `v<version>` tag releases everything
  (`.github/workflows/release.yml`, see "Releasing" in the architecture
  guide); never commit the CLI's binaries.
- Native libraries of apps and plugins (Rust crates, Zig packages, C) are
  named in the binding package's `mygo-plugin.json` (`internal/nativelib`)
  and loaded and bound with package `ffi`, never with a loader of their
  own: the CLI builds those with `build` from their sources in `mygo dev`
  and `mygo build`, and `mygo native build` publishes them for the apps of
  others.
