"""Inventory from committed project jobs. Read no external original without an explicit path."""
from collections import defaultdict
from pathlib import Path
import scheduler
import workflow as wf
import library_notes as notes
from library_notes import require
from store import VERSION_ID,check_path,sha256
from integrity import hash_checked
import cue_diff
import source_map as sm

PAGE=32
BUDGET=1024**3


def inventory(project,one=None):
    with wf.connect(project) as db:
        sql="SELECT id,version,digest,work FROM jobs WHERE state IN ('published','conflict')"
        jobs=wf.rows(db,sql+" AND version=?",one) if one else wf.rows(db,sql+" ORDER BY version")
        marks=wf.rows(db,"SELECT DISTINCT m.version,w.id,w.title,m.role FROM marks m JOIN works w ON w.id=m.work")
        works={w["id"]:w["title"] for w in wf.rows(db,"SELECT id,title FROM works")}
    attached=defaultdict(list)
    for mark in marks:
        attached[mark["version"]].append({k:mark[k] for k in ("id","title","role")})
    used=defaultdict(list)
    duplicates=defaultdict(list)
    items={}
    errors=[]
    for job in jobs:
        v=job["version"]
        try:
            require(isinstance(v,str) and VERSION_ID.fullmatch(v),"Invalid version.")
            path=check_path(project.versions/v/"manifest.json")
            require(path.stat().st_size<=4*1024**2 and sha256(path)==job["digest"],"Manifest changed.")
            r=project.explicit(v)
            require(r.get("job_id")==job["id"] and r.get("work_id")==job["work"] and
                    r.get("project_id")==project.project_id and sha256(path)==job["digest"],"Job changed.")
            info=r["verification"]
            video=info.get("video") or info
            name=Path(r["sources"][0]["path"]).name if r["operation"]=="import" else r["operation"]
            duration=sm.millis(info["seconds"]) if info.get("seconds") else None
            file=project.artifact(r)
            require(file.is_file(),"Missing file.")
            row=dict(version=v,digest=job["digest"],name=name,kind=info["kind"],operation=r["operation"],
                     seconds=info.get("seconds"),duration_ms=duration,has_audio=bool(info.get("audio")),
                     width=video.get("width"),height=video.get("height"),bytes=file.stat().st_size,
                     sha256=r["sha256"],works=attached[v],has_srt="captions.srt" in r["sidecars"],
                     inputs=[ref["version"] for ref in r["sources"] if "version" in ref])
            if r["operation"]=="import":
                duplicates[r["sha256"]].append(v)
            for parent in dict.fromkeys(row["inputs"]):
                used[parent].append(dict(version=v,work=works.get(job["work"]),operation=r["operation"]))
            items[v]=(row,r)
        except (KeyError,TypeError,ValueError,OSError,IndexError):
            errors.append(dict(version=v,reason="unavailable_publication"))
    for row,r in items.values():
        row.update(used_by=used[row["version"]],duplicates=[v for v in duplicates.get(r["sha256"],[])
                   if v!=row["version"]] if r["operation"]=="import" else [])
    return items,errors


def selected(project,opts):
    items,errors=inventory(project)
    explicit=opts.version
    if explicit:
        require(len(explicit)<=PAGE and len(set(explicit))==len(explicit) and not opts.offset,
                "Select up to 32 distinct versions without offset.")
        for key in explicit:
            require(key in items,"Unknown or unavailable publication in this project.")
    if opts.work:
        with wf.connect(project) as db:
            wf.get(db,"works",opts.work)
    def include(row):
        return ((not opts.work or any(w["id"]==opts.work for w in row["works"])) and
                (not opts.kind or row["kind"]==opts.kind) and
                (not opts.imports or row["operation"]=="import"))
    keys=[v for v in (explicit or items) if include(items[v][0])]
    require(1<=opts.limit<=PAGE and opts.offset>=0,"Expected a non-negative offset and limit 1..32.")
    end=opts.offset+opts.limit
    require(not explicit or len(keys)<=opts.limit,"Raise the page limit to include all specified versions.")
    scope=dict(project=project.title,total_available=len(items),matching=len(keys),offset=opts.offset,
               next_offset=end if end<len(keys) else None,unavailable=errors,
               scope="Committed snapshots only. Usage and duplicate links use publication metadata.")
    return [items[k] for k in keys[opts.offset:end]],scope


def stamp(path):
    st=check_path(path).stat()
    return (st.st_dev,st.st_ino,st.st_size,st.st_mtime_ns)


def paths(project,record):
    v=record["id"]
    yield check_path(project.versions/v/"manifest.json")
    yield project.artifact(record)
    for file in record["sidecars"]:
        yield project.artifact(record,file)


def verify(project,row,r):
    files=list(paths(project,r))
    stamps={f:stamp(f) for f in files}
    require(sha256(files[0])==row["digest"],"Manifest changed.")
    for f in files[1:]:
        expected=r["sha256"] if f.name==r["artifact"] else r["sidecar_sha256"][f.name]
        if hash_checked(f)!=expected:
            import incidents
            incidents.reject("media" if f.name==r["artifact"] else "attachment","digest_mismatch",
                             "Media or subtitle modified. Do not reuse the analysis.",r["id"])
    def check():
        require(all(stamp(f)==s for f,s in stamps.items()),"File changed during this review.")
    check()
    return check,stamps


def captions(project,r):
    try:
        cues=cue_diff.read(project,r)
    except sm.Unmapped as error:
        return str(error),[]
    if cues is None:
        return "embedded_only",[]
    return ("srt" if cues else "none"),[cue_diff.public(c,i) for i,c in enumerate(cues)]


def describe(project,row,r):
    review=notes.current(project,r,row["digest"])
    cue_state,cues=captions(project,r)
    data=dict(row,revision=review["revision"],revision_number=review["number"],history_protected=review["protected"],
              reviewed_at=review.get("utc"),title=review["title"] or row["name"],notes=review["notes"],
              coverage=notes.coverage(review["notes"],r["verification"]),subtitle_status=cue_state,
              cues=cues,verified=True)
    if data["kind"]!="image":
        trace=sm.Trace(project,r["work_id"],{r["id"]:r})
        try:
            parts=trace.resolve(r)
            data["timeline"]=dict(**sm.summary(parts,row["duration_ms"]),sources=trace.roots)
        except sm.Unmapped as exc:
            data["timeline"]={"reason":str(exc)}
    return data


def related(items):
    index=defaultdict(set)
    for x in items:
        for n in x["notes"]:
            if not n["uncertain"]:
                for t in n["tags"]:
                    index[t].add(x["version"])
    for x in items:
        matches=defaultdict(set)
        for n in x["notes"]:
            if n["uncertain"]:
                continue
            for tag in n["tags"]:
                for other in index[tag]-{x["version"]}:
                    matches[other].add(tag)
        x["related"]=[dict(version=v,shared_tags=sorted(matches[v])) for v in sorted(matches)]
