"""One foreground CLI per request. SQLite orders live callers, never stores command lines."""
import ctypes as c
import os
import sqlite3
import subprocess
import time
from contextlib import contextmanager, closing
from ctypes import wintypes as w
from uuid import uuid4

import budget
import storage
from recovery import process_state
from store import ROOT, check_path
from workflow import connect, get

HOME = ROOT / ".runtime" / "scheduler"
DB = HOME / "active.sqlite3"
CURRENT = None
CONTROLLED = frozenset("import rollback crop color region cutout text sharpen trim concat "
                       "remove-pauses gain transcode grade captions transcribe scenes silences scout consult".split())


@contextmanager
def journal_guard():
    """Keep other queue callers out of SQLite's create/delete-journal window.

    A process-scoped Windows byte-range lock is released by the OS after a crash.
    Never hold this across a probe, render, sleep in the queue or project operation.
    """
    import errno
    import msvcrt
    check_path(HOME).mkdir(parents=True, exist_ok=True)
    path = check_path(HOME / "transaction.lock")
    with path.open("a+b") as lock:
        check_path(path)
        deadline = time.monotonic() + 2
        lock.seek(0)
        while True:
            try:
                msvcrt.locking(lock.fileno(), msvcrt.LK_NBLCK, 1)
                break
            except OSError as error:
                if error.errno not in (errno.EACCES, errno.EAGAIN, errno.EDEADLK) or time.monotonic() >= deadline:
                    raise
                time.sleep(.025)
        try:
            yield
        finally:
            lock.seek(0)
            msvcrt.locking(lock.fileno(), msvcrt.LK_UNLCK, 1)


@contextmanager
def transaction():
    with journal_guard(), checked_transaction() as db:
        yield db


@contextmanager
def checked_transaction():
    for ext in ("", "-wal", "-shm", "-journal"):
        check_path(DB.with_name(DB.name + ext))
    with closing(sqlite3.connect(DB, timeout=2)) as db, db:
        db.row_factory = sqlite3.Row
        db.execute("PRAGMA temp_store=MEMORY")
        db.execute("PRAGMA cache_size=-256")
        db.execute("BEGIN IMMEDIATE")
        db.execute("""CREATE TABLE IF NOT EXISTS active (
            id TEXT UNIQUE, project TEXT, pid INTEGER, operation TEXT, phase TEXT,
            started REAL, reason TEXT, seconds REAL, stop INTEGER DEFAULT 0,
            work TEXT, task TEXT, ticket TEXT)""")
        yield db


def reap(db):
    for item in db.execute("SELECT id,pid FROM active").fetchall():
        if process_state(item["pid"]) == "gone":
            db.execute("DELETE FROM active WHERE id=?", (item["id"],))


def snapshot(project):
    if not check_path(DB).exists():
        return {"busy": False, "waiting": 0, "items": []}
    with transaction() as db:
        reap(db)
        active = db.execute("SELECT * FROM active ORDER BY rowid").fetchall()
    count = 0
    items = []
    for item in active:
        waiting = item["phase"] == "waiting"
        count += int(waiting)
        if item["project"] == project.project_id:
            items.append(dict(id=item["id"], operation=item["operation"], phase=item["phase"],
                              task=item["task"], work=item["work"], ticket=item["ticket"],
                              position=count if waiting else None, reason=item["reason"],
                              processed_seconds=item["seconds"], stop_requested=bool(item["stop"]),
                              elapsed_seconds=round(max(0, time.time()-item["started"]), 1)))
    busy = len(active) > count
    if not busy:
        handle = try_lock()
        if handle:
            c.windll.kernel32.CloseHandle(w.HANDLE(handle))
        else:
            busy = True
    return dict(busy=busy, waiting=count, items=items)


def cancel(project, key):
    with transaction() as db:
        reap(db)
        changed = db.execute("UPDATE active SET stop=1 WHERE id=? AND project=? AND phase!='publishing'",
                             (key, project.project_id))
        if not changed.rowcount:
            raise ValueError("No cancellable request in this project. Check queue list and history.")
    return {"id": key, "stop_requested": True, "completed": False}


