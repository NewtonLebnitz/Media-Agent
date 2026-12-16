import hashlib
import incidents
import json
import os
import re
import shutil
import tempfile
from datetime import datetime, timezone
from pathlib import Path
from time import sleep
from uuid import uuid4


ROOT = Path(__file__).resolve().parent.parent
PROJECTS = ROOT / "projects"
VERSION_ID = re.compile(r"v[0-9]{8}T[0-9]{12}Z-[0-9a-f]{12}")
IMAGE_SUFFIXES = {".png", ".jpg", ".jpeg", ".webp", ".tif", ".tiff", ".bmp"}
AV_SUFFIXES = {
    ".mp4", ".mov", ".mkv", ".webm", ".avi", ".m4v", ".mpg", ".mts",
    ".wav", ".mp3", ".m4a", ".aac", ".flac", ".ogg", ".opus", ".aif", ".aiff",
}


def sha256(path):
    with path.open("rb") as stream:
        return hashlib.file_digest(stream, "sha256").hexdigest()


def check_path(path):
    """Managed directories must not point through links, even into a sibling project."""
    if not path.is_relative_to(ROOT) or path.resolve() != path or path.is_junction() or path.is_symlink():
        raise ValueError(f"Unsafe managed path: {path.name}")
    if path.is_file():
        for delay in (0.04, 0.12, None):
            links = path.stat().st_nlink
            if links == 1:
                break
            if links != 0 or delay is None:
                raise ValueError(f"Linked project files are not supported. {path.name} (links={links})")
            # Windows may temporarily report unknown link metadata on a busy file.
            # Never accept a missing count. Re-check the identity before retrying.
            sleep(delay)
            if path.resolve() != path or path.is_junction() or path.is_symlink() or not path.is_file():
                raise ValueError(f"Managed file changed during check: {path.name}")
    return path


def local_file(value, project=None):
    original = Path(value).expanduser().absolute()
    if original.drive.startswith("\\\\"):
        raise ValueError("Expected a local drive path.")
    path = original.resolve(strict=True)
    if path.drive.startswith("\\\\"):
        raise ValueError("Expected a local drive path.")
    if project is not None:
        for item in (original, path):
            if item.is_relative_to(PROJECTS) and not item.is_relative_to(project.root):
                raise ValueError("Cannot use a file from another project.")
            if any(item.is_relative_to(project.root / d) for d in (".media_state",".media_backups",".media_library")):
                raise ValueError("Internal work records cannot be used as media.")
            if item.is_relative_to(ROOT / "workspace"):
                raise ValueError("Registry files cannot be used as media.")
        if path.stat().st_nlink != 1:
            raise ValueError("Linked inputs require a separate source file.")
    if not path.is_file():
        raise ValueError(f"Expected a local file: {path}")
    return path


