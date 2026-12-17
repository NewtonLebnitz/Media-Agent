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


def investigation(exe, cwd):
    def invoke(cmd, *args, data="", refused=False):
        p = subprocess.run([exe, cmd, *args], cwd=cwd, input=data, capture_output=True,
                           timeout=10, text=True)
        assert p.returncode == (2 if refused else 0), (cmd, p.returncode, p.stderr)
        return json.loads(p.stdout or "{}")

    src = cwd / "visible.go"
    src.write_text("package main\nfunc end() int {return 9}\n// PRIVATE_FIXTURE\n")
    original = src.read_bytes()
    v = invoke("investigate", src.name, data="inspect time")
    invoke("preview", *key(v), refused=True)
    invoke("send", *key(v), "wrong", refused=True)
    invoke("apply", *key(v), refused=True)
    for tool, data in [
        ("list_files", {}),
        ("find_symbol", {"query": "end"}),
        ("search_text", {"query": "return"}),
        ("read_file", {"file": 1, "start": 1, "count": 2}),
        ("ask_user", {"text": "Units?"}),
    ]:
        v = invoke("act", *key(v), tool, data=json.dumps(data))
    assert v["Task"]["Phase"] == "clarifying"
    assert "Units?" not in json.dumps(v)
    review = invoke("review", key(v)[0])
    assert "Units?" in json.dumps(review)
    assert "return 9" in review["ToolResults"][3]["Result"]
    assert "PRIVATE_FIXTURE" not in json.dumps(review)
    assert "return 9" not in json.dumps(v)
    v = invoke("reply", *key(v), data="Milliseconds")
    v = invoke("act", *key(v), "finish", data='{"file":1,"line":2,"text":"Inspect units"}')
    assert v["Outcome"] == "inspection-only" and not v["BehaviorVerified"]
    assert not (cwd / ".runtime/media-code-v1/candidates" / (key(v)[0]+".go")).exists()
    trial = invoke("trial")
    preview = invoke("preview", *key(trial))
    body = preview["Body"].encode()
    assert b"PRIVATE_FIXTURE" not in body and b"inspect time" not in body
    assert hashlib.sha256(body).hexdigest() == preview["SHA256"]
    assert preview["Bytes"] == len(body) <= 16384
    invoke("send", *key(trial), preview["SHA256"], refused=True)
    invoke("act", *key(trial), "list_files", data="{}", refused=True)
    assert invoke("status", key(trial)[0]) == trial
    assert src.read_bytes() == original
    assert invoke("audit")["Tasks"] == 5
    print("Read-only CLI checks passed. No model calls.")


def repairs(exe, cwd):
    calls = []

    def run(cmd, *args, data="", refused=False):
        p = subprocess.run([exe, cmd, *args], input=data, cwd=cwd, text=True,
                           capture_output=True, timeout=15)
        assert p.returncode == (2 if refused else 0), (cmd, p.returncode, p.stderr)
        calls.append(p.returncode)
        return json.loads(p.stdout or "{}")

    run("init")
    path = cwd / "source.go"
    original = b"package subtitles\r\nfunc deadline(ms int) int {return ms / 1000 * 1000}\r\n"
    path.write_bytes(original)
    initial = run("repair", "deadline", path.name)
    assert initial["Task"]["Repair"]["Baseline"]["Got"] == 1000
    run("repair-preview", *key(initial), refused=True)
    bad = run("submit", *key(initial), data="(ms + 999) / 1000 * 1000")
    assert bad["Task"]["Repair"]["Attempts"][0]["Feedback"]["Got"] == 2000
    assert "Draft" not in bad and bad["Candidate"] == "absent"
    run("solve", *key(initial), refused=True)
    ok = run("submit", *key(bad), data="ms + (1234567 - 1234567)")
    assert ok["Task"]["Phase"] == "awaiting-review" and not ok["BehaviorVerified"]
    expr = ok["Draft"]["Expression"]
    assert len(ok["Task"]["Repair"]["Attempts"]) == 2
    candidate = cwd / ok["Location"]
    assert not candidate.exists()
    assert expr.encode() not in (cwd / ".runtime/media-code-v1/history.sqlite").read_bytes()
    run("apply", *key(ok), refused=True)
    run("approve", *key(ok), data="ms", refused=True)
    run("approve", *key(bad), data=expr, refused=True)
    assert not candidate.exists()
    done = run("approve", *key(ok), data=expr)
    assert done["Outcome"] == "contract-verified" and done["BehaviorVerified"]
    assert candidate.read_bytes() == original.replace(b"ms / 1000 * 1000", expr.encode())
    assert hashlib.sha256(candidate.read_bytes()).hexdigest() == ok["Draft"]["After"]
    run("approve", *key(ok), data=expr, refused=True)
    assert run("resume", key(done)[0])["BehaviorVerified"]
    assert expr not in json.dumps(run("status", key(done)[0]))
    assert run("review", key(done)[0])["Task"]["Plan"]["New"] == expr
    assert path.read_bytes() == original
    candidate.write_bytes(b"independent edit")
    assert not run("status", key(done)[0], refused=True)["BehaviorVerified"]
    run("resume", key(done)[0], refused=True)
    assert candidate.read_bytes() == b"independent edit"

    over = cwd / "range.go"
    over.write_text("package c\nfunc Overlaps(a,b,c,d int)bool{return a <= d && c <= b}")
    task = run("repair", "overlap", over.name)
    paused = run("pause", key(task)[0])
    run("solve", *key(paused), refused=True)
    resumed = run("unpause-repair", *key(paused))
    fixed = run("solve", *key(resumed))
    assert [a["Status"] for a in fixed["Task"]["Repair"]["Attempts"]] == [
        "public-failure", "accepted"]
    assert fixed["Task"]["Repair"]["Checked"] == 327
    print("Overlap: rejected the first fix on an empty interval, then passed 327 checks.")
    run("cancel", key(fixed)[0])
    run("approve", *key(fixed), data=fixed["Draft"]["Expression"], refused=True)
    assert not (cwd / fixed["Location"]).exists()

    over.write_text("package c\nfunc Frame(ms int)int{return ms / 40}")
    run("repair", "frame-index", over.name, refused=True)
    run("repair", "deadline", "../source.go", refused=True)
    trial = run("repair-trial")
    run("solve", *key(trial), refused=True)
    run("submit", *key(trial), data="ms", refused=True)
    run("send", *key(trial), "bad", refused=True)
    preview = run("repair-preview", *key(trial))
    body = preview["Body"].encode()
    assert hashlib.sha256(body).hexdigest() == preview["SHA256"]
    assert b"source.go" not in body and expr.encode() not in body
    assert b"range.go" not in body and "tools" not in json.loads(body)
    run("repair-send", *key(trial), "bad", data="synthetic-not-a-secret", refused=True)
    assert run("status", key(trial)[0]) == trial
    assert run("audit")["Tasks"] == len(run("list")) == 3
    assert path.read_bytes() == original
    print(f"Repair CLI checks passed. {len(calls)} calls, {calls.count(2)} expected refusals.")


