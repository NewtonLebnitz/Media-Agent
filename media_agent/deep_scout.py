"""Bounded observations for editorial review. No classifier or persistent media cache."""
import base64
import io
import math
from pathlib import Path
import wave
from tempfile import TemporaryDirectory

from audio_video import segment
from scheduler import HOME
from verify import ffmpeg

FPS = 4
W, H = 96, 54


def merged(ranges, low, high):
    intervals = []
    for start, end in ranges:
        if not low <= start < end <= high:
            raise ValueError("Range outside selected window or in reverse order.")
    for a, b in sorted(ranges):
        if intervals and intervals[-1][1] >= a:
            intervals[-1][1] = max(b, intervals[-1][1])
        else:
            intervals.append([a, b])
    return intervals


def periodic_quiet(quiet):
    """Flag regular returns to low level. No inference about musical or editorial intent."""
    runs = []
    first = 0
    for i in range(1, len(quiet)):
        delta = quiet[i][0] - quiet[i-1][0]
        if i == first+1:
            step = delta
        if abs(delta-step) > max(.025, .04*step):
            first, step = i-1, delta
        if i-first >= 4:
            runs.append([first,i])
    if not runs:
        return None
    a,b = max(runs, key=lambda r:r[1]-r[0])
    return dict(start=quiet[a][0], end=quiet[b][1], count=b-a+1,
                period=round((quiet[b][0]-quiet[a][0])/(b-a),4))


def time_budget(report, opts):
    low, high = report["window_seconds"]
    protected = merged(opts.keep, low, high)
    audio = report.get("audio", {})
    quiet = audio.get("quiet_seconds_absolute", [])
    candidates = []
    for a, b in quiet:
        cursor, end = max(low, a)+opts.padding, min(b, high)-opts.padding
        for left, right in protected:
            if left > cursor and cursor < end:
                candidates.append([cursor, min(end, left)])
            cursor = max(cursor, right)
        if end > cursor:
            candidates.append([cursor, end])
    shortest = 1/30 if report["kind"] == "video" else .001
    spans = [[round(a, 6), round(b, 6)] for a, b in candidates if b-a >= shortest]
    protected_time = sum(b-a for a, b in protected)
    saving = sum(b-a for a, b in spans)
    result = dict(protected_seconds=protected, protected_duration=round(protected_time, 6),
                  quiet_candidates_after_protection=spans, estimated_savings=round(saving, 6))
    rhythm = periodic_quiet(quiet)
    if rhythm:
        result.update(regular_quiet=rhythm, review_required=True,
                      caution="Repeated quiet sections may carry rhythm, timing or sync. Listen before treating any estimated saving as removable.")
    if opts.target is not None:
        result.update(target=opts.target, protected_exceeds_target=protected_time > opts.target+1e-6,
                      still_to_find=round(max(0, high-low-saving-opts.target), 6))
        if rhythm:
            result["still_to_find_without_quiet_cuts"] = round(max(0, high-low-opts.target), 6)
    return result


