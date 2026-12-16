"""Safety contract for editorial branches, projects and two simulated conversations."""
from pathlib import Path
from lab import BASE, temporary
from v202_lab import Lab


def exercise(lab):
    call=lab.run
    a,b,c="director","editor","outsider"
    call(a,"project","create","雨天")
    call(b,"project","open","雨天")
    call(c,"project","create","晴天")
    w=call(a,"work","create","主片")["id"]
    other=call(b,"work","create","预告")["id"]
    root=lab.root/"projects/雨天"
    recording=BASE/"tests/mandarin.wav"
    original=call(a,"import","@",recording,"--work",w,"--rev",0,"--ticket","raw")
    v=original["version"]["id"]
    for i,role in enumerate(("working","approved")):
        call(a,"work","mark",w,role,v,"--note","确认原声","--rev",i)
    def fork(user,title,vid=v,key=w,rev=2,**kwargs):
        return call(user,"branch","create",key,title,"--from",vid,"--rev",rev,"--why","测试不同叙事",**kwargs)
    def state(user):
        return call(user,"resume")
    def args(br,ticket,why="调整响度"):
        return ["--work",w,"--rev",2,"--branch",br["id"],"--head",br["head"],"--epoch",br["epoch"],
                "--ticket",ticket,"--title","轻声","--why",why]
    def gain(br,ticket,vid=v,db=-3):
        return ["gain","@","--from",vid,"--db",db,*args(br,ticket)]
    outstanding=call(a,"task","start",w,"首个任务","--rev",2,"--step","核对")["id"]
    fork(a,"blocked",refusal="unfinished tasks")
    call(a,"task","update",outstanding,"cancelled","--seq",0,"--step","未动素材")
    one=fork(a,"Story")
    two=fork(b,"观点")
    assert state(a)["current_branch"]["id"]==one["id"]
    assert state(b)["current_branch"]["id"]==two["id"]
    assert one["head"]==two["head"] and state(a)["version_count"]==1
    assert not list((root/"versions").rglob("*copy*"))
    assert Path(original["path"]).read_bytes()==recording.read_bytes()
    fork(a,"story",refusal="already exists")
    fork(a,"wrong","latest",refusal="explicit version")
    fork(a,"wrong",rev=1,refusal="Work changed")
    call(c,"branch","list",w,refusal="Unknown works")
    call(a,"branch","use",other,one["id"],refusal="Unknown branch")
    call(b,"branch","note",other,one["head"],"review","x",refusal="Unknown revision")
    call(a,"gain","@","--from",v,"--db",-3,"--work",w,"--rev",2,refusal="explicit branch")
    call(b,*gain(one,"focus"),refusal="current conversation")
    call(a,*gain(one,"ambiguous"),"--intermediate","--role","preview",refusal="either")
    step=call(a,*gain(one,"step"),"--intermediate")["version"]["id"]
    assert state(a)["current_branch"]["head"]==one["head"]
    call(b,*gain(two,"wrongbranch",step),refusal="not this head")
    preview=call(a,*gain(one,"preview",step),"--role","preview")["version"]["id"]
    assert state(a)["current_branch"]["epoch"]==0
    assert len(call(a,"branch","log",w)["history"])==2
    assert len(call(a,"branch","log",w,"--details")["history"])==3
    fork(b,"not mine",preview,other,0,refusal="another work")
    call(b,"work","mark",other,"working",preview,"--rev",0,"--note","x",refusal="another work")
    t=call(a,"task","start",w,"声音试验","--rev",2,"--step","调整")["id"]
    call(b,"task","update",t,"paused","--seq",0,"--step","pause",refusal="different branch")
    call(b,*gain(two,"unauthorized"),"--task",t,"--step-seq",0,refusal="different branch")
    taskargs=["--task",t,"--step-seq",0]
    a1=call(a,*gain(one,"A",step),*taskargs)
    assert call(a,*gain(one,"A",step),*taskargs)["publication"]["reused"]
    call(a,*gain(one,"A",step,-4),*taskargs,refusal="different inputs")
    call(a,*gain(one,"old"),refusal="Branch changed")
    b1=call(b,*gain(two,"B",v,-9))
    call(a,"task","update",t,"done","--seq",0,"--step","wrong","--version",b1["version"]["id"],
         refusal="different branch")
    call(a,"task","update",t,"done","--seq",0,"--step","已复核","--version",a1["version"]["id"])
    aa,bb=[state(user)["current_branch"] for user in (a,b)]
    assert aa["version"]==a1["version"]["id"] and bb["version"]==b1["version"]["id"]
    assert aa["epoch"]==bb["epoch"]==1
    for kind in ("request","suggestion","decision","feedback","review","pending"):
        call(b,"branch","note",w,aa["head"],kind,"记录 <b> & 中文 "+kind)
    d=call(a,"branch","compare",w,aa["head"],bb["head"])
    assert len(d["before"]["notes"])==6 and not d["after"]["notes"]
    assert not d["same_media_bytes"] and d["ancestor"]==one["head"]
    call(a,"branch","compare",w,aa["head"],aa["head"],refusal="distinct")
    call(a,"branch","compare",other,aa["head"],bb["head"],refusal="Unknown revision")
    print("PASS anchors, explicit inputs, projects, work ownership, notes, task branch, technical steps, previews")
    t=call(b,"task","start",w,"旧任务","--rev",2,"--step","起点")["id"]
    call(b,"branch","rename",w,bb["id"],"STORY","--epoch",1,"--rev",2,refusal="already exists")
    call(b,"branch","rename",w,bb["id"],"新观点","--epoch",1,"--rev",2)
    call(b,"branch","archive",w,bb["id"],"--epoch",1,"--rev",2,refusal="Branch changed")
    call(b,"branch","archive",w,bb["id"],"--epoch",2,"--rev",2)
    call(b,"branch","use",w,bb["id"],refusal="read-only")
    assert state(b)["current_branch"] is None
    call(b,"branch","restore",w,bb["id"],"--epoch",3,"--rev",2)
    assert state(b)["current_branch"] is None
    call(b,"branch","use",w,bb["id"])
    assert state(b)["open_tasks"][0]["stale"]
    call(b,"task","update",t,"active","--seq",0,"--step","bad",refusal="branch changed")
    call(b,"task","update",t,"cancelled","--seq",0,"--step","重开")
    call(b,*gain(bb,"stale-epoch",bb["version"]),refusal="Branch changed")
    call(b,"branch","use",w,aa["id"])
    # Crash a reserved rollback after the directory rename. Then let a different
    # editor commit on that branch. Recovery must preserve the late file detached.
    spec=dict(work=w,rev=2,ticket="late",branch=aa["id"],head=aa["head"],epoch=aa["epoch"],
              title="迟到的尝试",why="恢复原声",role="trial")
    lab.inject(a,f"""
from unittest.mock import patch
project.job_options={spec!r}
rename=Path.rename
def crash(path,dest):
    assert dest.parent==project.versions
    rename(path,dest)
    os._exit(80)
with patch.object(Path,"rename",crash): project.rollback({v!r})
""",80)
    pending=call(b,"recover","inspect")["pending"][0]
    call(a,"state","backup",refusal="Unresolved job")
    fresh=call(b,*gain(aa,"advance",aa["version"]))
    late=call(a,"recover","finish",pending["job"])
    assert late["state"]=="conflict"
    call(b,"recover","finish",pending["job"],refusal="No verified")
    s=state(a)
    assert s["current_branch"]["version"]==fresh["version"]["id"]
    log=call(b,"branch","log",w)
    lost=log["history"][-1]
    assert lost["kind"]=="conflict" and lost["parent"]==aa["head"] and lost["version"]==late["version"]
    assert lost["ref"]==one["ref"]
    assert not (s["unresolved_jobs"] or s["open_tasks"])
    assert s["working_version"]==s["approved_version"]==v
    print("PASS archive/restore, stale epoch, two editors, post-rename crash, detached conflict and recovery")
    current=s["current_branch"]
    roll=call(a,"rollback","@",v,*args(current,"restore"))
    assert Path(roll["path"]).read_bytes()==recording.read_bytes()
    restored=state(a)
    head=restored["current_branch"]["head"]
    assert restored["working_version"]==restored["approved_version"]==v
    assert head!=current["head"] and roll["version"]["id"]!=v
    same=call(a,"branch","compare",w,one["head"],head)
    assert same["same_media_bytes"] and same["different_manifest"]
    assert same["after"]["parent"]==current["head"]
    call(a,"work","mark",w,"approved",aa["version"],"--rev",2,"--note","bad",refusal="current working")
    call(a,"work","mark",w,"working",aa["version"],"--rev",2,"--note","明确选择")
    assert state(b)["approved_version"]==v
    call(a,*gain(restored["current_branch"],"stale-rev",roll["version"]["id"]),refusal="Work changed")
    key=call(a,"state","backup")["id"]
    saved=call(b,"branch","log",w,"--details")
    live=root/".media_state/work.sqlite3"
    live.rename(live.with_name("isolated.db"))
    token=call(b,"state","restore",key)["token"]
    call(b,"state","restore",key,"--apply",token)
    assert call(b,"branch","log",w,"--details")==saved
    call(a,"project","archive","@")
    call(b,"branch","note",w,head,"review","bad",refusal="read-only")
    assert call(b,"branch","log",w)["current_branch"]["head"]==head
    call(a,"project","restore","@")
    path=Path(a1["path"])
    copy=path.read_bytes()
    path.write_bytes(b"corrupt disposable sample")
    call(a,"branch","compare",w,aa["head"],bb["head"],refusal="modified")
    path.write_bytes(copy)
    manifest=path.parent/"manifest.json"
    manifest.write_bytes(manifest.read_bytes()+b" ")
    call(a,"branch","compare",w,aa["head"],bb["head"],refusal="manifest changed")
    assert recording.read_bytes()==Path(original["path"]).read_bytes()
    print("PASS restore-as-new, working vs approval, state snapshot round trip, tampering, archive",lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as folder:
        exercise(Lab(folder))
