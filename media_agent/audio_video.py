import re
import shutil
from dataclasses import dataclass
from html import escape
from pathlib import Path

from store import sha256
from verify import ffmpeg, inspect_media


@dataclass
class Segment:
    path: Path
    media: dict
    start: float
    end: float

    @property
    def seconds(self):
        return self.end - self.start


def timecode(value):
    parts = value.split(":")
    if len(parts) == 1 and re.fullmatch(r"\d+(?:\.\d+)?", value):
        return float(value)
    if len(parts) in (2, 3) and re.fullmatch(r"\d+(?::[0-5]\d){1,2}(?:\.\d+)?", value):
        seconds = 0
        for part in parts:
            seconds = seconds * 60 + float(part)
        return seconds
    raise ValueError("Use seconds or a timecode such as 00:01:24.500.")


def segment(path, media, start=0.0, end=None):
    if media["kind"] not in {"audio", "video"}:
        raise ValueError("Expected an audio or video source.")
    duration = media["seconds"]
    end = duration if end is None else end
    minimum = 1 / 30 if media["video"] else 0.001
    if start < 0 or end > duration + 0.001 or min(end, duration) - start < minimum:
        raise ValueError(f"Invalid range {start:g}–{end:g}s for a {duration:g}s source.")
    return Segment(path, media, start, min(end, duration))


