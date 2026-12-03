BEGIN;

CREATE TABLE IF NOT EXISTS billing_system_announcements (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE CASCADE,
  author_user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  title TEXT NOT NULL,
  body TEXT NOT NULL,
  visibility TEXT NOT NULL DEFAULT 'public' CHECK (visibility IN ('public','provider')),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS billing_system_announcements_feed_idx
  ON billing_system_announcements(billing_system_id, created_at DESC);

COMMIT;
