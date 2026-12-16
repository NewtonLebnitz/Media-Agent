"""Small, project-local handoff notes shared by independent Codex sessions."""

from datetime import datetime, timezone

from store import PROJECTS


SECTIONS = {
    "brief": "Project goals and progress",
    "analysis": "Media observations",
    "plan": "Plans and open questions",
    "decisions": "Decisions and reasons",
    "feedback": "Feedback by version",
    "review": "Review results and limits",
}


def note_path(project, section):
    if section not in SECTIONS:
        raise ValueError("Unknown project note type.")
    path = project.root / f"{section}.md"
    if (PROJECTS.is_symlink() or PROJECTS.is_junction() or project.root.is_symlink()
            or project.root.is_junction() or path.is_symlink() or path.is_junction()):
        raise ValueError("Project notes cannot use redirected directories or files.")
    if path.exists() and (not path.is_file() or path.stat().st_nlink != 1):
        raise ValueError("Expected an independent project note file.")
    return path


def append_note(project, section, text, version=None):
    path = note_path(project, section)
    if not text.strip():
        raise ValueError("Empty project note.")
    if version:
        project.explicit(version)
    stamp = datetime.now(timezone.utc).isoformat(timespec="seconds")
    heading = f"## {stamp}" + (f" · {version}" if version else "")
    if project.conversation_ref:
        heading += f" · {project.conversation_ref[:12]}"
    with path.open("a", encoding="utf-8") as stream:
        prefix = "\n" if stream.tell() else f"# {SECTIONS[section]}\n\n"
        stream.write(f"{prefix}{heading}\n\n{text.strip()}\n")
    return {"project": project.root.name, "path": str(path), "version": version}


def resume(project):
    if not project.root.is_dir():
        raise ValueError(f"Unknown project: {project.root.name}. Run media resume to list projects.")
    notes = {}
    for section in SECTIONS:
        path = note_path(project, section)
        if path.is_file():
            with path.open(encoding="utf-8-sig") as stream:
                text = stream.read(16001)
                if len(text) > 16000:
                    stream.seek(max(0, path.stat().st_size - 12000))
                    tail = stream.buffer.read(12000).decode("utf-8", errors="replace")
                    text = text[:4000] + "\n… See the original file for the omitted section …\n" + tail
                notes[section] = text
    versions = project.version_ids()
    latest = project.get(versions[-1]) if versions else None
    return {
        "project": project.root.name, "notes": notes, "version_count": len(versions),
        "latest_published": {k: latest[k] for k in ("id", "operation")} if latest else None,
    }
