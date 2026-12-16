"""Per-project work selections, explicit promotion and resumable editorial steps."""
import sqlite3
import incidents
import edition_schema
from contextlib import closing, contextmanager, nullcontext
from uuid import uuid4

from registry import normalize, now
from store import check_path, sha256

ROLES = ("source", "working", "approved", "trial", "preview", "delivery")
STATES = ("active", "paused", "done", "cancelled")
SCHEMA = (
    "CREATE TABLE identity(project_id TEXT PRIMARY KEY)",
    """CREATE TABLE works(id TEXT PRIMARY KEY, title TEXT NOT NULL, label TEXT UNIQUE NOT NULL,
       rev INTEGER NOT NULL DEFAULT 0, working TEXT, approved TEXT, changed TEXT NOT NULL)""",
    "CREATE TABLE focus(ref TEXT PRIMARY KEY, work TEXT NOT NULL REFERENCES works)",
    """CREATE TABLE marks(seq INTEGER PRIMARY KEY, work TEXT NOT NULL REFERENCES works,
       version TEXT NOT NULL, role TEXT NOT NULL, rev INTEGER NOT NULL, ref TEXT NOT NULL,
       note TEXT NOT NULL, stamp TEXT NOT NULL)""",
    "CREATE INDEX by_work ON marks(work,seq)",
    "CREATE INDEX by_version ON marks(version)",
    """CREATE TABLE tasks(id TEXT PRIMARY KEY, work TEXT NOT NULL REFERENCES works, title TEXT NOT NULL,
       state TEXT NOT NULL, seq INTEGER NOT NULL, base_rev INTEGER NOT NULL, base TEXT, version TEXT,
       step TEXT NOT NULL, ref TEXT NOT NULL, changed TEXT NOT NULL)""",
    """CREATE TABLE steps(task TEXT NOT NULL REFERENCES tasks, seq INTEGER NOT NULL, state TEXT NOT NULL,
       step TEXT NOT NULL, version TEXT, ref TEXT NOT NULL, stamp TEXT NOT NULL, PRIMARY KEY(task,seq))""",
    """CREATE TABLE jobs(id TEXT PRIMARY KEY, ticket TEXT UNIQUE, signature TEXT NOT NULL,
       ref TEXT NOT NULL, work TEXT REFERENCES works, rev INTEGER, task TEXT REFERENCES tasks,
       step_seq INTEGER, operation TEXT NOT NULL, role TEXT NOT NULL, state TEXT NOT NULL,
       pid INTEGER NOT NULL, stage TEXT, scratch TEXT, stage_key TEXT, scratch_key TEXT,
       version TEXT UNIQUE, digest TEXT,
       created TEXT NOT NULL, changed TEXT NOT NULL)""",
    "CREATE INDEX by_state ON jobs(state,changed)",
    "CREATE INDEX by_task ON jobs(task,changed)",
)


@contextmanager
def connect(project, write=False):
    # Keep the catalog format intact. All writers lock catalog -> work database, in this order.
    folder = check_path(project.root / ".media_state")
    path = folder / "work.sqlite3"
    with project.publication_guard() if write else nullcontext():
        for ext in ("", "-journal", "-shm", "-wal"):
            check_path(folder / (path.name + ext))
        fresh = not folder.exists()
        if fresh:
            if check_path(project.root / ".media_backups").exists():
                raise ValueError("Work database missing. Review state list before continuing.")
            if not write:
                yield None
                return
            folder.mkdir()
        if not path.exists() and not fresh:
            raise ValueError("Work database missing. Check project backup before writing.")
        mode = "rwc" if write else "ro"
        with closing(sqlite3.connect(f"{path.as_uri()}?mode={mode}", uri=True, timeout=2)) as db:
            db.row_factory = sqlite3.Row
            db.execute("PRAGMA foreign_keys=ON")
            db.execute("PRAGMA temp_store=MEMORY")
            db.execute("PRAGMA cache_size=-512")
            with db:
                db.execute("BEGIN IMMEDIATE" if write else "BEGIN")
                schema = db.execute("PRAGMA user_version").fetchone()[0]
                if not schema and not db.execute("SELECT 1 FROM sqlite_master").fetchone():
                    if not write:
                        yield None
                        return
                    for sql in SCHEMA:
                        db.execute(sql)
                    db.execute("INSERT INTO identity VALUES (?)", (project.project_id,))
                    edition_schema.install(db)
                elif schema not in (1, 2):
                    raise ValueError("Unknown work database format.")
                identity = db.execute("SELECT project_id FROM identity").fetchall()
                if len(identity) != 1 or identity[0][0] != project.project_id:
                    raise ValueError("Work database belongs to a different project.")
                yield db


