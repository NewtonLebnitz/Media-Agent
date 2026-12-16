"""Immutable project-local review revisions. Evidence never moves an editorial pointer."""
import hashlib
import json
import math
import os
import re
from uuid import uuid4

from consultation import unique_fields
from registry import now
from storage import ensure_space
from store import check_path

CAP = 512*1024
REV = re.compile(r"(\d{8})-([a-f0-9]{64})\.json")
TEXT = ("fact","quality","value","idea","risk","quote")
TYPES = ("still","frame","heard","watched")
FIELDS = set(TEXT) | {"method","tags","denied","unclear","at_ms","ms","candidate","uncertain"}


def require(test, message):
    if not test:
        raise ValueError(message)


def decode(raw):
    require(len(raw)<=CAP,"Review exceeds 512 KiB.")
    try:
        data=json.loads(raw.decode("utf-8-sig"),object_pairs_hook=unique_fields)
    except (ValueError,RecursionError) as exc:
        raise ValueError("Invalid review JSON.") from exc
    require(type(data) is dict,"Expected a review object.")
    return data


def text(value, limit, required=False):
    require(isinstance(value,str) and len(value)<=limit and not any(
        ord(c)<32 and c not in "\n\t" or 0xD800<=ord(c)<=0xDFFF for c in value),
        "Invalid or oversized review text.")
    value=value.strip()
    require(not required or value,"Missing review text.")
    return value


def normalize(item, info):
    require(type(item) is dict and not set(item)-FIELDS,"Unexpected observation fields.")
    method=item.get("method")
    require(method in TYPES,"Use still, frame, heard or watched.")
    seconds=info.get("seconds",0)
    length=round(seconds*1000)
    if method=="still":
        require(info["kind"]=="image" and not {"at_ms","ms"}.intersection(item),"Still requires a photograph.")
    elif method=="frame":
        at=item.get("at_ms")
        require(info.get("video") and type(at) is int and 0<=at<length and "ms" not in item,
                "A sampled frame needs one time, not a span.")
    else:
        span=item.get("ms")
        track=info.get("audio") if method=="heard" else info.get("video")
        require(track and type(span) is list and len(span)==2 and "at_ms" not in item
                and all(type(t) is int for t in span) and 0<=span[0]<span[1]<=length,
                "Invalid track or observation interval.")
        require(span[1]-span[0]<=90000,"Divide observations into spans of up to 90 seconds.")
    result=dict(item)
    for key in TEXT:
        result[key]=text(item.get(key,""),600,key=="fact")
    require(method=="heard" or not result["quote"],"A transcript requires a listening interval.")
    tags=item.get("tags",[])
    require(type(tags) is list and len(tags)<=16,"Use up to 16 tags.")
    result["tags"]=list(dict.fromkeys(text(t,40,True) for t in tags))
    for key in ("denied","unclear"):
        if key in item:
            values=item[key]
            require(type(values) is list and len(values)<=16,"Use up to 16 topic annotations.")
            result[key]=list(dict.fromkeys(text(v,60,True) for v in values))
    from library_search import normalized
    disallowed={normalized(v) for v in result.get("denied",[])}
    unclear={normalized(v) for v in result.get("unclear",[])}
    require("" not in disallowed|unclear and not disallowed.intersection(unclear),
            "Contradictory topic annotations.")
    for field in ("candidate","uncertain"):
        result[field]=item.get(field,False)
        require(type(result[field]) is bool,"Expected a boolean.")
    if result["candidate"]:
        require(not result["uncertain"] and all(result[k] for k in ("quality","value","idea","risk")),
                "Candidates need checked evidence, quality, value, proposed use and risks.")
    return result


def union(intervals):
    spans=[]
    for x,y in sorted(intervals):
        if spans and x<=spans[-1][1]:
            spans[-1][1]=max(y,spans[-1][1])
        else:
            spans.append([x,y])
    return spans


