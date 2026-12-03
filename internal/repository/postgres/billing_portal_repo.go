package postgres

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"ispilolite/internal/models"
)

var (
	ErrBillingForbidden        = errors.New("billing permission denied")
	ErrBillingConflict         = errors.New("billing state conflict")
	ErrBillingRateLimited      = errors.New("too many ownership claims; try again later")
	ErrPhoneVerificationNeeded = errors.New("verified phone required")
	ErrBillingProtected        = errors.New("ordinary ownership claims are restricted while protection is active")
)

func (r *BillingRepository) enrichBillingSystem(ctx context.Context, i *models.BillingSystem) error {
	var end sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(b.provider_id::text,''),COALESCE(p.display_name,''),COALESCE(b.created_by_user_id::text,''),b.documentation_url,b.pricing_url,b.supported_features,b.supported_platforms,b.visibility,b.listing_status,b.ownership_verification_status,b.screenshot_urls,(SELECT count(DISTINCT isp_id) FROM isp_billing WHERE billing_system_id=b.id AND status='active'),(SELECT count(*) FROM billing_system_votes WHERE billing_system_id=b.id AND vote=1),(SELECT count(*) FROM billing_system_votes WHERE billing_system_id=b.id AND vote=-1),COALESCE((SELECT status FROM billing_protections WHERE billing_system_id=b.id AND status='active' AND expires_at>now() LIMIT 1),'none'),(SELECT expires_at FROM billing_protections WHERE billing_system_id=b.id AND status='active' AND expires_at>now() LIMIT 1) FROM billing_systems b LEFT JOIN billing_providers p ON p.id=b.provider_id WHERE b.id=$1`, i.ID).Scan(&i.ProviderID, &i.ProviderName, &i.CreatedByUserID, &i.DocumentationURL, &i.PricingURL, pq.Array(&i.SupportedFeatures), pq.Array(&i.SupportedPlatforms), &i.Visibility, &i.ListingStatus, &i.OwnershipVerificationStatus, pq.Array(&i.ScreenshotURLs), &i.AdoptionCount, &i.Likes, &i.Dislikes, &i.ProtectionStatus, &end)
	if end.Valid {
		v := end.Time
		i.ProtectionExpiresAt = &v
	}
	return err
}

func (r *BillingRepository) ListProviders(ctx context.Context, q string, limit int) ([]*models.BillingProvider, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,legal_name,display_name,slug,description,official_domain,support_phone,support_email,website_url,logo_url,visibility,ownership_verification_status,created_at,updated_at FROM billing_providers WHERE visibility='public' AND ($1='' OR display_name ILIKE '%'||$1||'%' OR legal_name ILIKE '%'||$1||'%' OR official_domain ILIKE '%'||$1||'%') ORDER BY display_name LIMIT $2`, strings.TrimSpace(q), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*models.BillingProvider{}
	for rows.Next() {
		i := &models.BillingProvider{}
		if err := rows.Scan(&i.ID, &i.LegalName, &i.DisplayName, &i.Slug, &i.Description, &i.OfficialDomain, &i.SupportPhone, &i.SupportEmail, &i.WebsiteURL, &i.LogoURL, &i.Visibility, &i.OwnershipVerificationStatus, &i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, i)
	}
	return items, rows.Err()
}
func (r *BillingRepository) GetProvider(ctx context.Context, id string) (*models.BillingProvider, error) {
	i := &models.BillingProvider{}
	err := r.db.QueryRowContext(ctx, `SELECT id,legal_name,display_name,slug,description,official_domain,support_phone,support_email,website_url,logo_url,visibility,ownership_verification_status,created_at,updated_at FROM billing_providers WHERE (id::text=$1 OR slug=$1) AND visibility='public'`, id).Scan(&i.ID, &i.LegalName, &i.DisplayName, &i.Slug, &i.Description, &i.OfficialDomain, &i.SupportPhone, &i.SupportEmail, &i.WebsiteURL, &i.LogoURL, &i.Visibility, &i.OwnershipVerificationStatus, &i.CreatedAt, &i.UpdatedAt)
	return i, err
}

func (r *BillingRepository) ProviderProfile(ctx context.Context, id, actorID, platformRole string) (*models.BillingProvider, error) {
	if platformRole != "admin" {
		var allowed bool
		if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active') OR EXISTS(SELECT 1 FROM billing_system_members sm JOIN billing_systems b ON b.id=sm.billing_system_id WHERE b.provider_id=$1 AND sm.user_id=$2 AND sm.status='active')`, id, actorID).Scan(&allowed); err != nil || !allowed {
			return nil, ErrBillingForbidden
		}
	}
	i := &models.BillingProvider{}
	err := r.db.QueryRowContext(ctx, `SELECT id,legal_name,display_name,slug,description,official_domain,support_phone,support_email,website_url,logo_url,visibility,ownership_verification_status,created_at,updated_at FROM billing_providers WHERE id=$1`, id).Scan(&i.ID, &i.LegalName, &i.DisplayName, &i.Slug, &i.Description, &i.OfficialDomain, &i.SupportPhone, &i.SupportEmail, &i.WebsiteURL, &i.LogoURL, &i.Visibility, &i.OwnershipVerificationStatus, &i.CreatedAt, &i.UpdatedAt)
	return i, err
}

