"""Offline CLI checks against a fixed, public Go source snapshot. No provider."""

import hashlib
import json
from pathlib import Path
import resource
import shutil
import subprocess
import sys
import tempfile
import time


def tree(root):
    return {str(p.relative_to(root)): hashlib.sha256(p.read_bytes()).hexdigest()
            for p in root.rglob("*") if p.is_file()}


def main(cli, old_cli, fixture, scratch):
    calls = 0
    state = scratch / "state"
    state.mkdir()

    def run(*args, data="", refused=False, legacy=False, raw=False):
        nonlocal calls
        calls += 1
        proc = subprocess.run([old_cli if legacy else cli, *args], cwd=state,
                              input=data, capture_output=True, text=True, timeout=10)
        assert proc.returncode == (2 if refused else 0), (args[0], proc.stderr)
        if refused:
            assert not proc.stdout
        if raw:
            return proc.stdout
        return json.loads(proc.stdout or "{}")

    def explore(*args, **kw):
        return run("explore", *args, **kw)

    def key(v):
        return v["ID"], v["Head"]

    def step(v, num, **act):
        return explore("step", *key(v), f"{num:032x}", data=json.dumps(act))

    explore("init")
    before = tree(state)
    run("list", legacy=True, refused=True)
    run("trial", legacy=True, refused=True)
    run("list", refused=True)
    assert tree(state) == before
    explore("start", str(state), "manual", data="wrong root", refused=True)

    root = scratch / "working tree"
    root.mkdir()
    for p in fixture.glob("*.go"):
        shutil.copyfile(p, root / p.name)
    assert len(tree(root)) == 34
    query = "batch closed or insufficient"
    for case in ("original", "renamed", "changed", "again"):
        if case == "renamed":
            (root / "rules").mkdir()
            (root / "gateway.go").rename(root / "rules" / "entry.go")
            (root / "budget.go").rename(root / "quota.go")
        if case == "changed":
            p = root / "quota.go"
            p.write_text(p.read_text().replace("left.OutputTokens >= maxOutput", "left.OutputTokens >= 777"))
        original = tree(root)
        begin = time.monotonic()
        start = explore("start", str(root), "trace", data=query)
        assert start["Files"] == 34 and start["NetworkRequests"] == 0
        done = explore("run", *key(start))
        report = explore("review", done["ID"])
        assert not report["BehaviorVerified"] and done["Phase"] == "reported"
        assert not done.get("Pending") and done["NetworkRequests"] == 0
        assert 0 < done["Steps"] <= 12 and done["Spent"]["Bytes"] <= 8 << 20
        found = {}
        for item in report["Evidence"]:
            ev = item["Evidence"]
            source = root / ev["Path"]
            assert ev["Hash"] == original[ev["Path"]]
            assert item["Lines"] == source.read_text().splitlines()[ev["First"] - 1:ev["Last"]]
            found.setdefault(ev["Path"], []).extend(item["Lines"])
        text = "\n".join(line for lines in found.values() for line in lines)
        assert query in text and "left.OutputTokens >= " in text, sorted(found)
        assert ("left.OutputTokens >= 777" in text) == (case in ("changed", "again"))
        assert done["Steps"] < 12 and done["Spent"]["Files"] < 177
        if case in ("original", "renamed"):
            assert "maxOutput = 512" in " ".join(text.split()), sorted(found)
        assert tree(root) == original
        elapsed = time.monotonic() - begin
        print("TRACE", case, "sources", sorted(found), "steps", done["Steps"],
              "scanned", done["Spent"], "wall_ms", round(elapsed * 1000))
        explore("run", *key(start), refused=True)

    q = explore("start", str(root), "manual", data="private goal")
    first = step(q, 1, name="grep", query=query)
    hit = first["Page"]["Items"][0]
    assert hit["Path"] == "rules/entry.go"
    result = step(first["Status"], 2, name="read", file=hit["File"], start=hit["Line"], count=1)
    assert query in result["Page"]["Items"][0]["Text"]
    assert len(json.dumps(result["Page"], separators=(",", ":")).encode()) <= 4096
    ask = explore("ask", *key(result["Status"]), data="Which balance?")
    answer = explore("answer", *key(ask), data="output balance")
    explore("answer", *key(ask), data="stale", refused=True)
    finish = explore("finish", *key(answer), data="Need remaining output allowance for a specific diagnosis.")
    assert "private goal" not in json.dumps(finish)
    assert len(explore("review", finish["ID"])["Evidence"]) == 1
    p = root / "rules" / "entry.go"
    p.write_text("package changed\n")
    explore("review", finish["ID"], refused=True)
    assert explore("status", finish["ID"]) == finish
    old = state
    state = scratch / "legacy"
    state.mkdir()
    run("init", legacy=True)
    legacy_task = run("trial", legacy=True)["Task"]
    legacy_preview = run("preview", legacy_task["ID"], legacy_task["Head"], legacy=True)
    assert run("preview", legacy_task["ID"], legacy_task["Head"])["SHA256"] == legacy_preview["SHA256"]
    explore("status", legacy_task["ID"], refused=True)
    peak = resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss
    size = cli.stat().st_size
    print("EXPLORE", calls, "CLI calls, peak_child_KiB", peak, "binary_bytes", size,
          "state_bytes", sum(p.stat().st_size for p in old.rglob("*") if p.is_file()))
    assert size <= 15 << 20 and peak <= 128 << 10


if __name__ == "__main__":
    if not __debug__ or len(sys.argv) != 4:
        raise SystemExit("Pass the new CLI, previous CLI and pinned public Go directory.")
    with tempfile.TemporaryDirectory(prefix="explore-") as tmp:
        main(*(Path(arg).resolve(strict=True) for arg in sys.argv[1:]), Path(tmp))
