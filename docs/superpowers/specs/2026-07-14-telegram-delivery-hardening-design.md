# Telegram Delivery Hardening Design

## Goal

Prevent one Telegram delivery failure from indefinitely blocking the polling queue, preserve Telegram flood-control delays, make command redelivery safe after send failure, and correct the related ordering and memory-pressure risks in batch processing.

The repair remains within the existing single-process long-polling architecture. It reuses the encrypted inbound-receipt table and does not add a general outbound queue, worker service, or distributed coordination.

## Confirmed Problems

The current Telegram adapter reduces every update outcome to a Boolean. That loses the underlying `APIError`, so the poller cannot distinguish transient, permanent, rate-limited, and fatal failures. A failed update causes the complete batch to be fetched and processed again without advancing the offset.

This produces five coupled defects:

1. a permanent recipient error can poison the unconfirmed update queue indefinitely;
2. `retry_after` is discarded on reply delivery failures;
3. deterministic commands execute again when their reply send fails;
4. same-session updates can acquire the session mutex out of arrival order; and
5. a full batch can download up to 100 near-limit photos concurrently.

Telegram considers updates confirmed when a subsequent `getUpdates` request advances beyond their update IDs. Its errors may include response parameters such as `retry_after`, while exact numeric error codes are documented as subject to change. The implementation must therefore preserve structured errors and classify them using response parameters, broad status categories, and API method context rather than matching human-readable descriptions.

## Structured Outcomes

Replace Boolean update and batch results with structured outcomes carrying:

- update ID;
- normalized session ID when accepted;
- disposition;
- original error;
- retry delay when supplied by Telegram; and
- delivery-attempt count.

The dispositions are:

- `completed`: successful, deterministically ignored, or already delivered;
- `retryable`: network failure, flood control, or Telegram server failure;
- `permanent`: recipient-specific request failure that retrying cannot repair; and
- `fatal`: process-level configuration, authentication, API-method, or competing-poller failure.

`APIError` will record the Bot API method that returned it. Error wrapping from the HTTP client through reply segmentation, chat service, update handling, and batch aggregation must retain `errors.Is` and `errors.As` behavior.

## Error Classification

Apply classification in this order:

1. application cancellation stops processing without acknowledging incomplete work;
2. an explicit positive `retry_after` is retryable using that exact delay;
3. `429` is retryable;
4. `5xx` is retryable;
5. invalid bot authentication is fatal;
6. a `getUpdates` conflict from another poller is fatal;
7. a missing Bot API method is fatal; and
8. recipient-specific `sendMessage` `400` or `403` failures are permanent.

Unknown network errors remain retryable. Unknown Bot API client errors default conservatively according to method and broad category, and their structured details are logged without tokens, message content, or raw identifiers.

Permanent delivery failures are acknowledged and logged so one unreachable recipient cannot block other users. They do not mark the durable receipt as successfully delivered.

## Bounded Delivery Retry

Track delivery failures by Telegram update ID in process memory. Retry at most ten times during one process lifetime.

For retryable failures:

- use the greatest explicit `retry_after` required by the retryable portion of the fetched batch;
- otherwise use bounded exponential backoff with jitter;
- retain the first uncompleted update as the next polling offset; and
- increment only the attempts for updates that actually require retry.

After ten attempts, change that update to an abandoned terminal result, emit a high-signal structured error, and allow offset advancement. Clear retry state when an update becomes terminal or the polling offset passes it. Restarting the process resets the in-memory counter, which is acceptable for this private single-process deployment.

Cache terminal update results that occurred after an earlier retryable result in the same batch. If Telegram returns those later updates again before the offset can pass them, reuse the cached terminal result instead of repeating delivery or media work. Clear this cache as soon as the offset advances beyond each update. The durable receipt remains the cross-restart defense for accepted command and agent inputs.

Polling failures are distinct from delivery failures. When `getUpdates` itself fails, no user update has been accepted, so temporary Telegram or network outages may continue retrying without abandoning messages.

## Ordered and Bounded Batch Processing

Sort every fetched batch by `update_id`. Perform authorization and deterministic ignore classification without downloading media.

