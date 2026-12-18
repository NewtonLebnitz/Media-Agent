# Coding terminal 0.5.0-rc.1

Use [the terminal guide](../PI.md) for setup and [the original decision record](pi-stage-one.md) for the model loop. This revision compares the [24 built-ins](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/slash-commands.ts) of Pi v1.10.0 with what you can run today. It does not claim file, SDK or extension compatibility.

## Try two approaches

Open a small trusted project. Name the session with `/name subtitles`. Ask a question. Type `/tree` to see message IDs and their parents. An asterisk marks the active path. Enter `/tree ID` to navigate. Selecting a user message puts its text back into the editor. For newly recorded prompts this restores the original template, skill or `@file` reference. Resubmitting reads the current copy once. Earlier or imported transcripts have only the stored text. Edit and submit it to start another path. Revisit the other answer by ID. Use `/fork USER_ID` to start a **separate session** before a previous question or `/clone` to copy the active path into a separate session.

Changing history keeps the current candidate files. A fork or clone gets an independent copy of those files. Neither action rewinds the disk. Inspect `/diff`. Switching branches invalidates the previous review. Interrupted tool groups stay together. Unknown usage blocks branching and resending.

## Command comparison

| Pi commands | Go behavior |
| --- | --- |
| `/name`, `/new`, `/resume`, `/session`, `/quit` | Project-local sessions. Use `/search WORD` to match names and the first request. Resume by ID. |
| `/tree`, `/fork`, `/clone` | Stable numbered nodes and an editable draft. [Session behavior](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/sessions.md). No automatic summary of the path you leave. |
| `/compact` | In live mode, confirm one tool-free summary of older exchanges. An optional focus follows the command. Keep the full transcript. |
| `/trust`, `/reload` | Trust is off by default. Use `/trust on` for supported project Markdown, `/trust off` to unload. Previous messages remain. Reload skills and prompts from disk. Root instructions come from the current copy. |
| `/settings`, `/thinking`, `/model`, `/scoped-models` | Text controls for thinking level, project trust, theme, Flash and V4 Pro. Model scope controls cycling for the session. Only Flash was used in live acceptance. The cost display uses the [pinned catalog](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/ai/catalog/providers/deepseek.ts) without discounts and omits historical turns saved by earlier versions. |
| `/export`, `/import` | HTML or JSONL exports contain visible conversation text. Use `/export notes.jsonl` and `/import notes.jsonl`. Only new files inside this project's private session folder are allowed. Import creates a fresh session without provider fields, tool calls, permissions or test receipts. The format is local. |
| `/copy`, `/changelog`, `/hotkeys` | Print the last answer, local release notes and shortcuts. No automatic clipboard access. |
| `/login`, `/logout`, `/share`, `/bug` | Not implemented. Key files remain explicit. No implicit publishing. |

## Use a project skill or template

Inspect a project's Markdown before trusting it. The host reads the root instruction file in precedence order, starting with `AGENTS.override.md`, then `AGENTS.md` and then `CLAUDE.md`. It stays inside the selected project. No home directories, parent directories or executable project hooks are loaded. A malformed or oversized resource set is blocked.

- Put a skill in `.pi/skills/check/SKILL.md` or `.agents/skills/check/SKILL.md`. Use simple frontmatter with `name` and `description`. Automatic discovery sends a description and a path for the read tool. With `disable-model-invocation: true` the skill is available only via `/skill:check REQUEST`.
- Save a prompt under `.pi/prompts/review.md`. Try `Review $1 for ${2:-correctness}.` and invoke `/review @file.go`. Quoted arguments, positional values, all-argument variables, defaults and slices are supported. `/expand /review @file.go` previews the expanded text offline.
- A typed `@path` attaches text from the working copy. Use `@"name with spaces.md"` for spaces. No references are expanded from inside the template. Do not include private text. Attachments count against a 128 KiB input guard.

[Skills](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/skills.md) · [Templates](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/prompt-templates.md) · [Terminal](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/usage.md)

## Terminal and tools

Use Tab to complete commands or files, arrows for editing and input history, Ctrl+J for a new line and Ctrl+O to switch the detail of subsequent tool output. Pasted newlines inside a bracketed paste do not submit commands. Ctrl+P cycles models. Shift+Tab cycles supported thinking levels. Use `/theme dark`, `light` or `plain` for basic output colors. This is a line editor, without Pi's full-screen layouts, image input or complete Markdown rendering.

The default tools remain read, bash, edit and write. Select `--tools read,grep,find,ls` for optional read-only tools, or `--no-tools` for none. The selected set is intersected with the task permission. Listing, regular expression search and file glob matching are also available locally as `/ls`, `/grep` and `/find`. `!ls` saves an observation for the next prompt. `!!ls` does not append it. Both use the existing command allowlist. `gofmt -w a.go b.go` validates all candidates before replacing any. No unrestricted shell or network access is granted to the model.

## Automation

Offline examples from a terminal with the executable on its path:

```sh
media-code --mode json /files
echo '{"id":"a","type":"get_state"}' | media-code --mode rpc
```

For **one billable task** use `--mode json` with a prompt or `--mode rpc` with a command stream. Add `--live --key-file PATH --allow read` on Windows. `work` permits candidate edits. `test` permits approved isolated checks as well. Set `--requests N` to control spend. The process-level permission applies once, on the initial session. Queue corrections with `steer` or `follow_up` while a prompt is active. No RPC message can apply or roll back. No tool arguments or private reasoning appear in event records. Visible text and file observations can still be sensitive.

Supported RPC operations include prompt, steer, follow_up, abort, clear_queue, compact, get_state, get_messages, get_session_stats, get_entries, get_tree, get_fork_messages, get_last_assistant_text, get_commands, new_session, switch_session by project ID, set_session_name, fork, clone, export_html, get_available_models, set_model, cycle_model, get_available_thinking_levels, set_thinking_level and cycle_thinking_level. Paid structured mode locks the model chosen at launch. RPC and [JSON events](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/json.md) implement a subset of [Pi's protocol](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/rpc-commands.md). Treat field shapes as specific to this release.

## Embedding

The [Go SDK](../sdk/sdk.go) exposes Open, Prompt, Query and Close. Supply a provider callback for a DeepSeek-shaped request or use the Windows key file helper. A trusted host can register Go tool callbacks by name and JSON schema. These run only with explicit edit and command permission. Validate parameters inside each callback. Callbacks execute in the host process and must cooperate with cancellation. They are trusted application code. Do not load untrusted code. The CLI never loads project code as a plugin.

[AttachMCP](../sdk/mcp.go) uses an already connected stream and an explicit tool list. It supports text results and the [2025-06-18 lifecycle](https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle) over JSONL. The host starts the server, controls credentials and closes the stream. No remote transport setup, automatic package installation or TypeScript runtime is included. See [the executable SDK example](../sdk/sdk_test.go).

## Reproduce

Run `go test -count=1 -parallel=1 ./internal/picore ./sdk` on Linux. The [tree tests](../internal/picore/tree_test.go), [project resource tests](../internal/picore/resources_test.go), [terminal and protocol tests](../internal/picore/protocol_test.go) and [tool selection tests](../internal/picore/selection_test.go) exercise independent copies. SDK tests use an in-memory server. No paid key is required.
