"""Version selection, conversation scope, small audio outputs and a conflicting late render."""
import sqlite3
from pathlib import Path

from lab import BASE, temporary
from v202_lab import Lab


def check(lab):
    call = lab.run
    a, b, c, d = "author", "reviewer", "other", "newcomer"
    source = BASE / "tests/mandarin.wav"
    first = call(a, "project", "create", "海湾")
    call(b, "project", "open", first["id"])
    call(c, "project", "create", "独立")
    home = lab.root / "projects/海湾"
    assert call(a, "resume")["works"] == [] and not (home/".media_state").exists()
    base = call(a, "import", "@", source, "--ticket", "origin")
    vid = base["version"]["id"]
    assert call(a, "import", "@", source, "--ticket", "origin")["publication"]["reused"]
    call(a, "import", "@", BASE/"tests/jfk.wav", "--ticket", "origin", refusal="different inputs")
    assert Path(base["path"]).read_bytes() == source.read_bytes()
    main = call(a, "work", "create", "纪录片")["id"]
    assert call(b, "resume")["current_work"] == main
    short = call(b, "work", "create", "短视频")["id"]
    call(d, "project", "open", first["id"])
    assert call(d, "resume")["selection_needed"]
    call(d, "work", "use", main)
    assert call(a, "resume")["current_work"] == main
    assert call(b, "resume")["current_work"] == short
    assert call(d, "resume")["current_work"] == main
    call(a, "work", "create", "纪录片", refusal="already exists")
    call(c, "work", "use", main, refusal="Unknown works")
    call(a, "work", "mark", main, "source", "latest", "--rev", 0, "--note", "x", refusal="explicit version")
    print("PASS read-only fallback, retry, multiple works and per-conversation focus")

    def mark(thread, key, role, v, rev, **kw):
        return call(thread, "work", "mark", key, role, v, "--rev", rev, "--note", "验收用途", **kw)

    mark(a, main, "source", vid, 0)
    mark(a, main, "working", vid, 0)
    mark(b, short, "working", vid, 0)
    mark(b, main, "approved", vid, 0, refusal="Work changed")
    assert mark(a, main, "approved", vid, 1)["rev"] == 2
    call(a, "gain", "@", "--from", vid, "--db", -6, refusal="Specify --work")
    opts = ("--work", main, "--rev", 2)
    task = call(a, "task", "start", main, "听写", "--rev", 2, "--step", "检查原声")["id"]
    call(c, "task", "show", task, refusal="Unknown tasks")
    args = ("gain", "@", "--from", vid, "--db", -6, *opts, "--task", task)
    call(a, *args, "--step-seq", 1, refusal="Stale task")
    trial = call(a, *args, "--step-seq", 0, "--ticket", "mix")
    tid = trial["version"]["id"]
    assert trial["publication"]["state"] == "published"
    assert call(a, *args, "--step-seq", 0, "--ticket", "mix")["version"]["id"] == tid
    call(a, "task", "update", task, "paused", "--seq", 0, "--step", "校对至 2.1 秒", "--version", tid)
    call(b, "task", "update", task, "done", "--seq", 0, "--step", "old", refusal="Stale")
    call(a, *args, "--step-seq", 1, refusal="Stale task")
    state = call(d, "resume")
    assert state["open_tasks"][0]["step"] == "校对至 2.1 秒"
    assert state["open_tasks"][0]["version"] == tid
    assert state["working_version"] == state["approved_version"] == vid
    call(d, "task", "update", task, "active", "--seq", 1, "--step", "继续")
    preview = call(a, *args, "--step-seq", 2, "--role", "preview")
    pid = preview["version"]["id"]
    call(d, "task", "update", task, "done", "--seq", 2, "--step", "已核实", "--version", pid)
    call(a, "task", "update", task, "active", "--seq", 3, "--step", "x", refusal="closed")
    history = call(a, "task", "show", task)
    assert len(history["steps"]) == 4 and len(history["jobs"]) == 2
    state = call(a, "resume")
    assert state["working_version"] == state["approved_version"] == vid
    assert state["latest_published"]["id"] == pid and not state["open_tasks"]
    mark(b, short, "working", tid, 1, refusal="another work")
    call(b, "gain", "@", "--from", tid, "--db", -1, "--work", short, "--rev", 1,
         refusal="another work")
    mark(a, main, "source", tid, 2, refusal="Only an import")
    mark(a, main, "approved", tid, 2, refusal="current working")
    print("PASS raw source sharing, independent derivatives, pause/resume and checked steps")

    # Interleave a newer decision after the build started but before the final rename.
    lab.inject(a, f"""
import workflow as w
from types import SimpleNamespace
project.job_options = dict(work={main!r}, rev=2)
def render(output,scratch):
    shutil.copyfile(project.artifact(project.explicit({vid!r})),output)
    with r.connection() as db:
        reviewer,_=r.require(db,'codex:newcomer','@')
    w.handle_work(reviewer,SimpleNamespace(action='mark',work={main!r},role='working',
                  version={tid!r},rev=2,note='第二对话选用了试样'))
    return [], {{}}
project.publish("late", [{{"version": {vid!r}}}], {{}}, ".wav", render)
assert project.publication['state']=='conflict'
""", 0)
    state = call(d, "resume")
    late = state["recent_conflicts"][0]["version"]
    assert late != tid and state["working_version"] == tid and state["approved_version"] == vid
    assert Path(call(a, "show", "@", "--from", late)["path"]).read_bytes() == source.read_bytes()
    mark(a, main, "working", late, 2, refusal="Work changed")
    call(a, "gain", "@", "--from", vid, "--db", -6, *opts, refusal="Work changed")
    assert call(b, "resume")["working_version"] == vid
    restored = call(a, "rollback", "@", vid, "--work", main, "--rev", 3)
    assert restored["version"]["parameters"]["from"] == tid
    assert Path(restored["path"]).read_bytes() == source.read_bytes()
    mark(a, main, "delivery", restored["version"]["id"], 3)
    detail = call(a, "work", "show", main)
    assert {m["role"] for m in detail["marks"]} == {"source","trial","working","approved","preview","delivery"}
    assert detail["work"]["working"] == tid and detail["work"]["approved"] == vid
    print("PASS late decision leaves both results intact, approved separate, six roles and rollback")

    pending = call(a, "task", "start", main, "测试旧任务", "--rev", 3, "--step", "准备")["id"]
    mark(b, main, "working", vid, 3)
    assert call(a, "resume")["open_tasks"][0]["stale"]
    call(a, "task", "update", pending, "done", "--seq", 0, "--step", "x", refusal="Work changed")
    call(a, "task", "update", pending, "cancelled", "--seq", 0, "--step", "需求调整")
    call(a, "project", "archive", "@")
    call(d, "work", "use", short, refusal="read-only")
    call(b, "task", "start", main, "t", "--rev", 4, "--step", "x", refusal="read-only")
    mark(b, main, "working", tid, 4, refusal="read-only")
    assert call(a, "work", "show", main)["work"]["working"] == vid
    call(a, "project", "restore", "@")
    assert len(call(a, "history", "@")) == 5
    call(a, "probe", home/".media_state/work.sqlite3", refusal="Internal work")
    with sqlite3.connect((home/".media_state/work.sqlite3").as_uri()+"?mode=ro", uri=True) as db:
        assert db.execute("PRAGMA integrity_check").fetchone()[0]=="ok"
        assert not db.execute("PRAGMA foreign_key_check").fetchall()
    db.close()
    assert Path(base["path"]).read_bytes() == source.read_bytes()
    print("PASS stale and cancelled tasks, archive guards and integrity", lab.ok, "success", lab.blocked, "blocked")


if __name__ == "__main__":
    with temporary() as temp:
        check(Lab(temp))
