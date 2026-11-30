# 中继交付件：systemd 单元进仓库 + 交付门禁覆盖中继（2026-12-01）

本页记录本轮对**中继部署**的补完：把实际在服务器上跑的 systemd 单元变成仓库里的正式
交付文件，并把中继纳入已有的交付门禁。中继进程本身（`internal/relay`、`cmd/gcode-relay`）
与 2026-11-30 的公网部署由前序工作完成，本页只补交付件的落点与可回归性。

- 交付文件：`deploy/systemd/gcode-relay.service`（新）
- 门禁：`scripts/check-server-deps.go`（改为同时检查 `cmd/gcode-server` 与 `cmd/gcode-relay`）
- 文档：`docs/relay.md` §7/§9、`docs/host-deployment.md` §1/§2.1

## 1. 为什么是这两件事

1. **单元文件原先只存在于证据目录**。`docs/relay.md` §7 引用的是
   `docs/investigations/relay-deploy-2026-11-30/evidence/gcode-relay.service`——那是一份
   部署当时的快照，不是给人照着部署的交付文件；宿主的同类文件在 `deploy/systemd/`。
   现在仓库里的 `deploy/systemd/gcode-relay.service` 是正式模板，证据目录仍保留部署副本。
2. **门禁只检查了宿主**。中继是第二个无界面服务入口，同样必须
   `CGO_ENABLED=0 GOOS=linux` 静态构建、依赖图不得碰 MyGo / 桌面 UI / 视窗栈。
   此前这条边界靠人手跑一次（见 `docs/relay.md` §8 的口径），现在由门禁每次断言。

## 2. 单元文件要点（与服务器上运行的那份逐指令一致）

模板保留了部署副本里被实际验证过的全部功能指令，只把域名换成 `<域名>` 占位符，
并补了三种变体（反向代理终止 TLS / 自签 + SPKI 钉扎 / 明文对外）的 ExecStart 注释。

关键约束（照抄自部署单元，写错的代价是丢数据）：

- **`--data-dir` 必须是宿主的独立副本目录**，不能指向宿主的配置入口。中继鉴权成功后
  会把 `devices.json` 的 `LastSeen` 写回自己的目录；共用目录会用启动时的旧表覆盖宿主
  刚写下的设备表，配对与吊销记录会丢。
- `ReadWritePaths=/opt/gcode/relay` 只放开这一份副本；`ProtectSystem=strict` 其余只读。
- `LimitCORE=0`：内存里有设备表的哈希，禁止 core dump 落盘。
- 没有 `ExecReload`：进程没有 SIGHUP 热加载，证书换新后必须 `systemctl restart`。

**验证方式**：把两份文件的注释与空行去掉、域名归一化后 `diff`，输出 `DIRECTIVES IDENTICAL`
（见 §4）。这证明仓库模板不是"另写一份差不多的"，而是服务器上那份的功能等价文件。

## 3. 门禁改动

`scripts/check-server-deps.go` 从"一条写死的宿主入口"改成对 `headlessEntries()` 的循环：

| 入口 | 静态构建 | 依赖包数 | 依赖边界 |
| --- | --- | --- | --- |
| `./cmd/gcode-server` | 27.9 MiB，linux/amd64 | 295 | 通过 |
| `./cmd/gcode-relay` | 12.6 MiB，linux/amd64 | 257 | 通过 |

任一入口构建失败或命中禁止包即退出码 1；每个入口单独打印自己的 `build OK` /
`BOUNDARY VIOLATION` / `boundary OK`，最后一行是双语汇总。
`make check-server-deps` 的用法不变，`docs/host-deployment.md` §2.1 的说明已改成两个入口。

## 4. 证据（本机实测，2026-12-01）

| 项 | 命令 | 结果 | 文件 |
| --- | --- | --- | --- |
| 交付门禁（两个入口） | `go run scripts/check-server-deps.go` | exit 0；两入口 boundary OK | `evidence/check-server-deps.txt` |
| 版本输出 | `gcode-relay.exe --version` | `gcode-relay v0.0.8-beta... commit=f5c05af23420` | `evidence/version.txt` |
| 进程存活 + 健康检查 | 真进程监听 `127.0.0.1:27656` 后 `curl /healthz` | `200`，`{"status":"ok","hosts":0,"streams":0,"frames":0}` | `evidence/healthz.txt` |
| 无效设备 token | `curl -H 'Authorization: Bearer not-a-device-token' /v1/relay/host` | `401`，`{"error":{"code":"unauthorized",...}}`，不泄露设备是否存在 | `evidence/unauthorized-host.txt` |
| 非回环明文监听 | `--listen 0.0.0.0:27657`（无 TLS） | exit 1，提示改用证书或 `--allow-insecure-listen` | `evidence/deny-public-plaintext.txt` |
| 缺 `host.json` | `--data-dir <空目录>` | exit 1，直接报读不到 `host.json`（中继是配置错误，不是首次运行） | `evidence/missing-host-json.txt` |
| 模板与部署副本一致 | 去注释/空行、域名归一化后 `diff` | `DIRECTIVES IDENTICAL` | 见本页 §2 |

以上都是**本机真实进程**与**真实二进制**：健康检查打的是真 HTTP，401 打的是真握手路由，
拒绝启动是真进程退出码。不是 mock。

## 5. 未验证（不要当成已完成）

1. **模板本身的 systemd 解析未在本机验证**：本机没有 systemd（Windows），
   没跑 `systemd-analyze verify`。功能上等价的部署副本已在服务器上真实运行
   （`docs/investigations/relay-deploy-2026-11-30/`），但那证明的是那份副本，不是本机跑过。
2. **宿主侧 `--relay` 接入仍未做**：`cmd/gcode-server` 没有 `--relay` 旗标，
   客户端还无法经中继连到宿主。这条在 `docs/relay.md` §8 里，本轮没有动。
3. **真实手机 → 中继 → 宿主链路未验证**：没有设备侧证据，中继侧只有 loopback 与
   公网单点（前序证据）的转发，不构成端到端结论。
4. **`-race` 未跑**：本机无 C 编译器，`-race` 需要 cgo。中继并发路径仍靠锁边界与
   `-count=5` 重复运行。

## 6. 复现

```sh
# 门禁（两个入口）
make check-server-deps

# 单元文件与本机冒烟（任意平台；Linux 部署见 docs/relay.md §7）
CGO_ENABLED=0 GOOS=linux go build -trimpath -o /tmp/gcode-relay ./cmd/gcode-relay
go build -o /tmp/gcode-relay ./cmd/gcode-relay
mkdir -p /tmp/relay-data && printf '{"id":"host-smoke"}' > /tmp/relay-data/host.json
printf '{"format":1,"devices":[]}' > /tmp/relay-data/devices.json
/tmp/gcode-relay --data-dir /tmp/relay-data --listen 127.0.0.1:27656 &
curl -s http://127.0.0.1:27656/healthz
```

## 7. 现场观察（不属于本轮改动，供下一位接手的人判断）

工作树里另有并行改动正在写 `mobile/`（手机客户端）。`internal/design` 的
`TestInterfaceCopyHasNoSeparatorDots` 会把**注释里的中点字符**也算作违规，所以该测试
目前报两个文件：

- `internal/workbench/browser.go:364` —— 在 main 上就红，已在
  `docs/requirements-host-mobile.md` §9 登记为已知问题（UI 文案属暂停范围）；
- `mobile/model.go:246` —— 并行改动里的注释写了中点字面量解释这条规则，被规则本身命中。

两处都不是本轮改动；按文件所有权没有动。中继与本轮交付件不涉及这条规则。
