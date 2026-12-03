BEGIN;

ALTER TABLE users ADD COLUMN IF NOT EXISTS phone_verified_at TIMESTAMPTZ;
ALTER TABLE users ADD COLUMN IF NOT EXISTS phone_verification_version INTEGER NOT NULL DEFAULT 1;
UPDATE users SET phone_verified_at=COALESCE(phone_verified_at,updated_at,created_at,now()) WHERE is_verified AND phone_verified_at IS NULL;

CREATE TABLE IF NOT EXISTS billing_providers (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), legal_name TEXT NOT NULL DEFAULT '', display_name TEXT NOT NULL,
 slug TEXT NOT NULL UNIQUE, description TEXT NOT NULL DEFAULT '', official_domain TEXT NOT NULL DEFAULT '',
 support_phone TEXT NOT NULL DEFAULT '', support_email TEXT NOT NULL DEFAULT '', website_url TEXT NOT NULL DEFAULT '', logo_url TEXT NOT NULL DEFAULT '',
 visibility TEXT NOT NULL DEFAULT 'public' CHECK(visibility IN ('public','unlisted','restricted')),
 ownership_verification_status TEXT NOT NULL DEFAULT 'unverified' CHECK(ownership_verification_status IN ('unverified','pending','verified','revoked')),
 created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS billing_providers_name_idx ON billing_providers USING gin(lower(display_name) gin_trgm_ops);

ALTER TABLE billing_systems ALTER COLUMN owner_id DROP NOT NULL;
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS provider_id UUID REFERENCES billing_providers(id) ON DELETE RESTRICT;
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS created_by_user_id UUID REFERENCES users(id) ON DELETE SET NULL;
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS documentation_url TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS pricing_url TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS supported_features TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS supported_platforms TEXT[] NOT NULL DEFAULT '{}';
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS visibility TEXT NOT NULL DEFAULT 'public' CHECK(visibility IN ('public','unlisted','restricted'));
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS listing_status TEXT NOT NULL DEFAULT 'published' CHECK(listing_status IN ('pending','published','rejected','archived','suspended'));
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS ownership_verification_status TEXT NOT NULL DEFAULT 'unverified' CHECK(ownership_verification_status IN ('unverified','pending','verified','revoked'));
ALTER TABLE billing_systems ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1;

INSERT INTO billing_providers(id,legal_name,display_name,slug,support_phone,support_email,website_url,logo_url,ownership_verification_status,created_by_user_id,created_at,updated_at)
SELECT gen_random_uuid(),COALESCE(NULLIF(trim(owner_company),''),name),COALESCE(NULLIF(trim(owner_company),''),name),slug||'-provider-'||substr(replace(id::text,'-',''),1,8),support_phone,support_email,website_url,logo_url,CASE WHEN business_verified THEN 'verified' ELSE 'unverified' END,owner_id,created_at,updated_at
FROM billing_systems WHERE provider_id IS NULL;
UPDATE billing_systems b SET provider_id=p.id,created_by_user_id=COALESCE(b.created_by_user_id,b.owner_id),ownership_verification_status=CASE WHEN b.business_verified THEN 'verified' ELSE 'unverified' END FROM billing_providers p WHERE b.provider_id IS NULL AND p.slug=b.slug||'-provider-'||substr(replace(b.id::text,'-',''),1,8);

CREATE TABLE IF NOT EXISTS billing_provider_members (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), provider_id UUID NOT NULL REFERENCES billing_providers(id) ON DELETE CASCADE,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE, role TEXT NOT NULL CHECK(role IN ('owner','admin','editor','viewer')),
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','active','suspended','revoked')), granted_by UUID REFERENCES users(id) ON DELETE SET NULL,
 provenance TEXT NOT NULL DEFAULT 'admin' CHECK(provenance IN ('legacy','admin','invitation','approved_claim','transfer')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE(provider_id,user_id)
);
INSERT INTO billing_provider_members(provider_id,user_id,role,status,provenance,created_at,updated_at)
SELECT DISTINCT b.provider_id,m.user_id,CASE WHEN m.role='owner' THEN 'owner' ELSE 'editor' END,'active','legacy',m.created_at,m.created_at FROM billing_system_managers m JOIN billing_systems b ON b.id=m.billing_system_id WHERE b.provider_id IS NOT NULL ON CONFLICT(provider_id,user_id) DO NOTHING;

