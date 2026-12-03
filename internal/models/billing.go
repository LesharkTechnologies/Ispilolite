package models

import "time"

// Billing directory records deliberately separate usage, management access,
// verified ownership, and optional anti-impersonation protection.

type BillingSystem struct {
	ID                          string          `json:"id"`
	OwnerID                     string          `json:"owner_id"`
	Name                        string          `json:"name"`
	Slug                        string          `json:"slug"`
	LogoURL                     string          `json:"logo_url"`
	Description                 string          `json:"description"`
	OwnerCompany                string          `json:"owner_company"`
	OwnerPhone                  string          `json:"owner_phone"`
	SupportPhone                string          `json:"support_phone"`
	SupportWhatsApp             string          `json:"support_whatsapp"`
	SupportEmail                string          `json:"support_email"`
	SupportHours                string          `json:"support_hours"`
	WebsiteURL                  string          `json:"website_url"`
	LoginURL                    string          `json:"login_url"`
	ReferralURL                 string          `json:"referral_url"`
	PricingUpdatedAt            *time.Time      `json:"pricing_updated_at,omitempty"`
	Status                      string          `json:"status"`
	DomainVerified              bool            `json:"domain_verified"`
	BusinessVerified            bool            `json:"business_verified"`
	ReviewCount                 int             `json:"review_count"`
	AverageRating               float64         `json:"average_rating"`
	FollowerCount               int             `json:"follower_count"`
	CreatedAt                   time.Time       `json:"created_at"`
	UpdatedAt                   time.Time       `json:"updated_at"`
	Pricing                     []*BillingPrice `json:"pricing,omitempty"`
	ProviderID                  string          `json:"provider_id,omitempty"`
	ProviderName                string          `json:"provider_name,omitempty"`
	CreatedByUserID             string          `json:"created_by_user_id,omitempty"`
	DocumentationURL            string          `json:"documentation_url"`
	PricingURL                  string          `json:"pricing_url"`
	SupportedFeatures           []string        `json:"supported_features"`
	SupportedPlatforms          []string        `json:"supported_platforms"`
	Visibility                  string          `json:"visibility"`
	ListingStatus               string          `json:"listing_status"`
	OwnershipVerificationStatus string          `json:"ownership_verification_status"`
	AdoptionCount               int             `json:"adoption_count"`
	Likes                       int             `json:"likes"`
	Dislikes                    int             `json:"dislikes"`
	ProtectionStatus            string          `json:"protection_status"`
	ProtectionExpiresAt         *time.Time      `json:"protection_expires_at,omitempty"`
	ScreenshotURLs              []string        `json:"screenshot_urls"`
}

type BillingPrice struct {
	ID                    string    `json:"id"`
	BillingSystemID       string    `json:"billing_system_id"`
	ServiceType           string    `json:"service_type"`
	Currency              string    `json:"currency"`
	BillingPeriod         string    `json:"billing_period"`
	Amount                *float64  `json:"amount,omitempty"`
	SetupFee              float64   `json:"setup_fee"`
	SubscriberLimit       *int      `json:"subscriber_limit,omitempty"`
	ExtraSubscriberCost   *float64  `json:"extra_subscriber_cost,omitempty"`
	TransactionFeePercent *float64  `json:"transaction_fee_percent,omitempty"`
	Notes                 string    `json:"notes"`
	Available             bool      `json:"available"`
	UpdatedAt             time.Time `json:"updated_at"`
}

type BillingReview struct {
	ID              string     `json:"id"`
	BillingSystemID string     `json:"billing_system_id"`
	ReviewerID      string     `json:"reviewer_id"`
	ReviewerName    string     `json:"reviewer_name,omitempty"`
	ReviewerRole    string     `json:"reviewer_role,omitempty"`
	Reliability     int        `json:"reliability"`
	EaseOfUse       int        `json:"ease_of_use"`
	Support         int        `json:"support"`
	Features        int        `json:"features"`
	ValueForMoney   int        `json:"value_for_money"`
	AverageScore    float64    `json:"average_score"`
	Comment         string     `json:"comment"`
	UseVerified     bool       `json:"use_verified"`
	OwnerReply      string     `json:"owner_reply,omitempty"`
	OwnerRepliedAt  *time.Time `json:"owner_replied_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
	PhotoURLs       []string   `json:"photo_urls"`
}

type BillingFlag struct {
	ID              string    `json:"id"`
	BillingSystemID string    `json:"billing_system_id"`
	ReporterID      string    `json:"reporter_id"`
	Reason          string    `json:"reason"`
	Details         string    `json:"details"`
	Status          string    `json:"status"`
	CreatedAt       time.Time `json:"created_at"`
}

type BillingClaim struct {
	ID              string     `json:"id"`
	BillingSystemID string     `json:"billing_system_id"`
	ClaimantID      string     `json:"claimant_id"`
	Evidence        string     `json:"evidence"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	ResolvedAt      *time.Time `json:"resolved_at,omitempty"`
}

