# 证据记录：gcode-server 无界面运行与运维语义（2026-11-24）

工作树 `C:\Users\chengliang\.gcode\worktrees\GCode\gqtqplv7sssh`，基线 `origin/main 3d85108f`。
所有运行都使用 `output/linux-headless/` 下的隔离数据目录与本轮自选端口
（28655–28690），未接触用户 profile、未占用默认 27655。

## E1 环境

```text
$ go version
go version go1.27.3 windows/amd64

$ wsl.exe -l -q
（报“未安装任何 Linux 发行版”，exit 1）
$ docker --version ; podman --version
bash: docker: command not found
bash: podman: command not found
```

结论：本机无法产生 Linux 实跑证据。

## E2 交叉编译

```text
$ GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o output/linux-headless/gcode-server-linux-amd64 ./cmd/gcode-server
real 0m15.1s
$ GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -o output/linux-headless/gcode-server-linux-arm64 ./cmd/gcode-server
real 0m14.7s

$ file output/linux-headless/gcode-server-linux-amd64
ELF 64-bit LSB executable, x86-64, version 1 (SYSV), statically linked, Go BuildID=..., with debug_info, not stripped
$ file output/linux-headless/gcode-server-linux-arm64
ELF 64-bit LSB executable, ARM aarch64, version 1 (SYSV), statically linked, ...
$ du -h ...
27M     output/linux-headless/gcode-server-linux-amd64      (28,308,831 B)
26M     output/linux-headless/gcode-server-linux-arm64      (26,594,131 B)

$ go version -m output/linux-headless/gcode-server-linux-amd64
.../gcode-server-linux-amd64: go1.27.3
        path    gcode/cmd/gcode-server
        mod     gcode   v0.0.8-beta+dirty
        build   GOAMD64=v1
        build   vcs=git
        build   vcs.revision=3d85108f57eea9bd97e043057fa2c7a625908dc5
        build   vcs.time=2026-11-24T13:18:28Z
        build   vcs.modified=true

$ for p in ./cmd/gcode-server ./internal/{remote,storage,agent,engine,mcp,model}; do GOOS=linux GOARCH=$arch CGO_ENABLED=0 go test -c -o ... $p; done
（amd64 与 arm64 各 7 个测试二进制，全部成功；output/linux-headless/testbins/ 下共 13 个文件）

$ GOOS=linux CGO_ENABLED=0 go build ./internal/... ./cmd/gcode-server   # exit 0
$ GOOS=linux GOARCH=amd64 go vet ./cmd/gcode-server ./internal/{remote,storage,engine,agent,model,mcp}  # exit 0
```

## E3 依赖边界

```text
$ GOOS=linux go list -deps ./cmd/gcode-server | wc -l
294
$ GOOS=linux go list -deps ./cmd/gcode-server | grep -iE "mygo|glfw|webview|internal/desktop|internal/design|internal/workbench"
（无输出；仅下列 fyne 相关一项出现在更宽的 grep 里）
$ GOOS=linux go list -deps ./cmd/gcode-server | grep -i fyne
github/fyne-io/image/ico        # 纯 Go 图标解码，无 cgo
$ GOOS=linux go list -deps ./cmd/gcode-server | grep -E "tzdata|internal/terminalhost/pty"
time/tzdata
gcode/internal/terminalhost/pty
```

## E4 无界面启动与认证（Windows 原生实跑）

```text
$ ./output/linux-headless/gcode-server.exe --data-dir <run1> --show-token
F2WGASJMORLR4VTWMWAMNFC4LENR5P5SB4BGMBX5HUEGHF2RFLTA      (52 字符，exit 0)
$ ... --show-token（同一目录再跑一次）
F2WGASJMORLR4VTWMWAMNFC4LENR5P5SB4BGMBX5HUEGHF2RFLTA      (token 稳定)

$ ./output/linux-headless/gcode-server.exe --data-dir <run1> --listen 127.0.0.1:28655
2026/11/24 22:49:14 GCode server listening on 127.0.0.1:28655; data: ...\run1

$ curl -o /dev/null -w '%{http_code}' http://127.0.0.1:28655/v1/snapshot
401
$ curl -o snapshot.json -w '%{http_code}' -H "Authorization: Bearer $TOKEN" .../v1/snapshot
200      (6,592 B)

$ curl -N -H "Authorization: Bearer $TOKEN" .../v1/events | head -1
id: NZ7OT5QJSDLLMA7UHTQJZTPCFK:0
data: {"schemaVersion":1,...,"kind":"snapshot","snapshot":{...}}

$ timeout 20 curl -N -H "Authorization: Bearer $TOKEN" .../v1/events > sse.txt
$ grep -c ": heartbeat" sse.txt
1                      # 15 s 心跳

$ curl -N -H 'Last-Event-ID: STALEEPOCH123:0' -H "Authorization: Bearer $TOKEN" .../v1/events | head -2
id: NZ7OT5QJSDLLMA7UHTQJZTPCFK:0
data: {"schemaVersion":1,...,"kind":"snapshot", ...}      # 旧 epoch 不做续接
```

