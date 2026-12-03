BEGIN;

-- 1. Hardened Append-Only Audit Log Guard
-- Ensure TRUNCATE is prevented in addition to UPDATE and DELETE
DROP TRIGGER IF EXISTS billing_audit_logs_immutable_truncate ON billing_audit_logs;
CREATE TRIGGER billing_audit_logs_immutable_truncate
BEFORE TRUNCATE ON billing_audit_logs
FOR EACH STATEMENT EXECUTE FUNCTION prevent_billing_audit_mutation();

-- 2. Fraud & Claim Abuse Controls
ALTER TABLE billing_ownership_claims 
  ADD COLUMN IF NOT EXISTS is_fraud_report BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS report_type TEXT NOT NULL DEFAULT 'routine_claim',
  ADD COLUMN IF NOT EXISTS priority TEXT NOT NULL DEFAULT 'normal';

CREATE INDEX IF NOT EXISTS billing_claims_fraud_priority_idx
  ON billing_ownership_claims(is_fraud_report, priority, created_at DESC);

-- 3. Notification Preferences (Distinguishing mandatory vs optional events)
CREATE TABLE IF NOT EXISTS billing_notification_preferences (
  user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  channel TEXT NOT NULL CHECK(channel IN ('sms', 'email', 'in_app')),
  event_category TEXT NOT NULL CHECK(event_category IN ('ownership_transfer', 'claim_decision', 'fraud_investigation', 'protection_expiry', 'dispute_notice', 'directory_updates')),
  enabled BOOLEAN NOT NULL DEFAULT true,
  is_mandatory BOOLEAN NOT NULL DEFAULT false,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY(user_id, channel, event_category)
);

-- 4. Delivery Operations & Idempotency Tracking
ALTER TABLE billing_notification_outbox 
  ADD COLUMN IF NOT EXISTS channel TEXT NOT NULL DEFAULT 'sms',
  ADD COLUMN IF NOT EXISTS provider_message_id TEXT NOT NULL DEFAULT '',
  ADD COLUMN IF NOT EXISTS idempotency_key TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS billing_outbox_channel_status_idx 
  ON billing_notification_outbox(channel, status, available_at);

CREATE UNIQUE INDEX IF NOT EXISTS billing_outbox_idempotency_uidx 
  ON billing_notification_outbox(idempotency_key) 
  WHERE idempotency_key <> '';

COMMIT;
