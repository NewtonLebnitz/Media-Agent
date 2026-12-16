import argparse
import json
import math
import sqlite3
import sys

import registry
import workflow
import publication
import work_commands
import editions
from store import PROJECTS, local_file
from collaboration import SECTIONS, append_note, resume
from verify import inspect_media, tool


def number(low, high):
    def parse(value):
        result = float(value)
        if not math.isfinite(result) or not low <= result <= high:
            raise argparse.ArgumentTypeError(f"Expected a number in [{low}, {high}].")
        return result
    return parse


def timestamp(value):
    from audio_video import timecode

    return timecode(value)


def build_parser():
    parser = argparse.ArgumentParser(prog="media", description="Project-local media editing and review")
    parser.add_argument("--session", help="Standalone shell session (unavailable in Codex)")
    parser.add_argument("--wait-seconds", type=number(0, 900), default=60,
                        help="Maximum foreground queue wait, 0 checks once")
    commands = parser.add_subparsers(dest="command", required=True)

    def command(name, description, *, project=True, source=False):
        sub = commands.add_parser(name, help=description)
        if project:
            sub.add_argument("project")
        if source:
            sub.add_argument("--from", dest="source", default="latest", metavar="VERSION")
        return sub

    diagnostics = command("diagnostics", "Project fault history and integrity checks", project=False)
    actions = diagnostics.add_subparsers(dest="action", required=True)
    actions.add_parser("list").add_argument("--limit", type=int, default=10)
    check = actions.add_parser("check")
    check.add_argument("--lineage",action="store_true",help="Also hash the managed source chain (up to 64 versions)")
    selection = check.add_mutually_exclusive_group(required=True)
    selection.add_argument("--job")
    selection.add_argument("--version")
    command("doctor", "Check the isolated runtime", project=False)
    command("storage", "Selected project's published file sizes and disk budget", project=False)
    command("load", "Current capacity and recommended heavy starts", project=False).add_argument(
        "--from", dest="source", metavar="VERSION")
    queue = command("queue", "Live foreground operations", project=False)
    actions = queue.add_subparsers(dest="action", required=True)
    actions.add_parser("list")
    actions.add_parser("cancel").add_argument("request")
    state = command("state", "Back up the selected work database", project=False)
    options = state.add_subparsers(dest="action", required=True)
    options.add_parser("upgrade").add_argument("--apply", metavar="VERIFIED_BACKUP_ID")
    options.add_parser("backup")
    options.add_parser("list")
    options.add_parser("verify").add_argument("backup")
    for action in ("restore-library","seal-library"):
        repair=options.add_parser(action)
        if action=="restore-library":
            repair.add_argument("backup")
        repair.add_argument("--version",required=True)
        repair.add_argument("--apply",metavar="PLAN_TOKEN")
    restore = options.add_parser("restore")
    restore.add_argument("backup")
    restore.add_argument("--apply", metavar="PLAN_TOKEN")
    manager = command("project", "Projects and conversation binding", project=False)
    actions = manager.add_subparsers(dest="action", required=True)
    actions.add_parser("list").add_argument("--all", action="store_true",
                                            help="Include archived and possible test projects")
    actions.add_parser("status")
    actions.add_parser("recover", help="Resume verified first registration for this conversation")
    log = actions.add_parser("log", help="Browse this project's handoffs, newest first")
    log.add_argument("--before", type=int, help="Use the previous page's next_before")
    for action in ("create", "open", "rename", "archive", "restore", "checkpoint"):
        part = actions.add_parser(action)
        part.add_argument("project", help="Name or ID, or @ for the current project")
        if action in ("rename", "checkpoint"):
            part.add_argument("value", help="New display name" if action == "rename" else "Progress summary")
        if action == "checkpoint":
            part.add_argument("--version", help="Explicit working version for this handoff")
    command("probe", "Inspect a local media file", project=False).add_argument("path")
    command("import", "Copy local media into an immutable version").add_argument("path")
    command("history", "List project versions")
    command("resume", "Read project notes or list projects", project=False).add_argument(
        "project", nargs="?")
    note = command("note", "Append a project handoff note without editing media")
    note.add_argument("section", choices=SECTIONS)
    note.add_argument("text")
    note.add_argument("--version", help="Explicit version ID from this project")
    command("show", "Show the path and manifest", source=True)
    scout = command("scout", "Bounded editorial measurements without an edit")
    scout.add_argument("--from", dest="source", required=True, metavar="VERSION")
    scout.add_argument("--start", type=timestamp, default=0.0)
    scout.add_argument("--end", type=timestamp)
    scout.add_argument("--target", type=number(0.01, 90))
    scout.add_argument("--threshold", type=number(-90, -5), default=-40)
    scout.add_argument("--minimum", type=number(0.05, 60), default=0.4)
    scout.add_argument("--padding", type=number(0, 5), default=0.15)
    scout.add_argument("--deep", action="store_true", help="Bounded picture, sound and timing evidence")
    scout.add_argument("--profile", choices=("interview","sequence","demo"))
    scout.add_argument("--rect", type=int, nargs=4, metavar=("X","Y","WIDTH","HEIGHT"))
    scout.add_argument("--keep", type=timestamp, nargs=2, action="append", default=[])
    scout.add_argument("--read", choices=("frames","audio","joins"), help="Short review samples as base64 JSON")
    scout.add_argument("--span", type=timestamp, nargs=2, action="append", default=[],
                       help="Source interval for --read joins, in listening order")
    scout.add_argument("--at", type=timestamp, nargs="+", help="Absolute source times for --read frames")
    consult = command("consult", "Check an Agent editorial review on JSON stdin. Never edits or saves")
    consult.add_argument("--from", dest="source", required=True, metavar="VERSION")
    command("rollback", "Publish a copy of an earlier version").add_argument("version")

    for name in ("crop", "color", "region", "cutout", "text", "sharpen"):
        sub = command(name, f"Image {name}", source=True)
        if name in {"crop", "region", "cutout"}:
            sub.add_argument("--rect", type=int, nargs=4, required=True, metavar=("X", "Y", "W", "H"))
        if name == "crop":
            sub.add_argument("--engine", choices=["pillow", "gimp"], default="pillow")
        if name in {"color", "region"}:
            for factor in ("brightness", "contrast", "saturation"):
                sub.add_argument("--" + factor, type=number(0, 5), default=1.0)
        if name == "region":
            sub.add_argument("--feather", type=number(0, 500), default=0)
        if name == "cutout":
            sub.add_argument("--iterations", type=int, choices=range(1, 11), default=5)
        if name == "text":
            sub.add_argument("--text", required=True)
            sub.add_argument("--at", type=int, nargs=2, default=[0, 0], metavar=("X", "Y"))
            sub.add_argument("--size", type=int, choices=range(6, 513), metavar="6-512", default=32)
            sub.add_argument("--fill", default="white")
            sub.add_argument("--stroke", type=int, choices=range(0, 21), metavar="0-20", default=1)
            sub.add_argument("--font")
        if name == "sharpen":
            sub.add_argument("--sigma", type=number(0.1, 10), default=1.0)

    trim = command("trim", "Trim a video or audio time range", source=True)
    trim.add_argument("--start", type=timestamp, default=0.0)
    trim.add_argument("--end", type=timestamp)
    command("concat", "Join managed versions in the given order").add_argument("versions", nargs="+")
    for name in ("silences", "remove-pauses"):
        sub = command(name, "Report quiet ranges" if name == "silences" else "Remove quiet ranges",
                      source=True)
        sub.add_argument("--threshold", type=number(-90, 0), default=-40)
        sub.add_argument("--minimum", type=number(0.05, 60), default=0.55)
        sub.add_argument("--padding", type=number(0, 10), default=0.12)
    gain = command("gain", "Change audio gain in dB", source=True)
    gain.add_argument("--db", type=number(-60, 24), required=True)
    command("transcode", "Export browser-friendly MP4 or PCM WAV", source=True)
    grade = command("grade", "Grade SDR video", source=True)
    grade.add_argument("--brightness", type=number(-1, 1), default=0.0)
    grade.add_argument("--contrast", type=number(0, 3), default=1.0)
    grade.add_argument("--saturation", type=number(0, 3), default=1.0)
    scene = command("scenes", "Analyze video cuts with PySceneDetect", source=True)
    scene.add_argument("--threshold", type=number(1, 100), default=27.0)
    for name in ("captions", "transcribe"):
        caption = command(name, "Publish Agent or user SRT as subtitles without local ASR", source=True)
        caption.add_argument("--srt", required=True, help="UTF-8 SRT timed to the selected version")
        caption.add_argument("--language", help="Optional language label for the version manifest")
    preview = command("preview", "Serve read-only review on 127.0.0.1", source=True)
    preview.add_argument("--before", help="Version for comparison. Default: first input version.")
    preview.add_argument("--port", type=int, default=0)
    import library
    library.install(commands)
    work_commands.install(commands)
    return parser


