# 真实供应商链路验证（成都腾讯云宿主，2026-11-27）

- 供应商：本机已有的 **大碗饭**（`openai-chat` 协议，`https://fun.zionlin.com`），模型 `deepseek-v4.1-flash`
- 宿主：Debian 13，`gcode-server v0.0.8-beta.0.20261126191637-ac87c8b29d2c`，`protocol=2`，systemd 常驻
- 凭据投递：本机 `engine.json` → 宿主 `/root/gcode-provider.json`（0600，**用完即删**），key 从未出现在
  日志、提交或这篇报告里
- 证据：`evidence.txt`（命令输出，key 已剔除）

## 1. 做了什么

1. 宿主原本没有任何供应商（`providers: 0`），且跑的是**旧二进制（protocol 1）**；
   先把当前工作树的 Linux 构建（`protocol=2`、设备鉴权、补丁帧 v2）部署上去并重启服务。
2. 用 `--pair` 在宿主控制台生成一次性码，经 `POST /v1/pair` 换到一台 `admin` 设备令牌
   （旧 `server.json` 静态 token 在 v2 下已 401 —— 符合 D-3 的"一次性切换"）。
3. 用 admin 令牌 `provider.save` 写入大碗饭配置 → 快照里出现可执行模型
   `provider-MINS7GKAWLT2GLMJMLCSRGRFYP/deepseek-v4.1-flash`。
4. `project.create` + `session.create` + `message.send`，prompt：*"用一句话回答：这个宿主是否正在真实工作？"*。
5. 建了一个 `interval` 60 s 自动化并用 `automation.run` 立即触发一次。

## 2. 实测结果

| 项 | 结果 |
| --- | --- |
| 宿主版本/协议 | `commit=ac87c8b29d2c`，`protocol=2` |
| 供应商落盘 | `providers: 1`，`大碗饭` / `openai-chat` / `https://fun.zionlin.com` / `deepseek-v4.1-flash` / `keyStored` |
| 真实对话 | 3 条消息：`user`（text）→ `assistant`（reasoning + **tool**）→ `assistant`（text） |
| 工具调用 | 模型在宿主上**真实执行了命令**（`uname` / `pwd` / `ls`），回复里引用了 `Debian 内核 6.12.95` 与 `/opt/gcode/data/live-workspace` |
| 运行状态 | `runs: completed`（3 条 run 全部 completed），`revision: 111` |
| 定时任务 | `live-interval` / `interval` / 有 `nextAt`；运行记录两条 `completed`（自动触发 + 手动触发） |
| 服务 | `active`，`NRestarts=0` |

模型原话（节选）："是的——宿主正在真实运行：我刚刚在其 Linux 环境（`/opt/gcode/data/live-workspace`，
Debian 内核 6.12.95）中实际执行了命令，并取得了真实的系统输出……"

## 3. 这次证到了什么、没证到什么

**证到了**：真实第三方供应商 → 宿主 → 模型 → 工具执行 → 落盘的完整链路；定时任务用真实模型跑完并留下历史；
设备鉴权与协议 v2 在真实链路上工作。

**没证到**：
1. **远程客户端**：本轮全部请求来自宿主回环（`curl`），没有经过任何远程客户端；"客户端→宿主→模型"仍未验证。
2. **桌面 GUI**：当时未连（§8–§11 已补）。
3. **帧率**：未采（设备未接入；Flutter 客户端已于 2026-12-01 移除）。

## 4. 现场留下的东西（需收尾）

- 宿主上多了一台 `live-test-2` admin 设备与一个 `live-workspace` 项目、一个 `live-interval` 自动化、若干会话；
  如果这是正式宿主，建议后续用 `POST /v1/devices/revoke` 清掉测试设备、暂停该自动化。
- `/root/gcode-provider.json` 与 `/root/.live-token` 已在验证后删除；供应商 key 现在只在宿主
  `/opt/gcode/config/engine.json`（0600）里。

## 6. 现场清理（2026-11-27）

- `live-interval` 自动化原本每 60 秒真实调用一次模型，已 **暂停**（`enabled=false`，`nextAt` 清零；
  定义与 22 条运行历史保留）。
- 4 台一次性测试设备已吊销：`live-test`、`live-test-2` 与两台客户端联调设备
  （后者来自已移除的 Flutter 客户端）；保留 `ops-laptop`（最初的操作设备）与
  `cleanup-ops`（本轮收尾用，可后续吊销）。
- `/root/gcode-provider.json`、`/root/.live-token`、`/root/.op-token`、配对码文件均已删除；
  供应商 key 只存在宿主 `/opt/gcode/config/engine.json`（0600）。
- 宿主仍保留 `live-workspace` 项目与 22 个测试会话（真实对话内容），按需可清理。

## 8. 2026-11-27：桌面 GUI 连真实宿主（部分完成）

新增 `internal/e2e/remote_pairing_test.go`（`//go:build e2e`，用 MyGo 原生 E2E 通道驱动真实窗口）：

**证到了（配对这一步）**：桌面 UI 里「设置 → Devices → Pair this device」填地址 + 配对码 + 设备名并提交，
宿主 `devices.json` 里确实出现 `e2e-desktop`（多轮各一次），`connection.json` 落盘为
`{url: http://127.0.0.1:27655, enabled: true, hasToken: true}`。

**没证到（对话这一步）**：把"配对 → 重启 → 新建会话 → 输入 → 发送 → 等真实回复"串起来跑时，
测试在 2.85 秒就"通过"了 —— 这个速度不可能包含一次真实模型往返，而宿主侧**没有任何**
带该设备 `deviceId` 的会话。也就是说断言过于宽松（把界面上任何含"收到"的节点都算成了回复）。
我已把该用例改成 `t.Skip`，并在文件头写明原因：**不把没证到的行为写成通过**。

