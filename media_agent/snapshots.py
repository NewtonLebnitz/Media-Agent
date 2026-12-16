"""Verified local work-database copies. No global registry or media restore."""
import hashlib
import json
import re
import sqlite3
import tempfile
from contextlib import closing
from pathlib import Path
from uuid import uuid4

import workflow
import edition_schema
from registry import now
from storage import check_mount, ensure_space
from store import check_path, sha256


def location(project):
    return check_path(project.root / ".media_backups")


def active(project):
    return check_path(check_path(project.root / ".media_state") / "work.sqlite3")


def check_db(db, project):
    db.execute("PRAGMA trusted_schema=OFF")
    if db.execute("PRAGMA integrity_check").fetchone()[0] != "ok" or db.execute("PRAGMA foreign_key_check").fetchone():
        raise ValueError("Inconsistent snapshot database.")
    schema = edition_schema.schema(db)
    if schema not in (1, 2):
        raise ValueError("Unexpected work database schema.")
    if [row[0] for row in db.execute("SELECT project_id FROM identity")] != [project.project_id]:
        raise ValueError("Backup belongs to a different project.")
    if db.execute("SELECT 1 FROM jobs WHERE state IN ('running','ready') LIMIT 1").fetchone():
        raise ValueError("Unresolved job. Inspect recovery before backing up.")
    return {t:db.execute(f"SELECT count(*) FROM {t}").fetchone()[0]
            for t in ("works","marks","tasks","steps","jobs") + (edition_schema.TABLES if schema == 2 else ())}


def verify_file(path, project):
    with closing(sqlite3.connect(path.as_uri()+"?mode=ro&immutable=1",uri=True,timeout=2)) as db:
        return check_db(db, project)


def inventory(project):
    h=hashlib.sha256()
    versions=project.version_ids()
    for version in versions:
        folder=check_path(project.versions/version)
        h.update(version.encode())
        h.update(sha256(check_path(folder/"manifest.json")).encode())
    return {"count":len(versions), "manifest_index":h.hexdigest()}


def create(project):
    with project.publication_guard():
        src=active(project)
        if not src.is_file():
            raise ValueError("No work database to back up.")
        ensure_space(project.root,src.stat().st_size*2)
        folder=location(project)
        folder.mkdir(exist_ok=True)
        with tempfile.TemporaryDirectory(dir=folder,prefix=".writing-") as name:
            stage=Path(name)
            output=stage/"work.sqlite3"
            with workflow.connect(project) as source:
                counts=check_db(source,project)
                with closing(sqlite3.connect(output)) as dest:
                    source.backup(dest)
            if verify_file(output,project) != counts:
                raise ValueError("Backup verification failed.")
            info={"project_id":project.project_id,"created":now(),"sha256":sha256(output),
                  "counts":counts,"versions":inventory(project),"bytes":output.stat().st_size}
            import library_archive
            info["library"],legacy=library_archive.capture(project,stage)
            metadata=stage/"backup.json"
            metadata.write_text(json.dumps(info,sort_keys=True),encoding="utf-8")
            key="b_"+sha256(metadata)
            check_mount(project)
            target=check_path(folder/key)
            if target.exists():
                raise ValueError("Backup already exists.")
            stage.rename(target)
            # First verified backup establishes the baseline for pre-2.1.7 histories.
            for version,name in legacy:
                library_archive.notes.mark(project,version,name)
        return {"id":key,**info}


def read(project,key):
    if not re.fullmatch(r"b_[0-9a-f]{64}",key):
        raise ValueError("Invalid backup ID.")
    folder=check_path(location(project)/key)
    manifest=check_path(folder/"backup.json")
    if not manifest.is_file() or manifest.stat().st_size>4096 or sha256(manifest)!=key[2:]:
        raise ValueError("Missing or altered backup metadata.")
    info=json.loads(manifest.read_bytes())
    db=check_path(folder/"work.sqlite3")
    if info["project_id"]!=project.project_id or info["sha256"]!=sha256(db):
        raise ValueError("Backup project or digest mismatch.")
    if verify_file(db,project)!=info["counts"]:
        raise ValueError("Unexpected snapshot counts.")
    return db,info


def plan(project,key):
    db,info=read(project,key)
    if inventory(project)!=info["versions"]:
        raise ValueError("Published versions changed since backup. Manual review required.")
    live=active(project)
    for suffix in ("-wal","-shm","-journal"):
        if check_path(live.with_name(live.name+suffix)).exists():
            raise ValueError("Unresolved SQLite sidecar. Preserve all files.")
    if live.exists():
        # Never replace a readable database, including a different identity or a newer schema.
        try:
            with closing(sqlite3.connect(live.as_uri()+"?mode=ro",uri=True,timeout=2)) as conn:
                conn.execute("PRAGMA trusted_schema=OFF")
                if live.stat().st_size and conn.execute("PRAGMA integrity_check").fetchone()[0]=="ok":
                    raise ValueError("Healthy database protected. No restore performed.")
        except sqlite3.DatabaseError as exc:
            if getattr(exc,"sqlite_errorcode",None) not in (sqlite3.SQLITE_CORRUPT,sqlite3.SQLITE_NOTADB):
                raise
        previous=sha256(live)
    else:
        previous="missing"
    token=hashlib.sha256((key+project.project_id+previous).encode()).hexdigest()
    return db,info,previous,token


def restore(project,key,apply):
    with project.publication_guard():
        source,info,previous,token=plan(project,key)
        if not apply:
            return {"dry_run":True,"id":key,"previous":previous,"token":token,**info}
        if apply!=token:
            raise ValueError("Restore plan changed. Inspect again.")
        ensure_space(project.root,info["bytes"]*2)
        live=active(project)
        live.parent.mkdir(exist_ok=True)
        with tempfile.TemporaryDirectory(dir=live.parent,prefix=".restore-") as name:
            staging=Path(name)/"work.sqlite3"
            with closing(sqlite3.connect(source.as_uri()+"?mode=ro&immutable=1",uri=True)) as src:
                with closing(sqlite3.connect(staging)) as dest:
                    src.backup(dest)
            if verify_file(staging,project)!=info["counts"]:
                raise ValueError("Staging verification failed.")
            check_mount(project)
            if plan(project,key)[3]!=token:
                raise ValueError("Restore plan changed. Inspect again.")
            saved=None
            if previous!="missing":
                saved=check_path(live.parent/("preserved-"+uuid4().hex+".sqlite3"))
                live.rename(saved)
            try:
                if live.exists():
                    raise ValueError("Database appeared during restore. Preserve the copies.")
                staging.rename(live)
            except (OSError,ValueError):
                if saved and not live.exists():
                    saved.rename(live)
                raise
            return {"restored":key,"preserved":saved.name if saved else None,
                    "counts":verify_file(live,project),"analysis_restored":False}


def handle(project,opts):
    if opts.action in ("restore-library","seal-library"):
        import library_archive
        return library_archive.restore(project,opts)
    if opts.action=="upgrade":
        return edition_schema.upgrade(project, opts.apply)
    if opts.action=="backup":
        return create(project)
    if opts.action=="list":
        folder=location(project)
        return sorted(p.name for p in folder.iterdir() if re.fullmatch(r"b_[0-9a-f]{64}",p.name)) if folder.exists() else []
    if opts.action=="verify":
        import library_archive
        db,info=read(project,opts.backup)
        library_archive.verify(db.parent,info.get("library"),project)
        info["analysis_included"]="library" in info
        return {"verified":opts.backup,**info,"same_versions":info["versions"]==inventory(project)}
    return restore(project,opts.backup,opts.apply)
