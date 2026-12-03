package handlers

import (
	"context"
	"database/sql"
	"strings"

	"ispilolite/internal/models"
)

// jobContactView is the privacy-safe contact payload returned with a job. The
// server decides whether a full number is released; clients must never be
// trusted to mask a number they received in full.
type jobContactView struct {
	RequesterName            string `json:"requester_name,omitempty"`
	RequesterRole            string `json:"requester_role,omitempty"`
	RequesterPhoneMasked     string `json:"requester_phone_masked,omitempty"`
	RequesterPhone           string `json:"requester_phone,omitempty"`
	RequesterContactReleased bool   `json:"requester_contact_released"`
	RequesterContactPolicy   string `json:"requester_contact_policy,omitempty"`

	InstallerName            string `json:"installer_name,omitempty"`
	InstallerRole            string `json:"installer_role,omitempty"`
	InstallerPhoneMasked     string `json:"installer_phone_masked,omitempty"`
	InstallerPhone           string `json:"installer_phone,omitempty"`
	InstallerContactReleased bool   `json:"installer_contact_released"`
	InstallerContactPolicy   string `json:"installer_contact_policy,omitempty"`
}

// buildJobContact resolves the requester and, for the requester's own view,
// the assigned installer. Provider-facing views get the requester's number
// only after the provider has accepted or been assigned the work.
func buildJobContact(ctx context.Context, db *sql.DB, job *models.JobRequest, viewerID string) jobContactView {
	var view jobContactView
	if job == nil {
		return view
	}

	view.RequesterName, view.RequesterPhone, view.RequesterRole = lookupContactPhone(ctx, db, job.CustomerID)
	requesterPhone := view.RequesterPhone
	view.RequesterPhoneMasked = maskContactPhone(requesterPhone)
	view.RequesterPhone = ""

	viewerIsRequester := strings.TrimSpace(viewerID) != "" && viewerID == job.CustomerID
	viewerIsProvider := jobProviderForViewer(ctx, db, job, viewerID)
	hasAcceptedQuotation := jobQuotationAccepted(ctx, db, job.ID, viewerID)
	view.RequesterContactReleased = requesterContactReleased(job.Status, viewerIsRequester, viewerIsProvider) || (viewerIsProvider && hasAcceptedQuotation)
	if view.RequesterContactReleased {
		view.RequesterPhone = requesterPhone
		view.RequesterContactPolicy = "released"
	} else {
		view.RequesterContactPolicy = "masked_until_accept"
	}

	// Only the requester sees installer/technician contact details. The number
	// becomes available when work starts so the customer can reach the person
	// who is actually on site.
	if !viewerIsRequester {
		return view
	}

	installerID, installerRole := installerIdentity(job)
	if installerID == "" {
		return view
	}
	installerName, installerPhone, installerActualRole := lookupContactPhone(ctx, db, installerID)
	view.InstallerName = installerName
	if installerActualRole != "" {
		installerRole = installerActualRole
	}
	view.InstallerRole = installerRole
	view.InstallerPhoneMasked = maskContactPhone(installerPhone)
	view.InstallerContactReleased = installerContactReleased(job.Status)
	if view.InstallerContactReleased {
		view.InstallerPhone = installerPhone
		view.InstallerContactPolicy = "released"
	} else {
		view.InstallerContactPolicy = "masked_until_work_starts"
	}
	return view
}

func (v jobContactView) asMap() map[string]any {
	return map[string]any{
		"requester_name":             v.RequesterName,
		"requester_role":             v.RequesterRole,
		"requester_phone_masked":     v.RequesterPhoneMasked,
		"requester_phone":            v.RequesterPhone,
		"requester_contact_released": v.RequesterContactReleased,
		"requester_contact_policy":   v.RequesterContactPolicy,
		"contact_released":           v.RequesterContactReleased,
		"installer_name":             v.InstallerName,
		"installer_role":             v.InstallerRole,
		"installer_phone_masked":     v.InstallerPhoneMasked,
		"installer_phone":            v.InstallerPhone,
		"installer_contact_released": v.InstallerContactReleased,
		"installer_contact_policy":   v.InstallerContactPolicy,
	}
}

