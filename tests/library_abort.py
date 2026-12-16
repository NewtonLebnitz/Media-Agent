"""Exit disposable processes at two write boundaries. Keep the active desktop out of the test."""
from pathlib import Path
import os
import json
import subprocess
from lab import BASE,temporary,env_for
from v202_lab import Lab


def run(lab):
    def cmd(*a,**kw):
        return lab.run("editor",*a,**kw)
    cmd("project","create","断点")
    item=cmd("import","@",BASE/"tests/mandarin.wav","--ticket","one")
    v=item["version"]["id"]
    root=Path(item["path"]).parents[2]
    assert root.resolve().is_relative_to(lab.root)
    row=cmd("library","show",v)
    def post(base,label):
        payload=dict(digest=row["digest"],title="播报",notes=[dict(method="heard",fact=label,ms=[0,1000])])
        p=subprocess.run([*lab.cli,"library","review",v,"--base",base],input=json.dumps(payload),
                         cwd=lab.root,env=env_for("editor"),encoding="utf8",capture_output=True,timeout=20)
        assert p.returncode==0,p.stderr
        return json.loads(p.stdout)["revision"]
    first=post("new","第一条")
    lab.inject("editor",f'''
import cli,library_notes
def cutoff(*args):os._exit(81)
library_notes.mark=cutoff
options=cli.build_parser().parse_args(["library","review","{v}","--base","{first}"])
options.review_input=dict(digest="{row['digest']}",notes=[dict(method="heard",ms=[1000,2000],fact="第二条")])
cli.execute(options)
''',81)
    cmd("library","show",v,refusal="head mismatch")
    seal=["state","seal-library","--version",v]
    plan=cmd(*seal)
    assert not plan["repairs"] and plan["update_head"]
    cmd(*seal,"--apply",plan["token"])
    second=cmd("library","show",v)
    assert len(second["notes"])==2
    third=post(second["revision"],"第三条")
    snapshot=cmd("state","backup")["id"]
    folder=root/".media_library"/v
    files=sorted(folder.glob("*.json"))
    content=[p.read_bytes() for p in files]
    for p in files[:2]:p.unlink()
    restore=["state","restore-library",snapshot,"--version",v]
    plan=cmd(*restore)
    assert len(plan["repairs"])==2
    lab.inject("editor",f'''
import cli
rename=Path.rename
def cutoff(self,to):
    result=rename(self,to)
    if self.suffix==".tmp" and Path(to).name.startswith("00000001-"):
        os._exit(82)
    return result
Path.rename=cutoff
cli.execute(cli.build_parser().parse_args(["state","restore-library","{snapshot}","--version","{v}","--apply","{plan['token']}"]))
''',82)
    assert files[0].read_bytes()==content[0] and not files[1].exists()
    cmd(*restore,"--apply",plan["token"],refusal="plan changed")
    again=cmd(*restore)
    assert [s["number"] for s in again["repairs"]]==[2]
    cmd(*restore,"--apply",again["token"])
    assert [p.read_bytes() for p in files]==content
    assert cmd("library","show",v)["revision"]==third
    assert not cmd("queue","list")["busy"]
    print("PASS abrupt child exits after writing a revision and after the first repair, stale plan refused, verified safe retry")


if __name__=="__main__":
    with temporary() as d:
        run(Lab(d))
