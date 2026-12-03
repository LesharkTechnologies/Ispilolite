package handlers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"ispilolite/internal/models"
)

type fakeContentStore struct {
	contentStore
	latest *models.AppRelease
	err    error
}

func (f *fakeContentStore) LatestAppRelease(context.Context, string) (*models.AppRelease, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.latest, nil
}

func TestLatestReleaseReportsUpdateForOlderClient(t *testing.T) {
	handler := newAppContentHandler(&fakeContentStore{
		latest: &models.AppRelease{
			Platform:    "android",
			VersionName: "0.2.0",
			VersionCode: 2,
			ForceUpdate: true,
		},
	})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/app/release?platform=android&version_code=1", nil)
	response := httptest.NewRecorder()
	handler.LatestRelease(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.Code)
	}
	var payload struct {
		Data models.AppReleaseStatus `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if !payload.Data.UpdateAvailable || !payload.Data.UpdateRequired {
		t.Fatalf("expected available and required update, got %+v", payload.Data)
	}
}

func TestLatestReleaseDoesNotOfferSameOrNewerBuild(t *testing.T) {
	handler := newAppContentHandler(&fakeContentStore{
		latest: &models.AppRelease{Platform: "android", VersionName: "0.2.0", VersionCode: 2},
	})
	for _, code := range []string{"2", "3"} {
		request := httptest.NewRequest(http.MethodGet, "/api/v1/app/release?platform=android&version_code="+code, nil)
		response := httptest.NewRecorder()
		handler.LatestRelease(response, request)
		var payload struct {
			Data models.AppReleaseStatus `json:"data"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Data.UpdateAvailable {
			t.Fatalf("client %s must not be offered an update", code)
		}
	}
}

func TestLatestReleaseWithoutPublishedBuild(t *testing.T) {
	handler := newAppContentHandler(&fakeContentStore{err: sql.ErrNoRows})
	request := httptest.NewRequest(http.MethodGet, "/api/v1/app/release?platform=android&version_code=1", nil)
	response := httptest.NewRecorder()
	handler.LatestRelease(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", response.Code)
	}
	var payload struct {
		Data models.AppReleaseStatus `json:"data"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Data.Release != nil || payload.Data.UpdateAvailable {
		t.Fatalf("expected no release, got %+v", payload.Data)
	}
}

func TestNormalizeContentPage(t *testing.T) {
	item := &models.ContentPage{Slug: " Refund-Policy ", Title: " Refund policy ", Body: "Body", Category: "LEGAL"}
	if err := normalizeContentPage(item); err != nil {
		t.Fatal(err)
	}
	if item.Slug != "refund-policy" || item.Category != "legal" || item.Title != "Refund policy" {
		t.Fatalf("page was not normalized: %+v", item)
	}
	invalid := []models.ContentPage{
		{Slug: "", Title: "Title", Body: "Body", Category: "legal"},
		{Slug: "bad slug", Title: "Title", Body: "Body", Category: "legal"},
		{Slug: "ok", Title: "", Body: "Body", Category: "legal"},
		{Slug: "ok", Title: "Title", Body: "", Category: "legal"},
		{Slug: "ok", Title: "Title", Body: "Body", Category: "other"},
	}
	for index, page := range invalid {
		if err := normalizeContentPage(&page); err == nil {
			t.Fatalf("invalid page %d was accepted", index)
		}
	}
}

func TestValidReleaseDownloadURL(t *testing.T) {
	if _, err := validReleaseDownloadURL("https://media.ispilo.co.ke/app-releases/android/app.apk"); err != nil {
		t.Fatalf("expected valid R2 URL: %v", err)
	}
	for _, raw := range []string{
		"http://media.ispilo.co.ke/app.apk",
		"https://evil.example/app.apk",
		"https://media.ispilo.co.ke/app.apk?token=1",
		"",
	} {
		if _, err := validReleaseDownloadURL(raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}
