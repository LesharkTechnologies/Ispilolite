BEGIN;

CREATE TABLE IF NOT EXISTS user_chat_presence (
  user_id UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  last_seen_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS job_message_receipts_user_read_idx
  ON job_message_receipts(user_id, read_at DESC);

COMMIT;
