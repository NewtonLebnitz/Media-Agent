# Media Agent

[中文首页](README.md) · [Roadmap in Chinese](ROADMAP.md) · [MIT](LICENSE)

Media Agent helps people edit existing photos, recordings and videos through a conversation in Codex. It keeps the originals, saves each edit as a new version, and lets you compare drafts before you choose one.

For example, ask it to find a passage in an interview, check what is actually on screen, and suggest two ways to open the story. Approve a short preview before editing the full interview.

## What works today

- Crop, adjust color, edit a region, extract a foreground with GrabCut, add text and sharpen photos.
- Trim and join clips, inspect quiet sections before shortening pauses, adjust gain, transcode, grade SDR video and detect scene boundaries.
- Check and package UTF-8 SRT captions. The CLI takes an existing SRT file. Agent transcription depends on access to the audio in your session.
- Search recorded observations and captions separately. Review evidence by source and time. Compare a small selection of similar photos.
- Keep project and work histories, explore branches, compare drafts, trace edits to their sources, recover review records, and preview results through a local read-only page.

## Install and try

Use Windows, PowerShell 7, Git and an existing Anaconda installation. Open a PowerShell session where `conda` works. Setup downloads dependencies and uses a project-local environment.

```powershell
git clone https://github.com/NewtonLebnitz/Media-Agent.git
Set-Location Media-Agent
.\setup.ps1
.\media.ps1 doctor
.\.runtime\envs\media\python.exe -B .\tests\run.py
```

Open the repository root in Codex. Ask it to create a project and review a file you own. Use `.\media.ps1 --help` to explore the CLI. ImageMagick and portable GIMP are optional. See [testing](tests/README.md) and [dependencies](THIRD_PARTY.md).

## What runs where

Codex handles the conversation and reasoning. Media operations and previews run on your machine. Sharing excerpts, images, transcripts or paths with an agent may send content to its model provider. Use only material you have permission to process. Keep your projects and credentials out of Git.

This release ships no inference models. The planned standalone agent, provider APIs and optional on-device models are future work.

## Where this is going

1. Help creators decide what to keep, identify missing context, compare narrative structures and review the finished work against its intended audience.
2. Let creators reuse selected edits across versions and identify conflicts such as captions whose time references have changed.
3. Build our own agent runtime. Keep the existing media tools and Codex workflow. Support model APIs and user-selected on-device models, explicit data permissions, cancellation and recovery. Never switch from local processing to a remote model without consent.

Media Agent is an independent community project. The MIT license covers this repository's original code and documentation. Third-party tools and media have their own terms.
