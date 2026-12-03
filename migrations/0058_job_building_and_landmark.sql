-- Migration 0058: Add optional building & landmark to service_requests and jobs_done to isps
ALTER TABLE service_requests ADD COLUMN IF NOT EXISTS building TEXT NOT NULL DEFAULT '';
ALTER TABLE service_requests ADD COLUMN IF NOT EXISTS landmark TEXT NOT NULL DEFAULT '';
ALTER TABLE isps ADD COLUMN IF NOT EXISTS jobs_done INTEGER NOT NULL DEFAULT 0;
COMMIT;
