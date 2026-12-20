# Let a model investigate a caption bug

[Go runtime](../../README.md) · [Offline directory explorer](explore.md) · [Earlier trials](budget.md)

A caption should end at 2.75 seconds. Why is it already gone at 2500 milliseconds? The exercise has one fixed question and five short [Go files](../../cmd/media-code-linux/agent_tools.go). The network mode gives DeepSeek the question and a set of functions. It chooses what to inspect, sees the results and decides when it has enough evidence.

No command in this exercise takes a source path, private question or custom endpoint. There is no code execution or editing tool. For work on your own files, use the [local explorer](explore.md) offline.

## Start offline

Use a trusted [Linux build](../../README.md#build) and a fresh private working directory. The examples assume `cli` contains the absolute path to the binary.

```sh
"$cli" agent preview
"$cli" agent mock
```

On Windows, the standalone demo accepts the same commands without the word `agent`.

```powershell
.\agent-public.exe preview
.\agent-public.exe mock
```

- **Preview** prints the endpoint, model, limits, source files, exact first request as JSON and a digest called `Grant`. It does not read credentials. The preview also shows the closing instruction. The first request excludes the source text. Later requests can include any of the five samples, function calls and observations from this exercise.
- **Mock** runs six scripted decisions and checks an in-memory replay. Expect `Demo.Mode` to be `synthetic`, `Replayed` to be `finish` and `NetworkRequests` to be zero. Its token counts are synthetic too.

## Optional paid session

Check the entire preview first. The grant identifies the protocol, question, source, model, endpoint, tool definitions, instructions and limits. It is a public checksum. Anyone with a key and the same build can calculate it. Passing the grant approves the whole exercise, including later tool choices within these limits.

| Control | Value |
| --- | --- |
| Destination | `https://api.deepseek.com/chat/completions` with `deepseek-flash` |
| Requests | Up to 8, sequential, no automatic retries or redirects |
| Each request | Up to 16,384 bytes of JSON and 512 requested output tokens |
| Time | 20 seconds per exchange, 180 seconds for the loop |
| Actions | One function per turn, one fixed source view |
| Local receipt | `agent-public-v1.jsonl` in the current directory, created exclusively |

This session has its own allowance, separate from the earlier shared batches. A different directory can start another session. The limits do not cap your account bill. Review [provider pricing](https://api-docs.deepseek.com/quick_start/pricing/) first. Keep credentials out of command lines, history, environment variables, files and chat.

On Windows, replace `GRANT` with the digest from your preview. Enter the API key only at the hidden terminal prompt.

```powershell
.\agent-public.exe public-run GRANT
```

On Linux, `"$cli" agent public-run GRANT` requires a private pipe on standard input carrying a single key line from a trusted local credential helper. A regular file or terminal is refused. No database initialization is required for this exercise.

A local receipt contains the model's function arguments, decisions, usage, hashes and status. Store it privately outside Git. Reusing a directory with a receipt fails before credential input. If interrupted, keep the receipt and inspect the last event. A reservation without reliable usage may have been billed. There is no paid resume or automatic refund.

## Check the result offline

Run `"$cli" agent replay` or `.\agent-public.exe replay` in the same directory. Use the same build. Replay reconstructs the request bytes, tool results, accounting and final report without a credential. A truncated or inconsistent history fails. This is a consistency check. It cannot authenticate a completely rewritten history.

Read the JSON status even when the command exits successfully. Replaying a recorded failure can succeed. A live run that exhausts its turns without an answer exits with an error.

The first public exercise reached both relevant files, repeated a read and exhausted its eight requests without a report. The updated protocol lists covered ranges and isolates the closing request from previous tool calls. [Offline regression tests](../../cmd/media-code-linux/agent_closing_test.go) exercise this pattern with synthetic answers. In one repeat of the same live exercise, the revised version returned a report on the eighth request. It identified both relevant lines and the 750 ms difference. It also read all five files. One successful repeat gives no estimate of reliability on unfamiliar tasks. The old grant works only for offline replay. Both protocols use the same receipt filename to avoid accidental retries.

| Result | Meaning |
| --- | --- |
| `finish` | The cited physical lines came from actual reads of at least two distinct files. Review the reasoning yourself. |
| `ask_user` or `report_insufficient` | A question or missing evidence ended the session. No reply is sent automatically. |
| `no-progress`, `turn-limit`, `context-limit` or `time-limit` | The host stopped before accepting an answer. |
| `unknown-retained`, `known-not-adopted` or an incomplete file | Do not assume a free retry. Preserve the receipt. Replay can fail for interrupted or untrusted responses. |

For this example, look for the visibility test in `render.go` and conversion in `clock.go`. Converting 2.75 to an integer first gives 2, so the cutoff is 2000 ms. With a start time of zero, the intended exclusive boundary shows the caption at 2749 ms and hides it at 2750 ms. This manual check is independent of the model. The host always leaves `BehaviorVerified` false.

## Design and checks

- The [provider](../../cmd/media-code-linux/agent_provider.go) uses [DeepSeek function calls](https://api-docs.deepseek.com/guides/tool_calls/). A short plan is optional on any action. This avoids an extra paid planning turn. The host keeps the original question and the latest accepted plan. It may discard older navigation calls together with their results. If source reads and corrections cannot fit, it stops.
- The [host](../../cmd/media-code-linux/agent_loop.go) reserves capacity and syncs a receipt before dispatch. After metering a reply, it checks one action. Multiple calls in one reply execute nothing. A repeated successful action cannot count as a new step just by changing the plan. Three turns without progress stop the loop.
- The [tools](../../cmd/media-code-linux/agent_tools.go) use numeric file IDs. Listing, matching, literal search and symbol lookup help navigate. Only a physical line read can support a citation. An early answer can pass later after the model reads the missing lines. The last turn uses a separate [JSON response](https://api-docs.deepseek.com/guides/json_mode/) with the original question and only the actual source reads. It accepts a conclusion with checked references or an explanation of missing evidence. The host never fills in a missing answer.
- [Offline tests](../../cmd/media-code-linux/agent_loop_test.go) cover cancellation, lost usage, journal failures and context limits. [Simulated HTTP tests](../../cmd/media-code-linux/agent_transport_test.go) exercise the real request parser and file writer with fake responses, including a changed source view, invalid replies and rejections. These checks establish host behavior. One live exercise cannot establish general coding ability.

The Windows build uses the named files and pinned terminal module in the [workflow](../../../.github/workflows/coding-go.yml). It contains no workspace loader or SQLite runtime. No local model is required.
