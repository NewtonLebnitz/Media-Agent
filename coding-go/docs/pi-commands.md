# Coding terminal 0.8.0-rc.5

[Inspect a Go project with `media-code prepare`](prepare.md)

[Indexed workspaces and independent review](indexed.md)

[Attachments, local packages, launch options, SDK extensions and remaining Pi gaps](pi-compatibility.md)

Use [the terminal guide](terminal.md) for setup and [the original decision record](pi-stage-one.md) for the model loop. This revision compares the [24 built-ins](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/slash-commands.ts) of Pi v1.10.0 with what you can run today. It does not claim file, SDK or extension compatibility.

## Try two approaches

Open a small trusted project. Name the session with `/name subtitles`. Ask a question. Type `/tree` to select a question or answer by name or number. Arrow keys move, typing filters, Enter selects and Escape leaves the menu. An asterisk marks the active path. Enter `/tree ID` to navigate. Selecting a user message puts its text back into the editor. For newly recorded prompts this restores the original template, skill or `@file` reference. Resubmitting reads the current copy once. Earlier or imported transcripts have only the stored text. Edit and submit it to start another path. Revisit the other answer by ID. Use `/fork USER_ID` to start a **separate session** before a previous question or `/clone` to copy the active path into a separate session.

Changing history keeps the current candidate files. A fork or clone gets an independent copy of those files. Neither action rewinds the disk. Inspect `/diff`. Switching branches invalidates the previous review. Interrupted tool groups stay together. Unknown usage blocks branching and resending.

## Command comparison

| Pi commands | Go behavior |
| --- | --- |
| `/name`, `/new`, `/resume`, `/session`, `/quit` | Project-local sessions. Use `/search WORD` to match names and the first request. Resume by ID. |
| `/tree`, `/fork`, `/clone` | Stable numbered nodes and an editable draft. [Session behavior](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/sessions.md). No automatic summary of the path you leave. |
| `/compact` | In live mode, confirm one tool-free summary of older exchanges. An optional focus follows the command. Keep the full transcript. |
| `/trust`, `/reload` | Trust is off by default. Use `/trust on` for supported project Markdown, `/trust off` to unload. Previous messages remain. Reload skills and prompts from disk. Root instructions come from the current copy. |
| `/settings`, `/thinking`, `/model`, `/scoped-models` | Text controls for thinking level, project trust, theme, Flash and V4 Pro. Model scope controls cycling for the session. Only Flash was used in live acceptance. The cost display uses the [pinned catalog](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/ai/catalog/providers/deepseek.ts) without discounts and omits historical turns saved by earlier versions. |
| `/export`, `/import` | HTML or JSONL exports contain visible conversation text. Use `/export notes.jsonl` and `/import notes.jsonl`. Only new files inside this project's private session folder are allowed. Import creates a fresh session without provider fields, tool calls, permissions or test receipts. The active path is the default. See the v3 text subset below. |
| `/copy`, `/changelog`, `/hotkeys` | Copy the last answer in a terminal. Windows uses clip.exe and Linux requests OSC 52 clipboard access. Non-interactive reads just print. Terminal policies may ignore OSC 52. |
| `/login`, `/logout`, `/share`, `/bug` | Configure credentials, disconnect, preview and optionally publish a secret GitHub Gist, or compose a bug report link. See below. |

## Interactive controls

Start `/settings`, `/model`, `/thinking`, `/scoped-models`, `/resume`, `/tree` or `/fork` without arguments for a searchable terminal picker. Type a command with an argument to skip the menu. `/settings show` prints current settings. Queue modes, reconnect preferences, automatic compaction, model cycling scope, theme, thinking and trust persist in local project preferences. Choosing a different active model affects this run. Check the model before approving a task.

