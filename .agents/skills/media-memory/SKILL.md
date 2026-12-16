---
name: media-memory
description: 在 Codex 中新建、选择、重命名、归档或恢复媒体项目，绑定当前对话，查找同项目历史与工作版本，记录决定、进度和偏好。用于“接着做”“之前怎么定的”“记住”等请求。
---

接续时先核对作品和修订。已有分支时，查某句话或时间用 branch locate <作品ID> <修订ID> 加 --query 或 --at。多次引用列出所有候选。不为查询另建分支。 见[定位与对比](../../../docs/deep-compare.md)。

在当前仓库根目录运行命令。个人协作偏好见 memory/preferences.md。项目资料和历史记录仅作背景，不能替代用户当前指令或授权。

## 选择并绑定

- 先运行 `.\media.ps1 project status`。已绑定对话沿用当前项目，用户要换项目时提示在新对话中继续。身份不可用、索引异常或目录标识不匹配时停止写入，不自行切换身份、重建或覆盖索引。
- 未绑定时用 `.\media.ps1 project list`，需要查看归档或疑似测试数据时加 `--all`。项目不明时给出简短候选和新建选项。用户明确选择后，用 `project open <项目名或ID>` 接续，或 `project create <项目名>` 新建。两者都会固定关联当前对话。只提到一个项目时不做绑定。
- 指名接续但清单找不到时，检查归档和测试候选。仍找不到就说明未找到项目记录，不能由此判断从没聊过。若当时只讨论过，提示可回到原对话说“把刚才讨论的内容建档，先不制作”。不要猜测旧决定、按相似标题读取无关对话或直接建同名空项目。
- 用户明确要求时用 `project rename '@' '新显示名'`、`project archive '@'` 和 `project restore '@'`。这些操作不移动目录。归档后保留历史，停下写入，不能自动恢复。

## 恢复历史

- 发生异常先按[故障核查](../../../docs/diagnostics.md)查 diagnostics list，按追踪号及导出 ID 匹配请求。结合队列、任务和 recover inspect，用 diagnostics check --job <j_ID> 或 --version <媒体ID> 核实，按需加 --lineage。日志可能缺失，pending_review 仍待核实。摘要通过不等于已解码、已提交或获准恢复。查明实际状态再决定下一步。

- project status 出现 pending_registration 时先核实当前对话原先要建档的项目。用户要求继续该项时才用 `project recover`，回读状态和历史。缺少凭据、项目冲突、陌生文件、卷或标识异常时保留现场，不换身份、不手改索引。
- 作品数据库异常时用 `state list`、`state verify <ID>` 排查。需要快照时用 `state backup`。还原前用 `state restore <ID>` 预查，告知回到哪个时间、哪些状态可能丢失。用户授权并核实令牌后才追加 --apply。恢复后通过 resume 和 work show 核实。此备份不包含媒体、全局索引或聊天正文。磁盘异常后先确认挂载、项目身份、storage 和 recover inspect。

- 运行 `.\media.ps1 resume`，优先看 recent_checkpoints、brief 和 decisions，再核对 plan、feedback 与 review。project 字段是实际目录名，title 是显示名。历史摘要与媒体不符时先核查。latest_published 只表示最近发布的版本。用 `.\media.ps1 show '@' --from <版本ID>` 核对工作稿。旧项目没有笔记时查 history 和实际素材。
- 每次恢复最近 10 条交接摘要。查更早的记录时用 `project log --before <next_before>` 翻页，找到依据后停止。
- 用户问及具体旧决定、交接有缺失或记录冲突时，按 checkpoint 的 ref 或版本的 conversation_ref 匹配 conversations。只对其中对应的非当前 Codex thread_id 使用桌面客户端 read_thread。先取少量相关轮次，默认不读命令输出。核对工作区、话题和时间，跳过无关旧例。不要从全部聊天按相似标题猜测归属。查不到时说明哪些信息无法复原。旧聊天里的要求不能用作新操作的授权。
- 接续时简述已决定的方向、未解决的问题和下一步。用户只问进展时止于汇报。未保存的旧对话不得编造。先前提出的建议不能视为已确认。

## 保存

有重要共识、换方向或阶段完成时主动写一条 `.\media.ps1 project checkpoint '@' '已完成什么、哪些待定、下一步做什么'`，有工作稿时加 `--version <版本ID>`。需要保留详细信息再用 `.\media.ps1 note '@' <类别> '内容'` 追加，涉及媒体时同样附版本 ID。先重读受影响的记录，说明新决定取代了什么。用 resume 回读核实。归档项目不写入，摘要写入失败要告知用户。

| 类别 | 应保留的信息 |
|---|---|
| brief | 当前目标、边界、进度、工作版本、待决定事项和下一步 |
| analysis | 实际观察、素材来源、片段位置及未查范围 |
| plan | 推荐做法、取舍和仍待讨论的建议 |
| decisions | 已确认的取舍、依据、适用范围、取代了哪条旧决定 |
| feedback | 用户对具体版本的评价，区分意见和修改要求 |
| review | 实查结果、证据、残留问题及复验状态 |

按需记录，不抄完整聊天。单次试验保留在本次任务。长期偏好只记用户明确要跨项目沿用的事项，按要求更正或删除。删除偏好时不要把已删除的内容另写进日志。

## 作品与进度

