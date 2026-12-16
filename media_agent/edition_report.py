"""Read-only per-work timeline. A matching render does not prove the edit plans match."""
from collections import defaultdict

from editions import require_v2, summary
import workflow as wf
from store import check_path, sha256


def snapshot(project, work):
    with wf.connect(project) as db:
        require_v2(db)
        item = wf.get(db,"works",work)
        history = wf.rows(db,"SELECT * FROM revisions WHERE work=? ORDER BY seq",work)
        notes = defaultdict(list)
        for row in wf.rows(db, """SELECT n.* FROM edit_notes n JOIN revisions r ON r.id=n.revision
                               WHERE r.work=? ORDER BY n.seq""",work):
            notes[row["revision"]].append(row)
        marks = wf.rows(db,"SELECT * FROM marks WHERE work=? ORDER BY seq",work)
        for row in history:
            row["notes"] = notes[row["id"]]
        return {"work":item,**summary(db,project,work),"history":history,"marks":marks}


def entry(project, row, *, full=False):
    version = row["version"]
    data = wf.validate(project,version) if full else project.explicit(version)
    if sha256(check_path(project.versions/version/"manifest.json")) != row["digest"]:
        raise ValueError("Revision manifest changed.")
    if data["operation"]!="import" and data.get("work_id") not in (row["work"],None):
        raise ValueError("Unexpected work identity.")
    if row["job"] and data.get("job_id")!=row["job"]:
        raise ValueError("Unexpected job identity.")
    return data


def describe(record):
    info = record["verification"]
    video = info.get("video") or {}
    params = {k:v for k,v in record["parameters"].items() if k not in ("srt","font")}
    return dict(operation=record["operation"],media_hash=record["sha256"],
                attachments=record["sidecar_sha256"],parameters=params,
                sources=[s["version"] for s in record["sources"] if "version" in s],
                media_type=info["kind"],width=info.get("width",video.get("width")),
                height=info.get("height",video.get("height")),seconds=info.get("seconds"),
                ranges=record["details"].get("ranges_seconds"),cues=record["details"].get("cue_count"))


def dependencies(project, item, record):
    # Check only direct, known inputs. Never open an arbitrary external path named by a manifest.
    incomplete = []
    for ref in record["sources"]:
        if "version" not in ref:
            continue
        try:
            original = project.explicit(ref["version"])
            if original["sha256"]!=ref.get("sha256") or not project.artifact(original).is_file():
                incomplete.append(ref["version"])
        except (ValueError,OSError):
            incomplete.append(ref["version"])
    if incomplete:
        return {"status":"missing", "sources":incomplete}
    if record["operation"]=="import":
        return {"status":"snapshot"}
    if record["operation"]=="text":
        return {"status":"font_required"}
    if item["kind"]=="anchor":
        return {"status":"older_history_unknown"}
    return {"status":"direct_inputs_present_replay_unverified"}


def compare(data, records, before, after):
    index = {i["id"]:i for i in data["history"]}
    def chain(key):
        seen = set()
        while key:
            if key in seen or key not in index:
                raise ValueError("Broken revision chain.")
            seen.add(key)
            yield key
            key = index[key]["parent"]
    left = set(chain(before))
    right = list(chain(after))
    a,b = (describe(records[index[k]["version"]]) for k in (before,after))
    return {"ancestor":next((k for k in right if k in left),None),
            "changes":{k:[a[k],b[k]] for k in a if a[k]!=b[k]},
            "same_media_bytes":a["media_hash"]==b["media_hash"],
            "same_attachments":a["attachments"]==b["attachments"],
            "different_manifest":index[before]["digest"]!=index[after]["digest"],
            "scope":"Published outputs and last operations. Playback, intent and editability require review."}


def inspect(project, opts):
    data = snapshot(project,opts.work)
    if opts.action=="log":
        if not opts.details:
            data["history"] = [r for r in data["history"] if r["kind"]!="step"]
        return data
    if opts.before==opts.after:
        raise ValueError("Select two distinct creative revisions.")
    index = {i["id"]:i for i in data["history"]}
    if not {opts.before,opts.after}.issubset(index):
        raise ValueError("Unknown revision in this work.")
    from contextlib import nullcontext
    import deep_compare
    if not opts.deep and (opts.start is not None or opts.seconds is not None):
        raise ValueError("Audio window options require --deep.")
    records = {}
    pair=[index[k] for k in (opts.before,opts.after)]
    with deep_compare.slot(project,opts,pair) if opts.deep else nullcontext():
        for row in pair:
            record = entry(project,row,full=True)
            records[row["version"]] = record
            row["dependencies"] = dependencies(project,row,record)
            row["verified"] = True
        result = compare(data,records,opts.before,opts.after)
        if opts.deep:
            result["deep"]=data["deep"]=deep_compare.compare(project,opts,*(records[r["version"]] for r in pair))
    if opts.action=="compare":
        for key in (opts.before,opts.after):
            index[key]["summary"] = describe(records[index[key]["version"]])
        return dict(work=opts.work,before=index[opts.before],after=index[opts.after],**result)
    from preview import serve
    for row in data["history"]:
        if row["version"] in records:
            continue
        try:
            record = entry(project,row)
            if not all(project.artifact(record,n).is_file() for n in (record["artifact"],*record["sidecars"])):
                raise ValueError("Missing artifact")
            row["dependencies"] = dependencies(project,row,record)
            records[row["version"]] = record
        except (ValueError,OSError,KeyError,TypeError):
            row["unavailable"]=True
    # Bounded text for the checked pair, including players that hide a soft track.
    for key in (opts.before,opts.after):
        item = index[key]
        record = records[item["version"]]
        if "captions.srt" in record["sidecars"]:
            file = project.artifact(record,"captions.srt")
            if file.stat().st_size <= 65536 and sha256(file)==record["sidecar_sha256"]["captions.srt"]:
                item["captions"] = file.read_text("utf-8-sig")
    serve(project,records[index[opts.after]["version"]],records[index[opts.before]["version"]],
          opts.port,editions=data,allowed=[records[r["version"]] for r in data["history"]
                                           if r["version"] in records])
