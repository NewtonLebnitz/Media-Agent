# Pi comparison and operating limits

This Go implementation tracks [Pi 1.10.0](https://github.com/earendil-works/pi/tree/23b38e60d3506a7fefc2b31db65e680f4d7a8350). It implements a useful subset. A matching command name does not promise identical flags, events, providers or extension behavior.

## Start offline

Run the executable in a small project or select one with `--cwd PROJECT`. Keep the session home outside it.

```sh
media-code --version
media-code --cwd PROJECT --home PRIVATE --offline --verbose --use-theme dark
media-code --cwd PROJECT --home PRIVATE --no-session -p /files
media-code --cwd PROJECT --home PRIVATE --export SESSION_ID review.html
media-code --cwd PROJECT --home PRIVATE --fork SESSION_ID
```

The HTML destination is a new filename under the private per-project session directory. Export reads the saved session without refreshing it. Fork copies the current path into a new session. `--session-id` opens or creates a session using a lowercase 24-digit hexadecimal ID or a lowercase UUID. Use this option by itself for interactive work. A temporary session cannot resume, import, branch or apply. Paid calls still keep a minimal usage receipt with counters and pending state. Explicit exports and preference changes can persist.

Use `--agent-dir` as an alias for the private home. `--models` accepts a comma-separated cycle. `--provider deepseek` is the configured CLI provider. `--system-prompt` and `--append-system-prompt` take literal guidance and retain the host's working-copy rules. A live positional prompt opens as an editable draft. The explicit `--stdin` option prepends piped prompt text to one authorized live JSON task. Pipes are never taken as consent.

## Use attachments

Run with `--images --live --model deepseek-flash` on a trusted project. Check the entire text scope before giving consent. Mention a specific file, for example `Explain @panel.png` or `Compare @"panel one.jpg" @panel.png`. Check the filenames and dimensions before confirming. Task inputs can reach the configured provider. Never attach private screenshots casually.

- [DeepSeek chat content parts](https://api-docs.deepseek.com/api/create-chat-completion) carry re-encoded PNG data. The loader decodes PNG or JPEG pixels and drops metadata. It does not rotate by EXIF, edit the original or fetch URLs.
- Up to four files per task, each at most 2 MiB, 4,096 pixels on either side and 2,097,152 pixels total. The combined encoded data budget is 4 MiB. Links and paths outside the project are rejected.
- Image bytes stay out of saved chat, exports and public events. The prompt, file names and model's text description can remain. Images may be resent across tool calls within that task. Mention them again for another task. Model file tools cannot fetch new binary files.
- A new RPC prompt can supply Pi-shaped `images` containing `type` set to `image`, base64 `data` and `mimeType` set to `image/png` or `image/jpeg`. Enable images first. In-flight image steering is rejected. The SDK supports `Options.Images` and `PromptWithImages`.
- Flash was checked against a public Go PNG fixture. V4 Pro remains text-only here. There is no clipboard screenshot capture or terminal image protocol.

## Type, edit and review

Type `/` for commands or `@` for files. Use arrows to highlight a choice, then Tab or Enter to insert it. A second Enter submits the text. Escape dismisses suggestions first. Press Ctrl+R to search prior input using the current draft, then repeat to cycle. Ctrl+Up and Ctrl+Down move through history directly. Ctrl+] jumps to the next typed character. Ctrl+Alt+] jumps back if the terminal delivers it.

The syntax highlighter recognizes common keyword, string, operator, number, comment and function tokens in displayed code blocks. It is a lightweight line lexer. It does not parse language grammars. `--tui-mode regular` selects scrolling output. `fullscreen` is the normal interactive view. Use `--use-theme dark` for color. The system option uses terminal ANSI colors without querying the terminal palette.

[Pi's edit algorithm](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/src/core/tools/edit-diff.ts) informed the normalized fallback. Exact matches win after line-ending normalization. When exact text is absent, the host tries typographic quotes, dash variants, special spaces and trailing whitespace. Ambiguous and overlapping ranges are rejected. Each edit maps back to original byte offsets. New lines use the starting line's ending and unrelated text stays byte-identical. This differs from Pi's line overlay in edge cases. Inspect `/diff` before applying any edit.

## Local resources and extensions

[Pi packages](https://github.com/earendil-works/pi/blob/23b38e60d3506a7fefc2b31db65e680f4d7a8350/packages/coding-agent/docs/packages.md) can include code. This terminal only discovers data from default directories. Review project resources, then use `/trust on` and `/reload`. The host accepts root instructions, `.pi/SYSTEM.md` and `.pi/APPEND_SYSTEM.md` as guidance. The `.pi/settings.json` entry below adds skills, prompts and themes under `.pi/kits/review/`.

```json
{"packages":["./kits/review"]}
```

Place `SKILL.md` under `skills/NAME/`, Markdown templates under `prompts/` and JSON palettes under `themes/`. Remote declarations, filtered manifests and executable package contents are not installed. Use `--no-extensions` to skip local package and keyboard discovery. Other switches include `--no-context-files`, `--no-skills`, `--no-prompt-templates`, `--no-themes` and `--no-builtin-tools`. You may also explicitly load individual project files with repeated `--skill`, `--theme` or `--prompt-template` options. Explicit files can be read without turning on broader project trust.

A palette such as `.pi/themes/sea.json` supports named variables, hexadecimal colors and indexed terminal colors. Choose it with `/theme sea`.

```json
{"vars":{"sea":"#228866"},"colors":{"accent":115,"syntaxKeyword":"sea","syntaxString":114}}
```

Add optional Alt-letter bindings for editing functions in `.pi/keybindings.json`, for example `{"tui.editor.undo":"alt+z"}`. The binding reader does not allow project-defined submit, consent or shell actions. A terminal may reserve some keys.

A trusted Go host can register tools, listen to public events, veto tool calls with `Options.BeforeTool`, and add commands using `Options.Commands`. A command has a name, a callback and optional picker choices. A returned `Panel` can display a message, status text, up to four widget lines and an editable draft. Use `Agent.Interactive(ctx)` to start the host's terminal. Only the person can submit a draft. [The tests](../internal/picore/extensions_test.go) exercise the picker, command result, panel reset and veto. The host owns extension code and must enforce its own permissions. Registered code runs in the Go process.

## What remains different

| Area | Supported | Open work |
| --- | --- | --- |
| Providers | DeepSeek CLI and a Go provider callback | Other built-in providers, browser OAuth and credential refresh |
| Extensions | Go hooks, commands, picker, widget, status, registered tools, local data packages | TypeScript compatibility, npm and Git package installation and updates, arbitrary UI components |
| Tools | Selected text tools, grouped edits, restricted commands and [native Windows or isolated Linux checks](terminal.md#windows-native-go-checks) | General PowerShell and Bash, JavaScript code mode, deferred tool search |
| MCP | Host-supplied streams and local stdio in the Go SDK | Remote transport, OAuth, server manager and tools on demand |
| Sessions | Branches, forks, visible-text Pi v3 import and export, local HTML and optional Gist | Lossless tool and media round trips, branch summaries and Radius sharing |
| Terminal | Multiline input, completion, shortcuts, syntax colors and palettes | Arbitrary key remaps, exact highlighting and layout parity, rendered image previews |
| RPC | Command handlers, streaming, controls and image prompts | Full schema parity, live image steering and the complete extension UI protocol |

The [command guide](pi-commands.md) covers the current session and tool contract. Treat compatibility as feature-specific. Passing a subset of cases does not certify complete Pi parity.