def try_lock():
    # The exclusive open survives CLI death while its FFmpeg child still owns a copy.
    lib = c.WinDLL("kernel32", use_last_error=True)
    open_file = lib.CreateFileW
    open_file.argtypes = [w.LPCWSTR, w.DWORD, w.DWORD, w.LPVOID, w.DWORD, w.DWORD, w.HANDLE]
    open_file.restype = w.HANDLE
    handle = open_file(str(check_path(HOME / "heavy.lock")), 0xC0000000, 0, None, 4, 0x80, None)
    if handle == w.HANDLE(-1).value:
        if c.get_last_error() in (32, 33):
            return None
        raise c.WinError(c.get_last_error())
    return handle


def child_settings():
    settings = {"creationflags": subprocess.BELOW_NORMAL_PRIORITY_CLASS | subprocess.CREATE_NO_WINDOW}
    if CURRENT and CURRENT.lock:
        os.set_handle_inheritable(CURRENT.lock, True)
        si = subprocess.STARTUPINFO()
        si.lpAttributeList = {"handle_list": [CURRENT.lock]}
        settings["startupinfo"] = si
    return settings


class Request:
    def __init__(self, project, options):
        self.project, self.options = project, options
        self.key = "q_" + uuid4().hex
        self.lock = None
        self.check_task = False
        self.sealed = False
        self.last = None
        self.last_check = 0

    def tick(self, phase, seconds=None):
        if self.sealed:
            return
        storage.check_mount(self.project)
        if self.check_task:
            with connect(self.project) as db:
                item = get(db, "tasks", self.options.task)
                if item["state"] != "active" or item["seq"] != self.options.step_seq:
                    raise ValueError("Task paused, cancelled or changed. Current step stopped.")
        if time.monotonic() - self.last_check >= 1:
            avail, free = budget.capacity()
            if avail < 384 or free < storage.RESERVE:
                raise ValueError("Critical free memory or disk reserve. Step stopped before publication.")
            self.last_check = time.monotonic()
        with transaction() as db:
            check_request(db, self.key)
            if self.last != (phase, seconds):
                db.execute("UPDATE active SET phase=?,seconds=?,reason=NULL WHERE id=?",
                           (phase, seconds, self.key))
                self.last = phase, seconds
        self.sealed = phase == "publishing"

    def wait(self, plan):
        end = time.monotonic() + self.options.wait_seconds
        while True:
            with transaction() as db:
                reap(db)
                check_request(db, self.key)
                first = db.execute("SELECT id FROM active ORDER BY rowid LIMIT 1").fetchone()[0]
            reason = "queue"
            if first == self.key:
                status = budget.assess(plan, budget.measure())
                reason = ",".join(status["wait_for"])
                if not reason:
                    self.lock = try_lock()
                    if self.lock:
                        self.tick("checking")
                        return
                    reason = "busy child"
            if time.monotonic() >= end:
                raise ValueError(f"Queue wait expired ({reason}). No operation started. Inspect load and retry.")
            if self.last != reason:
                with transaction() as db:
                    db.execute("UPDATE active SET reason=? WHERE id=?", (reason, self.key))
                self.last = reason
            time.sleep(min(0.55, max(0, end-time.monotonic())))


def check_request(db, key):
    row = db.execute("SELECT stop FROM active WHERE id=?", (key,)).fetchone()
    if not row or row[0]:
        raise ValueError("Queue request cancelled or unavailable. No new version published.")


def tick(phase, seconds=None):
    if CURRENT:
        CURRENT.tick(phase, seconds)


def begin_build():
    if CURRENT:
        CURRENT.check_task = bool(getattr(CURRENT.options, "task", None))
        tick("building")


@contextmanager
def admitted(project, options, plan):
    global CURRENT
    request = Request(project, options)
    with transaction() as db:
        reap(db)
        db.execute("INSERT INTO active(id,project,pid,operation,phase,started,work,task,ticket) "
                   "VALUES (?,?,?,?,?,?,?,?,?)",
                   (request.key, project.project_id, os.getpid(), options.command, "waiting", time.time(),
                    getattr(options, "work", None), getattr(options, "task", None), getattr(options, "ticket", None)))
    try:
        request.wait(plan)
        CURRENT = request
        yield request
        tick("publishing")
    finally:
        CURRENT = None
        if request.lock:
            c.windll.kernel32.CloseHandle(w.HANDLE(request.lock))
        with transaction() as db:
            db.execute("DELETE FROM active WHERE id=?", (request.key,))
