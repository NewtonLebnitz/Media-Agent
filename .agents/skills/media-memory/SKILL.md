---
name: media-memory
description: Create, select, rename, archive or resume a media project. Recover the right decisions and version, track work and manage explicit preferences across conversations.
---

Run commands from the repository root with `.\media.ps1`. Project history and notes provide context. Only current authorization permits a new action. Check `memory/preferences.md` if present. Never infer personal traits or carry one experiment into another project.

## Choose the project

1. Run `project status`. Keep the current binding. To change projects, ask the user to continue in another conversation. Never open a chat for them, change identity, rebuild an index or access another project. If identity or storage checks fail, stop writes.
2. When unbound, use `project list`. Include `--all` only when looking for archived or test candidates. For a named project use `project open <name-or-id>`. For a requested new project use `project create <name>`. Both bind this conversation. If the choice matters and is unclear, present a short list and the option to start a new project. A discussion alone needs no binding.
3. If the requested project is missing, check archived and test candidates. State what you could not recover. The user may have discussed the idea without registering it. Never read a similarly named project or create a duplicate by guessing.
4. Only on request use `project rename '@' <title>`, `project archive '@'` or `project restore '@'`. These preserve the directory and old bindings. Archived projects remain read-only.
5. For `pending_registration`, confirm the original request and conversation. Use `project recover` only to continue that registration. Check the result and history. Preserve the files if credentials, volume, markers or contents are unexpected.

## Resume an existing conversation or work

- Read `resume`. Start with `recent_checkpoints`, `brief` and `decisions`. Check `plan`, `feedback` and `review` against actual media. The directory name is `project` and the display name is `title`. The latest publication is only a timestamp clue. Use `show '@' --from <version>` to verify the selected file.
- Check the ten recent checkpoints. For earlier entries use `project log --before <next_before>` and stop when the question is answered. Match a checkpoint's `ref` or a version's `conversation_ref` to the project's own conversations. When a decision is missing or disputed, use the desktop thread reader if available for only that matching earlier thread. Read a few relevant turns and skip tool output by default. Verify topic, workspace and time. Never search unrelated conversations by title.
- Check `works`, `current_work`, `working_version`, `approved_version`, `open_tasks`, unresolved exports and `work_schema`. Check `current_branch`, `branches`, task branch and `branch_stale`. Verify the starting draft and intent. Do not assume a working version in older projects.
- Report the chosen direction, progress, open questions and next step. Stop there for a status question. For “continue,” resume only the previously approved scope. Do not invent unsaved decisions.
- Trace earlier edits with [source tracing](../../../docs/deep-compare.md). Use [library records](../../../docs/library.md) for a known version. A directory count in `resume` only suggests records may exist.

## Track works and tasks

Use `work create <title>` for a new deliverable. This selects it. Use `work use <work>` to change only this conversation's selection. Use `work show <work>` to check assignments and the revision number. A shared original can serve several works. Keep their derived drafts separate.

Each managed step takes `--work <work> --rev <observed-revision> --ticket <unique-request>`. Use letters, digits, underscores or hyphens for the ticket. Retry an uncertain request with the original ticket and identical arguments. An import becomes a source. Use `--role preview` for a preview. Do not promote a trial by default.

Follow [branches](../../../docs/editions.md) after production is approved. Create a branch from an explicit starting version before starting a new task. For branched edits and restores add the current branch ID, head, epoch, title and reason. Verify the head input. Keep technical steps separate. Record actual review findings on the matching revision. A conflict leaves a candidate. Never advance a stale revision by guessing a newer number.

For multi-step work, substitute current IDs and counters in these command forms.

```text
task start <work> <name> --rev <rev> --step <step>
task show <task>
task update <task> <status> --seq <seq> --step <checked progress and next action> [--version <version>]
work mark <work> <role> <version> --rev <rev> --note <reason>
```

Each task edit also takes `--task <task> --step-seq <seq>`. Valid statuses are `active`, `paused`, `done` and `cancelled`. Record verifiable progress such as the last caption time checked. Finish the task before selecting the working draft. Select `working` only after actual review and an authorized choice. Mark `approved` only when the creator explicitly approves the working draft. Record `delivery` separately. Re-read revisions after any change. If two decisions conflict, keep both results for review.

## Check capacity and interruption

- Check `load`, optionally `--from <version>`, and `queue list` before a batch or heavy render. The workspace has one heavy slot. Commands normally wait up to 60 seconds. Never duplicate a waiting request. No queued work survives a foreground timeout.
- To stop one export, match its work, operation, ticket and task first. Use `queue cancel <request>`. A `stop_requested` response acknowledges receipt only. Recheck the queue, files, `recover inspect` and `resume`. Publication cannot be recalled. Some operations stop at the next checkpoint.
- For a whole task, update its status with the observed sequence first. Cancel a specific waiting request separately if needed. Resume from checked progress. Encoding cannot restart midway through a frame sequence. Check for complete outputs before retrying. Use a new ticket only after confirming failure with no reusable result.
- Use [diagnostics](../../../docs/diagnostics.md) on read or export failures. Verify ownership and inputs before `recover finish <job>` for an authorized continuation. Check the actual result. Never deliver partial files. Preview cleanup with `recover clean <job>`. Apply only the current token with explicit permission. Preserve unexpected markers and files.
- For disk issues check the mounted volume, project identity, `storage` and `recover inspect`. Use `state list`, `state backup` and `state verify <backup>` for state snapshots. Preview `state restore <backup>` and explain what could be lost before seeking approval to apply the token. Read `resume` and `work show` afterwards. Follow the separate [analysis recovery procedure](../../../docs/library.md) for missing notes.

## Save the handoff

Run `project checkpoint '@' <summary>` at milestones and changes of direction. Include completed work, open questions and the next step. Add `--version <id>` for a known working version. Append details through `note '@' <category> <text>` with an exact version when relevant. Read the affected record first. Explain which earlier decision a correction replaces. Verify with `resume` and report a failed write.

| Category | What belongs there |
| --- | --- |
| `brief` | Goal, limits, current progress, selected draft and next step |
| `analysis` | Observations, source ranges and coverage gaps |
| `plan` | Options, trade-offs and pending suggestions |
| `decisions` | Confirmed choices, reasons and scope |
| `feedback` | Comments on a specific draft, distinct from edit requests |
| `review` | Actual checks, evidence, issues and retest status |

Save only necessary context. Keep task decisions with the task. Store personal preferences only on explicit request. Allow correction and removal. Never copy a removed preference back into a log.
