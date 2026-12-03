package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"ispilolite/api/dto"
	chatsvc "ispilolite/internal/services/chat"
	"ispilolite/pkg/notifications"
)

type ChatHandler struct{ service *chatsvc.Service }

func NewChatHandler(service *chatsvc.Service) *ChatHandler { return &ChatHandler{service: service} }

func (h *ChatHandler) Send(w http.ResponseWriter, r *http.Request) {
	jobID := pathParam(r.URL.Path, "/api/v1/jobs/")
	var input struct {
		Body            string   `json:"body"`
		AttachmentURLs  []string `json:"attachment_urls,omitempty"`
		ClientMessageID string   `json:"client_message_id,omitempty"`
	}
	if jobID == "" || decodeJSON(w, r, &input) != nil {
		respondWithErrorRaw(w, http.StatusBadRequest, "invalid message")
		return
	}
	message, err := h.service.Send(r.Context(), jobID, userIDFromContext(r.Context()), input.Body, input.AttachmentURLs, input.ClientMessageID)
	if err != nil {
		switch {
		case errors.Is(err, chatsvc.ErrInvalid):
			respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, chatsvc.ErrForbidden):
			respondWithErrorRaw(w, http.StatusForbidden, err.Error())
		default:
			respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: message})
}

func (h *ChatHandler) List(w http.ResponseWriter, r *http.Request) {
	jobID := pathParam(r.URL.Path, "/api/v1/jobs/")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	var before time.Time
	if raw := r.URL.Query().Get("before"); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			respondWithErrorRaw(w, http.StatusBadRequest, "before must be RFC3339")
			return
		}
		before = parsed
	}
	items, err := h.service.List(r.Context(), jobID, userIDFromContext(r.Context()), before, limit)
	if err != nil {
		if errors.Is(err, chatsvc.ErrForbidden) {
			respondWithErrorRaw(w, http.StatusForbidden, err.Error())
		} else {
			respondWithInternalError(w, err)
		}
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

func (h *ChatHandler) Conversations(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	items, err := h.service.Conversations(r.Context(), userIDFromContext(r.Context()), r.URL.Query().Get("q"), limit)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Data: items})
}

var chatSocketUpgrader = websocket.Upgrader{
	HandshakeTimeout: 8 * time.Second,
	CheckOrigin: func(r *http.Request) bool {
		origin := strings.ToLower(strings.TrimSpace(r.Header.Get("Origin")))
		if origin == "" ||
			strings.HasPrefix(origin, "https://lite.ispilo.co.ke") ||
			strings.HasPrefix(origin, "https://ispilo.co.ke") ||
			strings.HasPrefix(origin, "https://www.ispilo.co.ke") ||
			strings.HasPrefix(origin, "http://localhost") ||
			strings.HasPrefix(origin, "http://127.0.0.1") ||
			strings.HasPrefix(origin, "http://10.0.2.2") {
			return true
		}
		for _, allowed := range strings.Split(os.Getenv("ALLOWED_ORIGINS"), ",") {
			if candidate := strings.ToLower(strings.TrimSpace(allowed)); candidate != "" && strings.HasPrefix(origin, candidate) {
				return true
			}
		}
		return false
	},
}

// Socket is the live synchronization layer for a job conversation. Messages can
// be sent either through the persisted REST endpoint or over this WebSocket.
func (h *ChatHandler) Socket(w http.ResponseWriter, r *http.Request) {
	jobID := pathParam(r.URL.Path, "/api/v1/jobs/")
	identity, authenticated := consumeRealtimeTicket(r)
	userID := identity.userID
	if !authenticated || jobID == "" || h.service.CanAccess(r.Context(), jobID, userID) != nil {
		respondWithErrorRaw(w, http.StatusForbidden, "chat access denied")
		return
	}
	connection, err := chatSocketUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()
	h.service.SetPresence(r.Context(), userID)
	updates, unsubscribe := notifications.Default.SubscribeTopic("job:" + jobID)
	defer unsubscribe()

	directOut := make(chan []byte, 16)
	enqueue := func(event string, data interface{}) {
		payload, mErr := json.Marshal(map[string]interface{}{"event": event, "data": data})
		if mErr != nil {
			return
		}
		select {
		case directOut <- payload:
		default:
		}
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		connection.SetReadLimit(16384)
		for {
			_, raw, readErr := connection.ReadMessage()
			if readErr != nil {
				return
			}
			var event struct {
				Type            string   `json:"type"`
				Body            string   `json:"body"`
				AttachmentURLs  []string `json:"attachment_urls"`
				ClientMessageID string   `json:"client_message_id"`
			}
			if json.Unmarshal(raw, &event) != nil {
				continue
			}
			switch event.Type {
			case "typing", "stopped_typing":
				notifications.Default.PublishTopic("job:"+jobID, event.Type, map[string]interface{}{"user_id": userID, "at": time.Now().UTC()})
			case "mark_read":
				_ = h.service.MarkRead(r.Context(), jobID, userID)
			case "message":
				if _, sendErr := h.service.Send(r.Context(), jobID, userID, event.Body, event.AttachmentURLs, event.ClientMessageID); sendErr != nil {
					enqueue("chat_error", map[string]string{"error": sendErr.Error()})
				}
			case "ping":
				h.service.SetPresence(r.Context(), userID)
				enqueue("pong", map[string]interface{}{"at": time.Now().UTC()})
			}
		}
	}()

	if err := connection.WriteJSON(map[string]interface{}{"event": "connected", "data": map[string]interface{}{"job_request_id": jobID}}); err != nil {
		return
	}
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-keepAlive.C:
			h.service.SetPresence(r.Context(), userID)
			if connection.WriteJSON(map[string]string{"event": "ping"}) != nil {
				return
			}
		case payload := <-directOut:
			if connection.WriteMessage(websocket.TextMessage, payload) != nil {
				return
			}
		case payload, ok := <-updates:
			if !ok || connection.WriteMessage(websocket.TextMessage, payload) != nil {
				return
			}
		}
	}
}

