---
name: media-review
description: Inspect edited media, open local comparisons, trace changes and restore an earlier version as a new copy.
---

Run `.\media.ps1 history '@'` and `show '@' --from <version>` to locate the media, checks and sidecars. Each version carries its own `manifest.json`. Verify the goal against the files.

For a simple comparison, keep `preview '@' --from <after> --before <before>` running and open the printed local URL. Drag a rectangle on an image or set a playback range for video and audio. Restart the preview to refresh its list. Read `resume` again before choosing a draft.

For [branched work](../../../docs/editions.md), check `branch log` and the left and right revision IDs. Use `branch compare` or `branch view` with `--deep` when useful. Only the initial pair gets full verification at launch. Recompute when changing pairs. Check picture, audio, captions and attachments separately. Review relevant details and joins before drawing conclusions. Record results with `branch note <work> <revision> review <text>`.

Use [direct checks](../../../docs/direction.md) and [source tracing](../../../docs/deep-compare.md). Separate measurement, sampled frames, continuous viewing and listening. Record frame positions, actual listening intervals and gaps. In the [library](../../../docs/library.md), use milliseconds. Quote only material you heard. Browser playback or another draft's review cannot establish coverage. Point out conflicts between tracks. Use `library history` and `library diff` for corrections. Compare similar photos manually.

For an authorized restore, use `rollback '@' <version>` with the [current tracking arguments](../media-memory/SKILL.md). Verify new media and sidecar hashes against the chosen draft. A restore produces a copy. Only select it after review and authorization. Provide accessible files, version IDs, findings and remaining gaps.
