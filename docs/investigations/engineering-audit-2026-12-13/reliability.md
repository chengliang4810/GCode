# GCode 跨重启一致性与内存复核

2026-12-13，Windows amd64，Go 1.27.4，Ryzen 7 5700G。这是[前轮审查](report.md)后续，
仅记录本轮调整和实际证据。基线为同一工作树修改前的分项基准；测试不使用用户数据目录。

## 保证和边界

| 场景 | 当前处理 | 可核对的证据 |
| --- | --- | --- |
| 远程命令已成功，响应丢失后宿主重启 | 先占位，再执行，再写结果。相同命令号与内容返回首次结果类别；内容不同拒绝。普通消息直接复用请求号。 | `TestCommandIdempotencySurvivesHostRestart`、`TestCommandMessageRetriesUseTheSendRequestID` |
| 宿主写完外部文件，来不及写回执 | 测试子进程写完文件立即退出。重开后原提交返回结果未知，不再执行；必须先核对实际结果。 | `TestCommandInterruptedAfterEffect` |
| 账本不可写、文件损坏 | 占位失败不执行业务，结算失败不宣称成功，校验失败拒开监听。文件只含版本、摘要、时间、状态和校验和，不存原始错误或请求。 | `TestCommandLedgerWriteFailure`、`TestCommandLedgerStoresNoPlaintextAndRejectsDamage` |
| 替换过程中写入失败，或替换后目录同步失败 | 根目录句柄、普通路径、分片写使用同一写入流程。提交前失败清理临时文件；替换已发生但目录同步失败时保留可能已生效的根标记和依赖。 | `TestWriteStreamRootAbortsPartialWrites`、`TestRegistrationKeepsMarkerWhenReplacementMaySurviveCrash` |
| 任务恢复时有未确认操作 | 复用目标和团队已有检查点。可核验写入按内容核对；不明操作仍等待原问题的确认。增加连续两次重启测试；团队保持暂停，不自动重跑已完成工作。 | `TestGoalReconcilesInterruptedEffectsBeforeRunningTools`、`TestTeamProcessRestartPreservesPendingQuestionAndBlocksUnknownEffect` |
| 两台设备同时编辑同一供应商 | 保存和删除在宿主锁内比较草稿原版本，零只允许新建；密钥更换也推进版本。过期草稿保留，旧密钥隐藏，用户可放弃本地改动重读。 | `TestProviderConcurrentKeyEditsAndStaleDeleteAfterRestart`、`TestRemoteProviderConfigurationLifecycle`、`TestModelSettingsRevealedKeyIsNotResubmittedByUnrelatedEdits` |
| 新旧宿主修订号相同，旧 HTTP 快照或事件迟到 | 快照和事件共享当前监听标识。镜像已切换时拒绝旧响应；不跨监听继承未携带的集合。 | `TestClientMirrorRejectsOldListenerAfterSameRevisionRestart` |

