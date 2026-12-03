package models

import "time"

// ProviderPost represents a showcase post demonstrating work/installations done by an ISP or technician.
type ProviderPost struct {
	ID           string        `json:"id" db:"id"`
	UserID       string        `json:"user_id" db:"user_id"`
	AuthorRole   string        `json:"author_role" db:"author_role"`
	AuthorName   string        `json:"author_name" db:"author_name"`
	AuthorAvatar string        `json:"author_avatar" db:"author_avatar"`
	Title        string        `json:"title" db:"title"`
	Description  string        `json:"description" db:"description"`
	MediaURLs    []string      `json:"media_urls" db:"-"`
	Status       string        `json:"status" db:"status"`
	CreatedAt    time.Time     `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at" db:"updated_at"`
	LikeCount    int           `json:"like_count" db:"like_count"`
	CommentCount int           `json:"comment_count" db:"comment_count"`
	HasLiked     bool          `json:"has_liked" db:"has_liked"`
	Comments     []PostComment `json:"comments,omitempty" db:"-"`
}

// PostComment represents a user comment on a showcase post.
type PostComment struct {
	ID           string    `json:"id" db:"id"`
	PostID       string    `json:"post_id" db:"post_id"`
	UserID       string    `json:"user_id" db:"user_id"`
	AuthorName   string    `json:"author_name" db:"author_name"`
	AuthorAvatar string    `json:"author_avatar" db:"author_avatar"`
	Content      string    `json:"content" db:"content"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}
