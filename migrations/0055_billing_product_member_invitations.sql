BEGIN;

CREATE TABLE IF NOT EXISTS billing_system_invitations (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE CASCADE,
  invited_user_id UUID REFERENCES users(id) ON DELETE CASCADE,
  invited_email TEXT NOT NULL DEFAULT '',
  role TEXT NOT NULL CHECK(role IN ('admin','editor','viewer')),
  token_hash TEXT NOT NULL UNIQUE,
  status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','accepted','revoked','expired')),
  invited_by UUID NOT NULL REFERENCES users(id),
  expires_at TIMESTAMPTZ NOT NULL,
  accepted_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS billing_system_invitations_pending_idx
  ON billing_system_invitations(billing_system_id, status, expires_at);

CREATE INDEX IF NOT EXISTS billing_audit_logs_system_created_idx
  ON billing_audit_logs(billing_system_id, created_at DESC);

COMMIT;
