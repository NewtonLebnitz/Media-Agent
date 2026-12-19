# Investigate a small Go problem

There are two separate paths. A local investigation can examine Go files that you select. It cannot contact a provider. A public trial can contact DeepSeek. It has two fixed examples compiled into the program and cannot send your workspace files.

| Command | Inputs | What it can do |
| --- | --- | --- |
| `investigate` and `act` | A local question and up to eight explicit Go files | Rehearse actions, inspect results and record a finding |
| `trial [BATCH]` and `preview` | Two built-in files and a fixed question | Prepare the next public request without sending it |
| `send` | A trial ID, head, reviewed approval value and a private pipe | Send one request to DeepSeek, validate one action and save the result |
| Standalone sample probe | The same two built-in files | Run up to four model turns after explicit approval |

These are read-only investigations. They write local history, never a code candidate. The separate editing commands described in the [runtime guide](../../README.md) still require approval.

## 1. Inspect a file without a model

Build the CLI and set `cli` to its absolute path. Run the following in a fresh, trusted directory. Keep `.runtime/` private. Use a new workspace for this alpha. Earlier releases cannot interpret investigation events.

```sh
"$cli" init
printf '%s\n' 'package example' 'func End(ms int) int { return ms / 1000 * 1000 }' > clock.go
echo 'Why might a subtitle end early?' | "$cli" investigate clock.go
```

Copy `Task.ID` once. After **each** action, use the updated `Task.Head` from the same task. Replace ID and HEAD below with those values.

```sh
echo '{"query":"End"}' | "$cli" act ID HEAD find_symbol
"$cli" review ID
echo '{"file":1,"start":1,"count":2}' | "$cli" act ID HEAD read_file
"$cli" review ID
echo '{"text":"Is the deadline in milliseconds?"}' | "$cli" act ID HEAD ask_user
echo 'Yes, preserve every millisecond.' | "$cli" reply ID HEAD
echo '{"file":1,"line":2,"text":"Check 1999 ms. The expression returns 1000 ms."}' | "$cli" act ID HEAD finish
"$cli" review ID
```

You choose the tools in this rehearsal. The CLI checks each choice and records the answer. `status` hides conversation text and excerpts. `review` shows the local transcript and rebuilds observations only from matching inputs. The database stores questions, searches, answers and findings in plain text. Do not put secrets in them.

| Tool | Arguments | Result |
| --- | --- | --- |
| `list_files` | `{}` | File numbers and line counts in input order |
| `search_text` | `{"query":"End"}` | Up to 24 case-sensitive literal matches by file and line, including comments |
| `find_symbol` | `{"query":"End"}` | Physical positions of matching top-level declarations and methods |
| `read_file` | `{"file":1,"start":2,"count":1}` | Up to 24 lines, at most 4096 bytes of JSON |
| `ask_user` | `{"text":"Which time unit?"}` | A question that stops the investigation until a reply |
| `finish` | `{"file":1,"line":2,"text":"Check the units."}` | A finding that cites a line previously read |

The runtime checks the cited location. It cannot prove the explanation is true. Local investigations allow 12 turns and 30 tool units. Searching costs one unit per input. Each other tool costs one. Identical actions are refused. A tool failure after reservation can leave a pending request.

## 2. Preview a public model request

The [two embedded files](../../cmd/media-code-linux/research_core.go) separate a subtitle visibility check from a deadline calculation. The model has to read both before reporting a finding. It may also ask for clarification.

```sh
"$cli" trial
"$cli" preview ID HEAD
```

The preview contains the exact JSON body as a string, its SHA-256 digest, the provider endpoint, the size and the remaining call count. A preview does not send anything. Inspect it before each call.

The example above is preview only. To enable one or more requests, [open a batch](budget.md) and start a separate task with `trial BATCH`. Use the new task ID and head to preview it. For this investigation, `send ID HEAD APPROVAL` needs the `Approval` value from that preview. The body digest alone will fail. Pipe the key from a trusted secret manager to standard input. Direct terminal input and regular key files are refused. Never paste a key into a command, prompt, chat or log. Use a restricted, separate API key. A model call may cost money. Each further turn requires a new preview, current head and approval. Public replies to a clarification must be exactly `Use milliseconds.` or `Assume a half-open interval.` Stop if neither fits.

