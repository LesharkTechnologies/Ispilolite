package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	dto "ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/internal/monitoring"
	"ispilolite/internal/repository/postgres"
	redisrepo "ispilolite/internal/repository/redis"
	"ispilolite/internal/services/jobrequest"
	"ispilolite/internal/services/review"
	techsvc "ispilolite/internal/services/technician"
	"ispilolite/internal/services/user"
	"ispilolite/internal/utils"
	"ispilolite/pkg/database"
)

// TechnicianHandler handles technician-related requests.
type TechnicianHandler struct {
	userService       *user.UserService
	reviewService     *review.ReviewService
	jobRequestService *jobrequest.Service
	portfolioService  *techsvc.Service
}

// NewTechnicianHandler creates a new TechnicianHandler.
func NewTechnicianHandler() (*TechnicianHandler, error) {
	userRepo, err := postgres.NewUserRepo()
	if err != nil {
		return nil, err
	}
	reviewRepo, err := postgres.NewReviewRepo()
	if err != nil {
		return nil, err
	}
	jobRepo, err := postgres.NewJobRequestRepo()
	if err != nil {
		return nil, err
	}
	techRepo, err := postgres.NewTechnicianRepository()
	if err != nil {
		return nil, err
	}
	redisClient, err := database.MustRedis()
	if err != nil {
		return nil, err
	}
	return &TechnicianHandler{
		userService:       user.NewUserService(userRepo),
		reviewService:     review.NewReviewService(reviewRepo),
		jobRequestService: jobrequest.NewService(redisrepo.NewCachedJobRepository(jobRepo, redisClient)),
		portfolioService:  techsvc.NewService(techRepo),
	}, nil
}

// GetProfile returns the technician's profile.
func (h *TechnicianHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	technicianID := userIDFromContext(r.Context())
	user, err := h.userService.GetUserByID(technicianID)
	if err != nil {
		respondWithError(w, http.StatusNotFound, "User not found")
		return
	}

	coverage := []string{}
	if user.County != "" {
		coverage = append(coverage, user.County)
	}

	data := map[string]any{
		"id":                   user.ID,
		"user_id":              user.ID,
		"name":                 user.Name,
		"username":             user.Username,
		"display_name":         user.EffectiveDisplayName(),
		"phone":                user.Phone,
		"customer_care_number": user.Phone,
		"email":                user.Email,
		"role":                 user.Role,
		"avatar_url":           user.AvatarURL,
		"county":               user.County,
		"town":                 user.Town,
		"sub_county":           user.Town,
		"is_verified":          user.IsVerified,
		"rating":               user.Rating,
		"total_ratings":        user.TotalRatings,
		"review_count":         user.TotalRatings,
		"credit_balance":       user.CreditBalance,
		"status":               user.Status,
		"locale":               user.Locale,
		"identity_status":      user.IdentityStatus,
		"verified_name":        user.VerifiedName,
		"coverage_areas":       coverage,
		"working_counties":     coverage,
		"bio":                  "",
		"description":          "",
	}

	if h.portfolioService != nil {
		if p, err := h.portfolioService.GetProfile(technicianID); err == nil && p != nil {
			if p.Bio != "" {
				data["bio"] = p.Bio
				data["description"] = p.Bio
			}
			if p.PricePerHour > 0 {
				data["price_per_hour"] = p.PricePerHour
			}
			if p.ExperienceYears > 0 {
				data["experience_years"] = p.ExperienceYears
			}
			data["is_available"] = p.IsAvailable
			if p.County != "" && user.County == "" {
				data["county"] = p.County
			}
			if p.Town != "" && user.Town == "" {
				data["town"] = p.Town
				data["sub_county"] = p.Town
			}
		}
		if skills, err := h.portfolioService.GetSkills(technicianID); err == nil && len(skills) > 0 {
			data["skills"] = skills
		}
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: data})
}

// GetJobs returns a list of the technician's jobs.
func (h *TechnicianHandler) GetJobs(w http.ResponseWriter, r *http.Request) {
	technicianID := userIDFromContext(r.Context())
	jobs, err := h.jobRequestService.ListForTechnician(technicianID, strings.TrimSpace(r.URL.Query().Get("status")))
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to get job requests")
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: map[string]any{"requests": jobs}})
}

