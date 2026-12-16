"""Read/write exact analysis bytes in the project snapshot. Repair only one selected history."""
import hashlib
import json
import os
from uuid import uuid4
import budget
import scheduler
import library_catalog as catalog
import library_notes as notes
from library_notes import require
from storage import ensure_space,check_mount
from store import VERSION_ID,check_path,sha256


def reviewed(project):
    versions=set()
    folder=check_path(project.root/".media_library")
    if folder.exists():
        for p in folder.iterdir():
            require(VERSION_ID.fullmatch(p.name) and check_path(p).is_dir(),"Unexpected review directory.")
            versions.add(p.name)
    heads=notes.head_folder(project)
    if heads.exists():
        for p in heads.iterdir():
            if p.name.endswith(".tmp"):
                continue
            require(p.suffix==".head" and VERSION_ID.fullmatch(p.stem) and check_path(p).is_file(),
                    "Unexpected review head.")
            versions.add(p.stem)
    return sorted(versions)


def capture(project,stage):
    # One streamed file avoids the allocation cost of thousands of small copies on exFAT.
    versions=reviewed(project)
    path=check_path(stage/"reviews.jsonl")
    counts=dict(format=1,versions=0,revisions=0,bytes=0)
    old=[]
    if versions:
        items,_=catalog.inventory(project)
    with path.open("xb") as stream:
        def visit(p,data,raw):
            require(b"\n" not in raw,"Unexpected multiline review.")
            ensure_space(project.root,len(raw)+65536)
            stream.write(raw+b"\n")
            counts["revisions"]+=1
            counts["bytes"]+=len(raw)+1
        for v in versions:
            require(v in items,"Analysis has no verified publication. Preserve it.")
            row,r=items[v]
            last=notes.chain(project,r,row["digest"],visit)
            if last["number"]:
                counts["versions"]+=1
                if not last["protected"]:
                    old.append((v,f'{last["number"]:08d}-{last["revision"]}.json'))
        stream.flush()
        os.fsync(stream.fileno())
    counts["sha256"]=sha256(path)
    verify(stage,counts,project)
    return counts,old


def verify(folder,info,project):
    if info is None:
        return None
    path=check_path(folder/"reviews.jsonl")
    require(info["format"]==1 and path.is_file() and path.stat().st_size==info["bytes"]
            and sha256(path)==info["sha256"],"Missing or altered analysis backup.")
    prior=""
    n=groups=total=0
    parent="new"
    with path.open("rb") as f:
        while line:=f.readline(notes.CAP+2):
            require(line.endswith(b"\n"),"Truncated analysis backup.")
            raw=line[:-1]
            data=notes.decode(raw)
            v=data["version"]
            require(VERSION_ID.fullmatch(v) and v>=prior and data["project"]==project.project_id,
                    "Foreign backup record.")
            if v!=prior:
                n=0
                parent="new"
                groups+=1
                prior=v
            n+=1
            total+=1
            require(data["number"]==n and data["parent"]==parent,"Broken backup history.")
            parent=hashlib.sha256(raw).hexdigest()
    require((total,groups)==(info["revisions"],info["versions"]),"Unexpected backup counts.")
    return path


def selection(path,v):
    # Index offsets instead of keeping every historical JSON in memory.
    result={}
    with path.open("rb") as f:
        while True:
            offset=f.tell()
            line=f.readline(notes.CAP+2)
            if not line:
                break
            require(line.endswith(b"\n"),"Truncated analysis backup.")
            data=notes.decode(line[:-1])
            if data["version"]==v:
                h=hashlib.sha256(line[:-1]).hexdigest()
                i=data["number"]
                result[i]=(f"{i:08d}-{h}.json",offset,len(line)-1)
    require(result,"Version not in analysis backup.")
    return result


def source(pack,entry):
    name,offset,size=entry
    with check_path(pack).open("rb") as f:
        f.seek(offset)
        raw=f.read(size)
    require(hashlib.sha256(raw).hexdigest()==name[9:-5],"Backup changed during restore.")
    return raw