def gateway(exe, cwd):
    calls = []

    def run(*args, data="", refused=False):
        p = subprocess.run([exe, *args], cwd=cwd, input=data, capture_output=True,
                           timeout=10, text=True, env={"DEEPSEEK_API_KEY": "unused-canary"})
        calls.append(p.returncode)
        assert p.returncode == (2 if refused else 0), (args[0], p.returncode, p.stderr)
        assert "unused-canary" not in p.stderr + p.stdout
        return json.loads(p.stdout or "{}")

    mock = run("rehearse", "mock")
    replay = run("rehearse", "replay")
    run("rehearse", "live", refused=True)
    run("rehearse", "replay", "other", refused=True)
    assert not list(cwd.iterdir())
    assert mock["NetworkRequests"] == replay["NetworkRequests"] == 0
    assert mock["Result"] == replay["Result"] and "ms / 1000 * 1000" in replay["Result"]
    assert mock["Source"] != replay["Source"] and replay["Action"]["File"] == 2
    print("Offline evidence:", replay["SHA256"], replay["Result"])
    run("init")
    for limits in [("0", "1", "512"), ("65", "1", "512"), ("1", "1", "511"),
                   ("1", "1", "32769"), ("1", "1048577", "512"), ("1", "-1", "512")]:
        run("batch-open", *limits, refused=True)
    assert not run("list")
    b = run("batch-open", "2", "32768", "1024")
    batch = b["Batch"]
    a, other = run("trial", batch), run("trial", batch)
    repair = run("repair-trial", batch)
    first = run("preview", *key(a))
    second = run("preview", *key(other))
    fix = run("repair-preview", *key(repair))
    assert first["SHA256"] == second["SHA256"]
    assert len({first["SHA256"], first["Approval"], second["Approval"], fix["Approval"]}) == 4
    for result in [first, second, fix]:
        assert result["Batch"] == batch and result["CallsRemaining"] == 2
        assert result["Remaining"] == b["Remaining"]
        assert result["Bytes"] == len(result["Body"].encode())
    run("send", *key(a), first["SHA256"], data="unused-synthetic-value", refused=True)
    run("send", *key(other), first["Approval"], data="unused-synthetic-value", refused=True)
    run("repair-send", *key(repair), first["Approval"], data="unused-synthetic-value", refused=True)
    run("act", *key(a), "list_files", data="{}", refused=True)
    run("batch-close", batch, key(a)[1], refused=True)
    assert run("batch", batch) == b
    assert run("status", key(a)[0]) == a
    closed = run("batch-close", batch, b["Head"])
    assert closed["Ledger"]["Closed"] and closed["Remaining"] == b["Remaining"]
    assert "Approval" not in run("preview", *key(a))
    assert "Approval" not in run("repair-preview", *key(repair))
    run("batch-close", batch, closed["Head"], refused=True)
    run("trial", batch, refused=True)
    run("repair-trial", batch, refused=True)
    assert run("batch", batch) == closed
    assert run("audit")["Tasks"] == len(run("list")) == 4
    print(f"Gateway CLI checks passed. {len(calls)} calls, {calls.count(2)} expected refusals.")


if __name__ == "__main__":
    if not __debug__ or len(sys.argv) != 2:
        raise SystemExit("Run with assertions enabled and a path to media-code.")
    with tempfile.TemporaryDirectory(prefix="gateway ") as directory:
        gateway(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
    with tempfile.TemporaryDirectory(prefix="offline coding ") as directory:
        check(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
        investigation(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
    with tempfile.TemporaryDirectory(prefix="verified repair ") as directory:
        repairs(Path(sys.argv[1]).resolve(strict=True), Path(directory).resolve())
