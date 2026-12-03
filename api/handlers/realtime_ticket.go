package handlers

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"sync"
	"time"

	"ispilolite/api/dto"
)

type realtimeTicketIdentity struct {
	userID    string
	role      string
	expiresAt time.Time
}

var realtimeTickets = struct {
	sync.Mutex
	items map[string]realtimeTicketIdentity
}{items: make(map[string]realtimeTicketIdentity)}

func IssueRealtimeTicket(w http.ResponseWriter, r *http.Request) {
	var value [24]byte
	if _, err := rand.Read(value[:]); err != nil {
		respondWithInternalError(w, err)
		return
	}
	ticket := hex.EncodeToString(value[:])
	expires := time.Now().UTC().Add(time.Minute)
	realtimeTickets.Lock()
	for key, item := range realtimeTickets.items {
		if item.expiresAt.Before(time.Now().UTC()) {
			delete(realtimeTickets.items, key)
		}
	}
	realtimeTickets.items[ticket] = realtimeTicketIdentity{
		userID:    userIDFromContext(r.Context()),
		role:      userRoleFromContext(r.Context()),
		expiresAt: expires,
	}
	realtimeTickets.Unlock()
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Data: map[string]interface{}{
		"ticket": ticket, "expires_at": expires,
	}})
}

func consumeRealtimeTicket(r *http.Request) (realtimeTicketIdentity, bool) {
	ticket := r.URL.Query().Get("ticket")
	realtimeTickets.Lock()
	defer realtimeTickets.Unlock()
	identity, ok := realtimeTickets.items[ticket]
	delete(realtimeTickets.items, ticket)
	return identity, ok && identity.userID != "" && identity.expiresAt.After(time.Now().UTC())
}
