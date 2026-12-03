package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"ispilolite/internal/models"
	"ispilolite/pkg/database"
)

// BillingRepository is the shared directory repository. Usage (isp_billing) is
// never used as a source of edit authorization: management access comes only
// from active provider/product memberships.
type BillingRepository struct{ db *sql.DB }

func NewBillingRepository() (*BillingRepository, error) {
	db, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &BillingRepository{db: db}, nil
}

// billingSelectColumns is shared by Get/load and List so every directory row is
// decorated with the same aggregate and badge data.
const billingSelectColumns = `id,COALESCE(owner_id::text,''),name,slug,logo_url,description,owner_company,owner_phone,support_phone,support_whatsapp,support_email,support_hours,website_url,login_url,referral_url,pricing_updated_at,status,domain_verified,business_verified,created_at,updated_at,documentation_url,pricing_url,supported_features,supported_platforms,visibility,listing_status,ownership_verification_status,
		(SELECT count(*) FROM billing_system_reviews WHERE billing_system_id=billing_systems.id AND status='active'),
		(SELECT COALESCE(avg((reliability+ease_of_use+support+features+value_for_money)/5.0),0) FROM billing_system_reviews WHERE billing_system_id=billing_systems.id AND status='active') AS average_rating,
		(SELECT count(*) FROM user_follows WHERE followee_id=billing_systems.id),screenshot_urls`

type billingScanner interface {
	Scan(dest ...any) error
}

func scanBillingSystem(row billingScanner, item *models.BillingSystem, total *int) error {
	var pricingUpdated sql.NullTime
	dest := []any{
		&item.ID, &item.OwnerID, &item.Name, &item.Slug, &item.LogoURL, &item.Description,
		&item.OwnerCompany, &item.OwnerPhone, &item.SupportPhone, &item.SupportWhatsApp,
		&item.SupportEmail, &item.SupportHours, &item.WebsiteURL, &item.LoginURL, &item.ReferralURL,
		&pricingUpdated, &item.Status, &item.DomainVerified, &item.BusinessVerified,
		&item.CreatedAt, &item.UpdatedAt, &item.DocumentationURL, &item.PricingURL,
		pq.Array(&item.SupportedFeatures), pq.Array(&item.SupportedPlatforms),
		&item.Visibility, &item.ListingStatus, &item.OwnershipVerificationStatus,
		&item.ReviewCount, &item.AverageRating, &item.FollowerCount, pq.Array(&item.ScreenshotURLs),
	}
	if total != nil {
		dest = append(dest, total)
	}
	if err := row.Scan(dest...); err != nil {
		return err
	}
	if pricingUpdated.Valid {
		value := pricingUpdated.Time
		item.PricingUpdatedAt = &value
	}
	return nil
}

