# Telegram Access Request and Admin Approval Design

## Goal

Let nontechnical users request access to the private KitchenOS Telegram bot without finding or copying their numeric Telegram user ID. A single configured administrator approves or rejects requests through inline buttons in the same bot.

The feature must preserve KitchenOS's private, allowlist-gated security model. Unknown users may enter only the onboarding flow; they must never reach the AI agent, memory commands, image handling, or ordinary chat processing before approval.

## Scope

This version provides:

- one configuration-controlled Telegram administrator;
- automatic normal KitchenOS access for that administrator;
- a restricted `/start` experience for unknown private users;
- a one-tap access-request button;
- private administrator notifications with Approve and Reject buttons;
- durable, encrypted request state and durable approved-user grants;
- continued support for the existing static Telegram user-ID allowlist; and
- idempotent request and decision handling across retries and restarts.

Revoking previously approved users is deliberately deferred to a later feature. Phone-number verification, group onboarding, multiple administrators, a web administration interface, and automatic approval are also out of scope.

## Administrator Bootstrap

Add one required Telegram-transport setting:

```dotenv
KITCHENOS_TELEGRAM_ADMIN_USER_ID=123456789
```

The value must be a positive Telegram user ID. Configuration validation fails before polling begins when the Telegram transport is selected and the setting is missing or invalid.

The configured administrator:

- is automatically authorized to use KitchenOS normally;
- is the only identity allowed to approve or reject requests;
- does not need a separate entry in the static user allowlist or approval table; and
- must open the bot and press Start once before Telegram permits the bot to send private approval notifications.

An approved ordinary user never receives administrator privileges. Administrator authorization is checked directly against the configuration value, not against mutable database state.

## User Experience

### Unknown user

An unknown user opens the bot's `t.me` link and presses Start. KitchenOS responds in the private chat:

```text
Welcome to KitchenOS 👋

This is a private bot. Tap below to request access.

[Request access]
```

Only `/start` and the access-request callback are accepted from an unknown user. Other text, commands, photos, contacts, and unsupported updates are ignored without invoking the shared chat service.

After the user taps Request access, KitchenOS confirms:

```text
Your access request was sent. You will receive a message here after it is reviewed.
```

Repeated taps reuse the active request and do not send duplicate administrator notifications.

### Administrator

KitchenOS sends the configured administrator a private message:

```text
New KitchenOS access request

Name: Grandma

[Approve] [Reject]
```

The display name is derived from Telegram's user object and is used only in this private administrator message and the encrypted request payload. It is never used as identity or authorization evidence.

After a decision, KitchenOS edits the administrator message to show the final state and removes the active buttons. Repeated or concurrently delivered callback queries return the already-recorded decision without changing it.

### Decision notification

Approval sends the applicant:

```text
You are approved! 🎉

You can now send a message or food photo to KitchenOS.
```

Rejection sends a polite denial without exposing administrator details. A rejected user may submit another request after a ten-minute cooldown.

## Authorization Model

Telegram access is granted when any one of these conditions is true:

1. the sender ID equals the configured administrator ID;
2. the sender ID is present in the existing static Telegram allowlist; or
3. a durable approved-user grant exists for the sender ID.

Authorization is evaluated before media download, command dispatch, memory lookup, or agent execution. Existing private-chat, bot-sender, and supported-input checks remain in force.

Unknown users are routed to a separate onboarding handler. The onboarding handler has no dependency on the AI responder, command handler, or user memory service. Callback queries are similarly routed by type and never converted into chat input.

## Telegram API Changes

The long poller will request both `message` and `callback_query` update types.

The Telegram client boundary will add the minimum methods required to:

- send a message with an inline keyboard;
- answer a callback query so the Telegram client stops displaying its progress indicator; and
- edit the administrator message after a final decision.

Callback data contains an action and a base64url-encoded token carrying at least 128 bits of cryptographic randomness. The complete callback payload must remain within Telegram's 64-byte limit. It contains no raw Telegram user ID, display name, chat ID, phone number, or authorization state.

The callback handler checks the callback sender before resolving or acting on the token. Non-administrator decision callbacks are answered with a generic unauthorized response and do not reveal whether the token or request exists.

## Persistence

Add a backward-compatible KitchenOS SQLite migration for Telegram access requests and grants. Storage is exposed through a small transport-facing interface so Telegram orchestration does not depend on SQL details.

### Access requests

Each request records:

- an HMAC-derived lookup key for the applicant Telegram user ID;
- an HMAC-derived lookup key for the random callback token;
- an encrypted payload containing the applicant user ID and display name needed for notifications;
- state: pending, approved, rejected, or expired;
- creation, decision, and expiry timestamps;
- the Telegram administrator message ID needed to remove stale buttons; and
- notification-delivery state where retries are safe.