def still(path, rect):
    from PIL import Image, ImageOps, ImageStat
    with Image.open(path) as im:
        rgba = ImageOps.exif_transpose(im).convert("RGBA")
    w, h = rgba.size
    def summarize(x, y, width, height):
        if min(x, y) < 0 or min(width, height) < 1 or x+width > w or y+height > h:
            raise ValueError("Rectangle outside the EXIF-corrected image.")
        part = rgba.crop((x, y, x+width, y+height))
        mask = part.getchannel("A").point(lambda a: 255 if a else 0)
        luma = part.convert("L")
        hist = luma.histogram(mask=mask)
        count = sum(hist)
        result = dict(rect=[x,y,width,height], visible=count)
        if count:
            result.update(mean_luma=round(ImageStat.Stat(luma,mask).mean[0], 2),
                          mean_rgb=[round(v,1) for v in ImageStat.Stat(part,mask).mean[:3]],
                          dark_percent=round(100*sum(hist[:9])/count, 2),
                          light_percent=round(100*sum(hist[247:])/count, 2))
        return result
    nx, ny = min(3,w), min(3,h)
    boxes = [summarize(i*w//nx,j*h//ny,(i+1)*w//nx-i*w//nx,(j+1)*h//ny-j*h//ny)
             for j in range(ny) for i in range(nx)]
    return dict(grid=[nx,ny], regions=boxes, region=summarize(*rect) if rect else None,
                dark_luma_max=8, light_luma_min=247, origin="EXIF corrected top-left")


def wav(path, info, clip, folder):
    audio = folder/"listen.wav"
    ffmpeg("-ss",clip.start,"-t",clip.seconds,"-i",path,"-map",f'0:{info["audio"]["index"]}',
           "-vn","-ac",1,"-ar",16000,"-c:a","pcm_s16le",audio)
    return audio


def energy(path, info, clip, folder):
    import numpy as np
    levels = []
    with wave.open(str(wav(path,info,clip,folder)), "rb") as track:
        rate = track.getframerate()
        while block := track.readframes(rate//2):
            x = np.frombuffer(block, dtype="<i2").astype("float32") / 32768
            levels.append(round(10*math.log10(max(1e-10,float((x*x).mean()))),1))
    return dict(start_seconds=clip.start, step_seconds=.5, mono_rms_dbfs=levels, floor_dbfs=-100)


def video_sample(path, start, length, output, *options):
    """Some AVI indexes mark predicted frames as seekable. Retry short reads from zero."""
    def decode(prefix, dest):
        result=ffmpeg(*prefix,"-map","0:V:0","-an",*options,dest,loglevel="warning")
        return not any(marker in result.stderr.lower() for marker in
                       ("first frame is no keyframe","missing reference picture","could not find ref with poc"))
    prefix=["-ss",start]
    if length is not None:
        prefix.extend(["-t",length])
    if decode([*prefix,"-i",path],output):
        return output
    if not 0<start<=90:
        raise ValueError("Unsafe video seek. Review a short sequential excerpt with a valid keyframe.")
    retry=output.with_name("linear-"+output.name)
    if not decode(["-i",path,*prefix],retry):
        raise ValueError("Missing reference frame on sequential decode.")
    return retry


def picture_changes(path, clip, folder):
    import numpy as np
    # At most 360 tiny frames for a 90s window. Sampling times are approximate, not cut points.
    raw = video_sample(path,clip.start,clip.seconds,folder/"scan.rgb",
           "-vf",f"fps={FPS}:start_time=0:eof_action=pass,scale={W}:{H}:flags=area,format=rgb24",
             "-frames:v", math.ceil(clip.seconds*FPS), "-f","rawvideo")
    scores = []
    previous = None
    count = 0
    with raw.open("rb") as stream:
        while block := stream.read(3*W*H):
            if len(block) != 3*W*H:
                raise ValueError("Incomplete RGB sample.")
            current = np.frombuffer(block,dtype="uint8").astype("int16")
            if previous is not None:
                scores.append((round(clip.start+count/FPS,6),round(float(np.abs(current-previous).mean()),2)))
            previous = current
            count += 1
    return count, scores


def select_times(clip, profile, scores, quiet):
    # A baseline across time prevents a busy scene from consuming the entire review budget.
    anchors = []
    limit = {"interview":10, "sequence":16, "demo":13}[profile]
    def add(t, reason, spacing=.38):
        if (len(anchors)<limit and clip.start<=t<clip.end and
                all(abs(t-k["seconds"])>=spacing for k in anchors)):
            anchors.append(dict(seconds=round(t,6), reason=reason))
    for fraction in (.04, .5, .94, .25, .75):
        add(clip.start+fraction*clip.seconds,"timeline")
    def by_speech():
        n=0
        for a,b in sorted(quiet,key=lambda item:item[0]-item[1]):
            if a<=clip.start+.01 or b>=clip.end-.01:
                continue
            add(a-.2, "before_quiet")
            add(b+.2, "after_quiet")
            n+=1
            if n>=2:
                break
    threshold = 4 if profile=="demo" else 9
    if profile=="interview":
        for t, delta in sorted(scores,key=lambda p:-p[1]):
            if delta<threshold or len(anchors)>=8:
                break
            add(t+.15,"visual_change",.65)
        by_speech()
    for t, delta in sorted(scores,key=lambda p:-p[1]):
        if delta<threshold:
            break
        add(t+.15,"visual_change")
        if profile!="interview":
            add(t-.35,"before_change")
    if profile!="interview":
        by_speech()
    if len(anchors)<limit:
        gap={"interview":12,"demo":6,"sequence":8}[profile]
        for i in range(1,math.ceil(clip.seconds/gap)):
            add(clip.start+i*gap,"timeline",gap/3)
    return sorted(anchors,key=lambda k:k["seconds"])


def extend(path,info,report,opts):
    if report["kind"]=="image":
        if opts.keep or opts.profile:
            raise ValueError("No timed options for images.")
        return {"image_detail":still(path,opts.rect)}
    if opts.rect:
        raise ValueError("A region requires an image.")
    clip=segment(path,info,*report["window_seconds"])
    profile=opts.profile or ("interview" if info.get("audio") else "sequence")
    result=dict(profile=profile, timing=time_budget(report,opts),
                personal_review_claimed=False)
    with TemporaryDirectory(prefix="inspect-",dir=HOME) as tmp:
        folder=Path(tmp)
        if info.get("audio"):
            result["energy"]=energy(path,info,clip,folder)
        if info.get("video"):
            count,scores=picture_changes(path,clip,folder)
            quiet=report.get("audio",{}).get("quiet_seconds_absolute",[])
            points=select_times(clip,profile,scores,quiet)
            result["visual"]=dict(samples=count, sample_hz=FPS, approximate=True, suggested_frames=points,
                largest_changes=[{"seconds":t,"mean_absolute_rgb_delta":score}
                                 for t,score in sorted(scores,key=lambda p:-p[1])[:10] if score>=4])
    return result


def audition(path,info,report,opts,folder):
    """Audition existing audio in request order. Report actual joins, never publish a timeline."""
    if (not info.get("audio") or not 2<=len(opts.span)<=6 or opts.start
            or opts.end is not None or opts.at):
        raise ValueError("Use 2 to 6 --span ranges with audio and no other time selections.")
    clips=[segment(path,info,a,b) for a,b in opts.span]
    if sum(c.seconds for c in clips)>15.000001:
        raise ValueError("Listen in windows of at most 15 seconds.")
    buf=io.BytesIO()
    positions=[]
    frames=0
    with wave.open(buf,"wb") as dst:
        dst.setparams((1,2,16000,0,"NONE","not compressed"))
        for i,c in enumerate(clips):
            part=folder/str(i)
            part.mkdir()
            with wave.open(str(wav(path,info,c,part)),"rb") as src:
                raw=src.readframes(240001)
            if not raw or frames+len(raw)//2>240000:
                raise ValueError("Empty or oversized audio interval. Check source coverage.")
            positions.append(dict(source=[c.start,c.end],offset=frames/16000,
                                  decoded_seconds=len(raw)/32000))
            dst.writeframesraw(raw)
            frames+=len(raw)//2
    return {**report,"segments":positions,"decoded_seconds":frames/16000,
            "mime":"audio/wav","data":base64.b64encode(buf.getvalue()).decode("ascii")}


def read_sample(path,info,report,opts):
    """Return small existing-media excerpts on stdout only. Consumers must actually inspect them."""
    if opts.deep or opts.keep or opts.profile or opts.rect or opts.target is not None:
        raise ValueError("Read samples separately from measurements.")
    with TemporaryDirectory(prefix="inspect-",dir=HOME) as tmp:
        folder=Path(tmp)
        if opts.read=="joins":
            return audition(path,info,report,opts,folder)
        if opts.read=="audio":
            if not info.get("audio") or opts.at or opts.end is None:
                raise ValueError("Audio needs an audio track and explicit --end, without --at.")
            clip=segment(path,info,opts.start,opts.end)
            if clip.seconds>15.000001:
                raise ValueError("Listen in windows of at most 15 seconds.")
            out=wav(path,info,clip,folder)
            with wave.open(str(out),"rb") as stream:
                duration=stream.getnframes()/stream.getframerate()
            if not duration:
                raise ValueError("No samples in this audio interval.")
            return {**report,"window_seconds":[clip.start,clip.end],"decoded_seconds":duration,
                    "mime":"audio/wav","data":base64.b64encode(out.read_bytes()).decode("ascii")}
        if not info.get("video") or not opts.at or not 1<=len(opts.at)<=6 or opts.start or opts.end is not None:
            raise ValueError("Read 1 to 6 video frames at explicit --at times only.")
        if any(not 0<=t<info["seconds"] for t in opts.at):
            raise ValueError("Frame outside video.")
        data=[]
        for i,t in enumerate(opts.at):
            out=video_sample(path,t,None,folder/f"at{i}.jpg","-frames:v",1,
                   "-vf","scale=w='min(640,iw)':h='min(640,ih)':force_original_aspect_ratio=decrease",
                   "-q:v",3,"-update",1)
            payload=base64.b64encode(out.read_bytes()).decode("ascii") if out.is_file() else None
            data.append(dict(seek_seconds=t,data=payload,sequential_retry=out.name.startswith("linear-")))
        return {**report, "mime":"image/jpeg","frames":data}
