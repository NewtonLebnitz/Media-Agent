"""Literal SRT comparison anchored in unique source intervals. No recognition or rewriting."""
from collections import defaultdict
from audio_video import read_cues
from store import sha256
from source_map import millis, Unmapped

LIMIT=600


def read(project,record):
    if "captions.srt" not in record["sidecars"]:
        return None if record["verification"].get("subtitles") else []
    path=project.artifact(record,"captions.srt")
    if path.stat().st_size>512*1024:
        raise Unmapped("subtitle_size_limit")
    if sha256(path)!=record["sidecar_sha256"]["captions.srt"]:
        raise ValueError("Subtitle changed during analysis.")
    items=read_cues(path,record["verification"]["seconds"])
    if len(items)>LIMIT:
        raise Unmapped("subtitle_count_limit")
    return [(millis(a),millis(b),text) for a,b,text in items]


def anchor(parts, cue):
    start,end,_=cue
    found=[p for p in parts if p.at<=start and end<=p.stop]
    if len(found)!=1:
        return None
    p=found[0]
    x,y=start-p.at+p.src,end-p.at+p.src
    return p.asset,x,y


def public(cue,num):
    return {"number":num+1,"ms":list(cue[:2]),"text":cue[2]}


def compare(cues_a,cues_b,parts_a,parts_b):
    if cues_a is None or cues_b is None:
        return {"status":"embedded_only","rows":[]}
    sides=(cues_a,cues_b)
    maps=(parts_a,parts_b)
    refs=[[anchor(maps[s],c) for c in items] for s,items in enumerate(sides)]
    assigned=[set(),set()]
    out=[]
    def emit(aa,bb,kind):
        assert assigned[0].isdisjoint(aa) and assigned[1].isdisjoint(bb)
        assigned[0].update(aa)
        assigned[1].update(bb)
        out.append(dict(kind=kind,a=[public(cues_a[i],i) for i in aa],
                        b=[public(cues_b[i],i) for i in bb]))
    def single(s,i,kind):
        emit([i] if s==0 else [],[i] if s==1 else [],kind)
    for s,items in enumerate(refs):
        for i,ref in enumerate(items):
            if ref is None:
                single(s,i,"crosses_cut")
                continue
            asset,x,y=ref
            # More than one placement, including partial overlaps, needs a decision.
            if any(sum(p.asset==asset and max(x,p.src)<min(y,p.end) for p in parts)>1 for parts in maps):
                single(s,i,"ambiguous")
    def free(s):
        return [i for i in range(len(refs[s])) if i not in assigned[s]]
    # Connected overlaps support 1:n and n:1. Keep many-to-many unresolved.
    edges=defaultdict(set)
    for i in free(0):
        a,x,y=refs[0][i]
        for j in free(1):
            b,u,v=refs[1][j]
            if a!=b or min(y,v)<=max(x,u):
                continue
            overlap=min(y,v)-max(x,u)
            if overlap*2<min(y-x,v-u):
                continue
            edges[(0,i)].add((1,j))
            edges[(1,j)].add((0,i))
    def pair(i,j):
        _,x,y=refs[0][i]
        _,u,v=refs[1][j]
        edited=cues_a[i][2]!=cues_b[j][2]
        timed=(x,y)!=(u,v)
        moved=cues_a[i][:2]!=cues_b[j][:2]
        kind=("text_timing" if timed and edited else "text" if edited else "timing" if timed
              else "shifted" if moved else "kept")
        emit([i],[j],kind)
        out[-1].update(source_delta_ms=[u-x,v-y],delta_ms=[cues_b[j][k]-cues_a[i][k] for k in (0,1)])
    for i in free(0):
        if i in assigned[0] or (0,i) not in edges:
            continue
        todo=[(0,i)]
        seen=set()
        while todo:
            node=todo.pop()
            if node not in seen:
                seen.add(node)
                todo.extend(edges[node]-seen)
        a,b=[sorted(idx for side,idx in seen if side==s) for s in (0,1)]
        if len(a)==len(b)==1:
            pair(a[0],b[0])
        elif min(len(a),len(b))==1 and "".join(cues_a[k][2] for k in a)=="".join(cues_b[k][2] for k in b):
            emit(a,b,"split" if len(a)==1 else "merged")
        else:
            emit(a,b,"ambiguous")
    # A nearby non-overlapping identical line can be a timing correction, never
    # assume that identical words spoken elsewhere have the same identity.
    candidates=defaultdict(list)
    for i in free(0):
        for j in free(1):
            a,x,y=refs[0][i]
            b,u,v=refs[1][j]
            if a==b and cues_a[i][2]==cues_b[j][2] and max(abs(x-u),abs(y-v))<=350:
                candidates[(0,i)].append(j)
                candidates[(1,j)].append(i)
    for i in free(0):
        js=candidates[(0,i)]
        if len(js)==1 and len(candidates[(1,js[0])])==1:
            pair(i,js[0])
    for s in (0,1):
        for i in free(s):
            single(s,i,"ambiguous" if candidates[(s,i)] else ("removed" if s==0 else "added"))
    return {"status":"srt","rows":sorted(out,key=lambda r:(r["b"] or r["a"])[0]["ms"][0])}
