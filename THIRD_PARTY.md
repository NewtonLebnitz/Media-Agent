# 用到了哪些工具

[回到首页](README.md) · [安装步骤](README.md#快速开始) · [安装脚本](setup.ps1) · [Python 依赖](requirements.txt)

公开仓库提供 Media Agent 的源码和安装脚本。第三方软件、模型和用户素材均未打包。项目的 [MIT 许可证](LICENSE) 适用于项目自己的代码和文档。使用或分发其他软件时，请查看相应项目和具体安装版本的许可条件。

| 名称 | 用途 | 如何准备 |
| --- | --- | --- |
| [Git](https://git-scm.com/)、[PowerShell](https://github.com/PowerShell/PowerShell)、[Anaconda](https://www.anaconda.com/) | 获取源码、运行命令、管理独立环境 | 先自行安装 |
| [Codex](https://developers.openai.com/codex/) | 和创作者讨论、理解内容、调用工具 | 使用对话功能时自行准备。单独使用命令行无需 Codex |
| [Python](https://www.python.org/)、[Pillow](https://python-pillow.org/) | 运行程序、裁剪和调整图片 | 安装脚本通过 [conda-forge](https://conda-forge.org/) 安装 |
| [FFmpeg 和 FFprobe](https://ffmpeg.org/) | 读取媒体信息、处理视频与声音、检查结果 | 安装脚本通过 conda-forge 安装 |
| [OpenCV](https://github.com/opencv/opencv-python)、[NumPy](https://numpy.org/)、[PySceneDetect](https://www.scenedetect.com/) | 选区、抠图、像素计算和场景检测 | 由项目环境中的 pip 安装，包含依赖项 |
| [ImageMagick](https://imagemagick.org/) | 图片锐化 | 可选，运行 `.\setup.ps1 -ImageMagick` |
| [GIMP](https://www.gimp.org/)、[PortableApps](https://portableapps.com/apps/graphics_pictures/gimp_portable)、[7-Zip](https://www.7-zip.org/) | 解包便携版 GIMP，使用另一种裁剪方式 | 可选，运行 `.\setup.ps1 -PortableGimp` |

安装时需要联网。便携版 GIMP 使用脚本中指定的版本，下载后核对 SHA-256。校验失败时请停止，确认下载来源和版本。不要跳过校验。

排查环境差异时可以运行 `.\media.ps1 doctor` 查看本机实际使用的工具。若要重新分发二进制程序，请先检查所用构建，尤其是 [FFmpeg 的构建和许可说明](https://ffmpeg.org/legal.html)。
