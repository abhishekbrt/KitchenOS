CREATE TABLE IF NOT EXISTS kitchen_snapshots (
    owner_key TEXT PRIMARY KEY,
    nonce BLOB NOT NULL,
    payload BLOB NOT NULL,
    key_version INTEGER NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS kitchen_events (
    id TEXT PRIMARY KEY,
    owner_key TEXT NOT NULL,
    source_hash TEXT NOT NULL,
    nonce BLOB NOT NULL,
    payload BLOB NOT NULL,
    key_version INTEGER NOT NULL,
    created_at TEXT NOT NULL,
    expires_at TEXT
);

CREATE TABLE IF NOT EXISTS inbound_receipts (
    owner_key TEXT NOT NULL,
    source_hash TEXT NOT NULL,
    created_at TEXT NOT NULL,
    PRIMARY KEY(owner_key, source_hash)
);

CREATE INDEX IF NOT EXISTS idx_kitchen_events_owner_created
    ON kitchen_events(owner_key, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_inbound_receipts_created
    ON inbound_receipts(created_at);