// Create registers a directory listing. It creates (or reuses) the provider
// organization but deliberately grants no ownership or edit membership. Being
// the first registrant is not proof of ownership.
func (r *BillingRepository) Create(ctx context.Context, item *models.BillingSystem, ownerID string, ownershipRequested ...bool) error {
	if strings.TrimSpace(item.Name) == "" {
		return fmt.Errorf("name is required")
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	now := time.Now().UTC()
	item.ID = uuid.NewString()
	item.OwnerID = ""
	item.CreatedByUserID = ownerID
	item.Status = "active"
	item.ListingStatus = "published"
	item.Visibility = "public"
	requestOwnership := len(ownershipRequested) > 0 && ownershipRequested[0]
	item.OwnershipVerificationStatus = "unverified"
	if requestOwnership {
		item.OwnershipVerificationStatus = "pending"
	}
	item.CreatedAt = now
	item.UpdatedAt = now
	item.Slug = r.uniqueSlugTx(ctx, tx, item.Slug, item.Name)

	providerID, err := r.resolveProviderTx(ctx, tx, item, ownerID)
	if err != nil {
		return err
	}
	item.ProviderID = providerID
	var duplicate bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_systems WHERE provider_id=$1 AND (lower(regexp_replace(name,'[^a-zA-Z0-9]+','','g'))=lower(regexp_replace($2,'[^a-zA-Z0-9]+','','g')) OR EXISTS(SELECT 1 FROM billing_system_aliases a WHERE a.billing_system_id=billing_systems.id AND a.normalized_alias=lower(regexp_replace($2,'[^a-zA-Z0-9]+','','g')))))`, providerID, item.Name).Scan(&duplicate); err != nil {
		return err
	}
	if duplicate {
		return ErrBillingConflict
	}

	_, err = tx.ExecContext(ctx, `INSERT INTO billing_systems(
			id,owner_id,provider_id,name,slug,logo_url,description,owner_company,owner_phone,
			support_phone,support_whatsapp,support_email,support_hours,website_url,login_url,referral_url,
			status,created_at,updated_at,created_by_user_id,documentation_url,pricing_url,
			supported_features,supported_platforms,visibility,listing_status,ownership_verification_status,screenshot_urls)
		VALUES($1,NULLIF($2,'')::uuid,NULLIF($3,'')::uuid,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,
			'active',$17,$17,NULLIF($18,'')::uuid,$19,$20,$21,$22,'public','published',$23,$24)`,
		item.ID, item.OwnerID, providerID, item.Name, item.Slug, item.LogoURL, item.Description,
		item.OwnerCompany, item.OwnerPhone, item.SupportPhone, item.SupportWhatsApp, item.SupportEmail,
		item.SupportHours, item.WebsiteURL, item.LoginURL, item.ReferralURL, item.CreatedAt,
		item.CreatedByUserID, item.DocumentationURL, item.PricingURL,
		pq.Array(nonNilStrings(item.SupportedFeatures)), pq.Array(nonNilStrings(item.SupportedPlatforms)), item.OwnershipVerificationStatus, pq.Array(nonNilStrings(item.ScreenshotURLs)))
	if err != nil {
		var pqErr *pq.Error
		if errors.As(err, &pqErr) && pqErr.Code == "23505" {
			return ErrBillingConflict
		}
		return err
	}
	_, _ = tx.ExecContext(ctx, `INSERT INTO billing_system_aliases(billing_system_id,alias,normalized_alias,created_by_user_id) VALUES($1,$2,lower(regexp_replace($2,'[^a-zA-Z0-9]+','','g')),$3) ON CONFLICT(normalized_alias) DO NOTHING`, item.ID, item.Name, ownerID)
	_, _ = tx.ExecContext(ctx, `INSERT INTO billing_provider_aliases(provider_id,alias,normalized_alias,created_by_user_id) VALUES($1,$2,lower(regexp_replace($2,'[^a-zA-Z0-9]+','','g')),$3) ON CONFLICT(normalized_alias) DO NOTHING`, providerID, item.ProviderName, ownerID)
	if err := r.auditTx(ctx, tx, item.ID, ownerID, "listing.created", "billing_system", item.ID,
		"directory listing registered; no ownership granted", map[string]any{"provider_id": providerID, "ownership_requested": requestOwnership}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return r.enrichBillingSystem(ctx, item)
}

func (r *BillingRepository) uniqueSlugTx(ctx context.Context, tx *sql.Tx, slug, name string) string {
	base := billingSlug(slug)
	if base == "" {
		base = billingSlug(name)
	}
	if base == "" {
		base = "billing-system"
	}
	candidate := base
	for i := 1; i < 100; i++ {
		var exists bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_systems WHERE slug=$1)`, candidate).Scan(&exists); err != nil {
			break
		}
		if !exists {
			return candidate
		}
		candidate = fmt.Sprintf("%s-%d", base, i+1)
	}
	return base + "-" + uuid.NewString()[:8]
}

func (r *BillingRepository) resolveProviderTx(ctx context.Context, tx *sql.Tx, item *models.BillingSystem, ownerID string) (string, error) {
	if item.ProviderID != "" {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id::text FROM billing_providers WHERE id=$1`, item.ProviderID).Scan(&id)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	name := strings.TrimSpace(item.ProviderName)
	if name == "" {
		name = strings.TrimSpace(item.OwnerCompany)
	}
	if name == "" {
		name = strings.TrimSpace(item.Name)
	}
	var id string
	err := tx.QueryRowContext(ctx, `SELECT id::text FROM billing_providers WHERE lower(display_name)=lower($1) ORDER BY created_at LIMIT 1`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	id = uuid.NewString()
	slug := billingSlug(name) + "-" + uuid.NewString()[:8]
	_, err = tx.ExecContext(ctx, `INSERT INTO billing_providers(
			id,legal_name,display_name,slug,description,official_domain,support_phone,support_email,
			website_url,logo_url,visibility,ownership_verification_status,created_by_user_id,created_at,updated_at)
		VALUES($1,$2,$2,$3,'',$4,$5,$6,$7,$8,'public','unverified',NULLIF($9,'')::uuid,now(),now())`,
		id, name, slug, officialDomain(item.WebsiteURL), item.SupportPhone, item.SupportEmail,
		item.WebsiteURL, item.LogoURL, ownerID)
	return id, err
}

func (r *BillingRepository) SlugExists(ctx context.Context, slug string) (bool, error) {
	var exists bool
	err := r.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM billing_systems WHERE slug=$1)`, slug).Scan(&exists)
	return exists, err
}