func (r *BillingRepository) DirectoryMatches(ctx context.Context, name, website, providerName string) ([]*models.BillingDirectoryMatch, error) {
	name = strings.TrimSpace(name)
	providerName = strings.TrimSpace(providerName)
	domain := officialDomain(website)
	if name == "" && providerName == "" && domain == "" {
		return []*models.BillingDirectoryMatch{}, nil
	}
	rows, err := r.db.QueryContext(ctx, `WITH candidates AS (
		SELECT b.id::text AS system_id, CASE WHEN lower(regexp_replace(b.name,'[^a-zA-Z0-9]+','','g'))=lower(regexp_replace($1,'[^a-zA-Z0-9]+','','g')) THEN 'matching product name' WHEN $2<>'' AND (lower(b.website_url) LIKE '%'||lower($2)||'%' OR EXISTS(SELECT 1 FROM billing_system_aliases a WHERE a.billing_system_id=b.id AND a.normalized_alias=lower(regexp_replace($1,'[^a-zA-Z0-9]+','','g')))) THEN 'matching product website or alias' ELSE 'similar product' END AS reason FROM billing_systems b WHERE b.status='active' AND ($1<>'' AND (lower(b.name) LIKE '%'||lower($1)||'%' OR EXISTS(SELECT 1 FROM billing_system_aliases a WHERE a.billing_system_id=b.id AND a.normalized_alias=lower(regexp_replace($1,'[^a-zA-Z0-9]+','','g'))))) OR ($2<>'' AND lower(b.website_url) LIKE '%'||lower($2)||'%'))
		UNION
		SELECT NULL::text, CASE WHEN $2<>'' AND (lower(p.official_domain)=lower($2) OR lower(p.website_url) LIKE '%'||lower($2)||'%') THEN 'matching provider domain' ELSE 'matching provider name or alias' END FROM billing_providers p WHERE ($3<>'' AND (lower(p.display_name) LIKE '%'||lower($3)||'%' OR lower(p.legal_name) LIKE '%'||lower($3)||'%' OR EXISTS(SELECT 1 FROM billing_provider_aliases a WHERE a.provider_id=p.id AND a.normalized_alias=lower(regexp_replace($3,'[^a-zA-Z0-9]+','','g'))))) OR ($2<>'' AND (lower(p.official_domain)=lower($2) OR lower(p.website_url) LIKE '%'||lower($2)||'%')))
	) SELECT DISTINCT system_id,reason FROM candidates LIMIT 12`, name, domain, providerName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingDirectoryMatch{}
	for rows.Next() {
		var systemID sql.NullString
		var reason string
		if err = rows.Scan(&systemID, &reason); err != nil {
			return nil, err
		}
		if systemID.Valid {
			system, loadErr := r.loadWhere(ctx, `id=$1`, systemID.String)
			if loadErr != nil {
				continue
			}
			out = append(out, &models.BillingDirectoryMatch{Kind: "billing_system", MatchReason: reason, BillingSystem: system})
			continue
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	// Providers are fetched independently to retain a clear add-product action.
	providerRows, err := r.db.QueryContext(ctx, `SELECT id::text FROM billing_providers WHERE ($1<>'' AND (lower(display_name) LIKE '%'||lower($1)||'%' OR lower(legal_name) LIKE '%'||lower($1)||'%' OR EXISTS(SELECT 1 FROM billing_provider_aliases a WHERE a.provider_id=billing_providers.id AND a.normalized_alias=lower(regexp_replace($1,'[^a-zA-Z0-9]+','','g'))))) OR ($2<>'' AND (lower(official_domain)=lower($2) OR lower(website_url) LIKE '%'||lower($2)||'%')) LIMIT 8`, providerName, domain)
	if err != nil {
		return nil, err
	}
	defer providerRows.Close()
	for providerRows.Next() {
		var id string
		if err = providerRows.Scan(&id); err != nil {
			return nil, err
		}
		p, e := r.GetProvider(ctx, id)
		if e == nil {
			out = append(out, &models.BillingDirectoryMatch{Kind: "billing_provider", MatchReason: "matching provider name, domain, or alias", Provider: p})
		}
	}
	return out, providerRows.Err()
}

func (r *BillingRepository) RelatedSystems(ctx context.Context, systemID string) ([]*models.BillingSystem, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT other.id::text FROM billing_systems current JOIN billing_systems other ON other.provider_id=current.provider_id WHERE current.id=$1 AND other.id<>current.id AND other.status='active' AND other.listing_status='published' AND other.visibility='public' ORDER BY other.name LIMIT 8`, systemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingSystem{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		item, e := r.loadWhere(ctx, `id=$1`, id)
		if e == nil {
			out = append(out, item)
		}
	}
	return out, rows.Err()
}

func (r *BillingRepository) Announcements(ctx context.Context, systemID string, includeProvider bool) ([]*models.BillingAnnouncement, error) {
	query := `SELECT id,billing_system_id,author_user_id,title,body,visibility,created_at,updated_at FROM billing_system_announcements WHERE billing_system_id=$1`
	if !includeProvider {
		query += ` AND visibility='public'`
	}
	query += ` ORDER BY created_at DESC LIMIT 50`
	rows, err := r.db.QueryContext(ctx, query, systemID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingAnnouncement{}
	for rows.Next() {
		i := &models.BillingAnnouncement{}
		if err = rows.Scan(&i.ID, &i.BillingSystemID, &i.AuthorUserID, &i.Title, &i.Body, &i.Visibility, &i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) CreateAnnouncement(ctx context.Context, announcement *models.BillingAnnouncement, actorID, role string) error {
	p, err := r.Permission(ctx, announcement.BillingSystemID, actorID, role)
	if err != nil || !p.CanEdit {
		return ErrBillingForbidden
	}
	if len(strings.TrimSpace(announcement.Title)) < 3 || len(strings.TrimSpace(announcement.Body)) < 3 {
		return errors.New("announcement title and body are required")
	}
	if announcement.Visibility != "public" && announcement.Visibility != "provider" {
		return errors.New("invalid announcement visibility")
	}
	announcement.ID = uuid.NewString()
	announcement.AuthorUserID = actorID
	announcement.CreatedAt = time.Now().UTC()
	announcement.UpdatedAt = announcement.CreatedAt
	_, err = r.db.ExecContext(ctx, `INSERT INTO billing_system_announcements(id,billing_system_id,author_user_id,title,body,visibility,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$7)`, announcement.ID, announcement.BillingSystemID, actorID, strings.TrimSpace(announcement.Title), strings.TrimSpace(announcement.Body), announcement.Visibility, announcement.CreatedAt)
	return err
}

func (r *BillingRepository) UpdateProvider(ctx context.Context, provider *models.BillingProvider, actorID, platformRole string) error {
	if platformRole != "admin" {
		var allowed bool
		if err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active' AND role IN ('owner','admin'))`, provider.ID, actorID).Scan(&allowed); err != nil || !allowed {
			return ErrBillingForbidden
		}
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var previousDomain, previousPhone, status string
	if err = tx.QueryRowContext(ctx, `SELECT official_domain,support_phone,ownership_verification_status FROM billing_providers WHERE id=$1 FOR UPDATE`, provider.ID).Scan(&previousDomain, &previousPhone, &status); err != nil {
		return err
	}
	sensitive := status == "verified" && (previousDomain != strings.TrimSpace(provider.OfficialDomain) || previousPhone != strings.TrimSpace(provider.SupportPhone))
	if sensitive {
		status = "pending"
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_providers SET legal_name=$1,display_name=$2,description=$3,official_domain=$4,support_phone=$5,support_email=$6,website_url=$7,logo_url=$8,visibility=$9,ownership_verification_status=$10,updated_at=now() WHERE id=$11`, provider.LegalName, provider.DisplayName, provider.Description, provider.OfficialDomain, provider.SupportPhone, provider.SupportEmail, provider.WebsiteURL, provider.LogoURL, provider.Visibility, status, provider.ID)
	if err != nil {
		return err
	}
	if sensitive {
		_, _ = tx.ExecContext(ctx, `UPDATE billing_systems SET ownership_verification_status='pending',updated_at=now() WHERE provider_id=$1 AND ownership_verification_status='verified'`, provider.ID)
		_, _ = tx.ExecContext(ctx, `UPDATE billing_protections p SET status='suspended',updated_at=now() FROM billing_systems b WHERE b.id=p.billing_system_id AND b.provider_id=$1 AND p.status='active'`, provider.ID)
	}
	if err = r.auditTx(ctx, tx, "", actorID, "provider.updated", "billing_provider", provider.ID, "Authorized provider profile update", map[string]any{"sensitive_identity_changed": sensitive}); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *BillingRepository) Permission(ctx context.Context, systemID, userID, platformRole string) (*models.BillingPermission, error) {
	p := &models.BillingPermission{}
	if platformRole == "admin" {
		p.Role = "platform_admin"
		p.CanView = true
		p.CanEdit = true
		p.CanManageMembers = true
		p.CanTransfer = true
		_ = r.db.QueryRowContext(ctx, `SELECT COALESCE(provider_id::text,'') FROM billing_systems WHERE id=$1`, systemID).Scan(&p.ProviderID)
		return p, nil
	}
	var role string
	err := r.db.QueryRowContext(ctx, `SELECT COALESCE(b.provider_id::text,''),COALESCE((SELECT role FROM billing_provider_members WHERE provider_id=b.provider_id AND user_id=$2 AND status='active'),(SELECT role FROM billing_system_members WHERE billing_system_id=b.id AND user_id=$2 AND status='active'),'') FROM billing_systems b WHERE b.id=$1`, systemID, userID).Scan(&p.ProviderID, &role)
	if err != nil {
		return nil, err
	}
	p.Role = role
	p.CanView = role != ""
	p.CanEdit = role == "owner" || role == "admin" || role == "editor"
	p.CanManageMembers = role == "owner" || role == "admin"
	p.CanTransfer = role == "owner"
	return p, nil
}
func (r *BillingRepository) ProviderAccess(ctx context.Context, userID string) (*models.BillingProviderAccess, error) {
	// Product-only grants still open Provider Portal. They are grouped under
	// their provider but never imply organization-wide member administration.
	rows, err := r.db.QueryContext(ctx, `WITH grants AS (
		SELECT provider_id,user_id,role FROM billing_provider_members WHERE user_id=$1 AND status='active'
		UNION ALL
		SELECT b.provider_id,sm.user_id,sm.role FROM billing_system_members sm JOIN billing_systems b ON b.id=sm.billing_system_id WHERE sm.user_id=$1 AND sm.status='active'
	), ranked AS (
		SELECT provider_id, max(CASE role WHEN 'owner' THEN 4 WHEN 'admin' THEN 3 WHEN 'editor' THEN 2 ELSE 1 END) AS rank FROM grants GROUP BY provider_id
	) SELECT p.id,p.display_name,CASE ranked.rank WHEN 4 THEN 'owner' WHEN 3 THEN 'admin' WHEN 2 THEN 'editor' ELSE 'viewer' END,(SELECT count(*) FROM billing_systems WHERE provider_id=p.id AND status='active') FROM ranked JOIN billing_providers p ON p.id=ranked.provider_id ORDER BY p.display_name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &models.BillingProviderAccess{Providers: []*models.BillingProviderAccessItem{}}
	for rows.Next() {
		i := &models.BillingProviderAccessItem{}
		if err := rows.Scan(&i.ProviderID, &i.ProviderName, &i.Role, &i.ProductCount); err != nil {
			return nil, err
		}
		out.Providers = append(out.Providers, i)
	}
	out.HasAccess = len(out.Providers) > 0
	return out, rows.Err()
}
func (r *BillingRepository) ProviderSystems(ctx context.Context, userID string) ([]*models.BillingSystem, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT b.id FROM billing_systems b WHERE EXISTS(SELECT 1 FROM billing_provider_members m WHERE m.provider_id=b.provider_id AND m.user_id=$1 AND m.status='active') OR EXISTS(SELECT 1 FROM billing_system_members m WHERE m.billing_system_id=b.id AND m.user_id=$1 AND m.status='active') ORDER BY b.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingSystem{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		i, err := r.loadWhere(ctx, `id=$1`, id)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r *BillingRepository) UpdateAuthorized(ctx context.Context, item *models.BillingSystem, actorID, role string) error {
	p, err := r.Permission(ctx, item.ID, actorID, role)
	if err != nil || !p.CanEdit {
		return ErrBillingForbidden
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var site, phone, verification string
	if err := tx.QueryRowContext(ctx, `SELECT website_url,support_phone,ownership_verification_status FROM billing_systems WHERE id=$1 FOR UPDATE`, item.ID).Scan(&site, &phone, &verification); err != nil {
		return err
	}
	sensitive := verification == "verified" && (strings.TrimSpace(site) != strings.TrimSpace(item.WebsiteURL) || strings.TrimSpace(phone) != strings.TrimSpace(item.SupportPhone))
	if sensitive {
		verification = "pending"
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_systems SET name=$1,logo_url=$2,description=$3,owner_company=$4,support_phone=$5,support_whatsapp=$6,support_email=$7,support_hours=$8,website_url=$9,login_url=$10,referral_url=$11,documentation_url=$12,pricing_url=$13,supported_features=$14,supported_platforms=$15,screenshot_urls=$16,ownership_verification_status=$17,version=version+1,updated_at=now() WHERE id=$18`, item.Name, item.LogoURL, item.Description, item.OwnerCompany, item.SupportPhone, item.SupportWhatsApp, item.SupportEmail, item.SupportHours, item.WebsiteURL, item.LoginURL, item.ReferralURL, item.DocumentationURL, item.PricingURL, pq.Array(item.SupportedFeatures), pq.Array(item.SupportedPlatforms), pq.Array(nonNilStrings(item.ScreenshotURLs)), verification, item.ID)
	if err != nil {
		return err
	}
	if sensitive {
		_, _ = tx.ExecContext(ctx, `UPDATE billing_protections SET status='suspended',updated_at=now() WHERE billing_system_id=$1 AND status='active'`, item.ID)
	}
	_ = r.auditTx(ctx, tx, item.ID, actorID, "billing.updated", "billing_system", item.ID, "Authorized listing update", map[string]any{"sensitive_identity_changed": sensitive})
	return tx.Commit()
}

func (r *BillingRepository) MyBillings(ctx context.Context, userID string) ([]*models.ISPBillingSelection, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,billing_system_id,is_primary,status,added_at FROM isp_billing WHERE isp_id=$1 AND status='active' ORDER BY is_primary DESC,added_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.ISPBillingSelection{}
	for rows.Next() {
		i := &models.ISPBillingSelection{ISPUserID: userID}
		if err := rows.Scan(&i.ID, &i.BillingSystemID, &i.IsPrimary, &i.Status, &i.AddedAt); err != nil {
			return nil, err
		}
		i.BillingSystem, err = r.Get(ctx, i.BillingSystemID)
		if err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) AddMyBilling(ctx context.Context, userID, systemID string) (*models.ISPBillingSelection, error) {
	i := &models.ISPBillingSelection{ID: uuid.NewString(), ISPUserID: userID, BillingSystemID: systemID, Status: "active", AddedAt: time.Now().UTC()}
	err := r.db.QueryRowContext(ctx, `INSERT INTO isp_billing(id,isp_id,billing_system_id,status,added_at,removed_at) SELECT $1,$2,id,'active',$3,NULL FROM billing_systems WHERE id=$4 AND status='active' AND listing_status='published' AND visibility<>'restricted' ON CONFLICT(isp_id,billing_system_id) DO UPDATE SET status='active',removed_at=NULL,added_at=EXCLUDED.added_at RETURNING id,is_primary,status,added_at`, i.ID, userID, i.AddedAt, systemID).Scan(&i.ID, &i.IsPrimary, &i.Status, &i.AddedAt)
	if err != nil {
		return nil, err
	}
	i.BillingSystem, err = r.Get(ctx, systemID)
	return i, err
}
func (r *BillingRepository) RemoveMyBilling(ctx context.Context, userID, systemID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE isp_billing SET status='removed',is_primary=false,removed_at=now() WHERE isp_id=$1 AND billing_system_id=$2 AND status='active'`, userID, systemID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
func (r *BillingRepository) SetPrimaryBilling(ctx context.Context, userID, systemID string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `UPDATE isp_billing SET is_primary=false WHERE isp_id=$1 AND status='active'`, userID); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE isp_billing SET is_primary=true WHERE isp_id=$1 AND billing_system_id=$2 AND status='active'`, userID, systemID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return tx.Commit()
}

func (r *BillingRepository) Vote(ctx context.Context, systemID, userID string, vote int) (*models.BillingVoteSummary, error) {
	if vote != 1 && vote != -1 {
		return nil, errors.New("vote must be -1 or 1")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var old int
	err = tx.QueryRowContext(ctx, `SELECT vote FROM billing_system_votes WHERE billing_system_id=$1 AND user_id=$2 FOR UPDATE`, systemID, userID).Scan(&old)
	if err == nil && old == vote {
		_, err = tx.ExecContext(ctx, `DELETE FROM billing_system_votes WHERE billing_system_id=$1 AND user_id=$2`, systemID, userID)
		vote = 0
	} else if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE billing_system_votes SET vote=$3,updated_at=now() WHERE billing_system_id=$1 AND user_id=$2`, systemID, userID, vote)
	} else if errors.Is(err, sql.ErrNoRows) {
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_system_votes VALUES($1,$2,$3,now())`, systemID, userID, vote)
	}
	if err != nil {
		return nil, err
	}
	out := &models.BillingVoteSummary{UserVote: vote}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE vote=1),count(*) FILTER(WHERE vote=-1) FROM billing_system_votes WHERE billing_system_id=$1`, systemID).Scan(&out.Likes, &out.Dislikes); err != nil {
		return nil, err
	}
	return out, tx.Commit()
}
func (r *BillingRepository) VoteSummary(ctx context.Context, systemID, userID string) (*models.BillingVoteSummary, error) {
	i := &models.BillingVoteSummary{}
	err := r.db.QueryRowContext(ctx, `SELECT count(*) FILTER(WHERE vote=1),count(*) FILTER(WHERE vote=-1),COALESCE((SELECT vote FROM billing_system_votes WHERE billing_system_id=$1 AND user_id=$2),0) FROM billing_system_votes WHERE billing_system_id=$1`, systemID, userID).Scan(&i.Likes, &i.Dislikes, &i.UserVote)
	return i, err
}
func (r *BillingRepository) DeleteVote(ctx context.Context, systemID, userID string) (*models.BillingVoteSummary, error) {
	if _, err := r.db.ExecContext(ctx, `DELETE FROM billing_system_votes WHERE billing_system_id=$1 AND user_id=$2`, systemID, userID); err != nil {
		return nil, err
	}
	return r.VoteSummary(ctx, systemID, userID)
}

func (r *BillingRepository) CreateOwnershipClaim(ctx context.Context, c *models.BillingOwnershipClaim, evidence []*models.BillingClaimEvidence) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var verified, protected bool
	if err = tx.QueryRowContext(ctx, `SELECT is_verified AND phone_verified_at IS NOT NULL FROM users WHERE id=$1`, c.ClaimantUserID).Scan(&verified); err != nil {
		return err
	}
	if !verified {
		return ErrPhoneVerificationNeeded
	}
	// A claimant may start several legitimate cases, but a burst of claims is a
	// strong impersonation signal. This is enforced server-side, independently
	// of the general HTTP rate limiter.
	var attempts int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM billing_ownership_claims WHERE claimant_user_id=$1 AND created_at>now()-interval '24 hours'`, c.ClaimantUserID).Scan(&attempts); err != nil {
		return err
	}
	if attempts >= 5 {
		return ErrBillingRateLimited
	}

	var activeClaims int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM billing_ownership_claims WHERE claimant_user_id=$1 AND status IN ('pending_owner_response','owner_approved','disputed','under_admin_review','more_evidence_required','appealed')`, c.ClaimantUserID).Scan(&activeClaims); err != nil {
		return err
	}
	if activeClaims >= 3 {
		return errors.New("maximum active ownership claims limit reached (3 concurrent claims allowed)")
	}

	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_protections WHERE billing_system_id=$1 AND status='active' AND expires_at>now())`, c.BillingSystemID).Scan(&protected); err != nil {
		return err
	}

	isFraud := c.IsFraudReport || strings.EqualFold(c.ReportType, "credible_fraud") || strings.EqualFold(c.ReportType, "fraud")
	if protected {
		// Routine self-service claims are blocked when protection is active.
		// Credible fraud reports bypass the routine owner response and route directly
		// to administrator investigation.
		if !isFraud {
			return ErrBillingProtected
		}
		c.IsFraudReport = true
		c.ReportType = "credible_fraud"
		c.Priority = "urgent"
		c.Status = "under_admin_review"
	} else if isFraud {
		c.IsFraudReport = true
		c.ReportType = "credible_fraud"
		c.Priority = "urgent"
		c.Status = "under_admin_review"
	} else {
		c.IsFraudReport = false
		c.ReportType = "routine_claim"
		c.Priority = "normal"
		c.Status = "pending_owner_response"
	}

	c.ID = uuid.NewString()
	c.CreatedAt = time.Now().UTC()
	c.UpdatedAt = c.CreatedAt
	due := c.CreatedAt.Add(7 * 24 * time.Hour)
	c.OwnerResponseDueAt = &due
	_ = tx.QueryRowContext(ctx, `SELECT COALESCE(owner_id::text,'') FROM billing_systems WHERE id=$1`, c.BillingSystemID).Scan(&c.CurrentOwnerUserID)
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_ownership_claims(id,billing_system_id,claimant_user_id,status,claimant_role,claimant_company,official_domain,support_phone_e164,claimant_reason,current_owner_user_id,owner_response_due_at,is_fraud_report,report_type,priority,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,$11,$12,$13,$14,$15,$15)`, c.ID, c.BillingSystemID, c.ClaimantUserID, c.Status, c.ClaimantRole, c.ClaimantCompany, c.OfficialDomain, c.SupportPhoneE164, c.ClaimantReason, c.CurrentOwnerUserID, due, c.IsFraudReport, c.ReportType, c.Priority, c.CreatedAt)
	if err != nil {
		return ErrBillingConflict
	}
	for _, e := range evidence {
		e.ID = uuid.NewString()
		if e.Visibility == "" {
			e.Visibility = "reviewers"
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_claim_evidence VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, e.ID, c.ID, c.ClaimantUserID, e.EvidenceType, e.Summary, pq.Array(e.MediaURLs), e.Visibility, c.CreatedAt)
		if err != nil {
			return err
		}
	}
	if c.CurrentOwnerUserID != "" && !c.IsFraudReport {
		_ = r.outboxTx(ctx, tx, c.CurrentOwnerUserID, "billing.claim.received", "Ownership claim received", "A new ownership claim needs review. Ownership remains unchanged during investigation.", map[string]any{"claim_id": c.ID})
	}
	if c.IsFraudReport {
		_ = r.auditTx(ctx, tx, c.BillingSystemID, c.ClaimantUserID, "fraud_report.submitted", "billing_claim", c.ID, c.ClaimantReason, map[string]any{"priority": "urgent"})
		_ = r.outboxTx(ctx, tx, c.ClaimantUserID, "billing.fraud_report.submitted", "Fraud report received", "Your report has been escalated for high-priority administrator review.", map[string]any{"claim_id": c.ID})
	} else {
		_ = r.outboxTx(ctx, tx, c.ClaimantUserID, "billing.claim.submitted", "Claim submitted", "Phone verification does not grant ownership. ISPiloLite will review your evidence.", map[string]any{"claim_id": c.ID})
		_ = r.auditTx(ctx, tx, c.BillingSystemID, c.ClaimantUserID, "ownership_claim.created", "billing_claim", c.ID, c.ClaimantReason, nil)
	}
	return tx.Commit()
}

