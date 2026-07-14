# Linode Telegram Test Deployment Design

## Goal

Deploy the `feature/telegram-transport` branch to an Ubuntu 24.04 LTS Linode for private testing. The deployment must be repeatable, keep all secrets and runtime data outside Git, preserve Telegram access controls, and support straightforward rollback.

## Scope

This design covers repository cleanup, pre-push verification, publishing the test branch, provisioning the VPS, installing KitchenOS as a `systemd` service, validating Telegram behavior, and updating or rolling back releases.

It does not merge the branch into `main`, publish the local `main` branch, configure a Telegram webhook, add a public application port, or introduce Docker, Nginx, a domain, or TLS termination.

## Repository Preparation

The repository will ignore `.agents/` and `EXPLAINER/`. The already committed `EXPLAINER/yes-no-memory-error.html` file will be removed from Git tracking while retained locally. This cleanup will be recorded as a new commit rather than rewriting existing local history.

Before publishing, the branch will be formatted and verified with:

```text
go fmt ./...
go test ./...
go test -race ./...
```

The unpublished diff will be reviewed for credentials, Telegram identifiers, phone numbers, databases, generated data, and unrelated artifacts. Only `feature/telegram-transport` will be pushed. Because every prerequisite commit is reachable from that branch, GitHub receives the complete testable history while its `main` reference remains unchanged.

## Runtime Architecture

KitchenOS will run as one native Go binary under `systemd`. Telegram long polling requires only outbound HTTPS, so the VPS will expose no KitchenOS application port. The Linode firewall will permit inbound SSH only.

The service will run as a dedicated non-login `kitchenos` account. Files will be separated by purpose:

- `/opt/kitchenos/releases/<commit-sha>/` contains immutable release binaries.
- `/opt/kitchenos/current` points to the active release.
- `/var/lib/kitchenos/` contains the persistent SQLite database.
- `/etc/kitchenos/kitchenos.env` contains secrets and runtime configuration.
- `/etc/kitchenos/allowed_telegram_users.txt` contains the bootstrap Telegram allowlist.

The source will be checked out at an explicit commit and built on the VPS using Go 1.26.4 and the compiler support required by `github.com/mattn/go-sqlite3`. Each deployed release will therefore be attributable to one Git commit.

## Configuration and Security

The VPS environment file will configure the Telegram transport, Gemini API key, Telegram bot token, administrator user ID, memory encryption key, absolute data paths, JSON logging, identifier redaction, and a persistent redaction key. It will not be committed or printed in deployment output. Secret files will be readable only by the service account and the system administrator.

The service will retain the application's private-chat and Telegram authorization gates. The configured administrator and static allowlist remain the bootstrap path, while runtime approvals remain stored in the encrypted KitchenOS database.

Only one process may poll the Telegram bot token. Any local KitchenOS instance using that token must be stopped before the VPS service starts.

## Service Management

The `systemd` unit will:

- Run as the dedicated `kitchenos` user.
- Load configuration from `/etc/kitchenos/kitchenos.env`.
- Start after network availability.
- Restart after unexpected failures with a bounded delay.
- Use a restrictive umask and write only to the persistent data directory.
- Deliver structured logs to `journald`.
- Stop cleanly through `SIGTERM`.
- Start automatically after a VPS reboot.

## Validation

Deployment succeeds when all of the following hold:

1. The service starts and remains active without restart loops.
2. Startup and message-processing logs remain redacted and contain no secrets or raw Telegram identifiers.
3. The configured administrator can start the bot and exchange text messages.
4. Photo input works within the application size limit.
5. Unauthorized private users cannot use the agent without completing the approval flow.
6. Group, channel, bot-authored, and unsupported messages remain ignored.
7. The service restarts without losing its SQLite-backed memory or Telegram access grants.
8. The service starts automatically and behaves correctly after a VPS reboot.

## Updates and Rollback

An update creates a new commit-specific release directory, builds and verifies the binary, switches `/opt/kitchenos/current`, and restarts the service. The previous release remains available. If health checks or Telegram smoke tests fail, rollback switches the symlink to the previous release and restarts the service.

Persistent data remains outside release directories. Database backups must be paired with secure retention of the memory encryption key; losing that key makes encrypted memory unrecoverable.

## GitHub Main Branch

Publishing the Telegram branch does not update GitHub `main`. The branch currently includes both the foundational local-main commits and the Telegram-specific commits, so it can be deployed independently. After testing, merge strategy and `main` publication will be handled separately through a review of the complete branch history.