func (r *BillingRepository) Get(ctx context.Context, id string) (*models.BillingSystem, error) {
	return r.load(ctx, `id=$1`, id)
}

func (r *BillingRepository) GetBySlug(ctx context.Context, slug string) (*models.BillingSystem, error) {
	return r.load(ctx, `slug=$1`, slug)
}

func (r *BillingRepository) load(ctx context.Context, where string, arg interface{}) (*models.BillingSystem, error) {
	item, err := r.loadWhere(ctx, `(`+where+`) AND visibility='public'`, arg)
	if err == nil {
		redactPublicBillingContacts(item)
	}
	return item, err
}

// loadWhere is for authenticated internal workflows (provider portal and
// moderation). Public Get/List must not expose unlisted or restricted records.
func (r *BillingRepository) loadWhere(ctx context.Context, where string, arg interface{}) (*models.BillingSystem, error) {
	item := &models.BillingSystem{}
	if err := scanBillingSystem(r.db.QueryRowContext(ctx, `SELECT `+billingSelectColumns+` FROM billing_systems WHERE `+where, arg), item, nil); err != nil {
		return nil, err
	}
	if err := r.enrichBillingSystem(ctx, item); err != nil {
		return nil, err
	}
	pricing, err := r.Pricing(ctx, item.ID)
	if err != nil {
		return nil, err
	}
	item.Pricing = pricing
	return item, nil
}

func (r *BillingRepository) List(ctx context.Context, query, serviceType string, limit, offset int) ([]*models.BillingSystem, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx, `SELECT `+billingSelectColumns+`,
		count(*) OVER()
		FROM billing_systems WHERE status='active' AND COALESCE(listing_status,'published')='published' AND visibility='public'
		AND ($1='' OR name ILIKE '%'||$1||'%' OR description ILIKE '%'||$1||'%')
		AND ($2='' OR EXISTS(SELECT 1 FROM billing_system_pricing WHERE billing_system_id=billing_systems.id AND service_type=$2 AND available=true))
		ORDER BY average_rating DESC NULLS LAST,name LIMIT $3 OFFSET $4`, query, serviceType, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]*models.BillingSystem, 0)
	total := 0
	for rows.Next() {
		item := &models.BillingSystem{}
		if err := scanBillingSystem(rows, item, &total); err != nil {
			return nil, 0, err
		}
		if err := r.enrichBillingSystem(ctx, item); err != nil {
			return nil, 0, err
		}
		redactPublicBillingContacts(item)
		items = append(items, item)
	}
	return items, total, rows.Err()
}

