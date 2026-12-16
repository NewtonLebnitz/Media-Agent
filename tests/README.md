# Test Media Agent

[Home](../README.md) · [Release notes](../CHANGELOG.md)

The public suite has 22 groups. Finish [setup](../README.md#install-on-windows) and open PowerShell at the repository root. Tests use Python, FFmpeg, FFprobe and local preview servers. You do not need a model, a Codex account or personal media.

## Quick check

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py
```

Look for `6 groups passed`. Each line shows a group, its result and the elapsed time in seconds.

## Full suite

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py --full
```

| What it checks | Groups |
| --- | --- |
| Search intent, evidence, source ranges and caption differences | `library_intent`, `evidence`, `deep_known` |
| Handoffs, image edits and local preview | `handoff`, `images_smoke`, `library_web` |
| Project isolation and queue protection | `projects`, `queue_guard` |
| Older records, simultaneous updates, limits and bad inputs | `library_legacy`, `library_race`, `library_limits`, `library_safety` |
| Missing records and interrupted analysis writes | `library_recovery`, `library_abort` |
| Preview, upgrades, branches, works and competing selections | `edition_preview`, `edition_upgrade`, `editions`, `works`, `selection_race` |
| Failed exports, recovery and diagnostics | `incident_jobs`, `incident_recovery`, `incident_journal` |

Look for `22 groups passed`. To repeat selected groups, use their names.

```powershell
.\.runtime\envs\media\python.exe -B .\tests\run.py --only images_smoke editions
```

If a group fails, check the name after `FAIL` and read the error. Run `.\media.ps1 doctor` to check installed tools. Remove private details before posting errors.

## Test inputs

Use `run.py` as the entry point. It prepares a temporary copy under `.runtime/test-runs/` and runs one group at a time with test identities. Concurrency checks can briefly use several processes. The runner cleans up its copy after a normal exit.

- Image tests use simple shapes and colors. They read pixels, check crop dimensions, compare areas outside a selection, inspect transparency and verify restored bytes.
- Audio tests use a 400 Hz tone so volume changes can be measured. The old fixture names `mandarin.wav` and `jfk.wav` contain no speech.
- Some test inputs use Chinese filenames, captions and search phrases to exercise Unicode and language-specific rules. No personal transcripts are required.
- Preview tests request pages and media on `127.0.0.1` and try to access files outside the allowed list.

## Limits

Optional tools are exercised only when available to the test copy. This suite cannot judge transcription accuracy, fine hair edges or storytelling. It does not cover every fresh installation, device or long video. Watch and listen to real deliverables before approving them.
