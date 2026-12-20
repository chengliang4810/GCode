# 在新机器上继续开发

1. 记录当前分支、提交和 `git status --short`。未提交文件、忽略目录和本地配置需单独核对。保留原工作树及 `.agents`。
2. 使用项目的 `go.mod` 和检入的 `third_party/mygo`。准备 Git、系统 Shell 和目标平台构建工具。宿主已内嵌 ripgrep。开发时在终端直接使用 `rg` 仍需准备命令行程序。
3. 先读 [AGENTS.md](../AGENTS.md) 和[多端验收](requirements-host-mobile.md)。版本、平台和构建参数以当前源码为准。用 `git rev-parse HEAD`、`go version`、`go env GOOS GOARCH CGO_ENABLED` 核对环境。
4. 运行 `go mod verify`、`go test -timeout 30m ./...`、`go vet ./...` 和 `go tool mygo vet .`。涉及界面时按[桌面测试](desktop-testing.md)和[移动客户端](mobile-client.md)验证。
5. 调试时使用独立的 `--data-dir`。同一配置目录只能由一个宿主使用。恢复同版本数据时按[宿主部署](host-deployment.md)同时核对配置目录、数据目录和项目路径。旧版本数据保留原处。
6. 发布密钥、设备令牌、供应商凭据和实际会话数据单独保管。按[更新与发布](updates.md)检查签名和安装包。构建和测试不依赖旧机器上的参考仓库、截图或测试账户。
