---
name: media-image
description: 编辑现有图片的裁剪、全局调色、矩形局部调整、透明抠图、文字和锐化，保存独立版本。用于用户指定本地图片和具体编辑任务时。
---

核对已有两稿的局部变化可用 branch compare 或 branch view 加 --deep。仅在同源图共同区域解释像素差，检查选区外、透明度、裁剪坐标和实物细节。 见[定位与对比](../../../docs/deep-compare.md)。

已建立作品时按 media-memory 为每次导入和编辑传 --work、--rev、--ticket。任务内步骤另传 --task 和 --step-seq。实验稿和预览稿不自动成为工作稿。

先核对当前项目和明确基底。已导入的用 `history '@'` 与 `show '@' --from <版本ID>` 确认。只讨论时不为分析建档或导入。获准制作新素材的派生版时，先 `.\media.ps1 probe <图片路径>`，再 `import '@' <图片路径>` 保存快照。

使用 `crop`、`color`、`region`、`cutout`、`text` 或 `sharpen`。用户指定 GIMP 时，裁剪可加 `--engine gimp`。参数以对应命令的 `--help` 为准。用 `--from <版本ID>` 指明基底。矩形格式为 `--rect X Y W H`，坐标从 EXIF 校正后的图像左上角起算。抠图矩形要完整包住主体，并留下明确的框外背景。需要定位时，预览页拖选可复制像素矩形。

打开实际 PNG 对比边缘和局部变化。抠图须核对透明背景与主体完整性，文字须检查字体和边缘。由 Codex 看图定位主体并判断边缘质量。如果 GrabCut 效果不合格，调整选区或使用明确的掩膜，不调用本地 AI 分割模型。
