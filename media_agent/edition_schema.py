"""Version two adds editorial history without rewriting media, jobs or work selection."""
import hashlib
import sqlite3
from contextlib import closing

TABLES = ("revisions", "branches", "branch_focus", "edit_requests", "edit_notes", "task_links")
DDL = (
    """CREATE TABLE revisions(
       seq INTEGER PRIMARY KEY, id TEXT UNIQUE NOT NULL, work TEXT NOT NULL REFERENCES works,
       version TEXT NOT NULL, digest TEXT NOT NULL, parent TEXT, origin TEXT, job TEXT UNIQUE REFERENCES jobs,
       kind TEXT NOT NULL, title TEXT NOT NULL, reason TEXT NOT NULL, ref TEXT NOT NULL, stamp TEXT NOT NULL,
       UNIQUE(work,version), UNIQUE(work,id),
       FOREIGN KEY(work,parent) REFERENCES revisions(work,id),
       FOREIGN KEY(work,origin) REFERENCES branches(work,id))""",
    """CREATE TABLE branches(
       id TEXT PRIMARY KEY, work TEXT NOT NULL REFERENCES works, name TEXT NOT NULL, label TEXT NOT NULL,
       base TEXT NOT NULL, head TEXT NOT NULL, epoch INTEGER NOT NULL, archived INTEGER NOT NULL DEFAULT 0,
       reason TEXT NOT NULL, ref TEXT NOT NULL, stamp TEXT NOT NULL, UNIQUE(work,label), UNIQUE(work,id),
       FOREIGN KEY(work,base) REFERENCES revisions(work,id),
       FOREIGN KEY(work,head) REFERENCES revisions(work,id))""",
    """CREATE TABLE branch_focus(
       ref TEXT NOT NULL, work TEXT NOT NULL, branch TEXT NOT NULL, PRIMARY KEY(ref,work),
       FOREIGN KEY(work,branch) REFERENCES branches(work,id))""",
    """CREATE TABLE edit_requests(
       job TEXT PRIMARY KEY REFERENCES jobs, work TEXT NOT NULL, branch TEXT NOT NULL,
       head TEXT NOT NULL, epoch INTEGER NOT NULL, kind TEXT NOT NULL, title TEXT NOT NULL, reason TEXT NOT NULL,
       FOREIGN KEY(work,branch) REFERENCES branches(work,id),
       FOREIGN KEY(work,head) REFERENCES revisions(work,id))""",
    """CREATE TABLE task_links(
       task TEXT PRIMARY KEY REFERENCES tasks, work TEXT NOT NULL, branch TEXT NOT NULL,
       head TEXT NOT NULL, epoch INTEGER NOT NULL,
       FOREIGN KEY(work,branch) REFERENCES branches(work,id),
       FOREIGN KEY(work,head) REFERENCES revisions(work,id))""",
    """CREATE TABLE edit_notes(
       seq INTEGER PRIMARY KEY, revision TEXT NOT NULL REFERENCES revisions(id), kind TEXT NOT NULL,
       body TEXT NOT NULL, ref TEXT NOT NULL, stamp TEXT NOT NULL)""",
    "CREATE INDEX revision_order ON revisions(work,seq)",
    "CREATE INDEX notes_by_revision ON edit_notes(revision,seq)",
    "CREATE INDEX edit_parent ON revisions(work,parent)",
)


def schema(db):
    return db.execute("PRAGMA user_version").fetchone()[0] if db is not None else 0


def install(db):
    for stmt in DDL:
        db.execute(stmt)
    db.execute("PRAGMA user_version=2")


def fingerprint(db):
    # SQLite backup changes page header counters. Compare schema and data in one read snapshot.
    h = hashlib.sha256()
    for line in db.iterdump():
        raw = line.encode()
        h.update(len(raw).to_bytes(8, "big"))
        h.update(raw)
    return h.digest()


def upgrade(project, key):
    import snapshots
    import workflow
    from storage import ensure_space, check_mount
    if not snapshots.active(project).is_file():
        raise ValueError("No work database to upgrade.")
    with workflow.connect(project, write=bool(key)) as db:
        current = schema(db)
        if current == 2:
            return {"schema": 2, "changed": False}
        counts = snapshots.check_db(db, project)
        if not key:
            return {"schema": current, "target": 2, "dry_run": True, "counts": counts,
                    "next": "state backup, then state upgrade --apply BACKUP_ID"}
        source, info = snapshots.read(project, key)
        if info["versions"] != snapshots.inventory(project):
            raise ValueError("Published versions changed. Take a new backup.")
        with closing(sqlite3.connect(source.as_uri()+"?mode=ro&immutable=1", uri=True)) as old:
            old.execute("PRAGMA trusted_schema=OFF")
            if schema(old) != 1 or fingerprint(db) != fingerprint(old):
                raise ValueError("Backup is not the current database. Take a new backup.")
        ensure_space(project.root, info["bytes"] * 2 + 1048576)
        install(db)
        after = snapshots.check_db(db, project)
        if any(after[k] != v for k,v in counts.items()) or any(after[t] for t in TABLES):
            raise ValueError("Migration check failed.")
        check_mount(project)
    return {"schema": 2, "changed": True, "backup": key, "counts": after}