Group accepted updates by normalized session ID. Process each session's updates sequentially in sorted update order, keeping photo download inside that ordered worker. Run no more than eight session workers concurrently. Ignored updates produce terminal results without consuming a worker slot.

This provides FIFO behavior per session while permitting bounded cross-session concurrency. At most eight large images can be downloaded or retained by Telegram workers at once, bounding attachment payload memory near 80 MiB plus normal processing overhead instead of roughly 1 GiB.

After all started work returns, order results by update ID and calculate the largest terminal prefix:

- advance beyond completed, permanent, or abandoned updates;
- stop at the first retryable result and use its update ID as the next offset;
- return immediately for any fatal result; and
- do not acknowledge canceled or otherwise incomplete work.

Updates processed successfully after an earlier retryable result may be delivered by Telegram again. Durable receipts must make those repeats no-ops or cached-reply replays rather than repeated state transitions.

## Command Reply Receipts

Expose transport-neutral receipt operations from the existing encrypted memory transaction:

- look up an input receipt by session ID and input ID;
- record an encrypted completed reply for an input; and
- mark a reply delivered after the transport succeeds.

Before command or agent execution, the shared chat service checks the receipt:

- a delivered receipt completes without sending or executing again;
- a pending receipt with an encrypted reply sends that cached reply and marks it delivered on success; and
- a missing receipt proceeds normally.

For a deterministic command, execute the command, record its encrypted reply, send it, and mark it delivered. A send failure leaves the reply pending. Telegram or WhatsApp redelivery then sends the cached reply without re-running the command.

The agent path continues using the existing `RunTransaction`, but the shared preflight receipt lookup may short-circuit duplicate agent input before invoking the runner.

This guarantees command idempotency for the reported send-failure path. It does not guarantee atomic exactly-once execution across a process crash or database failure between the command's side effect and recording its response. Closing that interval requires redesigning each command to perform its mutation and receipt write in one SQLite transaction, or adopting a durable command/outbound queue. The implementation and documentation must state this residual limitation.

## Reply Segmentation Limitation

Telegram replies are split into sequential segments. If some segments succeed and a later segment has an ambiguous network failure, replay may duplicate previously accepted segments because the receipt stores the logical reply rather than per-segment progress.

Durable segment-level delivery state is outside this repair. Explicit Telegram API errors for an unsent segment retain their classification and delay, but an ambiguous transport failure cannot prove whether Telegram accepted the request.

## Logging and Security

Add structured events for:

- permanent delivery abandonment;
- delivery retry with attempt and delay;
- retry-budget exhaustion;
- fatal Telegram configuration or polling conflict;
- command-reply replay; and
- batch concurrency or cancellation failures where actionable.

Continue redacting session, chat, user, message, and update identifiers. Never log tokens, token-bearing URLs, message/caption text, image bytes, command confirmation tokens, cached replies, or decrypted memory data.

## Test Design

Add focused regression tests covering:

- permanent `sendMessage` `400` and `403` results becoming terminal without blocking later offsets;
- `429` and positive `retry_after` flowing through sender, chat service, update result, and batch delay unchanged;
- `5xx` and network failures remaining retryable with their original cause;
- authentication, missing method, and competing-poller failures terminating the bot;
- retry attempts incrementing per update and the tenth failure becoming abandoned;
- offset advancement through the terminal prefix and stopping at the first retryable update;
- command execution followed by send failure, redelivery from encrypted receipt, and no second command execution;
- delivered command duplicates producing no mutation or reply;
- same-session FIFO behavior with a deliberately slow first photo and later text message;
- concurrent progress for different sessions;
- a maximum of eight simultaneous media downloads across a 100-photo batch;
- cancellation during workers and retry waits without acknowledging incomplete updates;
- unchanged WhatsApp filtering and shared receipt behavior; and
- no token, identifier, message, image, or decrypted reply leakage in error logs.

Before handoff, run fresh formatting, diff, focused package tests, the complete normal suite, the race suite, vet, and a build to `/tmp`.

## Out of Scope

- A durable general-purpose outbound queue or separate delivery worker.
- Multi-process long-poll coordination.
- Atomic command mutation and receipt recording across crashes.
- Durable per-segment Telegram delivery progress.
- Changes to Telegram authorization, supported media, WhatsApp filtering, memory retention, or health-consent policy.
