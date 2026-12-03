package handlers

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	dto "ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/internal/repository"
	"ispilolite/internal/repository/postgres"
	"ispilolite/internal/utils"
	"ispilolite/internal/validation"
)

type ShowcaseHandler struct {
	repo     repository.ShowcaseRepository
	userRepo repository.UserRepository
}

func NewShowcaseHandler() (*ShowcaseHandler, error) {
	repo, err := postgres.NewShowcaseRepository()
	if err != nil {
		return nil, err
	}
	userRepo, err := postgres.NewUserRepo()
	if err != nil {
		return nil, err
	}
	return &ShowcaseHandler{repo: repo, userRepo: userRepo}, nil
}

// GetUserPosts handles GET /api/v1/posts/user/:id
func (h *ShowcaseHandler) GetUserPosts(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/posts/user/")
	id = strings.TrimSuffix(id, "/")
	if id == "" {
		id = r.URL.Query().Get("user_id")
	}
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "user_id is required")
		return
	}

	callerID := userIDFromContext(r.Context())
	posts, err := h.repo.GetPostsByUser(id, callerID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to load posts")
		return
	}
	if posts == nil {
		posts = []*models.ProviderPost{}
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Data:    map[string]interface{}{"posts": posts},
	})
}

// CreatePost handles POST /api/v1/posts
func (h *ShowcaseHandler) CreatePost(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req struct {
		Title       string   `json:"title"`
		Description string   `json:"description"`
		MediaURLs   []string `json:"media_urls"`
		ServiceType string   `json:"service_type"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	desc := strings.TrimSpace(req.Description)
	if desc == "" && len(req.MediaURLs) == 0 {
		respondWithError(w, http.StatusBadRequest, "description or at least one picture is required")
		return
	}

	// Max 500 words description limit
	words := strings.Fields(desc)
	if len(words) > 500 {
		respondWithError(w, http.StatusBadRequest, "description cannot exceed 500 words")
		return
	}

	// 3 images maximum allowed
	if len(req.MediaURLs) > 3 {
		respondWithError(w, http.StatusBadRequest, "a maximum of 3 pictures is allowed per post")
		return
	}

	validatedURLs, err := validation.MediaURLs(req.MediaURLs, 3)
	if err != nil {
		respondWithError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Limit check: 10 posts max, or 30 if promotional
	isPromo, _ := h.repo.IsUserPromotional(userID)
	maxPosts := 10
	if isPromo {
		maxPosts = 30
	}

	currentCount, err := h.repo.CountUserPosts(userID)
	if err == nil && currentCount >= maxPosts {
		msg := fmt.Sprintf("Maximum limit of %d posts reached for your account.", maxPosts)
		if !isPromo {
			msg += " Upgrade with a promotion to unlock up to 30 posts."
		}
		respondWithError(w, http.StatusBadRequest, msg)
		return
	}

	user, _ := h.userRepo.GetUserByID(userID)
	role := "isp"
	name := "Provider"
	avatar := ""
	if user != nil {
		role = user.Role
		if user.DisplayName != "" {
			name = user.DisplayName
		} else if user.Name != "" {
			name = user.Name
		}
		avatar = user.AvatarURL
	}

	now := time.Now().UTC()
	post := &models.ProviderPost{
		ID:           utils.GenerateID(),
		UserID:       userID,
		AuthorRole:   role,
		AuthorName:   name,
		AuthorAvatar: avatar,
		Title:        strings.TrimSpace(req.Title),
		Description:  desc,
		MediaURLs:    validatedURLs,
		Status:       "published",
		CreatedAt:    now,
		UpdatedAt:    now,
		LikeCount:    0,
		CommentCount: 0,
		HasLiked:     false,
		Comments:     []models.PostComment{},
	}

	if err := h.repo.CreatePost(post); err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to create post")
		return
	}

	respondWithJSON(w, http.StatusCreated, dto.APIResponse{
		Success: true,
		Data:    post,
	})
}

// DeletePost handles DELETE /api/v1/posts/:id
func (h *ShowcaseHandler) DeletePost(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := pathParam(r.URL.Path, "/api/v1/posts/")
	id = strings.TrimSuffix(id, "/")
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "post id is required")
		return
	}

	if err := h.repo.DeletePost(id, userID); err != nil {
		respondWithError(w, http.StatusNotFound, "post not found or unauthorized")
		return
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Message: "post deleted successfully",
	})
}

// ToggleLike handles POST /api/v1/posts/:id/like
func (h *ShowcaseHandler) ToggleLike(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := pathParam(r.URL.Path, "/api/v1/posts/")
	id = strings.TrimSuffix(id, "/like")
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "post id is required")
		return
	}

	liked, count, err := h.repo.ToggleLike(id, userID)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to toggle like")
		return
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Data: map[string]interface{}{
			"liked":      liked,
			"like_count": count,
		},
	})
}

// GetComments handles GET /api/v1/posts/:id/comments
func (h *ShowcaseHandler) GetComments(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/posts/")
	id = strings.TrimSuffix(id, "/comments")
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "post id is required")
		return
	}

	comments, err := h.repo.GetComments(id)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to load comments")
		return
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Data:    map[string]interface{}{"comments": comments},
	})
}

// AddComment handles POST /api/v1/posts/:id/comments
func (h *ShowcaseHandler) AddComment(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := pathParam(r.URL.Path, "/api/v1/posts/")
	id = strings.TrimSuffix(id, "/comments")
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "post id is required")
		return
	}

	var req struct {
		Content string `json:"content"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		respondWithError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		respondWithError(w, http.StatusBadRequest, "comment content cannot be empty")
		return
	}
	if len(content) > 1000 {
		respondWithError(w, http.StatusBadRequest, "comment content cannot exceed 1000 characters")
		return
	}

	user, _ := h.userRepo.GetUserByID(userID)
	name := "User"
	avatar := ""
	if user != nil {
		if user.DisplayName != "" {
			name = user.DisplayName
		} else if user.Name != "" {
			name = user.Name
		}
		avatar = user.AvatarURL
	}

	now := time.Now().UTC()
	comment := &models.PostComment{
		ID:           utils.GenerateID(),
		PostID:       id,
		UserID:       userID,
		AuthorName:   name,
		AuthorAvatar: avatar,
		Content:      content,
		CreatedAt:    now,
		UpdatedAt:    now,
	}

	if err := h.repo.AddComment(comment); err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to add comment")
		return
	}

	respondWithJSON(w, http.StatusCreated, dto.APIResponse{
		Success: true,
		Data:    comment,
	})
}

// DeleteComment handles DELETE /api/v1/posts/comments/:id
func (h *ShowcaseHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	userID := userIDFromContext(r.Context())
	if userID == "" {
		respondWithError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := pathParam(r.URL.Path, "/api/v1/posts/comments/")
	id = strings.TrimSuffix(id, "/")
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "comment id is required")
		return
	}

	if err := h.repo.DeleteComment(id, userID); err != nil {
		respondWithError(w, http.StatusNotFound, "comment not found or unauthorized")
		return
	}

	respondWithJSON(w, http.StatusOK, dto.APIResponse{
		Success: true,
		Message: "comment deleted successfully",
	})
}