CREATE TABLE IF NOT EXISTS billing_system_members (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE CASCADE,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE, role TEXT NOT NULL CHECK(role IN ('admin','editor','viewer')),
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','suspended','revoked')), granted_by UUID REFERENCES users(id) ON DELETE SET NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), UNIQUE(billing_system_id,user_id)
);
CREATE TABLE IF NOT EXISTS billing_provider_invitations (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), provider_id UUID NOT NULL REFERENCES billing_providers(id) ON DELETE CASCADE,
 invited_user_id UUID REFERENCES users(id) ON DELETE CASCADE, invited_email TEXT NOT NULL DEFAULT '', role TEXT NOT NULL CHECK(role IN ('admin','editor','viewer')),
 token_hash TEXT NOT NULL UNIQUE, status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','accepted','revoked','expired')),
 invited_by UUID NOT NULL REFERENCES users(id), expires_at TIMESTAMPTZ NOT NULL, accepted_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE IF NOT EXISTS isp_billing (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), isp_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE RESTRICT, is_primary BOOLEAN NOT NULL DEFAULT false,
 status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','removed')), added_at TIMESTAMPTZ NOT NULL DEFAULT now(), removed_at TIMESTAMPTZ,
 UNIQUE(isp_id,billing_system_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS one_primary_billing_per_isp ON isp_billing(isp_id) WHERE is_primary AND status='active';
CREATE TABLE IF NOT EXISTS billing_system_votes (
 billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE CASCADE, user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 vote SMALLINT NOT NULL CHECK(vote IN (-1,1)), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(billing_system_id,user_id)
);
ALTER TABLE billing_system_reviews ADD COLUMN IF NOT EXISTS status TEXT NOT NULL DEFAULT 'active';
ALTER TABLE billing_system_reviews ADD COLUMN IF NOT EXISTS photo_urls TEXT[] NOT NULL DEFAULT '{}';

CREATE TABLE IF NOT EXISTS billing_ownership_claims (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id) ON DELETE RESTRICT,
 claimant_user_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
 status TEXT NOT NULL DEFAULT 'pending_owner_response' CHECK(status IN ('pending_owner_response','owner_approved','disputed','under_admin_review','more_evidence_required','approved','rejected','transferred','withdrawn','cancelled_as_duplicate','appealed')),
 claimant_role TEXT NOT NULL DEFAULT '', claimant_company TEXT NOT NULL DEFAULT '', official_domain TEXT NOT NULL DEFAULT '', support_phone_e164 TEXT NOT NULL DEFAULT '', claimant_reason TEXT NOT NULL DEFAULT '',
 current_owner_user_id UUID REFERENCES users(id) ON DELETE SET NULL, reviewed_by UUID REFERENCES users(id) ON DELETE SET NULL, decision_reason TEXT NOT NULL DEFAULT '',
 version INTEGER NOT NULL DEFAULT 1, owner_response_due_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), decided_at TIMESTAMPTZ, updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS one_open_claim_per_claimant_and_billing ON billing_ownership_claims(billing_system_id,claimant_user_id) WHERE status IN ('pending_owner_response','owner_approved','disputed','under_admin_review','more_evidence_required','approved','appealed');
CREATE TABLE IF NOT EXISTS billing_claim_evidence (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), claim_id UUID NOT NULL REFERENCES billing_ownership_claims(id) ON DELETE CASCADE,
 submitted_by UUID NOT NULL REFERENCES users(id), evidence_type TEXT NOT NULL, summary TEXT NOT NULL, media_urls TEXT[] NOT NULL DEFAULT '{}',
 visibility TEXT NOT NULL DEFAULT 'reviewers' CHECK(visibility IN ('reviewers','parties')), created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_claim_responses (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), claim_id UUID NOT NULL REFERENCES billing_ownership_claims(id) ON DELETE CASCADE,
 actor_user_id UUID NOT NULL REFERENCES users(id), response_type TEXT NOT NULL CHECK(response_type IN ('approve_transfer','dispute','report_abuse','comment','appeal')),
 reason TEXT NOT NULL DEFAULT '', media_urls TEXT[] NOT NULL DEFAULT '{}', created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_claim_decisions (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), claim_id UUID NOT NULL REFERENCES billing_ownership_claims(id), admin_user_id UUID NOT NULL REFERENCES users(id),
 decision TEXT NOT NULL CHECK(decision IN ('approved','rejected','more_evidence_required','escalated')), reason TEXT NOT NULL, evidence_summary TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_ownership_transfers (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id), claim_id UUID REFERENCES billing_ownership_claims(id),
 from_user_id UUID REFERENCES users(id), to_user_id UUID NOT NULL REFERENCES users(id), approved_by UUID NOT NULL REFERENCES users(id), reason TEXT NOT NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_verifications (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id), provider_id UUID NOT NULL REFERENCES billing_providers(id),
 verified_user_id UUID REFERENCES users(id), verified_by_admin_id UUID NOT NULL REFERENCES users(id), status TEXT NOT NULL CHECK(status IN ('verified','revoked')),
 official_domain TEXT NOT NULL DEFAULT '', domain_verification_method TEXT NOT NULL DEFAULT '', support_phone_e164 TEXT NOT NULL DEFAULT '', support_verification_method TEXT NOT NULL DEFAULT '', evidence_summary TEXT NOT NULL,
 verified_at TIMESTAMPTZ NOT NULL DEFAULT now(), revoked_at TIMESTAMPTZ
);
CREATE UNIQUE INDEX IF NOT EXISTS one_current_billing_verification ON billing_verifications(billing_system_id) WHERE status='verified';

