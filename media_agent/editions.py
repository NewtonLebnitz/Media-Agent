"""Editorial ancestry is independent of physical inputs. Only explicit, fenced writes move a branch."""
from uuid import uuid4

import workflow as wf
from edition_schema import schema
from registry import normalize, now
from store import sha256, check_path

OPTIONS = {"branch", "head", "epoch", "title", "why", "intermediate"}
READ = ("list", "log", "compare", "view", "locate")
NOTE_TYPES = ("request", "suggestion", "decision", "feedback", "review", "pending")


def install(commands):
    group = commands.add_parser("branch", help="Per-work editorial branches, history and comparison")
    actions = group.add_subparsers(dest="action", required=True)
    for action in (*READ, "create", "use", "rename", "archive", "restore", "note"):
        cmd = actions.add_parser(action)
        cmd.add_argument("work")
        if action == "create":
            cmd.add_argument("name")
            cmd.add_argument("--from", dest="version", required=True)
            cmd.add_argument("--why", required=True)
        if action in ("rename", "use", "archive", "restore"):
            cmd.add_argument("branch")
        if action == "rename":
            cmd.add_argument("name")
        if action in ("archive","rename","restore"):
            cmd.add_argument("--epoch", type=int, required=True)
        if action == "note":
            cmd.add_argument("revision")
            cmd.add_argument("kind", choices=NOTE_TYPES)
            cmd.add_argument("body")
        if action not in READ and action not in ("use","note"):
            cmd.add_argument("--rev", type=int, required=True)
        if action in ("compare", "view"):
            cmd.add_argument("before")
            cmd.add_argument("after")
            cmd.add_argument("--deep", action="store_true")
            cmd.add_argument("--start",type=float,help="Audio window start in seconds")
            cmd.add_argument("--seconds",type=float,help="Audio window duration, up to 90 seconds")
        if action=="locate":
            cmd.add_argument("revision")
            group=cmd.add_mutually_exclusive_group()
            group.add_argument("--at",type=float)
            group.add_argument("--query")
            group.add_argument("--source")
            cmd.add_argument("--track",choices=("primary","audio"),default="primary")
            cmd.add_argument("--source-at",type=float)
        if action == "view":
            cmd.add_argument("--port", type=int, default=0)
        if action == "log":
            cmd.add_argument("--details", action="store_true")


def flags(cmd):
    cmd.add_argument("--branch", help="Explicit branch ID from resume")
    cmd.add_argument("--head", help="Expected creative revision (r_...)")
    cmd.add_argument("--epoch", type=int, help="Expected branch generation")
    cmd.add_argument("--title", help="Name this edit")
    cmd.add_argument("--why", help="Creative intent, not approval")
    cmd.add_argument("--intermediate", action="store_true", help="Technical step only")


def one(db, sql, *args):
    hits = wf.rows(db, sql, *args)
    return hits[0] if hits else None


def require_v2(db):
    if schema(db) != 2:
        raise ValueError("Branch history needs work database v2. Inspect state upgrade first.")


def revision(db, work, key):
    item = one(db, "SELECT * FROM revisions WHERE work=? AND id=?", work, key)
    if not item:
        raise ValueError("Unknown revision in this work.")
    return item


def branch(db, work, key):
    item = one(db, "SELECT * FROM branches WHERE work=? AND id=?", work, key)
    if not item:
        raise ValueError("Unknown branch in this work.")
    return item


def summary(db, project, work):
    fmt = schema(db)
    names = []
    selected = None
    if fmt == 2 and work:
        names = wf.rows(db, """SELECT b.*,r.version,r.title FROM branches b JOIN revisions r
                       ON r.work=b.work AND r.id=b.head WHERE b.work=? ORDER BY b.rowid""",work)
        focus = one(db,"SELECT branch FROM branch_focus WHERE ref=? AND work=?",project.conversation_ref,work)
        selected = next((b for b in names if focus and b["id"]==focus["branch"] and not b["archived"]),None)
    return {"work_schema":fmt,"branches":names,"current_branch":selected,
            "branch_selection_needed":bool(names and not selected)}


def focus(db, project, work, key):
    ref = project.conversation_ref
    db.execute("INSERT INTO focus VALUES(?,?) ON CONFLICT(ref) DO UPDATE SET work=excluded.work",(ref,work))
    db.execute("""INSERT INTO branch_focus VALUES(?,?,?) ON CONFLICT(ref,work)
               DO UPDATE SET branch=excluded.branch""",(ref,work,key))


def append(db, work, version, digest, kind, title, reason, ref, parent=None, origin=None, job=None):
    key = "r_"+uuid4().hex
    db.execute("""INSERT INTO revisions(id,work,version,digest,parent,origin,job,kind,title,reason,ref,stamp)
               VALUES(?,?,?,?,?,?,?,?,?,?,?,?)""",
               (key,work,version,digest,parent,origin,job,kind,title,reason,ref,now()))
    return key


