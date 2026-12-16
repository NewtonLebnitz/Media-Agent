"""Deterministic boundary tests for editorial evidence, no media writes."""
import json
import itertools
import random
import sys
from pathlib import Path

sys.path.insert(0,str(Path(__file__).resolve().parents[1]/"media_agent"))
from consultation import evaluate,framing_check,turn_map,unique_fields
from deep_scout import periodic_quiet


def refused(fn,*args):
    try:
        fn(*args)
    except ValueError:
        return
    raise AssertionError("Invalid review accepted")


def check():
    from unittest.mock import patch
    from types import SimpleNamespace
    from deep_scout import video_sample
    warning=SimpleNamespace(stderr="warning: first frame is no keyframe")
    ok=SimpleNamespace(stderr="")
    args=("test.avi",6,None,Path("at0.jpg"),"-frames:v",1)
    with patch("deep_scout.ffmpeg",side_effect=[warning,ok]) as run_ff:
        assert video_sample(*args).name=="linear-at0.jpg"
        assert run_ff.call_args_list[0].args[:2]==("-ss",6)
        assert run_ff.call_args_list[1].args[:4]==("-i","test.avi","-ss",6)
    with patch("deep_scout.ffmpeg",return_value=warning):
        refused(video_sample,*args)
        refused(video_sample,"test.avi",91,*args[2:])
    print("PASS missing keyframe fallback, bounded retry, persistent warning refused")
    rand=random.Random(21121)
    for i in range(750):
        w,h=rand.randint(1,12),rand.randint(1,12)
        a,b=rand.randint(1,9),rand.randint(1,9)
        boxes=[]
        for j in range(rand.randint(1,3)):
            x,y=rand.randrange(w),rand.randrange(h)
            boxes.append([x,y,rand.randint(1,w-x),rand.randint(1,h-y)])
        spec=dict(ratio=[a,b],must_include=boxes)
        f=framing_check(spec,dict(width=w,height=h),True)
        valid=[]
        for cw,ch in itertools.product(range(1,w+1),range(1,h+1)):
            if cw*b==ch*a:
                for x,y in itertools.product(range(w-cw+1),range(h-ch+1)):
                    if all(x<=i and y<=j and i+k<=x+cw and j+l<=y+ch for i,j,k,l in boxes):
                        valid.append([x,y,cw,ch])
        assert f["conflict"]== (not valid)
        if valid:
            assert f["candidate"] in valid and f["candidate"][2]==max(v[2] for v in valid)
        else:
            assert f["candidate"] is None
    print("PASS 750 crop problems compared with exhaustive integer crops")
    for i in range(750):
        turns=[]
        occupied=[set() for _ in range(30)]
        for _ in range(rand.randrange(15)):
            a=rand.randrange(30)
            b=rand.randint(a+1,30)
            name=rand.choice("甲乙丙丁")
            turns.append(dict(speaker=name,at=[a,b]))
            for j in range(a,b):
                occupied[j].add(name)
        labels,overlap,peak=turn_map(turns,[[0,30]],30)
        assert peak==max(map(len,occupied))
        assert [i for a,b in overlap for i in range(a,b)]==[i for i,v in enumerate(occupied) if len(v)>=2]
    print("PASS 750 distinct-label overlap problems verified by independent occupancy counts")
    r=dict(id="v",sha256="hash",verification=dict(kind="audio",seconds=10,audio=True))
    p=dict(version="v",sha256="hash",goal="访谈",heard=[[0,4],[5,10]],
           turns=[dict(speaker="甲",at=[0,3]),dict(speaker="甲",at=[1,3]),
                  dict(speaker="乙",at=[2,4]),dict(speaker="丙",at=[2,3])],
           evidence=[dict(id="a",kind="speech",at=[0,2],speaker="甲",observation="开场"),
                     dict(id="b",kind="speech",at=[2,3],speaker="乙",observation="答复")],
           advice=[dict(because=["a"],effect="明确主题",recommend="保留开场",cost="时长",reconsider="主题已知")])
    def run(**opts):
        answer=evaluate(None,r,p|opts)
        assert answer["grants_edit_permission"] is False
        return answer
    c=run()["coverage"]
    assert c["review_overlap_before_attribution"]==["b"]
    assert c["speaker_review"]==dict(labels=["甲","乙","丙"],peak=3,overlap=[[2,3]],overlap_seconds=1,identity_verified=False)
    q=dict(key="goal",ask="保留哪句",impact="conflict",changes="长度")
    assert not run(questions=[q],mode="direct")["advice"]
    assert run(questions=[q],answers=dict(goal="开场"))["advice"]
    for bad in (dict(speaker="乙"),dict(speaker="丙"),dict(at=[0,3.1]),dict(at=[1,6]),
                dict(kind="sound"),dict(speaker=" "),dict(speaker="丁")):
        refused(evaluate,None,r,p|dict(evidence=[p["evidence"][0]|bad]))
    for bad in (dict(turns=[]),dict(turns=[dict(speaker="甲",at=[0,7])]),
                dict(turns=[{}]),dict(answers={"a ":"1","a":"2"}),dict(turns=p["turns"]*51),
                dict(framing={}),dict(turns=[dict(speaker="甲",at=[True,3])])):
        refused(evaluate,None,r,p|bad)
    refused(unique_fields,[("x",1),("x",2)])
    print("PASS triple overlap, boundary contact, identity, gap, duplicate keys, unresolved conflicts and wrong speaker")
    img=dict(id="v",sha256="hash",verification=dict(kind="image",width=600,height=400))
    plan=dict(version="v",sha256="hash",goal="封面",image_checked=True,mode="delegated",
              evidence=[dict(id="a",kind="image",at=[76,65,403,325],observation="盘子")],advice=p["advice"])
    def test(ratio,boxes):
        return evaluate(None,img,plan|dict(framing=dict(ratio=ratio,must_include=boxes)))
    blocked=test([1,1],[[76,65,403,325]])
    assert blocked["framing"]["shortfall"]==[3,0] and blocked["open_question"]["key"]=="protected_frame"
    assert not blocked["advice"]
    assert test([2,2],[[200,0,400,400]])["framing"]["candidate"]==[200,0,400,400]
    for ratio in ([1,0],[True,1],[1.0,1],[-2,-2],[],[1,2,3],[1,100001]):
        refused(test,ratio,[[0,0,1,1]])
    for box in ([1,2,0,4],[1,3,600,400],[0,0,1,False],[0,0,2],[-1,1,2,2]):
        refused(test,[1,1],[box])
    refused(test,[1,1],[])
    regular=[[i+.001*(i%3),i+.8] for i in range(6)]
    assert periodic_quiet(regular[:4]) is None and periodic_quiet(regular)["count"]==6
    assert not periodic_quiet([[i,i+.5] for i in [0,1,3,4,6,7]])
    assert periodic_quiet([[0,.3]]+[[i,i+.8] for i in range(3,9)])["start"]==3
    print("PASS crop refusal, ratio reduction, malformed boxes, regular and irregular controls")


if __name__=="__main__":
    check()
