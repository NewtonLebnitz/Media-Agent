# Trace a passage and compare two drafts

[Home](../README.md) · [Branches](editions.md) · [Tests](../tests/README.md)

Use this guide when you need to answer “Where did that quote come from?” or “What changed between these cuts?”

Run `.\media.ps1 resume` first. Use `$w` for the work ID, `$a` and `$b` for two revision IDs in that work, and `$source` for an import ID reported under `sources`. Input times are in seconds. Returned ranges use integer milliseconds, including the start and excluding the end.

```powershell
.\media.ps1 branch log $w --details
.\media.ps1 branch locate $w $b
.\media.ps1 branch locate $w $b --query 'packaging'
.\media.ps1 branch locate $w $b --at 2.667
.\media.ps1 branch locate $w $b --at 2.667 --track audio
.\media.ps1 branch locate $w $b --source $source --source-at 0
.\media.ps1 branch compare $w $a $b --deep
.\media.ps1 branch view $w $a $b --deep --start 0 --seconds 30
```

- `locate` checks one revision. It can return the source table, a moment in the cut, a caption substring or every use of a source moment. Repeated material may have multiple matches. Missing sidecars, incomplete history and embedded-only subtitles can limit a search.
- `compare` returns structured results. Without `--deep` it compares the files and final operations. `view` opens a read-only local page with playback, image differences and caption search. Deep results apply only to the verified pair. Reopen the view to analyze a different pair.
- A browser can help audition a join. Its playback clock cannot guarantee frame-accurate starts and stops. These queries do not change history, tasks or selections.

## How to read the results

**Source position.** The tool follows recorded edits and aligns source ranges by SHA-256. Identical imports can point to several IDs. A passage can move because something was inserted before it, or because the editor changed the order. Repeated passages can be ambiguous. A separately encoded file is a new source even if it looks similar.

**Timing.** Video boundaries follow the renderer's cumulative rounding at 30 fps. Audio uses accumulated segment lengths. For example, the picture may change at 2.667 seconds and the sound at 2.680. Check frames and listen around the join. The `uncovered_ms` field describes time the tool could not map. It does not establish deletion.

**Captions.** The comparison uses verified `captions.srt` files and the main picture timeline. Candidates normally overlap by at least half of the shorter line in source time. Isolated identical lines within 350 ms can help. Splits and merges require matching joined text. Check lines crossing a cut and repeated passages manually. `delta_ms` measures output offsets and `source_delta_ms` measures source offsets.

**Audio.** The first mono or stereo track is measured from the start for up to 90 seconds by default. `--start` and `--seconds` limit only the audio measurement. RMS and sample peaks use 48 kHz floating-point samples. FFmpeg measures integrated loudness and true peak. A quiet section requires at least 250 ms of 20 ms blocks with all channel peaks at or below −40 dBFS. Different content or silence can change the reading. Full-scale samples alone cannot prove distortion.

**Photos.** The tool compares the overlap of two images from the same source after orientation and crop offsets. Bounds are left, top, right, bottom, excluding the last two edges. Region coordinates start at the overlap. `source_bounds` uses the original image. The heatmap shows the largest difference among 8-bit RGBA channels. Color under fully transparent pixels is counted separately. A visible pixel with all RGB channels at least 250 counts as near white.

Check the actual output before drawing creative conclusions. This comparison verifies the selected versions and uses recorded manifests for their history. It does not rehash every ancestor or merge drafts.