func (r *BillingRepository) GetOwnershipClaim(ctx context.Context, id, actorID, actorRole string) (*models.BillingOwnershipClaim, error) {
	i := &models.BillingOwnershipClaim{}
	var due, decided sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT c.id,c.billing_system_id,b.name,c.claimant_user_id,u.name,CASE WHEN length(u.phone)>6 THEN left(u.phone,4)||'••••'||right(u.phone,2) ELSE '' END,c.status,c.claimant_role,c.claimant_company,c.official_domain,c.support_phone_e164,c.claimant_reason,COALESCE(c.current_owner_user_id::text,''),COALESCE(c.reviewed_by::text,''),c.decision_reason,c.version,c.owner_response_due_at,COALESCE(c.is_fraud_report,false),COALESCE(c.report_type,'routine_claim'),COALESCE(c.priority,'normal'),c.created_at,c.decided_at,c.updated_at FROM billing_ownership_claims c JOIN billing_systems b ON b.id=c.billing_system_id JOIN users u ON u.id=c.claimant_user_id WHERE c.id=$1 AND ($3='admin' OR c.claimant_user_id=$2 OR c.current_owner_user_id=$2 OR EXISTS(SELECT 1 FROM billing_provider_members m WHERE m.provider_id=b.provider_id AND m.user_id=$2 AND m.status='active' AND m.role IN ('owner','admin')))`, id, actorID, actorRole).Scan(&i.ID, &i.BillingSystemID, &i.BillingSystemName, &i.ClaimantUserID, &i.ClaimantName, &i.ClaimantPhoneMasked, &i.Status, &i.ClaimantRole, &i.ClaimantCompany, &i.OfficialDomain, &i.SupportPhoneE164, &i.ClaimantReason, &i.CurrentOwnerUserID, &i.ReviewedBy, &i.DecisionReason, &i.Version, &due, &i.IsFraudReport, &i.ReportType, &i.Priority, &i.CreatedAt, &decided, &i.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if due.Valid {
		v := due.Time
		i.OwnerResponseDueAt = &v
	}
	if decided.Valid {
		v := decided.Time
		i.DecidedAt = &v
	}
	i.Evidence, _ = r.claimEvidence(ctx, id)
	i.Responses, _ = r.claimResponses(ctx, id)
	return i, nil
}
func (r *BillingRepository) ListOwnershipClaims(ctx context.Context, actorID, role, status string, received bool, limit int) ([]*models.BillingOwnershipClaim, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	condition := `($2='admin' OR c.claimant_user_id=$1)`
	if received {
		condition = `($2='admin' OR c.current_owner_user_id=$1 OR EXISTS(SELECT 1 FROM billing_provider_members m WHERE m.provider_id=b.provider_id AND m.user_id=$1 AND m.status='active' AND m.role IN ('owner','admin')))`
	}
	rows, err := r.db.QueryContext(ctx, `SELECT c.id FROM billing_ownership_claims c JOIN billing_systems b ON b.id=c.billing_system_id WHERE `+condition+` AND ($3='' OR c.status=$3) ORDER BY c.created_at DESC LIMIT $4`, actorID, role, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingOwnershipClaim{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		i, e := r.GetOwnershipClaim(ctx, id, actorID, role)
		if e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) AddClaimEvidence(ctx context.Context, id, actorID, role string, e *models.BillingClaimEvidence) error {
	if _, err := r.GetOwnershipClaim(ctx, id, actorID, role); err != nil {
		return ErrBillingForbidden
	}
	e.ID = uuid.NewString()
	e.ClaimID = id
	e.SubmittedBy = actorID
	e.CreatedAt = time.Now().UTC()
	if e.Visibility == "" {
		e.Visibility = "reviewers"
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO billing_claim_evidence VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, e.ID, id, actorID, e.EvidenceType, e.Summary, pq.Array(e.MediaURLs), e.Visibility, e.CreatedAt)
	return err
}

// RequestClaimEvidence is an explicit admin action rather than an overloaded
// final decision. It preserves the claim and gives the claimant a clear task.
func (r *BillingRepository) RequestClaimEvidence(ctx context.Context, id, adminID, reason string) error {
	if !meaningfulReason(reason) {
		return errors.New("substantive evidence request is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var claimant, system, status string
	if err = tx.QueryRowContext(ctx, `SELECT claimant_user_id,billing_system_id,status FROM billing_ownership_claims WHERE id=$1 FOR UPDATE`, id).Scan(&claimant, &system, &status); err != nil {
		return err
	}
	if status == "transferred" || status == "rejected" || status == "withdrawn" {
		return ErrBillingConflict
	}
	if _, err = tx.ExecContext(ctx, `UPDATE billing_ownership_claims SET status='more_evidence_required',reviewed_by=$2,decision_reason=$3,version=version+1,updated_at=now() WHERE id=$1`, id, adminID, reason); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO billing_claim_responses VALUES($1,$2,$3,'comment',$4,'{}',now())`, uuid.NewString(), id, adminID, reason); err != nil {
		return err
	}
	_ = r.auditTx(ctx, tx, system, adminID, "ownership_claim.evidence_requested", "billing_claim", id, reason, nil)
	_ = r.outboxTx(ctx, tx, claimant, "billing.claim.evidence_requested", "More evidence requested", "An ISPiloLite administrator requested more ownership evidence.", map[string]any{"claim_id": id})
	return tx.Commit()
}
func (r *BillingRepository) RespondToClaim(ctx context.Context, id, actorID, kind, reason string, media []string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var claimant, system, provider, status string
	if err = tx.QueryRowContext(ctx, `SELECT c.claimant_user_id,c.billing_system_id,COALESCE(b.provider_id::text,''),c.status FROM billing_ownership_claims c JOIN billing_systems b ON b.id=c.billing_system_id WHERE c.id=$1 FOR UPDATE`, id).Scan(&claimant, &system, &provider, &status); err != nil {
		return err
	}
	var allowed bool
	_ = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_systems WHERE id=$1 AND owner_id=$2) OR EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$3 AND user_id=$2 AND status='active' AND role='owner')`, system, actorID, provider).Scan(&allowed)
	if !allowed {
		return ErrBillingForbidden
	}
	next := "disputed"
	if kind == "approve_transfer" {
		next = "owner_approved"
	}
	if kind == "report_abuse" {
		next = "under_admin_review"
	}
	if status == "transferred" || status == "rejected" {
		return ErrBillingConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_ownership_claims SET status=$2,version=version+1,updated_at=now() WHERE id=$1`, id, next)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_claim_responses VALUES($1,$2,$3,$4,$5,$6,now())`, uuid.NewString(), id, actorID, kind, reason, pq.Array(media))
	if err != nil {
		return err
	}
	_ = r.outboxTx(ctx, tx, claimant, "billing.claim.response", "Ownership claim updated", "The current owner responded to your claim.", map[string]any{"claim_id": id})
	return tx.Commit()
}
func (r *BillingRepository) WithdrawClaim(ctx context.Context, id, actorID string) error {
	res, err := r.db.ExecContext(ctx, `UPDATE billing_ownership_claims SET status='withdrawn',version=version+1,updated_at=now() WHERE id=$1 AND claimant_user_id=$2 AND status NOT IN ('transferred','rejected','withdrawn')`, id, actorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBillingConflict
	}
	return nil
}
func (r *BillingRepository) AppealClaim(ctx context.Context, id, actorID, reason string, media []string) error {
	if len(strings.TrimSpace(reason)) < 20 {
		return errors.New("appeal must explain new evidence")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE billing_ownership_claims SET status='appealed',version=version+1,updated_at=now() WHERE id=$1 AND claimant_user_id=$2 AND status='rejected' AND decided_at>now()-interval '30 days'`, id, actorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrBillingConflict
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_claim_responses VALUES($1,$2,$3,'appeal',$4,$5,now())`, uuid.NewString(), id, actorID, reason, pq.Array(media))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (r *BillingRepository) AdminDecideClaim(ctx context.Context, id, adminID, decision, reason, evidence string, version int) error {
	if !meaningfulReason(reason) || !meaningfulReason(evidence) {
		return errors.New("substantive decision notes and evidence summary are required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var system, claimant, status, owner, provider, domain, phone string
	var currentVersion int
	err = tx.QueryRowContext(ctx, `SELECT c.billing_system_id,c.claimant_user_id,c.status,c.version,COALESCE(c.current_owner_user_id::text,''),b.provider_id,c.official_domain,c.support_phone_e164 FROM billing_ownership_claims c JOIN billing_systems b ON b.id=c.billing_system_id WHERE c.id=$1 FOR UPDATE`, id).Scan(&system, &claimant, &status, &currentVersion, &owner, &provider, &domain, &phone)
	if err != nil {
		return err
	}
	if claimant == adminID {
		return ErrBillingForbidden
	}
	if version > 0 && version != currentVersion {
		return ErrBillingConflict
	}
	if status == "transferred" || status == "rejected" || status == "withdrawn" {
		return ErrBillingConflict
	}
	if decision != "approved" && decision != "rejected" && decision != "more_evidence_required" && decision != "escalated" {
		return errors.New("invalid decision")
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_claim_decisions VALUES($1,$2,$3,$4,$5,$6,now())`, uuid.NewString(), id, adminID, decision, reason, evidence)
	if err != nil {
		return err
	}
	next := decision
	if decision == "escalated" {
		next = "under_admin_review"
	}
	if decision == "approved" {
		verification := uuid.NewString()
		_, _ = tx.ExecContext(ctx, `UPDATE billing_verifications SET status='revoked',revoked_at=now() WHERE billing_system_id=$1 AND status='verified'`, system)
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_verifications(id,billing_system_id,provider_id,verified_user_id,verified_by_admin_id,status,official_domain,domain_verification_method,support_phone_e164,support_verification_method,evidence_summary) VALUES($1,$2,$3,$4,$5,'verified',$6,'admin_evidence_review',$7,'admin_support_check',$8)`, verification, system, provider, claimant, adminID, domain, phone, evidence)
		if err != nil {
			return err
		}
		if owner != "" {
			_, _ = tx.ExecContext(ctx, `UPDATE billing_provider_members SET status='revoked',updated_at=now() WHERE provider_id=$1 AND user_id=$2 AND role='owner'`, provider, owner)
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_provider_members(id,provider_id,user_id,role,status,granted_by,provenance) VALUES($1,$2,$3,'owner','active',$4,'approved_claim') ON CONFLICT(provider_id,user_id) DO UPDATE SET role='owner',status='active',granted_by=$4,provenance='approved_claim',updated_at=now()`, uuid.NewString(), provider, claimant, adminID)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE billing_systems SET owner_id=$2,ownership_verification_status='verified',business_verified=true,version=version+1,updated_at=now() WHERE id=$1`, system, claimant)
		if err != nil {
			return err
		}
		_, _ = tx.ExecContext(ctx, `UPDATE billing_providers SET ownership_verification_status='verified',official_domain=CASE WHEN $2<>'' THEN $2 ELSE official_domain END,updated_at=now() WHERE id=$1`, provider, domain)
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_ownership_transfers VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7,now())`, uuid.NewString(), system, id, owner, claimant, adminID, reason)
		if err != nil {
			return err
		}
		next = "transferred"
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_ownership_claims SET status=$2,reviewed_by=$3,decision_reason=$4,decided_at=CASE WHEN $2 IN ('transferred','rejected') THEN now() ELSE decided_at END,version=version+1,updated_at=now() WHERE id=$1`, id, next, adminID, reason)
	if err != nil {
		return err
	}
	_ = r.auditTx(ctx, tx, system, adminID, "ownership_claim."+decision, "billing_claim", id, reason, map[string]any{"claimant_id": claimant})
	_ = r.outboxTx(ctx, tx, claimant, "billing.claim."+decision, "Ownership claim decision", "Open ISPiloLite to review the administrator decision.", map[string]any{"claim_id": id})
	return tx.Commit()
}

func (r *BillingRepository) AdminVerifyListing(ctx context.Context, system, admin, user, domain, phone, evidence, status string) error {
	if status != "verified" && status != "pending" && status != "revoked" {
		return errors.New("invalid verification status")
	}
	if !meaningfulReason(evidence) {
		return errors.New("substantive evidence summary is required")
	}
	if user == admin && status == "verified" {
		return ErrBillingForbidden
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var provider string
	if err = tx.QueryRowContext(ctx, `SELECT provider_id FROM billing_systems WHERE id=$1 FOR UPDATE`, system).Scan(&provider); err != nil {
		return err
	}
	_, _ = tx.ExecContext(ctx, `UPDATE billing_verifications SET status='revoked',revoked_at=now() WHERE billing_system_id=$1 AND status='verified'`, system)
	if status == "verified" {
		_, err = tx.ExecContext(ctx, `INSERT INTO billing_verifications(id,billing_system_id,provider_id,verified_user_id,verified_by_admin_id,status,official_domain,domain_verification_method,support_phone_e164,support_verification_method,evidence_summary) VALUES($1,$2,$3,NULLIF($4,'')::uuid,$5,'verified',$6,'admin_evidence_review',$7,'admin_support_check',$8)`, uuid.NewString(), system, provider, user, admin, domain, phone, evidence)
		if err == nil && user != "" {
			_, err = tx.ExecContext(ctx, `INSERT INTO billing_provider_members(id,provider_id,user_id,role,status,granted_by,provenance) VALUES($1,$2,$3,'owner','active',$4,'admin') ON CONFLICT(provider_id,user_id) DO UPDATE SET role='owner',status='active',granted_by=$4,updated_at=now()`, uuid.NewString(), provider, user, admin)
		}
	}
	if err == nil {
		_, err = tx.ExecContext(ctx, `UPDATE billing_systems SET owner_id=CASE WHEN $3='verified' THEN NULLIF($2,'')::uuid ELSE owner_id END,ownership_verification_status=$3,business_verified=($3='verified'),version=version+1,updated_at=now() WHERE id=$1`, system, user, status)
	}
	if err != nil {
		return err
	}
	if status == "revoked" {
		_, _ = tx.ExecContext(ctx, `UPDATE billing_protections SET status='revoked',updated_at=now() WHERE billing_system_id=$1 AND status IN ('active','suspended')`, system)
	}
	_, _ = tx.ExecContext(ctx, `UPDATE billing_providers SET ownership_verification_status=$2,updated_at=now() WHERE id=$1`, provider, status)
	_ = r.auditTx(ctx, tx, system, admin, "ownership_verification."+status, "billing_system", system, evidence, nil)
	return tx.Commit()
}

func (r *BillingRepository) ProviderMembers(ctx context.Context, provider, actor, role string) ([]*models.BillingProviderMember, error) {
	if role != "admin" {
		var ok bool
		_ = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active')`, provider, actor).Scan(&ok)
		if !ok {
			return nil, ErrBillingForbidden
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT m.id,m.provider_id,m.user_id,u.name,u.email,m.role,m.status,m.provenance,m.created_at FROM billing_provider_members m JOIN users u ON u.id=m.user_id WHERE m.provider_id=$1 ORDER BY m.role,u.name`, provider)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingProviderMember{}
	for rows.Next() {
		i := &models.BillingProviderMember{}
		if err = rows.Scan(&i.ID, &i.ProviderID, &i.UserID, &i.UserName, &i.UserEmail, &i.Role, &i.Status, &i.Provenance, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) CreateProviderInvitation(ctx context.Context, provider, actor, user, email, role, token string) error {
	if role != "admin" && role != "editor" && role != "viewer" {
		return errors.New("invalid invitation role")
	}
	var ok bool
	_ = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active' AND role IN ('owner','admin'))`, provider, actor).Scan(&ok)
	if !ok {
		return ErrBillingForbidden
	}
	hash := sha256.Sum256([]byte(token))
	_, err := r.db.ExecContext(ctx, `INSERT INTO billing_provider_invitations(id,provider_id,invited_user_id,invited_email,role,token_hash,invited_by,expires_at) VALUES($1,$2,NULLIF($3,'')::uuid,$4,$5,$6,$7,now()+interval '7 days')`, uuid.NewString(), provider, user, strings.ToLower(strings.TrimSpace(email)), role, hex.EncodeToString(hash[:]), actor)
	return err
}
func (r *BillingRepository) AcceptProviderInvitation(ctx context.Context, actor, token string) error {
	hash := sha256.Sum256([]byte(token))
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, provider, user, email, role, actorEmail string
	if err = tx.QueryRowContext(ctx, `SELECT id,provider_id,COALESCE(invited_user_id::text,''),invited_email,role FROM billing_provider_invitations WHERE token_hash=$1 AND status='pending' AND expires_at>now() FOR UPDATE`, hex.EncodeToString(hash[:])).Scan(&id, &provider, &user, &email, &role); err != nil {
		return err
	}
	_ = tx.QueryRowContext(ctx, `SELECT lower(email) FROM users WHERE id=$1`, actor).Scan(&actorEmail)
	if (user != "" && user != actor) || (user == "" && email != "" && email != actorEmail) {
		return ErrBillingForbidden
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_provider_members(id,provider_id,user_id,role,status,provenance) VALUES($1,$2,$3,$4,'active','invitation') ON CONFLICT(provider_id,user_id) DO UPDATE SET role=$4,status='active',provenance='invitation',updated_at=now()`, uuid.NewString(), provider, actor, role)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_provider_invitations SET status='accepted',accepted_at=now() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (r *BillingRepository) RemoveProviderMember(ctx context.Context, provider, actor, target string) error {
	var ar, tr string
	_ = r.db.QueryRowContext(ctx, `SELECT role FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active'`, provider, actor).Scan(&ar)
	_ = r.db.QueryRowContext(ctx, `SELECT role FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active'`, provider, target).Scan(&tr)
	if (ar != "owner" && ar != "admin") || tr == "owner" || (ar == "admin" && tr == "admin") {
		return ErrBillingForbidden
	}
	_, err := r.db.ExecContext(ctx, `UPDATE billing_provider_members SET status='revoked',updated_at=now() WHERE provider_id=$1 AND user_id=$2`, provider, target)
	return err
}

func (r *BillingRepository) CreateSystemInvitation(ctx context.Context, systemID, actor, email, role, token string) error {
	if role != "admin" && role != "editor" && role != "viewer" {
		return errors.New("invalid invitation role")
	}
	p, err := r.Permission(ctx, systemID, actor, "")
	if err != nil || !p.CanManageMembers {
		return ErrBillingForbidden
	}
	hash := sha256.Sum256([]byte(token))
	_, err = r.db.ExecContext(ctx, `INSERT INTO billing_system_invitations(id,billing_system_id,invited_email,role,token_hash,invited_by,expires_at) VALUES($1,$2,$3,$4,$5,$6,now()+interval '7 days')`, uuid.NewString(), systemID, strings.ToLower(strings.TrimSpace(email)), role, hex.EncodeToString(hash[:]), actor)
	return err
}
func (r *BillingRepository) AcceptSystemInvitation(ctx context.Context, actor, token string) error {
	hash := sha256.Sum256([]byte(token))
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id, system, user, email, role, actorEmail string
	if err = tx.QueryRowContext(ctx, `SELECT id,billing_system_id,COALESCE(invited_user_id::text,''),invited_email,role FROM billing_system_invitations WHERE token_hash=$1 AND status='pending' AND expires_at>now() FOR UPDATE`, hex.EncodeToString(hash[:])).Scan(&id, &system, &user, &email, &role); err != nil {
		return err
	}
	_ = tx.QueryRowContext(ctx, `SELECT lower(email) FROM users WHERE id=$1`, actor).Scan(&actorEmail)
	if (user != "" && user != actor) || (user == "" && email != "" && email != actorEmail) {
		return ErrBillingForbidden
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO billing_system_members(id,billing_system_id,user_id,role,status,granted_by) VALUES($1,$2,$3,$4,'active',$5) ON CONFLICT(billing_system_id,user_id) DO UPDATE SET role=$4,status='active',granted_by=$5,updated_at=now()`, uuid.NewString(), system, actor, role, actor); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE billing_system_invitations SET status='accepted',accepted_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	_ = r.auditTx(ctx, tx, system, actor, "system_member.invitation_accepted", "billing_system_invitation", id, "Product-level invitation accepted", nil)
	return tx.Commit()
}
func (r *BillingRepository) AuditActivity(ctx context.Context, providerID, actor, role string, limit int) ([]*models.BillingAuditLog, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if role != "admin" {
		var ok bool
		_ = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_provider_members WHERE provider_id=$1 AND user_id=$2 AND status='active')`, providerID, actor).Scan(&ok)
		if !ok {
			return nil, ErrBillingForbidden
		}
	}
	rows, err := r.db.QueryContext(ctx, `SELECT l.id,COALESCE(l.billing_system_id::text,''),COALESCE(l.actor_user_id::text,''),l.action,l.target_type,COALESCE(l.target_id::text,''),l.reason,l.created_at FROM billing_audit_logs l JOIN billing_systems b ON b.id=l.billing_system_id WHERE b.provider_id=$1 ORDER BY l.created_at DESC LIMIT $2`, providerID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingAuditLog{}
	for rows.Next() {
		i := &models.BillingAuditLog{}
		if err = rows.Scan(&i.ID, &i.BillingSystemID, &i.ActorUserID, &i.Action, &i.TargetType, &i.TargetID, &i.Reason, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (r *BillingRepository) CurrentProtection(ctx context.Context, system string) (*models.BillingProtection, error) {
	i := &models.BillingProtection{BillingSystemID: system, Status: "none"}
	var start, end sql.NullTime
	err := r.db.QueryRowContext(ctx, `SELECT id,activation_type,status,term_code,COALESCE(order_id::text,''),admin_reason,starts_at,expires_at,created_at FROM billing_protections WHERE billing_system_id=$1 ORDER BY created_at DESC LIMIT 1`, system).Scan(&i.ID, &i.ActivationType, &i.Status, &i.TermCode, &i.OrderID, &i.AdminReason, &start, &end, &i.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return i, nil
	}
	if err != nil {
		return nil, err
	}
	if start.Valid {
		v := start.Time
		i.StartsAt = &v
	}
	if end.Valid {
		v := end.Time
		i.ExpiresAt = &v
	}
	return i, nil
}
func (r *BillingRepository) CreateProtectionOrder(ctx context.Context, system, actor, term, provider string, amount int64, currency string) (*models.BillingProtectionOrder, error) {
	p, err := r.Permission(ctx, system, actor, "")
	if err != nil || !p.CanManageMembers {
		return nil, ErrBillingForbidden
	}
	var verified bool
	_ = r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_verifications WHERE billing_system_id=$1 AND status='verified')`, system).Scan(&verified)
	if !verified {
		return nil, errors.New("verified ownership is required")
	}
	if _, err = protectionExpiry(time.Now().UTC(), term); err != nil {
		return nil, err
	}
	i := &models.BillingProtectionOrder{ID: uuid.NewString(), BillingSystemID: system, RequestedBy: actor, TermCode: term, AmountMinor: amount, Currency: currency, PaymentStatus: "pending", PaymentProvider: provider, CreatedAt: time.Now().UTC()}
	_, err = r.db.ExecContext(ctx, `INSERT INTO billing_protection_orders(id,billing_system_id,requested_by,term_code,amount_minor,quoted_amount_minor,currency,payment_status,payment_provider,created_at,updated_at) VALUES($1,$2,$3,$4,$5,$5,$6,'pending',$7,$8,$8)`, i.ID, system, actor, term, amount, currency, provider, i.CreatedAt)
	return i, err
}
func (r *BillingRepository) ConfirmProtectionPayment(ctx context.Context, id, provider, reference string, amount int64, currency string) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var expected int64
	var cur, rail, status, user, system string
	if err = tx.QueryRowContext(ctx, `SELECT quoted_amount_minor,currency,payment_provider,payment_status,requested_by,billing_system_id FROM billing_protection_orders WHERE id=$1 FOR UPDATE`, id).Scan(&expected, &cur, &rail, &status, &user, &system); err != nil {
		return err
	}
	if status == "confirmed" {
		return tx.Commit()
	}
	if expected != amount || cur != currency || rail != provider || strings.TrimSpace(reference) == "" {
		return ErrBillingConflict
	}
	_, err = tx.ExecContext(ctx, `UPDATE billing_protection_orders SET payment_status='confirmed',payment_reference=$2,payment_confirmed_at=now(),updated_at=now() WHERE id=$1`, id, reference)
	if err != nil {
		return err
	}
	_ = r.outboxTx(ctx, tx, user, "billing.protection.payment_confirmed", "Protection payment confirmed", "Payment is confirmed and awaiting administrator activation.", map[string]any{"order_id": id, "billing_system_id": system})
	return tx.Commit()
}
func (r *BillingRepository) PendingProtections(ctx context.Context) ([]*models.BillingProtectionOrder, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,billing_system_id,requested_by,term_code,amount_minor,currency,payment_status,payment_provider,payment_reference,payment_confirmed_at,created_at FROM billing_protection_orders o WHERE payment_status='confirmed' AND NOT EXISTS(SELECT 1 FROM billing_protections WHERE order_id=o.id AND status IN ('pending','active')) ORDER BY payment_confirmed_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingProtectionOrder{}
	for rows.Next() {
		i := &models.BillingProtectionOrder{}
		var at sql.NullTime
		if err = rows.Scan(&i.ID, &i.BillingSystemID, &i.RequestedBy, &i.TermCode, &i.AmountMinor, &i.Currency, &i.PaymentStatus, &i.PaymentProvider, &i.PaymentReference, &at, &i.CreatedAt); err != nil {
			return nil, err
		}
		if at.Valid {
			v := at.Time
			i.PaymentConfirmedAt = &v
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) ActivateProtection(ctx context.Context, system, admin, kind, term, order, reason string) (*models.BillingProtection, error) {
	if !meaningfulReason(reason) {
		return nil, errors.New("substantive protection reason is required")
	}
	now := time.Now().UTC()
	end, err := protectionExpiry(now, term)
	if err != nil {
		return nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var verification, owner string
	if err = tx.QueryRowContext(ctx, `SELECT v.id,COALESCE(b.owner_id::text,'') FROM billing_verifications v JOIN billing_systems b ON b.id=v.billing_system_id WHERE v.billing_system_id=$1 AND v.status='verified' LIMIT 1 FOR UPDATE OF v`, system).Scan(&verification, &owner); err != nil {
		return nil, errors.New("active verified ownership is required")
	}
	if kind == "paid" {
		var t, s, b string
		if err = tx.QueryRowContext(ctx, `SELECT term_code,payment_status,billing_system_id FROM billing_protection_orders WHERE id=$1 FOR UPDATE`, order).Scan(&t, &s, &b); err != nil || t != term || s != "confirmed" || b != system {
			return nil, errors.New("confirmed matching payment is required")
		}
	} else if kind != "admin" {
		return nil, errors.New("invalid protection type")
	}
	var active bool
	_ = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_protections WHERE billing_system_id=$1 AND status='active' AND expires_at>now())`, system).Scan(&active)
	if active {
		return nil, ErrBillingConflict
	}
	i := &models.BillingProtection{ID: uuid.NewString(), BillingSystemID: system, ActivationType: kind, Status: "active", TermCode: term, OrderID: order, AdminReason: reason, StartsAt: &now, ExpiresAt: &end, CreatedAt: now}
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_protections VALUES($1,$2,$3,'active',$4,NULLIF($5,'')::uuid,$6,$7,$8,$9,$10,$9,$9)`, i.ID, system, kind, term, order, verification, admin, reason, now, end)
	if err != nil {
		return nil, err
	}
	_ = r.auditTx(ctx, tx, system, admin, "protection.activated", "billing_protection", i.ID, reason, nil)
	if owner != "" {
		_ = r.outboxTx(ctx, tx, owner, "billing.protection.activated", "Protection activated", "Anti-impersonation protection is now active.", map[string]any{"protection_id": i.ID})
	}
	return i, tx.Commit()
}
func (r *BillingRepository) SetProtectionStatus(ctx context.Context, id, admin, status, reason string) error {
	if status != "suspended" && status != "revoked" {
		return errors.New("invalid protection status")
	}
	if !meaningfulReason(reason) {
		return errors.New("substantive reason is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var system, owner string
	if err = tx.QueryRowContext(ctx, `SELECT p.billing_system_id,COALESCE(b.owner_id::text,'') FROM billing_protections p JOIN billing_systems b ON b.id=p.billing_system_id WHERE p.id=$1 FOR UPDATE`, id).Scan(&system, &owner); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `UPDATE billing_protections SET status=$2,admin_reason=admin_reason||E'\n'||$3,updated_at=now() WHERE id=$1 AND status IN ('active','suspended')`, id, status, reason)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	_ = r.auditTx(ctx, tx, system, admin, "protection."+status, "billing_protection", id, reason, nil)
	if owner != "" {
		_ = r.outboxTx(ctx, tx, owner, "billing.protection."+status, "Protection status changed", "Anti-impersonation protection was "+status+". Open ISPiloLite for details.", map[string]any{"protection_id": id, "billing_system_id": system})
	}
	return tx.Commit()
}

func (r *BillingRepository) ListProtections(ctx context.Context, systemID, status string, limit int) ([]*models.BillingProtection, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, billing_system_id, activation_type, status, term_code, COALESCE(order_id::text, ''), admin_reason, starts_at, expires_at, created_at
		FROM billing_protections
		WHERE ($1 = '' OR billing_system_id = $1::uuid)
		  AND ($2 = '' OR status = $2)
		ORDER BY created_at DESC
		LIMIT $3`, systemID, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*models.BillingProtection{}
	for rows.Next() {
		i := &models.BillingProtection{}
		var start, end sql.NullTime
		if err := rows.Scan(&i.ID, &i.BillingSystemID, &i.ActivationType, &i.Status, &i.TermCode, &i.OrderID, &i.AdminReason, &start, &end, &i.CreatedAt); err != nil {
			return nil, err
		}
		if start.Valid {
			v := start.Time
			i.StartsAt = &v
		}
		if end.Valid {
			v := end.Time
			i.ExpiresAt = &v
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

var mandatoryBillingNotificationCategories = map[string]bool{
	"ownership_transfer":  true,
	"claim_decision":      true,
	"fraud_investigation": true,
	"dispute_notice":      true,
}

var allBillingNotificationCategories = []string{
	"ownership_transfer",
	"claim_decision",
	"fraud_investigation",
	"dispute_notice",
	"protection_expiry",
	"directory_updates",
}

var allBillingNotificationChannels = []string{"sms", "email", "in_app"}

func (r *BillingRepository) GetNotificationPreferences(ctx context.Context, userID string) ([]*models.BillingNotificationPreference, error) {
	rows, err := r.db.QueryContext(ctx, `
		SELECT channel, event_category, enabled, is_mandatory, updated_at
		FROM billing_notification_preferences
		WHERE user_id = $1`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	stored := make(map[string]*models.BillingNotificationPreference)
	for rows.Next() {
		var p models.BillingNotificationPreference
		p.UserID = userID
		if err := rows.Scan(&p.Channel, &p.EventCategory, &p.Enabled, &p.IsMandatory, &p.UpdatedAt); err != nil {
			return nil, err
		}
		key := p.Channel + ":" + p.EventCategory
		stored[key] = &p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	var result []*models.BillingNotificationPreference
	for _, ch := range allBillingNotificationChannels {
		for _, cat := range allBillingNotificationCategories {
			key := ch + ":" + cat
			mandatory := mandatoryBillingNotificationCategories[cat]
			if existing, ok := stored[key]; ok {
				existing.IsMandatory = mandatory
				if mandatory {
					existing.Enabled = true
				}
				result = append(result, existing)
			} else {
				result = append(result, &models.BillingNotificationPreference{
					UserID:        userID,
					Channel:       ch,
					EventCategory: cat,
					Enabled:       true,
					IsMandatory:   mandatory,
					UpdatedAt:     now,
				})
			}
		}
	}
	return result, nil
}

func (r *BillingRepository) UpdateNotificationPreference(ctx context.Context, userID, channel, category string, enabled bool) error {
	channel = strings.TrimSpace(channel)
	category = strings.TrimSpace(category)
	validChannel := false
	for _, c := range allBillingNotificationChannels {
		if c == channel {
			validChannel = true
			break
		}
	}
	if !validChannel {
		return errors.New("invalid notification channel")
	}

	validCategory := false
	for _, c := range allBillingNotificationCategories {
		if c == category {
			validCategory = true
			break
		}
	}
	if !validCategory {
		return errors.New("invalid notification category")
	}

	mandatory := mandatoryBillingNotificationCategories[category]
	if mandatory && !enabled {
		return errors.New("mandatory notification event cannot be disabled")
	}

	_, err := r.db.ExecContext(ctx, `
		INSERT INTO billing_notification_preferences(user_id, channel, event_category, enabled, is_mandatory, updated_at)
		VALUES($1, $2, $3, $4, $5, now())
		ON CONFLICT(user_id, channel, event_category) DO UPDATE
		SET enabled = EXCLUDED.enabled, is_mandatory = EXCLUDED.is_mandatory, updated_at = now()`,
		userID, channel, category, enabled, mandatory)
	return err
}

func (r *BillingRepository) ListOutboxDeliveries(ctx context.Context, channel, status string, limit int) ([]*models.BillingDeliveryOutboxItem, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `
		SELECT id, user_id, COALESCE(channel, 'sms'), event_type, title, message, data, status, attempts, available_at, delivered_at, last_error, COALESCE(provider_message_id, ''), COALESCE(idempotency_key, ''), created_at
		FROM billing_notification_outbox
		WHERE ($1 = '' OR channel = $1)
		  AND ($2 = '' OR status = $2)
		ORDER BY created_at DESC
		LIMIT $3`, channel, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []*models.BillingDeliveryOutboxItem{}
	for rows.Next() {
		var i models.BillingDeliveryOutboxItem
		var rawData []byte
		var delivered sql.NullTime
		if err := rows.Scan(&i.ID, &i.UserID, &i.Channel, &i.EventType, &i.Title, &i.Message, &rawData, &i.Status, &i.Attempts, &i.AvailableAt, &delivered, &i.LastError, &i.ProviderMessageID, &i.IdempotencyKey, &i.CreatedAt); err != nil {
			return nil, err
		}
		if delivered.Valid {
			v := delivered.Time
			i.DeliveredAt = &v
		}
		if len(rawData) > 0 {
			_ = json.Unmarshal(rawData, &i.Data)
		}
		out = append(out, &i)
	}
	return out, rows.Err()
}

func (r *BillingRepository) GetDeliveryMetrics(ctx context.Context) (*models.BillingDeliveryMetrics, error) {
	m := &models.BillingDeliveryMetrics{
		ByChannel: make(map[string]int),
	}
	err := r.db.QueryRowContext(ctx, `
		SELECT 
			COUNT(*) FILTER (WHERE status = 'pending'),
			COUNT(*) FILTER (WHERE status = 'delivered'),
			COUNT(*) FILTER (WHERE status = 'failed'),
			COUNT(*) FILTER (WHERE attempts > 1)
		FROM billing_notification_outbox`).Scan(&m.PendingCount, &m.DeliveredCount, &m.FailedCount, &m.RetryCount)
	if err != nil {
		return nil, err
	}

	rows, err := r.db.QueryContext(ctx, `
		SELECT COALESCE(channel, 'sms'), COUNT(*)
		FROM billing_notification_outbox
		GROUP BY COALESCE(channel, 'sms')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var ch string
		var count int
		if err := rows.Scan(&ch, &count); err == nil {
			m.ByChannel[ch] = count
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return m, nil
}

func (r *BillingRepository) RetryOutboxDelivery(ctx context.Context, id, actorID string) error {
	res, err := r.db.ExecContext(ctx, `
		UPDATE billing_notification_outbox
		SET status = 'pending', available_at = now(), last_error = '', attempts = attempts + 1
		WHERE id = $1 AND status IN ('failed', 'processing')`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *BillingRepository) auditTx(ctx context.Context, tx *sql.Tx, system, actor, action, target, id, reason string, metadata map[string]any) error {
	data, _ := json.Marshal(metadata)
	if string(data) == "null" {
		data = []byte(`{}`)
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO billing_audit_logs VALUES($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,NULLIF($6,'')::uuid,$7,$8,now())`, uuid.NewString(), system, actor, action, target, id, reason, data)
	return err
}
func (r *BillingRepository) outboxTx(ctx context.Context, tx *sql.Tx, user, kind, title, message string, data map[string]any) error {
	payload, _ := json.Marshal(data)
	category := billingNotificationCategory(kind)
	// In-app history is authoritative and is never optional. SMS/email copies
	// are created only where the member enabled the relevant preference.
	channels := []string{"in_app"}
	for _, channel := range []string{"sms", "email"} {
		var enabled bool
		err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT enabled FROM billing_notification_preferences WHERE user_id=$1 AND channel=$2 AND event_category=$3),true)`, user, channel, category).Scan(&enabled)
		if err != nil {
			return err
		}
		if enabled {
			channels = append(channels, channel)
		}
	}
	for _, channel := range channels {
		id := uuid.NewString()
		key := kind + ":" + user + ":" + channel + ":" + id
		if _, err := tx.ExecContext(ctx, `INSERT INTO billing_notification_outbox(id,user_id,channel,event_type,title,message,data,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, id, user, channel, kind, title, message, payload, key); err != nil {
			return err
		}
	}
	return nil
}

func billingNotificationCategory(event string) string {
	switch {
	case strings.Contains(event, "transfer"):
		return "ownership_transfer"
	case strings.Contains(event, "fraud"):
		return "fraud_investigation"
	case strings.Contains(event, "dispute"), strings.Contains(event, "response"):
		return "dispute_notice"
	case strings.Contains(event, "protection"):
		return "protection_expiry"
	case strings.Contains(event, "claim"):
		return "claim_decision"
	default:
		return "directory_updates"
	}
}
func (r *BillingRepository) claimEvidence(ctx context.Context, id string) ([]*models.BillingClaimEvidence, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,claim_id,submitted_by,evidence_type,summary,media_urls,visibility,created_at FROM billing_claim_evidence WHERE claim_id=$1 ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingClaimEvidence{}
	for rows.Next() {
		i := &models.BillingClaimEvidence{}
		if err = rows.Scan(&i.ID, &i.ClaimID, &i.SubmittedBy, &i.EvidenceType, &i.Summary, pq.Array(&i.MediaURLs), &i.Visibility, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (r *BillingRepository) claimResponses(ctx context.Context, id string) ([]*models.BillingClaimResponse, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,claim_id,actor_user_id,response_type,reason,media_urls,created_at FROM billing_claim_responses WHERE claim_id=$1 ORDER BY created_at`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*models.BillingClaimResponse{}
	for rows.Next() {
		i := &models.BillingClaimResponse{}
		if err = rows.Scan(&i.ID, &i.ClaimID, &i.ActorUserID, &i.ResponseType, &i.Reason, pq.Array(&i.MediaURLs), &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func meaningfulReason(v string) bool {
	v = strings.TrimSpace(v)
	if len([]rune(v)) < 20 {
		return false
	}
	letters := map[rune]bool{}
	for _, c := range strings.ToLower(v) {
		if c >= 'a' && c <= 'z' {
			letters[c] = true
		}
	}
	return len(letters) >= 6
}
func protectionExpiry(start time.Time, term string) (time.Time, error) {
	switch term {
	case "30d":
		return start.Add(30 * 24 * time.Hour), nil
	case "3mo":
		return start.AddDate(0, 3, 0), nil
	case "6mo":
		return start.AddDate(0, 6, 0), nil
	case "1yr":
		return start.AddDate(1, 0, 0), nil
	}
	return time.Time{}, errors.New("invalid protection term")
}
func ParseProtectionPrice(v string) (int64, error) {
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("protection pricing is not configured")
	}
	return n, nil
}