def render(segments, output, work, *, db=0, color=None):
    if not segments:
        raise ValueError("No segments to render.")
    has_video = bool(segments[0].media["video"])
    if any(bool(part.media["video"]) != has_video for part in segments):
        raise ValueError("Concatenate videos with videos, or audio files with audio files.")
    has_audio = any(part.media["audio"] for part in segments)
    layouts = {
        audio.get("channel_layout") or {1: "mono", 2: "stereo"}.get(audio.get("channels"))
        for part in segments if (audio := part.media["audio"])
    }
    layout = next(iter(layouts)) if len(layouts) == 1 else "stereo"
    if not layout or not re.fullmatch(r"[a-zA-Z0-9.()_]+", layout):
        layout = "stereo"
    if db and not has_audio:
        raise ValueError("Source has no audio track.")
    if color and not has_video:
        raise ValueError("Color grading requires a video track.")
    width = height = None
    if has_video:
        first = segments[0].media["video"]
        width, height = first["width"], first["height"]
        sar = first.get("sample_aspect_ratio", "")
        if re.fullmatch(r"[1-9]\d*:[1-9]\d*", sar):
            numerator, denominator = map(int, sar.split(":"))
            width = round(width * numerator / denominator)
        rotation = next((s.get("rotation", 0) for s in first.get("side_data_list", [])
                         if "rotation" in s), 0)
        if round(rotation) % 180 == 90:
            width, height = height, width
        width, height = max(2, width // 2 * 2), max(2, height // 2 * 2)

    inputs = list(dict.fromkeys(part.path for part in segments))
    indices = {path: index for index, path in enumerate(inputs)}
    filters = []
    video_labels = []
    audio_labels = []
    elapsed = 0.0
    for index, part in enumerate(segments):
        input_index = indices[part.path]
        start, end = f"{part.start:.6f}", f"{part.end:.6f}"
        duration = f"{part.seconds:.6f}"
        if has_video:
            # Round cumulative boundaries so frame rounding never accumulates across cuts.
            frames = round((elapsed + part.seconds) * 30) - round(elapsed * 30)
            elapsed += part.seconds
            stream = part.media["video"]["index"]
            effects = (
                f"trim=start={start}:end={end},setpts=PTS-{start}/TB,fps=30:start_time=0,"
                f"tpad=stop_mode=clone:stop={frames},trim=end_frame={frames},"
                f"scale={width}:{height}:force_original_aspect_ratio=decrease:"
                "force_divisible_by=2:reset_sar=1,"
                f"pad={width}:{height}:(ow-iw)/2:(oh-ih)/2,format=yuv420p"
            )
            if color:
                effects += (
                    f",eq=brightness={color['brightness']}:contrast={color['contrast']}:"
                    f"saturation={color['saturation']}"
                )
            filters.append(f"[{input_index}:{stream}]{effects}[v{index}]")
            video_labels.append(f"[v{index}]")
        if has_audio:
            if part.media["audio"]:
                stream = part.media["audio"]["index"]
                effects = (
                    f"[{input_index}:{stream}]atrim=start={start}:end={end},"
                    f"asetpts=PTS-{start}/TB,aresample=48000:async=1:first_pts=0,"
                    f"aformat=channel_layouts={layout},volume={db}dB,apad,atrim=duration={duration}"
                )
            else:
                effects = f"anullsrc=r=48000:cl={layout}:d={duration}"
            filters.append(f"{effects}[a{index}]")
            audio_labels.append(f"[a{index}]")
    # A joint concat pads the audio of each cut to the next video frame.
    if video_labels:
        filters.append(f"{''.join(video_labels)}concat=n={len(segments)}:v=1:a=0[v]")
    if audio_labels:
        filters.append(f"{''.join(audio_labels)}concat=n={len(segments)}:v=0:a=1[a]")
    graph = work / "graph.txt"
    graph.write_text(";\n".join(filters), encoding="ascii")
    args = [arg for source in inputs for arg in ("-i", source)]
    args += ["-/filter_complex", graph, "-map_metadata", "-1", "-map_chapters", "-1"]
    if has_video:
        args += ["-map", "[v]", "-c:v", "libx264", "-preset", "fast", "-crf", "19"]
    if has_audio:
        args += ["-map", "[a]", "-c:a", "aac" if has_video else "pcm_s16le"]
        if has_video:
            args += ["-b:a", "192k"]
    if has_video:
        args += ["-movflags", "+faststart"]
    ffmpeg(*args, output)
    actual = inspect_media(output)
    expected = sum(part.seconds for part in segments)
    tolerance = max(0.08, len(segments) / 30 + 0.04) if has_video else 0.025
    if abs(actual["seconds"] - expected) > tolerance:
        raise ValueError(f"Rendered duration {actual['seconds']:.3f}s differs from {expected:.3f}s.")
    if bool(actual["audio"]) != has_audio or bool(actual["video"]) != has_video:
        raise ValueError("Rendered stream layout differs from the edit plan.")
    return {
        "expected_seconds": round(expected, 6),
        "ranges_seconds": [[part.start, part.end] for part in segments],
    }


def silence_plan(path, media, threshold, minimum, padding):
    if not media.get("audio"):
        raise ValueError("Silence detection requires an audio track.")
    audio = media["audio"]["index"]
    result = ffmpeg(
        "-i", path, "-map", f"0:{audio}", "-af", f"silencedetect=n={threshold}dB:d={minimum}",
        "-f", "null", "-", loglevel="info",
    )
    return quiet_ranges(result.stderr, media["seconds"], minimum, padding, bool(media["video"]))


def quiet_ranges(log, duration, minimum, padding, video):
    silences = []
    start = None
    for kind, value in re.findall(r"silence_(start|end):\s*(-?[\d.]+)", log):
        value = min(duration, max(0.0, float(value)))
        if kind == "start":
            start = value
        elif start is not None:
            silences.append((start, value))
            start = None
    if start is not None:
        silences.append((start, duration))
    keep = []
    cursor = 0.0
    smallest = 1 / 30 if video else 0.001
    cuts = []
    for start, end in silences:
        if end - start < minimum - 0.005:
            continue
        left = start + padding if start > 0.005 else 0
        right = end - padding if end < duration - 0.005 else duration
        if left >= right:
            continue
        if left - cursor >= smallest:
            keep.append((cursor, left))
        else:
            left = cursor
        cuts.append([left, right])
        cursor = right
    if duration - cursor >= smallest:
        keep.append((cursor, duration))
    elif cuts:
        cuts[-1][1] = duration
    return {"detected_seconds": silences, "removed_seconds": cuts, "keep_seconds": keep}


def scenes(path, threshold):
    from scenedetect import ContentDetector, detect

    return [[start.get_seconds(), end.get_seconds()]
            for start, end in detect(str(path), ContentDetector(threshold=threshold), start_in_scene=True)]


def timestamp(value, separator):
    seconds, millis = divmod(round(max(0, value) * 1000), 1000)
    minutes, seconds = divmod(seconds, 60)
    hours, minutes = divmod(minutes, 60)
    return f"{hours:02}:{minutes:02}:{seconds:02}{separator}{millis:03}"


def read_cues(srt, duration):
    text = srt.read_text(encoding="utf-8-sig").strip()
    if not text or "\x00" in text:
        raise ValueError("Expected a non-empty UTF-8 SRT file.")
    stamp = r"(\d{2,}:[0-5]\d:[0-5]\d[,.]\d{3})"
    cues = []
    for index, block in enumerate(re.split(r"\n(?:[ \t]*\n)+", text), 1):
        lines = block.splitlines()
        if lines and lines[0].strip().isdecimal():
            lines.pop(0)
        match = re.fullmatch(rf"{stamp}\s+-->\s+{stamp}", lines[0].strip()) if lines else None
        caption = "\n".join(lines[1:]).strip()
        if not match or not caption or "-->" in caption:
            raise ValueError(f"Invalid SRT cue {index}.")
        start, end = (timecode(t.replace(",", ".")) for t in match.groups())
        if start >= end or (cues and start < cues[-1][1]) or round(end * 1000) > round(duration * 1000):
            raise ValueError(f"SRT cue {index} overlaps, is out of order or exceeds the media duration.")
        cues.append((start, end, caption))
    return cues


def publish_captions(source, media, output, work, srt):
    cues = read_cues(srt, media["seconds"])
    names = ["captions.srt", "captions.vtt"]
    for name, separator, header in zip(names, [",", "."], ["", "WEBVTT\n\n"]):
        lines = [
            f"{i}\n{timestamp(start, separator)} --> {timestamp(end, separator)}\n"
            f"{escape(caption, quote=False) if header else caption}\n"
            for i, (start, end, caption) in enumerate(cues, 1)
        ]
        (output.parent / name).write_text(header + "\n".join(lines), encoding="utf-8")
    if media["video"]:
        video = source
        if source.suffix != ".mp4" or media["video"]["codec_name"] != "h264":
            video = work / "compatible.mp4"
            render([segment(source, media)], video, work)
        ffmpeg(
            "-i", video, "-f", "srt", "-i", output.parent / names[0], "-map", "0:V:0",
            "-map", "0:a:0?", "-map", "1:0", "-c", "copy", "-c:s", "mov_text",
            "-movflags", "+faststart", output,
        )
        if len(inspect_media(output)["subtitles"]) != 1:
            raise ValueError("The rendered video is missing its subtitle track.")
    else:
        shutil.copyfile(source, output)
    return names, {"srt_sha256": sha256(srt), "cue_count": len(cues)}