type BillingProvider struct {
	ID                          string    `json:"id"`
	LegalName                   string    `json:"legal_name"`
	DisplayName                 string    `json:"display_name"`
	Slug                        string    `json:"slug"`
	Description                 string    `json:"description"`
	OfficialDomain              string    `json:"official_domain"`
	SupportPhone                string    `json:"support_phone"`
	SupportEmail                string    `json:"support_email"`
	WebsiteURL                  string    `json:"website_url"`
	LogoURL                     string    `json:"logo_url"`
	Visibility                  string    `json:"visibility"`
	OwnershipVerificationStatus string    `json:"ownership_verification_status"`
	CreatedAt                   time.Time `json:"created_at"`
	UpdatedAt                   time.Time `json:"updated_at"`
}

// BillingDirectoryMatch is advisory only: users choose whether to use an
// existing listing, add a distinct product, or report a correction.
type BillingDirectoryMatch struct {
	Kind          string           `json:"kind"`
	MatchReason   string           `json:"match_reason"`
	Provider      *BillingProvider `json:"provider,omitempty"`
	BillingSystem *BillingSystem   `json:"billing_system,omitempty"`
}

type BillingAnnouncement struct {
	ID              string    `json:"id"`
	BillingSystemID string    `json:"billing_system_id"`
	AuthorUserID    string    `json:"author_user_id"`
	Title           string    `json:"title"`
	Body            string    `json:"body"`
	Visibility      string    `json:"visibility"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type BillingAuditLog struct {
	ID              string    `json:"id"`
	BillingSystemID string    `json:"billing_system_id,omitempty"`
	ActorUserID     string    `json:"actor_user_id,omitempty"`
	Action          string    `json:"action"`
	TargetType      string    `json:"target_type"`
	TargetID        string    `json:"target_id,omitempty"`
	Reason          string    `json:"reason,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

type BillingPermission struct {
	ProviderID       string `json:"provider_id"`
	Role             string `json:"role"`
	CanView          bool   `json:"can_view"`
	CanEdit          bool   `json:"can_edit"`
	CanManageMembers bool   `json:"can_manage_members"`
	CanTransfer      bool   `json:"can_transfer"`
}

type BillingProviderAccess struct {
	HasAccess bool                         `json:"has_access"`
	Providers []*BillingProviderAccessItem `json:"providers"`
}
type BillingProviderAccessItem struct {
	ProviderID   string `json:"provider_id"`
	ProviderName string `json:"provider_name"`
	Role         string `json:"role"`
	ProductCount int    `json:"product_count"`
}
type ISPBillingSelection struct {
	ID              string         `json:"id"`
	ISPUserID       string         `json:"isp_id"`
	BillingSystemID string         `json:"billing_system_id"`
	IsPrimary       bool           `json:"is_primary"`
	Status          string         `json:"status"`
	AddedAt         time.Time      `json:"added_at"`
	BillingSystem   *BillingSystem `json:"billing_system,omitempty"`
}
type BillingVoteSummary struct {
	Likes    int `json:"likes"`
	Dislikes int `json:"dislikes"`
	UserVote int `json:"user_vote"`
}

type BillingOwnershipClaim struct {
	ID                  string                  `json:"id"`
	BillingSystemID     string                  `json:"billing_system_id"`
	BillingSystemName   string                  `json:"billing_system_name,omitempty"`
	ClaimantUserID      string                  `json:"claimant_user_id"`
	ClaimantName        string                  `json:"claimant_name,omitempty"`
	ClaimantPhoneMasked string                  `json:"claimant_phone_masked,omitempty"`
	Status              string                  `json:"status"`
	ClaimantRole        string                  `json:"claimant_role"`
	ClaimantCompany     string                  `json:"claimant_company"`
	OfficialDomain      string                  `json:"official_domain"`
	SupportPhoneE164    string                  `json:"support_phone_e164"`
	ClaimantReason      string                  `json:"claimant_reason"`
	CurrentOwnerUserID  string                  `json:"current_owner_user_id,omitempty"`
	ReviewedBy          string                  `json:"reviewed_by,omitempty"`
	DecisionReason      string                  `json:"decision_reason,omitempty"`
	Version             int                     `json:"version"`
	IsFraudReport       bool                    `json:"is_fraud_report"`
	ReportType          string                  `json:"report_type"`
	Priority            string                  `json:"priority"`
	OwnerResponseDueAt  *time.Time              `json:"owner_response_due_at,omitempty"`
	CreatedAt           time.Time               `json:"created_at"`
	DecidedAt           *time.Time              `json:"decided_at,omitempty"`
	UpdatedAt           time.Time               `json:"updated_at"`
	Evidence            []*BillingClaimEvidence `json:"evidence,omitempty"`
	Responses           []*BillingClaimResponse `json:"responses,omitempty"`
}
type BillingClaimEvidence struct {
	ID           string    `json:"id"`
	ClaimID      string    `json:"claim_id"`
	SubmittedBy  string    `json:"submitted_by"`
	EvidenceType string    `json:"evidence_type"`
	Summary      string    `json:"summary"`
	MediaURLs    []string  `json:"media_urls"`
	Visibility   string    `json:"visibility"`
	CreatedAt    time.Time `json:"created_at"`
}
type BillingClaimResponse struct {
	ID           string    `json:"id"`
	ClaimID      string    `json:"claim_id"`
	ActorUserID  string    `json:"actor_user_id"`
	ResponseType string    `json:"response_type"`
	Reason       string    `json:"reason"`
	MediaURLs    []string  `json:"media_urls"`
	CreatedAt    time.Time `json:"created_at"`
}
type BillingProviderMember struct {
	ID         string    `json:"id"`
	ProviderID string    `json:"provider_id"`
	UserID     string    `json:"user_id"`
	UserName   string    `json:"user_name,omitempty"`
	UserEmail  string    `json:"user_email,omitempty"`
	Role       string    `json:"role"`
	Status     string    `json:"status"`
	Provenance string    `json:"provenance"`
	CreatedAt  time.Time `json:"created_at"`
}
type BillingProtection struct {
	ID              string     `json:"id"`
	BillingSystemID string     `json:"billing_system_id"`
	ActivationType  string     `json:"activation_type"`
	Status          string     `json:"status"`
	TermCode        string     `json:"term_code"`
	OrderID         string     `json:"order_id,omitempty"`
	AdminReason     string     `json:"admin_reason"`
	StartsAt        *time.Time `json:"starts_at,omitempty"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}
type BillingProtectionOrder struct {
	ID                 string     `json:"id"`
	BillingSystemID    string     `json:"billing_system_id"`
	RequestedBy        string     `json:"requested_by"`
	TermCode           string     `json:"term_code"`
	AmountMinor        int64      `json:"amount_minor"`
	Currency           string     `json:"currency"`
	PaymentStatus      string     `json:"payment_status"`
	PaymentProvider    string     `json:"payment_provider"`
	PaymentReference   string     `json:"payment_reference,omitempty"`
	PaymentConfirmedAt *time.Time `json:"payment_confirmed_at,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
}

type BillingNotificationPreference struct {
	UserID        string    `json:"user_id"`
	Channel       string    `json:"channel"`        // sms, email, in_app
	EventCategory string    `json:"event_category"` // ownership_transfer, claim_decision, fraud_investigation, protection_expiry, dispute_notice, directory_updates
	Enabled       bool      `json:"enabled"`
	IsMandatory   bool      `json:"is_mandatory"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type BillingDeliveryOutboxItem struct {
	ID                string         `json:"id"`
	UserID            string         `json:"user_id"`
	Channel           string         `json:"channel"`
	EventType         string         `json:"event_type"`
	Title             string         `json:"title"`
	Message           string         `json:"message"`
	Data              map[string]any `json:"data"`
	Status            string         `json:"status"` // pending, processing, delivered, failed
	Attempts          int            `json:"attempts"`
	AvailableAt       time.Time      `json:"available_at"`
	DeliveredAt       *time.Time     `json:"delivered_at,omitempty"`
	LastError         string         `json:"last_error,omitempty"`
	ProviderMessageID string         `json:"provider_message_id,omitempty"`
	IdempotencyKey    string         `json:"idempotency_key,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
}

type BillingDeliveryMetrics struct {
	PendingCount   int            `json:"pending_count"`
	DeliveredCount int            `json:"delivered_count"`
	FailedCount    int            `json:"failed_count"`
	RetryCount     int            `json:"retry_count"`
	ByChannel      map[string]int `json:"by_channel"`
}
