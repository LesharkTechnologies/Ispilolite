package chat

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"ispilolite/internal/models"
	"ispilolite/internal/utils"
	"ispilolite/internal/validation"
	"ispilolite/pkg/notifications"
	"ispilolite/pkg/queue"
)

var (
	ErrInvalid   = errors.New("message text or attachment is required")
	ErrForbidden = errors.New("job not found or chat access denied")
)

type Repository interface {
	Create(context.Context, *models.ChatMessage) error
	List(context.Context, string, string, time.Time, int) ([]*models.ChatMessage, error)
	MarkRead(context.Context, string, string) error
	Participants(context.Context, string, string) ([]string, error)
	Delete(context.Context, string, string, bool) (string, error)
	Conversations(context.Context, string, string, int) ([]*models.ChatConversation, error)
	SetPresence(context.Context, string, time.Time) error
}

type Service struct {
	repo     Repository
	notifier *notifications.Service
	hub      *notifications.Hub
}

func NewService(repo Repository, notifier *notifications.Service, hub *notifications.Hub) *Service {
	if hub == nil {
		hub = notifications.Default
	}
	return &Service{repo: repo, notifier: notifier, hub: hub}
}

func (s *Service) Send(ctx context.Context, jobID, senderID, body string, attachments []string, clientMessageID ...string) (*models.ChatMessage, error) {
	body = strings.TrimSpace(body)
	if len(body) > 4000 {
		return nil, ErrInvalid
	}
	urls, err := validation.MediaURLs(attachments, 5)
	if err != nil {
		return nil, err
	}
	if body == "" && len(urls) == 0 {
		return nil, ErrInvalid
	}
	messageID := ""
	if len(clientMessageID) > 0 {
		messageID = strings.TrimSpace(clientMessageID[0])
	}
	if _, parseErr := uuid.Parse(messageID); messageID == "" || parseErr != nil {
		messageID = utils.GenerateID()
	}
	message := &models.ChatMessage{ID: messageID, JobRequestID: jobID, SenderID: senderID,
		Body: body, AttachmentURLs: urls, CreatedAt: time.Now().UTC()}
	if err := s.repo.Create(ctx, message); err != nil {
		if errors.Is(err, models.ErrChatMessageExists) {
			return message, nil
		}
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrForbidden
		}
		return nil, err
	}
	s.hub.PublishTopic("job:"+jobID, "chat_message", message)
	participants, _ := s.repo.Participants(ctx, jobID, senderID)
	for _, participant := range participants {
		s.hub.PublishTopic("user:"+participant, "chat_message", message)
	}
	queue.PublishBestEffort(queue.NotificationExchange, "notification.push", queue.Event{Type: "chat.message",
		AggregateID: jobID, Data: map[string]interface{}{"message_id": message.ID, "sender_id": senderID}})
	if s.notifier != nil {
		for _, participant := range participants {
			if participant == senderID {
				continue
			}
			_ = s.notifier.SendInApp(participant, "chat_message", "New job message", "You have a new message about your job.",
				map[string]interface{}{"job_request_id": jobID, "message_id": message.ID})
		}
	}
	return message, nil
}

func (s *Service) List(ctx context.Context, jobID, userID string, before time.Time, limit int) ([]*models.ChatMessage, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if _, err := s.repo.Participants(ctx, jobID, userID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrForbidden
		}
		return nil, err
	}
	items, err := s.repo.List(ctx, jobID, userID, before, limit)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrForbidden
	}
	return items, err
}

func (s *Service) MarkRead(ctx context.Context, jobID, userID string) error {
	participants, err := s.repo.Participants(ctx, jobID, userID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		return err
	}
	if err := s.repo.MarkRead(ctx, jobID, userID); err != nil {
		return err
	}
	payload := map[string]interface{}{"job_request_id": jobID, "user_id": userID, "read_at": time.Now().UTC()}
	s.hub.PublishTopic("job:"+jobID, "chat_read", payload)
	for _, participant := range participants {
		s.hub.PublishTopic("user:"+participant, "chat_read", payload)
	}
	return nil
}

func (s *Service) Delete(ctx context.Context, messageID, userID, role string) error {
	messageID = strings.TrimSpace(messageID)
	if messageID == "" {
		return ErrInvalid
	}
	isAdmin := role == "admin"
	jobID, err := s.repo.Delete(ctx, messageID, userID, isAdmin)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrForbidden
		}
		return err
	}
	if jobID != "" {
		payload := map[string]interface{}{"id": messageID, "job_request_id": jobID, "deleted_by": userID}
		s.hub.PublishTopic("job:"+jobID, "chat_deleted", payload)
		if participants, pErr := s.repo.Participants(ctx, jobID, userID); pErr == nil {
			for _, participant := range participants {
				s.hub.PublishTopic("user:"+participant, "chat_deleted", payload)
			}
		}
	}
	return nil
}

func (s *Service) CanAccess(ctx context.Context, jobID, userID string) error {
	_, err := s.repo.Participants(ctx, jobID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	return err
}

func (s *Service) Conversations(ctx context.Context, userID, query string, limit int) ([]*models.ChatConversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	return s.repo.Conversations(ctx, userID, strings.TrimSpace(query), limit)
}

func (s *Service) SetPresence(ctx context.Context, userID string) {
	_ = s.repo.SetPresence(ctx, userID, time.Now().UTC())
}
