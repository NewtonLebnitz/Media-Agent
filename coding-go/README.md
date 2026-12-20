# Coding Agent 0.8.0-rc.5

**Run `media-code` in a terminal on Windows or Linux.** Ask about code, edit a separate working copy, review the diff and apply selected changes. You can use this project without Codex, Python or the media tools.

[Terminal guide](docs/terminal.md) · [Prepare a Go module](docs/prepare.md) · [Review large files](docs/large-review.md) · [Larger projects and independent review](docs/indexed.md) · [Review, replay and optional SSH checks](docs/task-review.md) · [Commands](docs/pi-commands.md) · [Model connections](docs/transport.md) · [Go SDK](sdk) · [Repository home](../README.md)

## First run

Build the standalone terminal with Go 1.25 or later. From the repository root, run the commands for your platform. The demo uses a temporary example and makes no model requests.

**Windows PowerShell**

```powershell
cd coding-go
go build -o ..\media-code.exe ./cmd/media-code
..\media-code.exe --demo
```

**Linux**

```sh
cd coding-go
go build -o ../media-code ./cmd/media-code
../media-code --demo
```

For your first project, keep the executable and private session directory outside the files you plan to edit. Start in a small, trusted folder. Inspect `/scope` and `/files` before using a model. **Git ignore rules do not limit the text snapshot.** Live tasks can send code to DeepSeek. See [setup and consent](docs/terminal.md#ask-a-model).

Use `/diff` to review proposed edits. A passing syntax check alone does not show that project tests ran. [Windows native Go checks](docs/terminal.md#windows-native-go-checks) require a trusted project and an explicit SDK path. Tests run with your Windows permissions. Linux uses an [isolated worker](docs/terminal.md#test-fix-and-test-again). See [supported behavior and limits](docs/pi-compatibility.md).

For bug fixes, [verify the regression](docs/terminal.md#verify-a-bug-fix) with `--require-regression`. The host checks that a new test passes in the full suite and fails on the code at the start of this task. Review the failure reason and the selected diff before applying.

[Review a tested copy](docs/terminal.md#review-a-tested-copy) explains automatic diff delivery and model acknowledgements. Human approval remains separate.

## Which command should I build?

| Use | Go target | Scope |
| --- | --- | --- |
| Everyday coding | [`./cmd/media-code`](cmd/media-code/main.go) | Standalone terminal for Windows and Linux |
| Earlier Linux workflows | [`./cmd/media-code-linux`](cmd/media-code-linux/main.go) | Terminal plus the SQLite task, review and investigation commands. Requires Linux and cgo. |

**Upgrading a source build.** Replace the old Linux package target `.` with `./cmd/media-code-linux` for `go build`, package tests and fuzzing. The executable can still be named `media-code`. Use `go test ./...` for all packages on the current platform. Run `sh scripts/build-mounted.sh` for the optional WSL build and `.\scripts\save-deepseek-key.ps1` for the optional [Windows key helper](scripts/save-deepseek-key.ps1). The former `PI.md` guide is now [docs/terminal.md](docs/terminal.md).

## Where things live

| Need | Start here |
| --- | --- |
| Run or resume the terminal | [Entry point](cmd/media-code) and [terminal controls](internal/picore/terminal.go) |
| Follow one model turn | [Loop](internal/picore/loop.go), [provider](internal/picore/provider.go) and [tools](internal/picore/tools.go) |
| Understand the copy and review | [Workspace](internal/picore/workspace.go), [session](internal/picore/session.go) and [application](internal/picore/apply.go) |
| Check one package or the full project | [Command grammar](internal/picore/commands.go), [evidence](internal/picore/check.go), [Linux](internal/picore/sandbox_linux.go) and [Windows](internal/picore/sandbox_windows.go) |
| Understand the design and tradeoffs | [Scope and comparison with Pi v1.10.0](docs/pi-stage-one.md) · [Prior notes](docs/history/alpha10.md) |
| Change or test the CLI | Tests sit beside the Go code. [End-to-end checks](checks/) run in [CI](../.github/workflows/coding-go.yml). |
| Find an earlier command | [Linux workflows](docs/workflows/README.md) and the full build below |

### Naming and ownership

- Put runnable commands under `cmd/<command>`. Keep private Go code in `internal/` and the embedding API in `sdk/`.
- Name Go files after their responsibility and keep `*_test.go` beside the code they exercise. Use `checks/check_*.py` for offline executable checks.
- Start with [the terminal guide](docs/terminal.md) for current usage. Use [workflows](docs/workflows/README.md) for the Linux commands and [history](docs/history/) for earlier decisions. Pi is the [behavioral reference](docs/pi-stage-one.md) for the loop.
- Keep personal projects, session history, credentials, caches and exported samples out of Git. Never commit a local session directory.

### Local checks

From `coding-go` run `python -IBS checks/check_links.py`, then `go test -count=1 -parallel=1 ./internal/picore ./sdk`. Linux CI also runs the full CLI, race, sandbox and compatibility checks. [See the workflow](../.github/workflows/coding-go.yml).

## Build

The following instructions are for the **full Linux CLI**. It also includes the earlier SQLite workflows. For the standalone terminal use the first run above.

Use a trusted checkout, Go 1.25 or later, a C compiler and cgo. Go downloads the [SQLite driver](../THIRD_PARTY.md) on the first build. All local file commands work offline.

On a regular Linux filesystem, run these commands from the repository root.

```sh
cd coding-go
mkdir -p .runtime
export CGO_ENABLED=1
go mod verify
go test -count=1 -tags sqlite_omit_load_extension ./...
go build -tags sqlite_omit_load_extension -o .runtime/media-code ./cmd/media-code-linux
cli="$PWD/.runtime/media-code"
```

On an x86-64 WSL mount that rejects linker timestamps, use the following alternative from the repository root. It builds SQLite from the pinned driver's source, runs the tests and uses a private shared library. Keep `lib/` next to the executable. The script needs GCC, a path without spaces and a fresh output directory. It refuses to replace an existing build.

```sh
cd coding-go
sh scripts/build-mounted.sh
cli="$PWD/.runtime/build/media-code"
```
