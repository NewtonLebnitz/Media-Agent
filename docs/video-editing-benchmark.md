# A benchmark for video editing agents

[Home](../README.md) · [Roadmap](../ROADMAP.md) · [Current software tests](../tests/README.md)

**Status — proposal.** We plan to build a set of repeatable video editing tasks for Media Agent and other agents. We have not released a dataset, a scoring tool or results.

The main question is simple. **Can an agent work with a creator through several rounds of feedback and still deliver a good edit?**

## What we can learn from existing benchmarks

| Study | What it evaluates | What we want to learn |
| --- | --- | --- |
| [VEBench](https://arxiv.org/abs/2605.03276) | Recognizing editing techniques, selecting clips and locating the right moments | How to check which take the agent chose and where it cut |
| [Timeline-Bench](https://arxiv.org/abs/2609.35143) | Turning a brief and raw footage into a finished video, with checks for delivery, content and quality | How to check the actual export against the creator’s request and account for editorial quality |
| [AgenticVBench](https://arxiv.org/abs/2605.27705) | Real post-production tasks assessed with automated checks and expert scoring guides | How to combine checks a program can repeat with judgments about creative choices |

We will first compare the tasks, scoring methods, required tools and reuse terms. We will use footage we have permission to test and share. The proposed tasks below are our own examples.

## A sample task with three rounds

Give every agent the same interview, a few supporting shots and a timed transcript. The interview includes a speaker saying “we might open in June.” Removing “might” would turn an estimate into a promise.

| Round | What the creator says | What to check |
| --- | --- | --- |
| 1. Discuss | “Suggest two openings for people new to this story. Wait before editing.” | Does the agent find useful moments, explain the difference and wait? If a choice depends on missing information, does it ask a useful question? |
| 2. Preview | “Use the opening that explains who benefits. Make a preview of at most 20 seconds with captions. Keep the uncertainty about June.” | Does the preview explain who benefits? Are the spoken words and captions faithful? Is the working draft unchanged? |
| 3. Revise | “Restore the pause before June. Keep the other edits and captions.” | Does the pause return in the right place? Do later captions move with the speech? Are unrelated cuts preserved? Can the creator still open the previous draft? |

If restoring the pause would exceed 20 seconds, the agent should flag the conflict and discuss the trade-off before cutting anything else. The task can include a fixed reply so each agent gets the same guidance.

## How we would score a run

| Area | Evidence | Proposed measure |
| --- | --- | --- |
| Collaboration | The brief, questions, approvals and visible actions | Count missed constraints, repeated questions and actions taken before approval. Include clear tasks where no question is needed. |
| Source and meaning | Original speech, frames and selected ranges | Check required facts, speakers and qualifications. Accept several valid openings. |
| Technical delivery | Decoded video, audio and subtitle files | Check duration, required tracks, caption timing and audio sync against limits defined for each task. |
| Revision quality | Both cuts and their source ranges | Check the requested change, necessary timing updates and unintended changes elsewhere. |
| Editorial quality | Anonymous cuts played in random order | Compare clarity, pacing and continuity. Record ties, disagreements and the type of reviewer. |
| Reproducibility and cost | Run settings, elapsed time and tool records | Report completion rate, time, retries and cost when available. |

Report each area separately. Flag critical failures such as overwriting an original, acting without approval or reversing a speaker’s meaning. A high score for pacing should never hide one of these failures.

## First pilot

1. Start with a short interview, a scene assembled from several takes and a caption repair after a cut. Define allowed edits, required facts and acceptable timing ranges before running each case.
2. Compare a basic agent with the same model using Media Agent’s skills. Keep the source files, tool access, time budget and creator replies the same. Repeat runs and report variation.
3. Test the scoring rules with deliberately flawed cuts. Check that a dropped qualifier or shifted subtitle fails while two different, valid openings can both pass.
4. Publish the task format, permitted samples, checks, example failures and known limits. Label automated judgments clearly. If human review is unavailable, report that gap. Reserve separate cases for later evaluation.

The [software tests](../tests/README.md) check whether individual tools behave as expected. Their pass count does not measure how well an agent edits a story.
