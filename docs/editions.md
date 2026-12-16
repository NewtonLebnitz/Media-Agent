# Branches and revision history

[Home](../README.md) · [Compare two drafts](deep-compare.md) · [Project memory](../.agents/skills/media-memory/SKILL.md)

A **project** holds related material. A **work** is one deliverable, such as an interview or trailer. A **version** identifies saved media. A **revision** records a creative step and its reason. A **branch** lets you explore a different direction without copying the starting video.

For example, you can try an opening that introduces the speaker and another that starts with the result. Both can share the same starting version. Neither becomes the working draft until you choose one.

## Before you start

Run `.\media.ps1 resume`. Check the selected work, its revision number, existing branches, working and approved versions, tasks and unresolved exports. Choose a clear starting version. Discussion alone requires no branch.

Older projects remain readable. Upgrade only the selected project when branch support is needed. Check unfinished tasks and pending publications first. Run `state upgrade` to preview, make a current `state backup`, then check it with `state verify <backup>`. Use `state upgrade --apply <backup>` only for the approved upgrade with that verified backup. If anything changed, investigate before continuing. An upgrade does not create branches. Older programs may reject the upgraded database.

## Create and inspect a branch

Use returned IDs in place of the angle brackets. A managed import requires `--work`, `--rev` and a unique `--ticket`.

```text
.\media.ps1 branch list <work>
.\media.ps1 branch create <work> 'Introduce the speaker' --from <version> --rev <rev> --why 'Give viewers context'
.\media.ps1 branch use <work> <branch>
.\media.ps1 branch log <work> --details
.\media.ps1 branch compare <work> <left-revision> <right-revision>
.\media.ps1 branch view <work> <left-revision> <right-revision>
```

Read `current_branch` after selecting a branch. The fields serve different purposes.

| Field | Meaning |
| --- | --- |
| `id` | Branch ID beginning with `br_` |
| `head` | Current creative revision beginning with `r_` |
| `version` | Media ID beginning with `v`, used as the input |
| `epoch` | Branch change counter used to catch stale requests |

Starting from an existing draft with unknown earlier history creates an explicit starting point. Branch names must be unique within a work. Archiving preserves the name and history.

## Make a change

```text
.\media.ps1 gain '@' --from <version> --db -3 --work <work> --rev <rev> --ticket <ticket> --branch <branch> --head <head> --epoch <epoch> --title 'Lower volume' --why 'Compare with the first cut'
.\media.ps1 branch note <work> <revision> review 'Describe the measured and auditioned ranges and remaining gaps'
```

Use the values you just read. A published creative edit advances the branch. Re-read `resume` before the next step. Branch position, working draft, explicit approval and delivery are separate decisions.

- For a multi-step task include `--task` and `--step-seq`. Use `--intermediate` for technical steps. Check each output before advancing the task. A preview uses `--role preview` and leaves the head in place.
- The same conversation can continue a technical step at its current branch position. When resuming elsewhere, verify task ownership, files and inputs. If needed, start another branch and task from the checked step.
- Keep the ticket and all arguments for an identical retry. If the selection or task changed, check `resume`, `branch log --details`, `task show` and `recover inspect`. Keep conflicting outputs as candidates.
- Use `request`, `suggestion`, `decision`, `feedback`, `review` or `pending` for revision notes. Append corrections and say which statement changed. A note cannot approve a draft.

## Compare or restore

The local comparison verifies the initial pair. Other entries may only have manifest and existence checks. Recheck a different pair with `branch compare` before choosing it. Use [detailed comparison](deep-compare.md) for source positions, images, captions and audio. Stop the local server when finished.

To restore a version, publish a new copy with `rollback` and the current tracking arguments. Verify its files and attachments. Earlier drafts remain intact. Automatic merges, arbitrary transfers of selections and guaranteed lossless replay are outside this release.

To rename or archive a branch, read the latest work revision and branch counter first.

```text
.\media.ps1 branch rename <work> <branch> 'Personal story' --rev <rev> --epoch <epoch>
.\media.ps1 branch archive <work> <branch> --rev <rev> --epoch <epoch>
```
