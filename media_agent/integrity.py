"""Check one explicit publication or interrupted job. No repair or selection changes."""
import hashlib
import time
import budget
import editions
import incidents
import publication
import recovery
import scheduler
import workflow as wf
from store import check_path, sha256, VERSION_ID

MAX_VERSIONS = 64


def hash_checked(path):
    """Let a foreground diagnostic yield to cancellation, even on one large source."""
    digest = hashlib.sha256()
    def stamp():
        info = path.stat()
        return info.st_dev,info.st_ino,info.st_size,info.st_mtime_ns
    before = stamp()
    next_check = 0
    with path.open("rb") as f:
        while True:
            if time.monotonic() >= next_check:
                scheduler.tick("checking_files")
                next_check = time.monotonic()+.4
            part = f.read(4*1024*1024)
            if not part:
                break
            digest.update(part)
    if stamp()!=before:
        incidents.reject("media","changed_during_check","File changed during verification.")
    return digest.hexdigest()


def journal(db, version):
    if not isinstance(version,str) or not VERSION_ID.fullmatch(version):
        raise ValueError("Specify an explicit version ID from this project.")
    rows = wf.rows(db,"SELECT * FROM jobs WHERE version=?",version)
    if len(rows)!=1:
        raise ValueError("No unique publication journal in this project. Preserve legacy files.")
    return rows[0]


def snapshot(project, opts):
    with wf.connect(project) as db:
        job = wf.get(db,"jobs",opts.job) if opts.job else journal(db,opts.version)
        incidents.phase("check_journal",job["id"])
        work,task,editorial = None,None,None
        def invalid():
            incidents.reject("journal","inconsistent_state","Publication history inconsistent. Preserve files.",job["version"])
        published = job["state"] in ("published","conflict")
        if job["work"]:
            item = wf.get(db,"works",job["work"])
            work = {k:item[k] for k in ("id","rev","working","approved")}
            if published and not wf.rows(db,"SELECT 1 FROM marks WHERE work=? AND version=? LIMIT 1",
                                         job["work"],job["version"]):
                invalid()
        if job["task"]:
            item = wf.get(db,"tasks",job["task"])
            task = {k:item[k] for k in ("id","seq","state","version")}
            step = wf.rows(db,"SELECT state FROM steps WHERE task=? AND seq=?",item["id"],job["step_seq"])
            if (item["work"]!=job["work"] or job["step_seq"] is None or item["seq"]<job["step_seq"]
                    or not step or step[0]["state"]!="active"):
                invalid()
            task["at_submission"] = job["step_seq"]
        request = editions.request(db,job)
        if request:
            branch = editions.branch(db,job["work"],request["branch"])
            revision = wf.rows(db,"SELECT id,version,digest,work,parent,kind FROM revisions WHERE job=?",job["id"])
            if bool(revision)!=published or request["work"]!=job["work"]:
                invalid()
            if revision:
                r = revision[0]
                kind = "conflict" if job["state"]=="conflict" else request["kind"]
                if (r["version"],r["digest"],r["work"],r["parent"],r["kind"])!=(
                        job["version"],job["digest"],job["work"],request["head"],kind):
                    invalid()
            editorial = dict(branch=branch["id"],head=branch["head"],epoch=branch["epoch"],
                             revision=revision[0]["id"] if revision else None)
        stale = None
        if job["state"]=="ready":
            stale = publication.conflict(db,job) or editions.changed(db,job,request)
        return job,dict(work=work,task=task,editorial=editorial,conflict_if_finished=stale)


def verify_published(project, job):
    key = job["version"]
    if job["state"] not in ("published","conflict"):
        incidents.reject("journal","unpublished_input","Unrecorded input. Inspect recovery first.",key)
    manifest = check_path(project.versions/key/"manifest.json")
    if sha256(manifest)!=job["digest"]:
        incidents.reject("manifest","digest_mismatch","Publication manifest changed.",key)
    record = project.explicit(key)
    if sha256(manifest)!=job["digest"]:
        incidents.reject("manifest","digest_mismatch","Publication manifest changed.",key)
    for name in [record["artifact"],*record["sidecars"]]:
        main = name==record["artifact"]
        expected = record["sha256"] if main else record["sidecar_sha256"].get(name)
        if hash_checked(project.artifact(record,name))!=expected:
            incidents.reject("media" if main else "attachment","digest_mismatch",
                             "Media or subtitle modified outside the agent.",key)
    return record


def verify_tree(project, job, candidate, lineage):
    checked = {}
    visiting = set()
    files = 0

    def visit(entry, supplied=None):
        nonlocal files
        key = entry["version"]
        if key in checked:
            return checked[key]
        if key in visiting or len(visiting)+len(checked)>=MAX_VERSIONS:
            raise ValueError("Source cycle or limit of 64 versions reached. Check a smaller chain.")
        visiting.add(key)
        record = supplied if supplied is not None else verify_published(project,entry)
        if (record["id"]!=key or record.get("job_id")!=entry["id"] or record.get("work_id")!=entry["work"]
                or record.get("task_id")!=entry["task"] or record.get("project_id")!=project.project_id
                or record.get("operation")!=entry["operation"]):
            incidents.reject("manifest","identity_mismatch","Publication identity mismatch.",key)
        files += 1+len(record["sidecars"])
        if record["operation"]=="import":
            if len(record["sources"])!=1 or record["sources"][0].get("sha256")!=record["sha256"]:
                incidents.reject("manifest","import_hash_mismatch","Imported snapshot hash mismatch.",key)
        elif lineage:
            for source in record["sources"]:
                if "version" not in source:
                    raise ValueError("Unverified input reference. Preserve this history.")
                with wf.connect(project) as db:
                    parent = journal(db,source["version"])
                if source.get("sha256")!=visit(parent):
                    incidents.reject("manifest","source_mismatch","Source reference changed.",key)
        visiting.remove(key)
        checked[key] = record["sha256"]
        return checked[key]
    visit(job,candidate)
    return dict(versions=len(checked),media_and_attachments=files,scope="lineage" if lineage else "selected")


def check(project, opts):
    with scheduler.admitted(project,opts,budget.estimate()):
        job,context = snapshot(project,opts)
        state = job["state"]
        report = dict(job=job["id"],state=state,version=job["version"],**context)
        candidate = None
        if state in ("running","ready"):
            owner = recovery.process_state(job["pid"])
            if owner!="gone":
                return dict(report,status="active_or_unknown",verified=False)
            if state=="running":
                return dict(report,status="interrupted_incomplete",verified=False)
            candidate,stage,dest,folder,_ = recovery.verified_candidate(project,job,hash_checked)
            report["location"] = "staged" if folder==stage else "published_unrecorded"
        elif state not in ("published","conflict"):
            return dict(report,status="no_confirmed_output",verified=False)
        incidents.phase("check_files")
        counts = verify_tree(project,job,candidate,opts.lineage)
        if (job,context)!=snapshot(project,opts):
            incidents.reject("journal","changed_during_check","State changed. Inspect again.",job["version"])
        return dict(report,**counts,status="pending_review" if candidate else "verified",
                    verified=True,decoded=False)
