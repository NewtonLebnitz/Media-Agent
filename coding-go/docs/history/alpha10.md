# Working on a small Go project

Historical design notes. See the [current command guide](../pi-commands.md) for supported commands.

## Decisions in alpha.10

The baseline is Pi commit [7eb1b9f](https://github.com/earendil-works/pi/tree/7eb1b9f8f5d25d458a2e1bedb8bebd1e0dc6d81f). This release keeps the existing four tools. It does not introduce a second planner, a new model, or a background server.

| Observation | Decision | How to check it |
| --- | --- | --- |
| Pi's [loop](https://github.com/earendil-works/pi/blob/7eb1b9f8f5d25d458a2e1bedb8bebd1e0dc6d81f/packages/agent/src/agent-loop.ts#L268-L305) returns tool results to the model before the next decision. | Keep one model loop for ordinary work. Use a normal terminal task on a copy of a real package. No answer script belongs in a live run. | Inspect the saved tool order, final files and test fingerprint. Run independent checks on the resulting files. |
| Pi exposes [read, edit, write and bash](https://github.com/earendil-works/pi/blob/7eb1b9f8f5d25d458a2e1bedb8bebd1e0dc6d81f/packages/coding-agent/src/core/tools/index.ts#L193-L220). | Keep that interface. Limit commands to known operations. New package paths and exact test names become separate arguments. No arbitrary shell text is evaluated. | Reject traversal, flags, operators and regular expressions. Put TestA next to failing TestAB. Only TestA should run when requested. |
| Command feedback has a limited context budget. Pi provides a [bash tool](https://github.com/earendil-works/pi/blob/7eb1b9f8f5d25d458a2e1bedb8bebd1e0dc6d81f/packages/coding-agent/src/core/tools/bash.ts). | Retain the first failing test's recent output and the end of long logs. Return the working copy status separately from the patch. | Put multi-byte text before and after an actual failure. Confirm its details survive. |
| A focused pass can miss another package. Formatting can change the tested bytes. | Require a full pass on the final selection in test mode. Format only changed Go files inside the copy. | Check that an earlier pass, an empty match, a selected subset or a format after testing cannot be reported as a fresh full pass. |
| A fresh Windows worker used to recompile the same standard library code for each task. | Allow an explicit one-time cache export. Never run project code before exporting. Verify a private copy of the archive against a separately pinned digest on import. Run the boundary probe again on every worker startup. | Compare cold runs of the same exercise. Check that a wrong hash stops before any project command. Measure worker startup separately from actual tests. |

## First live package check

The task used only the public go.mod and internal/repository/scope.go from 94380af in the ordinary terminal. It asked for a directory query and regression tests. The model produced a working method but did not add a test or verify the final copy within eight requests. Its only full check ran before the change and found no tests. The host correctly blocked application. A separate test compared directory membership for 256 subsets and ten directory names. All 2,560 comparisons passed on the unmodified candidate.

We changed the prompt to make the last tool turn explicit, give actionable feedback on compound commands and discourage oversized test writes. The final response after truncation no longer asks for a disabled tool. Plain-text tool markup is rejected and never executed. Regression tests cover these changes offline. A second live task has not been run. The proposed method is an evaluation artifact and is not part of the repository API.

## What stays private

Windows keeps the credential and handles provider calls. A worker gets the selected text snapshot and an operation with validated arguments. A test receives read-only source, a private copy of the probe cache, and no network access. The worker never writes back a project cache. Existing memory checks and one-worker limits remain in place. No system-wide WSL settings are changed.

The optional cache must be created on a trusted machine from the pinned kit. A digest stored alongside a file by an untrusted source provides no assurance. Store the expected hash separately. A warm compiler cache does not remove the cost of booting a stopped VM. Use trusted projects only.

## Test in stages

1. Run `go test -count=1 -run 'TestFocusedGoGrammar|TestCopyNavigationAndFormatting|TestKeepFirstFailure' ./internal/picore` from coding-go.
2. Follow [the Linux CI checks](../../../.github/workflows/coding-go.yml) for isolated execution, full tests, fuzzing, selected race checks and CLI verification. These jobs use no provider credentials.
3. On Windows, compare the offline rehearsal with and without the optional cache. Test cancellation and restore a reviewed selection in a disposable project.
4. Keep paid model checks separate. Export only the agreed public files. Give the model a user-facing requirement and check its result independently. A failed live run is evidence even if offline checks pass.
