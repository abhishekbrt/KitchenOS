# KitchenOS

KitchenOS v1 is a Go CLI bot that connects a private WhatsApp or Telegram chat to a provider-agnostic AI agent loop. The first provider implementation uses Google AI Studio/Gemini.

## Run

```bash
go run -buildvcs=false ./cmd/kitchenos
```

Put your Google AI Studio key and transport settings in `.env` before running. WhatsApp remains the default transport.

On first run, scan the terminal QR code from WhatsApp's linked devices screen. The session is stored in `data/whatsapp.db` by default.

## Configuration

- `GEMINI_API_KEY`: required Google AI Studio API key.
- `KITCHENOS_TRANSPORT`: optional active chat adapter, `whatsapp` or `telegram`; defaults to `whatsapp`. One process runs one transport.
- `KITCHENOS_MODEL`: optional Gemini model, defaults to `gemini-3.5-flash`.
- `KITCHENOS_WA_DB`: optional whatsmeow SQLite session path, defaults to `data/whatsapp.db`.
- `KITCHENOS_APP_DB`: optional KitchenOS profile and chat memory SQLite path, defaults to `data/kitchenos.db`.
- `KITCHENOS_MEMORY_ENCRYPTION_KEY`: required base64-encoded 32-byte key used to encrypt durable kitchen-memory records. Keep it safe: losing it makes existing memory unreadable.
- `KITCHENOS_MCP_CONFIG`: optional local MCP server config path, defaults to `mcp.json`.
- `KITCHENOS_ALLOWED_PHONES_FILE`: private-chat allowlist path, defaults to `data/allowed_phones.txt`.
- `TELEGRAM_BOT_TOKEN`: required only for the Telegram transport. Create the bot and token with Telegram's BotFather; never commit or log the token.
- `KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE`: Telegram numeric user-ID allowlist path, defaults to `data/allowed_telegram_users.txt`.
- `KITCHENOS_TELEGRAM_ADMIN_USER_ID`: required for Telegram; the single administrator who automatically has access and receives approval requests.
- `KITCHENOS_LOG_LEVEL`: optional log level, one of `debug`, `info`, `warn`, or `error`; defaults to `info`.
- `KITCHENOS_LOG_FORMAT`: optional log format, either `text` or `json`; defaults to `text`.
- `KITCHENOS_LOG_IDENTIFIERS`: optional identifier logging mode, either `redacted` or `raw`; defaults to `redacted`.
- `KITCHENOS_LOG_REDACTION_KEY`: optional secret used to produce stable redacted identifiers across restarts; defaults to a random per-process key.

The app loads these values from `.env` first. Already-exported environment variables take precedence.

Create `data/allowed_phones.txt` with one international phone number per line, without `+`:

```text
# Allowed private-chat users
12025550101
```

### Telegram development transport

Create a bot with BotFather, send it a message, and use Telegram's official Bot API `getUpdates` response to find your numeric `message.from.id`. Keep the token out of shell history and shared output. Create `data/allowed_telegram_users.txt`:

```text
# Stable numeric Telegram user IDs; usernames are not authorization
123456789
```

Configure `.env`:

```dotenv
KITCHENOS_TRANSPORT=telegram
TELEGRAM_BOT_TOKEN=replace-with-local-secret
KITCHENOS_ALLOWED_TELEGRAM_USERS_FILE=data/allowed_telegram_users.txt
KITCHENOS_TELEGRAM_ADMIN_USER_ID=replace-with-your-numeric-user-id
```

Then run the normal `go run` command. Telegram uses long polling, so it works locally without a public HTTPS URL. Only one process may poll a bot token at a time. Any previously configured webhook is removed without dropping pending updates.

Telegram accepts text, memory commands, and photos up to KitchenOS's 10 MB application limit. It ignores groups, channels, bots, unsupported media, and private users not present in the numeric allowlist.

Before starting KitchenOS, open the bot from the configured administrator account and press **Start** once. Unknown private users can then press **Start** and **Request access**. The administrator receives private **Approve** and **Reject** buttons; approved access is stored securely in the KitchenOS database. The static user-ID file remains available for bootstrap and emergency access and may contain only comments when runtime approvals are used.

Telegram delivery retries honor server flood-control delays and are limited to ten attempts per update during one process lifetime. Permanent recipient failures are abandoned so one blocked or deleted chat cannot stop unrelated users; a competing long poller is treated as a fatal configuration error. Command replies are recorded before sending so ordinary redelivery does not repeat command effects. A process crash between a command effect and that receipt write can still repeat the command, and an ambiguous failure after part of a multi-segment reply can duplicate earlier segments.

## Prompts

KitchenOS embeds prompt files from `prompts/` into the binary. The main system prompt lives in `prompts/system.md`, and profile-context guidance lives in `prompts/profile_context.md`.

