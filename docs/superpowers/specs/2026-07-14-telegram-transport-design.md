# Telegram Transport Design

## Goal

Add Telegram as a private, allowlist-gated testing transport for KitchenOS while preserving WhatsApp as the intended production transport and keeping a clean path to a future dedicated application.

The first release supports private text messages, deterministic commands, and photo input through Telegram long polling. Exactly one transport runs per process. Agent behavior, Gemini integration, tools, encrypted kitchen memory, session serialization, and delivery transactions remain transport-neutral.

## Principles

- Telegram is an adapter around the existing KitchenOS application, not a second implementation of the agent loop.
- Private access is authorized by stable numeric Telegram user IDs, never usernames or display names.
- WhatsApp filtering remains unchanged: no groups, non-allowlisted private chats, or unauthorized outgoing-chat behavior may be enabled.
- Transport-specific identifiers are namespaced so Telegram and WhatsApp sessions cannot collide.
- Cross-transport identity linking is explicit future work; KitchenOS must not infer that a Telegram user and WhatsApp phone number represent the same person.
- The design targets a reliable private bot and the first 1,000 users without adding a gateway service, queue, or multi-replica polling coordinator.

## Runtime Selection and Configuration

Add `KITCHENOS_TRANSPORT` with supported values `whatsapp` and `telegram`. The default remains `whatsapp` to preserve existing behavior.

Telegram adds:

- `TELEGRAM_BOT_TOKEN`: required only when the selected transport is `telegram`.
- `KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE`: optional path to a newline-delimited numeric user-ID allowlist, defaulting to `data/allowed_telegram_users.txt`.

WhatsApp database and phone-allowlist settings are validated only when WhatsApp is selected. Telegram settings are validated only when Telegram is selected. Shared Gemini, application database, memory encryption, MCP, and logging settings remain required as they are today.

Startup logs include the selected transport and allowlist path but never the bot token or raw Telegram identifiers. The bot token, local allowlist, databases, and runtime files remain excluded from version control.

## Architecture

Introduce `internal/chat` as the transport-neutral inbound-message service. It receives a normalized input, handles deterministic commands, invokes the serialized agent runner, applies common reply and delivery rules, and returns a reply for the selected adapter to send.

The normalized input contains:

- transport name;
- namespaced session ID;
- idempotent input ID;
- text or caption;
- zero or one provider-neutral image attachment; and
- transport metadata suitable for the existing redacting logger.

The service depends on the existing small interfaces for agent execution, command handling, and delivery tracking. It does not import Telegram or WhatsApp types.

`internal/telegram` owns Bot API communication, long polling, Telegram update filtering, numeric-user-ID authorization, photo selection and download, and reply sending.

`internal/whatsapp` continues to own WhatsApp connectivity, QR handling, WhatsApp filtering, image download, and reply sending. Its accepted inputs delegate to the shared chat service. Refactoring must preserve all existing WhatsApp filtering tests and behavior.

`cmd/kitchenos` constructs the shared model, memory, tools, sessions, runner, coordinator, commands, and chat service once. It then constructs and runs only the configured transport adapter.

## Telegram Client Boundary

Implement the required Telegram Bot API surface with Go's `net/http` behind a small client interface. The initial surface consists of:

- `getMe` for startup authentication;
- `deleteWebhook` before polling;
- `getUpdates` for long polling;
- `getFile` and file download for photos; and
- `sendMessage` for replies.

The client decodes Bot API success and error envelopes, uses context-aware requests, bounds response bodies, closes response bodies, and never logs request URLs containing the token. Tests use a local HTTP server or a fake client rather than the real Telegram service.

A third-party Telegram framework is intentionally unnecessary for this limited API surface. The client interface permits replacing the implementation later without affecting the chat service or agent runtime.

## Authorization and Accepted Inputs

The Telegram allowlist parser accepts one base-10 numeric user ID per non-empty line. Blank lines and comments may be ignored. Malformed, non-positive, or duplicate entries produce deterministic behavior; malformed entries fail startup and duplicates collapse harmlessly.

An update is accepted only when all of the following hold:

- it contains a normal message update;
- the chat is private;
- the sender exists and is not a bot;
- the sender's numeric ID is allowlisted; and
- the message contains usable text, a caption, or a photo.

Groups, supergroups, channels, edited messages, callbacks, service messages, unsupported media, bot senders, and unauthorized users are ignored before media download or agent invocation. Ignored updates may emit reason-coded logs without raw identifiers.

Accepted sessions use `telegram:<user-id>`. Input IDs use `telegram:<chat-id>:<message-id>` so repeated delivery maps to the same durable transaction. Metadata identifies the transport and relevant chat/message source using the existing redaction policy.

## Photo Handling

Telegram represents a photo as several sizes. Select the largest available size, preferring declared file size and dimensions deterministically. Use `getFile`, then download the file with the request context.

Keep the existing application limit of 10 MiB even if Telegram permits a larger download. Reject a photo before download when its declared size exceeds the limit, enforce a bounded HTTP read, and check the actual downloaded size again. Oversized or failed downloads receive the existing style of friendly retry message and never invoke the model.

