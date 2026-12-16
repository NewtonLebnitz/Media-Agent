"""Journal bounds, failure isolation and a changed manifest before the next publish."""
from pathlib import Path
import hashlib
import json
import subprocess
from lab import BASE,temporary,env_for
from v202_lab import Lab


def test(lab):
    def call(*args,**kw):
        return lab.run("a",*args,**kw)
    owner=call("project","create","先行")
    other=lab.run("b","project","create","另一部")
    lab.run("c","project","open",owner["id"])
    folder=lab.root/".runtime/diagnostics"
    assert not call("diagnostics","list")["events"] and not folder.exists()
    recording=BASE/"tests/mandarin.wav"
    initial=call("import","@",recording,"--ticket","fixture")
    v=initial["version"]["id"]
    assert not folder.exists()
    lab.inject("a",'''
from concurrent.futures import ThreadPoolExecutor
import incidents,sqlite3
def fault(i):
    with incidents.operation("trim"):
        incidents.bind(project)
        incidents.report("ffprobe","unexpected_eof",attempt=i)
for i in range(65):fault(i)
before=incidents.recent(project,64)
assert [e["attempt"] for e in before]==list(range(64,0,-1))
with ThreadPoolExecutor(max_workers=2) as workers:
    list(workers.map(fault,[65,66]))
after=incidents.recent(project,64)
assert {e["attempt"] for e in after}==set(range(3,67))
assert len({e["trace"] for e in after})==64
# A busy diagnostic journal must not mask the underlying read or damage old rows.
db=incidents.database(project.project_id,True)
try:
    fault(67)
finally:
    db.close()
assert incidents.recent(project,64)==after
''',0)
    recent=lab.run("c","diagnostics","list","--limit",64)["events"]
    assert len(recent)==64 and len(call("diagnostics","list")["events"])==10
    assert not lab.run("b","diagnostics","list")["events"]
    home=Path(initial["path"]).parent
    manifest=home/"manifest.json"
    old=manifest.read_bytes()
    digest=hashlib.sha256(Path(initial["path"]).read_bytes()).hexdigest()
    manifest.write_bytes(old+b" ")
    p=subprocess.run([*lab.cli,"gain","@","--from",v,"--db","-3","--ticket","private_attempt"],
                     cwd=lab.root,env=env_for("a"),capture_output=True,encoding="utf8",timeout=20)
    assert p.returncode and "manifest changed" in p.stderr and "Traceback" not in p.stderr,p.stderr
    latest=call("diagnostics","list","--limit",1)["events"][0]
    assert latest["trace"] in p.stderr and latest["component"]=="manifest" and latest["version"]==v
    assert "private_attempt" not in json.dumps(latest)
    assert len(list(home.parent.iterdir()))==1 and sha_file(initial)==digest
    assert not call("recover","inspect")["pending"]
    assert not call("queue","list")["busy"]
    manifest.write_bytes(old)
    call("project","archive","@")
    assert call("diagnostics","check","--version",v)["verified"]
    assert call("diagnostics","list","--limit",1)["events"][0]==latest
    call("project","restore","@")
    # In the disposable fixture, swap just the diagnostic database. Reject the wrong owner.
    foreign=folder/(other["id"]+".sqlite3")
    foreign.write_bytes((folder/(owner["id"]+".sqlite3")).read_bytes())
    lab.run("b","diagnostics","list",refusal="identity mismatch")
    assert call("diagnostics","list","--limit",1)["events"][0]==latest
    print("PASS 64-row bound, contention, journal lock, same-project handoff, foreign journal, "
          "archive read, CLI trace, changed manifest before publishing, no extra version")


def sha_file(item):
    return hashlib.sha256(Path(item["path"]).read_bytes()).hexdigest()


if __name__=="__main__":
    with temporary() as folder:
        test(Lab(folder))
