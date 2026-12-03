package handlers

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	dto "ispilolite/api/dto"
	"ispilolite/internal/models"
	"ispilolite/internal/repository/postgres"
)

type contentStore interface {
	ListContentPages(ctx context.Context, includeUnpublished, showInAppOnly bool) ([]*models.ContentPage, error)
	GetContentPage(ctx context.Context, slug string, includeUnpublished bool) (*models.ContentPage, error)
	GetContentPageByID(ctx context.Context, id string) (*models.ContentPage, error)
	CreateContentPage(ctx context.Context, item *models.ContentPage, actor string) error
	UpdateContentPage(ctx context.Context, id string, item *models.ContentPage, actor string) error
	DeleteContentPage(ctx context.Context, id string) error

	ListAppReleases(ctx context.Context, platform string) ([]*models.AppRelease, error)
	ListPublishedAppReleases(ctx context.Context, platform string, limit int) ([]*models.AppRelease, error)
	LatestAppRelease(ctx context.Context, platform string) (*models.AppRelease, error)
	GetAppRelease(ctx context.Context, id string) (*models.AppRelease, error)
	CreateAppRelease(ctx context.Context, item *models.AppRelease, actor string, publish bool) (*models.AppRelease, error)
	UpdateAppRelease(ctx context.Context, id, description string, forceUpdate bool) (*models.AppRelease, error)
	PublishAppRelease(ctx context.Context, id string) (*models.AppRelease, error)
	ArchiveAppRelease(ctx context.Context, id string) error
}

// AppContentHandler serves DB-backed legal/help pages and the published app
// release registry. Public methods are safe for signed-out clients.
type AppContentHandler struct {
	store contentStore
	media *MediaHandler
}

func NewAppContentHandler() (*AppContentHandler, error) {
	repo, err := postgres.NewContentRepository()
	if err != nil {
		return nil, err
	}
	return &AppContentHandler{store: repo, media: NewMediaHandler()}, nil
}

func newAppContentHandler(store contentStore) *AppContentHandler {
	return &AppContentHandler{store: store, media: NewMediaHandler()}
}

func (h *AppContentHandler) ListPages(w http.ResponseWriter, r *http.Request) {
	items, err := h.store.ListContentPages(r.Context(), false, true)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *AppContentHandler) GetPage(w http.ResponseWriter, r *http.Request) {
	slug := pathParam(r.URL.Path, "/api/v1/content/pages/")
	if slug == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "page slug is required")
		return
	}
	item, err := h.store.GetContentPage(r.Context(), slug, false)
	if errors.Is(err, sql.ErrNoRows) {
		respondWithErrorRaw(w, http.StatusNotFound, "content page not found")
		return
	}
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: item})
}

func (h *AppContentHandler) ListReleases(w http.ResponseWriter, r *http.Request) {
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if platform == "" {
		platform = "android"
	}
	items, err := h.store.ListPublishedAppReleases(r.Context(), platform, intQuery(r.URL.Query().Get("limit")))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *AppContentHandler) LatestRelease(w http.ResponseWriter, r *http.Request) {
	platform := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("platform")))
	if platform == "" {
		platform = "android"
	}
	release, err := h.store.LatestAppRelease(r.Context(), platform)
	if errors.Is(err, sql.ErrNoRows) {
		local := intQuery(r.URL.Query().Get("version_code"))
		respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: models.AppReleaseStatus{Platform: platform, LocalVersionCode: int64(local)}})
		return
	}
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	local := int64(intQuery(r.URL.Query().Get("version_code")))
	status := models.AppReleaseStatus{Platform: platform, LocalVersionCode: local, Release: release}
	if local > 0 && release.VersionCode > local {
		status.UpdateAvailable = true
		status.UpdateRequired = release.ForceUpdate
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: status})
}

func (h *AppContentHandler) AdminListPages(w http.ResponseWriter, r *http.Request) {
	items, err := h.store.ListContentPages(r.Context(), true, false)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *AppContentHandler) AdminGetPage(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/content/pages/")
	if id == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "page id is required")
		return
	}
	item, err := h.store.GetContentPageByID(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		respondWithErrorRaw(w, http.StatusNotFound, "content page not found")
		return
	}
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: item})
}

