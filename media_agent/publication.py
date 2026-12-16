"""A short-lived publication journal. Long builds and checksum reads run outside transactions."""
import hashlib
import json
import os
import re
from contextlib import contextmanager
from uuid import uuid4

import editions
from registry import now
from store import check_path, sha256
from workflow import belongs, check_rev, connect, get, mark, rows, validate


def directory_key(folder):
    stat = folder.stat()
    return f"{stat.st_dev}-{stat.st_ino}-{getattr(stat, 'st_birthtime_ns', 0)}"


def reserve(project, operation, sources, params, stage, scratch):
    opts = project.job_options
    key, rev, task = opts.get("work"), opts.get("rev"), opts.get("task")
    ticket = opts.get("ticket")
    if ticket is not None and not re.fullmatch(r"[A-Za-z0-9_-]{1,90}", ticket):
        raise ValueError("Invalid request ticket.")
    role = "source" if operation == "import" else opts.get("role", "trial")
    # A retry of rollback must not acquire a new signature if the selection has since advanced.
    settings = {"restore": params["restore"]} if operation == "rollback" else params
    request = [operation, sources, settings, key, rev, task, opts.get("step_seq"), role]
    branch_args = {k:opts[k] for k in editions.OPTIONS if opts.get(k) is not None and opts[k] is not False}
    if branch_args:
        request.append(branch_args)
    signature = hashlib.sha256(json.dumps(request, sort_keys=True).encode()).hexdigest()
    with connect(project, True) as db:
        hit = db.execute("SELECT * FROM jobs WHERE ticket=?", (ticket,)).fetchone()
        if hit:
            if hit["signature"] != signature:
                raise ValueError("Ticket already used for different inputs or settings.")
            if hit["state"] not in ("published", "conflict"):
                raise ValueError(f"Ticket already used. Check recover inspect for {hit['id']} before retrying.")
            return dict(hit)
        if key is not None:
            work = get(db, "works", key)
            check_rev(work, rev)
        elif db.execute("SELECT 1 FROM works LIMIT 1").fetchone() or rev is not None:
            raise ValueError("Specify --work ID and --rev for this project's edits.")
        for source in sources:
            if "version" in source:
                version = source["version"]
                belongs(db, project.explicit(version), key)
                original = db.execute("SELECT digest FROM jobs WHERE version=?", (version,)).fetchone()
                if original and sha256(check_path(project.versions/version/"manifest.json"))!=original[0]:
                    import incidents
                    incidents.reject("manifest","digest_mismatch","Publication manifest changed.",version)
        if task is not None:
            item = get(db, "tasks", task)
            if (item["work"] != key or item["base_rev"] != rev or item["state"] != "active"
                    or item["seq"] != opts.get("step_seq")):
                raise ValueError("Stale task, paused task or incorrect work.")
        elif opts.get("step_seq") is not None:
            raise ValueError("--step-seq requires --task.")
        jid = "j_" + uuid4().hex
        stamp = now()
        db.execute("INSERT INTO jobs(id,ticket,signature,ref,work,rev,task,step_seq,operation,role,"
                   "state,pid,stage,scratch,stage_key,scratch_key,created,changed) "
                   "VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)",
                   (jid, ticket, signature, project.conversation_ref, key, rev, task, opts.get("step_seq"),
                    operation, role, "running", os.getpid(), stage.name, scratch.name,
                    directory_key(stage), directory_key(scratch), stamp, stamp))
        editions.prepare(db, project, jid, operation, sources, opts)
        return get(db, "jobs", jid)


def ready(project, job, version, digest):
    with connect(project, True) as db:
        if db.execute("UPDATE jobs SET state='ready',version=?,digest=?,changed=? "
                      "WHERE id=? AND state='running'", (version, digest, now(), job["id"])).rowcount != 1:
            raise ValueError("Publication state changed.")


def failed(project, job):
    # A successful rename with a lost DB commit must remain recoverable.
    import sqlite3
    try:
        with connect(project, True) as db:
            entry = get(db, "jobs", job["id"])
            if entry["version"] and (project.versions / entry["version"]).exists():
                return
            db.execute("UPDATE jobs SET state='failed',changed=? WHERE id=? AND state IN ('running','ready')",
                       (now(), job["id"]))
    except (OSError, sqlite3.Error, ValueError):
        # Archive / busy catalog takes precedence. Inspection can still report the interruption.
        pass


def conflict(db, job):
    if not job["work"] and db.execute("SELECT 1 FROM works LIMIT 1").fetchone():
        return True
    if job["work"] and get(db, "works", job["work"])["rev"] != job["rev"]:
        return True
    if job["task"]:
        item = get(db, "tasks", job["task"])
        return item["state"] != "active" or item["seq"] != job["step_seq"]
    return False


@contextmanager
def committing(project, job, version):
    with connect(project, True) as db:
        entry = get(db, "jobs", job["id"])
        if entry["state"] != "ready" or entry["version"] != version:
            raise ValueError("Publication already processed or changed.")
        request = editions.request(db, entry)
        stale = conflict(db, entry) or editions.changed(db, entry, request)
        state = "conflict" if stale else "published"
        yield state
        editions.finish(db, entry, request, stale)
        if entry["work"]:
            target = get(db, "works", entry["work"])
            mark(db, project, target, version, "trial" if state == "conflict" else entry["role"],
                 "conflict: check the newer work or task" if state == "conflict" else entry["operation"])
        db.execute("UPDATE jobs SET state=?,changed=? WHERE id=?", (state, now(), entry["id"]))


def replay(project, job):
    record = validate(project, job["version"])
    path = check_path(project.versions / record["id"] / "manifest.json")
    if record.get("job_id") != job["id"] or sha256(path) != job["digest"]:
        raise ValueError("Stored publication changed. Review files before retrying.")
    project.publication = {"job": job["id"], "state": job["state"], "reused": True}
    return record


def recent(db):
    columns = "id,work,task,operation,state,version,changed,ticket,role,rev"
    return {"recent_jobs": rows(db, f"SELECT {columns} FROM jobs ORDER BY changed DESC LIMIT 8"),
            "recent_conflicts": rows(db, f"SELECT {columns} FROM jobs WHERE state='conflict' "
                                     "ORDER BY changed DESC LIMIT 5"),
            "unresolved_jobs": rows(db, f"SELECT {columns} FROM jobs WHERE state IN "
                                    "('ready','running') ORDER BY changed DESC LIMIT 20")}
