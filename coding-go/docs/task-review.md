# Reviewing and testing a second change

[Back to the terminal guide](terminal.md)

## What changed in 0.8.0-rc.2

The [Pi loop](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/agent/src/agent-loop.ts#L172-L327) passes tool results back to the model for another decision. We use that pattern. The request ceiling, review receipt, task snapshot and SSH profile are project choices.

* A successful full check sends up to eight consecutive 3,200-byte diff pages to the model in one tool result. Longer diffs still require another batch. A selection, a gap or an old snapshot cannot finish review. Only a later model response can acknowledge the snapshot. Read the patch yourself before applying it.
* With `--require-regression`, the second task starts with the first task's staged work. Only the difference from the original copy and a digest are needed to reconstruct that starting point. A continuation keeps the same baseline. If the baseline no longer matches, inspect the external changes and start a new task.
* The host puts the final tests on the task's starting code. It runs one exact test, a package for several tests, or the module for several packages. It matches top-level package and test names across a failing replay and a passing candidate. At least one new match is required. Each new test observed failing on the unchanged implementation must still match. Passing controls do not count. Multiple failing packages, an incomplete stream or a build error cannot establish a match. The record lists matches in `Replay.Matches`. Assertions and business intent still need independent checks.
* No task changes files in the original project until the user reviews and applies a selection.

## Optional SSH checks

Use this only for trusted projects and an operator-managed Linux worker. Without `--ssh-runner`, the local runner is unchanged. With it, every authorized test or build can send **all visible files** in the working copy to the specified worker, including uncommitted changes. Model history, account credentials and session files are outside this protocol. Check the files first. A server administrator can inspect submitted code or falsify results.

1. Run `media-code --offline --cwd PROJECT --mode json /scope`. Read the inventory, absolute project path and base fingerprint.
2. Prepare a trusted worker as described below. Store a JSON profile at an absolute path outside the project. Replace every example value. Use an existing SSH public key and a verified known-hosts entry.
3. Start `media-code --offline --cwd PROJECT --ssh-runner PROFILE` and run `/test` before live use. Supply the profile explicitly again on later launches. Update the base fingerprint after an application or external change only after inspecting the new scope.

```json
{
  "Project": "/home/user/example",
  "Base": "replace with 64 lowercase hexadecimal digits from /scope",
  "Host": "worker.example.org",
  "User": "review",
  "Port": 22,
  "Directory": "/srv/review",
  "Python": "/usr/bin/python3",
  "Digest": "replace with the SHA-256 of review.py",
  "CompareFuzzSeeds": false
}
```

The CLI uses system OpenSSH in batch mode without SSH config or agent forwarding. It checks the exact project and source pin, restricts host and path syntax and checks the worker digest before executing Python with `-IBS` under a 120-second timeout. No automatic fallback to local execution occurs. The remote command is fixed. A host-specific worker, Python environment, Go SDK and isolation policy are **not bundled**.

The worker reads a single UTF-8 JSON document from standard input. For example, `{"files":{"go.mod":"module example.org/m\n","x.go":"package m\n"},"op":"test","target":"./...","focus":"-"}`. Validate relative paths, size, package target and optional exact test name again. Never interpolate these values into a shell. Use a fresh read-only tree, an unprivileged process, resource limits, disabled network and clean temporary storage. Support `test` with uncached Go JSON events and `build` with a disposable output path. Return 0 for success, 1 for a failed check and a separate code for infrastructure failures. Keep stdout within 4 MiB and diagnostics within 256 KiB. A successful test requires complete events. An error on stderr cannot prove a regression. SSH transport alone provides no isolation from the submitted code.

By default, skipped tests block verification. Set `CompareFuzzSeeds` only after inspecting the original fuzz harness. This runs the pinned original suite to obtain its passing names and skipped Go fuzz seeds. A candidate must retain every original pass and precisely the same skipped seed names. Ordinary skipped tests still block verification. The terminal reports these skips separately. The special comparison covers the full suite and an equivalent root-only package check. Focused checks remain strict. This executes seed inputs only, without a fuzzing campaign.

## Reproduce the offline checks

From `coding-go`, run `go test -count=1 -run 'Test(ReviewBatchBudget|BoundedReviewBatch|TaskScopedReplay|ReplayRetainsOriginalFailures|SSHProfileAndEvidence|SeedComparison|ConfirmedRollback)' ./internal/picore`. These tests use simulated responses and a disposable filesystem. They require neither a key nor a remote worker.

The live exercise used [timefmt-go at 013f4b9](https://github.com/itchyny/timefmt-go/tree/013f4b9ebf33b2a4dba5b97fc3e720c8abd8c88c). The two tasks added millisecond and nanosecond directives in the same session. The model used 16 and 7 requests. It received 3 and 6 diff pages and acknowledged both snapshots. The original returned 841 passing test and subtest events, followed by 863 and 888. All three runs reported the same 126 skipped fuzz seeds. Separate checks against public functions failed before each change and passed afterwards. This is a two-task observation on a small Go library. It does not estimate success on arbitrary projects.