- In an interactive `--live` run, `/login deepseek` takes a temporary key at a hidden prompt. `/login deepseek save` creates a Windows current-user encrypted file in this project's private session folder. Existing keys cannot be overwritten. On later live starts, an explicit `--key-file` takes precedence. `/logout deepseek` disconnects. Removing a managed project key requires a second command with a confirmation code. Explicit external files stay intact. This does not revoke a key at the provider.
- `/share` saves an HTML preview locally. Read it carefully. Attached source, prompts, answers and local observations may contain secrets. For optional publishing, use a dedicated Gist token via `/login github` in a live terminal and enter the confirmation shown by `/share`. It is valid once for that session and content. This sends the reviewed HTML to the [GitHub Gists API](https://docs.github.com/en/rest/gists/gists#create-a-gist) as a secret Gist. Anyone with the link can read it. An unknown upload result is never retried. `/logout github` forgets the process-only token. No Radius account, OAuth or Git credential helper is used.
- `/bug DESCRIPTION` prints a prefilled issue URL for this project. The description and runtime version will appear in browser history if you open it. No conversation or diagnostic archive is included. Remove sensitive details before composing the link and review the report on GitHub.

## Exchange a text history

Use `/export notes.jsonl` for the active path or `/export --tree notes.jsonl` to include other branches. The v3 JSONL header includes the project path. The export timestamp and placeholder usage fields describe a text projection. They cannot reconstruct historical billing. HTML exports contain the visible active path only.

Put a trusted transcript in the selected project's private session directory alongside its session JSON files, then run `/import notes.jsonl`. Empty transcripts are accepted. Local v1 logs remain readable. For [Pi v3](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/session-manager.ts), the recorded working directory must match. A free, lowercase UUID or local ID is retained. A collision or unsupported ID gets a fresh ID. The importer keeps user and assistant text and their branch relationships, skips media, tool events and provider thinking, and rejects malformed or dangling entries. It starts from the current disk snapshot. Verify the history before a new live request.

## Use a project skill or template

Inspect a project's Markdown before trusting it. The host reads the root instruction file in precedence order, starting with `AGENTS.override.md`, then `AGENTS.md` and then `CLAUDE.md`. It stays inside the selected project. No home directories, parent directories or executable project hooks are loaded. A malformed or oversized resource set is blocked.

- Put a skill in `.pi/skills/check/SKILL.md` or `.agents/skills/check/SKILL.md`. Use simple frontmatter with `name` and `description`. Automatic discovery sends a description and a path for the read tool. With `disable-model-invocation: true` the skill is available only via `/skill:check REQUEST`.
- Save a prompt under `.pi/prompts/review.md`. Try `Review $1 for ${2:-correctness}.` and invoke `/review @file.go`. Quoted arguments, positional values, all-argument variables, defaults and slices are supported. `/expand /review @file.go` previews the expanded text offline.
- A typed `@path` attaches text from the working copy. Use `@"name with spaces.md"` for spaces. No references are expanded from inside the template. Do not include private text. Attachments count against a 128 KiB input guard.

[Skills](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/skills.md) · [Templates](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/prompt-templates.md) · [Terminal](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/usage.md)

## Terminal and tools

### Terminal display and input

Open an interactive terminal at least 17 columns wide and six rows tall. Use a wider window for the whole status line. `--plain`, `TERM=dumb` or missing dimensions select the scrolling interface. JSON, RPC and print output do not use the full-screen view.

| Key | Action |
| --- | --- |
| Page Up / Page Down | Scroll half a screen or page through a picker. Submit to return to the latest entry. |
| Ctrl+O | Expand or fold tool output, including the current session's earlier results in view. |
| Arrows, Ctrl+B / Ctrl+F | Move by visible character. Up and Down move between wrapped lines, then recall history. |
| Alt+B / Alt+F, Ctrl+Left / Ctrl+Right | Move by word in terminals that forward these keys. |
| Home / End or Ctrl+A / Ctrl+E | Jump to the start or end of the current logical line. |
| Ctrl+U / Ctrl+K | Cut to the beginning or end of the line. |
| Ctrl+W / Alt+D, Ctrl+Y, Alt+Y | Cut a word to the left or right. Consecutive cuts combine. Ctrl+Y inserts the last cut. Alt+Y cycles earlier cuts immediately after insertion. Up to 32 entries share 128 KiB per session in memory. |
| Ctrl+- | Undo an input edit. Submit or cancel clears undo. History is separate. |
| Ctrl+D | Delete at the cursor. Exit when the draft is empty. |
| Ctrl+J | Insert a newline. Shift+Enter also works when the terminal sends an extended key code. |
| Enter / Alt+Enter | Submit, or guide a running task. Alt+Enter during work queues a follow-up. |
| Tab / Shift+Tab / Ctrl+P | Complete a command or file, cycle thinking effort, or cycle models. |
| Esc / Ctrl+C | Cancel the current input or action. |

Use `/theme dark`, `/theme light` or `/theme plain` for color. Bracketed paste inserts text without executing embedded newlines. The host keeps login input out of the view and history. Permissions still require confirmation.

The terminal follows Pi's [editor](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/tui/src/components/editor.ts), [bindings](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/tui/src/keybindings.ts) and [Markdown component](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/tui/src/components/markdown.ts). [Goldmark](https://github.com/yuin/goldmark) parses completed replies. [Uniseg](https://github.com/rivo/uniseg) measures grapheme clusters and cell widths. The view shows headings, lists, quotes, code and tables. Narrow tables stack their cells. Inline emphasis keeps text markers. Links and HTML remain inert. Streaming text is plain until completion. Colored themes highlight code tokens. Image input is opt-in. There is no inline image rendering or complete Pi extension UI.

For small machines the view retains up to 256 blocks and 512 KiB, with a 128 KiB limit per block and a 2,400-row scroll window. Very large replies use plain text. The screen shows a tail during streaming and rebuilds from the final public message. View limits do not shorten saved messages or provider inputs. Use `/export` for the recorded conversation. An oversized diff disables apply. Use `/select` with fewer files or reopen with `--plain` for review.

### Editing files

The [edit tool](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/edit.ts) now takes `path` and an `edits` array. Group up to 128 non-overlapping replacements for one file. Each `oldText` must resolve to a unique range in the same snapshot, with a normalized fallback. The whole file stays unchanged if a match fails. Re-read after a successful edit. Legacy single replacements remain accepted. The guarantee applies to one file at a time.

The default tools remain read, bash, edit and write. Select `--tools read,grep,find,ls` for optional read-only tools, or `--no-tools` for none. The selected set is intersected with the task permission. Listing, regular expression search and file glob matching are also available locally as `/ls`, `/grep` and `/find`. `!ls` saves an observation for the next prompt. `!!ls` does not append it. Both use the existing command allowlist. `gofmt -w a.go b.go` validates all candidates before replacing any. No unrestricted shell or network access is granted to the model.

## Automation

Offline examples from a terminal with the executable on its path:

```sh
media-code --mode json /files
echo '{"id":"a","type":"get_state"}' | media-code --mode rpc
```

For **one billable task** use `--mode json` with a prompt or `--mode rpc` with a command stream. Add `--live --key-file PATH --allow read` on Windows. `work` permits candidate edits. `test` also permits Go checks. [On Windows](terminal.md#windows-native-go-checks), native code runs with your user permissions. Set `--requests N` to control spend. The process-level permission applies once, on the initial session. Queue corrections with `steer` or `follow_up` while a prompt is active. No RPC message can apply or roll back. No tool arguments or private reasoning appear in event records. Visible text and file observations can still be sensitive.

Offline `--mode rpc` denies commands by default. Add `--rpc-commands read` for snapshot commands or `--rpc-commands test` for the restricted Go runner. Live RPC uses the existing `--allow` grant. Both require the bash tool and the initial session. `excludeFromContext` keeps the observation out of the history. Queue modes accept `one-at-a-time` or `all`. `abort_retry` stops a pending reconnect only before any request body was sent. Disabling automatic compaction stops an overfull turn instead of silently dropping messages.

Supported RPC operations include set_steering_mode, set_follow_up_mode, set_auto_compaction, set_auto_retry, abort_retry, bash, abort_bash, prompt, steer, follow_up, abort, clear_queue, compact, get_state, get_messages, get_session_stats, get_entries, get_tree, get_fork_messages, get_last_assistant_text, get_commands, new_session, switch_session by project ID, set_session_name, fork, clone, export_html, get_available_models, set_model, cycle_model, get_available_thinking_levels, set_thinking_level and cycle_thinking_level. Paid structured mode locks the model chosen at launch. RPC and [JSON events](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/json.md) implement a subset of [Pi's protocol](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/rpc-commands.md). Treat field shapes as specific to this release.

## Embedding

The [Go SDK](../sdk/sdk.go) exposes Open, Prompt, Query and Close. Supply a provider callback for a DeepSeek-shaped request or use the Windows key file helper. A trusted host can register Go tool callbacks by name and JSON schema. These run only with explicit edit and command permission. Validate parameters inside each callback. Callbacks execute in the host process and must cooperate with cancellation. They are trusted application code. Do not load untrusted code. The CLI never loads project code as a plugin.

[AttachMCP](../sdk/mcp.go) uses an already connected stream and an explicit tool list. It supports text results and the [2025-06-18 lifecycle](https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle) over JSONL. The host starts the server, controls credentials and closes the stream. No remote transport setup, automatic package installation or TypeScript runtime is included. See [the executable SDK example](../sdk/sdk_test.go).

[StartMCP](../sdk/stdio.go) lets trusted host code launch an explicitly selected local executable with an absolute directory, argument list and supplied environment. The child runs with host privileges. Never derive executable settings from project files or model replies. Close the returned handle. Cancellation of a queued call leaves the active request alone. An interrupted active call closes the stream. The 30-second call deadline includes queue time. Only the direct process is managed. [Process example](../sdk/stdio_test.go).

## Reproduce

Run `go test -count=1 -parallel=1 ./internal/picore ./sdk` on Linux. The [tree tests](../internal/picore/tree_test.go), [project resource tests](../internal/picore/resources_test.go), [terminal and protocol tests](../internal/picore/protocol_test.go) and [tool selection tests](../internal/picore/selection_test.go) exercise independent copies. SDK tests exercise both an in-memory peer and an independent local Unicode counter over stdio. No paid key is required.