def coverage(notes, info):
    duration=round(1000*info.get("seconds",0))
    result={"still":any(x["method"]=="still" for x in notes),
            "frames_ms":sorted({x["at_ms"] for x in notes if x["method"]=="frame"})}
    for method,track in (("heard","audio"),("watched","video")):
        intervals=union(x["ms"] for x in notes if x["method"]==method)
        count=sum(y-x for x,y in intervals)
        result[method+"_ms"]=count
        result[method+"_ranges"]=intervals
        result[method+"_percent"]=math.floor(count*1000/duration)/10 if info.get(track) and duration else None
    return result


def directory(project, version):
    return check_path(check_path(project.root/".media_library")/version)


def entries(folder):
    if not folder.exists():
        return []
    require(folder.is_dir(),"Review folder is unavailable.")
    found=[]
    for p in folder.iterdir():
        if p.name.endswith(".tmp"):
            continue
        require(REV.fullmatch(p.name),"Unexpected review file. Preserve it.")
        found.append(p)
    found.sort()
    require(all(int(f.name[:8])==i for i,f in enumerate(found,1)),"Missing or conflicting review history.")
    return found


def revision(path):
    return path.name[9:-5]


def head_folder(project):
    return check_path(check_path(project.root/".media_state")/"library_heads")


def head(project,version):
    file=check_path(head_folder(project)/(version+".head"))
    if not file.exists():
        return None
    require(file.is_file() and file.stat().st_size<=100,"Invalid review head. Preserve it.")
    name=file.read_bytes().decode("ascii")
    require(REV.fullmatch(name),"Invalid review head. Preserve it.")
    return name


def durable(path,raw):
    with check_path(path).open("xb") as stream:
        stream.write(raw)
        stream.flush()
        os.fsync(stream.fileno())
    require(check_path(path).read_bytes()==raw,"Incomplete review. Preserve temporary file.")


def mark(project,version,name):
    folder=head_folder(project)
    folder.mkdir(exist_ok=True)
    target=check_path(folder/(version+".head"))
    stage=folder/(uuid4().hex+".tmp")
    durable(stage,name.encode("ascii"))
    stage.replace(check_path(target))


def validate(data,project,record,digest,number,parent):
    require(data.get("schema") in (1,2) and data.get("project")==project.project_id and
            data.get("version")==record["id"] and data.get("digest")==digest and
            data.get("media_sha256")==record["sha256"] and data.get("number")==number and
            data.get("parent")==parent,"Review does not belong to this publication or its history.")
    text(data.get("title"),100,True)
    text(data.get("utc"),100,True)
    text(data.get("author"),200,True)
    rows=data.get("notes")
    require(type(rows) is list and len(rows)<=512,"Invalid saved observations.")
    used=set()
    for n in rows:
        require(type(n) is dict and type(n.get("id")) is str and re.fullmatch("o_[a-f0-9]{32}",n["id"])
                and n["id"] not in used,"Invalid saved observation ID.")
        used.add(n["id"])
        body={k:v for k,v in n.items() if k!="id"}
        require(normalize(body,record["verification"])==body,"Invalid saved observation.")


def checked(file):
    path=check_path(file)
    require(path.is_file() and path.stat().st_size<=CAP,"Invalid review file.")
    raw=path.read_bytes()
    require(hashlib.sha256(raw).hexdigest()==revision(path),"Review checksum changed. Preserve the files.")
    return raw


def chain(project,record,digest,visit=None):
    version=record["id"]
    files=entries(directory(project,version))
    last=head(project,version)
    parent="new"
    data=dict(title="",notes=[],number=0)
    for i,p in enumerate(files,1):
        raw=checked(p)
        data=decode(raw)
        validate(data,project,record,digest,i,parent)
        parent=revision(p)
        if visit:
            visit(p,data,raw)
    if last or data.get("schema")==2:
        require(files and last==files[-1].name,"Review head mismatch. Inspect missing or interrupted revisions.")
    return {**data,"revision":parent,"protected":bool(last)}


def current(project,record,digest):
    return chain(project,record,digest)


