# Start with the material

[Home](../README.md) · [Editorial references](craft.md) · [Compare proposals](proposals.md)

Use these checks when a request is open-ended or an edit is disputed. The creator can speak naturally. The agent prepares any structured inputs. For a clear edit, go directly to the relevant skill.

## Look and listen before asking

Resume the selected work and check the exact version. If you only have permission to inspect a file, review it directly. Avoid registering a project or importing a file just to use a command.

| Material | Look for | How to check |
| --- | --- | --- |
| Interview | Key point, names, qualifications, pronouns, changes of speaker | Listen before and after the quote. Check the picture separately. |
| Announcement | Topic, times, who needs the information | Listen without the picture. Check when a title first appears. |
| Music or speech | Rhythm, pauses, breaths, emphasis, overlap | Listen through the join. Check the original tracks for channel relationships. |
| Photo | Main subject, required details, bright areas, edges | Inspect the oriented image at full size and at the final viewing size. |

A quiet interval can be a deliberate beat. A bright patch can be a light source or a title. Technical measurements tell you where to look.

## Inspect a registered version

Use real IDs for `$version` and `$image`. Positions are in seconds. The examples show different ways to inspect a source.

```powershell
.\media.ps1 scout '@' --from $version --deep --profile interview --start 0 --end 30 --keep 4 8 --target 18
.\media.ps1 scout '@' --from $version --read frames --at 4.5 7 10.4
.\media.ps1 scout '@' --from $version --read audio --start 0 --end 12
.\media.ps1 scout '@' --from $version --read joins --span 1 3 --span 5 8
.\media.ps1 scout '@' --from $image --deep --rect 120 60 240 90
```

- A read returns JSON on standard output. Inspect the decoded media in the current session. Avoid printing encoded bytes in logs or messages. A single read can return 1–6 JPEG frames or up to 15 seconds of mono audio. Check `decoded_seconds` against the requested interval. If data is missing, record the gap.
- To audition a join, pass 2–6 ranges from one version in playback order, totaling at most 15 seconds. Listen to the original words on both sides as well. A mono audition cannot establish final stereo quality or picture sync.
- A sampled frame is evidence at one point. If a frame looks corrupt, stale or misplaced, compare adjacent frames. A scan cannot establish continuous viewing.

## Choose the next question

Decide which answer would change the recommendation. Resolve hard conflicts first, then meaning, audience, delivery and style. Explain the difference with an example from the source. Skip questions already answered. If the creator delegates the choice, state your assumption.

For a complex choice, pass a UTF-8 JSON object of at most 64 KiB to `consult`. The agent prepares `$review` as data. Never turn user text into an executable command.

```powershell
$review | ConvertTo-Json -Depth 12 -Compress | .\media.ps1 consult '@' --from $version
```

Use the actual `version` and `sha256`. Include `work` and `rev` for a managed work. Choose `explore`, `critique`, `direct` or `delegated` as the mode. A conflict between required ranges and the target duration needs a decision before a new cut.

- `heard` records actual listening ranges, `seen` records sampled frame times and `image_checked` means you inspected the original image. Give speech and sound evidence a start and end time. A frame must refer to a sampled time. An image region uses x, y, width and height.
- For overlapping speakers, label only the turns you heard. A speech quote must fit its speaker's continuous coverage. Review overlaps before attributing a quote. The tool does not identify voices.
- For a constrained crop, use `framing.ratio` and `framing.must_include` with oriented coordinates. A possible rectangle still needs a visual check. If a square would cut off a required subject, discuss margins or a different ratio.
- Tie advice to evidence IDs through `because`. Conditions in `when` refer to current answers. A remembered preference cannot override a confirmed answer. See [a complete proposal example](proposals.md).

These checks give advice. They never grant production approval.
