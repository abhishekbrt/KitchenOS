# Commit Readiness Hardening Design

## Goal

Make the kitchen-memory redesign safe to commit by correcting the response behavior when durable memory cannot be committed and by adding focused coverage at the new transaction, delivery, session-expiry, and concurrency boundaries.

The work remains intentionally narrow. It does not add a durable outbound queue, change the WhatsApp allowlist, or redesign the agent runtime beyond the lifecycle ordering needed for correct failure behavior.

## Required Behavior

For an ordinary successful input, KitchenOS stages model-proposed memory changes, produces a final answer, commits the encrypted memory changes and inbound receipt, saves short-lived RAM session history, sends the answer, and marks the receipt delivered.

If the durable transaction commit fails, KitchenOS must:

1. discard staged changes;
2. avoid saving the model answer into RAM session history;
3. return the standard safe fallback rather than an answer that may claim memory was saved;
4. send the safe fallback to the user;
5. skip `MarkDelivered`, because no durable receipt exists; and
6. leave the inbound message eligible for a normal retry on WhatsApp redelivery.

Model, context, tool, and input failures retain their existing fallback behavior. Successful durable replies retain the existing encrypted replay-until-delivered behavior.

## Agent Runner Lifecycle

`OneStepRunner` will keep transaction begin before model execution and rollback through the existing deferred cleanup. Once the model produces a valid final answer, the runner will commit all active run transactions before saving session history.

If any commit fails, the runner will emit the existing transaction-commit failure event and return `DefaultFallbackReply` with `FinishReasonError`. It will not save the model answer to the session store. Deferred rollback remains responsible for clearing in-memory staged state; durable transaction implementations remain responsible for atomic commits.

After successful transaction commit, the runner saves bounded RAM history and returns the final answer through the existing success path. This ordering makes durable state authoritative and prevents an uncommitted answer from contaminating later model context.

The production session store is in-memory and its `Save` method cannot fail. Existing generic session-store error handling remains in place; this change does not introduce a distributed transaction between durable memory and session history.

## WhatsApp Delivery Semantics

The WhatsApp handler will continue sending a non-empty response even when the runner returns an error, preserving the current user-visible fallback behavior.

Delivery tracking will run only when both conditions hold:

- the runner completed without error; and
- `SendMessage` succeeded.

Consequently, a transaction failure sends the safe fallback but never attempts to mark a nonexistent receipt delivered. A send failure also leaves a successfully committed encrypted reply pending for replay.

The response-send and delivery decision will be extracted into a small helper where necessary to test this policy without constructing a live WhatsApp client. The helper will not weaken or bypass the existing private-chat allowlist filtering.

## Test Design

### Runner transactions

Add controllable fake transactions and session stores covering:

- begin failure prevents model execution;
- a model or tool failure rolls back staged work;
- commit failure rolls back, returns the safe fallback, and does not save session history;
- successful runs commit before saving session history; and
- already-completed input bypasses model execution and returns its replay output.

Tests that claim regression protection for commit failure will be checked red-green: the focused test must fail against the old ordering/response behavior and pass after the fix.

### WhatsApp response delivery

Cover the extracted delivery policy for:

- successful run plus successful send calls `MarkDelivered` once;
- runner error still sends the non-empty fallback but skips `MarkDelivered`;
- send failure skips `MarkDelivered`; and
- empty output sends nothing and tracks nothing.

### Expiring sessions and coordination

Add deterministic tests for:

- maximum-message bounding;
- defensive cloning and removal of durable attachment bytes from session history;
- deletion by session ID;
- idle expiration without timing-dependent sleeps; and
- serialization within one session while unrelated sessions can proceed concurrently.

To make expiry deterministic, the store may receive an unexported clock function through a package-private constructor or field used by tests. The public constructor and production defaults remain unchanged.

## Verification and Commit Scope

Before the implementation is considered commit-ready, run fresh:

```text
go test -count=1 ./...
go test -count=1 -race ./...
go vet ./...
go build -buildvcs=false ./cmd/kitchenos
gofmt verification
git diff --check
```

Review the final coverage profile to confirm the new critical branches are executed; no repository-wide percentage target is imposed. Confirm whether `explainer.html`, `.gitignore`, and `AGENTS.md` belong in the implementation commit before staging. No secrets, runtime databases, or local configuration files may be included.

## Out of Scope

- A durable general-purpose outbound message queue.
- Delivery guarantees for deterministic slash-command replies.
- Changes to health consent, retention periods, encryption format, or migrations.
- Changes to group, outgoing-chat, self-chat, or allowed-phone filtering.
- Unrelated refactoring or a repository-wide coverage target.