The [DeepSeek adapter](../../cmd/media-code-linux/deepseek.go) uses [Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/) with `deepseek-flash`, non-thinking mode, no streaming and one client tool action per accepted investigation reply. After the two files have been read in full, the host sends a [JSON report request](https://api-docs.deepseek.com/guides/json_mode/) with no tools. It validates the file number, line and text before recording a finding. The request limit is 16 KiB, the output limit is 512 tokens and the response limit is 48 KiB. The program does not use an environment proxy, follow redirects or automatically retry requests. It only exposes the six tools above. It does not enable hosted web tools.

**Each trial has four request slots.** A shared batch can stop the trial earlier. Starting another trial in that batch does not replenish its budget. There is no account-wide spending cap. Review [current pricing](https://api-docs.deepseek.com/quick_start/pricing/) and provider terms before sending. Task totals describe accepted replies. The batch also records metered rejections. Missing or rejected responses can still cost money.

After a timeout or interruption, inspect `status ID`. A pending request is unresolved. Use `discard ID HEAD` only after checking what happened. This abandons the request, keeps its slot spent and clears a pause. It never sends another request. Cancellation cannot retract a request already in flight.

## 3. Optional portable trial

This small probe uses an independent receipt and limit. It cannot spend or enforce a Linux batch. Every send requires an explicit independent batch in a separate directory. The program refuses sends when the current directory contains the managed workspace marker. Run these commands from `coding-go` with Go 1.26 or later. Its [separate module](../../cmd/media-code-linux/probe.mod) adds terminal support only to the probe.

```sh
cd cmd/media-code-linux
files="sample_probe.go research_core.go research_tools.go deepseek.go budget.go"
go test -modfile=probe.mod -mod=readonly $files sample_probe_test.go
mkdir -p .runtime
go build -modfile=probe.mod -mod=readonly -o .runtime/public-probe $files
.runtime/public-probe --preview
```

Use an absolute path to the resulting executable when you switch to a fresh trusted working directory. Review the sample and the first request with `--preview`. The optional `--standalone-batch --approve-public-sample` switch approves the whole bounded trial, including later model-selected observations of the embedded sample. It prompts for a key in an interactive terminal with echo disabled. Closing the terminal can leave an unresolved request. Each request is recorded and synced in `public-trial.jsonl` before dispatch. A pre-existing receipt blocks another run in that directory. Keep the receipt for inspection.

The probe stops on a question, final finding, invalid action, failed request or budget limit. It cannot accept free-form replies. There is one limited recovery path. If a legacy receipt contains exactly the first request reservation and no result, `--standalone-batch --continue-public-sample` checks that reservation and starts with one public excerpt already in context. It consumes at most the three remaining slots and writes a separate exclusive `public-continuation.jsonl`. Never assume the missing response was free. An HTTP or protocol failure records a fixed category, status code when available and validated usage if known. No provider error body is saved. The full Linux CLI supports step-by-step review and persistence.

### One remaining report after a rejected legacy response

A previous probe could still offer tools after both files were fully read. A provider could reply with more than one call, which the host refused. If a continuation recorded exactly that failure on turn three after a full read of the second file, use `--preview-report`. The preview is offline. It checks both receipts and regenerates the two public excerpts. It includes no provider error body, response ID, local path or previous transcript file.

Only after reviewing the body, `--standalone-batch --finish-public-sample SHA256` permits the one remaining request. Use the digest from that preview. The probe writes a separate exclusive `public-report.jsonl` and cannot send another request for that report. A missing, changed or unrelated receipt blocks this path. A partial result, a tool call or malformed JSON cannot become a report.

## What the tests establish

CI uses injected transports and synthetic data. It never receives model credentials. It checks isolation, file changes, physical line numbers, evidence bounds, malformed responses, cancellation, stale approvals, duplicate replies, usage totals, ambiguous outcomes and executable behavior. A successful test run establishes protocol behavior only. Model quality on unfamiliar repositories needs a separate evaluation.
