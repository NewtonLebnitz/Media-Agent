"""Transactional migration and backups, exclusively inside a disposable CLI."""
import hashlib
import shutil
from pathlib import Path

from lab import BASE, temporary
from v202_lab import Lab


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def exercise(folder):
    lab = Lab(folder)
    owner = "editor"
    def call(*args, **opts):
        return lab.run(owner, *args, **opts)
    p = "迁移验证"
    home = Path(folder)/"projects"/p
    live = home/".media_state/work.sqlite3"
    call("project", "create", p)
    original = BASE.parent/"old"
    staged = lab.root/"media_agent"
    # In the private staging lab, actually run the previously deployed CLI.
    legacy = BASE.name == "stage" and BASE.parent.name == "v214-lab" and (original/"cli.py").exists()
    if legacy:
        staged.rename(lab.root/"new")
        shutil.copytree(original, staged)
    else:
        lab.inject(owner, """
import sqlite3,workflow
directory=project.root/'.media_state'
directory.mkdir()
with sqlite3.connect(directory/'work.sqlite3') as db:
    for sql in workflow.SCHEMA: db.execute(sql)
    db.execute('INSERT INTO identity VALUES (?)',(project.project_id,))
    db.execute('PRAGMA user_version=1')
""",0)
    w = call("work","create","已有作品")["id"]
    v = call("import","@",BASE/"tests/mandarin.wav","--work",w,"--rev",0,"--ticket","old")["version"]["id"]
    first = call("state","backup")["id"]
    call("work","mark",w,"working",v,"--rev",0,"--note","明确采用")
    backup = call("state","backup")["id"]
    if legacy:
        staged.rename(lab.root/"legacy")
        (lab.root/"new").rename(staged)
    before = digest(live)
    assert call("state","upgrade")["schema"] == 1
    assert call("state","verify",backup)["same_versions"]
    assert digest(live) == before
    call("state","upgrade","--apply",first,refusal="not the current")
    assert digest(live) == before
    lab.inject(owner,"""
import workflow,edition_schema
def fail(db):
    db.execute(edition_schema.DDL[0])
    raise ValueError('simulated ddl failure')
edition_schema.install=fail
try: edition_schema.upgrade(project,'"""+backup+"""')
except ValueError as e: assert 'ddl failure' in str(e)
else: raise AssertionError
""",0)
    assert digest(live) == before
    lab.inject(owner,"""
import workflow,edition_schema
with workflow.connect(project,True) as db:
    edition_schema.install(db)
    os._exit(81)
""",81)
    assert call("state","upgrade")["schema"]==1
    assert call("state","upgrade","--apply",backup)["changed"]
    assert call("state","upgrade")=={"schema":2,"changed":False}
    assert call("resume")["working_version"]==v
    assert call("state","verify",backup)["same_versions"]
    new = call("state","backup")["id"]
    assert call("state","verify",new)["counts"]["branches"]==0
    call("state","restore",backup,refusal="Healthy")
    if legacy:
        staged.rename(lab.root/"new")
        (lab.root/"legacy").rename(staged)
        call("resume",refusal="Unknown work database format")
        staged.rename(lab.root/"legacy")
        (lab.root/"new").rename(staged)
    for i,key in enumerate([backup,new]):
        live.rename(live.with_name(f"preserved-{i}"))
        token = call("state","restore",key)["token"]
        call("state","restore",key,"--apply","wrong",refusal="plan changed")
        assert call("state","restore",key,"--apply",token)["restored"]==key
        assert call("state","upgrade")["schema"]==i+1
        assert call("resume")["working_version"]==v
    print("PASS migration, stale backup, transaction failure, abrupt exit, both restores, old CLI",legacy,lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as temp:
        exercise(temp)
