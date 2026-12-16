"""Read-only by default. Only finalize journaled builds or remove enumerated stale scratch files."""
import hashlib
import incidents
import json
import os
import re
import time

from publication import committing, directory_key
from registry import now
from store import VERSION_ID, check_path, sha256
from verify import inspect_media
from workflow import connect, get, rows


def process_state(pid):
    # Never signal a process. An inaccessible or recycled PID blocks cleanup.
    if not 0 < pid < 2**32:
        return "unknown"
    if os.name == "nt":
        import ctypes
        from ctypes import wintypes
        lib = ctypes.WinDLL("kernel32", use_last_error=True)
        lib.OpenProcess.argtypes = [wintypes.DWORD, wintypes.BOOL, wintypes.DWORD]
        lib.OpenProcess.restype = wintypes.HANDLE
        handle = lib.OpenProcess(0x00100000, False, pid)
        if not handle:
            return "gone" if ctypes.get_last_error() == 87 else "unknown"
        try:
            code = lib.WaitForSingleObject(wintypes.HANDLE(handle), 0)
            return {0: "gone", 258: "active"}.get(code, "unknown")
        finally:
            lib.CloseHandle(wintypes.HANDLE(handle))
    return "active" if os.path.isdir(f"/proc/{pid}") else "gone" if os.path.isdir("/proc") else "unknown"


def locations(project, job):
    for key, prefix in (("stage", ".stage-"), ("scratch", ".work-")):
        name = job[key]
        if not re.fullmatch(re.escape(prefix) + "[a-z0-9_]{8}", name):
            raise ValueError("Unexpected temporary name. Preserve the directory.")
        folder = check_path(project.root / name)
        if folder.exists() and directory_key(folder) != job[key + "_key"]:
            raise ValueError("Temporary directory identity changed. Preserve it for review.")
        yield folder


def inspect(project):
    with connect(project) as db:
        pending = rows(db, "SELECT * FROM jobs WHERE state IN ('running','ready') ORDER BY changed DESC")
        owned = {}
        for job in rows(db, "SELECT id,stage,scratch FROM jobs"):
            owned[job["stage"]] = owned[job["scratch"]] = job["id"]
    reports = []
    for job in pending:
        owner = process_state(job["pid"])
        status = "active_or_unknown"
        if owner == "gone":
            status = "interrupted"
            if job["version"] and VERSION_ID.fullmatch(job["version"]):
                if check_path(project.versions / job["version"]).is_dir():
                    status = "published_unrecorded"
                elif any((next(locations(project, job)) / name).is_file()
                         for name in ("manifest.json", "manifest.pending")):
                    status = "staged_unrecorded"
        reports.append({"job": job["id"], "operation": job["operation"], "version": job["version"],
                        "ticket": job["ticket"], "work": job["work"], "task": job["task"],
                        "process": owner, "status": status})
    temporary = [{"name": path.name, "job": owned.get(path.name)} for path in project.root.iterdir()
                 if path.name.startswith((".stage-", ".work-"))]
    return {"pending": reports, "temporary": temporary}


def verified_candidate(project, job, digest_file=sha256):
    """Verify the journaled files without decoding, moving or registering a result."""
    incidents.phase("verify_pending",job["id"])
    version = job["version"]
    if job["state"] != "ready" or not version or not VERSION_ID.fullmatch(version):
        raise ValueError("No verified publication to recover.")
    staged = next(locations(project, job))
    dest = check_path(project.versions / version)
    if staged.exists() == dest.exists():
        raise ValueError("Missing or ambiguous publication. Preserve all files.")
    folder = dest if dest.exists() else staged
    manifest = check_path(folder / "manifest.json")
    if folder == staged and not manifest.exists():
        manifest = check_path(folder / "manifest.pending")
    if sha256(manifest) != job["digest"]:
        incidents.reject("manifest","digest_mismatch","Publication manifest changed.",version)
    record = json.loads(manifest.read_text(encoding="utf-8"))
    if (record.get("job_id") != job["id"] or record.get("id") != version
            or record.get("project_id") != project.project_id or record.get("work_id") != job["work"]):
        raise ValueError("Publication identity mismatch.")
    files = {record["artifact"]: record["sha256"], **record["sidecar_sha256"]}
    if {p.name for p in folder.iterdir()} != set(files) | {manifest.name}:
        raise ValueError("Unexpected files in the publication.")
    for name, digest in files.items():
        if (folder / name).parent != folder or digest_file(check_path(folder / name)) != digest:
            incidents.reject("media" if name==record["artifact"] else "attachment",
                             "digest_mismatch","Publication media or subtitle changed.",version)
    return record, staged, dest, folder, manifest


