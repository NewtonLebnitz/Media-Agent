"""Read-only measurements. Meaning, accuracy and recommendations require human/Agent review."""
import re
from pathlib import Path
from tempfile import TemporaryDirectory

from audio_video import quiet_ranges, segment
from scheduler import HOME
from verify import ffmpeg


def picture(path):
    from PIL import Image, ImageOps, ImageStat
    with Image.open(path) as raw:
        image = ImageOps.exif_transpose(raw).convert("RGBA")
        width, height = image.size
        alpha = image.getchannel("A")
        bounds = alpha.getbbox()
        # Keep fully transparent edges out of the visible-pixel histogram.
        mask = alpha.point(lambda p: 255 if p else 0)
        gray = image.convert("L")
        values = ImageStat.Stat(gray, mask)
        return dict(size=[width, height], visible_bounds=bounds, visible_pixels=values.count[0],
                    mean_luma_8bit=round(values.mean[0], 2) if bounds else None)


def audio_window(path, info, start, length, opts):
    index = info["audio"]["index"]
    log = ffmpeg("-ss", start, "-t", length, "-i", path, "-map", f"0:{index}",
                 "-af", f"asetpts=PTS-STARTPTS,silencedetect=n={opts.threshold}dB:d={opts.minimum},volumedetect",
                 "-f", "null", "-", loglevel="info").stderr
    levels = dict(re.findall(r"(mean_volume|max_volume):\s*(-?\d+(?:\.\d+)?) dB", log))
    if len(levels) < 2:
        return {"no_measurable_audio_in_window": True}
    ranges = quiet_ranges(log, length, opts.minimum, opts.padding, bool(info["video"]))
    quiet = ranges["detected_seconds"]
    absolute = [[round(a+start, 4), round(b+start, 4)] for a, b in quiet]
    # Preserve a margin even at excerpt boundaries. A boundary may cut through a thought.
    room = sum(max(0, b-a-2*opts.padding) for a, b in quiet)
    result = dict(quiet_seconds_absolute=absolute, threshold_db=opts.threshold, minimum=opts.minimum,
                  padding_each_side=opts.padding, candidate_savings_seconds=round(room, 4),
                  mean_dbfs=float(levels["mean_volume"]), peak_dbfs=float(levels["max_volume"]))
    if opts.target is not None:
        result.update(target_seconds=opts.target,
                      extra_reduction_needed=round(max(0, length-room-opts.target), 4))
    return result


def analyze(project, record, opts):
    path = project.artifact(record)
    info = record["verification"]
    report = dict(version=record["id"], sha256=record["sha256"], kind=info["kind"],
                  evidence_only=True)
    if opts.span and opts.read!="joins":
        raise ValueError("--span requires --read joins.")
    if opts.read:
        from deep_scout import read_sample
        return read_sample(path,info,report,opts)
    if opts.at or (not opts.deep and (opts.keep or opts.rect or opts.profile)):
        raise ValueError("Use --deep for profiles, protected ranges and rectangles. --at requires --read frames.")
    def finish():
        if opts.deep:
            from deep_scout import extend
            report["detail"] = extend(path, info, report, opts)
        return report
    if info["kind"] == "image":
        if opts.start or opts.end is not None or opts.target is not None:
            raise ValueError("Time ranges and duration targets require audio or video.")
        report["image"] = picture(path)
        return finish()
    total = info["seconds"]
    end = min(total, opts.start+60) if opts.end is None else opts.end
    clip = segment(path, info, opts.start, end)
    if clip.seconds > 90.000001:
        raise ValueError("Review up to 90 seconds per window. Use --start and --end.")
    report.update(total_seconds=total, window_seconds=[clip.start, clip.end],
                  covers_full_timeline=clip.start == 0 and clip.end == total)
    if info.get("audio"):
        report["audio"] = audio_window(path, info, clip.start, clip.seconds, opts)
    if info.get("video"):
        report["frames"] = []
        with TemporaryDirectory(prefix="sample-", dir=HOME) as folder:
            for i, fraction in enumerate((0.1, 0.5, 0.85)):
                t = clip.start+fraction*clip.seconds
                from deep_scout import video_sample
                out = video_sample(path,t,clip.end-t,Path(folder)/f"{i}.png",
                       "-frames:v", 1, "-vf", "scale=w='min(480,iw)':h=-2", "-update", 1)
                frame = picture(out) if out.is_file() else {"unavailable": True}
                report["frames"].append({"seek_seconds": round(t, 4), **frame})
    return finish()
