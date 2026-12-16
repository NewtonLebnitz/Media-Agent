# Compare two ways to cut a passage

[Home](../README.md) · [Source checks](direction.md)

Suppose a creator likes a short announcement, then decides to use it on radio. The shorter edit may rely on a title that radio listeners cannot see. Recheck only the affected decision.

1. Locate the exact version and listen to the surrounding words. Check whether the audience can tell what the numbers mean.
2. Compare the same goal and constraints across both options. Make the options meaningfully different.
3. Check timing, then audition the joins. Keep the original. Choosing an idea, authorizing a preview and approving the finished piece are separate steps.
4. Save useful proposals in `plan` and confirmed choices in `decisions`. A check alone does not edit the file.

## Example

Imagine a 5.592-second recording that announces opening hours. This example asks whether the time range fits a 3.5-second slot. Replace the version and hash, include `work` and `rev` if applicable, and only report evidence you actually heard. A timing check cannot tell you whether the first word is clipped.

```json
{
  "version": "VERSION_ID", "sha256": "VERIFIED_HASH", "goal": "Make the opening hours clear",
  "heard": [[0,5.592]], "target": 3.5, "keep": [[2.0,5.15]],
  "answers": {"title": "visible"},
  "evidence": [{"id":"hours","kind":"speech","at":[2,5.15],"observation":"The speaker gives both times."}],
  "plans": {"source_order":true, "minimum_seconds":3,
    "options": [
      {"id":"full","intent":"Keep the topic","cost":"Over time","spans":[[0,5.4]]},
      {"id":"hours","intent":"Play just the times","cost":"Needs a permanent title","spans":[[1.83,5.33]],
       "revises":"full","when":{"title":"visible"}}
    ]},
  "advice": [{"plan":"hours","because":["hours"],"recommend":"Audition the shorter range.",
    "effect":"Both times remain audible.","cost":"The topic depends on the title.","reconsider":"Keep the topic for radio."}]
}
```

Send the prepared object through `consult`. For a disputed join, replace these illustrative ranges with real source times.

```powershell
$review | ConvertTo-Json -Depth 12 -Compress | .\media.ps1 consult '@' --from $version
.\media.ps1 scout '@' --from $version --read joins --span 1 2 --span 3 4
```

## Interpret the result

- Each check covers one source at normal speed. Supply up to five options with 1–24 spans each. Ranges include the start and exclude the end. Repeats count toward duration. `target` is the upper limit. `minimum_seconds` is the lower limit. `source_order` rejects reversed or overlapping playback.
- Audio must fall inside declared listening coverage. A video span needs a sampled frame. Use `medium` values `audio` or `silent_video` only when the delivery requires them. The default is `source`.
- A required range must stay continuous. An insertion, reversal or gap can trigger `broken_keep`. The `joins` field connects output positions to source exit and entry times.
- `revises` points to an earlier option in the same request. Check added and removed ranges, order, repeats, duration and medium. `same_sequence_as` compares time sequences only.
- Match each recommendation to a plan and supporting evidence. Check `when` against current answers. Even when `checks_passed` is true, verify meaning, cut points, actual output duration and sync.

Speed changes, effects, transitions, multiple independent tracks and multi-source timelines need separate checks.
