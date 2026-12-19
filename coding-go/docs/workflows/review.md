# Investigate selected Go files from a Git commit

[Go runtime](../../README.md) · [Local working tree explorer](explore.md) · [Built-in caption exercise](agent.md)

Ask a question about one committed version of a repository. Choose exactly which Go files the investigator may inspect. Use offline steps or separately approve a bounded session with DeepSeek. The program can search, read, ask one question and report findings. It cannot run a build, edit code or execute a command proposed by the model.

## Start with a small selection

Use a trusted local checkout with a real `.git` directory, a recent Git with `--no-lazy-fetch`, and a private state directory outside the checkout. The following Linux example assumes you have [built the CLI](../../README.md#build) and set `cli` to its absolute path. Run this from the Media Agent repository root.

```sh
repo="$PWD"
rev=$(git rev-parse HEAD)
mkdir -m 700 ../review-state
cd ../review-state
printf '%s' 'Why can a call be refused when some requests remain?' |
  "$cli" repo start "$repo" "$rev" cross coding-go/cmd/media-code-linux/budget.go coding-go/cmd/media-code-linux/gateway.go
```

Copy the returned `ID` and `Head`. `one` accepts evidence from a single file. `cross` requires at least two different files. Either mode can inspect several selected files. Starting, previewing and replaying a review never send model requests. The earlier `media-code review ID` still shows a local replacement.

On Windows, use `review.exe start ...`, `review.exe preview ID` and so on. Omit the word `repo`. The standalone executable is built by the [workflow](../../../.github/workflows/coding-go.yml) from the same review files. Use UTF-8 input. The separate `agent-public.exe` still runs the built-in caption exercise only.

## Check the sharing scope

```sh
"$cli" repo preview ID
```

The preview contains the full selected content, source paths, goal, any clarification, exact next JSON request, provider, limits and a public checksum called `Grant`. Inspect all of `PermittedSource` before approving. The first request includes a file inventory. Future requests can include code excerpts and search results from **any** selected file. The model receives no path to your local checkout. Search results alone cannot support a citation.

A task is bound to a random identity, the chosen SHA-1 commit, relative paths, normalized content and the question. The tool reads Git blobs directly. It ignores working tree edits, untracked files and links in the working tree. A committed symlink or submodule cannot be selected as a Go file. Create a new review for a different revision or selection. Old results describe the old commit.

Choose 1–32 ordinary Go paths relative to the repository root. Paths use a restricted ASCII alphabet. Files must be UTF-8. Each may contain up to 128 KiB and the selection may total up to 512 KiB. CRLF is normalized to LF. Hidden paths, common build and vendor folders and some credential patterns are refused. Pattern checks can miss secrets and can reject harmless text. Never approve a file you are not allowed to share.

Use a trusted local Git installation and configuration. This feature provides no sandbox for a hostile repository or another process controlling your state directory. Use a local filesystem that supports exclusive creation. Store state privately and outside version control. The files contain **plaintext snapshots**, questions, model tool arguments, results and usage. Your filesystem controls who can read them. The program does not store the API credential as a task field.

## Choose an offline or a live investigation

### Offline

Pass a JSON object on standard input. Replace `ID` and `HEAD` with the current task ID and head. Use the new head after every accepted event. An offline step permanently keeps this task offline.

```sh
printf '%s' '{"calls":[{"id":"a","name":"grep","arguments":{"query":"maxOutput"}},{"id":"b","name":"find_symbol","arguments":{"query":"Left"}}]}' |
  "$cli" repo step ID HEAD

printf '%s' '{"calls":[{"id":"c","name":"read_file","arguments":{"file":1,"start":28,"count":12}}]}' |
  "$cli" repo step ID HEAD
```

The inventory assigns numeric IDs in case-insensitive path order. `glob` matches base names, `grep` searches literal strings and `find_symbol` uses the Go parser to find exact declarations. All three accept a zero-based `offset` for the next page. Matches can include unrelated declarations. Use `read_file` for physical line ranges of 1–24 lines. `finish` takes `text` and up to six `evidence` entries such as `{"file":1,"line":32}`. Use `report_insufficient` with a short explanation in `text` when the selection cannot resolve the question.

### Optional paid run

Only use `run` after checking the sharing preview. Windows prompts for a hidden terminal credential. On Linux, `"$cli" repo run ID GRANT` reads a single key line through a private pipe from a trusted credential helper. Never put a key in command arguments, chat or a task file.

One approval covers the calls through completion, a stop or a question. Approval is tied to the task and current head. A copied directory or a newly created task is outside the protection of the original ledger. This allowance is per task and independent of earlier batch commands. Check [provider pricing](https://api-docs.deepseek.com/quick_start/pricing/) before using it.

| Limit | Value |
| --- | --- |
| Endpoint and model | `https://api.deepseek.com/chat/completions` and `deepseek-flash` |
| Model traffic | Up to 8 requests per task, 16 KiB JSON and 512 output tokens per request |
| Tools | Up to 3 serial read-only actions per turn, 18 total |
| Scan accounting | 8 MiB of charged searches and source reads across the task |
| Time | 20 seconds per exchange, 180 seconds per live invocation |
| Billing | No automatic retries. Missing or duplicate usage retains the reservation. No account-wide spending cap. |

The host checks the entire batch before adopting results. Terminal actions must be issued alone. A repeated read of covered lines is refused. Navigation can be dropped to fit the request limit. Reads are protected and an oversized batch can be refused even after local work was charged. The last request has no tools and asks for a structured report. Three turns without progress end the loop.

## Clarify, cancel and check the outcome

- `repo status ID` and `repo replay ID` reconstruct the state, request digests, tool results and accounting from the saved snapshot. Neither sends a request. Read `Result.Progress.Status` even when replay succeeds.
- `ask_user` stops the current run. Use `repo answer ID HEAD` with the answer on standard input. A live continuation requires a fresh preview and grant. Previous charges still count. There is one clarification per task.
- `repo cancel ID HEAD` records a stop. A request already dispatched can be billed. A competing cancellation blocks adoption of a late result. Inspect `pending` or `not-adopted` before making any further spending decision. A crash can leave an unfinished reservation or partial state. Keep the original records. There is no automatic paid restart.
- `finish` checks physical line provenance. Inspect the reasoning separately. `BehaviorVerified` stays false. `report_insufficient` records missing evidence. An exhausted or stalled live run without a report returns an error.

The report includes the exact cited lines in `CitationExcerpts`. A simple `DeclarationOnly` flag highlights function headers ending in an opening brace for human review. It cannot determine whether a citation supports a claim.

In one live trial on four public files, the model used 8 requests and 13 accepted read-only actions. Two batches were rejected. It identified several independent budget checks, but some citations pointed only to function declarations. The follow-up protocol makes the 24-line limit explicit, tracks successful searches and identifies the invalid or repeated call in a rejected batch. These changes were tested offline. Earlier snapshots are replay-only. This single case does not measure general accuracy or cost savings.

Replay checks consistency of available records. It cannot detect a full rollback to an earlier valid directory or provide cryptographic proof of provider authorship.

## How we check this

[CLI tests](../../checks/check_review.py) use scripted steps on small fixtures and the repository itself. [Session tests](../../cmd/media-code-linux/review_session_test.go) drive the actual transport parser with simulated HTTP. [Limit tests](../../cmd/media-code-linux/review_limits_test.go) cover competing starts, large observations and cancellation. These checks measure host behavior. Live model quality must be measured separately.
