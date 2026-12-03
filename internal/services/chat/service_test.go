package chat

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"ispilolite/internal/models"
	"ispilolite/pkg/notifications"
)

type stubChatRepo struct {
	participants []string
	messages     map[string]*models.ChatMessage
	markedRead   bool
}

func (r *stubChatRepo) Create(_ context.Context, msg *models.ChatMessage) error {
	if r.messages == nil {
		r.messages = map[string]*models.ChatMessage{}
	}
	r.messages[msg.ID] = msg
	return nil
}

func (r *stubChatRepo) List(context.Context, string, string, time.Time, int) ([]*models.ChatMessage, error) {
	return nil, nil
}

func (r *stubChatRepo) MarkRead(context.Context, string, string) error {
	r.markedRead = true
	return nil
}

func (r *stubChatRepo) Participants(context.Context, string, string) ([]string, error) {
	return r.participants, nil
}

func (r *stubChatRepo) Delete(_ context.Context, messageID, _ string, _ bool) (string, error) {
	msg := r.messages[messageID]
	if msg == nil {
		return "", nil
	}
	delete(r.messages, messageID)
	return msg.JobRequestID, nil
}

func (r *stubChatRepo) Conversations(context.Context, string, string, int) ([]*models.ChatConversation, error) {
	return nil, nil
}

func (r *stubChatRepo) SetPresence(context.Context, string, time.Time) error {
	return nil
}

func readEventType(t *testing.T, ch <-chan []byte) string {
	t.Helper()
	select {
	case raw := <-ch:
		var payload struct {
			Event string `json:"event"`
		}
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatalf("unmarshal event: %v", err)
		}
		return payload.Event
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for hub event")
		return ""
	}
}

func TestChatServicePublishesJobAndUserTopicEvents(t *testing.T) {
	hub := notifications.NewHub()
	repo := &stubChatRepo{participants: []string{"user-a", "user-b"}}
	svc := NewService(repo, nil, hub)

	jobCh, unsubJob := hub.SubscribeTopic("job:job-1")
	defer unsubJob()
	userBCh, unsubUserB := hub.SubscribeTopic("user:user-b")
	defer unsubUserB()

	ctx := context.Background()
	msg, err := svc.Send(ctx, "job-1", "user-a", "Hello from site", nil)
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if got := readEventType(t, jobCh); got != "chat_message" {
		t.Fatalf("expected chat_message on job topic, got %s", got)
	}
	if got := readEventType(t, userBCh); got != "chat_message" {
		t.Fatalf("expected chat_message on user topic, got %s", got)
	}

	if err := svc.MarkRead(ctx, "job-1", "user-b"); err != nil {
		t.Fatalf("MarkRead: %v", err)
	}
	if !repo.markedRead {
		t.Fatal("expected MarkRead to update repo")
	}
	if got := readEventType(t, jobCh); got != "chat_read" {
		t.Fatalf("expected chat_read on job topic, got %s", got)
	}
	if got := readEventType(t, userBCh); got != "chat_read" {
		t.Fatalf("expected chat_read on user topic, got %s", got)
	}

	if err := svc.Delete(ctx, msg.ID, "user-a", "customer"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := readEventType(t, jobCh); got != "chat_deleted" {
		t.Fatalf("expected chat_deleted on job topic, got %s", got)
	}
	if got := readEventType(t, userBCh); got != "chat_deleted" {
		t.Fatalf("expected chat_deleted on user topic, got %s", got)
	}
}
