# Where Media Agent is going

[Home](README.md) · [Coding Agent](coding-go/README.md) · [Media release notes](CHANGELOG.md)

**Current priority.** Make the standalone Coding Agent easy to build, use and verify outside our development environment. Keep the existing Codex media workflow working while we do that. The two products can ship on separate schedules from this repository.

| Area | Working today | Next outcome |
| --- | --- | --- |
| [Coding Agent](#3-build-our-own-agent-infrastructure) | Go terminal, reviewed copies, model tool calls and isolated Go checks | Complete unfamiliar changes in a real project, show the evidence and recover after interruption |
| [Creative partner](#1-help-creators-make-better-decisions) | Discuss the brief, check recorded evidence and compare samples in Codex | Reason about the entire piece and track which decisions a new instruction changes |
| [Media versions](#2-give-media-some-of-the-flexibility-of-git) | Branch, compare and restore whole versions | Reuse individual edits, spot conflicts and undo selected changes |
| [Media Canvas](#media-canvas) | Read-only comparisons, playback and selection | Adjust a draft interactively and save a new version |
| [Video editing benchmark](#4-build-a-benchmark-for-video-editing-agents) | [Tests](tests/README.md) for individual tools and workflows | Assess judgment, execution and revision quality across several rounds |
| [Skydive](#5-skydive) | Research goal | Develop open-source desktop control with low delay and measure accuracy as well as speed |

The section numbers are stable links. They do not set release dates or a development order.

## 1. Help creators make better decisions

### Understand the purpose

Imagine asking, “This interview is too long. Can we make it more interesting?”

The agent should check existing decisions, listen to the strongest passages and see what the viewer would know at each moment. Then it can ask a question that changes the edit.

> The guest explains what the project achieved near the end. A new viewer might need that context earlier. Should people remember the result first, or the person who made it happen?

If you already answered that question, the agent should use the answer. A specific request like “crop this photo to a square” can go straight to editing when the subject and framing are clear.

### Think about the whole piece

| What the agent should notice | A useful response |
| --- | --- |
| A sentence depends on the previous one | Find who “they” refers to before moving the quote to the opening. |
| The audience changes | Try the result first for new viewers. Preserve the original order for a meeting archive. |
| A shot is missing | The speaker mentions packaging, yet every reviewed shot shows the hall. Explain what an extra shot would add and offer a way to work with existing footage. |
| A cut changes the meaning | Removing a hesitation may make an uncertain answer sound like a promise. Play both versions. |
| A preference conflicts with the goal | Even if you usually like quick cuts, explain why this particular silence helps the viewer. |

### Follow changes across several rounds

“Make the piece faster” might be followed by “keep the pause here.” The second instruction applies to one passage. The rest of the edit still needs the earlier pacing review.

We want to link decisions to affected ranges, drafts and reasons. When the goal changes, the agent should point out which cuts, shots, captions and review criteria need another look.

### Watch it as a viewer

Can a new viewer understand the main point? Do captions cover a face? Does the picture support the words? Has a cut removed an important qualification? Each concern should come with a time, an explanation and a practical suggestion.

**How we will test it.** Use the same interview for a short introduction and a meeting archive. Check whether the two plans reflect the audiences, preserve the facts and leave enough context for someone else to continue the work.

## 2. Give media some of the flexibility of Git

A branch already lets you try another direction without losing the first. Next, we want to handle requests like this one.

> Keep the opening from A, use the captions from B and borrow the color adjustment from C. Show me a preview first.

1. **Record what each change affects.** Cropping changes coordinates. Removing footage changes the timing of every caption after the cut.
2. **Let the creator choose individual changes.** Start with edits whose effects are clear. Then explore selections, shots and changes across timelines.
3. **Show conflicts early.** When captions come from a longer cut, flag lines that have lost their source audio. Ask about uncertain matches.
4. **Save a new preview.** Preserve the source drafts and show the combined result. Check later edits before undoing an earlier one.

**How we will test it.** Replacing captions should preserve the picture. Changing color should preserve the audio. Conflicts should point to exact ranges. All earlier versions should remain readable after a failed attempt.

### Media Canvas

The [current browser preview](media_agent/web/index.html) is read-only. You can compare drafts, select an image region or play a time range. We want a lightweight local page where you and the assistant can work on the same draft.

For a first test, select part of a photo, drag a control to adjust its brightness and undo the change. Ask the assistant to refine the same selection. Save explicitly, reopen the project and check that the new version matches the preview and that the original is unchanged. A stale preview must never replace a newer edit.

For video, test short ranges or lower-resolution previews before rendering the final output. Verify the saved file separately. These editing controls are planned.

## 3. Build our own agent infrastructure

The [standalone terminal](coding-go/docs/terminal.md) already supports live DeepSeek tasks, file tools, session branches, reviewed edits and a restricted Go runner. The [earlier Linux experiments](coding-go/docs/workflows/README.md) remain available separately.

Our next test starts in a clean checkout. Build the terminal without media dependencies. Ask it to reproduce a bug in a real Go package, write a regression test, observe the failure, fix the code and run the test again. Independently verify the selected changes. Track any intervention from the developer. A successful host CI run alone cannot establish what the agent did.

Then repeat with a different change across files. Check which files were excluded, whether dependencies were available, and which tests actually ran. Preserve the source and show the user exactly what will change before applying it.

### Reuse for media work

Keep the standalone coding release available. Reuse the model, session and tool interfaces where they fit. The media workflow should keep its own skills, revision rules and review criteria. Compare the existing Codex workflow and the new implementation on the same brief before changing the default.

### Two ways to connect a model

| Choice | How it would work | What you should control |
| --- | --- | --- |
| Model API | Connect to a service using its endpoint, model name and credentials. | What leaves the device, spending limits, timeouts and retries. Keep credentials out of Git, chats and project logs. |
| On-device model | Connect to a model you choose to run on your own hardware. | Explicit opt-in, memory use and the number of simultaneous jobs. Check the device and model capabilities first. |

Suppose you ask for the best 15-second opening from a 20-minute interview.

- **With an API**, local tools could narrow the search. The agent would explain which words, frames or audio it needs to send. Only approved material would leave the device.
- **With an on-device model**, the agent would work within the device's limits. A text-only model could compare captions. It could not verify the speaker's tone.
- **With either option**, the agent should offer passages you can trace, replay and revise. If you asked for advice, it should wait for approval before making a cut.

If a model becomes unavailable, save the current progress. Never silently switch from an on-device model to a cloud service.

### What we need to build

| Part | Responsibility |
| --- | --- |
| Conversations and tasks | Track the active project, approved actions and unfinished work. |
| Model connections | Use the same tools across providers. Know which models can see pictures, hear sound or read only text. |
| Execution | Break work into steps that can be inspected, paused, cancelled and checked again. |
| Tool calls | Reuse the media commands. Validate each proposed path, version, parameter and permission. |
| Data controls | Limit which files can be read, what can be shared and what needs confirmation. |
| Checks and recovery | Read the actual output. After an interruption, inspect completed steps before trying another export. |

### A first milestone

Start with a single photo. Ask the independent agent to brighten it and compare the result with the original. It should explain its plan, call the existing tool, check the new image, preserve both versions and continue from the right one in the next conversation.

Start with an API. Leave room for an optional on-device provider in the future. A local model is not required.

## 4. Build a benchmark for video editing agents

Can an agent make a good cut, explain its choices and revise one detail without undoing earlier decisions?

We plan to study how existing video editing benchmarks test clip selection, timing, tool use and finished videos. We will use those lessons to design our own tasks for agents that edit existing footage.

For example, ask for two possible interview openings, approve a short preview, then ask the agent to restore one pause. Check whether it kept the speaker’s meaning, adjusted the captions and left the other edits alone.

**First milestone.** Try a small set of repeatable tasks with the same footage, instructions and follow-up requests. Compare the files, the agent’s actions and the viewing experience separately. Publish the scoring rules and record what each test misses.

See the [benchmark proposal](docs/video-editing-benchmark.md) for the studies we will build on, a sample task and the proposed checks. The benchmark is still in planning.

## 5. Skydive

**Skydive is our plan for very fast computer use.** We want to reduce the time an agent spends waiting between seeing what changed on screen, choosing an action and checking the result.

Imagine asking the agent to compare two cuts at the same moment. It should open both previews, find the right frame in each and switch between them quickly. If a video is still loading or the wrong window has focus, it should pause and check before acting. You should be able to stop it at any point.

**First experiment.** Run the same preview task with and without Skydive on the same computer. Measure the time to the first useful action, the delay between steps and the total time to a verified result. Count wrong actions and retries, and check how quickly the agent stops when interrupted.

Skydive is a future goal. We have no measured speedup to report yet.

## Ongoing work on reliability

- Try longer videos, larger projects and computers with limited memory.
- Find repeated video passages while preserving useful differences between takes.
- Test questions, double negatives, overlapping speech and captions that disagree with the picture.
- Improve backup and migration for project state, analysis history and original media.

Across all of these plans, the creator should be able to find the original, inspect each draft, understand important decisions and make the final choice.
