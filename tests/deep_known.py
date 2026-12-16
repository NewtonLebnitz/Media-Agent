"""Independent fixture expectations, including class precision and location."""
import json
from collections import Counter
import sys
from pathlib import Path
from deep_contract import CASES,CUES

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"media_agent"))
from source_map import Part,align,locate
import cue_diff


def parts(spans):
    t=0
    result=[]
    for asset,at,length in spans:
        result.append(Part(asset,at,at+length,t))
        t+=length
    return result


def main():
    missed=Counter()
    extra=Counter()
    correct=Counter()
    errors=[]
    for name,a,b,expected in CASES:
        actual=align(parts(a),parts(b))
        kinds=Counter(r["kind"] for r in actual)
        missed.update(Counter(expected)-kinds)
        extra.update(kinds-Counter(expected))
        correct.update(kinds & Counter(expected))
        for r in actual:
            for letter,inputs in (("a",a),("b",b)):
                source=r["source"]
                x,y=r["source_ms"]
                answer=[]
                t=0
                for origin,start,length in inputs:
                    if origin==source and start<=x<y<=start+length:
                        answer.append([t+x-start,t+y-start])
                    t+=length
                assert len(r[letter])==len(answer),name
                for pair,truth in zip(r[letter],answer):
                    errors.extend(abs(v-w) for v,w in zip(pair,truth))
                    assert locate(parts(inputs),pair[0])[0]["source_ms"]==x
    print(json.dumps(dict(cases=len(CASES),correct=correct,missed=missed,extra=extra,
                          max_error_ms=max(errors),endpoints=len(errors))))
    assert not missed and not extra and max(errors)==0
    m=parts([("orig",0,1000)])
    for a,b,kind in CUES:
        rows=cue_diff.compare(a,b,m,m)["rows"]
        assert len(rows)==1 and rows[0]["kind"]==kind,(rows,kind)
    q=[(20,300,"相同")]
    assert cue_diff.compare(q,[(420,700,"相同")],m,parts([("p",0,400),("orig",0,1000)]))["rows"][0]["kind"]=="shifted"
    repeated=parts([("orig",0,1000)]*2)
    assert {r["kind"] for r in cue_diff.compare(q,q,m,repeated)["rows"]}=={"ambiguous"}
    assert cue_diff.compare([(970,1100,"跨句")],[],repeated,m)["rows"][0]["kind"]=="crosses_cut"
    assert cue_diff.compare(None,q,m,m)["status"]=="embedded_only"
    assert not locate(m,1000)
    print("PASS 9 fixed SRT cases, moved speech, repeats, cut crossing, embedded-only, end exclusive")


if __name__=="__main__":
    main()
