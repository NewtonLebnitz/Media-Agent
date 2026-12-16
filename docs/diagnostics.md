# Investigate an interrupted export

[Home](../README.md) · [Project memory](../.agents/skills/media-memory/SKILL.md) · [Tests](../tests/README.md)

Start in the bound project. If you saw a JSON read error, a failed probe or a missing output, look for the request before retrying it.

```powershell
.\media.ps1 diagnostics list
.\media.ps1 diagnostics list --limit 64
.\media.ps1 queue list
.\media.ps1 resume
.\media.ps1 recover inspect
```

Match the trace, job ID and version to the operation. A trace groups events from one command. A retry or a recovered probe describes one check. The final export may have a different outcome.

## What happens on a short read

If FFprobe exits successfully and the JSON parser reports an error at the end of the response, the tool can run the read-only probe once more. It checks file identity, size and modification time around the reads. Another failure, an error inside the content, an invalid structure, a changed file, a timeout or a nonzero exit stops the check.

This retry does not repeat editing, publication or database writes. A successful probe still needs the normal decoding and publication checks.

## Verify a particular result

Use `$job` and `$version` from the current project. Add `--lineage` when checking original snapshots as well.

```powershell
.\media.ps1 diagnostics check --job $job
.\media.ps1 diagnostics check --version $version --lineage
```

| Result | What to do |
| --- | --- |
| `verified` | File hashes passed for the stated scope. Check whether the output is published or a conflict candidate. |
| `active_or_unknown` | A job may still be running. Check its request and queue before touching any files. |
| `interrupted_incomplete` | Preserve the partial files. Do not deliver them. |
| `pending_review` | A file matches the pending record. Check `conflict_if_finished` and ownership before deciding whether to finish registration. |
| `no_confirmed_output` | Check the failure and the original ticket before trying again. |
| The check itself fails | Preserve the evidence. Investigate reads, ownership and hashes. Never rewrite the manifest or automatically restore the database. |

A true `verified` field refers to hashes. A false `decoded` field means this check did not decode the media. Watch or listen to verify the result. For an authorized continuation, `recover finish <job>` checks the result again before registration. Check the new status afterwards.

Records live in `.runtime/diagnostics` and are scoped by project. The journal omits raw tool output, full exceptions, paths, tickets, captions and chat text. It can be incomplete. Missing events alone cannot prove a job never ran. Never use a log entry as permission to clean up, retry or recover a file.
