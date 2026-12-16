"""Full history, recovery and stale-plan exercises. Only corrupt our isolated dummy records."""
from pathlib import Path
import json
import hashlib
import subprocess
from lab import BASE,temporary,env_for
from v202_lab import Lab


def run(lab):
    def cmd(*a,**kw):
        return lab.run("one",*a,**kw)
    cmd("project","create","修订")
    item=cmd("import","@",BASE/"tests/mandarin.wav","--ticket","import")
    media=Path(item["path"])
    v=item["version"]["id"]
    project=media.parents[2]
    assert project.resolve().is_relative_to(lab.root)
    folder=project/".media_library"/v
    marker=project/".media_state/library_heads"/(v+".head")
    show=lambda:cmd("library","show",v)
    digest=show()["digest"]
    def post(base,i,retire=None):
        doc=dict(digest=digest,title="中文播报 "+str(i),retire=retire or [],
                 notes=[dict(method="heard",ms=[0,1000*i],fact="区间 "+str(i))])
        p=subprocess.run([*lab.cli,"library","review",v,"--base",base],input=json.dumps(doc),
                         env=env_for("one"),cwd=lab.root,capture_output=True,encoding="utf8",timeout=20)
        assert p.returncode==0,p.stderr
        return json.loads(p.stdout)["revision"]
    def restore(key,*args,**kw):
        return cmd("state","restore-library",key,"--version",v,*args,**kw)
    def check_bad(reason):
        cmd("library","show",v,refusal=reason)
        cmd("state","backup",refusal=reason)
        q=cmd("library","find","--term","区间")
        assert q["partial"] and not q["hits"]
    one=post("new",1)
    first=show()["notes"][0]["id"]
    second=post(one,2,[first])
    key=cmd("state","backup")["id"]
    b=project/".media_backups"/key
    assert cmd("state","verify",key)["library"]["revisions"]==2
    third=post(second,3)
    history=cmd("library","history",v,"--number",1)
    assert history["verified"]==3 and history["head"]==third and history["selected"]["notes"][0]["id"]==first
    change=cmd("library","diff",v,1,2)
    assert change["retired"][0]["id"]==first and change["added"][0]["fact"]=="区间 2"
    cmd("library","diff",v,1,4,refusal="Unknown")
    files=sorted(folder.glob("*.json"))
    raw=[p.read_bytes() for p in files]
    assert len(raw)==3
    assert restore(key)["keep_newer"]==1
    files[0].write_bytes(b'bad')
    check_bad("checksum changed")
    preview=restore(key)
    assert preview["dry_run"] and preview["keep_newer"]==1 and files[0].read_bytes()==b'bad'
    files[0].write_bytes(b'bad2')
    restore(key,"--apply",preview["token"],refusal="plan changed")
    applied=restore(key,"--apply",restore(key)["token"])
    assert (marker.parent.parent/applied["preserved"][0]).read_bytes()==b'bad2'
    assert [p.read_bytes() for p in files]==raw and show()["revision"]==third
    files[1].unlink()
    check_bad("Missing or conflicting")
    restore(key,"--apply",restore(key)["token"])
    assert show()["revision"]==third and files[1].read_bytes()==raw[1]
    latest=cmd("state","backup")["id"]
    files[2].unlink()
    check_bad("head mismatch")
    restore(key,refusal="newer backup")
    cmd("state","seal-library","--version",v,refusal="newer backup")
    step=restore(latest)
    assert step["repairs"][0]["action"]=="fill_gap"
    restore(latest,"--apply",step["token"])
    assert show()["revision"]==third
    pack=b/"reviews.jsonl"
    original=pack.read_bytes()
    pack.write_bytes(original[:-1])
    cmd("state","verify",key,refusal="altered analysis")
    restore(key,refusal="altered analysis")
    pack.write_bytes(original)
    marker.write_bytes(files[1].name.encode())
    cmd("library","show",v,refusal="head mismatch")
    seal=["state","seal-library","--version",v]
    token=cmd(*seal)["token"]
    assert cmd(*seal,"--apply",token)["changed"]
    assert show()["revision"]==third
    for f in files:f.unlink()
    folder.rmdir()
    check_bad("head mismatch")
    again=restore(latest)
    assert len(again["repairs"])==3
    restore(latest,"--apply",again["token"])
    assert [p.read_bytes() for p in files]==raw
    fourth=post(third,4)
    assert not restore(latest,"--apply",restore(latest)["token"])["changed"]
    assert show()["revision"]==fourth and cmd("resume")["version_count"]==1
    cmd("project","archive","@")
    restore(latest,"--apply",restore(latest)["token"],refusal="read-only")
    assert media.read_bytes()==(BASE/"tests/mandarin.wav").read_bytes()
    print("PASS history, diff, non-head corruption, middle/tail/directory loss, stale token, keep newer, archive, marker, pack checksum",lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as d:
        run(Lab(d))
