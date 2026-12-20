# Larger projects and a second review

[Terminal guide](terminal.md) · [Task review and regression replay](task-review.md)

## Try it offline

Start in a trusted project. Keep the private session directory outside it.

```sh
media-code --indexed --offline
```

Run `/scope`, then `/grep Parse`, then `/read` with a path shown by the search. Inspect the exclusions before turning on live mode. A matching index proves the identity of the visible text only. Hidden files, filtered directories, binary inputs and oversized files may matter to a build. A Go embed, for example, can depend on a missing template.

The default copy is still appropriate for small projects. With `--indexed` the terminal reads files one at a time, keeps names and SHA-256 digests, and loads text on demand. The session stores the baseline identity, root module and instructions when present, touched originals, staged edits and conversation history. Text read by a model can appear in that history. A live request can still disclose project data. Check the scope first.

* The index permits 80,000 directory entries, 24,000 visible files and 128 MiB of visible text. A file over 2 MiB is skipped. Indexed text over 256 KiB is read-only. The ordinary edit limits still apply to the staged copy.
* Use the same mode to resume. External changes to indexed text stop resume, verification or application. Preserve the old session and inspect the changes. Start a fresh session against the new baseline if needed.
* The existing local worker still requires a complete small copy. A larger index does not expand the native runner. Check scope and dependencies before choosing a separate worker.
* Review with `/diff` or `/select`. Run `/test` on the intended selection. Applying a change updates the baseline. A pinned remote profile needs a matching new baseline for subsequent checks. Preview rollback before confirming it.

## Ask for a second opinion

Add `--independent-review` to a live project task with test permission. After the full check passes and all diff pages have been delivered, the same provider receives a separate request with the user task, check summary and proposed changes. The request has no tools or prior assistant discussion. It uses the normal output setting. Leave room in the task allowance for the review and a final answer. The input for this review is capped at 96 KiB.

The feedback belongs to one tested draft. It cannot authorize a write or replace review of a later revision. Check compatibility claims by compiling a real caller. A model can miss defects even with a fresh context.

## Optional SSH worker contract

An operator must provision a trusted worker and a private profile outside the project. The terminal does not provision a machine. Follow the [SSH profile instructions](task-review.md) with `Delta` set to true and `CompareFuzzSeeds` false. Use `--indexed --ssh-runner /absolute/path/to/profile.json`. Never run untrusted code with a privileged account.

1. Pin `Project` to the absolute local directory and `Base` to the index ID from `/scope`. Preload the exact visible project text on the worker. Hash each file's UTF-8 bytes with SHA-256, encode lowercase hex and map slash-separated names to those strings. The ID is the SHA-256 hex of that map encoded with Go's `json.Marshal`.
2. Verify the pinned worker script and baseline before running the requested check. The client sends JSON with `base`, `changes`, `op`, `target` and `focus`. Changes contain complete edited or new files only. Validate every path, protect tests and module inputs, and reconstruct a fresh private copy. Never execute a shell command supplied by the model.
3. Start stdout with `verified <sha256-of-raw-request>\n` and follow with ordinary Go check output. This binds the report to the request. It cannot prove that a dishonest worker ran the check. Use exit 0 for success, 1 for a check failure and a distinct code for infrastructure failure.
4. Clients sharing a session home wait up to 75 seconds for the same SSH host and port. The worker still needs its own lock for other clients. Transport failure, a bad receipt or an unavailable worker pauses the task. Inspect the worker and use `/continue` when ready. The client does not silently repeat a paid turn.

## Why these choices and how we checked them

Pi's [read tool](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/read.ts) and [grep tool](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/grep.ts) show how to return focused results. The digest index, staged delivery, remote protocol and optional review are local design choices.

* Automated tests cover an index larger than the ordinary snapshot, external drift, protected inputs, partial sessions, receipt mismatch, worker contention and stopping paid work when checks are unavailable. On Windows the host waits for the job tree to exit and retries transient removal failures only for the job directory it created.
* A repair exercise on [pflag v1.0.10](https://github.com/spf13/pflag/tree/v1.0.10) reproduced stale delimiter state, added a test and matched a failing replay to a passing candidate. The first optional review hit a local output limit. The task finished after continuation with standard review. The separate limit has been removed.
* An option for tables in [Goldmark v1.7.8](https://github.com/yuin/goldmark/tree/v1.7.8) passed the package tests. Separate feedback identified an exported struct change. A downstream caller using a positional literal compiled against the original and failed against the candidate. We count this as a compatibility failure. We repeated checks, apply, reopen and rollback on disposable copies of both candidates.
* The [Hugo v0.145.0](https://github.com/gohugoio/hugo/tree/v0.145.0) exercise measured indexing and search only. All 857 Go files were visible but five resource directories were excluded. Large-project build and delivery remain unverified.

These are individual development checks. They do not establish a general success rate.
