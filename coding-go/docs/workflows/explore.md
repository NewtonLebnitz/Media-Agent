# Investigate a Go directory offline

Use `explore` to locate a message or inspect code across several files. You supply a trusted source directory. A separate directory stores the investigation. The source directory is read only. No model, key, shell command, build, Git hook, dependency installation or external search service is used by this feature.

There are two ways to choose the next step.

- **Trace** starts from a literal string such as an error message. The program searches for the string, reads nearby lines, and uses Go syntax to follow candidate declarations. It prioritizes a branch condition or a field compared with a named limit. A visible numeric threshold can stop a branch early, even if another check also affects the result. This is a bounded heuristic. It can miss relevant code, choose an unrelated declaration or skip matches in tests.
- **Manual** accepts one action at a time. You or a separate assistant can choose each action. If you share output with another service, that service has its own data policy.

Neither mode verifies program behavior or resolves every Go call. Treat the results as leads for review.

## Start with an error message

[Build the Linux CLI](../../README.md#build) first. Put its absolute path in `CLI`. Use a new, private state directory outside the source tree. In this example, `SOURCE` is the absolute path to a small Go package you want to investigate.

```sh
mkdir -m 700 investigation-state
cd investigation-state
"$CLI" explore init
printf '%s' 'batch closed or insufficient' | "$CLI" explore start "$SOURCE" trace
```

The first result gives you an `ID` and a `Head`. Replace the uppercase placeholders below with the returned values. Copy the latest head after every change. A stale head cannot authorize a new step.

```sh
"$CLI" explore run ID HEAD
"$CLI" explore status ID
"$CLI" explore review ID
```

Status reports the phase, counters and receipts without opening source files. Review checks the source view and reopens the cited files. Each excerpt carries a relative path, content hash, and inclusive physical line numbers. `BehaviorVerified` stays false. A changed view blocks review. Keep the record and start another investigation against the new source.

## Choose the tools yourself

```sh
printf '%s' 'Find the rule that blocks the next call' | "$CLI" explore start "$SOURCE" manual
printf '%s' '{"name":"grep","query":"batch closed"}' | "$CLI" explore step ID HEAD 00000000000000000000000000000001
```

The final argument is a unique 32 character lowercase hexadecimal action ID. Keep it with the request. Repeating the same ID with the same action retrieves the receipt without reading source again. The original page text is not saved. A different action using that ID is refused.

| Action | Example JSON | Result |
| --- | --- | --- |
| List eligible Go files | `{"name":"list"}` | Relative names and task-specific file IDs |
| Match a base name | `{"name":"glob","query":"*_test.go"}` | Filtered entries |
| Find a literal | `{"name":"grep","query":"budget"}` | Physical locations, including comments |
| Find a declaration | `{"name":"symbol","query":"permits"}` | Possible declarations, including duplicate names |
| Read an excerpt | `{"name":"read","file":"FILE_ID","start":1,"count":12}` | Lines and a verified source reference |

Use the `File` value from a returned item in place of `FILE_ID`. Read 1 to 24 lines starting at a positive line number. The optional `focus` line selects where to look for related names within that range. To continue a page, repeat the same action with an added `cursor` field from the last receipt, the current head and a new action ID. A cursor belongs to one query and one task. If a line is too large, the step reports the gap without making a citation.

Check `Excluded`, `Skipped`, `Reason` and the next cursor. Empty results may reflect filters, unreadable files, incomplete coverage or an exhausted limit. A search hit alone cannot create an excerpt. A local assessment is a user note, never a test receipt.

## Clarify, pause or finish

| Command after `explore` | Effect |
| --- | --- |
| `ask ID HEAD` | Save one question from standard input and exit |
| `answer ID HEAD` | Apply a reply only to the current waiting revision |
| `revise ID HEAD` | Replace the manual goal, clear the pending question and keep prior costs and references |
| `finish ID HEAD` | Add a local note after at least one read. Review the evidence again before relying on the note |
| `pause ID HEAD` | Prevent the next step or the commit of an in-flight result |
| `resume ID HEAD` | Check the scope and existing references. Preserve an interrupted scan's full reservation |
| `cancel ID HEAD` | End this investigation and retain its history |

Send the question, answer, revised goal or note through standard input. Close the input stream. For an interrupted step, inspect status before resuming. An interrupted trace ends with a partial result on resume. There is no automatic retry. A stop request can invalidate a result before the worker has exited. Changing the source root or mode requires a new investigation.

## Boundaries and storage

- Use a trusted, stable, ordinary Linux filesystem. This is not a sandbox for hostile code or hostile local processes. Choose the smallest directory you need. Do not place secrets there. The working tree includes eligible untracked files. Git ignore rules and build tags are not applied.
- Discovery considers up to 256 directory entries per pass, six directory levels and UTF-8 Go files up to 128 KiB. Hidden entries, nested repositories, vendor directories, symbolic links and files with multiple hard links are excluded. Excessive scope is refused. A change to the source view can invalidate even unaffected citations.
- One scan uses up to 64 file reads and 2 MiB. Discovery is charged again on each step. One task allows 12 decisions, 1,024 directory entries, 256 file reads and 8 MiB of source scanning. An observation page is at most 4 KiB before display formatting and outside status metadata. A separate review rechecks cited material. Repeated unproductive steps stop after three.
- Each scan has a three second deadline. The run command has a 60 second deadline. The task retains a 180 second scan allowance across runs. Command input, disk blocking and cleanup can affect wall time.
- An explicit `explore init` creates a separate version 3 SQLite store. Never use an existing version 1 or 2 directory. Previous commands still use their original store. There is no migration, private model access or shared external budget here.
- Local records are plaintext. They include the selected path, goal, questions, answers, notes, trace terms, evidence metadata and counters. The runtime does not save full source excerpts for replay. Protect the state directory and treat review output as private.

## Check the design

The [Linux workflow](../../../.github/workflows/coding-go.yml) exercises tiny fixtures first. It also builds the previous CLI from a pinned revision, checks format isolation, traces a 34-file public snapshot, moves and renames files, changes a decision threshold, verifies each excerpt and compares the source hashes before and after. These checks measure offline behavior only.