def doctor():
    from importlib.metadata import version
    from gimp_batch import executable

    tools = {}
    for name in ("ffmpeg", "ffprobe", "magick"):
        try:
            tools[name] = tool(name, ["-version"]).stdout.splitlines()[0]
        except ValueError as error:
            if name != "magick":
                raise
            tools[name] = str(error)
    return {
        "python": sys.version.split()[0],
        "prefix": sys.prefix,
        "tools": tools,
        "portable_gimp": str(executable() or ""),
        "packages": {p: version(p) for p in
                     ["Pillow", "numpy", "opencv-python-headless", "scenedetect"]},
        "subtitle_input": "SRT (Agent or user)",
    }


def execute(options):
    import incidents
    name = options.command
    if name == "diagnostics":
        name += "_" + options.action
    with incidents.operation(name):
        return execute_command(options)


def execute_command(options):
    import scheduler
    import budget
    import storage
    op = options.command
    if op not in scheduler.CONTROLLED | {"load", "queue"}:
        return dispatch(options)
    thread = registry.thread_key(options.session)
    with registry.connection() as db:
        project, _ = registry.require(db, thread, getattr(options, "project", "@"),
                                      write=op not in {"load", "queue", "scenes", "silences", "scout", "consult"})
    if op == "queue":
        if options.action == "list":
            return scheduler.snapshot(project)
        return scheduler.cancel(project, options.request)
    ids = getattr(options, "versions", [])
    if getattr(options, "source", None):
        ids = [options.source]
    if op == "rollback":
        ids = [options.version]
    media = [(project.get(v) if op in ("silences", "scenes") else project.explicit(v))["verification"]
             for v in ids]
    if op == "load":
        state = scheduler.snapshot(project)
        result = budget.assess(budget.estimate(media), budget.measure())
        if state["busy"] or state["waiting"]:
            result["wait_for"].append("queue")
            result["suggested_new_heavy"] = 0
        return {**result, "busy": state["busy"], "waiting": state["waiting"]}
    # Pin external identities before waiting. Managed inputs are hash checked again by dispatch.
    inputs = {}
    for key in ("font", "srt", "path"):
        value = getattr(options, key, None)
        if value:
            path = local_file(value, project)
            inputs[key] = (path, storage_stamp(path))
    if op == "import":
        from store import IMAGE_SUFFIXES, AV_SUFFIXES
        path = inputs["path"][0]
        if path.suffix.lower() in IMAGE_SUFFIXES:
            from PIL import Image
            with Image.open(path) as im:
                media.append(dict(kind="image", width=im.width, height=im.height))
        elif path.suffix.lower() in AV_SUFFIXES:
            media.append(inspect_media(path))
    plan = budget.estimate(media, operation=op, gimp=getattr(options, "engine", "") == "gimp")
    with scheduler.admitted(project, options, plan):
        storage.check_mount(project)
        with registry.connection() as db:
            registry.require(db, thread, project.project_id)
        for key, old in inputs.items():
            path = local_file(getattr(options, key), project)
            if old != (path, storage_stamp(path)):
                raise ValueError("Queued input changed. Review the source before retrying.")
        return dispatch(options)


