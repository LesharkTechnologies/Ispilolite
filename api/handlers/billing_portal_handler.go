package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/google/uuid"
	"ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/internal/repository/postgres"
	"ispilolite/internal/validation"
)

func (h *BillingHandler) Providers(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ListProviders(r.Context(), r.URL.Query().Get("q"), intQuery(r.URL.Query().Get("limit")))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) DirectoryMatches(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.DirectoryMatches(r.Context(), r.URL.Query().Get("name"), r.URL.Query().Get("website"), r.URL.Query().Get("provider"))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}
func (h *BillingHandler) RelatedBillingSystems(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.RelatedSystems(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}
func (h *BillingHandler) Announcements(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/billing-systems/")
	items, err := h.repo.Announcements(r.Context(), id, false)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}
func (h *BillingHandler) CreateAnnouncement(w http.ResponseWriter, r *http.Request) {
	var item models.BillingAnnouncement
	if decodeJSON(w, r, &item) != nil {
		respondWithError(w, http.StatusBadRequest, "invalid announcement")
		return
	}
	item.BillingSystemID = pathParam(r.URL.Path, "/api/v1/billing-systems/")
	if err := h.repo.CreateAnnouncement(r.Context(), &item, userIDFromContext(r.Context()), userRoleFromContext(r.Context())); err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: item})
}
func (h *BillingHandler) Provider(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.GetProvider(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-providers/"))
	if e != nil {
		respondWithError(w, 404, "billing provider not found")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) UpdateProvider(w http.ResponseWriter, r *http.Request) {
	var provider models.BillingProvider
	if decodeJSON(w, r, &provider) != nil || strings.TrimSpace(provider.DisplayName) == "" {
		respondWithError(w, http.StatusBadRequest, "provider display name is required")
		return
	}
	provider.ID = pathParam(r.URL.Path, "/api/v1/billing-providers/")
	if err := h.repo.UpdateProvider(r.Context(), &provider, userIDFromContext(r.Context()), userRoleFromContext(r.Context())); err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "provider profile updated"})
}
func (h *BillingHandler) ProviderProfile(w http.ResponseWriter, r *http.Request) {
	provider, err := h.repo.ProviderProfile(r.Context(), pathParam(r.URL.Path, "/api/v1/provider/"), userIDFromContext(r.Context()), userRoleFromContext(r.Context()))
	if err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: provider})
}
func (h *BillingHandler) MyBillings(w http.ResponseWriter, r *http.Request) {
	if !ispBillingRole(userRoleFromContext(r.Context())) {
		respondWithError(w, 403, "ISP role required")
		return
	}
	i, e := h.repo.MyBillings(r.Context(), userIDFromContext(r.Context()))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) AddMyBilling(w http.ResponseWriter, r *http.Request) {
	if !ispBillingRole(userRoleFromContext(r.Context())) {
		respondWithError(w, 403, "ISP role required")
		return
	}
	var in struct {
		ID string `json:"billing_system_id"`
	}
	if decodeJSON(w, r, &in) != nil || in.ID == "" {
		respondWithError(w, 400, "billing_system_id required")
		return
	}
	i, e := h.repo.AddMyBilling(r.Context(), userIDFromContext(r.Context()), in.ID)
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Message: "Added to My Billings. No OTP or ownership was granted.", Data: i})
}
func (h *BillingHandler) RemoveMyBilling(w http.ResponseWriter, r *http.Request) {
	if e := h.repo.RemoveMyBilling(r.Context(), userIDFromContext(r.Context()), pathParam(r.URL.Path, "/api/v1/isp/me/billings/")); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) PrimaryMyBilling(w http.ResponseWriter, r *http.Request) {
	if e := h.repo.SetPrimaryBilling(r.Context(), userIDFromContext(r.Context()), pathParam(r.URL.Path, "/api/v1/isp/me/billings/")); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) Vote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Vote int `json:"vote"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid vote")
		return
	}
	i, e := h.repo.Vote(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()), in.Vote)
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) MyVote(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.VoteSummary(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) DeleteVote(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.DeleteVote(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()))
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ProviderAccess(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ProviderAccess(r.Context(), userIDFromContext(r.Context()))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) MyPermissions(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.Permission(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()), userRoleFromContext(r.Context()))
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ProviderSystems(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ProviderSystems(r.Context(), userIDFromContext(r.Context()))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ProviderMembers(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ProviderMembers(r.Context(), pathParam(r.URL.Path, "/api/v1/provider/"), userIDFromContext(r.Context()), userRoleFromContext(r.Context()))
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) InviteProviderMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		UserID string `json:"user_id"`
		Email  string `json:"email"`
		Role   string `json:"role"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid invitation")
		return
	}
	token := uuid.NewString() + uuid.NewString()
	if e := h.repo.CreateProviderInvitation(r.Context(), pathParam(r.URL.Path, "/api/v1/provider/"), userIDFromContext(r.Context()), in.UserID, in.Email, in.Role, token); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Data: map[string]string{"invitation_token": token}})
}
func (h *BillingHandler) AcceptProviderInvitation(w http.ResponseWriter, r *http.Request) {
	if e := h.repo.AcceptProviderInvitation(r.Context(), userIDFromContext(r.Context()), pathParam(r.URL.Path, "/api/v1/provider-invitations/")); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) RemoveProviderMember(w http.ResponseWriter, r *http.Request) {
	p := pathParam(r.URL.Path, "/api/v1/provider/")
	u := pathParam(r.URL.Path, "/api/v1/provider/"+p+"/members/")
	if e := h.repo.RemoveProviderMember(r.Context(), p, userIDFromContext(r.Context()), u); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) InviteSystemMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if decodeJSON(w, r, &in) != nil || strings.TrimSpace(in.Email) == "" {
		respondWithError(w, 400, "email is required")
		return
	}
	token := uuid.NewString() + uuid.NewString()
	if err := h.repo.CreateSystemInvitation(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()), in.Email, in.Role, token); err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Data: map[string]string{"invitation_token": token}})
}
func (h *BillingHandler) AcceptSystemInvitation(w http.ResponseWriter, r *http.Request) {
	token := pathParam(r.URL.Path, "/api/v1/billing-system-invitations/")
	if err := h.repo.AcceptSystemInvitation(r.Context(), userIDFromContext(r.Context()), token); err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) ProviderAuditActivity(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.AuditActivity(r.Context(), pathParam(r.URL.Path, "/api/v1/provider/"), userIDFromContext(r.Context()), userRoleFromContext(r.Context()), intQuery(r.URL.Query().Get("limit")))
	if err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: items})
}

