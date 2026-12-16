"""Simulate pre-2.1.7 bytes and linked histories only in the test project."""
import hashlib
import json
from pathlib import Path
from lab import BASE,temporary
from v202_lab import Lab


def run(lab):
    def cmd(*args,**kw):
        return lab.run("a",*args,**kw)
    project=cmd("project","create","旧版")
    item=cmd("import","@",BASE/"tests/mandarin.wav","--ticket","audio")
    root=Path(item["path"]).parents[2]
    assert root.resolve().is_relative_to(lab.root)
    version=item["version"]["id"]
    row=cmd("library","show",version)
    doc=dict(schema=1,project=project["id"],version=version,digest=row["digest"],media_sha256=row["sha256"],
             title="旧分析",notes=[dict(id="o_"+"a"*32,method="heard",ms=[0,1000],fact="播报",
             candidate=False,uncertain=False,quote="",tags=[],quality="",value="",idea="",risk="")],
             author="archive",utc="2026-12-01",number=1,parent="new")
    raw=json.dumps(doc,ensure_ascii=False,separators=(",",":")).encode()
    folder=root/".media_library"/version
    folder.mkdir(parents=True)
    old=folder/("00000001-"+hashlib.sha256(raw).hexdigest()+".json")
    old.write_bytes(raw)
    assert not cmd("library","history",version)["protected"]
    backup=cmd("state","backup")["id"]
    assert cmd("library","history",version)["protected"] and old.read_bytes()==raw
    state=root/".media_backups"
    meta=json.loads((state/backup/"backup.json").read_bytes())
    meta.pop("library")
    content=json.dumps(meta,sort_keys=True).encode()
    legacy="b_"+hashlib.sha256(content).hexdigest()
    dest=state/legacy
    dest.mkdir()
    (dest/"backup.json").write_bytes(content)
    (dest/"work.sqlite3").write_bytes((state/backup/"work.sqlite3").read_bytes())
    assert not cmd("state","verify",legacy)["analysis_included"]
    cmd("state","restore-library",legacy,"--version",version,refusal="legacy backup")
    old.unlink()
    cmd("library","history",version,refusal="head mismatch")
    opts=("state","restore-library",backup,"--version",version)
    token=cmd(*opts)["token"]
    cmd(*opts,"--apply",token)
    assert old.read_bytes()==raw
    alt=json.dumps(dict(doc,title="分歧")).encode()
    altered=folder/("00000001-"+hashlib.sha256(alt).hexdigest()+".json")
    old.rename(altered)
    altered.write_bytes(alt)
    cmd(*opts,refusal="Divergent")
    assert altered.read_bytes()==alt and not old.exists()
    print("PASS pre-2.1.7 rows, legacy state, backup seal, full loss, foreign branch preserved")


if __name__=="__main__":
    with temporary() as tmp:
        run(Lab(tmp))
