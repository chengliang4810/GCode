# 日志和诊断

以下路径位于宿主数据目录。默认位置是 `~/.gcode/host`。配置与各会话实际使用的数据目录见[会话存储](session-storage.md)。

| 路径 | 用途 |
| --- | --- |
| `logs/gcode.log` | 应用启动、运行和异常记录 |
| `logs/session/<会话 ID>.log` | 单个会话的运行记录 |
| `logs/performance/` | [性能诊断](performance-diagnostics.md)采样 |
| `model-wire/` | 启用详细诊断后记录的模型请求、响应和元数据 |
| `sessions/<会话 ID>/session.jsonl` | 持久化业务记录，排查时按已提交位置读取 |

在「设置 → 通用」中开启详细诊断，复现问题后关闭。默认关闭。记录时会处理已知凭据和敏感字段，内容可能包含项目代码、文件名或用户输入。

同页的导出操作将系统摘要和当前数据目录最近最多 20 组模型请求写入 ZIP，归档上限 24 MiB。摘要包含版本、平台、会话数量和运行状态。导出时再次处理敏感信息。导出范围限于摘要和选中的模型记录，分享前请检查文件内容。

```sh
go test -count=1 ./internal/diagnostics ./internal/model ./internal/host ./internal/storage -run 'Diagnos|Wire|Redact|RuntimeLog|SessionLog'
```