def storage_stamp(path):
    info = path.stat()
    return info.st_dev, info.st_ino, info.st_size, info.st_mtime_ns


def dispatch(options):
    command = options.command
    if command == "doctor":
        return doctor()
    thread = registry.thread_key(options.session)
    if command == "library":
        import library
        return library.handle(thread, options)
    if command == "diagnostics":
        import incidents
        with registry.connection() as db:
            project, _ = registry.require(db, thread, "@")
        if options.action == "list":
            return {"retention": incidents.KEEP, "events": incidents.recent(project, options.limit)}
        from integrity import check
        return check(project, options)
    if command == "state":
        import snapshots
        with registry.connection() as db:
            project, _ = registry.require(db, thread, "@")
        return snapshots.handle(project, options)
    if command == "storage":
        import storage
        with registry.connection() as db:
            project, _ = registry.require(db, thread, "@")
        return storage.usage(project)
    if command == "project":
        if options.action == "status":
            return registry.status(thread)
        if options.action == "recover":
            return registry.select(thread, recover=True)
        if options.action == "list":
            return registry.catalog(options.all)
        if options.action == "log":
            if options.before is not None and not 0 < options.before < 2**63:
                raise ValueError("Invalid checkpoint cursor.")
            with registry.connection() as db:
                _, row = registry.require(db, thread, "@")
                return registry.checkpoints(db, row, options.before)
        if options.action in ("create", "open"):
            return registry.select(thread, options.project, create=options.action == "create")
        return registry.update(thread, options.action, options.project,
                               getattr(options, "value", None), getattr(options, "version", None))
    if command == "probe":
        with registry.connection() as db:
            if registry.bound(db, thread):
                project, _ = registry.require(db, thread, "@")
                path = local_file(options.path, project)
            else:
                path = local_file(options.path)
                if path.is_relative_to(PROJECTS) or path.is_relative_to(registry.WORKSPACE):
                    raise ValueError("Open the corresponding project first.")
        return inspect_media(path)

    if command == "branch":
        with registry.connection() as db:
            project, _ = registry.require(db, thread, "@", write=options.action not in editions.READ)
        return editions.manage(project, options)
    if command in ("work", "task", "recover"):
        with registry.connection() as db:
            project, _ = registry.require(db, thread, "@")
        if command == "work":
            return workflow.handle_work(project, options)
        if command == "task":
            return workflow.handle_task(project, options)
        from recovery import handle
        return handle(project, options)

    reading = command in {"resume", "show", "history", "preview", "silences", "scenes", "scout", "consult"}
    with registry.connection() as db:
        if command == "resume" and options.project is None and not registry.bound(db, thread):
            return registry.catalog()
        selector = "@" if options.project is None else options.project
        project, row = registry.require(db, thread, selector, write=not reading)
        if command == "resume":
            details = registry.context(db, row)
    if command == "resume":
        with workflow.connect(project) as db:
            details.update(workflow.summary(db, project))
            details.update(publication.recent(db))
            details.update(editions.summary(db, project, details["current_work"]))
        from library_notes import handoff
        return {**details, **resume(project), **handoff(project)}
    tracking = editions.OPTIONS | {"work", "rev", "task", "step_seq", "role", "ticket"}
    project.job_options = {k: v for k, v in vars(options).items() if k in tracking}
    if command == "note":
        with project.publication_guard():
            return append_note(project, options.section, options.text, options.version)
    if command == "consult":
        from consultation import evaluate
        return evaluate(project, workflow.validate(project, options.source), options.review_input)
    if command == "scout":
        from scout import analyze
        return analyze(project, workflow.validate(project, options.source), options)
    if command == "import":
        record = project.import_file(local_file(options.path, project))
        return {"path": str(project.artifact(record)), "version": record, "publication": project.publication}
    if command == "history":
        return [
            {"id": record["id"], "operation": record["operation"], "sources": record["sources"],
             "path": str(project.artifact(record)), "conversation_ref": record.get("conversation_ref")}
            for record in project.history()
        ]
    if command == "rollback":
        project.explicit(options.version)
        record = project.rollback(options.version)
        return {"path": str(project.artifact(record)), "version": record, "publication": project.publication}

    version = options.versions[0] if command == "concat" else options.source
    record = project.get(version) if reading else project.explicit(version)
    source = project.artifact(record)
    media = record["verification"]
    if command == "show":
        with workflow.connect(project) as db:
            job = workflow.rows(db, "SELECT id,state,work,rev,role,task FROM jobs WHERE version=?",
                                record["id"])
        return {"path": str(source), "version": record, "publication": job[0] if job else None}
    if command == "preview":
        from preview import serve

        comparison = options.before or next(
            (item["version"] for item in record["sources"] if "version" in item), None
        )
        serve(project, record, project.get(comparison) if comparison else None, options.port)
        return None

    if command in {"captions", "transcribe"}:
        srt = local_file(options.srt, project)
    if command == "text" and options.font:
        options.font = str(local_file(options.font, project))
    source, reference = project.source(record["id"])
    sources = [reference]
    params = {key: value for key, value in vars(options).items()
              if key not in tracking and key not in {"command", "project", "source", "versions", "session", "wait_seconds"}}
    if project.job_options.get("ticket"):
        from store import sha256
        from pathlib import Path
        if command in ("captions", "transcribe"):
            params["srt_digest"] = sha256(srt)
        if command == "text" and options.font:
            params["font_digest"] = sha256(Path(options.font))
    if command in {"crop", "color", "region", "cutout", "text", "sharpen"}:
        from images import edit

        if media["kind"] != "image":
            raise ValueError("Image command requires an image version.")
        suffix = ".png"

        def build(output, work):
            return edit(source, output, work, command, params)

    else:
        import audio_video as av

        if media["kind"] == "image":
            raise ValueError("This command requires a video or audio version.")
        suffix = ".mp4" if media["video"] else ".wav"
        if command == "scenes":
            if not media["video"]:
                raise ValueError("Scene detection requires a video track.")
            return {"version": record["id"], "scenes_seconds": av.scenes(source, options.threshold)}
        if command in {"transcribe", "captions"}:
            command = "captions"
            if media["kind"] == "audio":
                suffix = source.suffix

            def build(output, work):
                return av.publish_captions(source, media, output, work, srt)

        else:
            plan = {}
            segments = [av.segment(source, media)]
            if command == "concat":
                for item in options.versions[1:]:
                    project.explicit(item)
                    clip, ref = project.source(item)
                    sources.append(ref)
                    segments.append(av.segment(clip, project.get(ref["version"])["verification"]))
            elif command == "trim":
                segments = [av.segment(source, media, options.start, options.end)]
            elif command in {"silences", "remove-pauses"}:
                plan = av.silence_plan(source, media, options.threshold, options.minimum, options.padding)
                if command == "silences":
                    return {"version": record["id"], **plan}
                if not plan["removed_seconds"]:
                    raise ValueError("No quiet range met the requested threshold and duration.")
                segments = [av.segment(source, media, start, end) for start, end in plan["keep_seconds"]]

            def build(output, work):
                details = av.render(
                    segments, output, work, db=params.get("db", 0),
                    color=params if command == "grade" else None,
                )
                return [], {**details, **plan}

    result = project.publish(command, sources, params, suffix, build)
    return {"path": str(project.artifact(result)), "version": result, "publication": project.publication}


