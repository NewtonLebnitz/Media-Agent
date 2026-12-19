# Coding Agent 0.8.0-rc.1

[Attachments, local packages, launch options, SDK extensions and remaining Pi gaps](docs/pi-compatibility.md)

Use the [coding terminal](PI.md) on Windows or Linux. Start in a small trusted folder, review the text the model can see and ask for a change. The agent edits a separate copy. Only your explicit approval in the terminal can apply it.

In a terminal, use Page Up to read earlier output, Ctrl+J to insert a line and Ctrl+O to expand tools. Use `--plain` to keep a scrolling transcript.

See [connection diagnostics and retry limits](docs/transport.md) for details on the new `/network` command.

[Terminal features and limits](docs/pi-commands.md) · [Go SDK](sdk) · [Original loop tests](docs/pi-stage-one.md)

Use `/settings` to choose a model, thinking level or queue mode. Filter `/resume` and `/tree` by typing. [Import a Pi v3 text history](docs/pi-commands.md#exchange-a-text-history) or export a review page without starting a web server.

## First run

From this directory, build the standalone terminal with Go 1.25 or later. Keep the binary outside the project you want to edit.

```sh
go build -o ../media-code ./cmd/media-code
../media-code --demo
```

On Windows, use `..\media-code.exe` for both paths. The demo stays offline. See the [terminal guide](PI.md) for DeepSeek, permissions, Windows setup and working examples. You can read, search and edit without a Linux worker. Build and test commands require a configured worker.

## Where things live

| Need | Start here |
| --- | --- |
| Run or resume the terminal | [Entry point](cmd/media-code) and [terminal controls](internal/picore/terminal.go) |
| Follow one model turn | [Loop](internal/picore/loop.go), [provider](internal/picore/provider.go) and [tools](internal/picore/tools.go) |
| Understand the copy and review | [Workspace](internal/picore/workspace.go), [session](internal/picore/session.go) and [application](internal/picore/apply.go) |
| Check one package or the full project | [Command grammar](internal/picore/commands.go), [evidence](internal/picore/check.go), [Linux](internal/picore/sandbox_linux.go) and [Windows](internal/picore/sandbox_windows.go) |
| Understand the design and tradeoffs | [Scope and comparison with Pi v1.10.0](docs/pi-stage-one.md) · [Prior notes](docs/alpha10.md) |
| Change or test the CLI | Tests sit beside the Go code. [End-to-end checks](checks/) run in [CI](../.github/workflows/coding-go.yml). |
| Find an earlier command | [Linux workflows](docs/linux-workflows.md) and the full build below |

Keep personal projects, session history, credentials, build caches and exported samples outside the checkout. The terminal does not use Git ignore rules to decide what may be shared.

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
go build -tags sqlite_omit_load_extension -o .runtime/media-code .
cli="$PWD/.runtime/media-code"
```

On an x86-64 WSL mount that rejects linker timestamps, use the following alternative from the repository root. It builds SQLite from the pinned driver's source, runs the tests and uses a private shared library. Keep `lib/` next to the executable. The script needs GCC, a path without spaces and a fresh output directory. It refuses to replace an existing build.

```sh
cd coding-go
sh build-mounted.sh
cli="$PWD/.runtime/build/media-code"
```
