# Telegram Access Approval Implementation Plan

1. Add and validate the single Telegram administrator configuration.
2. Extend Telegram update and client types for callback queries and inline keyboards.
3. Add an encrypted, HMAC-keyed SQLite migration and access-store operations.
4. Route unknown users into a restricted `/start` and request-access flow before chat handling.
5. Route administrator callbacks through transactional approve/reject decisions.
6. Preserve ordered polling, structured retries, privacy-safe logging, and static allowlist compatibility.
7. Add focused storage, authorization, callback, idempotency, and failure tests.
8. Update operator documentation and run complete formatting, test, race, vet, build, and diff verification.

No commit may be created without explicit user approval immediately beforehand.
