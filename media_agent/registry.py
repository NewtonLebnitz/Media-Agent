"""On-demand, local project directory and one-project-per-conversation bindings."""

import os
import registration
import storage
import re
import sqlite3
import unicodedata
from contextlib import closing, contextmanager
from datetime import datetime, timezone
from uuid import uuid4

from store import ROOT, PROJECTS, Project, check_path


WORKSPACE = ROOT / "workspace"
DB = WORKSPACE / "registry.sqlite3"
SCHEMA = (
    """CREATE TABLE projects (
        id TEXT PRIMARY KEY, folder TEXT UNIQUE NOT NULL,
        title TEXT NOT NULL, normalized TEXT UNIQUE NOT NULL, archived INTEGER NOT NULL DEFAULT 0,
        created_utc TEXT NOT NULL)""",
    """CREATE TABLE conversations (
        thread TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id),
        ref TEXT UNIQUE NOT NULL, joined_utc TEXT NOT NULL)""",
    "CREATE INDEX project_threads ON conversations(project_id, joined_utc)",
    """CREATE TABLE checkpoints (
        seq INTEGER PRIMARY KEY, ref TEXT NOT NULL REFERENCES conversations(ref),
        summary TEXT NOT NULL, version TEXT, recorded_utc TEXT NOT NULL)""",
    "CREATE INDEX checkpoint_ref ON checkpoints(ref, seq)",
)


def now():
    return datetime.now(timezone.utc).isoformat(timespec="microseconds")


def thread_key(session=None):
    native = os.environ.get("CODEX_THREAD_ID")
    if native is not None:
        if session or not re.fullmatch(r"[a-zA-Z0-9_-]{1,128}", native):
            raise ValueError("Cannot replace the current Codex conversation ID.")
        return "codex:" + native
    if session:
        if not re.fullmatch(r"[\w-]{1,64}", session):
            raise ValueError("Invalid local session name.")
        return "manual:" + session
    return None


def normalize(text):
    if not text.strip() or text.strip() != text or len(text) > 80 or not text.isprintable():
        raise ValueError("Use a project title with 1–80 printable characters.")
    return unicodedata.normalize("NFC", text).casefold()


def verify_folder(project, pid):
    marker = check_path(project.root / ".media-project")
    if not marker.is_file() or marker.stat().st_size > 80 or marker.read_text("ascii").strip() != pid:
        raise ValueError("Project directory identity changed or missing. Check files before continuing.")


@contextmanager
def connection(write=False):
    check_path(WORKSPACE)
    for suffix in ("", "-journal", "-wal", "-shm"):
        check_path(DB.with_name(DB.name + suffix))
    if not write and not DB.exists():
        yield None
        return
    if write:
        WORKSPACE.mkdir(exist_ok=True)
    mode = "rwc" if write else "ro"
    with closing(sqlite3.connect(f"{DB.as_uri()}?mode={mode}", uri=True, timeout=2)) as db:
        db.row_factory = sqlite3.Row
        db.execute("PRAGMA foreign_keys=ON")
        db.execute("PRAGMA temp_store=MEMORY")
        db.execute("PRAGMA cache_size=-512")
        with db:
            db.execute("BEGIN IMMEDIATE" if write else "BEGIN")
            schema = db.execute("PRAGMA user_version").fetchone()[0]
            if not schema and write and not db.execute("SELECT 1 FROM sqlite_master").fetchone():
                if PROJECTS.is_dir() and any(
                    (p / ".media-project").is_file()
                    for p in PROJECTS.iterdir() if not p.is_symlink() and not p.is_junction()
                ):
                    raise ValueError("Registry missing but project markers exist. Restore the registry first.")
                for statement in SCHEMA:
                    db.execute(statement)
                db.execute("PRAGMA user_version=1")
                # A rejected first selection must not leave an unreadable empty catalog.
                db.commit()
                db.execute("BEGIN IMMEDIATE")
            elif schema != 1:
                raise ValueError("Unknown registry format. No automatic migration attempted.")
            yield db


def bound(db, thread):
    if db is None or thread is None:
        return None
    return db.execute(
        "SELECT p.*, c.ref FROM projects p JOIN conversations c ON p.id=c.project_id "
        "WHERE c.thread=?", (thread,)).fetchone()


