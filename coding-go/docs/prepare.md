# Prepare a trusted Go module

[Terminal](terminal.md) · [Indexed workspaces](indexed.md) · [Large diffs](large-review.md)

The model can read text files from the index. A Go test can also need a binary fixture, an embedded file or a test containing a formatting character. The optional preparation command keeps these two sets separate. It does not require a model or an API key.

## 1. Inspect locally

```sh
media-code prepare --cwd /work/reviewed-module
```

The command reads the directory without staging, executing Go or contacting a server. It prints a JSON inventory. Check the exit code and the status. A failure can occur before an inventory exists.

| Field | Meaning |
| --- | --- |
| `Visible`, `Base` | Number of files in the normal text index and the digest of their names and hashes |
| `Files`, `Source` | Number and digest of the original files, excluding the root Git metadata |
| `WorkerOnly`, `Hidden` | Files and digest outside the index, including binary test data |
| `Gaps` | Potential gaps in the text index before attaching a prepared worker |
| `Embeds` | Count of literal directive markers in Go source. This is a hint, not a dependency graph. |
| `Flagged`, `Blockers` | Reasons to review the local source before proceeding. A match does not prove a secret exists. |
| `VendorFiles`, `Bundle` | Generated dependency file count and digest of the final manifest after staging |
| `Baseline`, `Receipt` | Number of passing test events and summary from the original checks after remote setup |

A clean export of a public module is a good starting point. Review the directory and dependencies yourself. The worker receives all staged files, including dotfiles, ignored files and assets. Pattern checks cannot find every credential. A short key-like substring inside a word such as "task-list" may stay in the reviewed worker copy. The model index still uses its original, stricter filter. Standalone key patterns and suspicious assignments still block staging. Test failures can contain excerpts of worker inputs. When live mode is enabled these diagnostics can reach the provider.

## 2. Stage locally, if needed

```sh
media-code prepare --cwd /work/reviewed-module --reviewed \
  --out /private/staging-01 --go /opt/go/bin/go \
  --proxy /private/gopath/pkg/mod/cache/download
```

Use a new directory under a private, existing parent outside the project. Keep the trusted Go executable and the optional local module download cache outside the project. Omit the proxy for modules without dependencies. On Windows, use absolute drive paths and put the flags on one line.

The command copies files into a temporary directory, runs Go module inspection and vendoring with a fresh cache and a local file proxy, then checks every original input again. Network module lookup, toolchain downloads, workspace mode and VCS fetches are disabled. No new checksum data is accepted in the source. A missing dependency or a modified module file stops preparation. Review and populate the local download cache separately. No project tests run in this step.

A successful local run returns `staged`. Its output contains a private manifest and a source tree with dependencies. The output is not a runner profile. Keep it out of version control.

## 3. Prepare and validate on a configured Linux worker

Use this **instead of** the local staging command when the operator has already configured the host. Each run uses a new directory. The following example uses reserved names.

```json
{
  "User": "root",
  "Host": "worker.example.org",
  "Port": 22,
  "Parent": "/srv/agent",
  "Python": "/usr/bin/python3",
  "UID": 52001
}
```

Keep the endpoint JSON in a trusted location outside the project. Never copy an endpoint from a repository under test. Do not put keys or passwords in it.

```sh
media-code prepare --cwd /work/reviewed-module --reviewed \
  --out /private/job-02 --go /opt/go/bin/go \
  --proxy /private/gopath/pkg/mod/cache/download \
  --worker /private/endpoint.json
```

This command explicitly authorizes the source upload, the embedded worker program and execution of the original test suite. It uses OpenSSH with an existing public key, a previously verified host key, no agent forwarding and no interactive fallback. It creates a fresh remote directory, checks the archive digest and pins the worker script to a manifest. It runs the original module with `go test ./...` before writing a local profile. No model participates.

Only proceed after `ready`. If the connection breaks or tests fail, check the output and the operator's remote directory. Incomplete deployments can occupy disk space. They do not produce a ready profile. Old worker directories and caches are never deleted automatically. A rejected original run distinguishes skipped tests, an empty suite, a failing test and incomplete evidence. When available, the report includes the top-level failing test and its elapsed time. It omits raw output and parameterized test names.

```sh
media-code --cwd /work/reviewed-module --home /private/sessions \
  --indexed --ssh-runner /private/job-02/runner.json --offline
```

Try `/scope` and `/test`. For live work replace `--offline` with `--live` and use the usual authorization controls. The worker supports edits to Go files with simple paths. It rejects replacements of existing tests, invisible assets, module metadata and vendored dependencies. Keep the project unchanged during a task. Inspect the diff before applying. After applying, prepare a new baseline for later work. To roll back after a restart, reopen the indexed session without the old profile and inspect the backup.

## What is verified

The host checks the visible baseline, the hidden file digest and the worker digest. A new runner verifies the original suite before comparing a full candidate. The candidate must retain the original package and test names and at least the observed passing count for each. Ordinary test skips still block acceptance. Focused runs alone cannot certify delivery. A saved session keeps check history. Reopen with a valid profile and run tests again before applying a prepared change.

The worker sends a receipt for the exact request followed by one gzip stream. The client checks decompression, event structure, exit code and stream completion. It keeps bounded diagnostics and the first failing assertion. Limits include 4 MiB on the SSH response, 24 MiB of decompressed events, 2 MiB per event and 500,000 events. Overflow fails verification. Only a successful original full command can seed a build cache. Each test run uses a separate copy and disables reuse of test results.

## Operator requirements and limits

- This is an optional adapter for a **trusted, dedicated Linux amd64 host and reviewed code**. It does not provision a VM, install packages or isolate hostile tenants. Review [the worker](../internal/picore/worker/prepared.py) before enabling it. The SSH identity must be able to run the operator script as root. A dedicated disposable host is recommended.
- Use a private parent containing `tools/go` with a trusted SDK, `review/seed` with an empty or trusted initial Go build cache, and space for working copies. Keep the SDK and work directory on the same filesystem. Use a reserved, otherwise unused numeric UID and GID. The SDK must be readable and executable by that identity. The parent and scripts must be controlled by the operator.
- The adapter requires Python 3.9 or later, libseccomp, GNU tar, cp, sha256sum and timeout. It uses a filesystem jail, drops privileges and limits process resources and network calls. It does not impose a host-wide memory or disk quota. Use external resource limits. The host and its operator are trusted to report results honestly.
- Select one module. Nested modules, workspaces, replace directives, existing vendor trees, linked files and suspicious inputs need separate handling. The limit is 80,000 entries, 16 MiB per worker file and 256 MiB in total including dependencies. Normal index and edit limits still apply. The worker uses one CPU thread and disables CGO. Tests needing external executables, npm, network services, special devices or an exact checkout layout may fail.
- Preparation is separate from a public release. Review licenses before redistributing code. A successful suite does not establish behavior on untested platforms or prove downstream compatibility.
