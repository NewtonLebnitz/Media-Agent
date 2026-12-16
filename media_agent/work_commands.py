"""CLI declarations for optional work, progress and publication recovery."""
from workflow import ROLES, STATES


def install(commands):
    def group(name, help_text):
        parent = commands.add_parser(name, help=help_text)
        return parent.add_subparsers(dest="action", required=True)

    import editions
    editions.install(commands)
    work = group("work", "Select a work or record an explicit version role in the bound project")
    work.add_parser("list")
    work.add_parser("create").add_argument("title")
    for action in ("use", "show", "mark"):
        sub = work.add_parser(action)
        sub.add_argument("work", help="Stable work ID from resume")
        if action == "mark":
            sub.add_argument("role", choices=ROLES)
            sub.add_argument("version")
            sub.add_argument("--rev", type=int, required=True)
            sub.add_argument("--note", required=True, help="Decision or purpose, include confirmation evidence")

    task = group("task", "Multi-step work, progress and handoff")
    task.add_parser("list")
    task.add_parser("show").add_argument("task")
    start = task.add_parser("start")
    start.add_argument("work")
    start.add_argument("title")
    start.add_argument("--rev", type=int, required=True)
    start.add_argument("--step", required=True)
    update = task.add_parser("update")
    update.add_argument("task")
    update.add_argument("state", choices=STATES)
    update.add_argument("--seq", type=int, required=True)
    update.add_argument("--step", required=True)
    update.add_argument("--version")

    recovery = group("recover", "Inspect interruptions, finish journaled output or review scratch cleanup")
    recovery.add_parser("inspect")
    recovery.add_parser("finish").add_argument("job")
    clean = recovery.add_parser("clean")
    clean.add_argument("job")
    clean.add_argument("--apply", metavar="PLAN_TOKEN", help="Without this token only show the plan")

    for name in ("import", "rollback", "crop", "color", "region", "cutout", "text", "sharpen",
                 "trim", "concat", "remove-pauses", "gain", "transcode", "grade", "captions", "transcribe"):
        sub = commands.choices[name]
        sub.add_argument("--work", help="Work ID required when the project contains works")
        sub.add_argument("--rev", type=int, help="Expected work revision from resume")
        sub.add_argument("--ticket", help="Stable unique request key for safe retry")
        sub.add_argument("--task", help="Optional active task ID")
        sub.add_argument("--step-seq", type=int, help="Expected sequence of the active task")
        if name != "import":
            editions.flags(sub)
            sub.add_argument("--role", choices=("trial", "preview"), default="trial",
                             help="Promote only after checking the result with work mark")