func (h *TechnicianHandler) GetPublicProfile(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/technicians/")
	id = strings.TrimSuffix(id, "/profile")
	profile, err := h.portfolioService.GetProfile(id)
	if err != nil {
		respondWithError(w, 404, "technician profile not found")
		return
	}
	posts, _ := h.portfolioService.Portfolio(id)
	companies, _ := h.portfolioService.CompanyLinks(id)
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: map[string]interface{}{"profile": profile, "posts": posts, "works_with": companies}})
}
func (h *TechnicianHandler) GetMySkills(w http.ResponseWriter, r *http.Request) {
	skills, err := h.portfolioService.GetSkills(userIDFromContext(r.Context()))
	if err != nil {
		respondWithError(w, 500, "failed to list skills")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: map[string]interface{}{"skills": skills}})
}

func (h *TechnicianHandler) AddSkill(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Skill string `json:"skill"`
	}
	if decodeJSON(w, r, &input) != nil || strings.TrimSpace(input.Skill) == "" {
		respondWithError(w, 400, "skill is required")
		return
	}
	if err := h.portfolioService.AddSkill(userIDFromContext(r.Context()), strings.TrimSpace(input.Skill)); err != nil {
		respondWithError(w, 400, "failed to add skill")
		return
	}
	skills, _ := h.portfolioService.GetSkills(userIDFromContext(r.Context()))
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Data: map[string]interface{}{"skills": skills}})
}

func (h *TechnicianHandler) RemoveSkill(w http.ResponseWriter, r *http.Request) {
	skill := strings.TrimSpace(r.URL.Query().Get("skill"))
	if skill == "" {
		skill = pathParam(r.URL.Path, "/api/v1/my/skills/")
	}
	if skill == "" {
		var input struct {
			Skill string `json:"skill"`
		}
		if decodeJSON(w, r, &input) != nil || strings.TrimSpace(input.Skill) == "" {
			respondWithError(w, 400, "skill is required")
			return
		}
		skill = strings.TrimSpace(input.Skill)
	}
	if err := h.portfolioService.RemoveSkill(userIDFromContext(r.Context()), skill); err != nil {
		respondWithError(w, 404, "skill not found")
		return
	}
	skills, _ := h.portfolioService.GetSkills(userIDFromContext(r.Context()))
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: map[string]interface{}{"skills": skills}})
}

func (h *TechnicianHandler) UpdatePortfolioProfile(w http.ResponseWriter, r *http.Request) {
	var req dto.TechnicianProfileRequest
	if decodeJSON(w, r, &req) != nil {
		respondWithError(w, 400, "invalid profile")
		return
	}
	p := &models.TechnicianProfile{Bio: req.Bio, ExperienceYears: req.ExperienceYears, PricePerHour: req.PricePerHour, IsAvailable: req.IsAvailable, County: req.County, Town: req.Town, Village: req.Village, Skills: req.Skills}
	if err := h.portfolioService.UpsertProfile(userIDFromContext(r.Context()), p); err != nil {
		respondWithError(w, 400, err.Error())
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: p})
}
func (h *TechnicianHandler) CreatePortfolioPost(w http.ResponseWriter, r *http.Request) {
	var req dto.TechnicianPostRequest
	if decodeJSON(w, r, &req) != nil {
		respondWithError(w, 400, "invalid post")
		return
	}
	p, err := h.portfolioService.CreatePost(userIDFromContext(r.Context()), &models.TechnicianPost{Title: req.Title, Description: req.Description, ServiceType: req.ServiceType, MediaURLs: req.MediaURLs, Status: req.Status})
	if err != nil {
		respondWithError(w, 400, err.Error())
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Data: p})
}
func (h *TechnicianHandler) UpdatePortfolioPost(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/my/portfolio/posts/")
	var req dto.TechnicianPostRequest
	if id == "" || decodeJSON(w, r, &req) != nil {
		respondWithError(w, 400, "invalid post")
		return
	}
	p, err := h.portfolioService.UpdatePost(id, userIDFromContext(r.Context()), &models.TechnicianPost{Title: req.Title, Description: req.Description, ServiceType: req.ServiceType, MediaURLs: req.MediaURLs, Status: req.Status})
	if err != nil {
		respondWithError(w, 404, "post not found")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: p})
}
func (h *TechnicianHandler) DeletePortfolioPost(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/my/portfolio/posts/")
	if id == "" {
		respondWithError(w, 400, "post id is required")
		return
	}
	if err := h.portfolioService.DeletePost(id, userIDFromContext(r.Context())); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, 404, "portfolio post not found")
			return
		}
		respondWithError(w, 500, "failed to delete post")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Message: "portfolio post deleted"})
}
func (h *TechnicianHandler) GetMyPortfolioPosts(w http.ResponseWriter, r *http.Request) {
	items, err := h.portfolioService.MyPosts(userIDFromContext(r.Context()))
	if err != nil {
		respondWithError(w, 500, "failed to list posts")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: items})
}