def plan(project,row,record,backup,pack,chosen):
    v=record["id"]
    folder=notes.directory(project,v)
    observed=notes.head(project,v)
    by_number={}
    if folder.exists():
        for p in folder.iterdir():
            if p.name.endswith(".tmp"):
                continue
            require(notes.REV.fullmatch(p.name) and check_path(p).is_file(),"Unexpected review file.")
            i=int(p.name[:8])
            require(i not in by_number and i>0,"Conflicting review history.")
            by_number[i]=p
    facts=[]
    repairs=[]
    parent="new"
    limit=max(len(chosen),max(by_number,default=0))
    require(limit and limit<=len(chosen)+len(by_number),"Backup does not cover the missing revisions.")
    for i in range(1,limit+1):
        p=by_number.get(i)
        saved=chosen.get(i)
        require(saved or p,"Backup does not cover the missing revisions.")
        name=saved[0] if saved else p.name
        require(not p or p.name==name,"Divergent review history. Keep both copies.")
        h=sha256(p) if p else None
        facts.append((name,h))
        if h!=name[9:-5]:
            require(saved,"A newer revision is unavailable in this backup.")
            raw=source(pack,saved)
            repairs.append(dict(number=i,action="preserve_and_repair" if p else "fill_gap",previous=h))
        else:
            raw=notes.checked(p)
        data=notes.decode(raw)
        notes.validate(data,project,record,row["digest"],i,parent)
        parent=name[9:-5]
    if observed:
        index=int(observed[:8])
        require(0<index<=limit and facts[index-1][0]==observed,
                "Backup cannot account for the recorded review head. Find a newer backup.")
    target=facts[-1][0]
    material=[project.project_id,v,row["digest"],backup,observed,facts]
    token=hashlib.sha256(json.dumps(material,separators=(",",":")).encode()).hexdigest()
    return dict(version=v,backup=backup,repairs=repairs,keep_newer=max(0,limit-len(chosen)) if backup else 0,
                head=target,update_head=observed!=target,token=token)


def restore(project,opts):
    import snapshots
    v=opts.version
    require(VERSION_ID.fullmatch(v),"Expected an explicit version.")
    key=getattr(opts,"backup",None)
    items,_=catalog.inventory(project,v)
    require(v in items,"Unknown publication in this project.")
    row,r=items[v]
    with scheduler.admitted(project,opts,budget.estimate([r["verification"]])):
        unchanged,_=catalog.verify(project,row,r)
        def inspect():
            pack=None
            chosen={}
            if key:
                db,info=snapshots.read(project,key)
                pack=verify(db.parent,info.get("library"),project)
                require(pack,"This legacy backup contains no review records.")
                chosen=selection(pack,v)
            return plan(project,row,r,key,pack,chosen),pack,chosen
        request,_,_=inspect()
        unchanged()
        if opts.apply is None:
            return dict(request,dry_run=True,changed=False)
        require(opts.apply==request["token"],"Restore plan changed. Inspect again.")
        with project.publication_guard():
            current,pack,chosen=inspect()
            require(current==request,"Restore plan changed. Inspect again.")
            repairs=current["repairs"]
            if not repairs and not current["update_head"]:
                return dict(request,changed=False,dry_run=False)
            ensure_space(project.root,sum(chosen[x["number"]][2] for x in repairs)+65536)
            folder=notes.directory(project,v)
            saved=[]
            unchanged()
            folder.mkdir(exist_ok=True,parents=True)
            for step in repairs:
                entry=chosen[step["number"]]
                dst=check_path(folder/entry[0])
                tmp=check_path(folder/(uuid4().hex+".tmp"))
                notes.durable(tmp,source(pack,entry))
                unchanged()
                check_mount(project)
                require((sha256(dst) if dst.exists() else None)==step["previous"],"Restore plan changed.")
                if dst.exists():
                    preserved=check_path(project.root/".media_state")/("preserved-review-"+uuid4().hex+".bin")
                    dst.rename(check_path(preserved))
                    saved.append(preserved.name)
                # Never replace a healthy revision. A retry may fill only the remaining gaps.
                tmp.rename(dst)
            unchanged()
            check_mount(project)
            if current["update_head"]:
                notes.mark(project,v,current["head"])
            latest=notes.current(project,r,row["digest"])
            require(latest["revision"]==current["head"][9:-5],"Restored head mismatch.")
            return dict(request,dry_run=False,changed=True,preserved=saved,revision=latest["revision"])
