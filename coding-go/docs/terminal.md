# Coding terminal · 0.8.0-rc.5

[Prepare a Go module and verify a worker](prepare.md)

[Reviewing changes in large files](large-review.md)

[Indexed workspaces and independent review](indexed.md)

[Attachments, local packages, launch options, SDK extensions and remaining Pi gaps](pi-compatibility.md)

Start in a small, trusted project. Use `/hotkeys` for input controls and `/trust` for Markdown resources. Ask questions, inspect files and change a separate working copy. Review the exact files you want to keep. Only a command you type in the interactive terminal can write those changes back.

[Commands, project resources and SDK](pi-commands.md) · [Core loop decisions](pi-stage-one.md)

## Work in the terminal

The interactive view keeps your draft and model status visible during replies. Page Up and Page Down scroll the conversation. Ctrl+O expands or folds tool results. Ctrl+J adds a line. Escape cancels. Use [the keyboard guide](pi-commands.md#terminal-display-and-input) for editing, limits and fallback modes. Start with `media-code --plain` to keep the older scrolling interface.

## Try it offline

Build from `coding-go` with Go 1.25 or later. Put the executable outside the project you plan to edit. The standalone terminal needs neither SQLite nor a C compiler. The Windows example uses PowerShell.

```powershell
go build -o ..\media-code.exe ./cmd/media-code
..\media-code.exe --demo
```

On Linux use `go build -o ../media-code ./cmd/media-code` and `../media-code --demo`. The demo creates temporary sample files, runs a scripted tool sequence, reloads the changes and verifies that the original stayed intact. It never calls a model.

For a hands-on example, make an empty folder next to the executable and start the terminal inside it.

```powershell
Set-Location ..
New-Item -ItemType Directory -Path practice
Set-Location practice
..\media-code.exe
```

Type one line at a time.

```text
/write README.md :: Duration is 1 second.
/read README.md
/edit README.md :: 1 second :: 1.750 seconds
/write notes.txt :: Keep milliseconds.
/bash grep milliseconds
/diff
/select 1
/apply
/diff
/quit
```

Check the numbered paths before applying. In this example only README.md goes to disk. The note stays in your session. Run `..\media-code.exe -c` to pick up where you left off. In the full Linux executable, `chat` starts the same terminal.

## Ask a model

Run `media-code --live` from the target directory. Choose `/login deepseek` for a temporary key or `/login deepseek save` on Windows to store a new encrypted project key. Enter the key only at the hidden prompt. See [account, sharing and import controls](pi-commands.md). Never paste a key in a chat, command argument or plain text file. Check `/scope` and `/history` before granting access. Try “Find where the duration loses milliseconds. Explain what happens before making any edits.”

Each new interactive task asks once. Programmatic mode requires an explicit process allowance for one paid task. Type **1** for reading and searching, **2** to also edit the copy or **3** to also allow Go checks. On Windows this grants native execution with your user permissions. Permission ends with that task. Press Esc to decline. The model has no direct apply, install, delete or push tool. Native test code can still perform actions outside the copy.

- A live task can send the prompt, file names, requested text, previous messages and tool output to `api.deepseek.com`. The default is `deepseek-flash`. Use `/model` to inspect the selected model before approving. Inspect what you share. Prior history can include text from earlier versions of files.
- Interactive tasks allow 32 model requests by default. Change the allowance with `--requests N`. Each request has a ten-minute deadline. Press Esc to stop earlier. A new task gets a new allowance.
- The default reasoning level is high. Use `--thinking off`, `low`, `high` or `max`. Output is bounded by available context and a ceiling of 384,000 tokens including reasoning. Use `--max-output 4096` for a smaller cap. Large tasks can cost more. These controls do not guarantee a price.
- Long sessions can use one metered, tool-free request to summarize older history. The host keeps the current instructions, recent results and the original transcript. Check `/session` to see whether this happened.
- Interrupted streams never execute partial calls. Unknown usage blocks further live requests in that session. Check `/session` and your provider account before starting another one.
- `-p "/files"` runs one offline command. `--live -p "Explain this project"` is a single read-only question. It still requires a terminal and consent. Neither replaces the latest interactive session.

## Save a key on Windows

Optional. From `coding-go`, use the [PowerShell helper](../scripts/save-deepseek-key.ps1) once with an absolute path in an existing private directory outside the checkout. It asks for hidden input, encrypts the key using Windows DPAPI for the current user and refuses to overwrite a file. Other processes running as that user may also decrypt it. Protect the account and keep the file private.

```powershell
.\scripts\save-deepseek-key.ps1 -KeyFile $privateKeyPath
.\media-code.exe --live --key-file $privateKeyPath
```

The variable holds a path only. The interactive terminal still asks for task permission. Omitting the path keeps the one-session prompt. For rotation, save a new file, switch the path and revoke the old key at the provider.

## Run one small coding trial

Preview the entire [embedded source](../internal/picore/trial.go) and question without a network call. Pick `explain`, `repair` or `feature`. These tasks start from independent copies of the same caption project.

```powershell
.\media-code.exe --trial explain
```

The following Windows command **starts a billable task immediately**. The explicit flags authorize this one fixed public exercise. Choose a private output location for `$runDirectory`. Each task reserves a new directory and refuses to reuse it.

```powershell
.\media-code.exe --trial explain --live --requests 4 --key-file $privateKeyPath --home $runDirectory
```

The live trial uses the normal model loop, prompt and tools. It never loads your checkout or old conversations. The explain, repair and feature exercises cannot run a process or apply changes. A private session record keeps the proposed files and tool history. The receipt records request sizes, elapsed times, token counts and changed paths. Completion only means a final answer arrived. Inspect the result and verify code in isolation before using it.

Streaming is the interactive default. Use `--stream=false` for complete JSON replies. A truncated answer with known usage can trigger one smaller request within the allowance. Calls in the truncated answer never run. The fixed `--trial` commands retain the original eight-request, 16 KiB, 512-token profile with reasoning disabled.

## Test, fix and test again

Start the interactive terminal on a trusted Go project. Ask for a repair and choose **3**. The model can run the existing test suite, see failures, change implementation files and run the suite again. Existing Go tests, go.mod and go.sum are protected. New Go tests are allowed in a regular session. Run `/checks` to see the checked snapshots, results, exit codes and times. Only a successful `go test ./...` on the exact selected files satisfies the application gate in this mode. A build, a package-only check, skipped tests and an earlier pass do not qualify.

The current working copy is a text snapshot. Start with small, self-contained projects. A missing compiler, unsupported dependency, low memory or unavailable runner can leave a task unverified. Escape stops active work. Use `/diff`, `/select` and `/test` to review a different combination. The terminal applies selected changes only after explicit review. Native tests can have independent side effects.

### Optional offline Go dependencies

The Linux worker runs without a network. On Windows only Go dependency resolution is offline. Leave `MEDIA_CODE_GO_DOWNLOADS` unset to use the original standard-library-only environment. For a trusted project with existing Go dependencies, set it for this process to the absolute path of a **dedicated, reviewed** Go download directory. The layout is the one under `GOMODCACHE/cache/download`. Use a separate copy containing only dependencies that project code may read. Do not point it at a shared cache with private modules.

For example, a module named `example.org/lib` at version `v1.2.3` needs `example.org/lib/@v/v1.2.3.mod` and `example.org/lib/@v/v1.2.3.zip` below that directory. Both checksums must be present in the project's root `go.sum`. No extra packages are installed by the terminal.

1. The host selects pinned pairs from the working snapshot, rejects links in the selected paths and creates fresh version metadata. Linux mounts the staged bundle read-only. On Windows the runner uses a temporary copy.
2. Inside the worker, Go reads a local file proxy and checks the modules against the project's checksums. Its progress message can say `downloading` for a local file read.
3. Try `/bash go test ./internal/picore -run TestCopyNavigationAndFormatting` in a copy of this repository's `coding-go` module. Verify the named test in the result. A focused pass does not authorize applying changes.

This initial path supports simple lowercase module paths and ordinary canonical versions. It stages at most 128 archive pins and 24 MiB of module files. Missing pairs can be irrelevant to a focused test. A required import without a usable pair will fail offline. No automatic network fallback, workspace replacement discovery, vendor mode or cgo support is provided. The Linux workflow commands still need SQLite and cgo for a full build. Protect source selection separately from dependency selection.

### Windows native Go checks

Build the current source and use a trusted Windows Go SDK. There is no WSL startup. Older release binaries keep their original behavior. The terminal does not install Go or look up an executable from the project. In a PowerShell session dedicated to **one trusted project**, set the full path to your SDK's `go.exe`. For example, if the SDK is installed in the standard location, run the following.

```powershell
$env:MEDIA_CODE_NATIVE_GO = 'C:\Program Files\Go\bin\go.exe'
.\media-code.exe --cwd 'C:\work\trusted-project' --home 'C:\private\agent'
```

Omit this variable to disable native execution. Test permission is still required. A previous Linux kit cannot enable native checks. To disable this option again, close that PowerShell session or clear the process variable.

**Only use this mode for code you trust, including changes proposed by a model.** Go tests, dependencies and initialization functions run with your Windows account's permissions. They can access local files, services and the network. A working copy and process limits do not provide security isolation. For unfamiliar projects, use reading and copy edits only. Review the changes before executing anything.

- Each check stages a fresh snapshot outside the source directory. The terminal checks that the snapshot still matches after the command. This does not detect or prevent writes elsewhere.
- The runner calls the configured executable directly. It supplies a small environment, excludes caller credentials and uses one Go scheduler thread. Automatic dependency downloads, toolchain switching, cgo, workspace files and VCS stamping are disabled. The compiler uses a build cache in the project's private state directory. Test result caching is disabled.
- A Windows job object limits the process tree to 12 processes and 512 MiB of committed memory. A check has a 180-second deadline, a 30-second Go test timeout per package and a 256 KiB output limit. Cancellation and shutdown stop the job. A missing job facility leaves the check unverified.
- Windows checks require at least 922 MiB of available RAM and 1,712 MiB of commit headroom. A short wait tolerates temporary drops. Below 410 or 1,200 MiB respectively, the terminal stops the job. These are local guardrails and cannot guarantee system stability.
- The results apply to Windows with cgo disabled. A successful Windows run cannot verify Linux-only packages. The old `--prepare-cache` command is retired.

### Navigate and test

These are terminal commands. They operate on the current copy. Replace paths and test names with your own.

```text
/bash ls internal
/bash find . -name *_test.go
/bash git status
/bash git diff
/bash gofmt -w internal/example/time.go
/bash go test ./internal/example -run TestDuration
/bash go test ./internal/...
/bash go build ./internal/example
/test
/checks
```

Status compares the copy with its session base. It shows added and modified paths. It does not inspect Git staging or history. Formatting is limited to changed Go files and requires edit and command permission for a model. It invalidates a prior pass. After creating a file, the model can edit the exact bytes it just supplied. An intervening change invalidates that knowledge. Read again after an edit or a formatting change.

Focused tests match one exact top-level test name. When a filter matches nothing, the host can suggest up to six declarations from the requested packages. These are leads only. Run the package once to check several related tests. Use a simple relative Go package path, optionally ending in /... . Only the full test command can authorize a tested selection. The model cannot apply changes.

### What the test result covers

The runner checks the filtered copy. A green command can miss tests. For example, a Go test fixture with literal terminal escape bytes fails the text filter. The host counts the omitted file without sending its name or contents to the model or runner. It cannot know how many test cases that file would run.

- `full suite passed` means the current copy passed `go test ./...` with no known Go omissions. It covers the active platform, build configuration and selected module. It cannot establish coverage of external data, nested modules, other platforms or the entire repository.
- `snapshot only` means the visible suite passed but the inventory was incomplete. The diff and any observed regression remain available for review. The terminal blocks applying a tested selection or a Go edit. A failed test or unresolved build still takes priority.
- For JSON clients, check `agent_end.verification.Status` and `Omissions` (when present). The counts are `TestFiles`, `Sources` and `UnknownDirs`. A zero command exit or `check_passed` alone describes only the runner. The host counts skipped Go source, module metadata, assembly, object inputs, and potentially relevant directories or links that it could not inspect. It ignores names beginning with a dot or underscore for this inventory. A directory count is a warning, not a count of packages.
- Review the candidate separately against a complete trusted checkout. Keep the original tests. Do not delete files to get a green result. If the project can be represented safely in the terminal, reopen it and rerun the checks. The host checks the inventory again before applying. It does not import external results as approval.

### Verify the behavior at the public boundary

The coding prompt asks the model to follow the user's input through the code that consumes it, including unchanged steps. A useful test can distinguish two inputs that should stay distinct. Check the final result against an independent expectation. A test that repeats the implementation can repeat the same mistake.

For a reported bug, first try to reproduce it. Leave a correct project alone. For a fix, use `--require-regression` when the existing API allows the same test to run on the original and the proposed copy. For a new feature use `--require-new-tests`. These flags require a change with a new test, so omit them for an open investigation that can end without edits.

- For the highest-risk path, consider error recovery, precision, limits, runtime and storage relative to input size. Use bounded examples. The model chooses relevant cases and reports what it checked, what it changed and what it could not verify. This adds guidance to the existing loop without a mandatory extra model call.
- The first successful change with relevant leads and the first diff page may each include up to eight locations of potentially lossy Go operations in edited or previously read files. They are a starting point for choosing a test input. They do not prove a defect or trace runtime data flow.
- If a turn ran checks, its structured `agent_end.verification` reports the final working snapshot and counts only observations for that snapshot in this turn. `Failed` and `Unverified` include earlier attempts on that same snapshot. The final `Status` reflects unresolved checks. A build or focused pass provides partial evidence. An unresolved build needs its own successful retry, even if the test suite passes.
- Starting a check clears saved proof before execution. A successful extra focused test or build restores an existing full pass and diff progress only within the same task and runner, on the same base and tested bytes with the same test requirements. It cannot supply a missing full pass. A failed, incomplete or cancelled check leaves the copy unverified. A new full run starts review again. A failed build still blocks applying those bytes until that exact build succeeds. Separate manual commands start fresh runners, so finish manual verification with /test.
- If Windows stops a native check under memory pressure, the loop saves progress and stops spending requests. Wait for headroom and use /continue. It starts a new task with a new allowance and needs fresh verification.
- When a live editing task has a current complete pass and every diff page has been delivered, the last available request is reserved for a text response. Other tasks retain their tools for outstanding work. If a model tries to finish with only partial checks after edits, it can receive the single shared review reminder within the existing request allowance. A full pass may name one observed new test. `RegressionMatched` requires an observed matching failure on the original. These facts cannot establish coverage of the entire request. See `/checks` for older snapshots and individual attempts.
- A failed check can end a task with an error even on an unchanged project. The model's diagnostic text stays in the history. A passing suite does not authorize applying files.

The loop follows the tool-result and continuation pattern in [Pi](https://github.com/earendil-works/pi/blob/14b2f72c509293ca8dc9f947a4a5a5ef7cfbfc7c/packages/agent/src/agent-loop.ts#L254-L316) and the separation of provider completion and tool execution in [DeepSeek Harness](https://github.com/deepseek-ai/deepseek-harness/blob/9e7a0955611d0ce6ad198b8b750cbb90ee1d120b/packages/core/agent-loop/src/agent.ts#L520-L590). We keep a separate, snapshot-specific report because an assistant can finish speaking while a test or build is still failing.

### Review a tested copy

In a normal live task with editing, Go checks and the bash tool enabled, the host sends up to eight consecutive pages of the final diff with a successful full test. See [task review and optional SSH checks](task-review.md). It also points out exported Go declaration names new to each source file. This is a prompt to inspect compatibility. Moved names, methods on different receivers and signature changes still need human review.

- Use `git diff --stat` for added or modified names and changes in byte size. Use `git diff -- PATH ...` for selected files. The host also accepts `git diff --stat && git diff -- PATH ...` as one read-only operation. Other shell chains stay restricted.
- Use `git diff --page 1` and subsequent pages for the whole copy. The host counts only consecutive, unfiltered pages for the current base and candidate. Pages are at most 3,200 bytes of diff text. A single file may span pages. Changing the copy requires fresh tests and review. A context checkpoint clears delivery evidence.
- The model should check requirements, scope, compatibility, tests and risks. It reports remaining uncertainty and includes `[review SNAPSHOT]` on its own line using the supplied 12-character fingerprint. This records a self-report. It cannot demonstrate the quality of the reasoning. The host can remind the model once within its existing request allowance. The retry packet includes a temporary host note explaining which build, full test, diff pages or acknowledgement are missing. This feedback grants no permission and does not enter the saved user history. An unresolved build can appear as `PendingBuild` even when the failure happened on a previous turn with the same bytes. An unfinished review is reported separately from test failure.
- Inspect `/session` or the `review` field on the structured `agent_end` event. A page count records tool output, not proof of reading. A model acknowledgement cannot select or apply files. Review `/diff` yourself, run `/test` on a selected subset and approve explicitly.

Text workspaces also accept `.tpl` templates under the usual path, sensitivity and size checks. Verify embedded files in the actual copied project before relying on build results.

### Verify a bug fix

For a trusted Go module, use `--live --require-regression` with permission 3. For a single live JSON task, combine it with `--allow test`. The optional tool list `--tools ls,find,grep,read,write,edit,bash` adds scoped searches. The normal permission checks still apply.

1. Ask for a reproduction in a new `_test.go` file before changing the implementation. Use a top-level test name such as `TestEmptyInput`. Keep the test compatible with the original API.
2. After a full pass, the host copies final tests onto the code at the start of this task and checks the new declarations. The replay covers one exact test, one package or the whole module. The original project's tests and module metadata stay protected.
3. Open `/checks`. A valid replay requires a failing Go test event in the same package for the same test and a failed package exit. A compile failure, missing test, skipped test or incomplete event stream cannot prove reproduction. The copy stays unverified if replay fails. Run `/test` again after edits or changing the selected files.
4. Read the failure and review the diff before applying. A matching failure can still be unrelated to the bug. Review edge cases independently. For features using a new API, use `--require-new-tests` instead.

This mode adds at most one focused run per passing full check. The extra run executes trusted project code under the same permissions. The host reports fresh full checks to the model during the turn. Explicit reruns are always executed. Check again if the SDK or dependencies change.

In JSON and RPC events, read `tool_execution_end.status`. Values are `completed`, `tool_error`, `check_passed`, `check_failed` and `check_unverified`. A completed search can have no hits. Never infer the tool status from text inside a file. Check events include a snapshot, command and exit code. A replay record separates the original failure from the candidate result. If the model spends its final request on a passing full check, the terminal prints a host report. JSON and RPC clients receive it in `agent_end.hostReport`. It lists changed files and verification evidence without claiming the task was solved.

### Two small repair exercises

Preview `--trial verify-frames` or `--trial verify-window`. The first has a rounding error. The second has two defects in different files. Neither loads a checkout. Choose a fresh private output directory for each run.

```powershell
.\media-code.exe --trial verify-window
.\media-code.exe --trial verify-window --rehearse --home $offlineDirectory
```

Rehearsal scripts only the tool choices. It actually compiles and runs the tests. It makes no API requests. To let DeepSeek choose its own actions, use the next command **only when you want a paid run** with a configured Windows key and a fresh directory.

```powershell
.\media-code.exe --trial verify-window --live --key-file $privateKeyPath --home $liveDirectory
```

These exercises allow only the full test command and edits to existing small integer functions. Inspect the private receipt. `Completed` indicates a final response. `Verified` additionally requires a named test failure on the original and a full pass on a changed snapshot. To show an iterative repair, check for another failure on a distinct intermediate snapshot. A single successful edit does not demonstrate that behavior.

## Everyday controls

Use `/network` for the last task’s connection history. The terminal can reconnect once on a proven temporary failure before sending the request. When delivery is uncertain the session stops. See [connection diagnostics](transport.md).

Use `/continue` in a live terminal to resume a task with new approval. For RPC, reopen the recorded session with its ID and a fresh task allowance. Send `{"type":"prompt","message":"/continue"}` without images. This resumes the recorded task before expanding project prompts. It consumes the same single authorization as an ordinary live prompt. In a Go module, `--live --require-new-tests` adds a requirement at permission 3. A full suite must run a newly declared test. Inspect `/checks` to see which test ran. This requirement stays with the copy until application.

The built-in command tool also accepts `git diff --name-only`, recursive literal search such as `grep -rn "foo" .` and the exact sequence `gofmt -w PATH && go test ./...`. It validates the sequence before changing the copy. A format error stops the test.

| What you want | What to use |
| --- | --- |
| See the sharing scope, history or usage | `/scope`, `/history`, `/session` |
| Start fresh or resume | `/new`, `/resume` to list IDs, `/resume ID`, `-c` or `-r ID` |
| Guide a running task | Enter steers the next turn. Alt+Enter queues a follow-up after the answer, within the same permissions and allowance. Your terminal must send Escape followed by Enter. Late messages need new consent. Esc stops work and clears the queue. Already completed edits stay in the copy. |
| Inspect text | `/files`, `/read NAME`, `/bash grep LITERAL` |
| Edit manually | `/write NAME :: TEXT` creates a file. Read an existing file before `/edit NAME :: OLD :: NEW`. OLD must resolve to a single range. Check the normalized fallback in the compatibility guide. |
| Review | `/diff` selects all changes. `/select 1 3` replaces that selection with the specified files. Review again after more edits. |
| Verify and apply | `/test` checks the selection if present. `/apply` or the Chinese word for “apply” writes just the reviewed files. |
| Undo the last application | Type `/rollback` and review its file list. Confirm with `/rollback ID`. This restores edited files and removes only files created by that application. A changed source or candidate blocks the rollback. Both versions stay in the backup. |
| Inspect an interrupted write | `/recovery` reports each file's status. Keep the journal and backup until you have reconciled the files. |
| Leave | `/quit` |

## What to trust

**Source and state.** The current directory is the project. The copy includes recognized UTF-8 text, including untracked and uncommitted work. Git ignore rules do not set the sharing scope. Hidden paths, links, common build directories and some suspected secrets are excluded. Detection is incomplete. Use a trusted, sanitized folder. Limits are 512 files, 256 KiB per file, 4 MiB of text and 4,096 directory entries. See [the filter](../internal/picore/workspace.go).

Session snapshots, provider reasoning fields needed for tool history, conversation logs and backups are **plain text**. The terminal omits private reasoning from display and reports. Use a private directory outside the project. The default is `.runtime/sessions` beside the executable. Override it with `--home` or `MEDIA_CODE_HOME`. Use one state directory per installation. Concurrent sessions for the same project and state directory are locked out. Print runs also save records. Resume checks the current source, preserves independent changes and refuses conflicts.

**Commands.** The four tools share the same copy. The `bash` tool understands a small set of commands. Listing, file name search, literal search, reading, Go formatting and Git-style diffs are built in. Only approved Go build and test forms can launch project commands. See [the argument parser](../internal/picore/commands.go). Linux checks require a Linux Go SDK and working Bubblewrap, or an explicitly configured local Docker image ID in `MEDIA_CODE_TEST_IMAGE` (`sha256:` plus 64 lowercase hex digits, with Bash and its libraries). No image is pulled. Linux tests run without network or cgo, with read-only source and a fresh cache. Projects that need downloaded dependencies or excluded files may fail. Windows uses the [native runner](#windows-native-go-checks) described above. Use trusted projects only.

**Application.** The host checks selected Go and JSON syntax. If a test ran, the selected combination must have a matching pass. A build alone is not a test. Without test evidence the review says so. Application checks the snapshot for conflicts, saves and verifies a backup, writes the selected files and reads them back. Multiple files do not form one atomic transaction. Avoid concurrent external writes. Partial application requires manual recovery. No Git commit is created.

## Reference and verification

This Go implementation follows Pi's [agent loop](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/agent/src/agent-loop.ts), [four tools](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/index.ts) and [CLI](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/cli.md). The separate copy, limited commands, per-task permission and reviewed application are local choices. Pi's extension system, full terminal UI and other providers are outside this release.

[Tests](../internal/picore) cover model protocol handling with simulated responses, session recovery, tool permissions and application. [CI](../../.github/workflows/coding-go.yml) also drives a Linux terminal, cross-builds Windows and runs real Go tests in an isolated sample. Offline checks do not measure a live model's ability to choose the right fix.
