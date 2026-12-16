"""Crash recovery for a first binding. Called with the registry writer lock held."""
import hashlib
import json
import os
import re
from time import sleep
from uuid import uuid4

from store import PROJECTS, ROOT, Project, check_path

PENDING = ROOT / "workspace" / "registrations"


def publish_path(source, target):
    # On Windows a newly created directory may still have a transient open handle.
    for delay in (0.05, 0.1, 0.2, 0.4, 0.8, None):
        if check_path(target).exists():
            raise ValueError("Setup destination appeared. Preserve both paths.")
        try:
            check_path(source).rename(target)
            return
        except OSError as error:
            if delay is None or getattr(error, "winerror", None) not in (5, 32, 33):
                raise
            sleep(delay)


def token(thread):
    return hashlib.sha256(thread.encode("utf-8")).hexdigest()


def directory_key(folder):
    info = folder.stat()
    return [info.st_dev, info.st_ino, getattr(info, "st_birthtime_ns", 0)]


def encode(data):
    return json.dumps(data, sort_keys=True, ensure_ascii=False).encode("utf-8")


def pending(thread):
    check_path(PENDING)
    if not thread:
        return None
    key = token(thread)
    path = check_path(PENDING / (key + ".json"))
    if not path.exists():
        return None
    if not path.is_file() or path.stat().st_size > 4096:
        raise ValueError("Invalid setup receipt. Preserve it for review.")
    data = json.loads(path.read_bytes())
    if not isinstance(data, dict) or data.pop("checksum", None) != hashlib.sha256(encode(data)).hexdigest():
        raise ValueError("Setup receipt changed. Preserve it for review.")
    if (data.get("owner") != key or not re.fullmatch(r"p_[0-9a-f]{32}", data.get("id", ""))
            or data.get("workspace") != directory_key(ROOT / "workspace")
            or data.get("projects") != directory_key(PROJECTS)):
        raise ValueError("Setup identity changed. Preserve the project and index.")
    return data


def start(thread, title, project, pid, creating, stamp):
    from storage import ensure_space
    ensure_space(ROOT, 4096)
    PROJECTS.mkdir(exist_ok=True)
    if project.root.exists() == creating:
        raise ValueError("Project directory changed during registration.")
    if check_path(project.root / ".media-project").exists():
        raise ValueError("Existing project marker has no registry entry. Check the index.")
    check_path(PENDING).mkdir(exist_ok=True)
    data = dict(id=pid, title=title, folder=project.root.name, owner=token(thread),
                workspace=directory_key(ROOT / "workspace"), projects=directory_key(PROJECTS),
                directory=None if creating else directory_key(project.root), created=stamp)
    path = check_path(PENDING / (data["owner"] + ".json"))
    if path.exists():
        raise ValueError("Pending registration. Inspect project status.")
    # A crash before this rename leaves no project changes. Incomplete receipts are never used.
    tmp = check_path(PENDING / (uuid4().hex + ".tmp"))
    with tmp.open("xb") as f:
        f.write(encode(dict(data, checksum=hashlib.sha256(encode(data)).hexdigest())))
        f.flush()
        os.fsync(f.fileno())
    publish_path(tmp, path)
    return data


def mark(folder, pid):
    marker = check_path(folder / ".media-project")
    if marker.exists():
        if not marker.is_file() or marker.stat().st_size > 80 or marker.read_bytes() != (pid+"\n").encode("ascii"):
            raise ValueError("Setup marker mismatch. Do not overwrite it.")
        return
    with marker.open("xb") as stream:
        stream.write((pid+"\n").encode("ascii"))
        stream.flush()
        os.fsync(stream.fileno())


def complete(db, thread, data):
    from registry import normalize
    from storage import ensure_space
    ensure_space(ROOT, 4096)
    folder = Project(data["folder"]).root
    pid = data["id"]
    if pending(thread) != data:
        raise ValueError("Setup receipt no longer matches.")
    label = normalize(data["title"])
    if db.execute("SELECT 1 FROM projects WHERE id=? OR folder=? OR normalized=?",
                  (pid,folder.name,label)).fetchone():
        raise ValueError("Setup conflicts with a registered project. Preserve both records.")
    if data["directory"] is not None:
        if not folder.is_dir() or directory_key(folder) != data["directory"]:
            raise ValueError("Existing directory changed during setup.")
        mark(folder, pid)
    else:
        # Never adopt an unknown final directory. Create inside a unique private folder first.
        staging = check_path(PROJECTS / (".register-" + pid))
        if folder.exists():
            if (staging.exists() or not check_path(folder / ".media-project").is_file()):
                raise ValueError("Unexpected directory during setup. Preserve it for review.")
            candidate = folder
        else:
            staging.mkdir(exist_ok=True)
            candidate = staging
        if any(p.name not in {"assets","drafts",".media-project"} for p in candidate.iterdir()):
            raise ValueError("Unexpected files during setup. Manual review required.")
        if candidate == folder:
            mark(candidate, pid)
        for name in ("assets","drafts"):
            sub = check_path(candidate / name)
            if sub.exists() and (not sub.is_dir() or any(sub.iterdir())):
                raise ValueError("Unexpected files during setup. Manual review required.")
            if candidate == staging:
                sub.mkdir(exist_ok=True)
            elif not sub.is_dir():
                raise ValueError("Incomplete project layout. Preserve for review.")
        if candidate == staging:
            mark(staging, pid)
            if folder.exists():
                raise ValueError("Project directory already exists.")
            publish_path(staging, folder)
    db.execute("INSERT INTO projects VALUES (?,?,?,?,0,?)",
               (pid, folder.name, data["title"], label, data["created"]))
    return pid


def clear(thread, data):
    # Only after both project and conversation are committed. A lost response is safe to retry.
    if pending(thread) == data:
        check_path(PENDING / (token(thread) + ".json")).unlink()