def manage(project, opts):
    action, work = opts.action, opts.work
    if action=="locate":
        from deep_compare import locate_revision
        return locate_revision(project,opts)
    if action in ("log","compare","view"):
        from edition_report import inspect
        return inspect(project, opts)
    if action == "create":
        record = wf.validate(project,opts.version)
        digest = sha256(check_path(project.versions/record["id"]/"manifest.json"))
    with wf.connect(project,action!="list") as db:
        target = wf.get(db,"works",work)
        if action == "list":
            return summary(db,project,work)
        require_v2(db)
        if action not in ("use","note"):
            wf.check_rev(target,opts.rev)
        if action == "note":
            revision(db,work,opts.revision)
            cur = db.execute("INSERT INTO edit_notes(revision,kind,body,ref,stamp) VALUES(?,?,?,?,?)",
                       (opts.revision,opts.kind,wf.note(opts.body),project.conversation_ref,now()))
            return {"revision":opts.revision,"kind":opts.kind,"seq":cur.lastrowid}
        if action in ("create","rename"):
            label = normalize(opts.name)
            if one(db,"SELECT id FROM branches WHERE work=? AND label=? AND id<>?",
                   work,label,getattr(opts,"branch","")):
                raise ValueError("Branch name already exists in this work, including archives.")
        if action == "create":
            if not one(db,"SELECT 1 FROM branches WHERE work=?",work) and one(
                    db,"SELECT 1 FROM tasks WHERE work=? AND state IN ('active','paused')",work):
                raise ValueError("Resolve unfinished tasks before the first branch.")
            wf.belongs(db,record,work)
            job_id = record.get("job_id")
            if job_id and wf.get(db,"jobs",job_id)["digest"] != digest:
                raise ValueError("Manifest changed before branching.")
            if record["operation"] != "import" and not record.get("work_id") and not one(
                    db,"SELECT 1 FROM marks WHERE work=? AND version=?",work,opts.version):
                raise ValueError("Verify ownership of the legacy version before branching.")
            known = one(db,"SELECT * FROM revisions WHERE work=? AND version=?",work,opts.version)
            if known and known["digest"] != digest:
                raise ValueError("Anchor manifest changed.")
            why = wf.note(opts.why)
            ref = project.conversation_ref
            base = known["id"] if known else append(db,work,opts.version,digest,"anchor",
                        "Source" if record["operation"]=="import" else "Selected draft with unknown prior history",
                        why,ref)
            key = "br_"+uuid4().hex
            db.execute("""INSERT INTO branches(id,work,name,label,base,head,epoch,reason,ref,stamp)
                          VALUES(?,?,?,?,?,?,0,?,?,?)""",(key,work,opts.name,label,base,base,why,ref,now()))
            focus(db,project,work,key)
        else:
            key = opts.branch
            item = branch(db,work,key)
            if action == "use":
                if item["archived"]:
                    raise ValueError("Archived branch is read-only.")
                focus(db,project,work,key)
            else:
                if item["epoch"] != opts.epoch:
                    raise ValueError("Branch changed. Read branch list.")
                if bool(item["archived"]) != (action=="restore"):
                    raise ValueError("Branch archive state does not match request.")
                if action=="rename":
                    db.execute("UPDATE branches SET name=?,label=?,epoch=epoch+1 WHERE id=?",
                               (opts.name,label,key))
                else:
                    db.execute("UPDATE branches SET archived=?,epoch=epoch+1 WHERE id=?",
                               (int(action=="archive"),key))
                    db.execute("DELETE FROM branch_focus WHERE branch=?",(key,))
        return branch(db,work,key)


