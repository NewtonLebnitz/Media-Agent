# Verify a small timing repair

Use this exercise when you know what the function should do. If units, frame rate or interval rules are unclear, ask first. For explanation alone use [investigate](investigate.md). An investigation never turns into an edit.

## Try it offline

[Build the Linux CLI](../../README.md#build) and set `cli` to its absolute path. Work in a new, trusted directory. The following example uses a new subdirectory under the project's `.runtime`.

```sh
mkdir -p .runtime
work=$(mktemp -d .runtime/repair.XXXXXX) && cd "$work" || exit 1
printf '%s\n' 'package subtitles' 'func deadline(ms int) int { return ms / 1000 * 1000 }' > input.go
"$cli" init
"$cli" repair deadline input.go
```

The original returns 1000 for an end time of 1500 ms. Look at `Task.Repair.Baseline`. It records the input, expected value and observed value. If none of the public checks fails, the command stops without creating a task. This does not establish that the function works for every input.

Replace `ID` with `Task.ID`. Replace each head with the most recent `Task.Head` for that same task.

```sh
"$cli" solve ID START_HEAD
```

Read `Draft.Before`, `Draft.Expression` and the SHA-256 digest of the proposed file in `Draft.After`. For this example the offline rule proposes `ms`. No candidate file exists yet. Approve only if the change is what you intended.

```sh
printf '%s\n' 'ms' | "$cli" approve ID REVIEWED_HEAD
"$cli" status ID
```

The original stays in place. The CLI creates a separate file at `Location`, synchronizes it and reads it back. Look for `Outcome` equal to `contract-verified`, a matching candidate, an unchanged original and `BehaviorVerified` equal to true. Verification covers only the specified function and cases. The CLI does not build the surrounding application, run generated code, replace your source or commit to Git.

## Try a wrong answer first

Start a fresh task on the same input. Instead of starting with `solve`, supply a single expression on standard input.

```sh
printf '%s\n' '(ms + 999) / 1000 * 1000' | "$cli" submit ID START_HEAD
"$cli" solve ID NEXT_HEAD
```

The first attempt ends the subtitle at 2000 ms. The public counterexample permits one more attempt. In the overlap exercise the offline solver can make this correction automatically within one `solve` call. It first tries a stricter endpoint comparison. If an empty interval still appears to overlap, it adds checks for both interval lengths. The local solver uses fixed rules. You can test other equivalent expressions with `submit`.

| Phase | Meaning |
| --- | --- |
| `proposing` | Ready for a suggestion or one correction. A nonempty `Pending` blocks further requests. |
| `awaiting-review` | The in-memory draft passed the checks. Review the expression before approval. |
| `stopped` | The suggestion was unsafe, failed final checks or used the second attempt. No approval is available. |
| `approved` | Approval was recorded. If interrupted here, review again and explicitly approve against the current head. |
| `pending` or `synced` | Inspect existing bytes with `status`. `resume ID` only reconciles an existing copy. It never recreates one. |
| `complete` | Check the current file status. A later change invalidates the current verification. |

A failed public example can return a successful command status while asking for one correction. Always inspect the phase. A terminal rejection exits with code 2. Before approval, the ledger saves hashes, counters and bounded evidence. Keep the displayed expression for approval. If you lose it, inspect the source and start a new task after cancelling the old one. After approval the ledger also contains the replacement text. Keep the workspace private.

Use `pause ID` or `cancel ID` to stop further actions. Use `unpause-repair ID HEAD` for a paused proposal with no outstanding request. A fresh approval at the current head can resume a paused review. An interrupted request stays reserved. Inspect it and cancel the task. No automatic resend or budget refund occurs. A write already in progress can leave a partial file. A different or incomplete copy blocks automatic recovery.

## Supported functions

Choose a single file up to 4096 bytes with one function, one return statement and no comments, imports or other declarations. The names and parameter order below are part of each exercise. Use nonnegative 64-bit integer time values with ordered endpoints. Do not select test files.

| Goal | Function | Expected result |
| --- | --- | --- |
| `deadline` | `deadline(ms int) int` | The exact end in milliseconds |
| `frame-index` | `Frame(ms int) int` | Zero-based frame at 25 frames per second |
| `clip-boundary` | `Active(start,end,t int) bool` | Start included and end excluded |
| `overlap` | `Overlaps(a,b,c,d int) bool` | Two half-open intervals share positive duration. Touching and empty intervals do not overlap. |

The host replaces just the return expression, preserving all other bytes. It checks Go syntax and types for a 64-bit target, allows a small set of integer arithmetic, comparisons and short-circuit operations, and evaluates the expression in a bounded interpreter. No calls, indexing, assignments, shifts, extra statements or arbitrary commands are allowed. The expression is at most 256 bytes and 16 levels deep. Division by zero and observed arithmetic overflow stop the attempt.

The host first checks public examples. Once those pass, it picks a fresh seed and runs additional boundaries and sampled inputs. Approval and the separate readback checker replay that same set. Results on the additional inputs never guide a correction. The test algorithms are public. This is a regression suite, separate from any future sealed benchmark. A passing set cannot establish correctness on all inputs.

## Optional public model trial

`repair-trial` starts a new task for the built-in public subtitle example. It reads no local source. `repair-preview ID HEAD` shows the exact request, destination, model, size, digest and remaining calls. Review these before authorizing any cost or data transfer.

The command above is preview only. To enable sending, [open a batch](budget.md) and start a new task with `repair-trial BATCH`. Preview the new task. Use the returned `Approval` value with `repair-send ID HEAD APPROVAL`. The body digest alone will fail. It requires a key over a private pipe. Never write keys into chat, command arguments, source or history. Each call requires a separate preview and approval. At most two calls are possible in this task, each limited to 16 KiB of request data and 512 output tokens. Investigations and repairs in the same batch share its remaining calls, bytes and output tokens. Limits apply to one batch, never to the entire provider account. Network failures can still incur charges.

The reply must be a single JSON object containing only an expression. No tool calls are accepted. After a public failure, a second preview can include one numerical counterexample. Local tasks cannot enter this network path. A model reply has no file approval authority. The same checks and `approve` step apply. Automated tests use fake HTTP responses and no real API credentials.
