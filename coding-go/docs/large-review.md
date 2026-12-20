# Reviewing changes in large files

[Terminal guide](terminal.md) · [Indexed projects](indexed.md)

A small import and a new function can be thousands of lines apart. In 0.8.0-rc.3, adding different numbers of lines at those two locations could include all the unchanged code between them twice. This used up review requests and could exceed the separate review's input limit.

## What changed in 0.8.0-rc.4

The terminal now splits a file at unchanged lines that occur exactly once on each side. It finds an ordered sequence of those matches using the patience diff technique. Within each gap it removes matching ends and reports the actual changes. Repeated lines can still make a patch longer than necessary. Each hunk refers to the original line number. Quoted strings preserve carriage returns and trailing line breaks.

This implementation keeps the existing display and page size. The anchor index is limited to 65,536 combined lines after trimming equal ends. Larger gaps use the original comparison without the extra index. No permissions, model settings, test requirements or review limits change.

## How to check it

Run `go test -run 'Test(DistantInsertions|ReviewReconstruction|NoRepeatedGapInReview)' ./internal/picore` from the Go module. The tests reconstruct edited text from the original and the reported additions and removals. They cover shifted lines, repeated lines, Unicode, quoting, blank lines, the index limit and final newlines.

During an exercise on [esbuild v0.24.2](https://github.com/evanw/esbuild/tree/v0.24.2), the same six changed files took 187,245 bytes and 59 pages before the fix, then 14,685 bytes and five pages after it. This is a single patch measurement. Results depend on line structure. The first live task passed its Go tests but exhausted its 32 requests before finishing review. A continuation must recheck the copy and obtain a new acknowledgement.

The exercise used a separate operator-provisioned Linux worker. The model saw 311 files. The runner reconstructed the full 336-file upstream module plus its pinned vendored dependency, including two original test files excluded from model access. This setup is specific to the validation. Ordinary indexed mode still blocks Go delivery when required inputs are missing.