def prepare(db, project, job, operation, sources, opts):
    """Called inside the reservation transaction. All tasks use the caller's expected head."""
    specified = any(opts.get(k) is not None for k in OPTIONS - {"intermediate"}) or opts.get("intermediate")
    work = opts.get("work")
    if not specified:
        if work and operation!="import" and schema(db)==2 and one(db,"SELECT 1 FROM branches WHERE work=?",work):
            raise ValueError("Select an explicit branch, head and epoch for this work.")
        return
    require_v2(db)
    if not (work and opts.get("ticket") and opts.get("branch") and opts.get("head")
            and opts.get("epoch") is not None and opts.get("why") and opts.get("title")):
        raise ValueError("Branch edits need work, ticket, branch, head, epoch, title and why.")
    item = branch(db,work,opts["branch"])
    if item["archived"] or (opts["epoch"],opts["head"]) != (item["epoch"],item["head"]):
        raise ValueError("Branch changed or archived. Compare results before continuing.")
    selected = one(db,"""SELECT f.branch FROM branch_focus f JOIN focus c ON c.ref=f.ref AND c.work=f.work
                   WHERE f.ref=? AND f.work=?""",project.conversation_ref,work)
    if not selected or selected["branch"]!=item["id"]:
        raise ValueError("Use this branch in the current conversation first.")
    if opts.get("task"):
        task = wf.get(db,"tasks",opts["task"])
        task_summary(db,task)
        check_task(db,project,task,None)
    base = revision(db,work,item["head"])
    for source in sources:
        saved = one(db,"SELECT digest FROM revisions WHERE work=? AND version=?",work,source["version"])
        if saved and sha256(check_path(project.versions/source["version"]/"manifest.json"))!=saved["digest"]:
            raise ValueError("Revision manifest changed.")
    if operation != "rollback":
        ids = [s["version"] for s in sources]
        if base["version"] not in ids:
            # Allow several checked steps without making each step the creative head.
            valid = one(db,"""SELECT 1 FROM revisions r JOIN edit_requests e ON e.job=r.job
                         WHERE r.version=? AND r.work=? AND r.kind='step' AND r.ref=?
                         AND e.branch=? AND e.head=? AND e.epoch=?""",
                         ids[0],work,project.conversation_ref,item["id"],item["head"],item["epoch"])
            if not valid:
                raise ValueError("Edit source is not this head or its intermediate. Fork the intended version.")
    if opts.get("intermediate") and opts.get("role")=="preview":
        raise ValueError("Choose either an intermediate or a preview.")
    kind = "preview" if opts.get("role")=="preview" else ("step" if opts.get("intermediate") else "edit")
    db.execute("INSERT INTO edit_requests VALUES(?,?,?,?,?,?,?,?)",
               (job,work,item["id"],item["head"],item["epoch"],kind,wf.note(opts["title"]),wf.note(opts["why"])))


def request(db, job):
    if schema(db)==2:
        return one(db,"SELECT * FROM edit_requests WHERE job=?",job["id"])


def changed(db, job, req):
    if not req:
        # A first branch may have been created during an old-style render.
        return bool(schema(db)==2 and job["work"] and job["operation"]!="import" and
                    one(db,"SELECT 1 FROM branches WHERE work=?",job["work"]))
    item = branch(db,job["work"],req["branch"])
    return bool(item["archived"] or (item["head"],item["epoch"])!=(req["head"],req["epoch"]))


def finish(db, job, req, conflict):
    if req is None:
        return
    kind = "conflict" if conflict else req["kind"]
    key = append(db,job["work"],job["version"],job["digest"],kind,req["title"],req["reason"],
                 job["ref"],req["head"],req["branch"],job["id"])
    if kind=="edit":
        cur = db.execute("""UPDATE branches SET head=?,epoch=epoch+1
                        WHERE id=? AND head=? AND epoch=? AND archived=0""",
                        (key,req["branch"],req["head"],req["epoch"]))
        if cur.rowcount!=1:
            raise ValueError("Branch moved before commit.")
        if job["task"]:
            db.execute("UPDATE task_links SET head=?,epoch=epoch+1 WHERE task=?",(key,job["task"]))


def bind_task(db,project,key,work):
    state = summary(db,project,work)
    if state["branch_selection_needed"]:
        raise ValueError("Select a branch before starting this task.")
    b = state["current_branch"]
    if b:
        db.execute("INSERT INTO task_links VALUES(?,?,?,?,?)",(key,work,b["id"],b["head"],b["epoch"]))


def task_summary(db,task):
    task["branch_stale"] = False
    task["branch"] = None
    if schema(db)!=2:
        return
    link = one(db,"SELECT * FROM task_links WHERE task=?",task["id"])
    if link:
        b = branch(db,task["work"],link["branch"])
        task["branch"] = link["branch"]
        task["branch_stale"] = bool(b["archived"] or (b["head"],b["epoch"])!=(link["head"],link["epoch"]))
    elif one(db,"SELECT 1 FROM branches WHERE work=?",task["work"]):
        task["branch_stale"] = True


def check_task(db, project, task, record):
    if task["branch_stale"]:
        raise ValueError("Task branch changed. Inspect both results before continuing.")
    if task["branch"]:
        b = summary(db,project,task["work"])["current_branch"]
        if not b or b["id"]!=task["branch"]:
            raise ValueError("Task belongs to a different branch.")
        if record and record["operation"]!="import":
            item = one(db,"SELECT origin FROM revisions WHERE work=? AND version=?",task["work"],record["id"])
            if not item or item["origin"]!=b["id"]:
                raise ValueError("Task result belongs to a different branch.")