func (h *TechnicianHandler) GetAvailableJobs(w http.ResponseWriter, r *http.Request) {
	jobs, err := h.jobRequestService.ListAvailable(r.URL.Query().Get("county"), r.URL.Query().Get("town"), r.URL.Query().Get("service_type"))
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to get available jobs")
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: jobs})
}

func (h *TechnicianHandler) ApplyToJob(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/jobs/")
	id = strings.TrimSuffix(id, "/apply")
	var req dto.JobApplicationRequest
	if id == "" || decodeJSON(w, r, &req) != nil {
		respondWithError(w, http.StatusBadRequest, "invalid application")
		return
	}
	role, _ := r.Context().Value("userRole").(string)
	if err := h.jobRequestService.Apply(userIDFromContext(r.Context()), role, id, req.Message, req.ProposedPrice); err != nil {
		respondWithError(w, http.StatusConflict, "job is unavailable")
		return
	}
	monitoring.Record(r, monitoring.EventJobApplication, "job", id,
		map[string]interface{}{"proposed_price": req.ProposedPrice})
	recordAudit(r, "job.apply", "REQUEST", "job", id, "Technician applied to job "+id, true, map[string]interface{}{"job_id": id, "proposed_price": req.ProposedPrice})
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Message: "application submitted"})
}

// UpdateJobStatus updates the status of a job.
func (h *TechnicianHandler) UpdateJobStatus(w http.ResponseWriter, r *http.Request) {
	requestID := pathParam(r.URL.Path, "/api/v1/jobs/")
	var request dto.JobRequestStatusRequest
	if requestID == "" || decodeJSON(w, r, &request) != nil {
		respondWithError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	job, err := h.jobRequestService.RespondWithWarranty(userIDFromContext(r.Context()), requestID, strings.ToLower(strings.TrimSpace(request.Status)), request.WarrantyDays)
	if err != nil {
		h.respondJobRequestError(w, err)
		return
	}
	recordAudit(r, "job.status_update", "UPDATE", "job", requestID, "Job status updated to "+request.Status, true, map[string]interface{}{"job_id": requestID, "status": request.Status, "warranty_days": request.WarrantyDays})
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: job})
}

func (h *TechnicianHandler) CreateJobRequest(w http.ResponseWriter, r *http.Request) {
	technicianID := pathParam(r.URL.Path, "/api/v1/technicians/")
	if technicianID == userIDFromContext(r.Context()) {
		respondWithError(w, http.StatusBadRequest, "you cannot request work from your own account")
		return
	}
	var request dto.JobRequestRequest
	if technicianID == "" || decodeJSON(w, r, &request) != nil || request.Budget < 0 {
		respondWithError(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	var preferredDate *time.Time
	if request.PreferredDate != "" {
		parsed, err := time.Parse(time.RFC3339, request.PreferredDate)
		if err != nil {
			respondWithError(w, http.StatusBadRequest, "preferred_date must be RFC3339")
			return
		}
		preferredDate = &parsed
	}
	requesterRole, _ := r.Context().Value("userRole").(string)
	job, err := h.jobRequestService.Create(userIDFromContext(r.Context()), &models.JobRequest{RequesterRole: requesterRole, RequestType: "technician_service", Mode: "direct", TechnicianID: technicianID, ServiceType: request.ServiceType, Description: request.Description, PhotoURLs: request.PhotoURLs, Town: request.Town, County: request.County, Budget: request.Budget, PreferredDate: preferredDate})
	if err != nil {
		h.respondJobRequestError(w, err)
		return
	}
	recordAudit(r, "job.request", "REQUEST", "job", job.ID, "Customer requested technician direct service", true, map[string]interface{}{"technician_id": technicianID, "job_id": job.ID})
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: job})
}

