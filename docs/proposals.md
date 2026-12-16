# 同一素材怎样比较两种剪法

用户可以直接说“我喜欢第二种开头，但现在要在广播里播”。先定位指的版本和片段，弄清开头的信息是否只在画面上。已有答案不重问。独立判断取舍，向用户说明一处会改变观众理解的区别。以下核对数据由 Agent 准备。

## 从构想到原声

1. 先按 [素材检查](direction.md) 复核来源。原话提到“他们”时，受众此时应当已经知道指谁。测量值、原声、画面和待验证推断分开记录。
2. 需要比较时，改变信息顺序或视角。按相同约束问自己，拿掉标题能否区分两个方案，各自缺少了什么。明确单项操作不必构造备选。
3. 修改只重谈受影响的条件。时长和播放方式改变时，旧方案也按新标准重新验算。保留原稿，选择、试样、定稿与发布分别处理。
4. 实际回听接缝并核对与原意是否一致。任何检查都不授予编辑许可。输出计划只保留在本次调用里，按已有项目和作品约定写入必要的 plan 或 decisions。

## 一个最小示例

在现有 consult 输入中添加 plans。示例使用已导入的 5.592 秒中文开放时间播报。只在真正听过后填写 heard。替换指纹及版本，有作品时同时带 work、rev。以下只比较能否放下时段，不能保证字头和尾音。

```json
{
  "version": "当前版本", "sha256": "当前指纹", "goal": "听清营业时间",
  "heard": [[0,5.592]], "target": 3.5, "keep": [[2.0,5.15]],
  "answers": {"title": "visible"},
  "evidence": [{"id":"hours","kind":"speech","at":[2,5.15],"observation":"说出起止时间"}],
  "plans": {"source_order":true, "minimum_seconds":3,
    "options": [
      {"id":"full","intent":"保留主题","cost":"超时","spans":[[0,5.4]]},
      {"id":"hours","intent":"只播时间","cost":"须有常驻标题","spans":[[1.83,5.33]],
       "revises":"full","when":{"title":"visible"}}
    ]},
  "advice": [{"plan":"hours","because":["hours"],"recommend":"先试听仅播时段",
    "effect":"听到具体时间","cost":"脱离标题不清楚主题","reconsider":"改成广播时须保留主题"}]
}
```

```powershell
$review | ConvertTo-Json -Depth 12 -Compress | .\media.ps1 consult '@' --from $version
.\media.ps1 scout '@' --from $version --read audio --start 1.83 --end 5.33
```

长方案挑选有争议的接缝，用 `scout '@' --from $version --read joins --span 1 2 --span 3 4` 一类调用核听，区间换成实际原片秒。2–6 段合计不超过 15 秒。对比前后原声，检查剪点附近的否定、谓语、语气、笑声与回答属于谁。视频另看动作和音画同步。

## 如何读结果

- 每次绑定一个原版，原速直切。最多 5 个选项，各 1–24 段。每段为原片左闭右开的秒数范围，按播放顺序排列。重复播放重复计时。target 是上限，minimum_seconds 是下限。source_order 为真时拒绝倒序或重叠回放。剪辑后的帧取整、尾音与编码时长要从成品再测。
- 原声必须落在 heard 内，视频每段至少要有一个 seen 时间点。medium 默认 source，audio 只听原声，silent_video 只看画面。仅在交付意图明确时才指定后两者。核对的是声明范围，未判断画面语义、对白真假或实际播放效果。
- 必留段按合并后的连续区间检查。相邻切口在原片上首尾相接可以合并。插入第三段、反转或漏掉一点会报告 broken_keep。重复覆盖不能补足断口。joins 给出接缝在成片的位置和原片跳出、进入位置。
- revises 指向同次调用里先列出的版本，change 返回新增及移除的原片范围、时长差和媒介变化。增删相同不代表顺序相同。same_sequence_as 仅检查连续时间序列，不评审创意。repeated_seconds 表示重复播放时长。
- when 只匹配当前 answers。输入中有 plans 时，每条 advice 必须明确关联 plan，仍须引用真实 evidence。硬冲突或该计划不符合检查时不推荐，也不代选另一方案。即使 checks_passed 为真，仍需 Agent 对照语义和实物。缺失材料先补查。
- 这套核对不处理混速、多素材跨版本拼接、特效转场或独立多轨的精确时码。多源仍按已有流程逐源检查，按用户确认顺序执行制作。

公开源码附带[隔离测试与复现说明](../tests/README.md)。
