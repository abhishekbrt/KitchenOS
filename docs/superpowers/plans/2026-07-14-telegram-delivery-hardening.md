# Telegram Delivery Hardening Implementation Plan

## Objective

Repair Telegram delivery classification, poison-update handling, flood-control delay propagation, command replay, same-session ordering, and batch media concurrency according to `docs/superpowers/specs/2026-07-14-telegram-delivery-hardening-design.md`.

## Working Rules

- Work on `feature/telegram-transport`.
- Write a focused failing regression test before each behavior change.
- Keep WhatsApp authorization and filtering unchanged.
- Do not modify or stage `EXPLAINER/` or unrelated repository-local skill files.
- Do not create any Git commit unless the user explicitly approves it in chat immediately beforehand.
- Do not require a live Telegram token or network access for automated tests.

## Task 1: Preserve Telegram API Method Context

Files:

- Modify `internal/telegram/client.go`.
- Modify `internal/telegram/client_test.go`.

Steps:

1. Add failing tests showing that Bot API failures retain the invoked method, numeric code, description, and `retry_after` without leaking the bot token or token-bearing URL.
2. Add a method field to `APIError` and populate it for Bot API calls and file downloads.
3. Preserve `errors.Is` and `errors.As` behavior through the existing sanitized network-error boundary.
4. Add table tests for `sendMessage` `400`, `403`, `429`, and `5xx`, plus `getUpdates` `401`, `404`, and `409`.
5. Run `go test -count=1 ./internal/telegram -run 'TestClient|TestAPIError'`.

## Task 2: Introduce Structured Delivery Classification

Files:

- Add `internal/telegram/outcome.go`.
- Add `internal/telegram/outcome_test.go`.
- Modify `internal/telegram/reply.go` only as needed to preserve underlying errors.

Steps:

1. Add failing classification tests for cancellation, explicit `retry_after`, `429`, `5xx`, authentication failure, missing method, competing `getUpdates` poller, recipient-specific `sendMessage` `400`/`403`, and unknown network failures.
2. Define dispositions for completed, retryable, permanent, fatal, and canceled work.
3. Define an update result containing update ID, session ID, disposition, original error, and required delay.
4. Classify by method and broad error category; never parse human-readable Telegram descriptions.
5. Confirm retry delay uses the original `APIError` and exact `retry_after`.
6. Run `go test -count=1 ./internal/telegram -run 'TestClassify|TestRetryDelay'`.

## Task 3: Expose Encrypted Reply Receipt Operations

Files:

- Modify `internal/chat/types.go`.
- Modify `internal/memory/transaction.go`.
- Modify `internal/memory/store_test.go` or `internal/memory/memory_v2_test.go`.

Steps:

1. Add failing memory tests for missing receipt, pending encrypted reply, delivered receipt, command-reply recording, duplicate recording, and delivery marking.
2. Add a transport-neutral reply-receipt interface with lookup, record, and mark-delivered operations.
3. Refactor existing receipt lookup/encryption code so agent `RunTransaction` and direct command replies share one implementation.
4. Record command replies in the existing encrypted `inbound_receipts` table without a schema migration.
5. Ensure errors and tests never expose plaintext replies, input IDs, raw session IDs, or encryption keys in stored records or diagnostics.
6. Run `go test -count=1 ./internal/memory`.

## Task 4: Make Command Send Retries Idempotent

Files:

- Modify `internal/chat/service.go`.
- Modify `internal/chat/service_test.go`.
- Modify `cmd/kitchenos/main.go` if constructor wiring changes.

Steps:

1. Add failing service tests for:
   - command execution followed by send failure;
   - duplicate input replaying the cached command reply without a second command call;
   - successful replay marking delivery;
   - an already delivered command producing no command call and no reply; and
   - pending agent replies replaying without invoking the model.
2. Check the encrypted receipt before command or agent execution.
3. For a pending receipt, send the cached reply and mark it delivered on success.
4. For a delivered receipt, return without execution or sending.
5. After a command executes, record its encrypted response before the first send, then mark delivery after success.
6. Preserve the original sender error under `chat.ErrDelivery` so Telegram can classify it.
7. Document in code comments that command side effect and receipt recording are not atomic across a process crash.
8. Run `go test -count=1 ./internal/chat ./internal/memory ./cmd/kitchenos`.

## Task 5: Replace Boolean Update Results

Files:

- Modify `internal/telegram/bot.go`.
- Modify `internal/telegram/bot_test.go`.

Steps:

1. Replace `handleUpdate(...) bool` with a structured update result.
2. Add failing tests showing that sender errors remain available through `chat.ErrDelivery` and become the correct update disposition.
3. Treat ignored and successfully handled updates as completed.
4. Treat a successful friendly image-error reply as completed; classify failure to send that reply normally.
5. Treat model failures that successfully sent a fallback as completed, while delivery failures retain their original cause.
6. Add explicit structured logs for retryable, permanent, abandoned, and fatal results without logging private content.
7. Run `go test -count=1 ./internal/telegram -run 'TestBot|TestHandleUpdate'`.

## Task 6: Add Ordered, Bounded Session Workers

Files:

