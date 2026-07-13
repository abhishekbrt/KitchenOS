# Telegram Transport Implementation Plan

## Objective

Implement the approved Telegram long-polling transport while keeping KitchenOS agent, command, memory, and delivery behavior transport-neutral. Preserve all WhatsApp allowlist and private-chat restrictions.

Source design: `docs/superpowers/specs/2026-07-14-telegram-transport-design.md`.

## Working Rules

- Work only on `feature/telegram-transport`.
- Use focused red-green tests for every behavior change.
- Keep each commit independently buildable and narrowly scoped.
- Do not stage or modify the unrelated `EXPLAINER/` tree or restore `stash@{0}` on this branch.
- Do not require a live Telegram token in automated tests.
- Run `go test` on the affected package after each task and the full verification suite before handoff.

## Task 1: Add Transport-Aware Configuration

Files:

- Modify `internal/config/config.go`.
- Modify `internal/config/config_test.go`.
- Modify `cmd/kitchenos/main_test.go` if bootstrap validation is covered there.

Steps:

1. Add failing tests for the default `whatsapp` transport, explicit `telegram`, invalid transport values, Telegram-only required settings, and WhatsApp-only required settings.
2. Add constants for supported transports and the default Telegram allowlist path.
3. Add `Transport`, `TelegramBotToken`, and `AllowedTelegramUsersFile` to `config.Config` and environment loading.
4. Make validation conditional: WhatsApp database and phone allowlist are required only for WhatsApp; token and Telegram allowlist path are required only for Telegram. Shared model, application database, memory encryption, MCP, and logging validation remains unchanged.
5. Run `go test ./internal/config ./cmd/kitchenos`.
6. Commit with an imperative message such as `Add transport-aware configuration`.

## Task 2: Expand Identifier Redaction for Telegram

Files:

- Modify `internal/logging/logging.go`.
- Modify `internal/logging/logging_test.go`.

Steps:

1. Add failing table tests for Telegram `user_id`, `chat_id`, `update_id`, and existing message/session identifiers in nested and top-level attributes.
2. Extend the sensitive-key classification without changing raw-identifier mode.
3. Confirm message text, captions, tokens, and URLs are never introduced as log attributes by later tasks.
4. Run `go test ./internal/logging`.
5. Commit as `Redact Telegram transport identifiers`.

## Task 3: Extract the Transport-Neutral Chat Service

Files:

- Add `internal/chat/service.go`.
- Add `internal/chat/service_test.go`.
- Add `internal/chat/types.go` if needed to keep interfaces focused.
- Modify `internal/whatsapp/bot.go`.
- Modify `internal/whatsapp/bot_test.go`.

Steps:

1. Add failing chat-service tests for ordinary agent input, deterministic commands, attachments, metadata propagation, agent fallback, empty output, send failure, and delivery marking.
2. Define provider-neutral `Input` and a small sender callback/interface. Keep responder, command handler, and delivery tracker interfaces in `internal/chat` rather than the WhatsApp package.
3. Implement a service that:
   - validates normalized input;
   - invokes commands before the model;
   - builds `agent.RunRequest`;
   - sends non-empty command or agent replies through the supplied sender;
   - marks durable delivery only after a successful agent run and successful send; and
   - preserves the existing safe fallback semantics.
4. Refactor WhatsApp accepted-message handling to construct `chat.Input` and provide a WhatsApp sender. Keep WhatsApp connection, filtering, media download, sent-message suppression, and QR behavior in `internal/whatsapp`.
5. Remove superseded WhatsApp-local interfaces and delivery helper only after equivalent shared tests pass.
6. Run `go test ./internal/chat ./internal/whatsapp` and `go test -race ./internal/chat ./internal/whatsapp`.
7. Commit as `Extract transport-neutral chat handling`.

## Task 4: Implement Telegram Allowlist and Update Filtering

Files:

