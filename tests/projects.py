"""Serial low-cost CLI tests. No Codex chats, real projects or model processes."""

import json
import os
import sqlite3
import subprocess
from pathlib import Path

from PIL import Image

from lab import env_for, stage, temporary


def check(directory):
    root = Path(directory)
    cli = stage(root)
    projects = root / "projects"
    db = root / "workspace" / "registry.sqlite3"
    counts = {"success": 0, "expected_refusal": 0}

    def call(thread, *args, error=None):
        result = subprocess.run([*cli, *map(str, args)], cwd=root, env=env_for(thread),
                                capture_output=True, encoding="utf-8", timeout=15)
        if error:
            assert result.returncode and error in result.stderr and "Traceback" not in result.stderr, (
                args, result.stderr)
            counts["expected_refusal"] += 1
            return
        assert result.returncode == 0, (args, result.stderr)
        counts["success"] += 1
        return json.loads(result.stdout)

    a, b, c = "mock-a", "mock-b", "mock-c"
    (projects / "legacy").mkdir()
    (projects / "legacy" / "brief.md").write_text("旧记录", encoding="utf-8")
    (projects / "qa-sample").mkdir()
    index = call(None, "project", "list")
    assert len(index["projects"]) == index["possible_tests"] == 1
    assert not db.exists()
    call(None, "project", "open", "legacy", error="No Codex thread")
    call(a, "project", "open", "不存在", error="Unknown project")
    assert not call(a, "project", "status")["bound"]
    call(None, "--session", "shell", "project", "open", "legacy")
    assert call(None, "--session", "shell", "resume")["notes"]["brief"] == "旧记录"
    call(a, "--session", "shell", "resume", error="Cannot replace")
    call(a, "note", "legacy", "brief", "禁止", error="No project bound")
    call(a, "project", "create", "../outside", error="Invalid")
    call(a, "project", "create", "legacy", error="already exists")
    call(a, "project", "create", "qa-sample", error="collides")
    assert not call(a, "project", "status")["bound"]
    first = call(a, "project", "create", "甲片")
    assert (projects / "甲片" / "assets").is_dir() and (projects / "甲片" / "drafts").is_dir()
    second = call(b, "project", "create", "乙片")
    assert first["id"] != second["id"]
    call(a, "project", "open", "乙片", error="already bound")
    call(a, "project", "create", "未创建", error="already bound")
    assert not (projects / "未创建").exists()
    call(a, "project", "rename", "@", "乙片", error="already uses")
    call(a, "project", "rename", "@", "第一部 作品")
    assert call(c, "project", "open", "第一部 作品")["id"] == first["id"]
    assert call(a, "project", "open", first["id"])["id"] == first["id"]
    call(a, "note", "@", "brief", "甲的需求")
    call(b, "note", "@", "brief", "乙的需求")
    call(a, "note", "乙片", "brief", "错误", error="already bound")
    call(b, "resume", first["id"], error="already bound")
    outputs = []
    for thread, key, rgb in [(a, "甲片", (23, 64, 98)), (b, "乙片", (230, 20, 40))]:
        item = projects / key / "同名.png"
        Image.new("RGB", (12, 10), rgb).save(item)
        result = call(thread, "import", key, item)
        assert item.read_bytes() == Path(result["path"]).read_bytes()
        outputs.append(result)
    one, two = outputs
    version = one["version"]["id"]
    assert one["version"]["project_id"] == first["id"]
    assert one["version"]["conversation_ref"] == first["conversation_ref"]
    call(a, "probe", two["path"], error="another project")
    call(a, "import", "@", two["path"], error="another project")
    call(a, "text", "@", "--from", version, "--text", "x", "--font", two["path"],
         error="another project")
    foreign_srt = projects / "乙片" / "drafts" / "字幕.srt"
    foreign_srt.write_text("1\n00:00:00,000 --> 00:00:01,000\n测试", encoding="utf-8")
    call(a, "captions", "@", "--from", version, "--srt", foreign_srt, error="another project")
    call(a, "show", "@", "--from", two["version"]["id"], error="does not exist")
    call(c, "crop", "@", "--rect", 1, 1, 5, 5, error="explicit version")
    call(c, "project", "checkpoint", "@", "不接受", "--version", "latest", error="explicit version")
    call(a, "project", "checkpoint", "@", "甲确定保留原图", "--version", version)
    cropped = call(c, "crop", "@", "--from", version, "--rect", 1, 1, 5, 5)
    with Image.open(cropped["path"]) as image:
        assert image.size == (5, 5) and image.getpixel((0, 0))[:3] == (23, 64, 98)
    state = call(c, "resume")
    assert state["latest_published"]["id"] == cropped["version"]["id"]
    assert state["recent_checkpoints"][0]["version"] == version
    assert call(c, "project", "log")["checkpoints"] == state["recent_checkpoints"]
    seq = state["recent_checkpoints"][0]["seq"]
    assert not call(c, "project", "log", "--before", seq)["checkpoints"]
    assert {x["thread_id"] for x in state["conversations"]} == {a, c}
    assert state["version_count"] == 2 and "乙的需求" not in str(state)
    assert not call(b, "resume")["recent_checkpoints"]
    call(c, "project", "archive", "@")
    assert call(a, "resume")["archived"]
    call(a, "note", "@", "plan", "更改", error="read-only")
    call(a, "rollback", "@", version, error="read-only")
    assert all(p["id"] != first["id"] for p in call(b, "project", "list")["projects"])
    assert call(b, "project", "list", "--all")["archived"][0]["id"] == first["id"]
    call(a, "project", "restore", "@")
    assert call(c, "project", "status")["archived"] is False
    # Fail closed on a shared file and on a manifest that identifies another project.
    hardlink = projects / "甲片" / "链接.png"
    try:
        os.link(two["path"], hardlink)
    except OSError as error:
        if getattr(error, "winerror", 0) not in (1, 50):
            raise
        counts["hardlink"] = "not supported on this volume"
    else:
        call(a, "import", "@", hardlink, error="Linked inputs")
    marker = projects / "乙片" / ".media-project"
    marker.write_text(first["id"], encoding="ascii")
    call(b, "note", "@", "brief", "不要写入", error="identity changed")
    assert "不要写入" not in (projects / "乙片" / "brief.md").read_text("utf-8")
    broken = Path(cropped["path"]).with_name("manifest.json")
    model = json.loads(broken.read_text(encoding="utf-8"))
    model["project_id"] = second["id"]
    broken.write_text(json.dumps(model), encoding="utf-8")
    call(a, "show", "@", error="different project")
    with sqlite3.connect(db) as con:
        assert con.execute("PRAGMA integrity_check").fetchone()[0] == "ok"
        assert not con.execute("PRAGMA foreign_key_check").fetchall()
    con.close()
    print(json.dumps({**counts, "registry_bytes": db.stat().st_size, "integrity": "ok"}))


if __name__ == "__main__":
    with temporary() as directory:
        check(directory)