def inspect_history(project,record,digest,opts):
    history=[]
    chosen={}
    numbers=set()
    if opts.action=="diff":
        numbers={opts.left,opts.right}
        require(len(numbers)==2 and min(numbers)>0,"Choose two distinct positive revision numbers.")
    elif opts.number is not None:
        numbers={opts.number}
    def capture(path,item,raw):
        history.append(dict(number=item["number"],revision=revision(path),parent=item["parent"],
                            title=item["title"],observations=len(item["notes"]),utc=item["utc"]))
        if item["number"] in numbers:
            chosen[item["number"]]=item
    last=chain(project,record,digest,capture)
    require(numbers==set(chosen),"Unknown review revision.")
    out=dict(version=record["id"],verified=len(history),protected=last["protected"],head=last["revision"])
    if opts.action=="history":
        return dict(out,history=history,selected=chosen.get(opts.number))
    a,b=chosen[opts.left],chosen[opts.right]
    left={n["id"]:n for n in a["notes"]}
    right={n["id"]:n for n in b["notes"]}
    def brief(row):
        return dict(number=row["number"],title=row["title"],coverage=coverage(row["notes"],record["verification"]))
    return dict(out,before=brief(a),after=brief(b),added=[n for k,n in right.items() if k not in left],
                retired=[n for k,n in left.items() if k not in right],unchanged=len(left.keys()&right.keys()))


def save(project,record,digest,base,payload,unchanged):
    require(not set(payload)-{"digest","title","notes","retire"} and payload.get("digest")==digest,
            "Expected the verified manifest digest for this exact version.")
    version=record["id"]
    old=current(project,record,digest)
    require(base==old["revision"],"Review changed. Read the current revision before editing.")
    title=text(payload.get("title",old["title"]),100,True)
    retire=payload.get("retire",[])
    require(type(retire) is list and all(isinstance(k,str) for k in retire) and
            set(retire)<={n["id"] for n in old["notes"]},"Unknown observation to retire.")
    added=payload.get("notes",[])
    require(type(added) is list and len(added)<=64,"Use up to 64 new observations per update.")
    notes=[n for n in old["notes"] if n["id"] not in retire]
    for item in added:
        notes.append({**normalize(item,record["verification"]),"id":"o_"+uuid4().hex})
    require(len(notes)<=512 and (added or retire or title!=old["title"]),"Empty change or observation limit.")
    require(notes or old["number"],"Initial review needs observations.")
    data=dict(schema=2,project=project.project_id,version=version,digest=digest,media_sha256=record["sha256"],
              title=title,notes=notes,author=project.conversation_ref,utc=now(),number=old["number"]+1,parent=base)
    raw=json.dumps(data,ensure_ascii=False,separators=(",",":")).encode()
    require(len(raw)<=CAP,"Review exceeds 512 KiB.")
    key=hashlib.sha256(raw).hexdigest()
    with project.publication_guard():
        require(current(project,record,digest)["revision"]==base,"Review changed. Recheck both copies.")
        unchanged()
        ensure_space(project.root,len(raw)+16384)
        folder=directory(project,version)
        folder.mkdir(parents=True,exist_ok=True)
        tmp=check_path(folder/(uuid4().hex+".tmp"))
        target=check_path(folder/(f'{data["number"]:08d}-{key}.json'))
        durable(tmp,raw)
        require(not target.exists(),"Review already exists.")
        unchanged()
        tmp.rename(target)
        mark(project,version,target.name)
    return dict(version=version,revision=key,number=data["number"],observations=len(notes),
                coverage=coverage(notes,record["verification"]))



def handoff(project):
    # Never open media or trust review content while resuming a conversation.
    try:
        folder=check_path(project.root/".media_library")
        if not folder.exists():
            return {}
        from store import VERSION_ID
        count=sum(1 for p in folder.iterdir() if VERSION_ID.fullmatch(p.name) and p.is_dir())
        return {"library":{"review_folders":count,"revalidate_with":"library ideas","verified":False}}
    except (OSError,ValueError):
        return {"library":{"status":"unavailable"}}
