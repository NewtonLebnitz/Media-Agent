"""Small Windows integration test for the queue journal's lifetime."""
import subprocess
import sys
from lab import temporary, env_for
from v202_lab import Lab

setup="""
import time,sys,os
from pathlib import Path
assert Path.cwd().name.startswith("test-") and Path.cwd().parent.name=="test-runs"
sys.path.insert(0,str(Path.cwd()/"media_agent"))
import scheduler as s
"""
writer=setup+"""
with s.transaction() as db:
    db.execute("CREATE TABLE guardtest(n INTEGER)")
    db.execute("INSERT INTO guardtest VALUES(0)")
for i in range(12):
    with s.transaction() as db:
        db.execute("UPDATE guardtest SET n=n+1")
        if i==0:print("writing",flush=True)
        time.sleep(.012)
    time.sleep(.012)
"""
reader=setup+"""
original=s.check_path
observed=[]
def checked(path):
    if path.name.endswith("-journal"):
        assert not path.exists(), "checked while the writer owned a live journal"
        observed.append(path.name)
    return original(path)
s.check_path=checked
for i in range(12):
    with s.transaction() as db:db.execute("SELECT n FROM guardtest").fetchone()
    time.sleep(.013)
assert len(observed)==12
"""
with temporary() as tmp:
    app=Lab(tmp)
    kw=dict(cwd=tmp,env=env_for("reader"),stdout=subprocess.PIPE,stderr=subprocess.PIPE,encoding="utf8")
    cmd=[sys.executable,"-B","-X","utf8","-c"]
    with subprocess.Popen([*cmd,writer],**kw) as first:
        assert first.stdout.readline().strip()=="writing"
        second=subprocess.run([*cmd,reader],timeout=12,**kw)
        _,err=first.communicate(timeout=12)
        assert not first.returncode and not second.returncode,(err,second.stderr)
    crash=subprocess.run([*cmd,setup+"\nwith s.journal_guard():os._exit(43)"],timeout=8,**kw)
    assert crash.returncode==43
    final=subprocess.run([*cmd,setup+"""
from unittest.mock import patch
with s.transaction() as db:assert db.execute("SELECT n FROM guardtest").fetchone()[0]==12
orig=s.check_path
def refuse(path):
    if path.name.endswith("-journal"):raise ValueError("unsafe journal")
    return orig(path)
with patch.object(s,"check_path",refuse):
    try:
        with s.transaction():raise AssertionError("verification bypassed")
    except ValueError as e:assert str(e)=="unsafe journal"
with s.transaction():pass
"""],timeout=8,**kw)
    assert not final.returncode,final.stderr
    print("PASS 12 interleaved journal writes and 12 reads, crash releases lock, unsafe journal still refused")