func (h *TechnicianHandler) respondJobRequestError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, jobrequest.ErrNotFound):
		respondWithError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, jobrequest.ErrForbidden):
		respondWithError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, jobrequest.ErrInvalidRequest), errors.Is(err, jobrequest.ErrInvalidStatus):
		respondWithError(w, http.StatusBadRequest, err.Error())
	default:
		respondWithError(w, http.StatusInternalServerError, "job request operation failed")
	}
}

// GetTechnicianReviews returns public reviews for a single technician.
func (h *TechnicianHandler) GetTechnicianReviews(w http.ResponseWriter, r *http.Request) {
	technicianID := pathParam(r.URL.Path, "/api/v1/technicians/")
	if technicianID == "" {
		respondWithError(w, http.StatusBadRequest, "technician_id is required")
		return
	}

	reviews, err := h.reviewService.GetReviewsByTarget(technicianID, "technician")
	if err != nil {
		respondWithError(w, http.StatusNotFound, "technician not found")
		return
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Data: map[string]any{
			"reviews": reviews,
		},
	})
}

// CreateTechnicianReview stores a new technician review.
func (h *TechnicianHandler) CreateTechnicianReview(w http.ResponseWriter, r *http.Request) {
	technicianID := pathParam(r.URL.Path, "/api/v1/technicians/")
	if technicianID == "" {
		respondWithError(w, http.StatusBadRequest, "technician_id is required")
		return
	}

	var req struct {
		Rating       int      `json:"rating"`
		Comment      string   `json:"comment"`
		CompanyID    string   `json:"company_id,omitempty"`
		EngagementID string   `json:"engagement_id,omitempty"`
		JobRequestID string   `json:"job_request_id,omitempty"`
		PhotoURLs    []string `json:"photo_urls,omitempty"`
	}

	if err := decodeJSON(w, r, &req); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid request payload")
		return
	}

	if req.Rating < 1 || req.Rating > 5 {
		respondWithError(w, http.StatusBadRequest, "rating must be between 1 and 5")
		return
	}

	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "authentication required")
		return
	}

	review := &models.Review{
		ID:           utils.GenerateID(),
		TargetID:     technicianID,
		TargetType:   "technician",
		UserID:       userID,
		CompanyID:    req.CompanyID,
		EngagementID: req.EngagementID,
		JobRequestID: req.JobRequestID,
		PhotoURLs:    req.PhotoURLs,
		Rating:       req.Rating,
		Comment:      req.Comment,
		CreatedAt:    time.Now().UTC(),
	}

	if err := h.reviewService.CreateReview(review); err != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		return
	}

	respondWithJSON(w, http.StatusCreated, dto.APIResponse{
		Success: true,
		Message: "review created successfully",
		Data: map[string]any{
			"review_id": review.ID,
		},
	})
}

func (h *TechnicianHandler) ReportReview(w http.ResponseWriter, r *http.Request) {
	reviewID := pathParam(r.URL.Path, "/api/v1/reviews/")
	reviewID = strings.TrimSuffix(reviewID, "/report")
	var req struct {
		Reason string `json:"reason"`
	}
	if reviewID == "" || decodeJSON(w, r, &req) != nil {
		respondWithError(w, 400, "invalid report")
		return
	}
	if err := h.reviewService.Report(reviewID, userIDFromContext(r.Context()), req.Reason); err != nil {
		respondWithError(w, 400, err.Error())
		return
	}
	respondWithJSON(w, 201, dto.APIResponse{Success: true, Message: "review reported"})
}

func (h *TechnicianHandler) DeleteReview(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/reviews/")
	if id == "" {
		id = pathParam(r.URL.Path, "/api/v1/admin/reviews/")
	}
	if id == "" {
		respondWithError(w, 400, "review id is required")
		return
	}
	userID := userIDFromContext(r.Context())
	if userRoleFromContext(r.Context()) == "admin" {
		userID = "" // Admin can delete any review
	}
	if err := h.reviewService.DeleteReview(id, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, 404, "review not found")
			return
		}
		respondWithError(w, 500, "failed to delete review")
		return
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Message: "review deleted"})
}