- Add `internal/telegram/allowlist.go`.
- Add `internal/telegram/allowlist_test.go`.
- Add `internal/telegram/types.go` for the minimal Bot API update shapes.
- Add `internal/telegram/filter.go`.
- Add `internal/telegram/filter_test.go`.

Steps:

1. Add failing allowlist tests for comments, blank lines, whitespace, duplicates, malformed values, non-positive values, missing files, and empty allowlists.
2. Parse numeric IDs into an encapsulated set with an `Allows(int64)` query.
3. Define only the Telegram JSON fields needed for updates, users, chats, messages, photos, files, and API errors.
4. Add failing filter tests for private allowlisted text, captions, photos, groups, supergroups, channels, bot senders, missing senders, unauthorized users, service messages, and unsupported media.
5. Normalize accepted identifiers as `telegram:<user-id>` sessions and `telegram:<chat-id>:<message-id>` inputs. Produce metadata using sensitive-key names covered by logging redaction.
6. Ensure filtering happens before any media download or model work.
7. Run `go test ./internal/telegram`.
8. Commit as `Add Telegram authorization and filtering`.

## Task 5: Implement the Minimal Telegram HTTP Client

Files:

- Add `internal/telegram/client.go`.
- Add `internal/telegram/client_test.go`.

Steps:

1. Build tests around `httptest.Server` for `getMe`, `deleteWebhook`, `getUpdates`, `getFile`, file download, `sendMessage`, API error envelopes, malformed JSON, non-2xx responses, oversized bodies, and cancellation.
2. Inject the HTTP client and API base URL for tests while constructing the production URL internally from the token.
3. Implement context-aware JSON requests with bounded response reads and closed bodies.
4. Represent Telegram API failures with a typed error carrying the status/error code, description safe for diagnostics, and optional `retry_after` value.
5. Ensure errors and logs never expose the token-bearing URL.
6. Run `go test ./internal/telegram`.
7. Commit as `Add minimal Telegram Bot API client`.

## Task 6: Add Telegram Photo Conversion

Files:

- Add `internal/telegram/photo.go`.
- Add `internal/telegram/photo_test.go`.
- Modify `internal/telegram/filter.go` or normalized input types as needed.

Steps:

1. Add failing tests for deterministic largest-photo selection, missing declared sizes, declared oversize rejection, actual oversize rejection, bounded reads, download errors, MIME detection, supported MIME types, captions, and captionless photos.
2. Keep a single shared application constant or helper for the 10 MiB input limit so WhatsApp and Telegram cannot drift.
3. Fetch Telegram file metadata, download with context, and enforce the limit before and during the read.
4. Convert supported image bytes into `agent.Attachment`; supply a concise neutral analysis prompt when no caption exists.
5. Return stable, friendly user replies for oversized and failed downloads without invoking the agent.
6. Run `go test ./internal/telegram ./internal/whatsapp`.
7. Commit as `Support Telegram photo input`.

## Task 7: Add Reply Segmentation and Telegram Sending

Files:

- Add `internal/telegram/reply.go`.
- Add `internal/telegram/reply_test.go`.

Steps:

1. Add failing tests for replies below the Telegram limit, paragraph/newline/whitespace boundaries, Unicode-safe hard boundaries, empty replies, exact boundaries, and multiple sequential segments.
2. Implement plain-text segmentation with no Telegram parse mode.
3. Send segments in order and stop at the first failure.
4. Make the Telegram sender report success only when every segment succeeds so the shared chat service does not mark partial delivery complete.
5. Test flood-control errors without sleeping by injecting a timer/backoff seam where retry belongs.
6. Run `go test ./internal/telegram`.
7. Commit as `Add reliable Telegram reply delivery`.

## Task 8: Implement Long Polling and Batch Acknowledgement

Files:

- Add `internal/telegram/bot.go`.
- Add `internal/telegram/bot_test.go`.

Steps:

