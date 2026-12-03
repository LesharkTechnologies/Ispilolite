BEGIN;

-- Searchable aliases prevent accidental duplicate directory records without
-- forcing an unsafe automatic merge.
CREATE TABLE IF NOT EXISTS billing_provider_aliases (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  provider_id UUID NOT NULL REFERENCES billing_providers(id) ON DELETE CASCADE,
  alias TEXT NOT NULL,
  normalized_alias TEXT NOT NULL,
  created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(provider_id, normalized_alias),
  UNIQUE(normalized_alias)
);
CREATE TABLE IF NOT EXISTS billing_system_aliases (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE CASCADE,
  alias TEXT NOT NULL,
  normalized_alias TEXT NOT NULL,
  created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(billing_system_id, normalized_alias),
  UNIQUE(normalized_alias)
);

ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS screenshot_urls TEXT[] NOT NULL DEFAULT '{}';
CREATE INDEX IF NOT EXISTS billing_systems_provider_status_idx
  ON billing_systems(provider_id, status, listing_status);

COMMIT;