def summary(row):
    return {"id": row["id"], "project": row["folder"], "title": row["title"],
            "archived": bool(row["archived"])}


def matches(row, selector):
    return (selector in ("@", row["id"]) or selector.lower() == row["folder"]
            or normalize(selector) == row["normalized"])


def require(db, thread, selector, write=False):
    row = bound(db, thread)
    if row is None:
        raise ValueError("No project bound. Use project open or project create first.")
    if not matches(row, selector):
        raise ValueError(f"Conversation already bound to {row['folder']}. Use another conversation.")
    project = Project(row["folder"])
    verify_folder(project, row["id"])
    if write and row["archived"]:
        raise ValueError("Archived project is read-only. Restore it first.")
    project.project_id = row["id"]
    project.mount = (storage.identity(project.root), storage.identity(project.root / ".media-project"))
    project.conversation_ref = row["ref"]
    project.title = row["title"]
    project.publication_guard = lambda: guard(thread, project)
    import incidents
    incidents.bind(project)
    return project, row


def find(db, selector):
    rows = db.execute("SELECT * FROM projects WHERE id=? OR folder=? OR normalized=?",
                      (selector.lower(), selector.lower(), normalize(selector))).fetchall()
    if len(rows) > 1:
        raise ValueError("Ambiguous project name. Use the permanent ID.")
    return rows[0] if rows else None


def free_title(db, title, own_id=None):
    label = normalize(title)
    if title == "@" or any(x in title for x in '/\\:<>|"?*') or title.startswith((".", "-")):
        raise ValueError("Invalid project title.")
    other = find(db, title)
    if other and other["id"] != own_id:
        raise ValueError("A project already uses that name.")
    if PROJECTS.is_dir():
        for folder in PROJECTS.iterdir():
            if (unicodedata.normalize("NFC", folder.name).casefold() == label
                    and not (other and other["folder"] == folder.name.lower())):
                raise ValueError("Project name collides with an existing directory. Use project open.")
    return label


def select(thread, selector=None, *, create=False, recover=False):
    if not thread:
        raise ValueError("No Codex thread. In a standalone shell, supply --session NAME.")
    check_path(PROJECTS)
    receipt = None
    with connection(write=True) as db:
        current = bound(db, thread)
        unfinished = registration.pending(thread)
        if recover:
            if not unfinished:
                if not current:
                    raise ValueError("No pending registration for this conversation.")
                _, row = require(db, thread, "@")
                return {**summary(row), "bound": True, "conversation_ref": row["ref"],
                        "setup": "already_bound"}
            receipt = unfinished
            selector = receipt["id"]
        elif unfinished and not current:
            raise ValueError("Pending registration. Verify project status and use project recover.")
        if current:
            if create:
                raise ValueError("Conversation already bound. Create projects in a new conversation.")
            _, row = require(db, thread, selector)
        else:
            row = find(db, selector)
            if create and row:
                raise ValueError("Project already exists. Use project open.")
            if recover and row:
                raise ValueError("Setup identity conflict. Preserve the directory for review.")
            if not row:
                if not recover:
                    pid = "p_" + uuid4().hex
                    if create:
                        free_title(db, selector)
                        folder = selector if re.fullmatch(r"[^\W_][\w-]{0,63}", selector) else pid
                        project = Project(folder)
                    else:
                        project = Project(selector)
                        if not project.root.is_dir():
                            raise ValueError("Unknown project. Use project list or project create.")
                        normalize(selector)
                    receipt = registration.start(thread, selector, project, pid, create, now())
                pid = registration.complete(db, thread, receipt)
            else:
                pid = row["id"]
            db.execute("INSERT INTO conversations VALUES (?,?,?,?)",
                       (thread, pid, uuid4().hex, now()))
            _, row = require(db, thread, selector)
        result = {**summary(row), "bound": True, "conversation_ref": row["ref"]}
    if receipt:
        registration.clear(thread, receipt)
        if recover:
            result["setup"] = "recovered"
    return result


def status(thread):
    with connection() as db:
        row = bound(db, thread)
        data = registration.pending(thread)
        extra = {"pending_registration": {k:data[k] for k in ("title","id","created")}} if data else {}
        if row is None:
            return {"bound": False, "identity_available": bool(thread), **extra}
        require(db, thread, "@")
        return {**summary(row), "bound": True, "conversation_ref": row["ref"], **extra}


