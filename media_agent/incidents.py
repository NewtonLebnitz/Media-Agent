"""Project-scoped, best-effort fault metadata. No raw tool output, paths, notes or tickets."""
import contextlib
from contextvars import ContextVar
from datetime import datetime, timezone
import errno
import json
import re
import sqlite3
import sys
from uuid import uuid4

KEEP = 64
APP_ID = 0x4D434531
_current = ContextVar("current_inspection", default=None)


@contextlib.contextmanager
def operation(command):
    state = dict(command=command, stage="input", trace=uuid4().hex, project=None, job=None)
    token = _current.set(state)
    try:
        yield
    except (ValueError, RuntimeError, OSError, sqlite3.Error) as exc:
        if isinstance(exc,(OSError,sqlite3.Error,json.JSONDecodeError,UnicodeDecodeError)):
            fault(exc)
        if state.get("saved"):
            exc._diagnostic_trace = state["trace"]
        raise
    finally:
        _current.reset(token)


def bind(project):
    state = _current.get()
    if state is not None:
        if state["project"] not in (None, project.project_id):
            raise ValueError("Diagnostic context changed project.")
        state["project"] = project.project_id
        state["owner"] = project


def phase(stage, job=None):
    state = _current.get()
    if state is not None:
        state["stage"] = stage
        if job is not None:
            state["job"] = job


def database(pid, write=False):
    from store import ROOT, check_path
    if not re.fullmatch(r"p_[0-9a-f]{32}", pid):
        raise ValueError("Invalid diagnostics owner.")
    folder = check_path(check_path(ROOT/".runtime")/"diagnostics")
    if write:
        folder.mkdir(parents=True,exist_ok=True)
    path = check_path(folder/(pid+".sqlite3"))
    for suffix in ("-journal", "-wal", "-shm"):
        check_path(folder/(path.name+suffix))
    if not write and not path.exists():
        return None
    mode = "rwc" if write else "ro"
    db = sqlite3.connect(path.as_uri()+"?mode="+mode, uri=True, timeout=.15)
    try:
        db.execute("PRAGMA trusted_schema=OFF")
        db.execute("PRAGMA temp_store=MEMORY")
        if write:
            db.execute("BEGIN IMMEDIATE")
        app = db.execute("PRAGMA application_id").fetchone()[0]
        if write and app == 0 and not db.execute("SELECT 1 FROM sqlite_master").fetchone():
            db.execute(f"PRAGMA application_id={APP_ID}")
            db.execute("CREATE TABLE owner(id TEXT PRIMARY KEY)")
            db.execute("INSERT INTO owner VALUES (?)", (pid,))
            db.execute("CREATE TABLE events(seq INTEGER PRIMARY KEY, payload TEXT NOT NULL)")
        elif app != APP_ID or db.execute("SELECT id FROM owner").fetchall() != [(pid,)]:
            raise ValueError("Diagnostic journal identity mismatch. Preserve it.")
        return db
    except BaseException:
        db.close()
        raise


def persist(pid, event):
    with contextlib.closing(database(pid, True)) as db, db:
        db.execute("PRAGMA secure_delete=ON")
        db.execute("INSERT INTO events(payload) VALUES (?)", (json.dumps(event, separators=(",",":")),))
        db.execute("DELETE FROM events WHERE seq <= (SELECT max(seq)-? FROM events)", (KEEP,))


def recent(project, limit):
    if not 1 <= limit <= KEEP:
        raise ValueError(f"Limit must be between 1 and {KEEP}.")
    db = database(project.project_id)
    if db is None:
        return []
    with contextlib.closing(db):
        rows = db.execute("SELECT payload FROM events ORDER BY seq DESC LIMIT ?", (limit,))
        return [json.loads(row[0]) for row in rows]


def report(component, reason, outcome="stopped", *, error=None, version=None, **numbers):
    from store import VERSION_ID
    state = _current.get()
    if state is None:
        return
    if error is not None:
        if getattr(error, "_incident_recorded", False):
            return
        error._incident_recorded = True
    event = dict(utc=datetime.now(timezone.utc).isoformat(timespec="milliseconds"),
                 trace=state["trace"], command=state["command"], stage=state["stage"],
                 component=component, reason=reason, outcome=outcome)
    if re.fullmatch(r"j_[0-9a-f]{32}", state["job"] or ""):
        event["job"] = state["job"]
    if isinstance(version,str) and VERSION_ID.fullmatch(version):
        event["version"] = version
    if isinstance(error, json.JSONDecodeError):
        numbers.update(line=error.lineno, column=error.colno, position=error.pos)
    if isinstance(error, OSError):
        numbers.update(errno=error.errno, winerror=getattr(error,"winerror",None))
    if isinstance(error, sqlite3.Error):
        numbers.update(sqlite_code=getattr(error,"sqlite_errorcode",None))
    event.update({k:v for k,v in numbers.items() if isinstance(v,int)})
    saved = False
    if state["project"] and not (component=="diagnostics" or state["command"]=="diagnostics_list"):
        try:
            from storage import check_mount, RESERVE
            from shutil import disk_usage
            owner = state["owner"]
            check_mount(owner)
            if disk_usage(owner.root).free < RESERVE + 256*1024:
                raise OSError(errno.ENOSPC,"Preserve disk reserve")
            persist(state["project"], event)
            saved = True
            state["saved"] = True
        except (OSError, sqlite3.Error, ValueError, RuntimeError):
            # A read-only, full or locked journal must not change a publish outcome.
            pass
    if not saved:
        try:
            print("diagnostic not saved "+json.dumps(event, separators=(",",":")), file=sys.stderr)
        except (OSError, ValueError):
            pass


def fault(exc, component=None, *, version=None):
    if isinstance(exc, OSError):
        code = getattr(exc,"winerror",None)
        if code in (39,112) or exc.errno==errno.ENOSPC:
            reason="disk_full"
        elif code in (32,33):
            reason="sharing_violation"
        elif isinstance(exc, PermissionError):
            reason="permission_denied"
        elif isinstance(exc, FileNotFoundError):
            reason="missing"
        else:
            reason="io_error"
        component=component or "filesystem"
    elif isinstance(exc, sqlite3.Error):
        code = (getattr(exc,"sqlite_errorcode",0) or 0) & 255
        reason = {5:"busy",6:"locked",10:"io_error",11:"corrupt",13:"disk_full",
                  14:"cannot_open",26:"invalid_database"}.get(code,"sqlite_error")
        component=component or "database"
    elif isinstance(exc, UnicodeDecodeError):
        component,reason=component or "json","invalid_encoding"
    else:
        component,reason=component or "json","invalid_json"
    report(component,reason,error=exc,version=version)


def reject(component, reason, message, version=None):
    report(component,reason,version=version)
    raise ValueError(message)
