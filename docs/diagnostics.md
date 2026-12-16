# V2.1.5.1 · 出错后怎样核查

在 Codex 里说“查一下刚才为什么中断，有没有生成新版本，原片和工作稿还好吗”。Agent 先核对当前项目和任务，再查故障记录与实物。核查不会登记成片、清理目录、移动分支或替用户确认作品。

## 读取记录

    .\media.ps1 diagnostics list
    .\media.ps1 diagnostics list --limit 64

按当前项目从新到旧返回。默认 10 条，最多 64 条事件。一次故障可能有多条事件，按 trace 归组。CLI 因已记录的问题退出时，错误末尾会附上追踪号。job 是导出请求对应的 j_ ID，task 是创作任务的 t_ ID，version 是媒体 v 开头的完整版本 ID。三者用途不同。

| 字段 | 用途 |
|---|---|
| utc、trace、command | 发生时间、同一次命令的追踪号、操作名 |
| stage | input 输入检查、preflight 资源预查、render 制作、verify_output 成品验证、write_manifest 清单写入、publish 发布、verify_pending 待恢复检查、recovery_decode 恢复解码、check_journal 记录核对、check_files 文件核对 |
| component、reason | 区分 ffprobe、manifest 清单、media 主文件、attachment 附件、filesystem 文件系统、database 数据库和 journal 发布历史 |
| attempt、line、column、position | 可用时记录读到第几次、报错行列和从零开始的字符位置。字符位置随内容和路径长度变化 |
| outcome | retry 准备重读，recovered 表示这次探测恢复，stopped 说明该项检查停止。命令与导出的最终状态另查任务记录 |

仅对 FFprobe 成功退出但 JSON 解析器在末尾报错的情况，最多重新启动一次只读探测。两次读取之间及接受结果前检查输入文件身份、大小和修改时间。连续失败、内容中间语法错误、结构错误、输入变化、超时或非零退出会停止。不会自动重跑剪辑、发布或数据库写入。重读成功还要通过原有成品解码和发布检查。未闭合字符串等错误可能定位在内容中间，会保守停止。

## 检查指定的输出

    .\media.ps1 queue list
    .\media.ps1 resume
    .\media.ps1 recover inspect
    .\media.ps1 diagnostics check --job $job
    .\media.ps1 diagnostics check --version $version --lineage

从已绑定项目自己的记录取 ID。一次只选 job 或 version。拒绝 latest 和无法唯一核对的旧记录。按需占用一个重型操作名额，排队时也可在命令前使用 --wait-seconds。默认验证选中的清单、主媒体、全部附件、导出归属，以及有关的作品选稿、任务步骤与分支修订。显式加 --lineage 才会按编辑引用追溯并校验原始导入快照，重复引用只查一次，最多 64 个版本。不会重新打开外部原件路径。外部文件是否后来变化需要单独授权核实。

| 结果 | 接下来做什么 |
|---|---|
| verified | 选定范围的校验已通过。还要看 state 是 published 还是 conflict，后者仍是冲突候选 |
| active_or_unknown | 进程可能仍在运行，先核对真实请求和队列，不操作现场 |
| interrupted_incomplete | 未形成经过验证的完整结果。保留现场，不当成成品 |
| pending_review | 文件摘要符合已登记的待恢复记录，可能仍在暂存目录或已经移动。先核对 conflict_if_finished，再按原授权决定是否执行 recover finish |
| no_confirmed_output | 没有可确认的发布结果。查明失败原因并核对原票号，避免重复发布 |
| 命令失败 | 校验值、归属或读取异常时停止。查看诊断记录，保留现场，不改写清单或自动还原数据库 |

返回值 verified 为 true 只表示所述范围的文件摘要核验通过。decoded 为 false 表示这次检查没有重新解码、听看成品。遇到 pending_review，仍需按恢复流程重新检查、解码并登记。检查后状态仍可能发生变化，恢复时以当时校验为准。在项目中新建稿、恢复、重试或清理均需遵循原有授权与票号规则。

## 边界与保护

- 故障记录独立保存在工作区 .runtime/diagnostics 内，按项目 ID 隔离。同一项目的其他已绑定对话可读取。不收集原始工具输出、完整异常、路径、票号、字幕、创作描述或聊天正文。历史仅供定位，不作为作品完整性的凭据。
- 正常操作不会写入故障事件。出错才按需建小型本地 SQLite 日志，滚动保留 64 条。没有后台服务。空间不足、挂载变化、日志被锁或无法写入时，优先保留原操作结果并在标准错误输出简短信息。无法核实所属项目时不向其他项目写日志。
- 进程突然消失时可能来不及记录事件，列表为空也不能证明一切正常。务必交叉检查任务、发布状态和文件。数据库或文件系统异常应先核对磁盘和项目身份，参照 [中断与备份](../README.md)。

公开源码附带[隔离测试与复现说明](../tests/README.md)。
