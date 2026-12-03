package postgres

import (
	"database/sql"
	"encoding/json"
	"errors"
	"ispilolite/internal/models"
	"ispilolite/pkg/database"
	"time"
)

type showcaseRepo struct {
	reader, writer *sql.DB
}

func NewShowcaseRepository() (*showcaseRepo, error) {
	reader, err := database.MustReader()
	if err != nil {
		return nil, err
	}
	writer, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &showcaseRepo{reader: reader, writer: writer}, nil
}

func (r *showcaseRepo) GetPostsByUser(userID, callerID string) ([]*models.ProviderPost, error) {
	query := `
		SELECT 
			p.id, p.user_id, p.author_role, p.title, p.description, p.media_urls, p.status, p.created_at, p.updated_at,
			COALESCE(NULLIF(u.display_name, ''), NULLIF(u.name, ''), 'Provider') AS author_name,
			COALESCE(u.avatar_url, '') AS author_avatar,
			(SELECT count(*) FROM post_likes WHERE post_id = p.id) AS like_count,
			(SELECT count(*) FROM post_comments WHERE post_id = p.id) AS comment_count,
			CASE WHEN $2 <> '' AND EXISTS (SELECT 1 FROM post_likes WHERE post_id = p.id AND user_id::text = $2) THEN true ELSE false END AS has_liked
		FROM provider_posts p
		LEFT JOIN users u ON u.id = p.user_id
		WHERE p.user_id::text = $1 AND p.status = 'published'
		ORDER BY p.created_at DESC`

	rows, err := r.reader.Query(query, userID, callerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var posts []*models.ProviderPost
	for rows.Next() {
		p := &models.ProviderPost{}
		var media []byte
		err := rows.Scan(
			&p.ID, &p.UserID, &p.AuthorRole, &p.Title, &p.Description, &media, &p.Status, &p.CreatedAt, &p.UpdatedAt,
			&p.AuthorName, &p.AuthorAvatar, &p.LikeCount, &p.CommentCount, &p.HasLiked,
		)
		if err != nil {
			return nil, err
		}
		if len(media) > 0 {
			_ = json.Unmarshal(media, &p.MediaURLs)
		}
		if p.MediaURLs == nil {
			p.MediaURLs = []string{}
		}

		// Also load recent comments for post
		comments, err := r.GetComments(p.ID)
		if err == nil {
			p.Comments = comments
		} else {
			p.Comments = []models.PostComment{}
		}

		posts = append(posts, p)
	}

	return posts, rows.Err()
}

func (r *showcaseRepo) GetPostByID(postID, callerID string) (*models.ProviderPost, error) {
	query := `
		SELECT 
			p.id, p.user_id, p.author_role, p.title, p.description, p.media_urls, p.status, p.created_at, p.updated_at,
			COALESCE(NULLIF(u.display_name, ''), NULLIF(u.name, ''), 'Provider') AS author_name,
			COALESCE(u.avatar_url, '') AS author_avatar,
			(SELECT count(*) FROM post_likes WHERE post_id = p.id) AS like_count,
			(SELECT count(*) FROM post_comments WHERE post_id = p.id) AS comment_count,
			CASE WHEN $2 <> '' AND EXISTS (SELECT 1 FROM post_likes WHERE post_id = p.id AND user_id::text = $2) THEN true ELSE false END AS has_liked
		FROM provider_posts p
		LEFT JOIN users u ON u.id = p.user_id
		WHERE p.id::text = $1`

	p := &models.ProviderPost{}
	var media []byte
	err := r.reader.QueryRow(query, postID, callerID).Scan(
		&p.ID, &p.UserID, &p.AuthorRole, &p.Title, &p.Description, &media, &p.Status, &p.CreatedAt, &p.UpdatedAt,
		&p.AuthorName, &p.AuthorAvatar, &p.LikeCount, &p.CommentCount, &p.HasLiked,
	)
	if err != nil {
		return nil, err
	}
	if len(media) > 0 {
		_ = json.Unmarshal(media, &p.MediaURLs)
	}
	if p.MediaURLs == nil {
		p.MediaURLs = []string{}
	}

	comments, err := r.GetComments(p.ID)
	if err == nil {
		p.Comments = comments
	} else {
		p.Comments = []models.PostComment{}
	}

	return p, nil
}

func (r *showcaseRepo) CreatePost(post *models.ProviderPost) error {
	media, err := json.Marshal(post.MediaURLs)
	if err != nil {
		media = []byte("[]")
	}

	query := `
		INSERT INTO provider_posts (id, user_id, author_role, title, description, media_urls, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`

	_, err = r.writer.Exec(
		query,
		post.ID, post.UserID, post.AuthorRole, post.Title, post.Description, media, post.Status, post.CreatedAt, post.UpdatedAt,
	)
	return err
}

func (r *showcaseRepo) DeletePost(postID, userID string) error {
	query := `
		DELETE FROM provider_posts
		WHERE id::text = $1 AND (user_id::text = $2 OR EXISTS (SELECT 1 FROM users WHERE id::text = $2 AND role = 'admin'))`

	res, err := r.writer.Exec(query, postID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("post not found or unauthorized")
	}
	return nil
}

func (r *showcaseRepo) CountUserPosts(userID string) (int, error) {
	var count int
	err := r.reader.QueryRow(`SELECT count(*) FROM provider_posts WHERE user_id::text = $1 AND status != 'archived'`, userID).Scan(&count)
	return count, err
}

func (r *showcaseRepo) IsUserPromotional(userID string) (bool, error) {
	var isPromo bool
	query := `
		SELECT EXISTS (
			SELECT 1 FROM promotions 
			WHERE (listing_id::text = $1 OR owner_id::text = $1)
			  AND status = 'active'
			  AND starts_at <= now()
			  AND expires_at > now()
		)`
	err := r.reader.QueryRow(query, userID).Scan(&isPromo)
	return isPromo, err
}

func (r *showcaseRepo) ToggleLike(postID, userID string) (bool, int, error) {
	var exists bool
	err := r.reader.QueryRow(`SELECT EXISTS (SELECT 1 FROM post_likes WHERE post_id::text = $1 AND user_id::text = $2)`, postID, userID).Scan(&exists)
	if err != nil {
		return false, 0, err
	}

	if exists {
		_, err = r.writer.Exec(`DELETE FROM post_likes WHERE post_id::text = $1 AND user_id::text = $2`, postID, userID)
	} else {
		_, err = r.writer.Exec(`INSERT INTO post_likes (post_id, user_id, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, postID, userID, time.Now().UTC())
	}
	if err != nil {
		return false, 0, err
	}

	var count int
	_ = r.reader.QueryRow(`SELECT count(*) FROM post_likes WHERE post_id::text = $1`, postID).Scan(&count)
	return !exists, count, nil
}

func (r *showcaseRepo) GetComments(postID string) ([]models.PostComment, error) {
	query := `
		SELECT 
			c.id, c.post_id, c.user_id,
			COALESCE(NULLIF(c.author_name, ''), NULLIF(u.display_name, ''), NULLIF(u.name, ''), 'User') AS author_name,
			COALESCE(NULLIF(c.author_avatar, ''), NULLIF(u.avatar_url, ''), '') AS author_avatar,
			c.content, c.created_at, c.updated_at
		FROM post_comments c
		LEFT JOIN users u ON u.id = c.user_id
		WHERE c.post_id::text = $1
		ORDER BY c.created_at ASC`

	rows, err := r.reader.Query(query, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var comments []models.PostComment
	for rows.Next() {
		c := models.PostComment{}
		err := rows.Scan(&c.ID, &c.PostID, &c.UserID, &c.AuthorName, &c.AuthorAvatar, &c.Content, &c.CreatedAt, &c.UpdatedAt)
		if err != nil {
			return nil, err
		}
		comments = append(comments, c)
	}
	if comments == nil {
		comments = []models.PostComment{}
	}
	return comments, rows.Err()
}

func (r *showcaseRepo) AddComment(comment *models.PostComment) error {
	query := `
		INSERT INTO post_comments (id, post_id, user_id, author_name, author_avatar, content, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`

	_, err := r.writer.Exec(
		query,
		comment.ID, comment.PostID, comment.UserID, comment.AuthorName, comment.AuthorAvatar, comment.Content, comment.CreatedAt, comment.UpdatedAt,
	)
	return err
}

func (r *showcaseRepo) DeleteComment(commentID, userID string) error {
	query := `
		DELETE FROM post_comments
		WHERE id::text = $1 AND (
			user_id::text = $2 
			OR EXISTS (SELECT 1 FROM provider_posts WHERE id = post_comments.post_id AND user_id::text = $2)
			OR EXISTS (SELECT 1 FROM users WHERE id::text = $2 AND role = 'admin')
		)`

	res, err := r.writer.Exec(query, commentID, userID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return errors.New("comment not found or unauthorized")
	}
	return nil
}
