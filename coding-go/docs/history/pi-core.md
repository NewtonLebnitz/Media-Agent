# Pi core parity in 0.3.0-rc.1

Historical notes. For the current terminal see the [v1.10.0 comparison](../pi-stage-one.md).

A task can now use the last paid response to run a check. The terminal tells you what happened to the copy even if there is no further model request. Review the diff before applying anything.

## Try a small task

Start in a trusted Go module. Inspect the working scope with `/scope`. For a task that explicitly asks for a new Go regression test, launch the interactive terminal with `--live --require-new-tests`. Choose permission 3 after reviewing the task. The isolated Go worker is required. A successful check must include a named passing test from a new test file in the same package. Use `/checks` to see its name. This option checks execution. Read the assertions to judge coverage.

If the budget ends, inspect `/session`, `/history`, `/checks` and `/diff`. Use `/continue` in a live session to present the same task for fresh approval. The terminal retains the original goal and any steering. Starting a new task or opening a saved conversation alone never makes a provider request. Previous releases lack a saved task boundary. Send a new instruction in that case. Unknown charges block another request in that session.

## Why the design changed

The reference is [Pi at 5586a86](https://github.com/earendil-works/pi/tree/5586a86d29fe24354db4ec52afe99b649f467697). This is a Go implementation of selected behaviors. No Pi runtime or external planning service is required.

| Concern | Pi reference | Decision here | What exercises it |
| --- | --- | --- | --- |
| Loop | [Continue after tools](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/agent/src/agent-loop.ts#L254-L329) | Keep feedback separate from the request ceiling. A last response with tools can run. Only an actual full pass on the current snapshot can close a last tool batch successfully. | TestLastRequestCanVerify, TestUpstreamDecisions |
| Output cut off | [Discard all calls](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/agent/src/agent-loop.ts#L481-L512) | Never execute or persist partial arguments. Issue one short host diagnostic on a metered retry. The adapter may have no usable tool IDs. | TestLastTurnAfterTruncation, TestTruncationNeverExecutesPartialCalls |
| Context | [Keep recent exchanges](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/coding-agent/src/core/compaction/compaction.ts) | Measure actual JSON bytes. Pin the task and steering, then remove complete older exchanges. Shorten recent observations only when needed. Stop before sending if protected input cannot fit. No paid summary call. | TestActiveGoalSurvivesTruncation, TestPacketBoundariesAndGuidance |
| Tools | [Four default tools](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/coding-agent/src/core/tools/index.ts#L195-L201) | Group up to four calls. Run them sequentially. A failed change blocks dependent changes and checks in that response. Read-only inspections remain available. | TestGuardedCommandChain, TestShortReadAndCRLF |
| Commands | [Pi shell](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/coding-agent/src/core/tools/bash.ts) | Only listed operations work here. The host validates both parts of the format-and-check operation before changing anything. Project code executes in the isolated worker only. | TestReviewedGoFixture, TestGuardedCommandChain |
| Steering | [Turn boundaries](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/agent/src/agent-loop.ts#L295-L323) | Pending guidance can stop a proposed write before execution. Preserve it across a budget stop. Queued follow-ups require their own confirmation. | TestGuideAndResume, TestSteerAndStop |
| Output budget | [Provider options](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/ai/src/api/simple-options.ts#L25-L60) | Interactive tasks can lower the local ceiling with `--max-output 64..512`. The request cap stays at eight and the task deadline stays at five minutes. | TestLowerLimit, TestPacketBoundariesAndGuidance |
| Test evidence | Local requirement | Match the Go package, top-level test name, a new declaration and a passing event. Invalidate evidence on edits. A focused run or a build cannot replace a full suite. | TestNewRegressionProof, TestChecksProtectEvidence |

## Where to read the code

1. [Terminal](../../internal/picore/terminal.go) handles consent, follow-ups and cancellation.
2. [Task loop](../../internal/picore/loop.go) records a pending charge, requests a decision, persists each result and reports the last task status. The [adapter](../../internal/picore/provider.go) parses streamed or single responses.
3. [Context packing](../../internal/picore/context.go) works on an in-memory projection of [saved messages](../../internal/picore/session.go). The host recovery hint never starts a new task.
4. [Tool dispatch](../../internal/picore/tools.go), [commands](../../internal/picore/commands.go) and [checks](../../internal/picore/check.go) operate on the copy. [Evidence](../../internal/picore/regression.go) and [review](../../internal/picore/apply.go) are separate steps.

## Reproduce the offline checks

From `coding-go` run the small cases first.

```sh
go test -count=1 -run 'Test(LastRequestCanVerify|PacketBoundariesAndGuidance|ActiveGoalSurvivesTruncation)$' ./internal/picore
go test -count=1 -run 'Test(UpstreamDecisions|GuideAndResume|GuardedCommandChain|NewRegressionProof)$' -v ./internal/picore
go test -count=1 ./internal/picore
```

The scripted decisions cover a single read, a batch, recovery from failure, truncated arguments, steering, follow-up, errors, unknown tools, cancellation and a long task. Tests use fixed inputs. They cannot establish whether a live model will choose the right actions. The full Linux workflow separately checks the isolated runner, hard links, cancellation, races, the CLI and the rest of the project.

## Remaining differences

Pi supports a configurable system shell, parallel tool execution, model-assisted compaction, many providers and richer interactive sessions. This build keeps the existing limited command set, one worker, deterministic context reduction, one live provider and explicit review of selected files. A check status describes the actual tests. It does not certify the user's entire request.
