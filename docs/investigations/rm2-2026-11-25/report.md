# RM2：协议单一来源 + 设备鉴权与配对（2026-11-25）

- 范围：每设备 token、作用域、撤销、协议头与 426、配对码规则、`--pair`、桌面配对弹窗
- 形态：**一次性切换**（D-3 的落地口径）：`server.json` 与 `--show-token` 已删除，旧 token 不再被读取
- 证据：`evidence.txt`（成都腾讯云宿主上的真实二进制与真实 HTTP 调用）
- 口径：`AGENTS.md` §5；本页"实测"= 真实进程/真实宿主，其余标注为"代码读取"或"未验证"

## 1. 实测（Linux 宿主，真实二进制）

| 项 | 结果 |
| --- | --- |
| 首启引导（无设备） | 日志只有 `pairing code written to /opt/gcode/config/pairing-code (expires …)`；**码本身不在日志**；文件 `-rw------- gcode:gcode`（9 字节含换行） |
| 首台配对 | `POST /v1/pair` → `device dev_… admin`，token 63 字符；**码文件用后即删** |
| 设备列表 | `GET /v1/devices` 返回 id/name/scope/createdAt/lastSeen（**无 token、无哈希**） |
| 第二台设备 | admin 调 `POST /v1/pair/code` 取码 → 另一设备配对得到 `control` |
| 码单次性 | 同一码第二次使用 → `401` |
| 作用域 | `control` 调 `POST /v1/provider-key/reveal` → `403`；`control` 读 `/v1/snapshot` → `200` |
| 撤销即时性 | admin `POST /v1/devices/revoke` → `200`；被吊销设备的**下一个请求** `401`（未重启） |
| 认证顺序 | 无凭据且无协议头 → `426`；带 `X-GCode-Protocol: 1` 但令牌错误 → `401` |
| 握手 | 仍免认证，`pairing.available=true`、`tls.enabled=false` 如实上报 |
| 设备表落盘 | `devices.json` `format 1`、字段 `id/name/scope/createdAt/lastSeen/tokenHash`、`600 gcode:gcode`、**明文 token 0 命中** |
| 本机失败的 PTY 用例 | 交叉编译的 `remote.test` 在宿主上 `PASS`（再次确认 Windows 侧失败是本机 PowerShell 提示符） |

## 2. 本机（Windows）测试与静态检查

```
go build ./...                                            → ok
go vet ./cmd/gcode-server ./internal/{appconfig,remote,contracts,desktop} → ok
go test ./cmd/gcode-server                      → ok（配对投递 7 项 + 既有回归）
go test ./internal/appconfig                    → ok（含新增的桌面侧配对集成测试）
go test ./internal/remote -run 'TestDevice|TestPair|TestAuthz|TestProtocol' → ok（12 项）
go test ./internal/desktop -run 'Test(SettingsControls|InspectSettingsControls|RemoteConnection|Pairing)' → ok
go test ./internal/desktop                      → ok（67 s）
go test ./internal/i18n                         → ok
go test ./...                                   → 44 包 ok；仅 internal/remote 与 internal/terminalhost 各一个
                                                  真实 PTY 用例因本机 PowerShell 提示符失败（Linux 已 PASS）
```

覆盖要点（测试名节选）：`TestPairingCodeRules`（形状/TTL/最后一秒/单次/错码不消耗/来源冷却/全局窗口/设备上限）、
`TestPairingErrorsNeverEchoTheCode`、`TestPairingEndpointStatusCodes`、`TestPairingSeedFileRoundTrip`、
`TestDeviceLifecyclePersistsHashedTokens`、`TestDeviceFileIsPrivateAndHashOnly`、
`TestDeviceAuthorizeDebouncesLastSeenWrites`、`TestAuthzRouteScopeMatrix`（`RouteScopes` 全路由 × read/control/admin）、
`TestAuthzEveryRouteIsRegistered`、`TestAuthzRevocationTakesEffectOnTheNextRequest`、
`TestProtocolHeaderRequiredExceptHandshakeAndPair`、`TestPairDeviceStoresTheIssuedCredential`、
`TestPairDeviceKeepsTheSavedConnectionOnFailure`、桌面侧 7 项配对 UI 测试。

## 3. 设计落点

- **单一来源**：`internal/remote/protocol.go` 定义 `ProtocolHeader`、`Scope`、`Allows`、`RouteScopes`（全部真实路由）、
  `ProtocolError`、`ProtocolMismatch`、`ScopeDenied`；`authorize()` 用 `mux.Handler(r)` 反查真实 pattern 再查表，
  **表外路由一律 401**（不会默认放行）。`TestAuthzEveryRouteIsRegistered` 把"新增路由必须进表"变成测试。
- **凭据**：`devices.json` 只存 `sha256` 前缀六位+hex；`Authorize` 常量时间比较全表扫描；`LastSeen` 60 s 去抖（1000 次请求 0 次写盘）。
- **配对码**：8 位 Crockford（去 0/1/I/L/O/U）、TTL 600 s、单次、每来源 5 次失败冷却 15 min、全局 20 次/分。
- **CLI**：`--pair` 需要独占配置入口（宿主在跑时 `exit 75` 并给出 `POST /v1/pair/code` 指引）；TTY 打印码，非 TTY 只写
  `pairing-code`（0600）与路径；启动期在 `devices=0` 时自动铺首台码。
- **桌面**：设备页改为"连接状态 + 配对/断开"，配对走模态弹窗（地址/配对码/设备名），复用共享控件；
  实现经由 `contracts.DevicePairing` → `appconfig.Connections.PairDevice` → `remote.NewPairingClient` + `Pair`，
  令牌只写进 `connection.json`，不进 UI 状态与日志。

## 4. 未验证 / 未做（不得当作通过）

1. **桌面实窗**未跑：深浅主题、窄窗（600）下弹窗长说明换行、中文段落度量、截图证据都没有。组件测试只证明结构/几何/交互路径。
2. **撤销不通知在线 SSE 流**：被吊销设备的**下一个请求**立刻 401，但已建立的 `GET /v1/events` 流不会主动断开（需要 `bye{reason:"revoked"}`，R12 剩余项）。
3. `maxStreamsPerDevice` 与 `maxDevices` 只在预算表里定义，未强制；`--reset-devices` 未实现。
4. `-race` 未跑（本机无 cgo/gcc）；Linux 侧可跑但本轮未安排。
5. 现代理/反向代理与 TLS 组合未测（宿主仍只监听回环明文）。
6. `GET /v1/devices` 的 `lastSeen` 依赖 60 s 去抖，**短时间内不反映真实活动**（设计如此，文档需说明）。
