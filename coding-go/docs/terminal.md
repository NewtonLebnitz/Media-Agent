# Coding terminal · 0.8.0-rc.1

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

Each new interactive task asks once. Programmatic mode requires an explicit process allowance for one paid task. Type **1** for reading and searching, **2** to also edit the copy or **3** to also allow isolated Go checks on Linux or WSL. Permission ends with that task. Press Esc to decline. A model cannot approve its own actions, apply changes, install packages, delete files or push code.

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

The current working copy is a text snapshot. Start with small, self-contained projects. A missing compiler, unsupported dependency, low memory or unavailable isolation can leave a task unverified. Escape stops active work. Use `/diff`, `/select` and `/test` to review a different combination. Only an explicit interactive application writes to the original directory.

### Optional offline Go dependencies

The test worker has no network access. Leave `MEDIA_CODE_GO_DOWNLOADS` unset to use the original standard-library-only environment. For a trusted project with existing Go dependencies, set it for this process to the absolute path of a **dedicated, reviewed** Go download directory. The layout is the one under `GOMODCACHE/cache/download`. Use a separate copy containing only dependencies that project code may read. Do not point it at a shared cache with private modules.

For example, a module named `example.org/lib` at version `v1.2.3` needs `example.org/lib/@v/v1.2.3.mod` and `example.org/lib/@v/v1.2.3.zip` below that directory. Both checksums must be present in the project's root `go.sum`. No extra packages are installed by the terminal.

1. The host selects pinned pairs from the working snapshot, rejects links in the selected paths and creates fresh version metadata. The worker sees a read-only copy. It does not receive the host directory, credentials or build cache.
2. Inside the worker, Go reads a local file proxy and checks the modules against the project's read-only checksums. Its progress message can say `downloading` for a local file read.
3. Try `/bash go test ./internal/picore -run TestCopyNavigationAndFormatting` in a copy of this repository's `coding-go` module. Verify the named test in the result. A focused pass does not authorize applying changes.

This initial path supports simple lowercase module paths and ordinary canonical versions. It stages at most 128 archive pins and 24 MiB of module files. Missing pairs can be irrelevant to a focused test. A required import without a usable pair will fail offline. No automatic network fallback, workspace replacement discovery, vendor mode or cgo support is provided. The Linux workflow commands still need SQLite and cgo for a full build. Protect source selection separately from dependency selection.

### Windows test worker

This experimental bridge requires WSL 2, an existing Ubuntu-20.04 x86-64 distribution with unprivileged user namespaces, and private session storage on F:. It uses two explicit local paths. Set these for one process only. The runner does not install packages or download missing files.

| Variable | Input verified by the [worker](../internal/picore/wsl.sh) |
| --- | --- |
| MEDIA_CODE_GO_ARCHIVE | Official Go 1.27.4 linux-amd64 tar.gz on F:. SHA-256 `7226736c2339719cda28fbf3a54d71aa63bcefe376e98cef00034268dab24840` |
| MEDIA_CODE_BWRAP | Extracted usr/bin/bwrap from Ubuntu's bubblewrap 0.4.0-1ubuntu4.1 amd64 package, on F:. Executable SHA-256 `af662c55cd85178a58da083220a9348c4a7d3c24333fd0bc7badb18c93392987` |

The Windows process handles the provider and credentials. A task can have one active worker. The Linux worker starts with an empty environment apart from a fixed path and locale. It verifies both tools, unpacks the SDK into a private memory mount, checks isolation and primes a cache with a trusted probe. Each check gets read-only source, a fresh copy of that cache and an isolated network namespace. The test command uses one Go scheduler thread, count=1, an eight-second test timeout and vet disabled. CI runs vet separately. Windows checks RAM and commit headroom before starting WSL, after boot and during execution. These checks cannot cap the memory of the WSL VM or protect against hostile code. Use reviewed projects only.

#### How the Windows worker uses memory

Reading, searching and editing the snapshot do not start WSL. The first Go command in a model task starts one worker. Later commands in that task reuse its verified tools, with a fresh source copy and private test cache each time. The trusted boundary probe warms the seed directly. Project tests only get a separate copy. Standalone manual commands end their worker when they return.