// requesterContactReleased is intentionally deny-by-default: only the
// requester or a provider that has accepted the work gets the full number.
func requesterContactReleased(status string, viewerIsRequester, viewerIsProvider bool) bool {
	if viewerIsRequester {
		return true
	}
	if !viewerIsProvider {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "accepted", "scheduled", "in_progress", "completed":
		return true
	default:
		return false
	}
}

// installerContactReleased gives the customer the installer's number when
// work starts. Before that the same number is shown masked.
func installerContactReleased(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "in_progress", "completed":
		return true
	default:
		return false
	}
}

func installerIdentity(job *models.JobRequest) (string, string) {
	if id := strings.TrimSpace(job.AssignedTechnicianID); id != "" {
		return id, "technician"
	}
	if job.Mode == "direct" {
		if id := strings.TrimSpace(job.TechnicianID); id != "" {
			return id, "technician"
		}
	}
	if id := strings.TrimSpace(job.AssignedISPID); id != "" {
		return id, "isp"
	}
	if job.Mode == "direct" {
		if id := strings.TrimSpace(job.TargetISPID); id != "" {
			return id, "isp"
		}
	}
	return "", ""
}

func jobProviderForViewer(ctx context.Context, db *sql.DB, job *models.JobRequest, viewerID string) bool {
	viewerID = strings.TrimSpace(viewerID)
	if viewerID == "" || job == nil {
		return false
	}
	if viewerID == job.AssignedISPID || viewerID == job.AssignedTechnicianID {
		return true
	}
	targetTech := ""
	if job.Mode == "direct" {
		if viewerID == job.TargetISPID || viewerID == job.TechnicianID {
			return true
		}
		targetTech = job.TechnicianID
	}
	if db == nil {
		return false
	}
	var linked bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM technicians t
			WHERE t.user_id=$1
			  AND (
				(NULLIF($2,'')::uuid IS NOT NULL AND t.id=NULLIF($2,'')::uuid)
				OR (NULLIF($3,'')::uuid IS NOT NULL AND t.id=NULLIF($3,'')::uuid)
			  )
		)`, viewerID, job.AssignedTechnicianID, targetTech).Scan(&linked)
	return err == nil && linked
}

func lookupContactPhone(ctx context.Context, db *sql.DB, userID string) (name, phone, role string) {
	userID = strings.TrimSpace(userID)
	if userID == "" || db == nil {
		return "", "", ""
	}
	// A job may store a technician-profile ID instead of the linked user ID.
	err := db.QueryRowContext(ctx, `
		SELECT COALESCE(u.name,''), COALESCE(u.phone,''), COALESCE(u.role,'')
		FROM users u
		WHERE u.id=NULLIF($1,'')::uuid
		   OR EXISTS (
			SELECT 1 FROM technicians t
			WHERE t.user_id=u.id AND t.id=NULLIF($1,'')::uuid
		   )
		LIMIT 1`, userID).Scan(&name, &phone, &role)
	if err != nil {
		if err == sql.ErrNoRows {
			return "", "", ""
		}
		return "", "", ""
	}
	return strings.TrimSpace(name), strings.TrimSpace(phone), strings.TrimSpace(role)
}

func jobQuotationAccepted(ctx context.Context, db *sql.DB, requestID, providerID string) bool {
	if db == nil || strings.TrimSpace(requestID) == "" || strings.TrimSpace(providerID) == "" {
		return false
	}
	var accepted bool
	err := db.QueryRowContext(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM quotations q
			WHERE (q.request_id = $1 OR q.id = $1)
			  AND q.issuer_id = $2
			  AND UPPER(q.status) = 'ACCEPTED'
		)`, requestID, providerID).Scan(&accepted)
	return err == nil && accepted
}

// maskContactPhone keeps the country prefix and the last two digits, e.g.
// +254 7•• ••• 78. It never returns the full number.
func maskContactPhone(phone string) string {
	value := strings.TrimSpace(phone)
	if value == "" {
		return ""
	}
	if len(value) <= 6 {
		return "••••"
	}
	return value[:4] + " ••• •• " + value[len(value)-2:]
}
