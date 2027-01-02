# 复测方法

从 GCode 根目录用 PowerShell 7 执行。Windows 11，Go 1.27.5，amd64。关闭其他构建和基准任务，保留两组原始文件。测试程序会创建独立的数据目录。路径尽量短，避免超出 Windows 的本地 socket 路径上限。

## 准备对照

基线使用 Git 归档，仅在本次输出目录内展开。将双方使用的测量代码放入旧版的测试包，保持生产文件不变。移动订阅基准对旧版调用当时的投影函数，对新版调用订阅对象的方法，两侧均断言最后一条回复已更新。

```powershell
$ErrorActionPreference = 'Stop'
$env:GOMAXPROCS = '6'
$env:CGO_ENABLED = '0'
$evidence = (Resolve-Path 'docs/evidence/2027-01-02').Path
$root = (Get-Location).Path
$out = (New-Item -ItemType Directory -Path ('output/measure-' + (Get-Date -Format 'MMdd-HHmmss'))).FullName
$old = (New-Item -ItemType Directory -Path "$out/src").FullName
git archive --format=tar --output="$out/base.tar" 904c5f379e6dbb35bdefd1de00069c8eb8ef1106 cmd hostkit internal resources third_party go.mod go.sum
if ($LASTEXITCODE) { throw 'git archive' }
tar -xf "$out/base.tar" -C $old
if ($LASTEXITCODE) { throw 'tar' }
foreach ($file in 'internal/desktop/transcript_thought_bench_test.go',
    'internal/session/tree/tree_bench_test.go','internal/workbench/files_bench_test.go',
    'internal/remote/wire/patch_bench_test.go') {
    Copy-Item -LiteralPath $file -Destination "$old/$file"
}
$file = 'hostkit/projection_bench_test.go'
$test = (Get-Content $file -Raw).Replace('state.frame(id, hostauth.Control, false)',
    'project(state.snapshot(), id, hostauth.Control, state.offline, false)')
Set-Content -LiteralPath "$old/$file" -Value $test -Encoding utf8NoBOM
```

## 编译与运行

两个版本使用相同标签、工具链和参数。只编译一次，再交替运行。下面的启动探针只向它自己启动的程序发送读取无障碍树的请求，采样后终止该进程。原实验在独立 Windows 桌面运行原生部分。复测也可使用空闲的 Windows 测试会话，需重新测量两版。

```powershell
$packages = 'hostkit','internal/session/store','internal/session/tree','internal/remote/wire',
    'internal/model','internal/agent','internal/desktop','internal/workspace',
    'internal/workbench','internal/accounting','internal/appusage'
foreach ($stage in 'before','after') {
    $src = if ($stage -eq 'before') { $old } else { $root }
    $bin = (New-Item -ItemType Directory -Path "$out/$stage").FullName
    Push-Location $src
    try {
        foreach ($package in $packages) {
            $name = Split-Path $package -Leaf
            go test -c -o "$bin/$name.test.exe" "./$package"
            if ($LASTEXITCODE) { throw $package }
        }
        go build '-tags=e2e' -o "$out/native-$stage/GCode.exe" ./cmd/gcode
        if ($LASTEXITCODE) { throw 'native' }
        go build '-tags=e2e,gcode_headless_e2e' -o "$out/headless-$stage/GCode.exe" ./cmd/gcode
        if ($LASTEXITCODE) { throw 'headless' }
    } finally { Pop-Location }
}
foreach ($kind in 'native','headless') {
    go run "$evidence/startup_windows.go" "$out/$kind-before" "$out/$kind-after" > "$out/$kind.csv"
    if ($LASTEXITCODE) { throw $kind }
}
& "$evidence/samples.ps1" -Before "$out/before" -After "$out/after" -Destination "$out/results"
```

启动 CSV 的第 0 组为预热。按版本取 1 到 10 组的各列中位数，内存列除以 1,048,576。原始表中原生的 `old-native`、`new-native` 和无窗口的 `before`、`final` 分别对应旧版、新版。

运行基准由 [samples.ps1](samples.ps1) 指定过滤条件。每组先后顺序按轮次交替。按阶段、时限、基准名取中位数，百分比为 100 × (新值 ÷ 旧值 − 1)。将每一版的普通日志和 `fixed-*` 日志分为两组，分别按 Go 测试输出格式拼接，用 `benchstat -format csv 旧版文件 新版文件` 对比。去重时 `TranscriptMessageChanged` 和 `stream-while-reading-history` 使用固定 200 次的结果。

[原始样本](samples.tsv) 中 `baseline` 是动工前的记录及两个补充基准在旧代码上的测量，共 372 行。`before` 和 `after` 是同机交替复测，共 840 行。只用交替复测计算[对照表](benchmarks.tsv)。分配量基线为零时，百分比留空。

## 回归

先使用 [桌面测试指南](../../desktop-testing.md) 中的环境前置条件。原生专项需独立的 Windows 测试桌面。以下命令中的主套件使用本地协议服务，真实供应商、远程设备和 Android 专项需单独配置。

```powershell
go run ./scripts/check-framework.go
go test -tags=integration -count=1 ./scripts/frameworkpin
go mod verify
go mod tidy -diff
go vet ./...
go vet '-tags=e2e,gcode_headless_e2e' ./internal/e2e ./cmd/gcode
go tool mygo vet .
go test -count=1 ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls|AutomationUsesAvailableWidth)'
go test -p 3 -json -count=1 -timeout 35m ./... > "$out/tests.jsonl"
go run ./scripts/desktop-e2e
go run ./scripts/relay-acceptance
& ./scripts/build.ps1 -Targets windows/amd64 -OutDir "$out/package" -Local
```
