# Offline checks and shared request limits

The Linux CLI has two offline rehearsals and two optional public trials. Ordinary local investigations and repairs stay offline. The optional trials only use built-in public Go examples.

## Try one decision without an account

After [building the CLI](../../README.md#build), run these commands in any directory. No workspace initialization, file selection or key is needed.

```sh
media-code rehearse mock
media-code rehearse replay
```

Both commands should read the first four lines of file 2, including `return ms / 1000 * 1000`. Inspect `Mode`, `Source`, `Action`, `Result` and `NetworkRequests`.

- **Mock** passes an artificial tool call through the DeepSeek response parser.
- **Replay** rebuilds request 2 from the alpha.2 public continuation. It checks the format version, model and exact request hash before using the recorded read action. The original HTTP response was never saved.
- Both use the same action checks and file reader as a normal investigation. They use embedded data and never open a task, read a credential or fall back to a provider. A mismatch stops the check. These checks cannot tell you how a live model would answer today.

## Share a budget between two public tasks

Use an initialized trusted directory. Replace each uppercase placeholder with a value from the preceding output. The following commands only create local records and show requests.

```sh
media-code batch-open 2 32768 1024
media-code trial BATCH
media-code repair-trial BATCH
media-code preview INVESTIGATION_ID INVESTIGATION_HEAD
media-code repair-preview REPAIR_ID REPAIR_HEAD
media-code batch BATCH
```

Copy `Batch` from the first result. Each task returns its own `Task.ID` and `Task.Head`. A budget can be selected only at task creation. Without a batch, public tasks are preview only, including older tasks. You cannot upgrade a local investigation to a public trial.

In this example, the two tasks have **two calls in total**. Each reservation spends one call and the exact JSON body size. It also sets aside 512 output tokens. A verified receipt releases unused output capacity. With a 43-token reply, the remaining output budget is 981. With no receipt, it stays at 512.

| Limit | Allowed range for a batch | Per request or task |
| --- | --- | --- |
| Calls | 1 to 64 | Up to 4 per investigation and 2 per repair |
| Request body bytes | 1 to 1,048,576 | Up to 16,384 per call |
| Output tokens | 512 to 32,768 | 512 must be available before each call |

A preview shows the exact body, endpoint, model and remaining limits. `CallsRemaining` is a ceiling. The next request must still fit all three limits. Recheck the batch before sending if other tasks are active.

An attached preview now includes `Admission`. Check all reasons, the required amounts, available amounts and shortfalls. For example, one remaining call with 469 output tokens still falls 43 short of the required 512. Sending checks the current batch again in the reservation transaction.

Task status can show both `Metering` and `Action` for the same request. A known token count can accompany an unusable or discarded answer. An unconfirmed request retains its reservation. Legacy task counters describe the task's own history. Use the matching batch to inspect consumption. An inconsistent link blocks further sends for that task.

## Approve a request only when you intend to pay for it

The preview includes `SHA256` for checking the body. An eligible preview also has `Approval`, which binds that body to its endpoint, model, task, current task head and batch. This value protects against selecting the wrong request. Anyone with access to the workspace can compute it. It is neither a secret nor proof of a person's identity.

- [Investigation](investigate.md) uses `send ID HEAD APPROVAL`.
- [Repair](repair.md) uses `repair-send ID HEAD APPROVAL`. Creating a candidate still requires separate review and approval.

Both commands require a private pipe on standard input for a temporary DeepSeek key. Keep keys out of arguments, source, chat and logs. The CLI never saves a key for future use. A task with an old head, a closed batch or an insufficient balance cannot authorize another call. Each new request needs its own preview.

## Check what happened

Use `batch BATCH` for spending and `status ID` for task progress. The two histories record different facts. A rejected answer can have valid usage, and a parsed answer can still fail the host's tool checks.

- `Ledger.Requests` shows task and request IDs, task kind, request digest, bytes, response ID hash and reported token counts when available. `Stage` describes the exchange. A missing stage means only the reservation is confirmed. A short exchange can take zero milliseconds.
- `KnownInput` and `KnownOutput` count verified usage. `Unknown` counts reservations without usable receipts. A duplicate response ID within this batch cannot release capacity twice. Timeouts, a crash or a failed receipt write can leave the entire reservation charged. There is no automatic retry or refund.
- To stop new reservations, use `batch-close BATCH BATCH_HEAD` with the latest head from `batch`. Closing is permanent. A request already in progress may finish and report usage. The remaining balance is then informational.
- `list` includes chains with phases `batch` and `batch-closed`. The legacy `Tasks` field in `audit` counts all chains, including batches.

## Scope and design

The [gateway](../../cmd/media-code-linux/gateway.go) validates approval and the current public task. [One SQLite transaction](../../cmd/media-code-linux/batch.go) records a reservation in the task and batch before dispatch. The network call runs outside the transaction. The host checks task controls again before applying the decision. Public task and batch histories use the existing version 2 database. No new service, driver or model is required.

These limits cover **one batch in one trusted workspace**. Other batches, other workspaces and the [portable probe](investigate.md#3-optional-portable-trial) have independent budgets. Restoring an older database can restore old balances. Local history cannot protect against someone who controls the files. Request bytes are not input tokens. Provider billing may differ from the recorded usage. There is no currency or account-wide cap.
