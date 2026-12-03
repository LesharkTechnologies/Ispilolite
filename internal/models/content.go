package models

import "time"

// ContentPage is customer-facing copy managed by administrators.
type ContentPage struct {
	ID          string    `json:"id"`
	Slug        string    `json:"slug"`
	Title       string    `json:"title"`
	Summary     string    `json:"summary"`
	Body        string    `json:"body"`
	Category    string    `json:"category"`
	SortOrder   int       `json:"sort_order"`
	IsPublished bool      `json:"is_published"`
	ShowInApp   bool      `json:"show_in_app"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	UpdatedBy   string    `json:"updated_by,omitempty"`
}

// AppRelease describes one downloadable build stored in R2.
type AppRelease struct {
	ID                string     `json:"id"`
	Platform          string     `json:"platform"`
	VersionName       string     `json:"version_name"`
	VersionCode       int64      `json:"version_code"`
	UpdateDescription string     `json:"update_description"`
	DownloadURL       string     `json:"download_url"`
	ObjectKey         string     `json:"object_key,omitempty"`
	FileSizeBytes     int64      `json:"file_size_bytes"`
	SHA256            string     `json:"sha256,omitempty"`
	ForceUpdate       bool       `json:"force_update"`
	Status            string     `json:"status"`
	IsCurrent         bool       `json:"is_current"`
	PublishedAt       *time.Time `json:"published_at,omitempty"`
	CreatedBy         string     `json:"created_by,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// AppReleaseStatus is the public version check returned to the mobile client.
type AppReleaseStatus struct {
	Platform         string      `json:"platform"`
	LocalVersionCode int64       `json:"local_version_code"`
	UpdateAvailable  bool        `json:"update_available"`
	UpdateRequired   bool        `json:"update_required"`
	Release          *AppRelease `json:"release,omitempty"`
}