// Update is retained for callers that only have a billing system ID. It uses the
// same membership authorization as UpdateAuthorized and never consults
// isp_billing or owner_id.
func (r *BillingRepository) Update(ctx context.Context, item *models.BillingSystem, actorID string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE billing_systems SET name=$1,logo_url=$2,description=$3,
		owner_company=$4,owner_phone=$5,support_phone=$6,support_whatsapp=$7,support_email=$8,
		support_hours=$9,website_url=$10,login_url=$11,referral_url=$12,documentation_url=$13,
		pricing_url=$14,supported_features=$15,supported_platforms=$16,screenshot_urls=$17,updated_at=now()
		WHERE id=$18 AND `+billingMemberEditSQL("$18", "$19")+``,
		item.Name, item.LogoURL, item.Description, item.OwnerCompany, item.OwnerPhone,
		item.SupportPhone, item.SupportWhatsApp, item.SupportEmail, item.SupportHours,
		item.WebsiteURL, item.LoginURL, item.ReferralURL, item.DocumentationURL, item.PricingURL,
		pq.Array(nonNilStrings(item.SupportedFeatures)), pq.Array(nonNilStrings(item.SupportedPlatforms)), pq.Array(nonNilStrings(item.ScreenshotURLs)),
		item.ID, actorID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *BillingRepository) Archive(ctx context.Context, id, actorID string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE billing_systems SET status='archived',updated_at=now()
		WHERE id=$1 AND `+billingMemberRoleSQL("$1", "$2", "'owner','admin'"), id, actorID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// SetVerification is the legacy admin shortcut. It keeps the old columns in
// sync and only marks ownership verified when the admin explicitly sets
// business_verified.
func (r *BillingRepository) SetVerification(ctx context.Context, id string, domainVerified, businessVerified bool) error {
	status := "unverified"
	if businessVerified {
		status = "verified"
	}
	_, err := r.db.ExecContext(ctx, `UPDATE billing_systems SET domain_verified=$2,business_verified=$3,
		ownership_verification_status=$4,updated_at=now() WHERE id=$1`, id, domainVerified, businessVerified, status)
	return err
}

func (r *BillingRepository) Pricing(ctx context.Context, id string) ([]*models.BillingPrice, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,billing_system_id,service_type,currency,billing_period,amount,setup_fee,subscriber_limit,extra_subscriber_cost,transaction_fee_percent,notes,available,updated_at FROM billing_system_pricing WHERE billing_system_id=$1 ORDER BY service_type`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*models.BillingPrice, 0)
	for rows.Next() {
		item := &models.BillingPrice{}
		var amount, extra, fee sql.NullFloat64
		var limit sql.NullInt64
		if err := rows.Scan(&item.ID, &item.BillingSystemID, &item.ServiceType, &item.Currency, &item.BillingPeriod, &amount, &item.SetupFee, &limit, &extra, &fee, &item.Notes, &item.Available, &item.UpdatedAt); err != nil {
			return nil, err
		}
		if amount.Valid {
			value := amount.Float64
			item.Amount = &value
		}
		if extra.Valid {
			value := extra.Float64
			item.ExtraSubscriberCost = &value
		}
		if fee.Valid {
			value := fee.Float64
			item.TransactionFeePercent = &value
		}
		if limit.Valid {
			value := int(limit.Int64)
			item.SubscriberLimit = &value
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *BillingRepository) UpsertPricing(ctx context.Context, systemID, actorID string, prices []*models.BillingPrice, now time.Time) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var allowed bool
	if err := tx.QueryRowContext(ctx, `SELECT `+billingMemberEditSQL("$1", "$2"), systemID, actorID).Scan(&allowed); err != nil {
		return err
	}
	if !allowed {
		return sql.ErrNoRows
	}
	for _, price := range prices {
		if price.ServiceType == "" {
			continue
		}
		id := price.ID
		if id == "" {
			id = uuid.NewString()
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO billing_system_pricing(id,billing_system_id,service_type,currency,billing_period,amount,setup_fee,subscriber_limit,extra_subscriber_cost,transaction_fee_percent,notes,available,updated_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13)
			ON CONFLICT(billing_system_id,service_type) DO UPDATE SET currency=EXCLUDED.currency,billing_period=EXCLUDED.billing_period,amount=EXCLUDED.amount,setup_fee=EXCLUDED.setup_fee,subscriber_limit=EXCLUDED.subscriber_limit,extra_subscriber_cost=EXCLUDED.extra_subscriber_cost,transaction_fee_percent=EXCLUDED.transaction_fee_percent,notes=EXCLUDED.notes,available=EXCLUDED.available,updated_at=EXCLUDED.updated_at`, id, systemID, price.ServiceType, price.Currency, price.BillingPeriod, price.Amount, price.SetupFee, price.SubscriberLimit, price.ExtraSubscriberCost, price.TransactionFeePercent, price.Notes, price.Available, now)
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE billing_systems SET pricing_updated_at=$1,updated_at=$1 WHERE id=$2`, now, systemID); err != nil {
		return err
	}
	return tx.Commit()
}

func (r *BillingRepository) CreateReview(ctx context.Context, review *models.BillingReview) error {
	if review.Reliability < 1 || review.Reliability > 5 || review.EaseOfUse < 1 || review.EaseOfUse > 5 || review.Support < 1 || review.Support > 5 || review.Features < 1 || review.Features > 5 || review.ValueForMoney < 1 || review.ValueForMoney > 5 {
		return errors.New("ratings must be between 1 and 5")
	}
	review.ID = uuid.NewString()
	review.CreatedAt = time.Now().UTC()
	review.UpdatedAt = review.CreatedAt
	review.AverageScore = float64(review.Reliability+review.EaseOfUse+review.Support+review.Features+review.ValueForMoney) / 5.0
	_, err := r.db.ExecContext(ctx, `INSERT INTO billing_system_reviews(id,billing_system_id,reviewer_id,reliability,ease_of_use,support,features,value_for_money,comment,use_verified,photo_urls,status,created_at,updated_at)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,'active',$12,$13)
		ON CONFLICT(billing_system_id,reviewer_id) DO UPDATE SET reliability=EXCLUDED.reliability,ease_of_use=EXCLUDED.ease_of_use,support=EXCLUDED.support,features=EXCLUDED.features,value_for_money=EXCLUDED.value_for_money,comment=EXCLUDED.comment,use_verified=EXCLUDED.use_verified,photo_urls=EXCLUDED.photo_urls,status='active',updated_at=EXCLUDED.updated_at`, review.ID, review.BillingSystemID, review.ReviewerID, review.Reliability, review.EaseOfUse, review.Support, review.Features, review.ValueForMoney, review.Comment, review.UseVerified, pq.Array(nonNilStrings(review.PhotoURLs)), review.CreatedAt, review.UpdatedAt)
	return err
}

func (r *BillingRepository) Reviews(ctx context.Context, id string, limit, offset int) ([]*models.BillingReview, int, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := r.db.QueryContext(ctx, `SELECT r.id,r.billing_system_id,r.reviewer_id,u.name,u.role,r.reliability,r.ease_of_use,r.support,r.features,r.value_for_money,r.comment,r.use_verified,r.owner_reply,r.owner_replied_at,r.photo_urls,r.created_at,r.updated_at,count(*) OVER()
		FROM billing_system_reviews r JOIN users u ON u.id=r.reviewer_id
		WHERE r.billing_system_id=$1 AND r.status='active' ORDER BY r.created_at DESC LIMIT $2 OFFSET $3`, id, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	items := make([]*models.BillingReview, 0)
	total := 0
	for rows.Next() {
		item := &models.BillingReview{}
		var replied sql.NullTime
		if err := rows.Scan(&item.ID, &item.BillingSystemID, &item.ReviewerID, &item.ReviewerName, &item.ReviewerRole, &item.Reliability, &item.EaseOfUse, &item.Support, &item.Features, &item.ValueForMoney, &item.Comment, &item.UseVerified, &item.OwnerReply, &replied, pq.Array(&item.PhotoURLs), &item.CreatedAt, &item.UpdatedAt, &total); err != nil {
			return nil, 0, err
		}
		if replied.Valid {
			value := replied.Time
			item.OwnerRepliedAt = &value
		}
		item.AverageScore = float64(item.Reliability+item.EaseOfUse+item.Support+item.Features+item.ValueForMoney) / 5.0
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (r *BillingRepository) ReplyReview(ctx context.Context, systemID, ownerID, reviewID, reply string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE billing_system_reviews SET owner_reply=$1,owner_replied_at=now(),updated_at=now()
		WHERE id=$2 AND billing_system_id=$3 AND `+billingMemberEditSQL("$3", "$4"), reply, reviewID, systemID, ownerID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *BillingRepository) Flag(ctx context.Context, flag *models.BillingFlag) error {
	flag.ID = uuid.NewString()
	flag.Status = "open"
	flag.CreatedAt = time.Now().UTC()
	_, err := r.db.ExecContext(ctx, `INSERT INTO billing_system_flags(id,billing_system_id,reporter_id,reason,details,status,created_at) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(billing_system_id,reporter_id) DO UPDATE SET reason=EXCLUDED.reason,details=EXCLUDED.details,status='open',created_at=EXCLUDED.created_at`, flag.ID, flag.BillingSystemID, flag.ReporterID, flag.Reason, flag.Details, flag.Status, flag.CreatedAt)
	return err
}

