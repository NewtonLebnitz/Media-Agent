# Media Agent

Two projects share this repository. **Coding Agent** is a standalone terminal for programming. **Media Agent** helps you decide what to change in existing videos, photos and recordings, make the edit and review the result.

| Start here | What you can do today | What you need |
| --- | --- | --- |
| [Coding Agent 0.8.0-rc.5](coding-go/README.md) | Index a project, [prepare a trusted Go module](coding-go/docs/prepare.md), test a working copy and apply reviewed changes. | Windows or Linux. Build with Go. The demo runs offline. Live tasks use DeepSeek. |
| [Media Agent 2.1.7](#install-on-windows) | Discuss an edit in Codex, compare drafts, check the result and save another version. | Windows and the [media tools](#install-on-windows). The commands also run from PowerShell. |

You can use either project on its own. The coding terminal needs no media packages. Media commands need no Go installation or model API key.

**How they fit together.** Codex currently guides the media workflow. We are building the coding terminal first so we can test model calls, tool permissions and session recovery on real projects. We plan to reuse those parts for media work. The creative assistant still needs its own judgment about the audience, story and edits. See the [roadmap](ROADMAP.md).

[Run the coding demo](coding-go/README.md#first-run) · [Media features](#what-you-can-do-today) · [Try it in Codex](#try-it-in-codex) · [Tests](tests/README.md) · [Contribute](#contributing) · [Release notes](CHANGELOG.md) · [MIT](LICENSE)

## What a conversation looks like

Suppose you have a 20-minute interview. You want a clear opening for people who have never heard of the project.

> Find the part where the guest explains who the project helps. Suggest two openings. Keep any hesitation that changes the meaning. Let's discuss the options before cutting anything.

Imagine the guest says, “We designed the packaging for them.” The picture still shows a conference hall. Two details matter.

- Who does “them” refer to? Keeping the previous sentence may save the viewer some guesswork.
- Do we have a shot of the packaging? The agent can check the library, inspect likely clips and tell you which sections it has yet to review.

You could try a 15-second opening with the guest's original explanation, compare it with a second cut, then decide which one to keep. Asking for ideas alone leaves your files untouched.

## What you can do today

| Task | What you can do | What to check |
| --- | --- | --- |
| Plan an edit | Talk through the audience, compare options and ask for an independent recommendation. | You can approve a sample without approving the full edit. |
| Edit a photo | Crop, adjust color, brighten a region, soften its edges, remove a background, add text or sharpen. | Check hair and fine edges after a GrabCut cutout. Sharpening needs ImageMagick. |
| Edit video and sound | Trim, join, find quiet passages, shorten pauses, change volume, convert formats, adjust SDR color and detect scene changes. | A quiet moment may contain speech. Listen before removing it. |
| Add captions | Check timing, export SRT and WebVTT, and add a switchable caption track to video. | The command accepts a UTF-8 SRT file. Transcription and proofreading depend on the agent's access to the audio. |
| Find material | Search visual notes, listening notes and captions separately. Combine terms, exclude words and compare 2–8 similar photos. | Search covers recorded evidence. A missing match may mean no one reviewed that part. Similar photos are never deleted automatically. |
| Review a cut | Compare images, play selected ranges, listen across joins and trace a passage to the source. | The local preview is read-only. Use the conversation or CLI to make edits. |
| Manage versions | Try two directions from one draft. Compare revisions or restore an earlier version as a new copy. | Selective undo and arbitrary merges across drafts are future work. |
| Resume a project | Keep tasks, decisions, working drafts, approvals and delivery records separate for each project. | Handoffs preserve decisions and references. They do not copy the full chat. |
| Investigate a failure | Inspect interrupted jobs, check file integrity and recover analysis notes for a specific version. | State backups exclude the original media. Keep a separate copy of your files. |

## Install on Windows

You need Git, PowerShell 7 and an existing Anaconda installation. Choose a writable folder with space for snapshots and exports. Open PowerShell where `conda` works. Setup needs an internet connection.

```powershell
git clone https://github.com/NewtonLebnitz/Media-Agent.git
Set-Location Media-Agent
.\setup.ps1
.\media.ps1 doctor
```

Setup creates `.runtime/envs/media` inside the repository. It installs Python 3.12, FFmpeg and Pillow from conda-forge, then installs OpenCV, PySceneDetect and their dependencies in the same environment. The `doctor` command reports the versions it finds.

These two tools are optional. Install only what you need.

```powershell
# Sharpen photos with ImageMagick
.\setup.ps1 -ImageMagick

# Download, check and extract portable GIMP for an alternative crop tool
.\setup.ps1 -PortableGimp
```

See [dependencies](THIRD_PARTY.md) and [how to run the tests](tests/README.md).

## Try it in Codex

Open the repository root in Codex so it can read [AGENTS.md](AGENTS.md) and the [seven skills](.agents/skills). Give the agent the path to a file you have permission to use. Here is one way to work through an interview.

1. **Start a project.** “Create Interview Demo and import this file. Check the contents first. Wait before editing.”
2. **Discuss the story.** “Find where the guest names the people they help. Suggest two openings and explain which one you recommend.”
3. **Try a short edit.** “Make a 15-second preview of the first option. Show it next to the original. Keep the working draft unchanged.”
4. **Refine the timing.** “Keep that first pause. List the other pauses longer than 0.8 seconds. After I confirm the cuts, leave 0.15 seconds on each side.”
5. **Continue later.** In a new conversation in the same folder, say “Resume Interview Demo. Which draft did we choose? What still needs a decision?”

## Try it in PowerShell

This example uses a normal PowerShell window outside Codex. It creates a new project, imports a JPEG, sets the brightness factor to 1.08 and opens a comparison. For another run, choose a fresh project and session name.

```powershell
$photo = Read-Host 'Enter the full path to a JPEG file'
.\media.ps1 --session demo project create photo-demo
$src = .\media.ps1 --session demo import '@' $photo --ticket original-01 | ConvertFrom-Json
$edit = .\media.ps1 --session demo color '@' --from $src.version.id --brightness 1.08 --ticket brighten-01 | ConvertFrom-Json
.\media.ps1 --session demo history '@'
.\media.ps1 --session demo preview '@' --from $edit.version.id --before $src.version.id
```

Open the printed `http://127.0.0.1:…` address on the same computer. Compare the shadows and highlights. Press Ctrl+C in PowerShell to stop the preview.

`'@'` means the project bound to this session. Inside Codex, use the native conversation identity and omit `--session`. This example uses a simple project without managed branches. See [branching and revisions](docs/editions.md) for a larger project. Run `.\media.ps1 --help` or add `--help` to a command to see its options.

## What runs where

```text
You and Codex
  ├─ AGENTS.md and seven skills
  └─ media.ps1 → Python
                  ├─ FFmpeg, FFprobe, Pillow, OpenCV and PySceneDetect
                  ├─ Version files, local records and SQLite
                  └─ A read-only preview on 127.0.0.1
```

The skills cover discovery, planning, critique, project memory, image editing, video and audio editing, and review. Media commands run locally. If you share excerpts, frames, transcripts or paths with Codex, that information may reach its model service. Decide what you can share before opening private material.

This release includes no model weights, local inference or generative image and video services.

| Local folder | Contents |
| --- | --- |
| `projects/` | Media copies, versions, decisions, analysis and state backups |
| `workspace/` | Conversation and project index |
| `memory/` | Preferences you explicitly choose to keep |
| `.runtime/` | Environment, tools, caches and test copies |
| `assets/` | Optional location for files awaiting import |

Git ignores these folders. Keep your own backups. Avoid editing managed records by hand or sharing preview addresses. The workspace runs one heavy job at a time. In a bound Codex session, use `.\media.ps1 load` to check available capacity.

## Where this is going

- **Coding Agent.** Make it easier to work in real repositories, run tests on the actual changes and resume interrupted work. Keep a standalone release.
- **Multi-agent collaboration (planned for a later phase).** First make single-agent development and review reliable. Then add coordination across isolated tasks, with explicit ownership, shared resource limits and human control over integration.
- **Creative guidance.** Help a creator compare options and follow the consequences of a decision across the whole piece. Keep the reasoning behind each revision.
- **Editing and review.** Build on the version history and read-only preview. A proposed [Media Canvas](ROADMAP.md#media-canvas) would let you adjust a draft directly, undo a change and save a new version.
- **Research.** Design a [benchmark for video editing agents](docs/video-editing-benchmark.md) and investigate fast desktop control through [Skydive](ROADMAP.md#5-skydive).

Read the [roadmap](ROADMAP.md) for examples and how we plan to test each step.

## Contributing

**Have an idea? [Open a pull request](https://github.com/NewtonLebnitz/Media-Agent/compare).**

We welcome changes to the code, documentation, skills and benchmarks. You can also suggest a new direction with a short proposal in a Markdown file. No code required.

See the [contribution guide](CONTRIBUTING.md) for an example.

## Contributors

- [@NewtonLebnitz](https://github.com/NewtonLebnitz) built the media editing tools and wrote the original skills and guides.
- [@Bingo-Xiang](https://github.com/Bingo-Xiang) built the [Go coding agent](coding-go/README.md) and added its automated checks.

[View the contributor graph on GitHub](https://github.com/NewtonLebnitz/Media-Agent/graphs/contributors).

## Guides

[Creative decisions](docs/direction.md) · [Editorial references](docs/craft.md) · [Comparing proposals](docs/proposals.md) · [Branches](docs/editions.md) · [Detailed comparisons](docs/deep-compare.md) · [Library and recovery](docs/library.md) · [Diagnostics](docs/diagnostics.md)

[Third-party tools](THIRD_PARTY.md) · [Release notes](CHANGELOG.md)

Media Agent is an independent community project. Its original code and documentation use the [MIT license](LICENSE). Codex, third-party software and media have their own terms.
