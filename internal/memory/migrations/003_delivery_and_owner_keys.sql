ALTER TABLE inbound_receipts ADD COLUMN reply_nonce BLOB;
ALTER TABLE inbound_receipts ADD COLUMN reply_payload BLOB;
ALTER TABLE inbound_receipts ADD COLUMN delivered_at TEXT;
