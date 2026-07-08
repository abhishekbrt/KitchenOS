# KitchenOS

KitchenOS v1 is a Go CLI bot that connects WhatsApp to a provider-agnostic AI agent loop. The first provider implementation uses Google AI Studio/Gemini.

## Run

```bash
go run -buildvcs=false ./cmd/kitchenos
```

Put your Google AI Studio key in `.env` before running.

On first run, scan the terminal QR code from WhatsApp's linked devices screen. The session is stored in `data/whatsapp.db` by default.

## Configuration

- `GEMINI_API_KEY`: required Google AI Studio API key.
- `KITCHENOS_MODEL`: optional Gemini model, defaults to `gemini-3.5-flash`.
- `KITCHENOS_WA_DB`: optional whatsmeow SQLite session path, defaults to `data/whatsapp.db`.
- `KITCHENOS_APP_DB`: optional KitchenOS profile and chat memory SQLite path, defaults to `data/kitchenos.db`.
- `KITCHENOS_MCP_CONFIG`: optional local MCP server config path, defaults to `mcp.json`.
- `KITCHENOS_ALLOWED_PHONES_FILE`: private-chat allowlist path, defaults to `data/allowed_phones.txt`.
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

- Replies only in private chats from phone numbers listed in `KITCHENOS_ALLOWED_PHONES_FILE`.
- Accepts text and image messages from allowlisted private chats, with image analysis available when the configured model supports image input.
- Ignores groups, unlisted private chats, outgoing messages to other private chats, empty messages, unsupported media, and bot-sent messages.
- Responds in the linked account's own "Message yourself" chat when that phone number is allowlisted.
- Keeps the latest 20 conversation messages in an active RAM cache with SQLite write-through.
- Persists each user's food profile in the KitchenOS SQLite app database.
- Saves explicit v1 cooking facts: ingredients, likes/dislikes, goals, recent meals, and practical cooking constraints.
- Saves basic health profile facts only after explicit opt-in, using the existing profile memory table.
- Does not store raw WhatsApp phone numbers in profile identity fields; user rows are keyed by a session hash.

## Food Profile Memory

KitchenOS creates one local SQLite profile row per allowlisted private-chat user. User rows are based on a SHA-256 hash of the canonical WhatsApp phone session ID, so raw phone numbers are not stored as profile identifiers.

The model receives a compact profile summary before each response. V1 stores only cooking-relevant facts: household/family size, dietary rules, food preferences, goals, restrictions, available ingredients, recent meals, cooking time preference, cooking skill level, and kitchen equipment.

With explicit opt-in, the same profile can also remember basic health facts for food suggestions: height, weight, age, gender, and activity level. These are used only for general meal fit, practical portions, satiety, and goal alignment. KitchenOS does not store medical conditions, medications, lab values, or health records, and it should not provide diagnosis, treatment, or medical advice.

When a user explicitly states available ingredients, dietary restrictions, food preferences, goals, recent meals, or corrections, the model can call the built-in `update_food_profile` tool to update the SQLite profile before recommending recipes.

When a user shares basic health facts without permission to remember them, KitchenOS can use those facts for the current reply but must ask before saving them. If the user grants permission, `update_food_profile` records `health_consent` plus the provided `health_*` memory categories in the existing `user_memories` table. Revoking health profile consent clears the saved health fields.

Available ingredients are stored as structured pantry items with separate `name` and optional human-readable `quantity`, for example `{ "name": "tomato", "quantity": "1 kg" }`.

When a user says they cooked or ate a meal, the model estimates tracked ingredient usage for the household size and updates remaining quantities. Basic Indian staples such as atta, rice, oil, salt, common spices, and basic masalas are assumed available unless the user explicitly tracks their quantities.

Recent meals are timestamped and capped to the newest 20 entries per user.

## Agent Foundation

The app uses a small internal agent runtime:

- `Runner`: executes an agent request and returns a typed response.
- `Model`: provider-neutral LLM boundary, currently implemented by Gemini.
- `Message`, `RunRequest`, `RunResponse`: transport-neutral request/response types.
- `Tool`, `SessionStore`, `EventSink`: extension points for future tools, memory, and tracing.

The current runner is `OneStepRunner`: it calls the model, executes requested tools, and returns the final assistant message. It includes recent bounded session history in the model context, backed by the KitchenOS SQLite app database.

The first built-in tool is `current_time`, which returns the server-local time as JSON with `time`, `timezone`, and `unix` fields.