拒绝路径：

```text
$ ... --data-dir <非空目录>              → exit 1
2026/11/24 ... choose an empty data directory; unregistered existing data is not imported

$ ... --data-dir <同一配置目录>（服务仍在跑） → exit 1
... configuration directory: storage directory is already in use: The process cannot access the file because another process has locked a portion of the file.

$ ... --data-dir <新目录> --listen 0.0.0.0:28656 → exit 1
... GCode server listening on [::]:28656; data: ...
... refusing to listen on [::]:28656 without TLS: pass --tls-cert and --tls-key, or --allow-insecure-listen ...

$ ... --data-dir <startup0> --listen 127.0.0.1:28680（端口已被占用） → exit 1
... listen tcp 127.0.0.1:28680: bind: Only one usage of each socket address ... is normally permitted.

$ ... --data-dir <dir> --listen 127.0.0.1:0 --tls-cert unused.pem → exit 1
... provide both --tls-cert and --tls-key
```

冷启动耗时（Python 轮询首个 401，三次不同空目录）：

```text
run0: ready in 548 ms
run1: ready in 529 ms
run2: ready in 538 ms
```

数据根目录布局（首次启动后）：`browser/ cache/ downloads/ logs/ plugins/ sessions/ skills/ tmp/ uploads/ workspaces/`
+ `engine.json location.json server.json`（后三者与 `.gcode-*` 锁文件同处配置入口）。

## E5 凭据

```text
$ cat <config>/server.json
{
  "token": "<52 字符>"
}
$ ls -l（Windows ACL 呈现 0644；Linux 语义由 WriteJSONBytes 的 CreateTemp+rename 决定，见下）

$ POST /v1/commands {"kind":"provider.save","provider":{"provider":{"id":"probe",...,"apiKey":"sk-probe-SECRET-0123456789",...}}}
save: 200 b'{"ok":true}\n'
$ grep -c "sk-probe-SECRET-0123456789" <config>/engine.json
1                                  # 明文落盘
$ curl -H "Authorization: Bearer $TOKEN" .../v1/snapshot | grep -c "sk-probe-SECRET"
0                                  # 快照不含明文
```

代码位置：`internal/storage/storage.go:600 WriteJSONBytes`（`os.CreateTemp` → `f.Sync()` → `replaceFile`）、
`internal/remote/server.go:197`（`subtle.ConstantTimeCompare`）、
`internal/remote/provider_keys.go:42`（揭示审计日志，只记 provider id 与 RemoteAddr）。

## E6 升级/回退格式门槛

```text
$ head -c 30 <run3>/engine.json
{"format":2,"snapshot":{"autom
$ sed -i 's/{"format":2,/{"format":3,/' <run3>/engine.json
$ sha1sum <run3>/engine.json
cb697f075168863cb52fc241fd2288a2166c1358      # 改动后指纹
$ ./gcode-server.exe --data-dir <run3> --listen 127.0.0.1:28657
2026/11/24 23:00:18 unsupported engine storage format; existing data was not changed    (exit 1)
$ sha1sum <run3>/engine.json
cb697f075168863cb52fc241fd2288a2166c1358      # 未被改写
```

无 `--version`、无 `/healthz`：`grep` 全部 mux 路由只有 `/v1/*` 业务端点（快照、命令、事件、终端、
资源、指令、供应商 key/标识、模型元数据、轨迹、用量、搜索、目录、附件、git 历史、工作流日志）。
实测探针路径（鉴权门包住整个 mux）：

```text
/v1/terminals/x/stream -> 401   /v1/events -> 401
/v1/healthz -> 401   /v1/version -> 401   /healthz -> 401     # 未带 token
带 token：/v1/healthz -> 404   /v1/version -> 404   /healthz -> 404
```

## E7 时钟

```text
# 注入到期任务：nextAt=2026-11-01T00:00:00Z，cron "0 * * * *"，America/New_York
$ ./gcode-server.exe --data-dir <run5> --listen 127.0.0.1:28659
$ curl -H "Authorization: Bearer $TOKEN" .../v1/snapshot | jq .automations
[{"id":"automation-clock-probe",...,"timezone":"America/New_York","enabled":true,
  "nextAt":"2026-11-24T11:00:00-05:00","createdAt":"2026-11-01T00:00:00Z"}]
$ ... | jq .automationRuns
null                                # 停机期间的槽位不补跑
```

