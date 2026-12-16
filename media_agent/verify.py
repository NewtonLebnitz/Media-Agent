import json
import incidents
import math
import subprocess
import sys
from pathlib import Path

from store import IMAGE_SUFFIXES

PROBE_TIMEOUT = 15


def tool(name, arguments, *, cwd=None, stdout=subprocess.PIPE):
    import scheduler
    executable = Path(sys.prefix) / "Library" / "bin" / f"{name}.exe"
    if not executable.is_file():
        incidents.report(name, "missing_tool")
        raise ValueError(f"{name} is missing from the project Conda environment.")
    if name == "ffmpeg" and scheduler.CURRENT:
        result = managed_ffmpeg(executable, arguments, cwd)
    else:
        try:
            # run() stops and reaps its own child on timeout, including its inherited slot.
            result = subprocess.run(
                [str(executable), *map(str, arguments)], stdin=subprocess.DEVNULL,
                stdout=stdout, stderr=subprocess.PIPE, cwd=cwd, encoding="utf-8", errors="replace",
                timeout=PROBE_TIMEOUT if name == "ffprobe" else None,
                **scheduler.child_settings(),
            )
        except subprocess.TimeoutExpired as error:
            incidents.report(name, "timeout")
            raise ValueError(f"{name} exceeded {PROBE_TIMEOUT:g}s. Check the local source before retrying.") from error
    if result.returncode:
        incidents.report(name, "nonzero_exit", returncode=result.returncode)
        raise ValueError(f"{name} failed ({result.returncode}): {result.stderr.strip()[-2200:]}")
    return result


def managed_ffmpeg(executable, arguments, cwd):
    """The owner alone can stop this child. No PID from disk is ever signalled."""
    import tempfile
    from threading import Thread
    import scheduler
    from budget import THREADS
    n = str(THREADS)
    args = [str(executable), "-progress", "pipe:1", "-nostats", "-stats_period", "0.5",
            "-filter_threads", "1", "-filter_complex_threads", "1"]
    for arg in arguments[:-1]:
        if arg == "-i":
            args.extend(["-threads", n])
        args.append(str(arg))
    args.extend(["-threads", n, str(arguments[-1])])
    seconds = None
    phase = "decoding" if "-xerror" in arguments else "ffmpeg"
    scheduler.tick(phase)
    with tempfile.TemporaryFile(dir=scheduler.HOME) as log, subprocess.Popen(
            args, stdin=subprocess.DEVNULL, cwd=cwd, stdout=subprocess.PIPE,
            stderr=log, **scheduler.child_settings()) as child:
        def progress():
            nonlocal seconds
            for line in child.stdout:
                if line.startswith(b"out_time_us=") and line[12:].strip().isdigit():
                    seconds = round(int(line[12:])/1e6, 3)
        reader = Thread(target=progress, daemon=True)
        reader.start()
        try:
            while True:
                try:
                    child.wait(timeout=0.4)
                    break
                except subprocess.TimeoutExpired:
                    scheduler.tick(phase, seconds)
            scheduler.tick(phase, seconds)
        finally:
            if child.poll() is None:
                child.terminate()
                child.wait()
            reader.join()
        log.seek(0)
        return subprocess.CompletedProcess(args, child.returncode, "", log.read().decode("utf-8", "replace"))


def ffmpeg(*arguments, cwd=None, loglevel="error"):
    return tool("ffmpeg", ["-hide_banner", "-nostdin", "-loglevel", loglevel, *arguments], cwd=cwd)


def inspect_media(path, decode=False):
    if path.suffix.lower() in IMAGE_SUFFIXES:
        from PIL import Image, ImageOps

        with Image.open(path) as raw:
            if getattr(raw, "n_frames", 1) != 1:
                raise ValueError("Image editing supports single-frame images.")
            raw.load()
            image = ImageOps.exif_transpose(raw)
            alpha = image.convert("RGBA").getchannel("A").getextrema()
            return {
                "kind": "image", "format": raw.format, "width": image.width,
                "height": image.height, "mode": image.mode, "alpha_range": list(alpha),
            }
    info = probe_info(path)
    streams = [
        stream for stream in info.get("streams", [])
        if not stream.get("disposition", {}).get("attached_pic")
    ]
    video = next((s for s in streams if s["codec_type"] == "video"), None)
    audio = next((s for s in streams if s["codec_type"] == "audio"), None)
    duration = float(info["format"]["duration"])
    if decode:
        ffmpeg("-xerror", "-i", path, "-map", "0:V:0?", "-map", "0:a:0?", "-f", "null", "-")
    return {
        "kind": "video" if video else "audio", "seconds": duration,
        "video": video, "audio": audio,
        "subtitles": [s for s in streams if s["codec_type"] == "subtitle"],
        "decode_checked": decode,
    }


def probe_info(path):
    # Retry a single EOF in a read-only helper, never the caller's edit or publication.
    args = ["-v", "error", "-show_streams", "-show_format", "-of", "json", path]

    def stamp():
        stat = path.stat()
        return (stat.st_dev, stat.st_ino, stat.st_size, stat.st_mtime_ns)

    initial = stamp()
    for attempt in (1, 2):
        result = tool("ffprobe", args)
        raw = result.stdout
        try:
            info = json.loads(raw)
        except json.JSONDecodeError as exc:
            eof = exc.pos >= len(raw.rstrip())
            retry = eof and attempt == 1
            incidents.report("ffprobe", "unexpected_eof" if eof else "invalid_json",
                             "retry" if retry else "stopped", error=exc, attempt=attempt,
                             stdout_chars=len(raw), stderr_chars=len(getattr(result,"stderr","") or ""))
            if not retry:
                raise ValueError(f"Invalid ffprobe JSON at line {exc.lineno}, column {exc.colno}.") from exc
            if stamp() != initial:
                incidents.reject("ffprobe","input_changed","Input changed during probe. Check source.")
            continue
        except (RecursionError, ValueError) as exc:
            incidents.report("ffprobe","invalid_json",attempt=attempt)
            raise ValueError("Invalid ffprobe JSON.") from exc
        if stamp() != initial:
            incidents.reject("ffprobe","input_changed","Input changed during probe. Check source.")
        if (not isinstance(info,dict) or not isinstance(info.get("streams"),list)
                or not isinstance(info.get("format"),dict)
                or any(not isinstance(s,dict) or not isinstance(s.get("disposition",{}),dict)
                       or not isinstance(s.get("codec_type"),str) for s in info["streams"])):
            incidents.reject("ffprobe","invalid_structure","Invalid ffprobe metadata structure.")
        try:
            duration = float(info["format"].get("duration", "nan"))
        except (ValueError, TypeError, OverflowError):
            duration = math.nan
        if not (math.isfinite(duration) and duration > 0 and any(
                s["codec_type"] in ("audio","video") and not s.get("disposition",{}).get("attached_pic")
                for s in info["streams"])):
            incidents.reject("ffprobe","invalid_media","Expected decodable video or audio with a known positive duration.")
        if attempt == 2:
            incidents.report("ffprobe","json_readable","recovered",attempt=attempt,stdout_chars=len(raw))
        return info
