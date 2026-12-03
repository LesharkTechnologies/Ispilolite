package models

import (
	"errors"
	"time"
)

var ErrChatMessageExists = errors.New("chat message already exists")

type ChatMessage struct {
	ID             string     `json:"id" db:"id"`
	JobRequestID   string     `json:"job_request_id" db:"request_id"`
	SenderID       string     `json:"sender_id" db:"sender_id"`
	SenderName     string     `json:"sender_name,omitempty" db:"-"`
	SenderRole     string     `json:"sender_role,omitempty" db:"-"`
	Body           string     `json:"body" db:"body"`
	AttachmentURLs []string   `json:"attachment_urls,omitempty" db:"-"`
	ReadAt         *time.Time `json:"read_at,omitempty" db:"-"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
	EditedAt       *time.Time `json:"edited_at,omitempty" db:"edited_at"`
}

type ChatConversation struct {
	JobRequestID  string     `json:"job_request_id"`
	Title         string     `json:"title"`
	PeerName      string     `json:"peer_name"`
	PeerAvatar    string     `json:"peer_avatar,omitempty"`
	LastMessage   string     `json:"last_message"`
	LastMessageAt *time.Time `json:"last_message_at,omitempty"`
	UnreadCount   int        `json:"unread_count"`
	LastSeenAt    *time.Time `json:"last_seen_at,omitempty"`
}
