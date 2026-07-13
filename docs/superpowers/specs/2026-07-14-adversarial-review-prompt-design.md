# Adversarial Review Prompt Design

## Goal

Create one reusable, report-only prompt that directs a capable reviewer to assess the Telegram transport through both source-level analysis and authorized live behavioral testing.

## Structure

The prompt uses two gated phases:

1. inspect the approved design, implementation plan, branch diff, surrounding code, and automated tests;
2. execute an authorized live Telegram test matrix only when test credentials and accounts are available.

The reviewer must complete the code phase even when live credentials are unavailable. Missing live credentials are reported as a coverage limitation, not treated as evidence that behavior works or fails.

## Review Scope

The prompt emphasizes high-impact correctness and security boundaries:

- numeric-user-ID allowlisting and private-chat enforcement;
- group, channel, bot, unauthorized-user, and unsupported-update rejection;
- token, identifier, message, image, and memory confidentiality;
- long-poll offsets, retries, rate limits, duplicate delivery, batch acknowledgement, and shutdown;
- per-session ordering and cross-session concurrency;
- command side effects, durable receipts, fallback replies, partial sends, and replay behavior;
- bounded image downloads, MIME validation, captions, and oversized inputs;
- Telegram reply splitting and Unicode boundaries;
- transport-specific configuration and startup isolation;
- unchanged WhatsApp allowlisting and behavior; and
- test quality, including false confidence caused by incomplete fakes or missing failure paths.

## Safety and Authority

The reviewer is strictly read-only. It may run non-mutating tests and diagnostics but must not edit files, commit, push, restore stashes, change bot configuration, or contact accounts outside the tester's explicitly authorized bot and accounts.

Live testing must use disposable or designated test credentials. The reviewer must never print or reproduce tokens, raw identifiers, private messages, images, or kitchen-memory contents. Destructive memory commands may be tested only against disposable test data with explicit authorization.

## Evidence Standard

Every reported defect must include:

- severity and confidence;
- affected files and precise locations;
- violated invariant or requirement;
- a minimal reproduction or concrete execution trace;
- observed evidence distinguished from inference;
- user or operational impact; and
- the smallest credible remediation direction without implementing it.

The reviewer must prioritize exploitable security issues, data loss, duplicate side effects, authorization bypasses, deadlocks, races, and regressions. It must omit cosmetic feedback unless it directly obscures a correctness or security defect. If no verified defect is found, it must say so and list residual risks and untested conditions.

## Output

The final report begins with findings ordered by severity. It then includes test commands and results, live-test coverage, assumptions and limitations, and a concise go/no-go recommendation. Verified findings and hypotheses must be separated explicitly.