## MCP Tools

KitchenOS can expose tools from local stdio MCP servers. If `mcp.json` is missing, MCP is disabled. A failing server is logged and skipped while the bot continues with healthy servers and built-in tools.

Example `mcp.json`:

```json
{
  "servers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp"],
      "env": {}
    }
  }
}
```

MCP tool names are exposed to the model as `<server>__<tool>`, for example `filesystem__read_file`.

## V1 Behavior

- Replies only in private chats authorized by the selected transport's phone-number or numeric-user-ID allowlist.
- Accepts text and image messages from allowlisted private chats, with image analysis available when the configured model supports image input.
- Ignores groups, unlisted private chats, outgoing messages to other private chats, empty messages, unsupported media, and bot-sent messages.
- Responds in the linked account's own "Message yourself" chat when that phone number is allowlisted.
- Keeps the latest 20 conversation messages only in active RAM; they expire after 15 minutes and are never written to the KitchenOS database.
- Persists encrypted, typed kitchen memory in the KitchenOS SQLite app database.
- Saves explicit v1 cooking facts: ingredients, likes/dislikes, goals, recent meals, and practical cooking constraints.
- Saves basic health profile facts only after explicit opt-in in encrypted memory records.
- Does not store raw transport identifiers in profile identity fields; user rows are keyed by a session hash.

## Kitchen Memory

KitchenOS creates one encrypted kitchen-memory space per allowlisted private chat. The database stores an HMAC-derived owner key, owner-bound HMAC item keys, encrypted event payloads, encrypted snapshots, and hashed inbound receipts; it does not store raw transport identifiers or durable chat transcripts.

Completed replies are encrypted with their inbound receipt until transport delivery succeeds. A failed send is replayed on inbound redelivery without calling the model or applying memory twice; successful delivery removes the cached reply while retaining short-lived duplicate suppression.

The model receives stable decision memory before each response: household/family size, dietary rules, food preferences, goals, restrictions, cooking time preference, cooking skill level, and kitchen equipment. It retrieves active pantry, recent-meal, or eligible health context through the read-only `get_kitchen_memory` tool only when the question needs those scopes. Health retrieval additionally requires an explicit personal-health purpose combined with a food-planning request.

With explicit opt-in, the same profile can also remember basic health facts for food suggestions: height, weight, age, gender, and activity level. These are used only for general meal fit, practical portions, satiety, and goal alignment. KitchenOS does not store medical conditions, medications, lab values, or health records, and it should not provide diagnosis, treatment, or medical advice.

When a user explicitly states available ingredients, dietary restrictions, food preferences, goals, recent meals, or corrections, the model can stage itemized `propose_kitchen_memory` operations. Every operation needs its own exact supporting quote and is committed only after a successful final reply.

When a user shares basic health facts without active permission, KitchenOS can use those facts for the current reply but cannot save them directly. It creates a five-minute RAM-only challenge; `/confirm-health <token>` atomically grants consent and saves the pending facts. Consent expires after one year, and revocation clears saved health fields and their encrypted events.

Available ingredients are stored as individually timestamped pantry hints with separate names and optional human-readable quantities. Pantry hints become stale after 14 days and are physically deleted after 30 days. Estimated meal usage is persisted only as a pending proposal and never changes inventory before confirmation.

Recent meals are retained for 90 days, capped at 500 records, and may include model-estimated servings, calories, and protein. KitchenOS derives approximate daily and weekly totals only from meals the user explicitly logs.

When a logged meal includes estimated ingredient usage, KitchenOS keeps one pending pantry adjustment for up to 24 hours. An exact `yes` applies compatible quantity deductions; `no` keeps the meal and cancels the pantry change.

Consented weight check-ins are retained for up to one year for simple goal-progress trends. Basic health facts become stale after 90 days and are physically deleted after 180 days unless reconfirmed.

Use `/memory` to inspect all retained durable memory, including stale status and deletion dates. Use `/forget health`, `/forget pantry <ingredient>`, `/forget preference <value>`, or `/forget goal <value>` for scoped removal, and `/delete-my-data` followed by its confirmation command to erase all durable memory.

Recent meals are timestamped and capped to the newest 500 entries per user.

## Agent Foundation

The app uses a small internal agent runtime:

- `Runner`: executes an agent request and returns a typed response.
- `Model`: provider-neutral LLM boundary, currently implemented by Gemini.
- `Message`, `RunRequest`, `RunResponse`: transport-neutral request/response types.
- `Tool`, `SessionStore`, `EventSink`: extension points for future tools, memory, and tracing.

The current runner is `OneStepRunner`: it calls the model, executes requested tools, and returns the final assistant message. It includes recent bounded session history from the active RAM-only session store.

The first built-in tool is `current_time`, which returns the server-local time as JSON with `time`, `timezone`, and `unix` fields.
