# M5：应用用量报告增量聚合

本次在 `internal/appusage` 与 `internal/engine/application_usage.go` 继续修复 M5。没有改变持久格式、自动删除历史或从未加载历史正文迁移记录。

`appusage.Aggregator` 按会话记录 execution/role/step 的候选，按原先最大 token、再最大 BlockCount 选择去重赢家。原全量实现的完全同等级候选取决于 map 遍历次序，现在全量 oracle 与增量实现统一按会话 ID 选择，结果不再随刷新随机变化。单个会话替换只重新选择发生变化的 step，未变记录复用私有值；每日 token/tool/model 与 lifetime totals 做加减。turn 计数仍归最早的已纳入 assistant 记录所在日期。

索引共享单份不可变记录，fork 候选使用短切片；删除会话会移除对应候选、未来队列和已无引用的日聚合。未来记录在去重选择之后暂不计入，与完整计算的规则一致；可更新的最小堆让记录在同日截止时间到达后计入，无需重新扫描历史。日切只重算峰值和 streak；时区变化或时钟倒退重新投影赢家以保持日归属。报表输出复制日级 model map，调用方不能更改聚合器状态。

Engine 的缓存以当前 `ApplicationUsage` 指针为源，事务回滚/恢复换源后重建。运行记录按会话建立索引，只保留 ID、状态、时长指纹，不复制无关的完整 Run 字段。未变的 dirty 会话不会反复遍历全部历史 run ledger 做替换；只有运行账本真实变化时才按其原始顺序重新计算完成 run 的去重和最长会话时长。其他 dirty 更新不重新遍历全部历史 usage records。

仍有明确的有界工作：每次检查会话 ID 成员集；投影 dirty 会话自己的消息并扫描当前 resident runs；生成输出需要复制全部日级投影并按日期计算 streak。运行账本真实变更、首次装载/换源、时区变化及时间倒退会做对应全量扫描。因此这是 M5 记录聚合热路径的完整增量接线，不是承诺所有操作常数时间或移除全部引擎锁内计算。

## 实际验证

- appusage 全包测试通过。新增 250 步固定种子差分，将每次增量输出与 `BuildRecords` 完整计算比较；覆盖 fork 候选胜出/撤销、最大 token/BlockCount、确定性同级选择、零/负值、模型归属、跨日、DST、时区改变、时钟倒退、future 成熟与 completed run 去重。
- 额外覆盖报表 model map 的输出隔离、删除候选后索引回收、反复改期的 future heap 不累积旧项。
- Engine 回归覆盖源指针替换后的缓存重建、删除会话移除历史贡献、无 ledger 变化时同日 future 记录成熟，以及原有 loaded/unloaded、durable report、不可用存储恢复语义。
- `go test ./internal/appusage ./internal/mcp -count=1` 通过；MCP 同时确认后补的 PGPASSWORD/MYSQL_PWD/AWSSecretAccessKey 凭据名称回归。
- `go test ./internal/engine -run 'Test(ApplicationUsage|RefreshApplicationUsage|ReadApplicationUsage|RestoreUnavailableUsage)' -count=1` 通过。
- `go vet ./internal/appusage ./internal/engine ./internal/mcp` 通过。

日志在 `output/audit-recheck-20261129/protocols/`：`m5-final-package-tests.log`、`m5-final-engine-tests.log`、`m5-vet.log`。跨模块全量测试和配置 CGO 后的 race 结果由根任务最后汇总，不能把本组定向回归视为全应用验收。

## 局部基准

Windows/amd64、Go 1.27.3、Ryzen 7 5700G。20,000 条记录分到 100 个会话，在一个 200 条记录的会话内改变一个 step，再生成 report；重建分支不初始化无用 Aggregator，增量分支的首次索引构建不计入循环。两个分支顺序执行，6 个样本，每样本 100 ms。

| 更新方式 | 实际范围 | 每次临时分配 |
| --- | --- | --- |
| BuildRecords 完整重建 | 15.5–20.45 ms/op | 约 8.62 MB，22803–22806 allocs/op |
| ReplaceSession + Report | 57.3–142.0 µs/op | 约 29.1 KB，115 allocs/op |

最终日志：`m5-incremental-bench.log`。样本存在噪声，保留全部范围，没有宣称统计显著百分比。该基准不含 Engine dirty 消息投影、成员检查、持久化和 UI；索引引入与当前 ledger 规模相关的派生常驻元数据，不能据此宣称进程总常驻内存减少。