// Claim is the legacy claim endpoint. New flow lives in CreateOwnershipClaim;
// this remains for older clients and still grants no permissions.
func (r *BillingRepository) Claim(ctx context.Context, claim *models.BillingClaim) error {
	claim.ID = uuid.NewString()
	claim.Status = "pending"
	claim.CreatedAt = time.Now().UTC()
	_, err := r.db.ExecContext(ctx, `INSERT INTO billing_system_claims(id,billing_system_id,claimant_id,evidence,status,created_at) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(billing_system_id,claimant_id) DO UPDATE SET evidence=EXCLUDED.evidence,status='pending',created_at=EXCLUDED.created_at`, claim.ID, claim.BillingSystemID, claim.ClaimantID, claim.Evidence, claim.Status, claim.CreatedAt)
	return err
}

func (r *BillingRepository) Manager(ctx context.Context, systemID, userID string) (bool, error) {
	var manager bool
	err := r.db.QueryRowContext(ctx, `SELECT `+billingMemberEditSQL("$1", "$2"), systemID, userID).Scan(&manager)
	return manager, err
}

func (r *BillingRepository) ResolveFlag(ctx context.Context, flagID, adminID, status string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE billing_system_flags SET status=$1 WHERE id=$2 AND status='open'`, status, flagID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *BillingRepository) ResolveClaim(ctx context.Context, claimID, adminID, status string) error {
	result, err := r.db.ExecContext(ctx, `UPDATE billing_system_claims SET status=$1,resolved_at=now() WHERE id=$2 AND status='pending'`, status, claimID)
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *BillingRepository) ListFlags(ctx context.Context, status string, limit int) ([]*models.BillingFlag, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id,billing_system_id,reporter_id,reason,details,status,created_at FROM billing_system_flags WHERE ($1='' OR status=$1) ORDER BY created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*models.BillingFlag, 0)
	for rows.Next() {
		item := &models.BillingFlag{}
		if err := rows.Scan(&item.ID, &item.BillingSystemID, &item.ReporterID, &item.Reason, &item.Details, &item.Status, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *BillingRepository) ListClaims(ctx context.Context, status string, limit int) ([]*models.BillingFlag, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id,billing_system_id,claimant_id,evidence,status,created_at FROM billing_system_claims WHERE ($1='' OR status=$1) ORDER BY created_at DESC LIMIT $2`, status, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]*models.BillingFlag, 0)
	for rows.Next() {
		item := &models.BillingFlag{}
		var claimant string
		if err := rows.Scan(&item.ID, &item.BillingSystemID, &claimant, &item.Reason, &item.Status, &item.CreatedAt); err != nil {
			return nil, err
		}
		item.Details = claimant
		items = append(items, item)
	}
	return items, rows.Err()
}

