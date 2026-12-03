package postgres

import (
	"context"
	"database/sql"
	"strings"

	"ispilolite/internal/models"
	"ispilolite/pkg/database"
)

// ContentRepository stores administrator-managed legal/help pages and mobile
// app releases. Public reads never require an authenticated session.
type ContentRepository struct {
	reader *sql.DB
	writer *sql.DB
}

func NewContentRepository() (*ContentRepository, error) {
	reader, err := database.MustReader()
	if err != nil {
		return nil, err
	}
	writer, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &ContentRepository{reader: reader, writer: writer}, nil
}

const contentPageColumns = `id,slug,title,summary,body,category,sort_order,is_published,show_in_app,created_at,updated_at,COALESCE(updated_by::text,'')`

func scanContentPage(scanner interface{ Scan(...any) error }) (*models.ContentPage, error) {
	item := &models.ContentPage{}
	if err := scanner.Scan(&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Body, &item.Category, &item.SortOrder, &item.IsPublished, &item.ShowInApp, &item.CreatedAt, &item.UpdatedAt, &item.UpdatedBy); err != nil {
		return nil, err
	}
	return item, nil
}

func (r *ContentRepository) ListContentPages(ctx context.Context, includeUnpublished, showInAppOnly bool) ([]*models.ContentPage, error) {
	rows, err := r.reader.QueryContext(ctx, `SELECT `+contentPageColumns+` FROM content_pages
		WHERE ($1 OR is_published=true) AND (NOT $2 OR show_in_app=true)
		ORDER BY category,sort_order,title`, includeUnpublished, showInAppOnly)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*models.ContentPage{}
	for rows.Next() {
		item, err := scanContentPage(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *ContentRepository) GetContentPage(ctx context.Context, slug string, includeUnpublished bool) (*models.ContentPage, error) {
	return scanContentPage(r.reader.QueryRowContext(ctx, `SELECT `+contentPageColumns+` FROM content_pages WHERE slug=$1 AND ($2 OR is_published=true)`, strings.ToLower(strings.TrimSpace(slug)), includeUnpublished))
}

func (r *ContentRepository) GetContentPageByID(ctx context.Context, id string) (*models.ContentPage, error) {
	return scanContentPage(r.reader.QueryRowContext(ctx, `SELECT `+contentPageColumns+` FROM content_pages WHERE id=$1`, id))
}

func (r *ContentRepository) CreateContentPage(ctx context.Context, item *models.ContentPage, actor string) error {
	_, err := r.writer.ExecContext(ctx, `INSERT INTO content_pages(id,slug,title,summary,body,category,sort_order,is_published,show_in_app,updated_by)
		VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,'')::uuid)`,
		item.Slug, item.Title, item.Summary, item.Body, item.Category, item.SortOrder, item.IsPublished, item.ShowInApp, actor)
	return err
}

func (r *ContentRepository) UpdateContentPage(ctx context.Context, id string, item *models.ContentPage, actor string) error {
	result, err := r.writer.ExecContext(ctx, `UPDATE content_pages SET slug=$2,title=$3,summary=$4,body=$5,category=$6,sort_order=$7,is_published=$8,show_in_app=$9,updated_at=now(),updated_by=NULLIF($10,'')::uuid WHERE id=$1`,
		id, item.Slug, item.Title, item.Summary, item.Body, item.Category, item.SortOrder, item.IsPublished, item.ShowInApp, actor)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (r *ContentRepository) DeleteContentPage(ctx context.Context, id string) error {
	result, err := r.writer.ExecContext(ctx, `DELETE FROM content_pages WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

const appReleaseColumns = `id,platform,version_name,version_code,update_description,download_url,object_key,file_size_bytes,sha256,force_update,status,is_current,published_at,COALESCE(created_by::text,''),created_at`

func scanAppRelease(scanner interface{ Scan(...any) error }) (*models.AppRelease, error) {
	item := &models.AppRelease{}
	var publishedAt sql.NullTime
	if err := scanner.Scan(&item.ID, &item.Platform, &item.VersionName, &item.VersionCode, &item.UpdateDescription, &item.DownloadURL, &item.ObjectKey, &item.FileSizeBytes, &item.SHA256, &item.ForceUpdate, &item.Status, &item.IsCurrent, &publishedAt, &item.CreatedBy, &item.CreatedAt); err != nil {
		return nil, err
	}
	if publishedAt.Valid {
		item.PublishedAt = &publishedAt.Time
	}
	return item, nil
}

func (r *ContentRepository) ListAppReleases(ctx context.Context, platform string) ([]*models.AppRelease, error) {
	rows, err := r.reader.QueryContext(ctx, `SELECT `+appReleaseColumns+` FROM app_releases
		WHERE ($1='' OR platform=$1) ORDER BY version_code DESC,published_at DESC NULLS LAST,created_at DESC`, strings.ToLower(strings.TrimSpace(platform)))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*models.AppRelease{}
	for rows.Next() {
		item, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *ContentRepository) ListPublishedAppReleases(ctx context.Context, platform string, limit int) ([]*models.AppRelease, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := r.reader.QueryContext(ctx, `SELECT `+appReleaseColumns+` FROM app_releases
		WHERE ($1='' OR platform=$1) AND status='published'
		ORDER BY version_code DESC,published_at DESC NULLS LAST LIMIT $2`, strings.ToLower(strings.TrimSpace(platform)), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []*models.AppRelease{}
	for rows.Next() {
		item, err := scanAppRelease(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *ContentRepository) LatestAppRelease(ctx context.Context, platform string) (*models.AppRelease, error) {
	return scanAppRelease(r.reader.QueryRowContext(ctx, `SELECT `+appReleaseColumns+` FROM app_releases
		WHERE platform=$1 AND status='published' AND is_current=true ORDER BY version_code DESC LIMIT 1`, strings.ToLower(strings.TrimSpace(platform))))
}

func (r *ContentRepository) GetAppRelease(ctx context.Context, id string) (*models.AppRelease, error) {
	return scanAppRelease(r.reader.QueryRowContext(ctx, `SELECT `+appReleaseColumns+` FROM app_releases WHERE id=$1`, id))
}

func (r *ContentRepository) CreateAppRelease(ctx context.Context, item *models.AppRelease, actor string, publish bool) (*models.AppRelease, error) {
	tx, err := r.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	status := "draft"
	if publish {
		status = "published"
	}
	var id string
	if err = tx.QueryRowContext(ctx, `INSERT INTO app_releases(platform,version_name,version_code,update_description,download_url,object_key,file_size_bytes,sha256,force_update,status,is_current,published_at,created_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,CASE WHEN $10='published' THEN now() ELSE NULL END,NULLIF($12,'')::uuid) RETURNING id`,
		strings.ToLower(strings.TrimSpace(item.Platform)), item.VersionName, item.VersionCode, item.UpdateDescription, item.DownloadURL, item.ObjectKey, item.FileSizeBytes, item.SHA256, item.ForceUpdate, status, publish, actor).Scan(&id); err != nil {
		return nil, err
	}
	if publish {
		if _, err = tx.ExecContext(ctx, `UPDATE app_releases SET is_current=false WHERE platform=$1 AND id<>$2`, strings.ToLower(strings.TrimSpace(item.Platform)), id); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAppRelease(ctx, id)
}

func (r *ContentRepository) PublishAppRelease(ctx context.Context, id string) (*models.AppRelease, error) {
	tx, err := r.writer.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var platform string
	if err = tx.QueryRowContext(ctx, `SELECT platform FROM app_releases WHERE id=$1 FOR UPDATE`, id).Scan(&platform); err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE app_releases SET is_current=false WHERE platform=$1`, platform); err != nil {
		return nil, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE app_releases SET status='published',is_current=true,published_at=now() WHERE id=$1`, id)
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, sql.ErrNoRows
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return r.GetAppRelease(ctx, id)
}

func (r *ContentRepository) UpdateAppRelease(ctx context.Context, id, description string, forceUpdate bool) (*models.AppRelease, error) {
	result, err := r.writer.ExecContext(ctx, `UPDATE app_releases SET update_description=$1,force_update=$2 WHERE id=$3`, strings.TrimSpace(description), forceUpdate, id)
	if err != nil {
		return nil, err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return nil, sql.ErrNoRows
	}
	return r.GetAppRelease(ctx, id)
}

func (r *ContentRepository) ArchiveAppRelease(ctx context.Context, id string) error {
	result, err := r.writer.ExecContext(ctx, `UPDATE app_releases SET status='archived',is_current=false WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if affected, _ := result.RowsAffected(); affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}