防重参考[同一请求号校验参数并限制保存期的做法](https://docs.stripe.com/api/idempotent_requests)。
本项目的[协议](../../remote-protocol-v2.md)限定 **256 条、首次提交后 24 小时**，已结算的记录在满额时可以提前淘汰。
执行中和有效期内结果不明的记录不被挤掉。文件最大 18,724 字节。重新生成 ID、超期、淘汰、手工删除账本不受保护。
业务动作与回执不是一个跨系统事务，不能承诺所有外部操作恰好执行一次。该账本覆盖远程命令入口，不覆盖独立端点或本地直接调用。

## 重复代码

合并远程 JSON 请求与响应关闭、工作区查询和目录校验、设备身份读取、桌面与手机中继握手、根目录原子写入、
会话目录打开和深拷贝。流式下载、事件和终端不套用单响应解码。保留手机短暂退避、路由权限和各自字节预算。

以验收时的 `82abd2e3` 为基准，53 个相关非测试 Go 文件（含新增账本及移除的重复文件）
合计新增 1,170 行、删除 1,389 行，**净减 219 行**。统计包括共同修改文件的原有差异。
以开始时的 `c0d8dc42` 计为净减 204 行，差额是并行提交的诊断日志改动，已排除。
以验收基准计，相关测试和基准 38 个文件净增 815 行；含测试的 Go 总量增加。

## 测量

表中为 6 组中位数，字节取整。除首行是该记录经 GC 后保留的堆字节外，其余均为每次操作累计分配的字节数，
不代表操作系统显示的进程工作集、峰值或整个应用的降幅。

| 场景 | 修改前 | 修改后 |
| --- | ---: | ---: |
| 8 MiB 同文同时存在于展示与模型历史，加载后保留堆 | 16,786,904 | 8,398,288 |
| 已加载 8 MiB 消息取 6,000 字符 | 60,837,737 | 7,889 |
| 4,096 条历史，同一批更新 32 条 | 32,535,157 | 1,044,610 |
| 同一历史，只更新 1 条 | 1,019,883 | 1,019,883 |
| 8 MiB 同文会话完整提交 | 40,405,566 | 21,129,139 |
| 1,000 条历史进度编码 | 4,674,203 | 1,693,693 |
| 普通分页 | 910,929 | 28,801 |
| 下一条为 2 MiB 的分页预算判断 | 2,108,015 | 384 |
| 首屏预算遇到 2 MiB 工具输出 | 8,426,821 | 1,091 |
| 2 MiB 首条输入生成标题 | 8,388,672 | 64 |
| 4,096 条纯文本的独立订阅快照 | 2,622,736 | 1,606,528 |
| 128 个 4 KiB 文件的目录指纹 | 4,380,726 | 129,113 |
| 拒绝 512 个文件的非空目录 | 79,530 | 1,250 |

主要变化是只截取需要显示的文字、在单次解码中复用相同长字符串、分片计算摘要和写入、每批只复制一次改动的会话，
以及避免为明显装不下的消息生成完整 JSON。单条更新没有明显收益；大记录冷读还要完整解码，首条超大消息仍允许单独成页。

新增账本单独测量：满 256 条时，每条命令含两次原子文件替换，复用单个 18,724 字节缓冲区前后为
45,664 → 8,156 B/op，5.60 → 5.57 ms/op。这个测试不含 HTTP 与业务执行。持久化有真实磁盘开销，不能据此推断慢盘延时。

### 复测命令

```powershell
go test ./internal/engine -run '^$' -bench '^BenchmarkSessionRecordLoadedHeap$' -benchmem -benchtime=3x -count=6
go test ./internal/engine -run '^$' -bench '^(BenchmarkReadSessionLargeMessage|BenchmarkSessionRecordLargeCommit|BenchmarkSessionRecordProgressEncoding)$' -benchmem -benchtime=5x -count=6
go test ./internal/contracts -run '^$' -bench '^Benchmark(ApplyMessageBatch|MessagePageOf|SetInitialTitle|ShellOf)$' -benchmem -benchtime=250ms -count=6 -cpu=1
go test ./internal/engine -run '^$' -bench '^BenchmarkTranscriptSnapshot$' -benchmem -benchtime=250ms -count=6 -cpu=1
go test ./internal/storage -run '^$' -bench '^BenchmarkDirectoryFingerprint$' -benchmem -benchtime=10x -count=6
go test ./internal/storage -run '^$' -bench '^BenchmarkRejectOccupiedRoot$' -benchmem -benchtime=100x -count=6
go test ./internal/remote -run '^$' -bench '^BenchmarkCommandLedgerAtCapacity$' -benchmem -benchtime=30x -count=6
```

## 验收记录

- 最后一次 `go test -p 4 -count=1 -timeout 8m ./...` 通过，57 个有测试的包，15 个无测试文件。
- `go test -race`：远程、移动端、中继拨号、存储整包；契约、引擎和桌面针对相关场景回归。不是全仓竞态运行。
- `go vet ./...`、`go vet -tags=e2e ./...`、`go tool mygo vet .`、设置控件边界检查均通过。
- `go run scripts/check-server-deps.go`：Linux amd64 无界面宿主与中继编译及依赖检查通过。
  `go run ./scripts/relay-acceptance`：本机独立宿主、中继、配对、认证和重启后重连通过。
- MyGo 内存平台 85 项通过，5 项跳过（4 项依赖真实桌面，1 项依赖指定的远程宿主与配对码）。
  本机证据：`output/reliability-20261213/final/20261213-142212-763932197/evidence.json`。
  冲突操作另用真实核心与 ui.Tester 在 700、1000 像素深浅主题回归，图在 `output/reliability-20261213/conflict/`。
  桌面整套 E2E 之后仅调整了远程账本缓冲区和监听标识，随后重跑了全仓 Go、远程竞态及中继验收。
- 未做真实断电、真实供应商、手机真机、外网多机或安装包的进程内存验收。远端按页读取仍需关注超大单条消息；
  监听标识只用于完整快照与事件镜像，不能把它当成跨所有读取接口的全局事务。