// billingMemberEditSQL returns a boolean expression that is true when the user
// has an active editor/admin/owner membership on the billing system. The
// billing system ID and user ID placeholders are supplied by the caller.
func billingMemberEditSQL(systemArg, userArg string) string {
	return `EXISTS(SELECT 1 FROM billing_systems b WHERE b.id=` + systemArg + ` AND (` +
		`EXISTS(SELECT 1 FROM billing_provider_members m WHERE m.provider_id=b.provider_id AND m.user_id=` + userArg + ` AND m.status='active' AND m.role IN ('owner','admin','editor'))` +
		` OR EXISTS(SELECT 1 FROM billing_system_members sm WHERE sm.billing_system_id=b.id AND sm.user_id=` + userArg + ` AND sm.status='active' AND sm.role IN ('admin','editor'))` +
		`))`
}

// billingMemberRoleSQL is the same check with a caller-supplied role list.
func billingMemberRoleSQL(systemArg, userArg, roles string) string {
	return `EXISTS(SELECT 1 FROM billing_systems b WHERE b.id=` + systemArg + ` AND (` +
		`EXISTS(SELECT 1 FROM billing_provider_members m WHERE m.provider_id=b.provider_id AND m.user_id=` + userArg + ` AND m.status='active' AND m.role IN (` + roles + `))` +
		` OR EXISTS(SELECT 1 FROM billing_system_members sm WHERE sm.billing_system_id=b.id AND sm.user_id=` + userArg + ` AND sm.status='active' AND sm.role IN (` + roles + `))` +
		`))`
}

func billingSlug(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	var b strings.Builder
	lastDash := false
	for _, r := range v {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			lastDash = false
		case !lastDash && b.Len() > 0:
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

func officialDomain(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimPrefix(u.Hostname(), "www."))
}

func nonNilStrings(in []string) []string {
	if in == nil {
		return []string{}
	}
	return in
}

// A contributor's phone and support addresses are private by default. The
// public directory reveals support contacts only after an administrator has
// verified the ownership identity; authorised portal calls use loadWhere and
// retain the operational contact data.
func redactPublicBillingContacts(item *models.BillingSystem) {
	item.OwnerPhone = ""
	if item.OwnershipVerificationStatus != "verified" {
		item.SupportPhone = ""
		item.SupportWhatsApp = ""
		item.SupportEmail = ""
	}
}
