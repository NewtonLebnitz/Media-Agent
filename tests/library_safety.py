"""Isolated CLI, source validity, privacy, correction history, and competing review drafts."""
from pathlib import Path
import hashlib
import json
import subprocess
from lab import BASE,temporary,env_for
from v202_lab import Lab


def exercise(lab):
    def command(*args,user="a",**kw):
        return lab.run(user,*args,**kw)
    def lib(*args,**kw):
        return command("library",*args,**kw)
    project=command("project","create","第一组")
    command("project","open",project["id"],user="b")
    command("project","create","另一组",user="x")
    w=command("work","create","场馆")["id"]
    other=command("work","create","预告")["id"]
    original=BASE/"tests/mandarin.wav"
    disposable=lab.root/"备份.wav"
    disposable.write_bytes(original.read_bytes())
    item=command("import","@",disposable,"--work",w,"--rev",0,"--ticket","raw")
    v=item["version"]["id"]
    path=Path(item["path"])
    root=path.parents[2]
    store=root/".media_library"
    assert root.resolve().is_relative_to(lab.root) and not store.exists()
    duplicate=command("import","@",disposable,"--work",other,"--rev",0,"--ticket","second")["version"]["id"]
    inventory=lib("list","--imports")
    assert len(inventory["items"])==2 and inventory["items"][0]["duplicates"]==[duplicate]
    assert len(lib("list","--work",w)["items"])==1
    assert lib("list","--limit",1)["next_offset"]==1 and lib("list","--offset",1)["next_offset"] is None
    lib("list","--limit",33,refusal="limit")
    lib("list","--work",w,user="x",refusal="Unknown")
    lib("show",v,user="x",refusal="Unknown")
    lib("show","latest",refusal="Unknown")
    check=lib("scan",v,"--original",disposable)
    assert not store.exists() and check["external"]=="matched" and not check["coverage_changed"]
    assert check["item"]["coverage"]["heard_ms"]==0
    assert check["item"]["duplicates"]==[duplicate]
    lib("scan",v,"--seconds",16,refusal="window")
    lib("scan",v,"--start","nan",refusal="window")
    digest=check["item"]["digest"]
    def post(payload,base="new",user="a",fail=None):
        p=subprocess.run([*lab.cli,"library","review",v,"--base",base],input=json.dumps(payload,ensure_ascii=False),
                         env=env_for(user),cwd=lab.root,timeout=25,capture_output=True,encoding="utf8")
        if fail:
            assert p.returncode and fail in p.stderr and "Traceback" not in p.stderr,p.stderr
        else:
            assert p.returncode==0,p.stderr
            return json.loads(p.stdout)
    hit=dict(method="heard",ms=[0,3300],fact="开放时间，早上九点",tags=["播报"],candidate=True,
             quality="人声可辨",value="给出开放起点",idea="配时间说明",risk="别省略下午结束时间")
    doc=dict(title="播报",digest=digest,notes=[hit])
    post(doc,user="x",fail="Unknown")
    post(dict(doc,digest="incorrect"),fail="digest")
    post(dict(doc,select_as_working=True),fail="digest")
    for change,message in ((dict(method="watched"),"interval"),(dict(ms=[0,5593]),"interval"),
                           (dict(ms=[0,True]),"interval"),(dict(method="frame"),"sampled"),
                           (dict(uncertain=True),"Candidates"),(dict(quality=""),"Candidates")):
        post(dict(doc,notes=[dict(hit,**change)]),fail=message)
    assert not store.exists()
    a=post(doc)
    post(doc,user="b",fail="Review changed")
    assert not lib("show",duplicate)["notes"]
    old=lib("show",v,user="b")
    assert old["revision"]==a["revision"] and old["coverage"]["heard_ms"]==3300
    assert lib("find","--tag","播报",user="b")["matches"]==1
    assert lib("find","--term","早上 九点")["matches"]==1
    assert lib("find","--term","早上",user="x")["matches"]==0
    assert lib("ideas","--work",other)["matches"]==0
    assert lib("ideas",user="b")["matches"]==1
    assert len(command("history","@"))==2
    b=post(dict(digest=digest,notes=[dict(method="heard",ms=[3000,5592],fact="下午五点"),
                                     dict(method="heard",ms=[3000,4500],fact="身份假设",uncertain=True)]),a["revision"],"b")
    assert b["coverage"]["heard_ms"]==5592 and b["coverage"]["heard_percent"]==100
    assert lib("find","--term","身份假设")["matches"]==0
    assert lib("find","--term","身份假设","--uncertain")["matches"]==1
    assert not command("resume")["working_version"]
    c=post(dict(digest=digest,retire=[old["notes"][0]["id"]]),b["revision"])
    assert c["coverage"]["heard_ms"]==2592 and not lib("ideas")["hits"]
    assert len(list((store/v).glob("*.json")))==3
    post(doc,b["revision"],fail="Review changed")
    command("project","archive","@")
    post(doc,c["revision"],fail="read-only")
    assert lib("show",v)["revision"]==c["revision"]
    command("project","restore","@")
    disposable.write_bytes(b"other")
    changed=lib("scan",v,"--original",disposable)
    assert changed["status"]=="external_changed" and "item" not in changed
    assert path.read_bytes()==original.read_bytes()
    saved=path.read_bytes()
    # Equal size media change with original timestamp must not reuse reviewed content.
    import os
    stamp=path.stat()
    path.write_bytes(saved[:-1]+bytes([saved[-1]^1]))
    os.utime(path,ns=(stamp.st_atime_ns,stamp.st_mtime_ns))
    lib("show",v,refusal="modified")
    partial=lib("find","--term","下午")
    assert partial["partial"] and not partial["hits"] and partial["unavailable"][0]["version"]==v
    path.write_bytes(saved)
    assert lib("show",v)["revision"]==c["revision"]
    local_record=sorted((store/v).glob("*.json"))[-1]
    content=local_record.read_bytes()
    local_record.write_bytes(content+b" ")
    lib("show",v,refusal="checksum changed")
    local_record.write_bytes(content)
    folder=store/duplicate
    folder.mkdir()
    first=sorted((store/v).glob("*.json"))[0]
    (folder/first.name).write_bytes(first.read_bytes())
    lib("show",duplicate,refusal="does not belong")
    assert not command("queue","list")["busy"]
    assert command("resume")["version_count"]==2
    print("PASS imports, duplicate, pagination, scoped work, stdin, digest, coverage union, CAS, correction, archive, "
          "uncertainty, isolation, external update, same-size tamper, altered or foreign review",lab.ok,lab.blocked)


if __name__=="__main__":
    with temporary() as tmp:
        exercise(Lab(tmp))