func (h *AppContentHandler) AdminCreatePage(w http.ResponseWriter, r *http.Request) {
	var item models.ContentPage
	if decodeJSON(w, r, &item) != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, "invalid content page")
		return
	}
	if err := normalizeContentPage(&item); err != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.store.CreateContentPage(r.Context(), &item, userIDFromContext(r.Context())); err != nil {
		respondWithInternalError(w, err)
		return
	}
	created, err := h.store.GetContentPage(r.Context(), item.Slug, true)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "content.page.create", "CREATE", "content_page", created.ID, "Created content page "+created.Title, true, map[string]interface{}{"slug": created.Slug})
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: created})
}

func (h *AppContentHandler) AdminUpdatePage(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/content/pages/")
	if id == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "page id is required")
		return
	}
	var item models.ContentPage
	if decodeJSON(w, r, &item) != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, "invalid content page")
		return
	}
	if err := normalizeContentPage(&item); err != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := h.store.UpdateContentPage(r.Context(), id, &item, userIDFromContext(r.Context())); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithErrorRaw(w, http.StatusNotFound, "content page not found")
			return
		}
		respondWithInternalError(w, err)
		return
	}
	updated, err := h.store.GetContentPageByID(r.Context(), id)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "content.page.update", "UPDATE", "content_page", id, "Updated content page "+updated.Title, true, map[string]interface{}{"slug": updated.Slug})
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: updated})
}

func (h *AppContentHandler) AdminDeletePage(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/content/pages/")
	if id == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "page id is required")
		return
	}
	if err := h.store.DeleteContentPage(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithErrorRaw(w, http.StatusNotFound, "content page not found")
			return
		}
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "content.page.delete", "DELETE", "content_page", id, "Deleted content page", true, nil)
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true})
}