// UserSocket streams real-time conversation updates (new messages, read receipts,
// deletions) across all jobs the authenticated user participates in.
func (h *ChatHandler) UserSocket(w http.ResponseWriter, r *http.Request) {
	identity, authenticated := consumeRealtimeTicket(r)
	userID := identity.userID
	if !authenticated || userID == "" {
		respondWithErrorRaw(w, http.StatusForbidden, "chat access denied")
		return
	}
	connection, err := chatSocketUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()
	h.service.SetPresence(r.Context(), userID)
	updates, unsubscribe := notifications.Default.SubscribeTopic("user:" + userID)
	defer unsubscribe()

	directOut := make(chan []byte, 8)
	done := make(chan struct{})
	go func() {
		defer close(done)
		connection.SetReadLimit(4096)
		for {
			_, raw, readErr := connection.ReadMessage()
			if readErr != nil {
				return
			}
			var event struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &event) == nil && event.Type == "ping" {
				h.service.SetPresence(r.Context(), userID)
				if payload, mErr := json.Marshal(map[string]interface{}{"event": "pong", "data": map[string]interface{}{"at": time.Now().UTC()}}); mErr == nil {
					select {
					case directOut <- payload:
					default:
					}
				}
			}
		}
	}()

	if err := connection.WriteJSON(map[string]interface{}{"event": "connected", "data": map[string]interface{}{"user_id": userID}}); err != nil {
		return
	}
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-done:
			return
		case <-keepAlive.C:
			h.service.SetPresence(r.Context(), userID)
			if connection.WriteJSON(map[string]string{"event": "ping"}) != nil {
				return
			}
		case payload := <-directOut:
			if connection.WriteMessage(websocket.TextMessage, payload) != nil {
				return
			}
		case payload, ok := <-updates:
			if !ok || connection.WriteMessage(websocket.TextMessage, payload) != nil {
				return
			}
		}
	}
}

func (h *ChatHandler) MarkRead(w http.ResponseWriter, r *http.Request) {
	jobID := pathParam(r.URL.Path, "/api/v1/jobs/")
	if err := h.service.MarkRead(r.Context(), jobID, userIDFromContext(r.Context())); err != nil {
		respondWithInternalError(w, err)
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "messages marked read"})
}

func (h *ChatHandler) Delete(w http.ResponseWriter, r *http.Request) {
	messageID := pathParam(r.URL.Path, "/api/v1/jobs/messages/")
	if messageID == "" {
		messageID = pathParam(r.URL.Path, "/api/v1/chat/messages/")
	}
	if messageID == "" {
		messageID = pathParam(r.URL.Path, "/api/v1/messages/")
	}
	if messageID == "" {
		respondWithErrorRaw(w, http.StatusBadRequest, "message id is required")
		return
	}
	err := h.service.Delete(r.Context(), messageID, userIDFromContext(r.Context()), userRoleFromContext(r.Context()))
	if err != nil {
		if errors.Is(err, chatsvc.ErrForbidden) {
			respondWithErrorRaw(w, http.StatusNotFound, "message not found or permission denied")
			return
		}
		respondWithErrorRaw(w, http.StatusBadRequest, err.Error())
		return
	}
	respondWithJSON(w, http.StatusOK, dto.APIResponse{Success: true, Message: "message deleted"})
}
