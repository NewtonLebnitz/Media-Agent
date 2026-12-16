"""Source coordinates from verified Media Agent edits. All times are integer ms, half-open."""
from collections import defaultdict
from dataclasses import dataclass
import math
from store import check_path, sha256
import workflow
import scheduler

MAX_PARTS = 512
MAX_VERSIONS = 256


class Unmapped(ValueError):
    """A missing relation is not evidence of a deletion."""


@dataclass(frozen=True)
class Part:
    asset: str
    src: int
    end: int
    at: int

    @property
    def stop(self):
        return self.at + self.end - self.src

    def project(self, start, end):
        return [self.at + start - self.src, self.at + end - self.src]

    def public(self):
        return dict(source=self.asset, source_ms=[self.src,self.end], at_ms=[self.at,self.stop])


def millis(seconds):
    if not isinstance(seconds,(int,float)) or not math.isfinite(seconds) or not 0<=seconds<=10**9:
        raise Unmapped("invalid_time")
    return round(1000*seconds)


def cut(parts, start, stop, at):
    for p in parts:
        a,b = max(start,p.at),min(stop,p.stop)
        if b>a:
            yield Part(p.asset,p.src+a-p.at,p.src+b-p.at,at+a-start)


class Trace:
    """Use immutable job digests, not the editable titles, order of files or chat notes."""
    def __init__(self, project, work, records, *, sound=False):
        self.sound=sound
        self.project,self.work=project,work
        self.checked=dict(records)
        self.cache={}
        self.roots={}
        self.edges=0
        self.visiting=set()

    def parent(self, source):
        self.edges+=1
        if self.edges>2048:
            raise Unmapped("reference_limit")
        key=source.get("version")
        if not key:
            raise Unmapped("missing_reference")
        if key not in self.checked:
            if len(self.checked)>=MAX_VERSIONS:
                raise Unmapped("version_limit")
            scheduler.tick("checking_sources")
            try:
                data=self.project.explicit(key)
                with workflow.connect(self.project) as db:
                    workflow.belongs(db,data,self.work)
                    if not data.get("job_id"):
                        raise Unmapped("unverified_legacy_input")
                    job=workflow.get(db,"jobs",data["job_id"])
                    if job["version"]!=key or job["state"] not in ("published","conflict"):
                        raise Unmapped("unknown_publication")
                path=check_path(self.project.versions/key/"manifest.json")
                if sha256(path)!=job["digest"]:
                    raise Unmapped("manifest_mismatch")
            except Unmapped:
                raise
            except (OSError,ValueError,KeyError,TypeError) as exc:
                raise Unmapped("missing_or_untrusted_history") from exc
            self.checked[key]=data
        data=self.checked[key]
        if data["sha256"]!=source.get("sha256"):
            raise Unmapped("source_hash_mismatch")
        return data

    def remember(self, record):
        digest=record["sha256"]
        ids=self.roots.setdefault(digest,[])
        if record["id"] not in ids:
            ids.append(record["id"])
        return digest

    def resolve(self, record):
        key=record["id"]
        if key in self.cache:
            return self.cache[key]
        if key in self.visiting or len(self.visiting)>=64:
            raise Unmapped("cycle_or_depth_limit")
        self.visiting.add(key)
        try:
            parts=list(self.build(record))
            if len(parts)>MAX_PARTS:
                raise Unmapped("segment_limit")
            if not parts and not self.sound:
                raise Unmapped("empty_timeline")
            self.cache[key]=parts
            return parts
        finally:
            self.visiting.remove(key)

    def build(self, record):
        op=record["operation"]
        info=record["verification"]
        duration=millis(info["seconds"])
        refs=record["sources"]
        if self.sound and not info.get("audio"):
            return
        if op=="import":
            yield Part(self.remember(record),0,duration,0)
            return
        if op in ("captions","rollback") and len(refs)==1:
            src=self.parent(refs[0])
            yield from cut(self.resolve(src),0,duration,0)
            return
        if op not in ("trim","concat","gain","grade","remove-pauses","transcode"):
            raise Unmapped("unknown_operation")
        ranges=record["details"].get("ranges_seconds")
        if not ranges or len(ranges)>MAX_PARTS:
            raise Unmapped("missing_or_large_ranges")
        if op=="remove-pauses" and len(refs)==1:
            refs=refs*len(ranges)
        if len(refs)!=len(ranges):
            raise Unmapped("source_count_mismatch")
        # audio_video.render rounds cumulative output boundaries on a 30 fps grid.
        # Keep missing/padded fractions separate rather than inventing source coverage.
        elapsed=0.
        at=0
        count=0
        for ref,span in zip(refs,ranges):
            parent=self.parent(ref)
            x,y=span
            start,end=millis(x),millis(y)
            if end<=start or end>millis(parent["verification"]["seconds"])+1:
                raise Unmapped("invalid_range")
            elapsed+=y-x
            boundary=round(1000*round(elapsed*30)/30) if info.get("video") and not self.sound else millis(elapsed)
            until=min(end,start+min(duration,boundary)-at)
            for chunk in cut(self.resolve(parent),start,until,at):
                count+=1
                if count>MAX_PARTS:
                    raise Unmapped("segment_limit")
                yield chunk
            at=boundary
        if abs(duration-at)>max(90,len(ranges)*34):
            raise Unmapped("duration_mismatch")

    def frame(self, record):
        x=y=0
        width,height=(record["verification"][k] for k in ("width","height"))
        seen=set()
        while True:
            if record["id"] in seen or len(seen)>=64:
                raise Unmapped("cycle_or_depth_limit")
            seen.add(record["id"])
            op=record["operation"]
            if op=="import":
                return dict(source=self.remember(record), box=[x,y,x+width,y+height])
            if op not in ("rollback","crop","region","color","text","sharpen","cutout") or len(record["sources"])!=1:
                raise Unmapped("unsupported_geometry")
            parent=self.parent(record["sources"][0])
            a,b=[record["verification"][k] for k in ("width","height")]
            w,h=[parent["verification"][k] for k in ("width","height")]
            if op=="crop":
                left,top,cw,ch=record["parameters"]["rect"]
                if (cw,ch)!=(a,b) or min(left,top)<0 or left+a>w or top+b>h:
                    raise Unmapped("invalid_crop")
                x+=left
                y+=top
            elif (a,b)!=(w,h):
                raise Unmapped("size_changed")
            record=parent


