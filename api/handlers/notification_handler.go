package handlers

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"time"

	"ispilolite/api/dto"
	"ispilolite/internal/repository/postgres"
	"ispilolite/pkg/notifications"
)

type NotificationHandler struct {
	repository *postgres.NotificationRepositoryAdapter
}

func (h *NotificationHandler) Socket(w http.ResponseWriter, r *http.Request) {
	identity, authenticated := consumeRealtimeTicket(r)
	if !authenticated {
		respondWithErrorRaw(w, http.StatusUnauthorized, "invalid or expired socket ticket")
		return
	}
	connection, err := chatSocketUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()
	updates, unsubscribe := notifications.Default.Subscribe(identity.userID)
	defer unsubscribe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, readErr := connection.ReadMessage(); readErr != nil {
				return
			}
		}
	}()
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-keepAlive.C:
			if connection.WriteJSON(map[string]string{"event": "ping"}) != nil {
				return
			}
		case payload, ok := <-updates:
			if !ok || connection.WriteMessage(1, payload) != nil {
				return
			}
		}
	}
}

func NewNotificationHandler() (*NotificationHandler, error) {
	repository, err := postgres.NewNotificationRepositoryAdapter()
	if err != nil {
		return nil, err
	}
	return &NotificationHandler{repository: repository}, nil
}

func (h *NotificationHandler) List(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := h.repository.ListNotifications(userIDFromContext(r.Context()), r.URL.Query().Get("unread") == "true", limit)
	if err != nil {
		respondWithError(w, http.StatusInternalServerError, "failed to list notifications")
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *NotificationHandler) Read(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/notifications/")
	if err := h.repository.MarkNotificationRead(userIDFromContext(r.Context()), id); err != nil {
		respondWithError(w, http.StatusNotFound, "notification not found")
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "notification marked as read"})
}

func (h *NotificationHandler) Delete(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/notifications/")
	if id == "" {
		id = pathParam(r.URL.Path, "/api/v1/my/notifications/")
	}
	if id == "" {
		respondWithError(w, http.StatusBadRequest, "notification id is required")
		return
	}
	if err := h.repository.DeleteNotification(userIDFromContext(r.Context()), id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			respondWithError(w, http.StatusNotFound, "notification not found")
			return
		}
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "notification deleted"})
}

func (h *NotificationHandler) Clear(w http.ResponseWriter, r *http.Request) {
	count, err := h.repository.ClearNotifications(userIDFromContext(r.Context()))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "notifications cleared", Data: map[string]int64{"deleted": count}})
}

func (h *NotificationHandler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	count, err := h.repository.UnreadCount(userIDFromContext(r.Context()))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: map[string]int{"unread_count": count}})
}

func (h *NotificationHandler) ReadAll(w http.ResponseWriter, r *http.Request) {
	count, err := h.repository.MarkAllRead(userIDFromContext(r.Context()))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: map[string]int64{"updated": count}})
}

func (h *NotificationHandler) Stream(w http.ResponseWriter, r *http.Request) {
	// Keep the existing SSE implementation centralized in the notification hub.
	updates, unsubscribe := notifications.Default.Subscribe(userIDFromContext(r.Context()))
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		respondWithError(w, http.StatusInternalServerError, "streaming is not supported")
		return
	}
	_, _ = w.Write([]byte(": connected\n\n"))
	flusher.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case payload, ok := <-updates:
			if !ok {
				return
			}
			_, _ = w.Write([]byte("event: notification\ndata: " + string(payload) + "\n\n"))
			flusher.Flush()
		}
	}
}