def update(thread, action, selector, value=None, version=None):
    with connection(write=True) as db:
        project, row = require(db, thread, selector, write=action not in ("archive", "restore"))
        if action == "rename":
            key = free_title(db, value, row["id"])
            db.execute("UPDATE projects SET title=?,normalized=? WHERE id=?", (value, key, row["id"]))
        elif action in ("archive", "restore"):
            db.execute("UPDATE projects SET archived=? WHERE id=?", (action == "archive", row["id"]))
        elif action == "checkpoint":
            if not value.strip() or len(value) > 2000:
                raise ValueError("Checkpoint summary must contain 1–2000 characters.")
            if version:
                project.explicit(version)
            db.execute("INSERT INTO checkpoints(ref,summary,version,recorded_utc) VALUES(?,?,?,?)",
                       (row["ref"], value.strip(), version, now()))
        else:
            raise ValueError("Unknown project action.")
        return {**summary(bound(db, thread)), "action": action}


def checkpoints(db, row, before=None, limit=10):
    entries = db.execute(
        "SELECT n.seq,n.ref,n.summary,n.version,n.recorded_utc FROM checkpoints n "
        "JOIN conversations c ON n.ref=c.ref WHERE c.project_id=? AND (? IS NULL OR n.seq<?) "
        "ORDER BY n.seq DESC LIMIT ?", (row["id"], before, before, limit + 1)).fetchall()
    return {"checkpoints": [dict(x) for x in entries[:limit]],
            "next_before": entries[limit - 1]["seq"] if len(entries) > limit else None}


def context(db, row):
    """Only expose references belonging to the selected project. No transcript copies."""
    threads = []
    for entry in db.execute("SELECT * FROM conversations WHERE project_id=? ORDER BY joined_utc DESC",
                            (row["id"],)):
        kind, identifier = entry["thread"].split(":", 1)
        item = {"ref": entry["ref"], "kind": kind, "joined_utc": entry["joined_utc"],
                "current": entry["ref"] == row["ref"]}
        if kind == "codex":
            item["thread_id"] = identifier
        threads.append(item)
    page = checkpoints(db, row)
    return {**summary(row), "conversations": threads,
            "recent_checkpoints": page["checkpoints"], "next_before": page["next_before"]}


@contextmanager
def guard(thread, project):
    # Serialize only the final rename or brief note append, never a long render.
    storage.check_mount(project)
    with connection(write=True) as db:
        _, row = require(db, thread, project.project_id, write=True)
        storage.check_mount(project)
        if row["ref"] != project.conversation_ref:
            raise ValueError("Conversation binding has changed.")
        yield


def catalog(include_archived=False):
    """List registered and legacy projects without reading briefs or indexing media."""
    check_path(PROJECTS)
    with connection() as db:
        registered = {} if db is None else {
            row["folder"]: row for row in db.execute("SELECT * FROM projects")}
    names = set(registered)
    if PROJECTS.is_dir():
        for folder in PROJECTS.iterdir():
            if folder.is_dir() and not folder.name.startswith("."):
                names.add(folder.name.lower())
    entries, tests, archived = [], [], []
    for name in sorted(names):
        row = registered.get(name)
        info = summary(row) if row else {
            "project": name, "title": name, "id": None, "archived": False}
        if info["archived"] and not include_archived:
            continue
        try:
            candidate = Project(name)
            if row:
                verify_folder(candidate, row["id"])
            info["available"] = candidate.root.is_dir()
            if not row and (candidate.root / ".media-project").exists():
                info.update(available=False, issue="marker_without_registry",
                            recovery="Preserve folder. Compare project identity with a consistent index backup.")
            elif not info["available"]:
                info["issue"] = "missing_folder"
        except (OSError, ValueError):
            info.update(available=False, issue="identity_or_path_error",
                        recovery="Check drive, folder and matching backup. Do not replace the marker.")
        if info["archived"]:
            archived.append(info)
        elif not row and name.startswith(("qa-", "acceptance-", "recheck-")):
            tests.append(info)
        else:
            entries.append(info)
    result = {"projects": entries, "possible_tests": len(tests)}
    if include_archived:
        result.update(archived=archived, test_candidates=tests)
    return result
