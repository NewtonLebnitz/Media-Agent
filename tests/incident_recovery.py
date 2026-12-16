"""Abort disposable children at distinct publication boundaries. Only recover known, verified fixtures."""
from pathlib import Path
import hashlib
from lab import BASE,temporary
from v202_lab import Lab


def test(lab):
    def call(*args,**kw):
        return lab.run("worker",*args,**kw)
    def inspect(jid,**kw):
        return call("diagnostics","check","--job",jid,"--lineage",**kw)
    def pending(ticket):
        return next(j for j in call("recover","inspect")["pending"] if j["ticket"]==ticket)
    source=BASE/"tests/mandarin.wav"
    digest=lambda f:hashlib.sha256(f.read_bytes()).hexdigest()
    original=digest(source)
    call("project","create","测试")
    w=call("work","create","播报")["id"]
    intro=call("import","@",source,"--work",w,"--rev",0,"--ticket","orig")
    v=intro["version"]["id"]
    root=Path(intro["path"]).parents[2]
    assert root==lab.root/"projects/测试"
    call("work","mark",w,"working",v,"--rev",0,"--note","保留")
    call("work","mark",w,"approved",v,"--rev",1,"--note","确认")
    tid=call("task","start",w,"中断检查","--rev",2,"--step","核对")["id"]
    def files():
        return {str(f.relative_to(root)):digest(f) for pat in ("versions",".stage-*",".work-*")
                for sub in root.glob(pat) for f in sub.rglob("*") if f.is_file()}
    def abort(ticket,point):
        lab.inject("worker",f"""
from unittest.mock import patch
project.job_options=dict(work={w!r},rev=2,ticket={ticket!r},task={tid!r},step_seq=0)
point={point!r}
rename=Path.rename
def stop(src,dst):
    assert src.name.startswith(".stage-") and dst.parent==project.versions
    if point=="after":rename(src,dst)
    os._exit(79)
if point=="partial":
    def partial(output,work):
        output.write_bytes(b"unfinished")
        os._exit(79)
    project.publish("partial",[],{{}},".wav",partial)
elif point=="pending":
    import publication
    ready=publication.ready
    def preparing(*args):
        ready(*args)
        os._exit(79)
    with patch.object(publication,"ready",preparing):
        project.rollback({v!r})
else:
    with patch.object(Path,"rename",stop):
        project.rollback({v!r})
""",79)
        return pending(ticket)
    stopped=abort("unfinished","partial")
    before=files()
    result=inspect(stopped["job"])
    assert result["status"]=="interrupted_incomplete" and not result["verified"]
    assert before==files()
    call("recover","finish",stopped["job"],refusal="No verified")
    for point in ("pending","before","after"):
        j=abort(point,point)
        jid=j["job"]
        before=files()
        steps=call("task","show",tid)
        report=inspect(jid)
        assert before==files() and pending(point)==j and call("task","show",tid)==steps
        assert report["status"]=="pending_review" and report["verified"] and not report["decoded"]
        assert report["location"]==("published_unrecorded" if point=="after" else "staged")
        assert report["versions"]==2 and report["conflict_if_finished"] is False
        assert report["work"]["working"]==report["work"]["approved"]==v
        assert report["task"]["seq"]==report["task"]["at_submission"]==0
        final=call("recover","finish",jid)
        assert final["state"]=="published"
        assert inspect(jid)["status"]=="verified"
        call("recover","finish",jid,refusal="No verified")
        again=call("rollback","@",v,"--work",w,"--rev",2,"--task",tid,"--step-seq",0,"--ticket",point)
        assert again["publication"]["reused"] and digest(Path(again["path"]))==original
    print("PASS incomplete, manifest.pending, before and after rename, unchanged pending hashes, task history, "
          "same ticket replay, no duplicate publication")
    damaged=abort("bad","before")
    stage=next(f for f in root.glob(".stage-*") if (f/"manifest.json").exists())
    damaged_file=stage/"media.wav"
    damaged_file.write_bytes(b"bad")
    bad=files()
    inspect(damaged["job"],refusal="media or subtitle changed")
    assert files()==bad and call("diagnostics","list")["events"][0]["component"]=="media"
    conflict=abort("stale","before")
    call("task","update",tid,"paused","--step","暂停","--seq",0)
    report=inspect(conflict["job"])
    assert report["conflict_if_finished"] and report["task"]["state"]=="paused"
    assert report["task"]["seq"]==1 and report["task"]["at_submission"]==0
    assert call("recover","finish",conflict["job"])["state"]=="conflict"
    result=call("resume")
    assert result["version_count"]==5 and result["working_version"]==result["approved_version"]==v
    assert digest(source)==digest(Path(intro["path"]))==original
    assert not call("queue","list")["busy"]
    print("PASS corrupt candidate refused, conflict predicted after task pause, working/approved unchanged",lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as folder:
        test(Lab(folder))
