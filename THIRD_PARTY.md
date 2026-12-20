# Third-party tools

[Home](README.md) · [Installation](README.md#install-on-windows) · [Setup script](setup.ps1) · [Python requirements](requirements.txt)

This repository contains the Media Agent source and setup scripts. It does not bundle installed software, models or private media. The [MIT license](LICENSE) covers our original code and documentation. Third-party components have their own terms.

| Tool | Purpose | How to get it |
| --- | --- | --- |
| [Git](https://git-scm.com/), [PowerShell](https://github.com/PowerShell/PowerShell) and [Anaconda](https://www.anaconda.com/) | Clone the source, run commands and manage an isolated environment | Install these first. |
| [Codex](https://developers.openai.com/codex/) | Discuss ideas, interpret media and call tools | Use your own client for conversations. CLI use is independent. |
| [Python](https://www.python.org/) and [Pillow](https://python-pillow.org/) | Run the program, crop and adjust images | Setup installs these from [conda-forge](https://conda-forge.org/). |
| [FFmpeg and FFprobe](https://ffmpeg.org/) | Inspect files, edit media and check exports | Installed from conda-forge. |
| [OpenCV](https://github.com/opencv/opencv-python), [NumPy](https://numpy.org/) and [PySceneDetect](https://www.scenedetect.com/) | Process pixels, extract a foreground and detect scene changes | Installed by pip in the project environment, including dependencies. |
| [ImageMagick](https://imagemagick.org/) | Sharpen images | Optional. Run `.\setup.ps1 -ImageMagick`. |
| [GIMP](https://www.gimp.org/), [PortableApps](https://portableapps.com/apps/graphics_pictures/gimp_portable) and [7-Zip](https://www.7-zip.org/) | Extract portable GIMP and use its crop tool | Optional. Run `.\setup.ps1 -PortableGimp`. |

Setup needs network access. It checks the portable GIMP archive against the SHA-256 value in the script. If the check fails, stop and verify the download and version.

Run `.\media.ps1 doctor` to inspect your installed tools. Before redistributing binaries, check the terms for the actual builds you use, including [FFmpeg's license information](https://ffmpeg.org/legal.html).

## Optional coding runtime

The [standalone terminal](coding-go/docs/terminal.md) builds with [Go](https://go.dev/), [x/term v0.37.0](https://github.com/golang/term/blob/v0.37.0/LICENSE) and [x/sys v0.38.0](https://github.com/golang/sys/blob/v0.38.0/LICENSE) under the Go BSD license. Optional Linux checks use Bubblewrap or a local Docker installation. The full [Linux runtime](coding-go/README.md) also requires cgo, a C compiler and [go-sqlite3](https://github.com/mattn/go-sqlite3) ([MIT license](https://github.com/mattn/go-sqlite3/blob/v1.14.55/LICENSE)). The driver includes [SQLite](https://sqlite.org/copyright.html). The [module file](coding-go/go.mod) pins the versions. Media Agent setup does not install these tools.

The optional [public sample probe](coding-go/docs/workflows/investigate.md) uses a [separate module](coding-go/cmd/media-code-linux/probe.mod) with [x/term](https://github.com/golang/term/blob/v0.49.0/LICENSE) and [x/sys](https://github.com/golang/sys/blob/v0.51.0/LICENSE) for hidden terminal input. Both use the Go BSD license. The opt-in [DeepSeek API](https://api-docs.deepseek.com/) is an external service with separate terms and charges.
