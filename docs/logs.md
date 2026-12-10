# 日志排查

路径相对于实际运行的数据目录。默认数据目录是 `~/.gcode`，远程会话从宿主机取日志。

| 排查对象 | 文件 |
| --- | --- |
| 会话执行、取消、目标操作 | `logs/session/{sessionid}.log` |
| 桌面目标执行与界面刷新 | `logs/desktop/{sessionid}.log` |
| 桌面草稿、退出保存、图标 | `logs/desktop/gcode.log` |
| 工作流 | `logs/session/{sessionid}/workflow/{runid}.log`，通用诊断见 `logs/workflow/gcode.log` |
| 自动化任务 | `logs/automation/{id}.log`，调度器诊断见同目录 `gcode.log` |
| 服务监听、中继及配对 | `logs/connection/gcode.log` |
| 性能采样和手动抓取记录 | `logs/performance/gcode.log` |
| 持久化与清理 | `logs/storage/gcode.log` |
| 模型目录 | `logs/model/gcode.log` |
| 供应商凭据读取审计 | `logs/audit/{providerid}.log` |
| 其他应用诊断 | `logs/gcode.log` |

先按问题类型和已知 ID 打开对应文件。用 `tail -n 80` 查看末尾，按 UTC 时间、请求 ID 或运行 ID 关联其他文件。分类文件在首次写入时创建，每个文件最多 8 MiB，到上限从头写入。永久删除会话后，宿主清理该会话及其工作流日志。删除项目或会话时，宿主在所有已登记的数据根按会话 ID 清理日志，包括默认目录与切换后的目录。目录离线时会记录清理错误，其他可访问目录照常清理。切换数据目录后，新会话的日志写入新的数据根，已有会话及其工作流继续使用原数据根。
