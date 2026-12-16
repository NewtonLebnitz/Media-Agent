"""Review an Agent's evidence, assumptions and questions. No NLP or write path."""
import math
import re

from deep_scout import merged
from workflow import belongs, connect, get

PRIORITY = ("conflict", "meaning", "audience", "delivery", "style")
MODES = ("explore", "critique", "direct", "delegated")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def obj(value, keys):
    require(isinstance(value, dict) and not set(value)-set(keys.split()), "Unexpected review fields.")
    return value


def text(value):
    require(isinstance(value, str) and 0<len(value.strip())<=1500 and "\0" not in value,
            "A short nonempty review statement is required.")
    return value.strip()


def key(value):
    require(re.fullmatch(r"[a-z][a-z0-9_]{0,39}",text(value)), "Invalid evidence or decision key.")
    return value.strip()


def items(value):
    require(isinstance(value, list) and len(value)<=200, "Expected a bounded review list.")
    return value


def number(value):
    require(type(value) in (int,float) and abs(value)<1e12 and math.isfinite(value), "Invalid coordinate.")
    return value


def times(value):
    require(len(items(value))==2, "A range needs two endpoints.")
    return [number(v) for v in value]


def facts(value):
    require(isinstance(value,dict), "Use a map of current answers.")
    result = {key(k):text(v) for k,v in value.items()}
    require(len(value)==len(result), "Duplicate review key.")
    return result


def unique_fields(pairs):
    data = dict(pairs)
    require(len(data)==len(pairs), "Duplicate JSON key.")
    return data


def rectangle(at,media):
    require(len(items(at))==4 and all(type(n) is int for n in at),"Expected four integer pixels.")
    x,y,w,h=at
    require(0<=x<x+w<=media["width"] and 0<=y<y+h<=media["height"],"Image rectangle out of bounds.")
    return x,y,x+w,y+h


