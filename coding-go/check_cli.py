"""Run the compiled CLI on synthetic fixtures with the Python standard library."""

import hashlib
import json
from pathlib import Path
import subprocess
import sys
import tempfile


def key(result):
    return result["Task"]["ID"], result["Task"]["Head"]


def check(executable, workspace):
    calls = []

    def run(*args, refused=False):
        p = subprocess.run([executable, *args], capture_output=True, text=True,
                           cwd=workspace, timeout=15)
        calls.append(p.returncode)
        if p.returncode != (2 if refused else 0):
            raise AssertionError((args[0], p.returncode, p.stdout, p.stderr))
        return json.loads(p.stdout or "{}")

    def target(result):
        path = workspace / result["Location"]
        assert path.resolve().is_relative_to(workspace)
        return path

    src = workspace / "frame count.go"
    original = b"package sample\r\nfunc Frame(ms int) int { return ms / 1000 * 25 }\r\n"
    decoy = workspace / "comment.go"
    note = b"package sample\n// ms / 1000 * 25\n// SYNTHETIC_PRIVATE_MARKER\n"
    src.write_bytes(original)
    decoy.write_bytes(note)
    run("list", refused=True)
    assert not (workspace / ".runtime").exists()
    assert run("init")["Tasks"] == 0
    run("init", refused=True)

    def start():
        registered = run("start", "frame-index", decoy.name, src.name)
        assert registered["Task"]["Loop"]["Calls"] == 0
        return registered

    first = start()
    task, old_head = key(first)
    paused = run("pause", task)
    run("run", task, old_head, refused=True)
    live = run("resolve", *key(paused))
    question = run("run", *key(live))
    assert question["Task"]["Loop"]["Lines"] == [0, 2]
    run("answer", *key(question), "1", refused=True)
    choice = run("answer", *key(question), "2")
    run("answer", *key(question), "2", refused=True)
    ready = run("run", *key(choice))
    assert ready["Task"]["Loop"]["Trace"] == [
        "list_files", "search_text", "ask_user", "read_file", "propose_edit"
    ]
    assert not ready["Task"]["Plan"]["Old"]
    review = run("review", task)
    assert review["Task"]["Plan"]["Old"] == "ms / 1000 * 25"
    assert not target(review).exists()
    run("apply", task, old_head, refused=True)
    result = run("apply", *key(review))
    assert result["Outcome"] == "syntax-only" and not result["BehaviorVerified"]
    candidate = target(result)
    expected = original.replace(b"ms / 1000 * 25", b"ms * 25 / 1000")
    assert candidate.read_bytes() == expected
    assert result["Task"]["Proof"]["Digest"] == hashlib.sha256(expected).hexdigest()
    assert run("status", task) == result
    run("apply", *key(review), refused=True)
    candidate.rename(candidate.with_suffix(".held"))
    assert run("status", task, refused=True)["Outcome"] == "conflict"
    run("resume", task, refused=True)
    assert not candidate.exists()

    second = run("run", *key(start()))
    explanation = run("answer", *key(second), "explain")
    assert explanation["Outcome"] == "inspection-only" and explanation["Explanation"]
    run("run", *key(explanation), refused=True)
    third = start()
    tid, head = key(third)
    run("pause", tid)
    src.write_bytes(original + b"// human edit\n")
    cancelled = run("cancel", tid)
    assert cancelled["Control"] == "cancelled" and cancelled["Conflict"]
    assert not cancelled["Task"]["Paused"]
    assert key(run("cancel", tid)) == key(cancelled)
    run("run", tid, head, refused=True)
    assert src.read_bytes() == original + b"// human edit\n"
    assert decoy.read_bytes() == note
    assert len(run("list")) == run("audit")["Tasks"] == 3
    history = workspace / ".runtime/media-code-v1/history.sqlite"
    assert b"SYNTHETIC_PRIVATE_MARKER" not in history.read_bytes()
    print(f"CLI checks passed. {len(calls)} calls, {calls.count(2)} expected refusals.")


if __name__ == "__main__":
    if not __debug__ or len(sys.argv) != 2:
        raise SystemExit("Run with assertions enabled and a path to media-code.")
    with tempfile.TemporaryDirectory(prefix="offline coding ") as directory:
        check(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
