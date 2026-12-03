BEGIN;

CREATE INDEX IF NOT EXISTS billing_claims_claimant_created_idx
  ON billing_ownership_claims(claimant_user_id, created_at DESC);

-- Billing audit history is append-only at the database boundary. Application
-- code never updates it; an attempted rewrite must be a deliberate migration.
CREATE OR REPLACE FUNCTION prevent_billing_audit_mutation()
RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'billing audit logs are append-only';
END;
$$;
DROP TRIGGER IF EXISTS billing_audit_logs_immutable ON billing_audit_logs;
CREATE TRIGGER billing_audit_logs_immutable
BEFORE UPDATE OR DELETE ON billing_audit_logs
FOR EACH ROW EXECUTE FUNCTION prevent_billing_audit_mutation();

COMMIT;
