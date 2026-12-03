BEGIN;

CREATE TABLE IF NOT EXISTS support_reports (
  id UUID PRIMARY KEY,
  reporter_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
  report_type TEXT NOT NULL CHECK(report_type IN ('bug','fraud','feature')),
  title TEXT NOT NULL CHECK(char_length(title) BETWEEN 5 AND 160),
  description TEXT NOT NULL CHECK(char_length(description) BETWEEN 10 AND 5000),
  target_user_id UUID REFERENCES users(id) ON DELETE SET NULL,
  target_phone TEXT NOT NULL DEFAULT '',
  evidence_urls JSONB NOT NULL DEFAULT '[]'::jsonb CHECK(jsonb_array_length(evidence_urls) <= 5),
  app_context JSONB NOT NULL DEFAULT '{}'::jsonb,
  priority TEXT NOT NULL DEFAULT 'normal' CHECK(priority IN ('low','normal','high','critical')),
  status TEXT NOT NULL DEFAULT 'submitted' CHECK(status IN (
    'submitted','triaged','in_progress','resolved','rejected','duplicate'
  )),
  admin_action TEXT NOT NULL DEFAULT 'none' CHECK(admin_action IN (
    'none','investigate','request_information','fix_scheduled','feature_planned',
    'account_monitored','account_suspended','no_action'
  )),
  admin_note TEXT NOT NULL DEFAULT '',
  assigned_to UUID REFERENCES users(id) ON DELETE SET NULL,
  reviewed_by UUID REFERENCES users(id) ON DELETE SET NULL,
  reviewed_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK(report_type <> 'fraud' OR target_user_id IS NOT NULL OR target_phone <> '')
);

CREATE INDEX IF NOT EXISTS support_reports_admin_idx
  ON support_reports(status, report_type, priority, created_at DESC);
CREATE INDEX IF NOT EXISTS support_reports_reporter_idx
  ON support_reports(reporter_id, created_at DESC);

COMMIT;