Telegram photo metadata may not preserve the original MIME type. Detect a supported image MIME type from downloaded bytes, accept only model-supported image formats, and produce an `agent.Attachment` with image kind, detected MIME type, and bytes. Caption text becomes the user message content; a photo without a caption receives a concise neutral prompt suitable for image analysis.

## Long-Polling Lifecycle

At startup, validate the bot token with `getMe`. Delete any existing webhook because Telegram does not allow a webhook and `getUpdates` to operate together. Then request only ordinary message updates with a positive long-poll timeout.

Process each fetched batch concurrently under the existing per-session coordinator, allowing unrelated sessions in that batch to progress without reordering one user's conversation. Request the next batch with an offset one greater than the highest fetched update only after every update in the current batch has either completed processing or been deterministically ignored. If the process exits before advancing the offset, Telegram redelivers the batch; duplicate accepted inputs remain safe because the existing run transaction uses the normalized input ID for idempotency.

Transient network errors, timeouts, and server failures use bounded exponential backoff with jitter. Telegram flood-control responses use the server-provided retry delay. Authentication, malformed configuration, and unrecoverable API responses fail startup or terminate the transport with contextual errors. Cancellation interrupts polling, backoff, downloads, and sends promptly.

Only one process may long-poll a bot token in this version. Multi-replica coordination and webhooks are deferred until hosting requirements justify them.

## Reply and Delivery Semantics

The shared chat service preserves the current transaction policy:

1. handle a deterministic command or run the agent;
2. return a non-empty normal or safe fallback reply;
3. ask the adapter to send the reply; and
4. mark the durable inbound receipt delivered only after all reply segments are accepted and the agent run itself succeeded.

Telegram text is split when necessary to respect the Bot API message-length limit. Splitting prefers paragraph, newline, sentence, and whitespace boundaries before a hard Unicode-safe boundary. Segments are sent sequentially to preserve order. If any segment fails, delivery is not marked complete, allowing the encrypted response to be replayed on a duplicate inbound update.

The initial version sends plain text without parse mode so model-generated Markdown cannot break Telegram formatting or create malformed entities. Rich formatting, streaming drafts, reactions, and typing indicators are out of scope.

## Logging and Security

Use structured events consistent with the WhatsApp adapter: transport readiness, update received, update ignored with reason, input accepted, image failure, agent failure, send failure, retry, and shutdown.

Never log:

- the Telegram bot token or a URL containing it;
- message or caption bodies;
- image bytes;
- raw user or chat IDs when identifier redaction is enabled; or
- memory encryption material.

The existing redacting logger must cover Telegram user IDs, chat IDs, message IDs, and update IDs. Authorization happens before expensive work. No Telegram update can weaken or bypass the separate WhatsApp phone allowlist.

## Testing

Add focused tests for:

- transport defaults and conditional validation;
- Telegram token and allowlist configuration;
- allowlist parsing, comments, duplicates, and invalid IDs;
- private, group, channel, bot, unsupported, and unauthorized update filtering;
- text, photo caption, photo without caption, and largest-photo conversion;
- declared and actual 10 MiB image limits, MIME detection, and download failure;
- namespaced session IDs, stable input IDs, and redacted metadata;
- `getUpdates` offsets, duplicate updates, cancellation, retry backoff, flood-control delay, and webhook removal;
- command handling without model execution;
- agent failure, empty replies, sequential segmentation, partial-send failure, and delivery tracking;
- same-session serialization and unrelated-session concurrency; and
- regression coverage for the refactored WhatsApp text, command, image, failure, and delivery paths.

Before handoff, run fresh:

```text
go test -count=1 ./...
go test -count=1 -race ./...
go vet ./...
go build -buildvcs=false ./cmd/kitchenos
gofmt verification
git diff --check
```

No live Telegram token is required for automated tests. A short manual smoke test may use a locally configured bot and allowlisted account after the automated suite passes.

## Documentation and Operations

Update the README and example environment documentation with:

- creating a bot through BotFather;
- obtaining the tester's numeric Telegram user ID without treating a username as authorization;
- selecting the Telegram transport;
- configuring the token and allowlist file;
- running locally with long polling;
- the single-poller restriction; and
- supported message types and the 10 MiB application image limit.

Startup should report a clear error if an existing webhook cannot be removed, the token is invalid, the allowlist is absent or empty, or transport-specific configuration is inconsistent.

## Out of Scope

- Running Telegram and WhatsApp simultaneously in one process.
- Telegram webhooks or a public HTTP server.
- Groups, channels, topics, inline mode, callback queries, or broadcast messaging.
- Voice, audio, video, documents, stickers, locations, or contact messages.
- Telegram keyboards, rich Markdown/HTML rendering, streaming, or message editing.
- Cross-transport identity linking or memory migration.
- A separate gateway service, message broker, distributed lock, or multiple poller replicas.
- Changes to WhatsApp authorization policy.