def framing_check(spec,media,checked):
    """Largest exact integer crop covering all manually marked, oriented rectangles."""
    require(checked,"Review image before planning a crop.")
    obj(spec,"ratio must_include")
    ratio=items(spec.get("ratio"))
    require(len(ratio)==2 and all(type(n) is int and 0<n<=100000 for n in ratio),"Invalid crop ratio.")
    boxes=[rectangle(r,media) for r in items(spec.get("must_include"))]
    require(boxes,"Mark at least one required region.")
    left,top=min(b[0] for b in boxes),min(b[1] for b in boxes)
    right,bottom=max(b[2] for b in boxes),max(b[3] for b in boxes)
    u,v=(n//math.gcd(*ratio) for n in ratio)
    w,h=media["width"],media["height"]
    scale=min(w//u,h//v)
    cw,ch=u*scale,v*scale
    dx,dy=max(0,right-left-cw),max(0,bottom-top-ch)
    crop=None
    if not (dx or dy):
        x=min(max(0,(left+right-cw)//2),w-cw)
        y=min(max(0,(top+bottom-ch)//2),h-ch)
        crop=[x,y,cw,ch]
    return dict(ratio=[u,v],required=[left,top,right-left,bottom-top],largest=[cw,ch],
                shortfall=[dx,dy],candidate=crop,conflict=crop is None)


def turn_map(turns,heard,duration):
    """Merge each supplied label first so self overlaps do not count as crosstalk."""
    spans={}
    for turn in items(turns):
        obj(turn,"speaker at")
        name=text(turn.get("speaker"))
        start,end=times(turn.get("at"))
        require(any(a<=start<end<=b for a,b in heard),"Speaker turn outside heard audio.")
        spans.setdefault(name,[]).append([start,end])
    by_label={k:merged(v,0,duration) for k,v in spans.items()}
    edges={}
    for ranges in by_label.values():
        for a,b in ranges:
            edges[a]=edges.get(a,0)+1
            edges[b]=edges.get(b,0)-1
    active=peak=0
    prev=0
    overlap=[]
    for t,change in sorted(edges.items()):
        if active>=2:
            overlap.append([prev,t])
        active+=change
        peak=max(peak,active)
        prev=t
    return by_label,merged(overlap,0,duration),peak


def missing(ranges, total):
    result=[]
    start=0
    for a,b in ranges:
        if a>start:
            result.append([start,a])
        start=b
    if start<total:
        result.append([start,total])
    return result


def continuous_runs(spans):
    """Keep playback order. Only adjacent source boundaries preserve a complete utterance."""
    runs=[]
    for a,b in spans:
        if runs and runs[-1][1]==a:
            runs[-1][1]=b
        else:
            runs.append([a,b])
    return runs


def difference(ranges,other):
    """Source coverage lost, independent of order or repetition."""
    lost=[]
    for a,b in ranges:
        for x,y in other:
            if x>=b:
                break
            if x>a:
                lost.append([a,x])
            a=max(a,y)
            if a>=b:
                break
        if a<b:
            lost.append([a,b])
    return lost


def compare_plans(spec,media,coverage,keep,target,known):
    """Check a single source at original speed. Never choose an artistic winner."""
    obj(spec,"options minimum_seconds source_order")
    options=items(spec.get("options"))
    require(media.get("seconds") and 1<=len(options)<=5,"Use 1 to 5 timed options.")
    floor=number(spec.get("minimum_seconds",0))
    require(0<=floor and (target is None or floor<=target),"Invalid duration bounds.")
    ordered=spec.get("source_order",False)
    require(type(ordered) is bool,"Expected boolean source_order.")
    duration=media["seconds"]
    out={}
    signatures={}
    covered={}
    for option in options:
        obj(option,"id intent cost spans when revises medium")
        medium=option.get("medium","source")
        require(medium in ("source","audio","silent_video"),"Invalid plan medium.")
        if medium=="audio":
            require(media.get("audio"),"No audio for this plan.")
        if medium=="silent_video":
            require(media.get("video"),"No video for this plan.")
        name=key(option.get("id"))
        require(name not in out,"Duplicate plan id.")
        spans=[times(r) for r in items(option.get("spans"))]
        require(1<=len(spans)<=24,"Use 1 to 24 spans per option.")
        union=merged(spans,0,duration)
        runs=continuous_runs(spans)
        joins=[]
        issues=[]
        min_span=1/30 if media.get("video") else .001
        for i,(a,b) in enumerate(spans):
            require(b-a>=min_span,"Span too short for this source.")
            if medium!="silent_video" and media.get("audio") and not any(x<=a and b<=y for x,y in coverage["heard"]):
                issues.append(["unheard",i])
            if medium!="audio" and media.get("video") and not any(a<=t<b for t in coverage["seen_frames"]):
                issues.append(["unsampled",i])
            if i:
                prev=spans[i-1][1]
                offset=math.fsum(y-x for x,y in spans[:i])
                joins.append(dict(at=round(offset,6),out=prev,into=a))
                if ordered and a<prev:
                    issues.append(["source_order",i])
        seconds=math.fsum(b-a for a,b in spans)
        if seconds+1e-6<floor:
            issues.append(["under_minimum"])
        if target is not None and seconds>target+1e-6:
            issues.append(["over_target"])
        for a,b in keep:
            if not any(x<=a and b<=y for x,y in runs):
                issues.append(["broken_keep",a,b])
        when=facts(option.get("when",{}))
        for k,v in when.items():
            if known.get(k)!=v:
                issues.append(["condition",k])
        sig=tuple(map(tuple,runs))
        result=dict(intent=text(option.get("intent")),cost=text(option.get("cost")),spans=spans,medium=medium,
                    seconds=round(seconds,6),joins=joins,issues=issues,checks_passed=not issues,
                    same_sequence_as=signatures.get(sig),when=when,
                    repeated_seconds=round(max(0,seconds-math.fsum(b-a for a,b in union)),6))
        if "revises" in option:
            old=key(option["revises"])
            require(old in out,"Revision needs an earlier plan.")
            result["change"]=dict(previous=old,medium_changed=medium!=out[old]["medium"],
                                  removed=difference(covered[old],union),
                                  added=difference(union,covered[old]),
                                  seconds_delta=round(seconds-out[old]["seconds"],6))
        signatures.setdefault(sig,name)
        covered[name]=union
        out[name]=result
    return dict(options=out,minimum_seconds=floor,source_order=ordered,
                review_required=True,rendered=False)


def evaluate(project, record, payload):
    data=obj(payload,"version sha256 work rev mode goal answers preferences heard seen image_checked "
                     "evidence questions advice target keep turns framing plans")
    require(data.get("version")==record["id"] and data.get("sha256")==record["sha256"],
            "Review version or media hash changed.")
    mode=data.get("mode","explore")
    require(mode in MODES,"Unknown review mode.")
    if "work" in data or "rev" in data:
        with connect(project) as db:
            work=get(db,"works",text(data.get("work")))
            require(type(data.get("rev")) is int and work["rev"]==data["rev"],"Review work revision changed.")
            belongs(db,record,work["id"])
    goal=text(data.get("goal"))
    known=facts(data.get("answers",{}))
    preferences=facts(data.get("preferences",{}))
    media=record["verification"]
    duration=media.get("seconds",0)
    keep=merged([times(v) for v in items(data.get("keep",[]))],0,duration)
    minimum=sum(b-a for a,b in keep)
    target=number(data["target"]) if "target" in data else None
    require(target is None or (duration>0 and target>0), "Invalid target for this source.")
    impossible=target is not None and target+1e-6<minimum
    heard=merged([times(v) for v in items(data.get("heard",[]))],0,duration)
    seen=sorted(set(number(v) for v in items(data.get("seen",[]))))
    checked=data.get("image_checked",False)
    require(not heard or media.get("audio"),"No audio track.")
    require(not seen or (media.get("video") and 0<=seen[0] and seen[-1]<duration),
            "Frame reference outside video.")
    require(type(checked) is bool and (not checked or media["kind"]=="image"),"Invalid image review.")
    coverage={"declared_by_agent":True,"heard":heard,"unheard":missing(heard,duration) if media.get("audio") else [],
              "seen_frames":seen,"video_sampled_only":bool(media.get("video")), "image_checked":checked}
    framing=framing_check(data["framing"],media,checked) if "framing" in data else None
    by_label,overlap,peak=turn_map(data.get("turns",[]),heard,duration)
    if by_label:
        coverage["speaker_review"]=dict(labels=list(by_label),peak=peak,overlap=overlap,
            overlap_seconds=round(sum(b-a for a,b in overlap),6),identity_verified=False)
    evidence={}
    mixed=[]
    for e in items(data.get("evidence",[])):
        obj(e,"id kind at observation speaker")
        eid=key(e.get("id"))
        require(eid not in evidence,"Duplicate evidence.")
        kind=e.get("kind")
        at=e.get("at")
        if "speaker" in e:
            require(kind=="speech","Only speech may cite a speaker.")
        if kind=="speech" or kind=="sound":
            start,end=times(at)
            require(any(a<=start<end<=b for a,b in heard),"Claim falls outside heard audio.")
            if "speaker" in e:
                ranges=by_label.get(text(e["speaker"]),[])
                require(any(a<=start<end<=b for a,b in ranges),"Claim outside supplied speaker turns.")
            if any(a<end and b>start for a,b in overlap):
                mixed.append(eid)
        elif kind=="frame":
            require(number(at) in seen,"Claim refers to an unreviewed frame.")
        elif kind=="image":
            require(checked and len(items(at))==4 and all(type(n) is int for n in at),
                    "Review image before citing a rectangle.")
            rectangle(at,media)
        else:
            raise ValueError("Cite a reviewed frame, sound, speech or image.")
        evidence[eid]={"kind":kind,"at":at,"observation":text(e.get("observation"))}
        if "speaker" in e:
            evidence[eid]["speaker"]=text(e["speaker"])
    if mixed:
        coverage["review_overlap_before_attribution"]=mixed
    plans=compare_plans(data["plans"],media,coverage,keep,target,known) if "plans" in data else None

    questions=[]
    used=set()
    for q in items(data.get("questions",[])):
        obj(q,"key impact ask changes when")
        name=key(q.get("key"))
        require(q.get("impact") in PRIORITY,"Invalid question priority.")
        condition=facts(q.get("when",{}))
        question=dict(key=name,impact=q["impact"],ask=text(q.get("ask")),changes=text(q.get("changes")))
        if name in known or not condition.items()<=known.items():
            continue
        require(name not in used,"Duplicate unresolved question.")
        used.add(name)
        if mode=="explore" or q["impact"]=="conflict":
            questions.append(question)
    questions.sort(key=lambda q:PRIORITY.index(q["impact"]))
    if framing and framing["conflict"]:
        questions.insert(0,dict(key="protected_frame",impact="conflict",
            ask="The requested crop cuts into a required area. Can we add margins or change the aspect ratio?",
            changes="Keep the original. Ask which framing constraint can change."))
    if impossible:
        questions.insert(0,dict(key="protected_duration",impact="conflict",
            ask=f"The required material takes at least {minimum:.3f} seconds at normal speed. The target is {target:g} seconds. Keep the full passages or revise the selection?",
            changes="Resolve the duration conflict before cutting to protect the original meaning."))
    matches=[]
    for suggestion in items(data.get("advice",[])):
        obj(suggestion,"when because effect recommend cost reconsider plan")
        when=facts(suggestion.get("when",{}))
        refs=[key(v) for v in items(suggestion.get("because",[]))]
        require(refs and all(r in evidence for r in refs),"Advice needs reviewed evidence.")
        advice={name:text(suggestion.get(name)) for name in ("effect","recommend","cost","reconsider")}
        if plans or "plan" in suggestion:
            require(plans and "plan" in suggestion,"Link each recommendation to its plan.")
            ref=key(suggestion["plan"])
            require(ref in plans["options"],"Unknown plan.")
            advice["plan"]=ref
        if when.items()<=known.items():
            matches.append((len(when),dict(**advice,because=refs,applies_when=when)))
    matches.sort(key=lambda match:-match[0])
    if len(matches)>1 and matches[0][0]==matches[1][0]:
        raise ValueError("Conflicting recommendations. Resolve or distinguish their conditions.")
    conflicts=[k for k,v in preferences.items() if k in known and v!=known[k]]
    blocked=bool(questions and questions[0]["impact"]=="conflict")
    selection=matches[0][1] if matches and not blocked else None
    if plans and selection and not plans["options"][selection["plan"]]["checks_passed"]:
        plans["blocked_plan"]=selection["plan"]
        selection=None
    return dict(version=record["id"],goal=goal, mode=mode,coverage=coverage, observations=evidence,
                current_answers=known, preference_disagreements=conflicts,
                open_question=questions[0] if questions else None,
                remaining_questions=len(questions[1:]),
                timing=dict(protected=keep, minimum_at_source_speed=round(minimum,6),
                            target=target, conflict=impossible),
                framing=framing,advice=selection,**({"plans":plans} if plans else {}),
                needs_evidence=not bool(evidence), grants_edit_permission=False)
