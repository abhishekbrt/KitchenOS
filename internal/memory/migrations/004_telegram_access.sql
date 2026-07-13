CREATE TABLE telegram_access_requests (
    user_key TEXT PRIMARY KEY,
    token_key TEXT NOT NULL UNIQUE,
    payload_nonce BLOB,
    payload BLOB,
    state TEXT NOT NULL CHECK(state IN ('pending', 'approved', 'rejected', 'expired')),
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    decided_at TEXT,
    admin_message_id INTEGER,
    applicant_notified_at TEXT
);

CREATE INDEX idx_telegram_access_requests_expiry
    ON telegram_access_requests(state, expires_at);

CREATE TABLE telegram_access_grants (
    user_key TEXT PRIMARY KEY,
    created_at TEXT NOT NULL
);
