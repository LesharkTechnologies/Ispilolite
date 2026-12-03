BEGIN;

-- DB-backed customer-facing content. Administrators can add, edit, publish or
-- hide pages without shipping a new app build. Bodies are plain text so the
-- Flutter client never renders untrusted HTML.
CREATE TABLE IF NOT EXISTS content_pages (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  slug TEXT NOT NULL UNIQUE,
  title TEXT NOT NULL,
  summary TEXT NOT NULL DEFAULT '',
  body TEXT NOT NULL DEFAULT '',
  category TEXT NOT NULL DEFAULT 'legal' CHECK(category IN ('about','legal','privacy','security','help')),
  sort_order INT NOT NULL DEFAULT 0,
  is_published BOOLEAN NOT NULL DEFAULT true,
  show_in_app BOOLEAN NOT NULL DEFAULT true,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_by UUID REFERENCES users(id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS content_pages_public_idx
  ON content_pages(show_in_app, is_published, category, sort_order);

-- One row per released mobile/web build. download_url is the public R2
-- delivery URL. Only one row per platform may be current and published.
CREATE TABLE IF NOT EXISTS app_releases (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  platform TEXT NOT NULL DEFAULT 'android' CHECK(platform IN ('android','ios','web')),
  version_name TEXT NOT NULL,
  version_code BIGINT NOT NULL CHECK(version_code > 0),
  update_description TEXT NOT NULL DEFAULT '',
  download_url TEXT NOT NULL,
  object_key TEXT NOT NULL DEFAULT '',
  file_size_bytes BIGINT NOT NULL DEFAULT 0,
  sha256 TEXT NOT NULL DEFAULT '',
  force_update BOOLEAN NOT NULL DEFAULT false,
  status TEXT NOT NULL DEFAULT 'draft' CHECK(status IN ('draft','published','archived')),
  is_current BOOLEAN NOT NULL DEFAULT false,
  published_at TIMESTAMPTZ,
  created_by UUID REFERENCES users(id) ON DELETE SET NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE(platform, version_code)
);
CREATE UNIQUE INDEX IF NOT EXISTS app_releases_one_current_idx
  ON app_releases(platform) WHERE is_current AND status = 'published';
CREATE INDEX IF NOT EXISTS app_releases_platform_idx
  ON app_releases(platform, version_code DESC);

INSERT INTO content_pages(slug,title,summary,body,category,sort_order) VALUES
('about-us','About us','Who Ispilo is and why we built it.','Ispilo connects customers, internet service providers, and technicians in one trusted place.

We make it easier to discover providers, request installation or repair work, compare quotations, and keep every job, payment, and update in one record.

Our approach is simple: verified identities, clear ownership, transparent pricing, and a durable history that follows the work rather than the device.

Thank you for using Ispilo.','about',0),
('terms','Terms & conditions','The rules for using Ispilo.','By creating an account or using Ispilo you agree to use the service honestly and lawfully.

You are responsible for the accuracy of the information you provide, including your name, phone number, service location, and any request details.

Providers and technicians are independent businesses. Ispilo helps customers connect with them but does not replace their professional obligations, licences, or warranties.

Quotations, jobs, payments, disputes, and reviews are recorded. Do not attempt to bypass agreed processes or misrepresent work that was not completed.

We may suspend accounts that commit fraud, impersonate another business, harass other users, or repeatedly break these terms.','legal',10),
('privacy','Privacy policy','What we collect, why we collect it, and your choices.','We collect the information needed to create your account, connect you with providers, process jobs, and keep you safe.

This includes your name, phone number, location details, requests, quotations, job activity, messages, reviews, and payment records. We do not sell your personal information.

Phone verification proves that you control a phone number. It does not prove ownership of a business or provider listing.

You can review and update your profile, manage notification preferences, and request deletion of your account. Some records may be retained where the law, fraud prevention, or an active dispute requires it.','privacy',20),
('security','Privacy and security','How we protect your account and information.','Ispilo protects your session with encrypted storage, short-lived access credentials, and secure transport.

Sensitive screens can block screenshots and app-switcher previews. Payment, identity, and ownership screens use additional protection.

Never share your one-time code, password, or session with anyone. Ispilo staff will never ask for your password or a verification code.

If you notice unusual activity, change your password, sign out other devices, and contact support immediately.','security',30),
('user-registration','User registration','How accounts, roles, and workspaces work.','One account can hold more than one workspace. A verified phone number is reused across customer, technician, and provider workspaces.

Registering a business in the directory does not grant ownership of that business. Editing provider information requires an active membership or an approved ownership claim.

Customers can request work, receive quotations, approve completion, and leave verified reviews.

Technicians can manage availability, apply for work, send quotations, and complete jobs with customer confirmation.','legal',40),
('customer-security','Customer security','Practical safety rules for customers.','Meet technicians in a safe location and confirm the person and business before work starts.

Review the quotation, scope, price, and expected completion time before approving work. Keep communication inside the job record where possible.

Never pay outside the agreed process or send money to an unverified account. Use the escrow or confirmation flow shown in the app.

If something feels wrong, stop, document what happened, and open a dispute or contact support.','security',50),
('user-logout','User logout','What happens when you log out or clear this device.','Logging out removes your saved session from this device. Your account, requests, jobs, quotations, and history stay on Ispilo servers.

Clearing cache also removes saved sessions and temporary files. You can sign in again with your phone number and password.

If you are handing over a phone, log out first and remove any saved biometric app lock for Ispilo.

Lost or stolen device? Sign in on another device where possible and contact support so we can help secure the account.','legal',60)
ON CONFLICT (slug) DO NOTHING;

COMMIT;