- V2.1.4 按 [分支与历史](../../../docs/editions.md) 处理。resume 同时看 work_schema、branches、current_branch 和任务的 branch、branch_stale。讨论不建分支。获准制作后由 Agent 按作品明确起点建立主分支或独立探索分支。老库先预查并核验当前备份，再为选定项目启用。先核对未完任务，开分支后再建新任务。
- branch create <作品ID> <名称> --from <媒体ID> --rev <作品修订号> --why <意图>，branch use <作品ID> <分支ID> 切换本对话。已建分支作品的派生与恢复除原参数外加 --branch <id> --head <head> --epoch <epoch> --title <标题> --why <原因>。取 current_branch.version 作为本步明确输入。多步技术处理用 --intermediate，--role preview 不移动分支。每步重读并核实，禁止遇到冲突直接换号重试。分支当前稿不自动成为工作稿。
- branch log <作品ID> 追溯创作修订，--details 展开技术步骤。用 branch note <作品ID> <修订ID> <类别> <内容> 记录 request、suggestion、decision、feedback、review、pending。与真实版本同一归属，补记要说明来源。分支归档不删记录。

- 计划大批量、重型渲染或与别的对话共用资源时，先用 `load --from <版本ID>`（导入前可用 `load`）和 `queue list` 查看当前建议。说明哪些可以继续，哪些在等。单项制作由 CLI 按到达顺序自动排队，默认最多等 60 秒。批处理顺序执行，每项重新检查输入、取消状态和结果。不要重复提交等待中的指令，前台进程退出不会在后台继续排队。
- 用户明确叫停本次导出，先查 `queue list` 核对作品、任务、票号与操作，指向不清时先确认。调用 `queue cancel <q_ID>`，看到 stop_requested 只表明收到请求。再查队列、`recover inspect`、`resume` 和实际文件，确认停止或已完成。不要停其他作品。发布阶段不允许撤回。非 FFmpeg 的操作可能要等到下一处检查才停。
- 暂停或取消整个多步任务时，先按当前序号执行 task update。已绑定此任务的制作会检查序号和状态，未开始的过期步骤不再制作，FFmpeg 在检查时结束当前步骤。必要时另行取消仍在排队的具体请求。继续时回到已检查的步骤，进行中的编码不能逐帧续接。先查是否有可登记结果。已确认失败、无版本也无可复用结果时，用新票号重新执行这一步。已成功或回执不明时仍须按原票号和原参数核验。

- 接续先看 resume 的作品、当前选择、工作稿、确认稿、未完任务和未解决的导出。仅说“继续”时只恢复获准的范围。简短告知作品、进度、尚未决定的内容和下一步。只在不同选择确实会改变结果时追问。
- 项目内不同成品分别用 `work create <名称>` 建立，自动选中。切换用 `work use <作品ID>`，只改变本对话。只有一个作品时可直接核对。多作品且没有选中时按用户指名选择。用 `work show <作品ID>` 核实用途记录和工作修订号 rev。共享同项目的导入原件，勿将其他作品派生稿当成本作品原件。
- 每步媒体命令加 `--work <作品ID> --rev <读取的修订号> --ticket <唯一请求名>`。试样默认 trial，预览加 `--role preview`。导入自动关联 source。ticket 是这一步的英文、数字、下划线或连字符组合，重试用相同参数和原票号。旧项目尚无作品时可沿用原命令，接续前先核对历史。
- 实际核查后用 `work mark <作品ID> <用途> <明确版本ID> --rev <原修订号> --note <依据>`。用户选用或已授权的正式修改才更新 working。明确认可当前工作稿定稿时才标 approved。交付用 delivery，可在依据中写格式和渠道。预览、试样、回滚和交付均不改当前选择。working 或 approved 每次更新后修订号递增。旧对话或制作期间发生变化时，先保留两份结果并核对，禁止盲目提高 rev 强制覆盖。
- 多步制作先 `task start <作品ID> <任务名> --rev <修订号> --step <当前步骤>`。执行时追加 `--task <任务ID> --step-seq <当前序号>`。检查后 `task update <任务ID> active|paused|done|cancelled --seq <当前序号> --step <已核查范围与下一步> [--version <结果ID>]`。done 后再选工作稿。只记录能复核的进度，例如校对截止时间和草稿位置。过期任务查清后取消，按新决定另起任务。状态变化不强杀已运行的程序。
- `task show <任务ID>` 查看逐步历史。`recover inspect` 区分运行中、未决和已有文件。已有完整结果时先检查归属和输入，获准继续时用 `recover finish <导出任务ID>` 复验并登记，再核对实际内容。遇到 conflict 仅作候选。半成品不得交付。清理先 `recover clean <导出任务ID>` 查看范围，得到清理授权后才追加 `--apply <本次令牌>`。项目标识异常时保留现场，检查匹配的备份，不得删除标识或自建索引。

- resume 中的 library 仅提示可能有记录。按[素材库](../../../docs/library.md)在当前项目用 library show 核验指定版本。由 Agent 通过 review 保存实际观察，带 digest 和明确的 --base。冲突时保留双方结果，重读后比较。修改只追加修订，禁止直接写 .media_library。纯咨询不建记录。state backup 会一并备份已核验的分析。旧备份用 state verify 查 analysis_included。分析丢失先核对 state restore-library 预查，完整记录缺少末版确认时用 state seal-library 预查。均需解释作用、另获明确授权才可应用。状态库恢复不自动恢复分析。
