"""Exercise search boundaries in disposable copies without allocating large media."""
from lab import BASE,temporary
from v202_lab import Lab


def run(lab):
    def cmd(*args,**kw):
        return lab.run("owner",*args,**kw)
    cmd("project","create","边界")
    audio=BASE/"tests/mandarin.wav"
    v=cmd("import","@",audio,"--ticket","one")["version"]["id"]
    z=cmd("import","@",audio,"--ticket","two")["version"]["id"]
    cmd("library","list","--version",v,"--version",v,refusal="distinct")
    cmd("library","find","--term","！",refusal="term")
    cmd("library","find","--tag","人声","--captions-only",refusal="Tags")
    cmd("library","find",*(["--term","a"]*17),refusal="at most")
    first=cmd("library","find","--term","人声","--limit",1)
    assert first["partial"] and first["next_offset"]==1 and first["not_reviewed"]==[v]
    assert cmd("library","list","--kind","video")["matching"]==0
    lab.inject("owner",'''
import cli,library_catalog as catalog,library_notes
def request(*args,payload=None):
    opt=cli.build_parser().parse_args(["library",*args])
    if payload is not None:opt.review_input=payload
    return cli.execute(opt)
rows=request("list")["items"]
v,z=[x["version"] for x in rows]
assert catalog.BUDGET==1024**3
catalog.BUDGET=rows[0]["bytes"]+8192
single=request("find","--term","人声")
assert single["partial"] and single["verified_versions"]==1 and single["unavailable"][0]["version"]==z
catalog.BUDGET=1
skipped=request("ideas")
assert skipped["partial"] and not skipped["verified_versions"] and len(skipped["unavailable"])==2
assert not request("find","--term","人声","--version",z)["partial"]
catalog.BUDGET=1024**3
track=dict(method="heard",fact="短句 AIR",ms=[0,500],tags=["语音"])
doc=dict(title="回听",digest=rows[0]["digest"],notes=[track]*52)
rev=request("review",v,"--base","new",payload=doc)
rev2=request("review",v,"--base",rev["revision"],payload=doc)
assert rev2["coverage"]["heard_ms"]==500
hits=request("find","--term","Ａ i r")
assert hits["matches"]==104 and hits["hits_truncated"] and len(hits["hits"])==100
assert not request("ideas")["hits"]
assert not request("find","--tag","语")["hits"]
assert request("find","--tag","语音")["matches"]==104
assert not request("find","--term","AIR","--version",z)["hits"]
too_many=dict(doc,notes=[track]*65)
try: request("review",v,"--base",rev2["revision"],payload=too_many)
except ValueError as err: assert "64" in str(err)
else: raise AssertionError()
assert request("show",v)["revision"]==rev2["revision"]
''',0)
    assert not cmd("queue","list")["busy"]
    print("PASS small simulated file budget, explicit large selection, pagination, Unicode, result cap, isolated versions")


if __name__=="__main__":
    with temporary() as tmp:
        run(Lab(tmp))
