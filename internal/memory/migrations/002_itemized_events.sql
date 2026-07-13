DELETE FROM kitchen_events;

ALTER TABLE kitchen_events ADD COLUMN item_key TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_kitchen_events_owner_item
    ON kitchen_events(owner_key, item_key);