- Modify `internal/telegram/bot.go`.
- Modify `internal/telegram/bot_test.go`.
- Modify `internal/telegram/filter.go` only if a pre-download session key helper is required.

Steps:

1. Add deterministic failing tests for two same-session updates where the first photo download is blocked and a later text update is ready; assert completion remains in update order.
2. Add tests proving two different sessions can progress concurrently.
3. Add a 100-photo test with an instrumented fake downloader and assert no more than eight downloads are active simultaneously.
4. Sort updates by `update_id` before grouping.
5. Classify ignored updates without starting workers.
6. Group accepted updates by normalized session ID and process each group sequentially.
7. Use a semaphore or fixed worker mechanism to cap active session groups at eight.
8. Keep photo download, chat handling, and delivery inside the ordered session worker.
9. Ensure cancellation releases worker slots and waits for started workers to return.
10. Run `go test -count=1 -race ./internal/telegram ./internal/chat`.

## Task 7: Implement Prefix Offset Advancement and Terminal Cache

Files:

- Modify `internal/telegram/bot.go`.
- Modify `internal/telegram/bot_test.go`.

Steps:

1. Add failing table tests for:
   - all-terminal batches advancing to highest update plus one;
   - success followed by retry stopping at the retry update ID;
   - permanent failure followed by success advancing through both;
   - later successful results being cached when an earlier result retries;
   - redelivery reusing cached terminal results without repeated send/download work; and
   - cache cleanup after offset advancement.
2. Store terminal results by update ID only while an earlier retry prevents offset advancement.
3. Merge cached results with new results before calculating the terminal prefix.
4. Advance to the first nonterminal update ID, or highest terminal update ID plus one when all are terminal.
5. Do not advance canceled or incomplete work.
6. Run `go test -count=1 ./internal/telegram -run 'TestOffset|TestTerminalCache|TestBatch'`.

## Task 8: Add Per-Update Retry Budgets

Files:

- Modify `internal/telegram/bot.go`.
- Modify `internal/telegram/bot_test.go`.

Steps:

1. Add failing tests showing retry counts are independent per update.
2. Verify exact `retry_after` survives complete sender-to-poller integration.
3. Verify generic retryable errors use bounded exponential backoff with jitter.
4. Verify the tenth delivery failure becomes abandoned, advances the queue, and emits one high-signal log event.
5. Ensure permanent failures consume no retry budget.
6. Clear attempt state for terminal updates and offsets already acknowledged.
7. Keep polling-request retry behavior independent and unbounded for temporary pre-acceptance outages.
8. Run `go test -count=1 ./internal/telegram -run 'TestRetry|TestAbandon|TestPoll'`.

## Task 9: Handle Fatal Telegram Conditions

Files:

- Modify `internal/telegram/bot.go`.
- Modify `internal/telegram/bot_test.go`.

Steps:

1. Add failing integration-style bot tests for invalid authentication, missing Bot API method, and competing long poller.
2. Return fatal errors from batch processing to `Run` rather than converting them into retries.
3. Produce actionable errors identifying the operation without exposing the token or raw identifiers.
4. Confirm recipient-specific `sendMessage` `400`/`403` remains local and does not terminate the process.
5. Run `go test -count=1 ./internal/telegram -run 'TestFatal|TestPermanent'`.

## Task 10: Update Documentation and Operational Guidance

Files:

- Modify `README.md` only if operator-visible retry or competing-poller behavior needs explanation.
- Update the approved design document only if implementation reveals a necessary clarification; do not silently change scope.

Steps:

1. Document that permanent recipient failures are abandoned to protect global availability.
2. Document the ten-attempt in-process delivery budget and single-poller fatal error.
3. State the residual non-atomic command crash interval and partial multi-segment ambiguity concisely.
4. Ensure documentation contains no real IDs, tokens, messages, or private data.

## Task 11: Full Verification and Review

Steps:

1. Run `gofmt` on changed Go files, followed by `gofmt -l cmd internal` and require no output.
2. Run `git diff --check`.
3. Run `go test -count=1 ./...`.
4. Run `go test -count=1 -race ./...`.
5. Run `go vet ./...`.
6. Run `go build -buildvcs=false -o /tmp/kitchenos ./cmd/kitchenos`.
7. Review the complete diff for token leakage, raw identifiers, message/image content in logs, unrelated files, weakened WhatsApp filtering, and accidental changes to memory or health policy.
8. Confirm `.agents/`, `EXPLAINER/`, and unrelated work remain unstaged unless the user separately requests them.
9. Present the verification evidence and uncommitted diff to the user.
10. Ask explicitly whether the user wants a commit; do not commit without a new affirmative answer.

## Completion Criteria

- Permanent recipient errors cannot poison the Telegram update queue.
- `retry_after` reaches the poller unchanged and is honored.
- Delivery retry cannot re-execute a command whose reply was recorded.
- Same-session updates execute in Telegram update order.
- No more than eight session/media workers execute concurrently.
- Offsets advance through the largest terminal prefix without losing retryable work.
- Per-update delivery retries are bounded at ten attempts.
- Fatal process-level Telegram errors terminate with actionable, token-safe diagnostics.
- WhatsApp security behavior remains unchanged.
- All required verification commands pass with fresh output.
