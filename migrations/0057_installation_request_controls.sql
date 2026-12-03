BEGIN;

ALTER TABLE users
  ADD COLUMN IF NOT EXISTS installation_request_blocked_until TIMESTAMPTZ;

CREATE INDEX IF NOT EXISTS service_requests_installation_customer_created_idx
  ON service_requests(customer_id, request_type, created_at);
CREATE INDEX IF NOT EXISTS service_requests_installation_customer_deleted_idx
  ON service_requests(customer_id, request_type, deleted_at);

COMMIT;