class Project:
    def __init__(self, name):
        if not re.fullmatch(r"[^\W_][\w-]{0,63}", name):
            raise ValueError("Project names use up to 64 letters, digits, hyphens or underscores.")
        if Path(name).is_reserved():
            raise ValueError("Project name is reserved by Windows.")
        check_path(PROJECTS)
        self.root = check_path(PROJECTS / name.lower())
        self.versions = check_path(self.root / "versions")
        self.project_id = self.conversation_ref = None
        self.publication_guard = None
        self.job_options = {}
        self.publication = None

    def explicit(self, version):
        if not VERSION_ID.fullmatch(version):
            raise ValueError("Specify an explicit version ID from this project.")
        return self.get(version)

    def version_ids(self):
        if not self.versions.is_dir():
            return []
        return sorted(p.name for p in self.versions.iterdir()
                      if VERSION_ID.fullmatch(p.name) and p.is_dir())

    def history(self):
        return [self.get(name) for name in self.version_ids()]

    def get(self, version):
        if version == "latest":
            candidates = self.version_ids()
            if not candidates:
                raise ValueError("Project has no versions. Import a local media file first.")
            version = candidates[-1]
        if not VERSION_ID.fullmatch(version):
            raise ValueError(f"Invalid version ID: {version}")
        directory = check_path(self.versions / version)
        manifest = check_path(directory / "manifest.json")
        if not manifest.is_file():
            if directory.is_dir():
                incidents.report("manifest","missing",version=version)
            raise ValueError(f"Version does not exist: {version}")
        try:
            record = json.loads(manifest.read_text(encoding="utf-8"))
        except (json.JSONDecodeError, UnicodeDecodeError, OSError) as exc:
            incidents.fault(exc, "manifest", version=version)
            if isinstance(exc,OSError):
                raise
            raise ValueError("Unreadable version manifest. Preserve it and check diagnostics.") from exc
        except (RecursionError, ValueError) as exc:
            incidents.report("manifest","invalid_json",version=version)
            raise ValueError("Invalid version manifest. Preserve it and check diagnostics.") from exc
        if not isinstance(record, dict) or record.get("id") != version:
            incidents.reject("manifest","identity_mismatch","Manifest identity does not match its directory.",version)
        if self.project_id and record.get("project_id", self.project_id) != self.project_id:
            incidents.reject("manifest","identity_mismatch","Version belongs to a different project.",version)
        if not isinstance(record.get("operation"),str):
            incidents.reject("manifest","invalid_structure","Incomplete version manifest. Preserve it.",version)
        if any(k in record for k in ("job_id","work_id","task_id")) and not (
            isinstance(record.get("verification"),dict)
            and record["verification"].get("kind") in ("image","video","audio")
            and isinstance(record.get("sources"),list)
            and all(isinstance(s,dict) for s in record["sources"])
            and isinstance(record.get("sidecars"),list) and isinstance(record.get("sidecar_sha256"),dict)
            and all(isinstance(s,str) for s in record["sidecars"])
            and set(record["sidecars"])==set(record["sidecar_sha256"])
            and isinstance(record.get("parameters"),dict) and isinstance(record.get("details"),dict)
            and all(isinstance(record.get(k),str) for k in ("operation","artifact","sha256"))
            and ("job_id" not in record or isinstance(record["job_id"],str))
        ):
            incidents.reject("manifest","invalid_structure","Incomplete version manifest. Preserve it.",version)
        return record

    def artifact(self, record, name=None):
        name = record["artifact"] if name is None else name
        if (name not in [record["artifact"], *record["sidecars"]] or Path(name).name != name
                or name in (".", "..", "manifest.json") or ":" in name):
            raise ValueError("File is not part of this version.")
        root = check_path(self.versions / record["id"])
        return check_path(root / name)

    def source(self, version):
        record = self.get(version)
        path = self.artifact(record)
        if sha256(path) != record["sha256"]:
            incidents.reject("media","digest_mismatch",f"Version media was modified outside the agent: {record['id']}", record["id"])
        return path, {"version": record["id"], "sha256": record["sha256"]}

    def publish(self, operation, sources, parameters, suffix, build):
        import scheduler
        from verify import inspect_media
        from storage import preflight

        if self.publication_guard is None:
            raise ValueError("Publishing requires an active project binding.")
        incidents.phase("preflight")
        preflight(self, operation, sources, suffix)
        self.versions.mkdir(parents=True, exist_ok=True)
        import publication as pub
        with (tempfile.TemporaryDirectory(prefix=".stage-", dir=self.root) as staged,
              tempfile.TemporaryDirectory(prefix=".work-", dir=self.root) as scratch):
            stage = Path(staged)
            job = pub.reserve(self, operation, sources, parameters, stage, Path(scratch))
            incidents.phase("render", job["id"])
            if job["state"] in ("published", "conflict"):
                return pub.replay(self, job)
            try:
                scheduler.begin_build()
                output = stage / ("media" + suffix)
                sidecars, details = build(output, Path(scratch))
                incidents.phase("verify_output")
                scheduler.tick("checking_output")
                verification = inspect_media(output, decode=True)
                now = datetime.now(timezone.utc)
                version = now.strftime("v%Y%m%dT%H%M%S%fZ-") + uuid4().hex[:12]
                record = {
                    "id": version,
                    "job_id": job["id"],
                    "work_id": job["work"],
                    "base_revision": job["rev"],
                    "task_id": job["task"],
                    "project_id": self.project_id,
                    "conversation_ref": self.conversation_ref,
                    "created_utc": now.isoformat(),
                    "operation": operation,
                    "sources": sources,
                    "parameters": parameters,
                    "details": details,
                    "artifact": output.name,
                    "sha256": sha256(output),
                    "sidecars": sidecars,
                    "sidecar_sha256": {name: sha256(stage / name) for name in sidecars},
                    "verification": verification,
                }
                incidents.phase("write_manifest")
                pending = stage / "manifest.pending"
                pending.write_text(
                    json.dumps(record, ensure_ascii=False, indent=2) + "\n", encoding="utf-8"
                )
                incidents.phase("publish")
                scheduler.tick("publishing")
                pub.ready(self, job, version, sha256(pending))
                os.rename(pending, stage / "manifest.json")
                destination = self.versions / version
                for delay in (0.05, 0.1, 0.2, 0.4, 0.8, None):
                    try:
                        with pub.committing(self, job, version) as state:
                            check_path(self.versions)
                            if destination.exists():
                                raise ValueError("Version destination already exists.")
                            stage.rename(destination)
                        break
                    except OSError as error:
                        # Windows scanners can briefly hold newly written media open.
                        if delay is None or getattr(error, "winerror", None) not in {5, 32, 33} or destination.exists():
                            raise
                        sleep(delay)
                self.publication = {"job": job["id"], "state": state, "reused": False}
            except (Exception, KeyboardInterrupt):
                pub.failed(self, job)
                raise
        return record

    def import_file(self, path):
        suffix = path.suffix.lower()
        if suffix not in IMAGE_SUFFIXES | AV_SUFFIXES:
            raise ValueError(f"Unsupported media extension: {suffix}")
        digest = sha256(path)

        def build(output, work):
            shutil.copyfile(path, output)
            if sha256(output) != digest:
                raise ValueError("Source changed during import. Retry after it stops changing.")
            return [], {}

        return self.publish("import", [{"path": str(path), "sha256": digest}], {}, suffix, build)

    def rollback(self, version):
        from workflow import connect, get
        key = self.job_options.get("work")
        with connect(self) as db:
            previous = get(db, "works", key)["working"] if key else None
        old = self.get(version)
        source = self.artifact(old)

        def build(output, work):
            shutil.copyfile(source, output)
            for name in old["sidecars"]:
                shutil.copyfile(self.artifact(old, name), output.parent / name)
                if sha256(output.parent / name) != old["sidecar_sha256"][name]:
                    raise ValueError(f"Version sidecar was modified: {name}")
            if sha256(output) != old["sha256"]:
                raise ValueError("Version media was modified outside the agent.")
            return old["sidecars"], {}

        return self.publish(
            "rollback", [{"version": old["id"], "sha256": old["sha256"]}],
            {"from": previous, "restore": old["id"]}, source.suffix, build,
        )