| Stage | Available RAM | Commit headroom | Check |
| --- | ---: | ---: | --- |
| Launch a worker | 2,202 MiB | 3,248 MiB | Three consecutive samples, up to 3.5 seconds |
| After the guest acknowledges startup | 820 MiB | 1,670 MiB | Three consecutive samples, up to 14 seconds |
| Before each Go command | 820 MiB | 1,670 MiB | Recheck after staging, up to 3.5 seconds |
| Emergency floor | 410 MiB | 1,200 MiB | Stop below either value, including while running |

The launch allowance uses the largest early drops in available RAM and commit headroom over the first eight seconds of ten local runs (1,702 and 1,874 MiB). Each is rounded up to the next 256 MiB step and added to the emergency floor. These readings include other system activity. They do not measure the VM in isolation or predict every machine. The thresholds are admission estimates, not allocations. On Windows the commit reading is the amount available to the terminal process, which may be lower than the system total.

An admission failure leaves the check unverified and prevents a second automatic launch during the same model task. Review `/checks` and retry in a new turn after pressure subsides. There is no host execution fallback. No global WSL setting is changed.

### Optional Windows probe cache

To reuse standard library compilation work, run the following once outside the project you edit. Use an existing private directory on F: and the two verified inputs above. This launches WSL. It does not read a checkout, start a model task or accept project commands.

```powershell
.\media-code.exe --prepare-cache --home $privateDirectory
```

The command prints a new archive path and its SHA-256 digest. Set MEDIA_CODE_GO_SEED and MEDIA_CODE_GO_SEED_SHA256 to those values in the terminal process. Keep the digest in a separate trusted location. Do not accept cache settings from a project. Omit both variables to use the cold path. A missing or mismatched configured cache stops the worker. No project results enter the archive. The startup probe still runs.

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

Status compares the copy with its session base. It shows added and modified paths. It does not inspect Git staging or history. Formatting is limited to changed Go files and requires edit and command permission for a model. It invalidates a prior pass. Focused tests match one exact top-level test name. Use a simple relative Go package path, optionally ending in /... . Only the full test command can authorize a tested selection. The model cannot apply changes.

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

Use `/continue` in a live terminal to resume a task with new approval. In a Go module, `--live --require-new-tests` adds a requirement at permission 3. A full suite must run a test declared in a new file. Inspect `/checks` to see which test ran. This requirement stays with the copy until application.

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

**Commands.** The four tools share the same copy. The `bash` tool understands a small set of commands. Listing, file name search, literal search, reading, Go formatting and Git-style diffs are built in. Only approved Go build and test forms can launch project commands. See [the argument parser](../internal/picore/commands.go). These require a Linux Go SDK and working Bubblewrap, or an explicitly configured local Docker image ID in `MEDIA_CODE_TEST_IMAGE` (`sha256:` plus 64 lowercase hex digits, with Bash and its libraries). No image is pulled. Tests run without network or cgo, with read-only source and a fresh cache. Projects that need downloaded dependencies or excluded files may fail. Windows requires the optional WSL worker described above. Use trusted projects only.

**Application.** The host checks selected Go and JSON syntax. If a test ran, the selected combination must have a matching pass. A build alone is not a test. Without test evidence the review says so. Application checks the snapshot for conflicts, saves and verifies a backup, writes the selected files and reads them back. Multiple files do not form one atomic transaction. Avoid concurrent external writes. Partial application requires manual recovery. No Git commit is created.

## Reference and verification

This Go implementation follows Pi's [agent loop](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/agent/src/agent-loop.ts), [four tools](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/index.ts) and [CLI](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/cli.md). The separate copy, limited commands, per-task permission and reviewed application are local choices. Pi's extension system, full terminal UI and other providers are outside this release.

[Tests](../internal/picore) cover model protocol handling with simulated responses, session recovery, tool permissions and application. [CI](../../.github/workflows/coding-go.yml) also drives a Linux terminal, cross-builds Windows and runs real Go tests in an isolated sample. Offline checks do not measure a live model's ability to choose the right fix.
