# Decision record · Pi terminal behavior in Go

## Goal

Open a small trusted Go project, ask a question or request a change, and let the model use tools until it can answer. Inspect the actual results before accepting a change. A person can steer, queue another request, cancel or reopen the session.

The reference is [Pi v1.10.0 at 23b38e6](https://github.com/earendil-works/pi/tree/23b38e60d3506a7fefc2b31db65e680f4d7a8350). Its agent loop, provider adapter and terminal are separate. That makes it possible to compare the decisions the model sees without matching an entire product. This is a Go implementation of that workflow. No upstream package or local model is required.

## What matches and how to check it

| Behavior | Reference | Go evidence |
| --- | --- | --- |
| Tool results feed the next decision. Steering comes first. A follow-up starts after the answer. | [Loop](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/agent/src/agent-loop.ts#L172-L327), [queues](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/agent/src/agent.ts#L491-L516) | `TestPiCombined` compares all five inputs against a [normalized upstream trace](../internal/picore/testdata/pi-combined.json). `TestUpstreamDecisions` also covers a ten-request run and a separate eight-request stop. |
| A trusted terminal can steer, queue and cancel. | [Session](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/agent-session.ts) | `TestActiveTerminal` drives a Linux pseudoterminal with a scripted provider. It sends actual keys while the provider is blocked, observes streamed text and reopens the cancelled session. |
| Read, bash, edit and write are available according to task permissions. | [Tools](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/index.ts) | `TestGuardedCommandChain` checks command sequencing. `TestReviewedGoFixture` runs in the isolated Linux test environment. |
| DeepSeek Flash accepts tool history, including reasoning on previous assistant turns. | [Model](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/ai/catalog/providers/deepseek.ts), [DeepSeek protocol](https://api-docs.deepseek.com/guides/thinking_mode/) | `TestStreamingHistory` covers SSE, JSON, resume and hidden fields. `TestCompleteToolRoundTrip` checks tool IDs. |
| Fit output into remaining context. Compress older exchanges and keep complete recent ones. | [Output room](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/ai/src/api/simple-options.ts), [compaction](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/compaction/compaction.ts) | `TestPiModelWindow` checks the 1,000,000-token profile, 384,000-token output ceiling and near-full cases. `TestSummaryBoundary` forces a small window, cancellation and invalid summaries. |

The trace uses scripted choices. Run a failing tool, queue a correction and a follow-up during that failure, edit, test, answer, then answer the follow-up. Each row is the history observed before a decision. It records user labels, assistant roles and tool IDs with outcomes. It does not compare natural language quality or every internal UI event.

## Deliberate differences

- **Scope and permissions.** Work on a text snapshot. The bash tool accepts selected searches, formatting and [native Windows or isolated Linux checks](terminal.md#windows-native-go-checks). A rejected edit prevents dependent writes or checks in that batch. Tools run in order, using Pi’s sequential option so verification sees the edited files. A pending correction also blocks mutations. No arbitrary shell, installs, remote pushes or model-initiated application.
- **Cost and reliability.** A visible default of 32 requests per interactive task is a host policy. The provider profile is independent. The trial profile stays small. The ledger covers summaries and retries. A broken stream or missing receipt never causes an automatic replay of a possibly billed POST. See [transport](transport.md).
- **Truncation.** Pair identifiable calls with error results and discard their arguments. Treat incomplete text as unfinished work. One shorter decision is allowed when usage is known and a request remains. A tool-only final turn can establish a test result on a specific snapshot without a model answer.
- **Context.** Use reported tokens plus an estimate for the new tail. Apply the 15 percent margin, 4,096-token minimum reserve and 32,768-token fallback cap. Near the last 16,384 tokens, ask for a tool-free summary with about 20,000 recent tokens retained. Preserve active user instructions and all saved messages. Refuse when context is insufficient. An 8 MiB request, 4 MiB decoded response and 16 MiB session envelope are separate memory safeguards. No million-token live stress run is implied.
- **Delivery.** Require an exact reviewed selection, conflict check, verified backup and readback. A suite pass is tied to the checked snapshot. A narrower selection can require its own test. `TestConfirmedRollback` exercises preview, restoration, stale copies, backup damage and pending journals. Multi-file writes are recoverable but not atomic.

## Reproduce without credentials

From `coding-go` run the following on Linux. The isolated test fixture also requires the reviewed runner image configured by [CI](../../.github/workflows/coding-go.yml).

```sh
go test -count=1 -run 'Test(Pi|Upstream|StreamingHistory|SummaryBoundary|ConfirmedRollback|ActiveTerminal)' ./internal/picore
go test -race -count=1 -parallel=1 ./internal/picore
go build -o ../media-code ./cmd/media-code
python3 -IBS checks/check_pi.py ../media-code
```

See the [terminal guide](terminal.md) for interactive use. Provider breadth, extensions, Skills loading, branching UI, RPC, session file compatibility and matching Pi's screen layout are outside the original loop comparison. See the [current limits](pi-compatibility.md) for later work.