func (h *AppContentHandler) AdminListReleases(w http.ResponseWriter, r *http.Request) {
	items, err := h.store.ListAppReleases(r.Context(), r.URL.Query().Get("platform"))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *AppContentHandler) AdminCreateRelease(w http.ResponseWriter, r *http.Request) {
	maxBytes := appReleaseMaxBytes()
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes+(10<<20))
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			respondWithErrorRaw(w, http.StatusRequestEntityTooLarge, "release file is too large")
			return
		}
		respondWithErrorRaw(w, http.StatusBadRequest, "invalid release upload")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}

	platform := strings.ToLower(strings.TrimSpace(r.FormValue("platform")))
	if platform == "" {
		platform = "android"
	}
	versionName := strings.TrimSpace(r.FormValue("version_name"))
	versionCode, _ := strconv.ParseInt(strings.TrimSpace(r.FormValue("version_code")), 10, 64)
	description := strings.TrimSpace(r.FormValue("update_description"))
	forceUpdate := parseFormBool(r.FormValue("force_update"))
	publish := parseFormBool(r.FormValue("publish"))

	if !regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`).MatchString(versionName) {
		respondWithErrorRaw(w, http.StatusBadRequest, "version_name must be 1-40 characters (letters, numbers, dots, dashes)")
		return
	}
	if versionCode <= 0 || versionCode > 2_000_000_000 {
		respondWithErrorRaw(w, http.StatusBadRequest, "version_code must be a positive integer")
		return
	}
	if len(description) > 4000 {
		respondWithErrorRaw(w, http.StatusBadRequest, "update_description is too long")
		return
	}

	item := &models.AppRelease{Platform: platform, VersionName: versionName, VersionCode: versionCode, UpdateDescription: description, ForceUpdate: forceUpdate}
	file, header, fileErr := r.FormFile("file")
	if fileErr == nil {
		defer file.Close()
		if header.Size > maxBytes {
			respondWithErrorRaw(w, http.StatusRequestEntityTooLarge, "release file is too large")
			return
		}
		ext, contentType, err := appReleaseExtension(platform, header.Filename)
		if err != nil {
			respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
			return
		}
		if !h.media.configured() {
			respondWithErrorRaw(w, http.StatusServiceUnavailable, "R2 storage is not configured")
			return
		}
		key, err := h.media.appReleaseKey(platform, versionName, ext)
		if err != nil {
			respondWithInternalError(w, err)
			return
		}
		_, digest, err := h.media.uploadAppRelease(r.Context(), key, contentType, header.Size, file)
		if err != nil {
			recordAudit(r, "app_release.upload", "CREATE", "app_release", versionName, "R2 release upload failed: "+err.Error(), false, map[string]interface{}{"platform": platform, "version_name": versionName})
			respondWithErrorRaw(w, http.StatusBadGateway, "release upload to R2 failed")
			return
		}
		item.ObjectKey = key
		item.DownloadURL = h.media.publicURL(key)
		item.FileSizeBytes = header.Size
		item.SHA256 = digest
	} else {
		downloadURL, err := validReleaseDownloadURL(r.FormValue("download_url"))
		if err != nil {
			respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
			return
		}
		item.DownloadURL = downloadURL
	}

	created, err := h.store.CreateAppRelease(r.Context(), item, userIDFromContext(r.Context()), publish)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "app_release.create", "CREATE", "app_release", created.ID, fmt.Sprintf("Registered %s %s (%d)", created.Platform, created.VersionName, created.VersionCode), true, map[string]interface{}{"published": publish})
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: created})
}

func (h *AppContentHandler) AdminPublishRelease(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/app-releases/")
	if id == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "release id is required")
		return
	}
	item, err := h.store.PublishAppRelease(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		respondWithErrorRaw(w, http.StatusNotFound, "release not found")
		return
	}
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "app_release.publish", "UPDATE", "app_release", id, "Published "+item.VersionName, true, nil)
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: item})
}

func (h *AppContentHandler) AdminUpdateRelease(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/app-releases/")
	var input struct {
		UpdateDescription string `json:"update_description"`
		ForceUpdate       bool   `json:"force_update"`
	}
	if id == "" || decodeJSON(w, r, &input) != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, "invalid release update")
		return
	}
	description := strings.TrimSpace(input.UpdateDescription)
	if len(description) > 4000 {
		respondWithErrorRaw(w, http.StatusBadRequest, "update_description is too long")
		return
	}
	item, err := h.store.UpdateAppRelease(r.Context(), id, description, input.ForceUpdate)
	if errors.Is(err, sql.ErrNoRows) {
		respondWithErrorRaw(w, http.StatusNotFound, "release not found")
		return
	}
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "app_release.update", "UPDATE", "app_release", id, "Updated release metadata", true, map[string]interface{}{"force_update": input.ForceUpdate})
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: item})
}

func (h *AppContentHandler) AdminArchiveRelease(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/app-releases/")
	if id == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "release id is required")
		return
	}
	if err := h.store.ArchiveAppRelease(r.Context(), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithErrorRaw(w, http.StatusNotFound, "release not found")
			return
		}
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "app_release.archive", "UPDATE", "app_release", id, "Archived release", true, nil)
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true})
}

var contentSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func normalizeContentPage(item *models.ContentPage) error {
	item.Slug = strings.ToLower(strings.TrimSpace(item.Slug))
	item.Title = strings.TrimSpace(item.Title)
	item.Summary = strings.TrimSpace(item.Summary)
	item.Body = strings.TrimSpace(item.Body)
	item.Category = strings.ToLower(strings.TrimSpace(item.Category))
	if item.Category == "" {
		item.Category = "legal"
	}
	if !contentSlugPattern.MatchString(item.Slug) || len(item.Slug) > 80 {
		return fmt.Errorf("slug must use lowercase letters, numbers and single dashes")
	}
	if item.Title == "" || len(item.Title) > 120 {
		return fmt.Errorf("title is required and must be 120 characters or fewer")
	}
	if len(item.Summary) > 300 {
		return fmt.Errorf("summary must be 300 characters or fewer")
	}
	if item.Body == "" || len(item.Body) > 100000 {
		return fmt.Errorf("body is required and must be 100000 characters or fewer")
	}
	switch item.Category {
	case "about", "legal", "privacy", "security", "help":
	default:
		return fmt.Errorf("category must be about, legal, privacy, security or help")
	}
	if item.SortOrder < 0 || item.SortOrder > 10000 {
		return fmt.Errorf("sort_order is out of range")
	}
	return nil
}

func parseFormBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
