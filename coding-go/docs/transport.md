# Model connections in the coding terminal

The previous CLI discarded the cause of a failed HTTP exchange. We know the second call of one trial failed before the CLI obtained a usable HTTP response. The old record cannot tell us whether the failure was in DNS, TCP, TLS or the response path. It does not establish an outage at the provider.

## Inspect a task

Use `/network` to inspect the last task, including after `/resume ID`. Each row contains a request number, connection attempt, stage, result, optional HTTP status, elapsed time, connection reuse and usage state. The saved entry also records the time to the first response byte in milliseconds when observed. `/session` shows the last row. A task without network activity has no rows.

For example, `#2.1 dns/temporary` followed by `#2.2 response/ok HTTP 200` means a name lookup failed before sending anything, then the second connection worked. Both rows belong to request slot 2.

| Result | What to expect |
| --- | --- |
| Not sent | A failed dial or TLS handshake established that no HTTP request started. A temporary error can trigger one more connection attempt. |
| Usage reported | The provider supplied usage. A response still has to pass parsing and tool validation. |
| Usage unknown | The client cannot establish the charge. The task stops and the session blocks further requests. Check provider usage before considering fresh work. |
| No previous record | Older sessions cannot reconstruct missing transport details. |

## Decisions

- Use one HTTP/1.1 connection pool per provider instance with at most one connection at a time. Keep an idle connection for up to 90 seconds. Retain server certificate verification and TLS 1.2 or later. The direct route is unchanged. The CLI does not select a system proxy or switch paths on error.
- Both connection attempts share the ten-minute request deadline. DNS and TCP share a 10-second dial timeout. TLS has a 10-second handshake timeout. A temporary failure before sending allows one cancellable 350 ms wait. The task limit remains eight model requests. A failed slot still counts.
- An error label alone cannot authorize a second attempt. Require affirmative failure of the dial or handshake and no acquired connection. Unknown delivery, post-write resets, redirects, HTTP errors including 429 and 5xx, broken bodies and incomplete streams never trigger an automatic replay. Certificate validation errors, missing domains and refused connections stop immediately. No automatic redirect or fallback to a different endpoint.
- A metered HTTP 200 with a finish reason of `length` can use one further request slot within the approved budget. The host drops the truncated calls, asks for one small action and removes conflicting batch guidance for that reply. A second truncation stops the task with `output limit reached`. This is a new model decision. It consumes a slot even on a reused connection. Partial tool arguments never run.
- Only fixed classifications, counters, timing, status and reuse enter network diagnostics. Do not persist raw network errors, response headers, addresses, credentials or additional copies of message content. The existing session still contains the approved task history. Keep it private.

## Reference and tests

Pi separates [request retry policy](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/ai/src/utils/provider-retry.ts) from [session recovery](https://github.com/earendil-works/pi/blob/5586a86d29fe24354db4ec52afe99b649f467697/packages/coding-agent/src/core/agent-session.ts#L3989-L4029). We adopt explicit classification, bounded attempts and cancellation. Our narrow approval and spending rules require stricter handling once the POST could have reached the service. See [Go HTTP transport](https://pkg.go.dev/net/http#Transport) and [client tracing](https://pkg.go.dev/net/http/httptrace#ClientTrace).

Run `go test -count=1 -v -run '^TestTransport' ./internal/picore` from the Go module. The test server uses loopback TLS and dummy credentials. It compares the two connection policies on eight calls and counts actual POSTs under fault injection. The tests also cover malformed messages, cancellation, redaction, persistence, and the usage lock after restarting. The full Linux workflow runs the package under the race detector.
