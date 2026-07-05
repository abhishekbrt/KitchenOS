# Repository Guidelines

## Project Structure & Module Organization

KitchenOS is a Go CLI bot that connects WhatsApp to an AI agent loop. The entry point is `cmd/kitchenos/main.go`. Core packages live under `internal/`: `agent` contains the runner, memory, events, and shared types; `llm/gemini` adapts Google Gemini; `whatsapp` handles WhatsApp integration; `tools` contains built-in agent tools; `mcpclient` wraps local stdio MCP servers; `config` loads environment settings. Tests are colocated with their packages as `*_test.go`. Runtime files such as WhatsApp session data are stored under `data/` and should not be committed.

## Build, Test, and Development Commands

- `go run -buildvcs=false ./cmd/kitchenos`: run the bot locally.
- `go test ./...`: run all unit tests.
- `go test -race ./...`: run tests with the race detector for concurrency-sensitive changes.
- `go test ./internal/agent`: run tests for one package while iterating.
- `go fmt ./...`: format Go code before submitting changes.

Create a `.env` file for local secrets. Required runtime config includes `GEMINI_API_KEY`; optional settings include `KITCHENOS_MODEL`, `KITCHENOS_WA_DB`, and `KITCHENOS_MCP_CONFIG`.

## Coding Style & Naming Conventions

Use standard Go formatting and idioms. Keep package names short, lowercase, and descriptive. Exported identifiers should have clear names and comments when they form package API. Prefer small interfaces at package boundaries, especially for model, tool, event sink, and MCP integrations. Keep provider-specific logic inside provider packages such as `internal/llm/gemini`.

## Testing Guidelines

Use Go's built-in `testing` package. Name tests `TestXxx` and keep them near the code they verify. Add focused tests for behavior changes in agent flow, memory handling, tool execution, MCP wrapping, config parsing, and Gemini request/response conversion. Run `go test ./...` before handing off; use `go test -race ./...` when changing goroutines, shared state, WhatsApp handlers, or event emission.

## Commit & Pull Request Guidelines

No local Git history is available in this checkout, so use clear, imperative commit messages such as `Add MCP startup logging` or `Fix Gemini tool response handling`. Pull requests should describe the user-facing change, list test commands run, mention config or migration steps, and link related issues when available. Include logs or screenshots only when they clarify bot behavior or setup.

## Security & Configuration Tips

Do not commit `.env`, `mcp.json`, WhatsApp databases, API keys, or generated runtime data. Keep MCP server definitions local unless they are safe examples. When sharing logs, redact chat identifiers, message IDs, and provider keys.

KitchenOS is a private WhatsApp bot and must remain allowlist-gated. Do not change the WhatsApp filtering behavior to reply in groups, outgoing messages outside the linked account's own self-chat, or any private chat whose phone number is not listed in the configured allowed phones file.
