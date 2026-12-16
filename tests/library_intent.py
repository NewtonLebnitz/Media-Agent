"""Targeted polarity and source exercises; deterministic examples only."""
import sys
from types import SimpleNamespace
from lab import BASE
sys.path.insert(0,str(BASE/"media_agent"))
import library_notes as notes
from library_search import find


def run():
    def item(fact,**kw):
        return notes.normalize(dict(method="heard",ms=[100,500],fact=fact,**kw),dict(audio=True,seconds=1))
    items=[item("播报开放时间，未说明场馆名称。"),item("疑似入口，尚未核实。"),
           item("有舞台。",denied=["发言人"]),item("有两名工作人员。",unclear=["职业"]),
           item("实际内容未知。",uncertain=True),item("没有出现的是标识，出现了讲台。")]
    rows=[dict(title="录音",kind="audio",version="one",notes=items,coverage={},subtitle_status="srt",
               cues=[dict(ms=[100,500],text="播报开放时间"),dict(ms=[100,501],text="播报开放时间")],
               used_by=[],related=[])]
    def search(*terms,**opts):
        return find(rows,SimpleNamespace(action="find",term=terms,tag=None,**opts))
    assert not search("场馆名称")["matches"]
    assert search("场馆名称",stance="absent")["matches"]==1
    items[0].update(candidate=True,quality="人声明确",value="开放时间",idea="报时",risk="禁止误配场馆")
    assert not search("场馆名称",stance="absent")["hits"][0]["eligible_candidate"]
    assert search("开放时间")["hits"][0]["eligible_candidate"]
    assert search("入口",stance="uncertain")["matches"]==1
    assert search("发言人",stance="absent")["matches"]==1
    assert not search("发言人")["matches"]
    assert search("职业",stance="uncertain")["matches"]==1
    assert search("实际内容",uncertain=True)["matches"]==1
    assert search("讲台")["matches"]==1 and not search("标识")["matches"]
    assert not search("舞台","讲台",match="all")["matches"]
    assert search("舞台","讲台")["matches"]==2
    assert search("开放时间",exclude=["播报"])["matches"]==0
    assert search("开放时间",source="visual")["matches"]==0
    assert search("开放时间",source="srt")["matches"]==2
    assert search("开放时间",source="heard")["matches"]==1
    merged=search("开放时间")
    assert merged["matches"]==2 and merged["raw_matches"]==3
    assert merged["hits"][0]["sources"]==["heard","srt"] and merged["hits"][0]["also"][0]["evidence"]["text"]
    assert not search("开放时间","场馆名称",match="all")["matches"]
    try:item("话",denied=["场馆"],unclear=["场馆"])
    except ValueError:pass
    else:raise AssertionError()
    print("PASS same note, spoken vs SRT, distinct windows, explicit and implicit polarity, exclusions and uncertainty")


if __name__=="__main__":
    run()