1. Add failing tests for startup authentication, webhook removal without dropping pending updates, allowed update selection, initial offset, successful offset advancement, deterministic ignores, batch concurrency, same-session serialization through the shared coordinator, cancellation, transient retries, bounded backoff, jitter bounds, flood-control delays, and fatal authentication errors.
2. Introduce injectable client, clock/timer, and randomness seams so tests do not sleep or call Telegram.
3. On startup, call `getMe`, remove any webhook, and log readiness without identifiers or secrets.
4. Long-poll only ordinary message updates with a positive timeout.
5. Process each fetched batch concurrently, wait until every update is completed or deterministically ignored, then advance the offset past the highest update.
6. On shutdown, cancel outstanding polls, downloads, sends, and retry waits, then wait for active handlers to exit.
7. Run `go test ./internal/telegram` and `go test -race ./internal/telegram ./internal/chat`.
8. Commit as `Add Telegram long polling`.

## Task 9: Wire the Selected Transport into Application Startup

Files:

- Modify `cmd/kitchenos/main.go`.
- Modify `cmd/kitchenos/main_test.go`.

Steps:

1. Extract shared application construction only as far as needed to test transport selection without creating a live Gemini or transport client.
2. Add failing tests showing that exactly one configured adapter starts and that Telegram mode does not initialize WhatsApp storage or require QR setup.
3. Construct the shared chat service once from the runner, commands, transaction, and logger.
4. In WhatsApp mode, load the phone allowlist and run the existing client through the shared service.
5. In Telegram mode, load the numeric allowlist, construct the HTTP client, and run the long poller.
6. Keep signal cancellation and memory cleanup common to both modes.
7. Run `go test ./cmd/kitchenos ./internal/whatsapp ./internal/telegram ./internal/chat`.
8. Commit as `Wire Telegram transport startup`.

## Task 10: Document Local Telegram Testing

Files:

- Modify `README.md`.
- Modify `.gitignore` only if the required Telegram allowlist/runtime patterns are not already covered; do not restore the unrelated stashed version wholesale.
- Add or modify a safe example environment file only if one already exists and contains no secrets.

Steps:

1. Document BotFather setup, token configuration, numeric tester-ID discovery, the allowlist file, transport selection, long-poll startup, supported input types, the 10 MiB image limit, and the one-poller restriction.
2. Clearly state that tokens, local allowlists, databases, and runtime data must not be committed.
3. Confirm WhatsApp remains the default and its security policy is unchanged.
4. Run documentation-related tests, including prompt or configuration tests affected by examples.
5. Commit as `Document Telegram development transport`.

## Task 11: Full Verification and Manual Smoke-Test Handoff

Steps:

1. Run `gofmt` on all changed Go files and confirm a subsequent `gofmt -l` prints nothing.
2. Run `git diff --check`.
3. Run `go test -count=1 ./...`.
4. Run `go test -count=1 -race ./...`.
5. Run `go vet ./...`.
6. Run `go build -buildvcs=false -o /tmp/kitchenos ./cmd/kitchenos` so verification does not create a repository artifact.
7. Review the complete branch diff for secrets, raw Telegram identifiers in logs, unrelated files, weakened WhatsApp filters, and missing configuration documentation.
8. Verify `EXPLAINER/` and `stash@{0}` remain outside the branch.
9. Provide a manual smoke-test checklist using a user-supplied local token: authorized text, command, image with caption, image without caption, unauthorized private account, group message, restart/redelivery behavior, and graceful shutdown.

## Completion Criteria

- Telegram text, commands, and photos work in allowlisted private chats through long polling.
- Unauthorized users, bots, groups, channels, and unsupported messages never reach the agent.
- WhatsApp behavior and security tests remain unchanged and passing.
- Only one configured transport starts per process.
- Replies and durable delivery receipts follow the approved semantics.
- Automated tests require no network access or real Telegram credentials.
- The full normal and race suites, vet, build, formatting, and diff checks pass with fresh output.
