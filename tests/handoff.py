"""Exercise project handoffs with a fresh CLI process on each call."""

import json
import subprocess
from pathlib import Path

from lab import env_for, stage, temporary


def run(*args, fails=False, thread=None):
    key = thread or (args[1] if len(args) > 1 else None)
    result = subprocess.run(
        [*CLI, *args], env=env_for(key), timeout=15,
        cwd=ROOT, capture_output=True, encoding="utf-8",
    )
    if fails:
        assert result.returncode and "Traceback" not in result.stderr, result
        return result.stderr
    assert result.returncode == 0, result.stderr
    return json.loads(result.stdout)


def check():
    global CLI, ROOT
    with temporary() as name:
        ROOT = Path(name)
        CLI = stage(ROOT)
        first, second = "chat-a", "chat-b"
        for thread in (first, second):
            run("project", "create", thread, thread=thread)
        folder, b = ROOT / "projects" / first, ROOT / "projects" / second
        assert run("resume", first)["notes"] == {}
        run("note", first, "brief", "展示人物思考过程。")
        run("note", first, "analysis", "停顿出现在回答之前。")
        run("note", first, "plan", "待讨论，考虑压缩停顿。")
        run("note", first, "decisions", "保留关键停顿。")
        run("note", first, "decisions", "不删限定词。")
        run("note", second, "brief", "另一个客户的内容")
        assert run("resume", second)["latest_published"] is None
        assert not (folder / "versions").exists()
        assert not (Path(b) / "plan.md").exists()
        run("resume", "../projects", fails=True, thread=first)
        run("note", first, "brief", "  ", fails=True)
        run("note", first, "feedback", "错版", "--version", "latest", fails=True)
        assert not (folder / "feedback.md").exists()

        # Exercise version references without invoking any model or renderer.
        versions = folder / "versions"
        ids = ["v20261212T070000000000Z-000000000001", "v20261212T080000000000Z-000000000002"]
        for version in ids:
            path = versions / version
            path.mkdir(parents=True)
            (path / "manifest.json").write_text(
                json.dumps({"id": version, "operation": "test"}), encoding="utf-8")
        run("note", first, "feedback", "选第一版", "--version", ids[0])
        run("note", first, "review", "第二版待核对", "--version", ids[1])
        run("note", second, "review", "跨项目", "--version", ids[0], fails=True)
        assert not (Path(b) / "review.md").exists()
        old = {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()}
        assert {first, second} <= {item["project"] for item in run("resume")["projects"]}
        state = run("resume", first)
        assert state["version_count"] == 2 and state["latest_published"]["id"] == ids[1]
        notes = state["notes"]
        assert len(notes) == 6 and ids[0] in notes["feedback"] and ids[1] in notes["review"]
        assert "另一个客户" not in str(notes)
        assert "待讨论" in notes["plan"] and "待讨论" not in notes["decisions"]
        assert "保留关键停顿" in notes["decisions"] and "不删限定词" in notes["decisions"]
        assert old == {p: p.read_bytes() for p in folder.rglob("*") if p.is_file()}
    print("OK: fresh processes, six note types, project isolation, version checks, read-only resume")


if __name__ == "__main__":
    check()