代码位置：`internal/engine/automation.go:243 recoverAutomationsLocked`
（`a.NextAt.IsZero() || !a.NextAt.After(now)` → 重算；`running` → `interrupted`）、
`internal/engine/automation.go:325 runAutomationScheduler`（1 s ticker）、
`internal/storage/runtime_data.go:245 pruneRuntimeDirectory`（`now.Sub(ModTime) <= age` 且满足
文件数/字节上限才保留）、`internal/storage/runtime_log.go:146`（轮转名含 UTC 时间戳 + 随机后缀）。

## E8 数据根切换

```text
$ POST /v1/commands {"kind":"storage.change","path":"...\\run7"}
HTTP 200 b'{"ok":true}\n'
$ curl .../v1/snapshot | jq .runtime
{"configDirectory":"...\\run6","dataDirectory":"...\\run6","pendingDirectory":"...\\run7","remote":true}
$ cat <run6>/location.json
{"version":2,"activeRootId":"root-jya6...","pendingRootId":"root-m52o...","roots":[...run6...run7]}

（重启）
$ ./gcode-server.exe --data-dir <run6> --listen 127.0.0.1:28660
... GCode server listening on 127.0.0.1:28660; data: ...\run7
$ curl .../v1/snapshot | jq .runtime
{"configDirectory":"...\\run6","dataDirectory":"...\\run7","remote":true}
```

相对路径被拒：`POST path="output/linux-headless/run7"` → `400 data directory must be an absolute path`。

## E9 进程与信号（代码路径，未实测）

```go
// cmd/gcode-server/main.go
ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
server := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
// 关闭：server.Shutdown(10s 上下文) → core.Close() → store.Close()

// internal/engine/engine.go:396 Close：取消 runs/hooks/terminals/catalog/automation 后
// e.wg.Wait(); <-e.maintenanceDone; <-e.flushDone; <-e.automationDone; persistLocked()（无超时上限）

// internal/agent/process_unix.go：Setpgid=true，Cancel=kill(-pid, SIGKILL)；shell.go WaitDelay=2s
// internal/terminalhost/pty/pty_unix.go:42：Setsid + Setctty + Ctty=0
```

## E10 测试

```text
$ go test ./cmd/gcode-server/... -count=1
ok      gcode/cmd/gcode-server  0.139s

$ go test ./internal/engine ./internal/storage -count=1
ok      gcode/internal/engine   117.705s
ok      gcode/internal/storage  2.876s

$ go test ./internal/remote -count=1
--- FAIL: TestRealRemoteTerminalSurvivesDisconnect (30.11s)
        terminal_test.go:102: remote shell did not become ready: context deadline exceeded
FAIL    gcode/internal/remote 33.775s      # 27 个顶层用例通过，1 个失败

$ go test ./internal/terminalhost/... -count=1
--- FAIL: TestRealTerminalChildTemporaryEnvironment (20.04s)
--- FAIL: TestRealShellInputResizeInterruptDetachAndExit (20.03s)
        shell did not become ready: "...\ue0b6...❯ ..."
```

根因证据：

```text
$ head -15 "C:/Users/chengliang/Documents/PowerShell/Microsoft.PowerShell_profile.ps1"
$env:HTTP_PROXY  = 'http://127.0.0.1:7890'
$env:HTTPS_PROXY = 'http://127.0.0.1:7890'
oh-my-posh init pwsh --config "$PSScriptRoot\terminal.omp.json" | Invoke-Expression

$ pwsh -NoLogo -NonInteractive -Command '$PROFILE.AllUsersAllHosts; $PROFILE.CurrentUserAllHosts; Test-Path $PROFILE.CurrentUserAllHosts'
D:\dev\PowerShell\7\profile.ps1
C:\Users\chengliang\Documents\PowerShell\profile.ps1
False
```

`internal/terminalhost/session.go`：`pwsh.exe -NoLogo`（不含 `-NoProfile`）；
`internal/testenv/main.go:37`：仅非 Windows 分支设置 `PS1=GCODE_TEST_READY> `，
Windows 分支 `ShellPrompt()` 返回 `"PS "`。

## 备注

- `output/linux-headless/` 受 `.gitignore` 的 `/output/*` 规则保护，不随提交分发。
- 工作树中 `internal/mock/zz_measure_*_scratch_test.go` 两个未跟踪文件与本轮无关，未修改、未删除。
