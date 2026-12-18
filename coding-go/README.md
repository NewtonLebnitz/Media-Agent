# Coding Agent 0.2.0-alpha.9

**Start here** · [Use the coding terminal](PI.md) on Windows or Linux. Ask a question, inspect text, edit several files in a working copy and apply only the files you have reviewed. Start offline with `media-code --demo`. Live chat requires an explicit DeepSeek opt-in. Isolated Go checks run on Linux or through an opt-in Windows WSL worker.

## Earlier Linux workflows

This is an early Go runtime for reviewing one code change at a time. It runs on Linux, including WSL. It is separate from the Windows media tools.

You choose an existing Go file and give the exact text to replace. The program checks the input and shows a proposal. You decide whether to create a separate candidate. You can inspect the evidence later, including after an interruption.

**New in alpha.6** - [Investigate selected files from a real Git commit](REVIEW.md). Start with a question, preview the full permitted snapshot and choose offline steps or one approved DeepSeek session. The model can request up to three independent reads per turn and pause for one clarification. Review never edits your checkout. The Windows review executable supports this command family only.

**Built-in exercise** - [Let a model investigate a caption bug](AGENT.md) using read-only tools. Preview the five built-in Go samples, rehearse the loop offline or opt into one metered DeepSeek session. A small Windows executable supports just this public exercise.

**Local exploration** - [Explore a Go directory offline](EXPLORE.md). Follow a literal error message or choose read-only tools yourself. Each read creates a reference that you can check against the source. Use a fresh state directory outside the source tree.

**Request controls** - [Try the offline rehearsal or share a request budget](BUDGET.md). The earlier `trial` and `repair-trial` tasks created without a batch are preview only. Existing tasks keep their history. To send a request, start a public trial in a batch, inspect its preview and use the task-specific approval.

**Timing repairs** - [Repair a single timing expression](REPAIR.md). Reproduce the bug, check a suggested change against independent expectations and review the exact expression before creating a copy. The offline solver uses a few built-in rules. An optional DeepSeek experiment can propose an expression only for the built-in public example.

[Investigate a small Go problem](INVESTIGATE.md) for read-only analysis. Local investigations use manual tool choices. The earlier scripted exercises and literal edits remain offline.

## Build

Use a trusted checkout, Go 1.25 or later, a C compiler and cgo. Go downloads the [SQLite driver](../THIRD_PARTY.md) on the first build. All local file commands work offline.

On a regular Linux filesystem, run these commands from the repository root.

```sh
cd coding-go
mkdir -p .runtime
export CGO_ENABLED=1
go mod verify
go test -count=1 -tags sqlite_omit_load_extension ./...
go build -tags sqlite_omit_load_extension -o .runtime/media-code .
cli="$PWD/.runtime/media-code"
```

On an x86-64 WSL mount that rejects linker timestamps, use the following alternative from the repository root. It builds SQLite from the pinned driver's source, runs the tests and uses a private shared library. Keep `lib/` next to the executable. The script needs GCC, a path without spaces and a fresh output directory. It refuses to replace an existing build.

```sh
cd coding-go
sh build-mounted.sh
cli="$PWD/.runtime/build/media-code"
```

## Try the offline task loop

Start from the `coding-go` directory after building the CLI. Use a fresh, trusted directory. The example has one file. You can explicitly select up to eight files.

```sh
mkdir .runtime/lesson
cd .runtime/lesson
printf '%s\n' 'package sample' 'func Frame(ms int) int { return ms / 1000 * 25 }' > frame.go
"$cli" init
"$cli" start frame-index frame.go
```

`start` registers a task and input hashes before any provider call. Copy the ID once. **Use the newest head from the same task after each transition.** Replace each uppercase placeholder with the actual value. If you lose track, use `list` and `status TASK_ID`.

