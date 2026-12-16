"""Two simultaneous review drafts, malformed stdin, partial writes and immutable history."""
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import subprocess
from threading import Barrier
from lab import BASE,temporary,env_for
from v202_lab import Lab


def run(lab):
    def cmd(*args,user="one"):
        return lab.run(user,*args)
    pid=cmd("project","create","口播")["id"]
    cmd("project","open",pid,user="two")
    media=cmd("import","@",BASE/"tests/mandarin.wav","--ticket","original")
    v=media["version"]["id"]
    folder=Path(media["path"]).parents[2]/".media_library"/v
    assert folder.resolve().is_relative_to(lab.root)
    def get():
        return cmd("library","show",v,user="two")
    initial=get()
    def submit(raw,user="one",base="new"):
        return subprocess.run([*lab.cli,"library","review",v,"--base",base],
                              input=raw,env=env_for(user),cwd=lab.root,capture_output=True,timeout=45)
    for bad in (b'{"title":"a","title":"b"}',b'{"digest":',b"\xff",b" "*(512*1024+1),
                b'{"digest":"nope","notes":null}'):
        result=submit(bad)
        assert result.returncode and b"Traceback" not in result.stderr and not folder.exists()
    barrier=Barrier(2)
    def race(user):
        doc=dict(title="标题 / "+user,digest=initial["digest"],
                 notes=[dict(method="heard",ms=[0,500],fact="观察 · "+user)])
        barrier.wait(10)
        return submit(json.dumps(doc,ensure_ascii=False).encode(),user)
    with ThreadPoolExecutor(max_workers=2) as pool:
        responses=list(pool.map(race,["one","two"]))
    assert sum(r.returncode==0 for r in responses)==1,[(r.returncode,r.stderr) for r in responses]
    loser=next(r for r in responses if r.returncode)
    assert b"Traceback" not in loser.stderr and any(s in loser.stderr.lower() for s in (b"review changed",b"busy",b"queue")),loser.stderr
    winner=json.loads(next(r.stdout for r in responses if not r.returncode))
    row=get()
    assert row["revision"]==winner["revision"] and len(row["notes"])==1 and "观察" in row["notes"][0]["fact"]
    first,=folder.glob("*.json")
    raw=first.read_bytes()
    tmp=folder/"interrupted.tmp"
    tmp.write_bytes(raw[:20])
    assert get()["revision"]==winner["revision"]
    doc=dict(digest=initial["digest"],notes=[dict(method="heard",ms=[500,1000],fact="补录")])
    updated=submit(json.dumps(doc).encode(),"two",winner["revision"])
    assert updated.returncode==0 and get()["coverage"]["heard_ms"]==1000,updated.stderr
    assert first.read_bytes()==raw and tmp.read_bytes()==raw[:20]
    assert len(list(folder.glob("*.json")))==2 and not cmd("queue","list")["busy"]
    assert cmd("resume")["version_count"]==1 and not cmd("resume")["working_version"]
    print("PASS simultaneous independent drafts, invalid inputs, abandoned file, accepted revision, no media changes")


if __name__=="__main__":
    with temporary() as temp:
        run(Lab(temp))