def align(left, right):
    """Partition at all source edges. Never arbitrarily pair repeated occurrences."""
    grouped=defaultdict(lambda:[[],[]])
    for side,parts in enumerate((left,right)):
        for p in parts:
            grouped[p.asset][side].append(p)
    out=[]
    total=0
    for asset,groups in grouped.items():
        bounds=sorted({t for parts in groups for p in parts for t in (p.src,p.end)})
        for start,end in zip(bounds,bounds[1:]):
            hits=[[p.project(start,end) for p in parts if p.src<=start and end<=p.end] for parts in groups]
            a,b=hits
            if not a and not b:
                continue
            total+=len(a)+len(b)
            if total>4096:
                raise Unmapped("too_many_overlaps")
            if not a or not b:
                kind="added" if b else "removed"
            elif len(a)!=1 or len(b)!=1:
                kind="ambiguous"
            else:
                kind="kept" if a==b else "shifted"
            out.append(dict(source=asset,source_ms=[start,end],a=a,b=b,kind=kind))
    both=sorted((r for r in out if r["kind"] in ("kept","shifted")),key=lambda r:r["a"][0][0])
    # Detect participation in a source-order inversion without claiming who moved it.
    for direction in (1,-1):
        maximum=-math.inf
        for r in both[::direction]:
            position=direction*r["b"][0][0]
            if position<maximum:
                r["kind"]="reordered"
            maximum=max(position,maximum)
    return sorted(out,key=lambda r:(r["b"] or r["a"])[0][0])


def locate(parts, at):
    return [dict(source=p.asset,source_ms=p.src+at-p.at,range_ms=[p.at,p.stop])
            for p in parts if p.at<=at<p.stop]


def joints(parts):
    return [q.at for p,q in zip(parts,parts[1:]) if p.asset!=q.asset or p.end!=q.src or p.stop!=q.at]


def summary(parts, duration):
    return dict(parts=[p.public() for p in parts],joints_ms=joints(parts),
                uncovered_ms=duration-sum(p.end-p.src for p in parts))
