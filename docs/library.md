# Find media and keep useful observations

[Home](../README.md) · [Review a draft](../.agents/skills/media-review/SKILL.md) · [Tests](../tests/README.md)

A library entry tells you which file was reviewed, what someone saw or heard, and which parts remain unchecked. A suggestion is a possible use for a clip. It does not select the clip or grant permission to edit.

## Find a passage

Use the bound project. Set `$work` to the relevant work ID and `$v` to a specific version. Imports and published versions appear automatically. The tool does not scan other folders or other projects.

```powershell
.\media.ps1 library list --imports
.\media.ps1 library list --work $work --limit 12
.\media.ps1 library find --term audience --term hall --kind video
.\media.ps1 library find --version $v --term 'opening hours' --captions-only
.\media.ps1 library ideas --work $work
.\media.ps1 library show $v
.\media.ps1 library view --version $v
```

The local page is a read-only snapshot. It can show thumbnails, tags, observations, caption positions and recorded uses. Reopen it after changing files. Playback depends on browser format support.

### Make a search more precise

```powershell
.\media.ps1 library find --term 'blue shirt' --term tripod --match all --source still
.\media.ps1 library find --term tripod --exclude 'blue shirt'
.\media.ps1 library find --term venue --stance absent
.\media.ps1 library find --term packaging --source visual --stance uncertain
.\media.ps1 library find --term packaging --source heard
.\media.ps1 library similar --version $a --version $b
```

- Use `--match any` for synonyms and `--match all` for details required in a single record. Exclusions also apply within that record. To relate separate events, find each one and compare times.
- Choose `visual`, `still`, `frame`, `watched`, `heard` or `srt` to limit the evidence source. A caption mentioning an object cannot establish that the picture shows it.
- Wording checks use language-specific patterns, mostly for Chinese. They can miss English negation, questions or complex wording. Read the surrounding words and check the media before drawing conclusions. A missing result may indicate a gap in coverage.
- Select 2–8 image IDs for `similar`. Exact file copies, visual resemblance and direct edits mean different things. Compare expressions, framing and details yourself. No photos are automatically removed or merged.

## Check the actual material

```powershell
.\media.ps1 library scan $v --start 5 --seconds 10
.\media.ps1 scout '@' --from $v --read frames --at 5.5 7.5
.\media.ps1 scout '@' --from $v --read audio --start 9.04 --end 20.3
```

A scan supplies technical clues. Inspect the returned images or audio using the current session. For a still, check the original image. Keep sampled frames, continuous viewing and listening separate. Quote only a passage you heard. Do not log encoded media.

## Save or correct an observation

Only save findings after actual review and when the project is meant to retain them. The agent prepares this data. The example assumes you saw a stage and audience at 7.5 seconds.

```powershell
$current = .\media.ps1 library show $v | ConvertFrom-Json
$change = @{
    digest = $current.digest
    title = 'Conference hall'
    notes = @(
        @{
            method = 'frame'
            at_ms = 7500
            fact = 'The stage and audience are both visible.'
            tags = @('hall','audience')
            candidate = $true
            quality = 'The wide shot shows the layout.'
            value = 'It establishes the size of the event.'
            idea = 'Use it after the speaker names the project.'
            risk = 'One frame cannot establish how the audience reacted.'
        }
    )
}
$change | ConvertTo-Json -Depth 8 -Compress | .\media.ps1 library review $v --base $current.revision
```

The first revision is `new`. The digest ties the note to the version manifest. Use `still` for a photo, `frame` with `at_ms` for a sampled frame, or `heard` and `watched` with integer `ms` start and end values. Use at most 90 seconds per range. A candidate needs quality, value, idea and risk. An uncertain observation cannot be a candidate.

One submission can add up to 64 notes. A version can have up to 512. Input and each complete revision are limited to 512 KiB. Correct a record by supplying earlier note IDs in `retire` and replacement observations in `notes`. Re-read after interruption or a stale submission. Compare both sets of changes before continuing. Never edit `.media_library` by hand.

## Check history and recover analysis

```powershell
.\media.ps1 library history $v
.\media.ps1 library history $v --number 1
.\media.ps1 library diff $v 1 2
.\media.ps1 state backup
.\media.ps1 state list
.\media.ps1 state verify $backup
.\media.ps1 state restore-library $backup --version $v
.\media.ps1 state seal-library --version $v
```

1. Use history and diff to see which observations were added, retained or retired. A separate record of the last revision helps detect missing entries.
2. A state backup checks the work database, manifest fingerprints and included analysis history. Check `analysis_included` on older backups. Keep separate copies of original media, the workspace and project files. A snapshot on the same disk cannot protect against losing that disk.
3. A database restore leaves analysis alone. If analysis is damaged or missing, check the database first. Preview `restore-library` to fill gaps for one version. It checks the project, files, attachments and history. It preserves healthy newer entries and sets damaged bytes aside. Stop if histories diverge or a backup cannot explain the latest revision.
4. Use `seal-library` only to record the end of a complete history that lacks its final confirmation. It cannot recreate missing content or turn an older entry into the newest one. If the record and its separate confirmation both disappeared, check known backups.
5. The two repair commands above are previews. Explain the proposed changes and risks. After specific approval, repeat only the chosen command with `--apply <current-token>`. If anything changed or the operation stopped, preview again. Check history, `show` and the original evidence afterwards.
