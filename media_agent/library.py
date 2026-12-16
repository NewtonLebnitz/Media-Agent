"""On-demand library for the bound project. Understanding and query expansion belong to Codex."""
from types import SimpleNamespace
from library_search import find,RULES
import budget
import registry
import scheduler
import library_catalog as catalog
import library_notes as notes
from library_notes import require
from store import local_file
from integrity import hash_checked


def install(commands):
    sub=commands.add_parser("library",help="Find, inspect and review project media").add_subparsers(
        dest="action",required=True)
    sub.add_parser("similar").add_argument("--version",action="append",required=True)
    history=sub.add_parser("history")
    history.add_argument("version")
    history.add_argument("--number",type=int)
    diff=sub.add_parser("diff")
    diff.add_argument("version")
    diff.add_argument("left",type=int)
    diff.add_argument("right",type=int)
    for name in ("list","find","view","ideas","scan","review","show"):
        cmd=sub.add_parser(name)
        if name in ("scan","review","show"):
            cmd.add_argument("version")
        else:
            cmd.add_argument("--version",action="append",default=[])
            cmd.add_argument("--work")
            cmd.add_argument("--kind",choices=["image","video","audio"])
            cmd.add_argument("--imports",action="store_true")
            cmd.add_argument("--limit",type=int,default=24)
            cmd.add_argument("--offset",type=int,default=0)
        if name=="scan":
            cmd.add_argument("--start",type=float,default=0)
            cmd.add_argument("--seconds",type=float)
            cmd.add_argument("--original",help="Explicit external file to compare to this import")
        if name=="review":
            cmd.add_argument("--base",required=True,help="new or the current review revision")
        if name in ("find","ideas"):
            cmd.add_argument("--term",action="append",default=[])
            cmd.add_argument("--tag")
            cmd.add_argument("--source",choices=("still","frame","watched","heard","visual","srt"))
            cmd.add_argument("--match",choices=("any","all"),default="any")
            cmd.add_argument("--exclude",action="append",default=[])
        if name=="find":
            cmd.add_argument("--stance",choices=("present","absent","uncertain","all"))
            cmd.add_argument("--uncertain",action="store_true")
            cmd.add_argument("--captions-only",action="store_true")
        if name=="view":
            cmd.add_argument("--port",type=int,default=0)


def scan(project,row,r,opts):
    import scout
    if opts.original is not None:
        require(r["operation"]=="import","Compare an external file to its import snapshot.")
        original=local_file(opts.original,project)
        if hash_checked(original)!=r["sha256"]:
            return dict(version=r["id"],status="external_changed",reusable_for_external=False)
    image=row["kind"]=="image"
    if image:
        require(opts.start==0 and opts.seconds is None,"Images have no time window.")
        end=None
    else:
        start=opts.start
        length=15 if opts.seconds is None else opts.seconds
        require(0<=start<row["seconds"] and .05<=length<=15,"Use a valid 0.05 to 15 second window.")
        end=min(row["seconds"],start+length)
    args=SimpleNamespace(read=None,span=[],keep=[],at=None,start=opts.start,end=end,threshold=-40,
                         minimum=.35,padding=.1,target=None,rect=None,profile=None,deep=True)
    measures=scout.analyze(project,r,args)
    data=catalog.describe(project,row,r)
    data["cues"]=[c for c in data["cues"] if end is not None and c["ms"][0]<end*1000
                  and c["ms"][1]>opts.start*1000]
    return dict(status="measured",external="matched" if opts.original else "not_checked",
                item=data,measurements=measures,coverage_changed=False)


def handle(thread,opts):
    action=opts.action
    with registry.connection() as db:
        project,_=registry.require(db,thread,"@",write=action=="review")
    if action=="similar":
        from library_similar import compare
        return compare(project,opts)
    if action in ("review","scan","show","history","diff"):
        available,_=catalog.inventory(project,opts.version if action in ("review","history","diff") else None)
        require(opts.version in available,"Unknown or unavailable publication in this project.")
        row,r=available[opts.version]
        with scheduler.admitted(project,opts,budget.estimate([r["verification"]])):
            unchanged,_=catalog.verify(project,row,r)
            if action=="review":
                return notes.save(project,r,row["digest"],opts.base,opts.review_input,unchanged)
            if action in ("history","diff"):
                result=notes.inspect_history(project,r,row["digest"],opts)
            else:
                result=scan(project,row,r,opts) if action=="scan" else catalog.describe(project,row,r)
            unchanged()
            return result

    selected,scope=catalog.selected(project,opts)
    if action=="list":
        return dict(scope,items=[dict(row,verified=False) for row,r in selected])
    rows=[]
    allowed=[]
    stamps={}
    used=0
    with scheduler.admitted(project,opts,budget.estimate()):
        for row,r in selected:
            scheduler.tick("checking_library")
            try:
                size=sum(f.stat().st_size for f in catalog.paths(project,r))
            except (ValueError,OSError,KeyError):
                scope["unavailable"].append(dict(version=r["id"],reason="missing_artifact"))
                continue
            if used+size>catalog.BUDGET and len(opts.version)!=1:
                scope["unavailable"].append(dict(version=r["id"],reason="select_large_version_explicitly"))
                continue
            used+=size
            try:
                unchanged,proof=catalog.verify(project,row,r)
                detail=catalog.describe(project,row,r)
                unchanged()
            except (KeyError,TypeError,IndexError,OSError,ValueError) as exc:
                scheduler.tick("checking_library")
                if len(opts.version)==1:
                    raise ValueError("Cannot verify the selected version or its review.") from exc
                scope["unavailable"].append(dict(version=r["id"],reason="failed_verification"))
                continue
            rows.append(detail)
            allowed.append(r)
            stamps.update(proof)
        catalog.related(rows)
        scope.update(verified_versions=len(rows),partial=bool(scope["next_offset"] or
                     scope["offset"] or scope["unavailable"]))
        if action in ("ideas","find"):
            return dict(scope,**find(rows,opts))
    require(allowed,"No verified publications to preview on this page.")
    from preview import serve
    return serve(project,allowed[0],None,opts.port,allowed=allowed,library=dict(scope,items=rows,rules=RULES),stamps=stamps)