Only one active pending request may exist per applicant. Pending requests expire after 24 hours. Expiration is enforced during lookup and normal lifecycle cleanup; an expired callback cannot authorize a user.

### Approved grants

An approved-user grant is keyed by an HMAC-derived representation of the Telegram user ID. The raw user ID is not stored as searchable plaintext.

Pending encrypted request data is retained until the request expires or reaches a decision. After the applicant decision notification succeeds or fails permanently, the encrypted applicant payload and administrator message identifier are cleared. If notification fails transiently, they may be retained for retry for up to seven days. Rejected and expired request metadata is retained for 30 days to enforce cooldown and support operational diagnosis, then deleted. Approved request metadata is retained for 30 days independently of the durable grant, then deleted.

Approval and the request transition to approved occur in one SQLite transaction. This makes a repeated callback idempotent and prevents a request from being both approved and rejected.

Approved grants persist until a future revocation feature removes them. The migration does not modify existing kitchen-memory tables or retention behavior.

## State and Idempotency

The request state machine is:

```text
missing ──request──> pending
pending ──approve──> approved
pending ──reject───> rejected
pending ──timeout──> expired
rejected ──after cooldown/request──> pending
expired ──request──> pending
```

Approved applicants do not create new requests; `/start` enters normal authorized behavior. A pending request is reused. A rejection permits a new request only after ten minutes.

Telegram callback redelivery, duplicate button taps, process restarts, and concurrent callbacks all observe the stored terminal decision. Only the first valid pending-to-terminal transition performs the decision notification workflow.

## Failure Handling

- If request persistence fails, the user receives a generic temporary-failure response and no administrator notification is attempted.
- If the administrator notification fails transiently, the pending update remains retryable under the existing per-update delivery budget. A later user tap may also retry notification without creating another request. A permanent administrator delivery failure leaves the request pending and records the identifier-safe failure state.
- If approval is committed but notifying the applicant fails, the user is still authorized. Notification failure must not roll back or duplicate the grant.
- If editing the administrator message fails, the recorded decision remains authoritative. Subsequent taps receive the existing decision.
- Telegram `retry_after`, retryable server errors, permanent recipient errors, and fatal bot errors use the structured delivery classification introduced by the Telegram delivery-hardening work.
- If the administrator has never started the bot or has blocked it, startup remains successful, but access requests record an actionable, identifier-safe administrator-notification failure.
- Application cancellation does not acknowledge unfinished callback or notification work.

## Privacy and Logging

Never log:

- raw applicant or administrator IDs;
- callback tokens or callback payloads;
- applicant names;
- chat or message IDs;
- user messages, photos, or contacts; or
- decrypted request data.

Structured logs may include the event name, request state, decision type, retry attempt, delay, and broad failure classification. Error wrapping must preserve structured Telegram errors without exposing token-bearing URLs.

## Compatibility

- Existing entries in `KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE` continue to authorize users.
- The configured administrator does not need to appear in that file.
- WhatsApp filtering and authorization remain unchanged.
- Existing approved Telegram deployments require the new administrator setting when Telegram is selected.
- No live Telegram token or network access is required by automated tests.

## Testing

Focused tests will cover:

- Telegram administrator configuration parsing and validation;
- automatic administrator access;
- unchanged static allowlist access;
- an unknown user's restricted `/start` path;
- ordinary unknown messages, commands, and photos never reaching chat handling;
- request creation, pending reuse, 24-hour expiry, and ten-minute rejection cooldown;
- encrypted applicant payloads and HMAC-derived lookup keys;
- administrator notification markup containing opaque callback data only;
- rejection and approval notifications;
- callbacks from the wrong user, forged tokens, expired requests, and non-private contexts;
- idempotent repeated and concurrent approval callbacks;
- transactional approval grant creation;
- authorization persistence across process restart;
- notification and message-edit failures preserving the stored decision;
- callback cancellation and retry behavior;
- unchanged Telegram delivery retry, ordering, and worker limits; and
- unchanged WhatsApp allowlist behavior.

Before handoff, run formatting, focused package tests, the complete normal test suite, the complete race suite, vet, a production build, diff checks, and a privacy-focused review of logs and persisted fields.

## Operational Guidance

The README will instruct the operator to:

1. configure the administrator user ID locally;
2. add the bot token and existing encryption key;
3. open the bot from the administrator account and press Start once;
4. start KitchenOS; and
5. share only the bot's public `t.me` link with prospective users.

The operator no longer needs to ask ordinary users to find their Telegram user ID. The static allowlist remains available for bootstrap and emergency access.

## Out of Scope

- Revoking approved grants.
- Multiple administrators or delegated approval.
- Phone-number collection or verification.
- Group, channel, or bot-account onboarding.
- Approval through a web dashboard, CLI, or WhatsApp.
- Automatic approval based on username, display name, contact relationship, or phone number.
- A general-purpose outbound notification queue.