def finish(project, job):
    version = job["version"]
    record, staged, dest, folder, manifest = verified_candidate(project,job)
    incidents.phase("recovery_decode")
    inspect_media(folder / record["artifact"], decode=True)
    with committing(project, job, version) as state:
        if folder == staged:
            if dest.exists():
                raise ValueError("Destination now exists.")
            if manifest.name == "manifest.pending":
                os.rename(manifest, staged / "manifest.json")
            staged.rename(dest)
    return {"version": version, "job": job["id"], "state": state, "working_changed": False}


def inventory(project, job):
    stage, scratch = locations(project, job)
    files, folders = [], []
    for folder in (stage, scratch):
        if not folder.exists():
            continue
        if not folder.is_dir():
            raise ValueError("Unexpected temporary path.")
        folders.append(folder)
        for entry in sorted(folder.iterdir()):
            item = check_path(entry)
            allowed = (re.fullmatch(r"media\.[a-z0-9]+|captions\.(srt|vtt)|manifest\.pending", item.name)
                       if folder == stage else item.name in
                       {"source.png", "graph.txt", "compatible.mp4", "edit.py", "result.png", "crop.json"})
            if not allowed or not item.is_file() or item.is_symlink() or item.is_junction():
                raise ValueError("Unexpected temporary content. Preserve the entire directory.")
            files.append(item)
    listing = []
    for item in folders + files:
        stat = item.stat()
        if time.time() - stat.st_mtime < 300:
            raise ValueError("Recent temporary content. Wait at least five minutes.")
        listing.append([str(item.relative_to(project.root)), stat.st_size, stat.st_mtime_ns, stat.st_ino])
    token = hashlib.sha256(json.dumps([project.project_id, job["id"], listing]).encode()).hexdigest()
    return token, listing, folders, files


def handle(project, opts):
    if opts.action == "inspect":
        return inspect(project)
    with connect(project) as db:
        job = get(db, "jobs", opts.job)
    if process_state(job["pid"]) != "gone":
        raise ValueError("Process still active or unknown. No changes made.")
    if opts.action == "finish":
        return finish(project, job)
    stage, scratch = locations(project, job)
    only_scratch = (job["state"] in ("published", "conflict") and not stage.exists()
                    and scratch.is_dir())
    if not only_scratch and (job["state"] not in ("running", "failed") or job["version"]):
        raise ValueError("Completed or recoverable results are protected.")
    token, listing, folders, files = inventory(project, job)
    if not opts.apply:
        return {"dry_run": True, "token": token, "items": listing,
                "bytes": sum(p.stat().st_size for p in files)}
    with connect(project, True) as db:
        current = get(db, "jobs", opts.job)
        if (current != job or token != opts.apply or inventory(project, job)[0] != token
                or process_state(job["pid"]) != "gone"):
            raise ValueError("Cleanup plan changed. Inspect again.")
        for path in files:
            check_path(path).unlink()
        for path in folders:
            check_path(path).rmdir()
        if not only_scratch:
            db.execute("UPDATE jobs SET state='discarded',changed=? WHERE id=?", (now(), job["id"]))
    return {"cleaned": job["id"], "files": len(files), "directories": len(folders)}
