"""Two short CLI writes using the same observed revision. No concurrent media rendering."""
import json
import subprocess

from lab import BASE, env_for, temporary
from v202_lab import Lab


def check(lab):
    call = lab.run
    first, second = "first", "second"
    project = call(first, "project", "create", "Review")
    call(second, "project", "open", project["id"])
    work = call(first, "work", "create", "采访")["id"]
    args = ["--work",work,"--rev","0"]
    a = call(first, "import", "@", BASE/"tests/mandarin.wav", *args)["version"]["id"]
    b = call(second, "gain", "@", "--from", a, "--db", -3, *args)["version"]["id"]
    # Both writers have read the same revision. Only the last short DB transaction is serialized.
    assert all(call(ref,"work","show",work)["work"]["rev"] == 0 for ref in (first,second))
    def writer(thread, version):
        return subprocess.Popen([*lab.cli,"work","mark",work,"working",version,"--rev","0","--note","选用"],
                                env=env_for(thread), cwd=lab.root, stdout=subprocess.PIPE,
                                stderr=subprocess.PIPE, encoding="utf-8")
    with writer(first,a) as p, writer(second,b) as q:
        outcomes = []
        for proc in (p,q):
            out,err = proc.communicate(timeout=15)
            outcomes.append((proc.returncode,out,err))
    passed = [json.loads(out) for rc,out,_ in outcomes if not rc]
    assert len(passed)==1 and sum("Work changed" in err for _,_,err in outcomes)==1, outcomes
    state=call(first,"resume")
    assert state["working_version"]==passed[0]["working"] and state["working_version"] in {a,b}
    assert state["works"][0]["rev"]==1 and state["version_count"]==2
    assert sum(mark["role"]=="working" for mark in state["recent_marks"])==1
    print("PASS two writers, one selection, one stale refusal, both media versions kept")


if __name__=="__main__":
    with temporary() as temp:
        check(Lab(temp))