CREATE TABLE IF NOT EXISTS billing_protection_orders (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id), requested_by UUID NOT NULL REFERENCES users(id),
 term_code TEXT NOT NULL CHECK(term_code IN ('30d','3mo','6mo','1yr')), amount_minor BIGINT NOT NULL CHECK(amount_minor>=0), quoted_amount_minor BIGINT NOT NULL CHECK(quoted_amount_minor>=0), currency CHAR(3) NOT NULL,
 payment_status TEXT NOT NULL DEFAULT 'pending' CHECK(payment_status IN ('pending','confirmed','failed','refunded','cancelled')), payment_provider TEXT NOT NULL DEFAULT '', payment_reference TEXT NOT NULL DEFAULT '', payment_confirmed_at TIMESTAMPTZ,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS billing_protection_payment_reference_idx ON billing_protection_orders(payment_provider,payment_reference) WHERE payment_reference<>'';
CREATE TABLE IF NOT EXISTS billing_protections (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID NOT NULL REFERENCES billing_systems(id), activation_type TEXT NOT NULL CHECK(activation_type IN ('admin','paid')),
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','active','expired','suspended','revoked')), term_code TEXT NOT NULL CHECK(term_code IN ('30d','3mo','6mo','1yr')),
 order_id UUID REFERENCES billing_protection_orders(id), verification_id UUID NOT NULL REFERENCES billing_verifications(id), activated_by_admin_id UUID REFERENCES users(id), admin_reason TEXT NOT NULL,
 starts_at TIMESTAMPTZ, expires_at TIMESTAMPTZ, created_at TIMESTAMPTZ NOT NULL DEFAULT now(), updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 CHECK(expires_at IS NULL OR starts_at IS NULL OR expires_at>starts_at), CHECK(activation_type<>'paid' OR order_id IS NOT NULL)
);
CREATE UNIQUE INDEX IF NOT EXISTS one_active_protection_per_billing ON billing_protections(billing_system_id) WHERE status='active';
CREATE TABLE IF NOT EXISTS billing_protection_reminders (protection_id UUID NOT NULL REFERENCES billing_protections(id) ON DELETE CASCADE, reminder_code TEXT NOT NULL CHECK(reminder_code IN ('30d','7d','1d','expired')), sent_at TIMESTAMPTZ NOT NULL DEFAULT now(), PRIMARY KEY(protection_id,reminder_code));

CREATE TABLE IF NOT EXISTS billing_audit_logs (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), billing_system_id UUID REFERENCES billing_systems(id), actor_user_id UUID REFERENCES users(id), action TEXT NOT NULL,
 target_type TEXT NOT NULL, target_id UUID, reason TEXT NOT NULL DEFAULT '', metadata JSONB NOT NULL DEFAULT '{}'::jsonb, created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS billing_notification_outbox (
 id UUID PRIMARY KEY DEFAULT gen_random_uuid(), user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE, event_type TEXT NOT NULL, title TEXT NOT NULL, message TEXT NOT NULL,
 data JSONB NOT NULL DEFAULT '{}'::jsonb, status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','processing','delivered','failed')), attempts INTEGER NOT NULL DEFAULT 0,
 available_at TIMESTAMPTZ NOT NULL DEFAULT now(), delivered_at TIMESTAMPTZ, last_error TEXT NOT NULL DEFAULT '', created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX IF NOT EXISTS billing_outbox_pending_idx ON billing_notification_outbox(status,available_at);

INSERT INTO billing_ownership_claims(id,billing_system_id,claimant_user_id,status,claimant_reason,created_at,updated_at)
SELECT id,billing_system_id,claimant_id,CASE WHEN status='rejected' THEN 'rejected' ELSE 'under_admin_review' END,evidence,created_at,COALESCE(resolved_at,created_at) FROM billing_system_claims ON CONFLICT(id) DO NOTHING;

COMMIT;