def rows(db, sql, *args):
    return [dict(row) for row in db.execute(sql, args)] if db is not None else []


def get(db, table, key):
    if table not in ("works", "tasks", "jobs"):
        raise ValueError("Invalid record type.")
    result = rows(db, f"SELECT * FROM {table} WHERE id=?", key)
    if not result:
        raise ValueError(f"Unknown {table} ID in this project.")
    return result[0]


def check_rev(work, rev):
    if work["rev"] != rev:
        raise ValueError(f"Work changed (revision {work['rev']}). Review both versions before selecting.")


def validate(project, version):
    record = project.explicit(version)
    with connect(project) as db:
        jobs = rows(db,"SELECT id,digest FROM jobs WHERE version=?",version)
        if jobs or record.get("job_id"):
            if (not jobs or jobs[0]["id"]!=record.get("job_id") or
                    sha256(check_path(project.versions / version / "manifest.json")) != jobs[0]["digest"]):
                incidents.reject("manifest","digest_mismatch","Publication manifest changed.",version)
    names = [record["artifact"], *record["sidecars"]]
    expected = [record["sha256"], *(record["sidecar_sha256"].get(n) for n in record["sidecars"])]
    for name, digest in zip(names, expected):
        if sha256(project.artifact(record, name)) != digest:
            incidents.reject("media" if name==record["artifact"] else "attachment",
                             "digest_mismatch","Media or subtitle modified outside the agent.",version)
    return record


def belongs(db, record, work):
    # Project-wide imports are shareable. A rendered derivative has one owning work.
    jobs = rows(db, "SELECT * FROM jobs WHERE version=?", record["id"])
    if record.get("job_id") or jobs:
        if (not jobs or jobs[0]["id"] != record.get("job_id")
                or jobs[0]["state"] not in ("published", "conflict")):
            raise ValueError("Reconcile the interrupted publication first.")
    if record["operation"] == "import":
        return
    owners = {r["work"] for r in rows(db, "SELECT DISTINCT work FROM marks WHERE version=?", record["id"])}
    if record.get("work_id"):
        owners.add(record["work_id"])
    if owners - {work}:
        raise ValueError("This derivative belongs to another work.")


def summary(db, project):
    import editions
    works = rows(db, "SELECT * FROM works ORDER BY changed DESC,id")
    selected = rows(db, "SELECT work FROM focus WHERE ref=?", project.conversation_ref)
    current = selected[0]["work"] if selected else works[0]["id"] if len(works) == 1 else None
    tasks = rows(db, "SELECT * FROM tasks WHERE state IN ('active','paused') "
                 "ORDER BY (work=?) DESC, changed DESC LIMIT 20", current)
    for task in tasks:
        editions.task_summary(db,task)
        task["stale"] = task["branch_stale"] or any(w["id"] == task["work"] and w["rev"] != task["base_rev"] for w in works)
    focus = next((w for w in works if w["id"] == current), None)
    recent = rows(db, "SELECT * FROM marks WHERE work=? ORDER BY seq DESC LIMIT 8", current)
    return {"works": works, "current_work": current, "open_tasks": tasks, "recent_marks": recent,
            "working_version": focus["working"] if focus else None,
            "approved_version": focus["approved"] if focus else None,
            "selection_needed": current is None and bool(works)}


def note(text):
    if not text.strip() or len(text) > 1500:
        raise ValueError("Expected a non-empty description up to 1500 characters.")
    return text.strip()


