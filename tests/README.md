# 如何检查 Media Agent

[回到首页](../README.md) · [版本记录](../CHANGELOG.md)

公开版提供 22 组测试。先按[安装步骤](../README.md#快速开始)装好环境，在仓库根目录打开 PowerShell。测试会用到 FFmpeg、FFprobe、Python 和本机预览服务。无需准备自己的照片、录音或账号，也无需连接模型。

## 先跑 6 组常用测试

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py
```

看到 `6 groups passed` 表示这 6 组通过。脚本会逐组打印结果和耗时，单位是秒。

## 再跑全部 22 组

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py --full
```

| 想检查的事情 | 对应测试 |
| --- | --- |
| 如何拆分搜索条件、核对来源、定位剪点和字幕差异 | `library_intent`、`evidence`、`deep_known` |
| 交接、图片编辑和本机网页预览 | `handoff`、`images_smoke`、`library_web` |
| 不同项目是否隔离，任务能否按顺序执行 | `projects`、`queue_guard` |
| 兼容旧记录、同时修改、数据量限制和错误输入 | `library_legacy`、`library_race`、`library_limits`、`library_safety` |
| 分析记录损坏或写入中断时如何处理 | `library_recovery`、`library_abort` |
| 预览、升级、分支、选稿及两次选择发生冲突 | `edition_preview`、`edition_upgrade`、`editions`、`works`、`selection_race` |
| 导出失败、中断恢复和故障记录 | `incident_jobs`、`incident_recovery`、`incident_journal` |

看到 `22 groups passed` 表示全部通过。只想复查其中几项，可以按名称运行。

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py --only images_smoke editions
```

失败时，先看 `FAIL` 后面的组名和错误信息，再运行 `.\media.ps1 doctor` 检查工具。请先删去用户名、绝对路径和项目内容，再分享必要的错误信息。

## 测试用的是什么素材

测试脚本在 `.runtime/test-runs/` 下创建独立副本，使用临时会话，按组依次运行。模拟同时修改的测试会短时间启动多个子进程。正常退出时清理本次临时副本。请从 `run.py` 进入，避免直接运行需要临时文件的单个脚本。

- 图片样本只有简单色块和形状。测试会读回像素，检查裁剪尺寸、选区外的颜色、背景透明度和回退后文件的内容。
- 音频样本是一段 400 Hz 的测试音，方便检查音量是否变化。`mandarin.wav` 和 `jfk.wav` 沿用旧测试文件名，里面都没有人声。
- 本机预览测试会读取页面和媒体，检查无关文件能否被访问。预览只监听 `127.0.0.1`。

## 通过后还需要检查什么

这套测试用于复查公开源码。可选工具仅在测试副本能找到时检查。它无法判断真实访谈的听写是否准确、抠图边缘是否自然、成片是否好看，也没有覆盖所有机器上的全新安装和长视频压力测试。交付前仍要用实际素材看图、回听、检查字幕和比较新旧版本。
