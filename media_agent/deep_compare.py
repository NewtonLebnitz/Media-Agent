"""Explicit, per-work analysis. Never move a branch or keep a media index."""
from contextlib import contextmanager
import math
import budget
import scheduler
import cue_diff
import signal_diff
import source_map as sm


@contextmanager
def slot(project,opts,rows):
    from edition_report import entry
    plan=budget.estimate(entry(project,r)["verification"] for r in rows)
    with scheduler.admitted(project,opts,plan):
        yield


def unavailable(reason):
    return {"status":"unavailable","reason":str(reason)}


def compare(project,opts,a,b):
    start=0 if opts.start is None else opts.start
    length=90 if opts.seconds is None else opts.seconds
    if not math.isfinite(start) or not 0<=start<=10**9 or not .001<=length<=90:
        raise ValueError("Use a non-negative start and 0.001 to 90 seconds.")
    trace=sm.Trace(project,opts.work,{r["id"]:r for r in (a,b)})
    result=dict(before=a["id"],after=b["id"],sources=trace.roots)
    kinds={r["verification"]["kind"] for r in (a,b)}
    if "image" in kinds:
        if opts.start is not None or opts.seconds is not None:
            raise ValueError("Audio windows are only available for time-based media.")
        try:
            if len(kinds)>1:
                raise sm.Unmapped("different_media_types")
            detail=signal_diff.image_pair(project,trace,a,b)
            if opts.action!="view":
                for key in ("left","right","heat"):
                    del detail[key]
            result["image"]={"status":"measured",**detail}
        except sm.Unmapped as error:
            result["image"]=unavailable(error)
        return result
    try:
        x,y=trace.resolve(a),trace.resolve(b)
        result["timeline"]=dict(status="mapped",rows=sm.align(x,y),
                                a=sm.summary(x,sm.millis(a["verification"]["seconds"])),
                                b=sm.summary(y,sm.millis(b["verification"]["seconds"])))
    except sm.Unmapped as error:
        result["timeline"]=unavailable(error)
        result["subtitles"]=unavailable("unmapped_timeline")
    else:
        try:
            result["subtitles"]=cue_diff.compare(cue_diff.read(project,a),cue_diff.read(project,b),x,y)
        except sm.Unmapped as error:
            result["subtitles"]=unavailable(error)
    if any(r["verification"].get("video") and r["verification"].get("audio") for r in (a,b)):
        sound=sm.Trace(project,opts.work,trace.checked,sound=True)
        try:
            result["sound_map"]={k:sm.summary(sound.resolve(r),sm.millis(r["verification"]["seconds"]))
                                 for k,r in (("a",a),("b",b))}
        except sm.Unmapped as error:
            result["sound_map"]=unavailable(error)
    result["audio"]=signal_diff.audio_pair(project,a,b,start,length)
    return result


def locate_revision(project,opts):
    from edition_report import snapshot,entry
    data=snapshot(project,opts.work)
    row=next((r for r in data["history"] if r["id"]==opts.revision),None)
    if row is None:
        raise ValueError("Unknown revision in this work.")
    if (opts.source is None)!=(opts.source_at is None):
        raise ValueError("Use --source IMPORT_VERSION and --source-at SECONDS together.")
    if opts.query is not None and not opts.query.strip():
        raise ValueError("Provide a nonempty subtitle fragment.")
    with slot(project,opts,[row]):
        record=entry(project,row,full=True)
        trace=sm.Trace(project,opts.work,{record["id"]:record},sound=opts.track=="audio")
        if trace.sound and not record["verification"].get("audio"):
            raise ValueError("This revision has no audio.")
        result=dict(work=opts.work,revision=row["id"],version=row["version"],sources=trace.roots)
        try:
            if record["verification"]["kind"]=="image":
                if any(v is not None for v in (opts.query,opts.at,opts.source)):
                    raise ValueError("Images have no time axis.")
                return dict(result,status="mapped",frame=trace.frame(record))
            parts=trace.resolve(record)
            duration=sm.millis(record["verification"]["seconds"])
            result.update(status="mapped",track="audio" if trace.sound or not record["verification"].get("video") else "video",**sm.summary(parts,duration))
            if opts.source is not None:
                if not math.isfinite(opts.source_at) or opts.source_at<0:
                    raise ValueError("Invalid source time.")
                at=sm.millis(opts.source_at)
                asset=next((k for k,v in trace.roots.items() if opts.source in v),None)
                if asset is None:
                    raise ValueError("Source is not an import of this revision.")
                result["placements_ms"]=[p.at+at-p.src for p in parts if p.asset==asset and p.src<=at<p.end]
                return result
            if opts.at is not None:
                if not math.isfinite(opts.at) or opts.at<0:
                    raise ValueError("Invalid revision time.")
                at=sm.millis(opts.at)
                if at>=duration:
                    raise ValueError("Time lies outside the selected revision.")
                result["at_ms"]=at
                result["matches"]=sm.locate(parts,at)
            try:
                items=cue_diff.read(project,record)
            except sm.Unmapped as error:
                result["subtitles"]=unavailable(error)
                return result
            if items is None:
                result["subtitles"]={"status":"embedded_only"}
                return result
            hits=[]
            for i,cue in enumerate(items):
                start,end,text=cue
                if opts.at is not None and not start<=at<end:
                    continue
                if opts.query is not None and opts.query.strip().casefold() not in text.casefold():
                    continue
                ranges=[p.public() for p in sm.cut(parts,start,end,start)]
                hits.append({**cue_diff.public(cue,i),"source_ranges":ranges,
                             "uncovered_ms":end-start-sum(p["at_ms"][1]-p["at_ms"][0] for p in ranges)})
            result["subtitles"]=dict(status="srt" if items else "no_srt",hits=hits)
            return result
        except sm.Unmapped as error:
            return dict(result,**unavailable(error))