def mark(db, project, work, version, role, description):
    db.execute("INSERT INTO marks(work,version,role,rev,ref,note,stamp) VALUES(?,?,?,?,?,?,?)",
               (work["id"], version, role, work["rev"], project.conversation_ref, description, now()))


def handle_work(project, opts):
    action = opts.action
    record = validate(project, opts.version) if action == "mark" else None
    with connect(project, action in ("create", "use", "mark")) as db:
        if action == "list":
            return summary(db, project)
        if action == "create":
            label = normalize(opts.title)
            if db.execute("SELECT 1 FROM works WHERE label=?", (label,)).fetchone():
                raise ValueError("A work with this title already exists.")
            key = "w_" + uuid4().hex
            db.execute("INSERT INTO works(id,title,label,changed) VALUES (?,?,?,?)",
                       (key, opts.title, label, now()))
        else:
            key = opts.work
        work = get(db, "works", key)
        if action in ("create", "use"):
            db.execute("INSERT INTO focus VALUES(?,?) ON CONFLICT(ref) DO UPDATE SET work=excluded.work",
                       (project.conversation_ref, key))
        elif action == "show":
            return {"work": work, "marks": rows(db, "SELECT * FROM marks WHERE work=? ORDER BY seq DESC", key),
                    "tasks": rows(db, "SELECT * FROM tasks WHERE work=? ORDER BY changed DESC", key)}
        elif action == "mark":
            check_rev(work, opts.rev)
            belongs(db, record, key)
            if opts.role == "source" and record["operation"] != "import":
                raise ValueError("Only an import can be marked as a source.")
            if opts.role == "approved" and work["working"] != opts.version:
                raise ValueError("Only the current working version can be approved.")
            if opts.role in ("working", "approved"):
                db.execute(f"UPDATE works SET {opts.role}=?,rev=rev+1,changed=? WHERE id=?",
                           (opts.version, now(), key))
                work = get(db, "works", key)
            mark(db, project, work, opts.version, opts.role, note(opts.note))
        return work


def handle_task(project, opts):
    import editions
    action = opts.action
    record = validate(project, opts.version) if action == "update" and opts.version else None
    with connect(project, action in ("start", "update")) as db:
        if action == "list":
            return rows(db, "SELECT * FROM tasks ORDER BY changed DESC")
        if action == "start":
            work = get(db, "works", opts.work)
            check_rev(work, opts.rev)
            key = "t_" + uuid4().hex
            db.execute("INSERT INTO tasks VALUES(?,?,?,?,?,?,?,?,?,?,?)",
                       (key, opts.work, note(opts.title), "active", 0, opts.rev, work["working"], None,
                        note(opts.step), project.conversation_ref, now()))
            editions.bind_task(db,project,key,opts.work)
        else:
            key = opts.task
            task = get(db, "tasks", key)
            editions.task_summary(db,task)
            if action == "show":
                return {"task": task, "steps": rows(db, "SELECT * FROM steps WHERE task=? ORDER BY seq", key),
                        "jobs": rows(db, "SELECT id,operation,version,state FROM jobs WHERE task=?", key)}
            if task["seq"] != opts.seq or task["state"] in ("done", "cancelled"):
                raise ValueError("Stale or closed task. Review the current step.")
            if opts.state != "cancelled":
                editions.check_task(db,project,task,record)
                check_rev(get(db, "works", task["work"]), task["base_rev"])
            if record:
                belongs(db, record, task["work"])
            db.execute("UPDATE tasks SET seq=seq+1,state=?,step=?,version=coalesce(?,version),"
                       "ref=?,changed=? WHERE id=?", (opts.state, note(opts.step), opts.version,
                                                       project.conversation_ref, now(), key))
        task = get(db, "tasks", key)
        db.execute("INSERT INTO steps VALUES(?,?,?,?,?,?,?)",
                   (key, task["seq"], task["state"], task["step"], task["version"],
                    task["ref"], task["changed"]))
        editions.task_summary(db,task)
        return task