func (h *BillingHandler) CreateOwnershipClaim(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/billing-systems/")
	var in struct {
		Role     string                         `json:"claimant_role"`
		Company  string                         `json:"claimant_company"`
		Domain   string                         `json:"official_domain"`
		Phone    string                         `json:"support_phone_e164"`
		Reason   string                         `json:"reason"`
		Evidence []*models.BillingClaimEvidence `json:"evidence"`
	}
	if decodeJSON(w, r, &in) != nil || len(strings.TrimSpace(in.Reason)) < 20 {
		respondWithError(w, 422, "a detailed claim reason is required")
		return
	}
	for _, e := range in.Evidence {
		urls, x := validation.MediaURLs(e.MediaURLs, 6)
		if x != nil {
			respondWithErrorRaw(w, 400, x.Error())
			return
		}
		e.MediaURLs = urls
	}
	c := &models.BillingOwnershipClaim{BillingSystemID: id, ClaimantUserID: userIDFromContext(r.Context()), ClaimantRole: in.Role, ClaimantCompany: in.Company, OfficialDomain: in.Domain, SupportPhoneE164: in.Phone, ClaimantReason: in.Reason}
	if e := h.repo.CreateOwnershipClaim(r.Context(), c, in.Evidence); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Message: "Claim submitted. Phone verification does not grant ownership.", Data: c})
}
func (h *BillingHandler) GetClaim(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/billing-claims/")
	if id == "" {
		id = pathParam(r.URL.Path, "/api/v1/admin/billing-claims/")
	}
	i, e := h.repo.GetOwnershipClaim(r.Context(), id, userIDFromContext(r.Context()), userRoleFromContext(r.Context()))
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) MyClaims(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ListOwnershipClaims(r.Context(), userIDFromContext(r.Context()), userRoleFromContext(r.Context()), r.URL.Query().Get("status"), false, intQuery(r.URL.Query().Get("limit")))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ReceivedClaims(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ListOwnershipClaims(r.Context(), userIDFromContext(r.Context()), userRoleFromContext(r.Context()), r.URL.Query().Get("status"), true, intQuery(r.URL.Query().Get("limit")))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) RespondClaim(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/billing-claims/")
	var in struct {
		Reason string   `json:"reason"`
		Media  []string `json:"media_urls"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid response")
		return
	}
	kind := "dispute"
	if strings.HasSuffix(r.URL.Path, "/approve-transfer") {
		kind = "approve_transfer"
	}
	if strings.HasSuffix(r.URL.Path, "/report-abuse") {
		kind = "report_abuse"
	}
	urls, e := validation.MediaURLs(in.Media, 6)
	if e != nil {
		respondWithErrorRaw(w, 400, e.Error())
		return
	}
	if e = h.repo.RespondToClaim(r.Context(), id, userIDFromContext(r.Context()), kind, in.Reason, urls); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) WithdrawClaim(w http.ResponseWriter, r *http.Request) {
	if e := h.repo.WithdrawClaim(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-claims/"), userIDFromContext(r.Context())); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) ClaimEvidence(w http.ResponseWriter, r *http.Request) {
	var in models.BillingClaimEvidence
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid evidence")
		return
	}
	urls, e := validation.MediaURLs(in.MediaURLs, 6)
	if e != nil {
		respondWithErrorRaw(w, 400, e.Error())
		return
	}
	in.MediaURLs = urls
	if e = h.repo.AddClaimEvidence(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-claims/"), userIDFromContext(r.Context()), userRoleFromContext(r.Context()), &in); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Data: in})
}
func (h *BillingHandler) AppealClaim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string   `json:"reason"`
		Media  []string `json:"media_urls"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid appeal")
		return
	}
	urls, e := validation.MediaURLs(in.Media, 6)
	if e != nil {
		respondWithErrorRaw(w, 400, e.Error())
		return
	}
	if e = h.repo.AppealClaim(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-claims/"), userIDFromContext(r.Context()), in.Reason, urls); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) AdminClaimsV2(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.ListOwnershipClaims(r.Context(), userIDFromContext(r.Context()), "admin", r.URL.Query().Get("status"), true, intQuery(r.URL.Query().Get("limit")))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) DecideClaim(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/billing-claims/")
	var in struct {
		Decision   string `json:"decision"`
		Reason     string `json:"reason"`
		Evidence   string `json:"evidence_summary"`
		Version    int    `json:"expected_version"`
		Protection string `json:"protection_selection"`
		Term       string `json:"term_code"`
		OrderID    string `json:"order_id"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid decision")
		return
	}
	if in.Protection == "paid" && strings.TrimSpace(in.OrderID) == "" {
		respondWithError(w, 422, "a confirmed protection order is required before paid protection can be activated")
		return
	}
	claim, e := h.repo.GetOwnershipClaim(r.Context(), id, userIDFromContext(r.Context()), "admin")
	if e != nil {
		billingError(w, e)
		return
	}
	if e = h.repo.AdminDecideClaim(r.Context(), id, userIDFromContext(r.Context()), in.Decision, in.Reason, in.Evidence, in.Version); e != nil {
		billingError(w, e)
		return
	}
	if in.Protection == "admin" || in.Protection == "paid" {
		if _, e = h.repo.ActivateProtection(r.Context(), claim.BillingSystemID, userIDFromContext(r.Context()), in.Protection, in.Term, in.OrderID, in.Reason); e != nil {
			billingError(w, e)
			return
		}
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) RequestClaimEvidence(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Reason string `json:"reason"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, http.StatusBadRequest, "invalid evidence request")
		return
	}
	if err := h.repo.RequestClaimEvidence(r.Context(), pathParam(r.URL.Path, "/api/v1/admin/billing-claims/"), userIDFromContext(r.Context()), in.Reason); err != nil {
		billingError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true})
}
func (h *BillingHandler) VerifyOwnership(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status   string `json:"status"`
		User     string `json:"verified_user_id"`
		Domain   string `json:"official_domain"`
		Phone    string `json:"support_phone_e164"`
		Evidence string `json:"evidence_summary"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid verification")
		return
	}
	if e := h.repo.AdminVerifyListing(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()), in.User, in.Domain, in.Phone, in.Evidence, in.Status); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}

func (h *BillingHandler) Protection(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.CurrentProtection(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"))
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) CreateProtectionOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Term     string `json:"term_code"`
		Provider string `json:"payment_provider"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid order")
		return
	}
	price, e := postgres.ParseProtectionPrice(os.Getenv(priceEnv(in.Term)))
	if e != nil {
		billingError(w, e)
		return
	}
	if in.Provider == "" {
		in.Provider = "mpesa"
	}
	i, e := h.repo.CreateProtectionOrder(r.Context(), pathParam(r.URL.Path, "/api/v1/billing-systems/"), userIDFromContext(r.Context()), in.Term, in.Provider, price, "KES")
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Message: "Payment and admin approval are still required.", Data: i})
}
func (h *BillingHandler) PendingProtections(w http.ResponseWriter, r *http.Request) {
	i, e := h.repo.PendingProtections(r.Context())
	if e != nil {
		respondWithInternalError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ActivateProtection(w http.ResponseWriter, r *http.Request) {
	var in struct {
		System string `json:"billing_system_id"`
		Kind   string `json:"activation_type"`
		Term   string `json:"term_code"`
		Order  string `json:"order_id"`
		Reason string `json:"admin_reason"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid activation")
		return
	}
	i, e := h.repo.ActivateProtection(r.Context(), in.System, userIDFromContext(r.Context()), in.Kind, in.Term, in.Order, in.Reason)
	if e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: i})
}
func (h *BillingHandler) ChangeProtectionStatus(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
		Reason string `json:"reason"`
	}
	if decodeJSON(w, r, &in) != nil {
		respondWithError(w, 400, "invalid status")
		return
	}
	if e := h.repo.SetProtectionStatus(r.Context(), pathParam(r.URL.Path, "/api/v1/admin/billing-protections/"), userIDFromContext(r.Context()), in.Status, in.Reason); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}
func (h *BillingHandler) ProtectionPaymentWebhook(w http.ResponseWriter, r *http.Request) {
	provider := pathParam(r.URL.Path, "/api/v1/billing-protection-payments/webhooks/")
	body, e := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if e != nil {
		respondWithError(w, 400, "invalid webhook")
		return
	}
	secret := os.Getenv("BILLING_PROTECTION_WEBHOOK_SECRET")
	provided, x := hex.DecodeString(r.Header.Get("X-Ispilo-Signature"))
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	if secret == "" || x != nil || !hmac.Equal(provided, mac.Sum(nil)) {
		respondWithError(w, 401, "invalid signature")
		return
	}
	var in struct {
		Order     string `json:"order_id"`
		Reference string `json:"reference"`
		Amount    int64  `json:"amount_minor"`
		Currency  string `json:"currency"`
		Status    string `json:"status"`
	}
	if json.Unmarshal(body, &in) != nil || in.Status != "confirmed" {
		respondWithError(w, 400, "invalid event")
		return
	}
	if e = h.repo.ConfirmProtectionPayment(r.Context(), in.Order, provider, in.Reference, in.Amount, strings.ToUpper(in.Currency)); e != nil {
		billingError(w, e)
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true})
}

func (h *BillingHandler) NotificationPreferences(w http.ResponseWriter, r *http.Request) {
	prefs, err := h.repo.GetNotificationPreferences(r.Context(), userIDFromContext(r.Context()))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: prefs})
}

func (h *BillingHandler) UpdateNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	var list []struct {
		Channel       string `json:"channel"`
		EventCategory string `json:"event_category"`
		Enabled       bool   `json:"enabled"`
	}
	if err := json.Unmarshal(body, &list); err == nil && len(list) > 0 {
		for _, item := range list {
			if err := h.repo.UpdateNotificationPreference(r.Context(), userID, item.Channel, item.EventCategory, item.Enabled); err != nil {
				billingError(w, err)
				return
			}
		}
		prefs, _ := h.repo.GetNotificationPreferences(r.Context(), userID)
		respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "notification preferences updated", Data: prefs})
		return
	}

	var single struct {
		Channel       string `json:"channel"`
		EventCategory string `json:"event_category"`
		Enabled       bool   `json:"enabled"`
	}
	if err := json.Unmarshal(body, &single); err != nil || single.Channel == "" || single.EventCategory == "" {
		respondWithError(w, http.StatusBadRequest, "channel and event_category are required")
		return
	}

	if err := h.repo.UpdateNotificationPreference(r.Context(), userID, single.Channel, single.EventCategory, single.Enabled); err != nil {
		billingError(w, err)
		return
	}
	prefs, _ := h.repo.GetNotificationPreferences(r.Context(), userID)
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "notification preference updated", Data: prefs})
}

func (h *BillingHandler) AdminProtections(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.ListProtections(r.Context(), r.URL.Query().Get("system_id"), r.URL.Query().Get("status"), intQuery(r.URL.Query().Get("limit")))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *BillingHandler) SystemProtections(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/billing-systems/")
	items, err := h.repo.ListProtections(r.Context(), id, r.URL.Query().Get("status"), intQuery(r.URL.Query().Get("limit")))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *BillingHandler) AdminDeliveryMetrics(w http.ResponseWriter, r *http.Request) {
	metrics, err := h.repo.GetDeliveryMetrics(r.Context())
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: metrics})
}

func (h *BillingHandler) AdminListDeliveries(w http.ResponseWriter, r *http.Request) {
	items, err := h.repo.ListOutboxDeliveries(r.Context(), r.URL.Query().Get("channel"), r.URL.Query().Get("status"), intQuery(r.URL.Query().Get("limit")))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *BillingHandler) AdminRetryDelivery(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/billing/notifications/deliveries/")
	if err := h.repo.RetryOutboxDelivery(r.Context(), id, userIDFromContext(r.Context())); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "delivery not found or not eligible for retry")
			return
		}
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "delivery retry queued"})
}

func billingError(w http.ResponseWriter, e error) {
	switch {
	case errors.Is(e, postgres.ErrBillingForbidden):
		respondWithError(w, 403, "billing permission denied")
	case errors.Is(e, postgres.ErrPhoneVerificationNeeded):
		respondWithErrorRaw(w, 422, "verify your phone before claiming ownership")
	case errors.Is(e, postgres.ErrBillingProtected):
		respondWithErrorRaw(w, 409, e.Error())
	case errors.Is(e, postgres.ErrBillingConflict):
		respondWithError(w, 409, "billing state conflict")
	case errors.Is(e, postgres.ErrBillingRateLimited):
		respondWithErrorRaw(w, 429, "too many ownership claims; try again later")
	case errors.Is(e, sql.ErrNoRows):
		respondWithError(w, 404, "billing record not found")
	default:
		if strings.Contains(e.Error(), "required") || strings.Contains(e.Error(), "invalid") || strings.Contains(e.Error(), "configured") {
			respondWithErrorRaw(w, 422, e.Error())
		} else {
			respondWithInternalError(w, e)
		}
	}
}
func ispBillingRole(v string) bool { return v == "isp" || v == "both" || v == "admin" }
func priceEnv(v string) string {
	switch v {
	case "30d":
		return "BILLING_PROTECTION_PRICE_30D_MINOR"
	case "3mo":
		return "BILLING_PROTECTION_PRICE_3MO_MINOR"
	case "6mo":
		return "BILLING_PROTECTION_PRICE_6MO_MINOR"
	case "1yr":
		return "BILLING_PROTECTION_PRICE_1YR_MINOR"
	}
	return "BILLING_PROTECTION_PRICE_INVALID"
}