```sh
"$cli" run TASK_ID START_HEAD
"$cli" answer TASK_ID QUESTION_HEAD 1
"$cli" run TASK_ID ANSWER_HEAD
"$cli" review TASK_ID
"$cli" apply TASK_ID REVIEWED_HEAD
"$cli" status TASK_ID
```

1. The first run lists the approved inputs and locates a known expression in each Go syntax tree. `Task.Loop.Lines` follows the input order. A positive line is selectable. Zero means no matching expression. Minus one means the literal replacement is ambiguous. If there is no selectable input the loop stops.
2. Pick a one-based input number or use `explain` to end with analysis only. A choice allows the host to prepare a suggestion. It gives no permission to create a file.
3. Run again to recheck the selected expression and propose a replacement. `review` reveals the old and new text locally. `apply` is the only command that can create a candidate.

The scripted provider sees task identifiers, the goal, phase, matching line numbers and selected input number. It has no file handles, filenames, raw code or shell access. Replies must contain exactly one valid action for the recorded request. Only the host accesses files. A changed input invalidates the task even if a different file was selected.

| Goal | Exact expression | Suggested replacement |
| --- | --- | --- |
| `frame-index` | `ms / 1000 * 25` | `ms * 25 / 1000` |
| `clip-boundary` | `t <= end` | `t < end` |
| `overlap` | `a <= d && c <= b` | `a < d && c < b` |

Matching an expression cannot establish that the change is right for your code. Check units, bounds, overflow and interval conventions. The loop only checks Go syntax on your candidate.

### Control and recovery

- `pause TASK_ID` and `cancel TASK_ID` acknowledge the control even if a separate file conflict exists. Read `Control`, `Conflict`, `Outcome` and `BehaviorVerified` together. A committed stop request cannot undo an in-flight filesystem call.
- If a run stops with a pending request, inspect the input and stop the active executor. `resolve TASK_ID HEAD` discards that outstanding turn or clears a loop pause. A separate `run` or `answer` is still required. There is no automatic retry or budget refund. After a plan exists, use the candidate recovery commands below.
- Each task can reserve 12 provider calls and 30 tool units. Searching costs one unit per input. Other actions cost one unit each. The state machine advances after every successful response. On a failed response it stops immediately. Each turn has a cooperative 20-second timeout. The CLI has a 30-second timeout per invocation.
- A new `init` creates a version 2 ledger. The new CLI still reads version 1 tasks and supports their original operations. Create a separate workspace for new loops. No automatic migration occurs. Use a single CLI version per workspace.

## Try a timing fix

Return to the `coding-go` directory in the same shell and create a fresh workspace.

```sh
mkdir .runtime/example
cd .runtime/example
"$cli" init
"$cli" demo clip-boundary
```

Read `Task.Plan`. It proposes this change for adjacent clips covering [0, 5) and [5, 9).

```diff
- return start <= t && t <= end
+ return start <= t && t < end
```

The original selects both clips at 5 and keeps the second active at 9. After reviewing the proposal, replace the two placeholders with the printed `Task.ID` and `Task.Head`. The head identifies the exact state you reviewed.

```sh
"$cli" apply TASK_ID HEAD
"$cli" status TASK_ID
"$cli" list
"$cli" audit
```

Compare `Task.Plan.Baseline.Checks` with `Task.Proof.Checks`. Values 0, 1, 2 and 3 mean neither clip, first only, second only and both.

| Time | -1 | 0 | 4 | 5 | 8 | 9 | 10 |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Before | 0 | 1 | 1 | 3 | 2 | 2 | 0 |
| Candidate | 0 | 1 | 1 | 2 | 2 | 0 | 0 |

Try `"$cli" demo overlap` for a second example. Six interval pairs check whether touching endpoints count as overlap. A separate process parses the two fixed examples and evaluates the known expressions. It never runs code from the workspace.

## Try your own change

In a trusted workspace where you have run `init` once, suppose `frame.go` already contains an expression that rounds the time down to whole seconds before multiplying by 25.

