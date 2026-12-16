"""On-demand capacity checks for the selected local project only."""
import shutil
from store import check_path

RESERVE = 64 * 1024 * 1024


def ensure_space(folder, estimate):
    free = shutil.disk_usage(folder).free
    if free < RESERVE + estimate:
        import incidents
        incidents.report("filesystem","insufficient_reserve",free_bytes=free,required_bytes=RESERVE+estimate)
        raise ValueError(f"Insufficient disk space: free {free}, estimated {estimate}, reserve {RESERVE} bytes.")
    return free


def identity(folder):
    info = check_path(folder).stat()
    return info.st_dev, info.st_ino, getattr(info, "st_birthtime_ns", 0)


def check_mount(project):
    if (identity(project.root), identity(project.root / ".media-project")) != project.mount:
        raise ValueError("Project drive or directory changed. Reconnect and check project status.")


def preflight(project, operation, sources, suffix):
    check_mount(project)
    estimate = 0
    for source in sources:
        if "version" in source:
            item = project.explicit(source["version"])
            size = project.artifact(item).stat().st_size
            info = item.get("verification",{})
            if operation == "rollback":
                size += sum(project.artifact(item, name).stat().st_size for name in item["sidecars"])
            elif suffix == ".png":
                size = max(size, int(info.get("width",0))*int(info.get("height",0))*8)
            elif suffix == ".wav":
                size = max(size,int(info.get("seconds",0)*192000))
            else:
                size *= 2
            estimate += size
        elif "path" in source:
            from pathlib import Path
            estimate += Path(source["path"]).stat().st_size
    ensure_space(project.root, estimate)


def usage(project):
    check_mount(project)
    logical = 0
    count = 0
    for version in project.version_ids():
        record=project.get(version)
        logical += check_path(project.versions / version / "manifest.json").stat().st_size
        for filename in [record["artifact"],*record["sidecars"]]:
            logical += project.artifact(record,filename).stat().st_size
        count += 1
    folder=check_path(project.root/".media_state")
    db=check_path(folder/"work.sqlite3")
    free=shutil.disk_usage(project.root).free
    return dict(versions=count,version_bytes=logical,free_bytes=free,reserve_bytes=RESERVE,
                work_db_bytes=db.stat().st_size if db.exists() else 0,
                projected_bytes_for_100_similar_versions=round(100*logical/count) if count else None)
