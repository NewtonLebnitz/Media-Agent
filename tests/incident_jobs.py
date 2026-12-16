"""Failure injection into actual trim, with a work, branch and active task in a disposable project."""
from pathlib import Path
import hashlib
import json
from lab import BASE,temporary
from v202_lab import Lab


def test(lab):
    def call(*args,**kw):
        return lab.run("a",*args,**kw)
    def audit(j,*args,**kw):
        return call("diagnostics","check","--job",j,*args,**kw)
    def events():
        return call("diagnostics","list")["events"]
    call("project","create","定位")
    lab.run("x","project","create","其他")
    w=call("work","create","播报")["id"]
    original=BASE/"tests/mandarin.wav"
    sha=lambda p:hashlib.sha256(p.read_bytes()).digest()
    raw=sha(original)
    result=call("import","@",original,"--work",w,"--rev",0,"--ticket","private_one")
    v=result["version"]["id"]
    local=Path(result["path"])
    local_manifest=local.with_name("manifest.json")
    stamp=sha(local_manifest)
    call("work","mark",w,"working",v,"--rev",0,"--note","原声")
    b=call("branch","create",w,"试剪","--from",v,"--rev",1,"--why","测试")
    t=call("task","start",w,"验证","--rev",1,"--step","截取")["id"]
    def args(ticket):
        return ["trim","@","--from",v,"--start","1","--end","2.5","--work",w,"--rev","1","--ticket",ticket,
                "--branch",b["id"],"--head",b["head"],"--epoch","0","--task",t,"--step-seq","0",
                "--title","截取","--why","确认原声与选稿"]
    def inject(ticket,fail_twice):
        lab.inject("a",f"""
from unittest.mock import patch
import cli,verify,publication,audio_video,json
opts=cli.build_parser().parse_args({args(ticket)!r})
real=verify.tool
counter=0
def broken(name,options,*a,**kw):
    global counter
    result=real(name,options,*a,**kw)
    if name=="ffprobe" and Path(options[-1]).parent.name.startswith(".stage-"):
        counter+=1
        if counter==1 or ({fail_twice} and counter==2):
            # Use exactly the failed offset in the real FFprobe representation.
            data=result.stdout.rstrip()[:-1].rstrip()
            filename=json.loads(result.stdout)["format"]["filename"]
            encoded=json.dumps(filename,ensure_ascii=False)
            assert encoded in data
            width=1884-len(data)+len(encoded)-2
            if len(data.splitlines())==59 and width>0:
                data=data.replace(encoded,'"'+('x'*width)+'"')
            result.stdout=data
    return result
with patch.object(verify,"tool",broken),patch.object(publication,"reserve",wraps=publication.reserve) as reserve,patch.object(audio_video,"render",wraps=audio_video.render) as render:
    try:res=cli.execute(opts)
    except ValueError as exc:
        assert {fail_twice} and "Invalid ffprobe JSON" in str(exc),exc
    else:
        assert not {fail_twice} and res["version"]["verification"]["decode_checked"]
    assert reserve.call_count==render.call_count==1
    assert counter==(2 if {fail_twice} else 3),counter
""",0)
    inject("private_two",True)
    fail,retry=events()
    assert fail["trace"]==retry["trace"] and fail["job"]==retry["job"]
    assert fail["component"]=="ffprobe" and fail["stage"]=="render" and fail["outcome"]=="stopped"
    assert retry["outcome"]=="retry" and retry["attempt"]==1
    if retry["line"]==59:assert (retry["column"],retry["position"])==(6,1884)
    assert "private" not in json.dumps([fail,retry])
    check=audit(fail["job"])
    assert not check["verified"] and check["status"]=="no_confirmed_output" and check["state"]=="failed"
    assert check["work"]["working"]==v and check["task"]["seq"]==0 and check["editorial"]["head"]==b["head"]
    assert call("resume")["version_count"]==1 and not call("recover","inspect")["pending"]
    assert len(call("branch","log",w,"--details")["history"])==1
    call(*args("private_two"),refusal="Ticket already used")
    assert sha(local)==sha(original)==raw and sha(local_manifest)==stamp
    inject("private_three",False)
    done=events()[0]
    assert done["outcome"]=="recovered" and done["job"]!=fail["job"]
    report=audit(done["job"],"--lineage")
    assert report["status"]=="verified" and report["versions"]==2 and report["media_and_attachments"]==2
    assert report["editorial"]["head"]==report["editorial"]["revision"]!=b["head"]
    assert report["work"]["working"]==v and report["task"]["seq"]==0
    again=call(*args("private_three"))
    assert again["publication"]["reused"] and again["version"]["id"]==report["version"]
    assert call("resume")["version_count"]==2 and len(call("branch","log",w)["history"])==2
    assert not call("queue","list")["busy"]
    lab.run("x","diagnostics","check","--job",done["job"],refusal="Unknown jobs")
    lab.run("x","diagnostics","check","--version",v,refusal="No unique")
    call("diagnostics","check","--version","latest",refusal="explicit")
    assert not lab.run("x","diagnostics","list")["events"]
    assert sha(local)==sha(original)==raw and sha(local_manifest)==stamp
    print("PASS real trim; exact probe position",retry["line"],retry["column"],retry["position"],
          "one reservation and render per request; failure and recovery, replay, scoped history, task and branch")
    # Only mutate fixtures inside this disposable directory, after the preservation checks.
    local.write_bytes(b"short fixture")
    audit(done["job"],"--lineage",refusal="modified outside")
    assert events()[0]["component"]=="media"
    assert audit(done["job"])["versions"]==1
    local_manifest.write_bytes(b'{"partial":')
    call("show","@","--from",v,refusal="Unreadable version manifest")
    assert events()[0]["component"]=="manifest" and events()[0]["reason"]=="invalid_json"
    local_manifest.write_bytes(b'\xff')
    call("show","@","--from",v,refusal="Unreadable version manifest")
    assert events()[0]["reason"]=="invalid_encoding"
    local_manifest.write_text(json.dumps({"id":v,"job_id":"bad"}),"utf8")
    call("show","@","--from",v,refusal="Incomplete")
    assert events()[0]["reason"]=="invalid_structure"
    assert sha(original)==raw
    print("PASS changed ancestor detected only when requested, invalid JSON, UTF-8 and malformed record",lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as folder:
        test(Lab(folder))
