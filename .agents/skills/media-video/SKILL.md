---
name: media-video
description: Trim, join, adjust sound, shorten pauses, transcode, grade video, find scenes and prepare reviewed captions from existing audio or video.
---

Check the exact version first. For an authorized new source, use `.\media.ps1 probe <path>` to check streams and duration, then `import '@' <path>`. Keep discussion separate from import. Join versions from the same project in the confirmed order. Never sort clips by name or date.

Pass `--from <version>` for single inputs. Follow [project memory](../media-memory/SKILL.md) for work, task and branch arguments. To trace a quote or earlier edit, see [source tracing](../../../docs/deep-compare.md). Check the audio track separately.

- Check key points before `trim`. Use seconds, fractions or supported timecodes.
- For pauses, run `silences` first. Listen for quiet speech, deliberate gaps and timing. Use matching threshold, duration and padding settings for `remove-pauses`. Audition the joins.
- Use `scenes` to find shot boundaries, `gain --db` for volume, `grade` for SDR color and `transcode` to convert formats. Verify actual output streams. Re-encoding generally uses the first video and audio tracks. Confirm special requirements for HDR, multiple tracks or retained captions before export.
- Finish structural edits before captioning. The current agent should listen in short sections. Use visuals to check names. Track offsets, remove repeated words at boundaries and verify timing against the final cut. If needed, extract short mono WAV excerpts in the project with FFmpeg. Record the last checked time and draft location. Recheck after timeline changes.
- If the session cannot hear the source, say which parts remain unverified. Never start local recognition or switch to an unapproved service.
- Save an aligned UTF-8 SRT in a new file. Run `captions '@' --from <version> --srt <path>` for SRT, WebVTT and selectable video captions. Enable the track in playback to check display and sync.

Inspect the output duration, playback, key frames, audio levels, transitions, caption text and sync around cuts. Return the media, sidecar files, version IDs and any remaining limits.
