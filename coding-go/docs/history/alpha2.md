# Why the model trial is separate

Historical design notes. Start with the [current terminal](../terminal.md) for everyday use.

The first offline loop can only choose the tool assigned to its current phase. Connecting an API directly to that loop would still leave the program in charge of the search order. For investigations the provider supplies a decision, and the host checks what that decision is allowed to do.

## 1. Keep local files out of the network path

A task gets its mode at creation. An offline task accepts manual actions. A network trial has a fixed question, two compiled-in Go snippets and a small set of clarification choices. Trials cannot switch modes. Local file names, absolute paths, the history database, unrelated tasks and environment data are outside the request structure. The portable probe has no workspace reader at all.

This limits usefulness on new code. It also gives the first trial a scope that a user can check without relying on secret detection in arbitrary source files.

## 2. Separate deciding from doing

The [provider contract](../../cmd/media-code-linux/deepseek.go) takes the goal, bounded observations and remaining turn count. It builds the request and returns one action with a usage receipt. The host [interprets the action](../../cmd/media-code-linux/research_tools.go) using numbered inputs. There is no write action, shell, arbitrary URL or permission change.

The first adapter uses [DeepSeek Chat Completions](https://api-docs.deepseek.com/api/create-chat-completion/) and [tool calls](https://api-docs.deepseek.com/guides/tool_calls/). The service can return several calls. Reject the whole response if there is more than one. Use complete JSON and a bounded body. Check field names, duplicates, size, completion status, model, call type, usage totals and tool arguments locally. Do not forward opaque messages or hidden reasoning. Keep streaming and parallel actions out of this experiment.

## 3. Reserve a request before sending

The [CLI driver](../../cmd/media-code-linux/research_driver.go) rebuilds the reviewed body, compares its digest, commits a request ID and reserves a slot before calling the provider. It releases the database transaction before the network operation. The executor lock prevents two running turns in the same workspace. Pause and cancel can still change the head. A response with a stale head cannot advance the task.

A server may bill a request even when the connection fails. Keep the pending record. Explicit discard counts it as unknown. Never refund or resend automatically. A repeated response ID in the same investigation cannot count twice. Accepted usage totals exclude unknown outcomes. Four calls, response and body limits are per public task. Dollar amounts depend on the provider.

The [portable probe](../../cmd/media-code-linux/sample_probe.go) has a narrower purpose. It has one exclusive local receipt and syncs each reservation before calling the same provider. It stops on errors and cannot recover in place. A different directory would have a new receipt, so this is not an account-wide limit.

## 4. Check the evidence separately

Search returns locations. A read returns a bounded excerpt. Use physical lines even in files with Go line directives. Validate that the cited line was actually read, including end-of-file clipping. For the public example require a read from each input. These checks do not establish that the explanation is correct. Never count an analysis as a verified repair.

## 5. Close the tool phase when the public sample is complete

A live trial returned multiple actions after both snippets were available. The earlier adapter still required a tool call at this point. Keep the rejection of ambiguous replies. Once the host verifies coverage of every physical line against the embedded sample, it sends a separate JSON-only request without any tools. The request selects the response parser. A reply cannot switch modes. Treat empty content, duplicate fields, partial completions and actions attached to reports as failures.

The portable probe recognizes one historical failure sequence and can spend the remaining fourth slot on a reviewed report. It regenerates the prior request digests from the two compiled samples. A new exclusive receipt is required before dispatch. The program never infers authorization from the prior receipts alone.

## 6. Release gates

Run a tiny tool fixture first. Test the standalone transport with fake credentials and an injected HTTP transport. Run the full offline Go suite, selected race tests and a separate process-level CLI check. Reject skipped tests in the full suite. CI has read-only repository permissions. It receives no model API keys. A real call requires a separate user decision.

Inputs must be trusted local files in an isolated workspace. The process has no operating system sandbox. Read-only operation limits what the tools implement. It cannot protect against a compromised host, replaced executable, hostile local process or a coherent rollback of all task history.