if __name__ == "__main__":
    try:
        args = build_parser().parse_args()
        if args.command=="library" and args.action=="review":
            from library_notes import decode, CAP
            if sys.stdin.isatty():
                raise ValueError("Pass the Agent review as UTF-8 JSON on stdin.")
            args.review_input=decode(sys.stdin.buffer.read(CAP+1))
        if args.command == "consult":
            if sys.stdin.isatty():
                raise ValueError("Pass the Agent review as UTF-8 JSON on stdin.")
            payload = sys.stdin.buffer.read(65537)
            if len(payload)>65536:
                raise ValueError("Consultation input exceeds 64 KiB.")
            try:
                from consultation import unique_fields
                args.review_input = json.loads(payload.decode("utf-8-sig"),object_pairs_hook=unique_fields)
            except (RecursionError, ValueError) as error:
                raise ValueError("Invalid consultation JSON.") from error
        result = execute(args)
        if result is not None:
            print(json.dumps(result, ensure_ascii=False, indent=2))
    except (ValueError, OSError, RuntimeError, sqlite3.Error) as error:
        trace = getattr(error,"_diagnostic_trace",None)
        hint = f" [diagnostics {trace}]" if trace else ""
        sys.exit(f"media: {error}{hint}")
    except KeyboardInterrupt:
        sys.exit(130)