```sh
"$cli" inspect frame.go
"$cli" plan frame.go 'ms / 1000 * 25' 'ms * 25 / 1000'
```

At 40 ms the original gives 0 and the proposed expression gives 1. Review the proposal and use `apply` with its own ID and head. Check the candidate at `Location` in the JSON result.

- `inspect` reads one file and requires no history. Inputs must be relative, non-hidden, single-link, regular UTF-8 `.go` files up to 128 KiB. Each side of a replacement is limited to 4 KiB. The old text must occur exactly once.
- `plan` records the proposal and hashes. It cannot create the candidate. Keep secrets out of command arguments and proposals. Shell history and the local database may retain the text.
- `apply` checks the source again, exclusively creates one new file, syncs the file and directory, checks the candidate in a child process and rereads both files. An existing file at that path blocks creation.
- **For literal edits and scripted edits to local files, success means Go syntax only.** The separate [repair command](REPAIR.md) checks behavior for four narrow exercises. Always review the result before using it.

## Interruptions and recovery

Each task has one plan and at most one candidate. Run `status TASK_ID` for current file checks. `list` and `audit` validate recorded history, which can remain valid even if the candidate has since moved. Check the exit code and the current `Verification` field before relying on a historical proof. A refusal or conflict exits with code 2.

| Situation | What to do |
| --- | --- |
| Stop work temporarily | Use `pause TASK_ID`. A previous head becomes stale. Before creation, read the new proposal state and authorize again if you still want it. |
| End a task | Use `cancel TASK_ID`. It stops future steps and keeps any bytes already created. It cannot undo an in-flight filesystem operation. |
| Interrupted before creation | `resume` never writes a new candidate. Follow `Next`. A recorded intent with no file requires inspection and a fresh plan. |
| Candidate exists and matches | `resume TASK_ID` can repeat unconfirmed syncs and checks. `HadSyncFailure` retains an earlier recorded failure. A finished task only rechecks the file hashes. |
| Partial, moved or changed file | Preserve it for inspection. Start a fresh plan if needed. There is no automatic overwrite or cleanup. |
| Missing, unreadable or restored database | Preserve the workspace. Treat backups as read-only. Create a fresh workspace and review new plans before allowing writes. |

A successful observation describes the files at check time. It cannot establish who created matching bytes. The hash chain detects missing or inconsistent steps within a recorded task. It cannot detect removal of an entire task and its head together, or a consistent rollback of the whole database. Never reuse saved approval commands after a restore.

## Design and tests

- [Proposal and checks](plans.go) bind the provider's one reply to the project, task and source hash. The provider supplies text. The host controls paths and actions.
- [Execution](runtime.go) uses one executor lock per workspace. No write transaction spans a verifier call. A controller can pause or cancel while checks are running.
- [History](store.go) uses SQLite, short transactions, a per-task hash chain and explicit state transitions. Version 2 allows up to eight grants and 192 events per task. New grants reserve space for receipts. [CLI](main.go) requests cancellation after 30 seconds. A check has a five-second timeout.
- [Loop](loop.go) owns input selection, transitions and the bounded search. [Driver](driver.go) reserves requests, checks replies and dispatches tools. [Loop tests](loop_test.go), [fault tests](failure_test.go) and [limit tests](limits_test.go) cover late replies, interruptions, read-only tasks and resource limits.
- [Process tests](runtime_test.go) stop child processes at 15 points, including mid-write and before database commits. [Safety tests](safety_test.go) cover stale proposals, corrupt history, altered files, denied operations and failed checks.

Use one Linux environment per workspace. Keep `.runtime/` private. Do not open the database from both Windows and WSL, move a live workspace or use an untrusted directory. The program has no OS sandbox. File checks cannot defend against a hostile process replacing paths or rewriting history. The tests cover process exits and injected errors. They do not simulate physical power loss.

Next we want to measure model performance on a separate set of unfamiliar public problems. On-device model support remains a future option.
