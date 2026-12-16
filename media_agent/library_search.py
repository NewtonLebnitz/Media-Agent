"""Evidence retrieval. These are conservative text hints, never a semantic verdict."""
import re
import unicodedata
from collections import Counter
import library_notes as notes
from library_notes import require


def normalized(value):
    return "".join(c for c in unicodedata.normalize("NFKC",value).casefold() if c.isalnum())


BREAK=re.compile(r"[。？！；，、,.!?;\n]|但是|不过|而是|然而|但|却")
NEG=re.compile(r"(?:并未|没有|未曾|并非|不含|缺少|不见|未见|未说明|未交代|未提|没说|未说|未给出|没出现|未出现|未展示|无|不是|不在|看不到|听不到).{0,9}$")
MAYBE=re.compile(r"(?:疑似|像是|似乎|可能|或许|不确定|不能确认|无法确认|无法判断|看不清|听不清|尚待|待核实).{0,12}$")
VISUAL=("frame","watched","still")
POST_MAYBE=r"^(?:不确定|疑似|看不清|听不清|无法确认|尚不明确)"
POST_NEG=r"^(?:未说明|未出现|不存在|没有出现|未给出|未提及)"
REFERENCE=r"(?:提到|谈到|说到|原声|字幕).{0,6}$"
RULES=dict(split=BREAK.pattern,negative=NEG.pattern,maybe=MAYBE.pattern,
           afterMaybe=POST_MAYBE,afterNegative=POST_NEG,reference=REFERENCE)


def classify(n,term,fields,method):
    # Explicit, topic-specific annotations override phrase hints from legacy reviews.
    matched=[key for key,values in fields.items() if any(term in normalized(v) for v in values)]
    for field,stance in (("unclear","uncertain"),("denied","absent")):
        if any(term==normalized(x) for x in n.get(field,[])):
            return stance,[field]
    if not matched:
        return None,[]
    if n.get("uncertain"):
        return "uncertain",matched
    states=set()
    for key in ("fact","quote","srt"):
        for raw in fields.get(key,[]):
            for piece in BREAK.split(raw):
                line=normalized(piece)
                if not line or term not in line:
                    continue
                pos=line.index(term)
                before,after=line[:pos],line[pos+len(term):]
                if MAYBE.search(before) or re.match(POST_MAYBE,after):
                    states.add("uncertain")
                elif NEG.search(before) or re.match(POST_NEG,after):
                    states.add("absent")
                elif method in VISUAL and re.search(REFERENCE,before):
                    states.add("uncertain")
                else:
                    states.add("present")
    if len(states)>1:
        return "uncertain",matched
    return next(iter(states),"present"),matched


def find(rows,opts):
    ideas=opts.action=="ideas"
    only=getattr(opts,"captions_only",False)
    source=getattr(opts,"source",None)
    stance=getattr(opts,"stance",None)
    match=getattr(opts,"match","any")
    exclude=getattr(opts,"exclude",[])
    tag=normalized(notes.text(opts.tag,40,True)) if opts.tag is not None else None
    require(not only or source in (None,"srt"),"Conflicting evidence sources.")
    source="srt" if only else source
    require(source!="srt" or not tag and not ideas,"Tags and ideas require observations.")
    require(len(opts.term)<=16 and len(exclude)<=16,"Use at most 16 search terms and exclusions.")
    def clean(values):
        keys=list(dict.fromkeys(normalized(notes.text(t,120,True)) for t in values))
        require(all(keys),"Invalid search term.")
        return keys
    terms=clean(opts.term)
    blocked=clean(exclude)
    require(tag!="" and (terms or tag or ideas),"Provide a term or tag.")
    require(not set(blocked).intersection(terms),"A term is also excluded.")
    require(not (stance and getattr(opts,"uncertain",False)),"Choose one stance filter.")
    accepted={stance or "present"}
    if getattr(opts,"uncertain",False):
        accepted.add("uncertain")
    if stance=="all":
        accepted={"absent","uncertain","present"}
    hits=[]
    rejected=Counter()
    def consider(row,n,method):
        if source and not (source==method or source=="visual" and method in VISUAL):
            return
        cue=method=="srt"
        if not cue:
            if ideas and not n["candidate"] or tag and tag not in map(normalized,n["tags"]):
                return
            fields={"fact":[n["fact"]],"quote":[n["quote"]],"tag":n["tags"]}
            if ideas:
                fields.update(value=[n["value"]],idea=[n["idea"]])
        else:
            if tag or ideas:
                return
            fields={"srt":[n["text"]]}
        evidence={}
        matching=[]
        for t in terms:
            state,keys=classify(n,t,fields,method)
            if state:
                evidence[t]={"stance":state,"fields":keys}
                if state in accepted:
                    matching.append(t)
        overall="uncertain" if n.get("uncertain") else "present"
        if terms:
            if not evidence:
                return
            if not matching or match=="all" and len(matching)!=len(terms):
                rejected["stance_or_incomplete"]+=1
                return
            overall="present" if any(evidence[t]["stance"]=="present" for t in matching) else evidence[matching[0]]["stance"]
        elif overall not in accepted:
            return
        if any(classify(n,t,fields,method)[0] in ("present","uncertain") for t in blocked):
            rejected["excluded"]+=1
            return
        eligible=bool(n.get("candidate")) and all(e["stance"]=="present" for e in evidence.values())
        if ideas and not eligible:
            return
        matched=sorted({k for t in matching for k in evidence[t]["fields"]})
        hit=dict(version=row["version"],title=row["title"],kind=row["kind"],origin="srt" if cue else "observation",
                 evidence=n,matched=matched or ["tag" if tag else "candidate"],sources=[method],stance=overall,
                 terms=evidence,eligible_candidate=eligible,satisfied=matching,missing=[t for t in terms if t not in matching])
        if not cue:
            hit.update(related=row["related"],used_by=row["used_by"])
        hits.append(hit)
    for row in rows:
        for n in row["notes"]:
            consider(row,n,n["method"])
        for cue in row["cues"]:
            consider(row,cue,"srt")
    # Join equal time spans only after filtering. Never fabricate overlap or transfer a term across tracks.
    grouped=[]
    earlier={}
    for h in hits:
        n=h["evidence"]
        if "ms" in n:
            key=(h["version"],*n["ms"],h["stance"],tuple(h["satisfied"]))
            first=earlier.setdefault(key,h)
            method=h["sources"][0]
            if method not in first["sources"]:
                first["sources"].append(method)
                first.setdefault("also",[]).append({k:h[k] for k in ("origin","matched","terms","evidence")})
                continue
        grouped.append(h)
    grouped.sort(key=lambda h:(h["stance"]!="present",len(h["missing"]),not h["eligible_candidate"],
                               ideas and bool(h.get("used_by")),h["origin"]=="srt",h["version"]))
    return dict(matches=len(grouped),hits=grouped[:100],hits_truncated=len(grouped)>100,raw_matches=len(hits),
                rejected=dict(rejected),not_reviewed=[r["version"] for r in rows if not r["notes"]],
                coverage=[{k:r[k] for k in ("version","coverage","subtitle_status")} for r in rows],
                interpretation="One observation or cue per match. Polarity is a hint. Recheck media and uncovered spans.")