要补的（下一次接手）：测试内用 `connection.json` 里的设备令牌查宿主 `/v1/snapshot`，
断言"会话数 + assistant 文本因这次发送而变化"；注意宿主会话列表按 `deviceId` 过滤，
跨设备造夹具行不通，必须由这次发送自己产生数据。

宿主侧清理：本轮新增的 `e2e-desktop` 设备与配对码已随收尾删除（保留既有设备）。

## 9. 桌面 GUI 真实宿主：配对 ✅、发消息 ⛔（发送键在远程模式下不可用）

把断言补实后（测试内用 `connection.json` 里的设备令牌直查宿主 `/v1/snapshot`，要求会话数与
assistant 正文都因这次发送而增加），这一轮跑到的结论是：

| 环节 | 结果 |
| --- | --- |
| UI 配对 | ✅ 宿主接受（`Connection successful`，`connection.json` = enabled + token） |
| 重启后连上宿主 | ✅ 侧栏出现宿主结构（Sessions 列表 / 新建对话），宿主侧快照可读 |
| 新建对话 | ✅ `sidebar-new-conversation` 可用并切到空对话 |
| 输入文字 | ✅ 草稿写入 |
| **点发送** | ⛔ **`send` 不提供 `press` 动作（禁用）**，等了 20 s 仍未启用 |

这是本轮最重要的发现：**在真实远程宿主上，桌面的发送键保持禁用**。可能是
(a) 远程模式下桌面没有拿到"可用模型"（会话级 modelId 为空时禁用发送），或
(b) 远程快照的 models/customProviders 与本地模式的语义不同，桌面判定为不可发送。
两种都需要单独排查——它是"桌面能不能真的用"的阻断项，比帧率更基础。

测试保持**未通过**状态（没有改成 skip，它的失败信息就是证据），下一步要么补上"先选模型"的
真实操作步骤，要么修 (a)/(b)。宿主侧本轮新增的 `e2e-desktop` 设备已清理。

## 10. 桌面 GUI 真实宿主：最终状态（2026-11-27 收尾）

| 环节 | 状态 | 证据 |
| --- | --- | --- |
| 设置 → 设备 → 配对这台设备（UI 填地址/码/名并提交） | **✅ 通过** | 宿主 `devices.json` 出现 `e2e-desktop`；`connection.json` = enabled + token |
| 重启后连上宿主、侧栏/新建对话可用 | ✅ 通过 | 侧栏结构出现、`sidebar-new-conversation` 可点 |
| 远程模式下选模型 | ✅ 需要真人这一步 | 不选模型时 composer 的 send 禁用（`sendBlockReason` = "Choose a model before sending."） |
| 发送并收到真实回复 | **⛔ 未可信** | 断言曾在 2.84 s"通过"，但宿主最新会话的 assistant 正文仍为 0 |

因此 `internal/e2e/remote_pairing_test.go` **默认跳过**，只有设置 `RCODE_E2E_REMOTE_STRICT=1` 才执行，
用于继续调试；在证到"宿主新会话的 assistant 正文确实增长"之前，一律按未通过计。

**顺带得到的两个产品事实（真实宿主上观察到的，供后续修）**：

1. **远程模式下桌面不会自动选模型**：新建对话后 composer 的发送键保持禁用，真人必须先打开
   `model-trigger` 选一次 provider 模型。本地模式下没有这个体验差异，值得确认是否为有意设计。
2. 不带 `sessionId` 作用域的快照不含正文（协议如此），任何外部核验都必须按会话作用域再取一次。

## 11. 桌面 GUI 真实宿主：**对话已证到**（2026-11-27 收尾）

上一节那次"假通过"的根因找到了：我用**会话条数**判断新会话，会被别处新增干扰；而且
`engine.json` 里的 `messages` 是空的（正文按会话单独落盘），用文件去数正文永远是 0。

改成三层断言后，连续两次运行都通过（4.55 s / 5.19 s）：

1. **宿主出现新的会话 id** —— 用 id 集合差（`before` 的 id 集合 vs `after`），不是条数；
2. **该会话的 assistant 正文非空** —— 用设备令牌直查 `GET /v1/snapshot?sessionId=<新 id>`（无 scope 的快照不含正文）；
3. **界面出现回复气泡** —— 真实窗口的无障碍树里出现含「收到」的非用户气泡。

宿主侧独立佐证：会话数 26 → 27 → 28，最新会话标题是 `仅回复收到`（就是桌面发出去那句），
说明桌面的发送真的到了宿主并由真实供应商回了一轮。

顺带确认的产品事实（保留在案）：**远程模式下桌面不会自动选模型**，真人必须先点 `model-trigger`
选一次 provider 模型，否则发送键一直禁用（`sendBlockReason` = "Choose a model before sending."）。

测试入口（需要真实宿主时才跑，缺环境变量自动跳过）：

```sh
RCODE_E2E_REMOTE_URL=http://127.0.0.1:27655 RCODE_E2E_REMOTE_CODE=<配对码>   go run ./scripts/desktop-e2e -run TestDesktopRemotePairingAndConversation
```

证据目录：`output/desktop-e2e-live11/`（`sent.png`、`live-reply.png`、`app.log`）。

## 12. 历史说明（2026-12-01）

本报告原本还包含 2026-11-27 当天的 Flutter 客户端联调记录（原 §5、§7、§12–§25）。
Flutter 客户端已于 2026-12-01 移除，这部分记录随客户端一起删除；
宿主侧的结论保留在第 1–11 节。客户端侧（含手机 → 宿主 → 模型）待 Go+MyGo 移动端立项后重跑。
章节号保留原编号（因此跳过 §5 与 §7），以便与移除前的记录逐条对应。
