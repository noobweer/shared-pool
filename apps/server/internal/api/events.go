package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/events"
)

func (s *Server) registerEventsHandler(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/events", s.handleEventsStream)
}

func (s *Server) handleEventsStream(w http.ResponseWriter, r *http.Request) {
	u, err := auth.RequireUser(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "authentication required"})
		return
	}
	if s.Events == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"detail": "realtime events unavailable"})
		return
	}

	ch, unsub, err := s.Events.Subscribe(u.ID)
	if err != nil {
		if errors.Is(err, events.ErrTooManyConnections) {
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"detail": "too many open event streams"})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"detail": "realtime events unavailable"})
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	_, _ = fmt.Fprint(w, ": connected\n\n")
	_ = rc.Flush()

	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Events.Done():
			return
		case ev := <-ch:
			payload, mErr := json.Marshal(ev)
			if mErr != nil {
				continue
			}
			if _, wErr := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Topic, payload); wErr != nil {
				return
			}
			_ = rc.Flush()
		case <-heartbeat.C:
			if _, wErr := fmt.Fprint(w, ": ping\n\n"); wErr != nil {
				return
			}
			_ = rc.Flush()
		}
	}
}

func (s *Server) publishSpaceEvent(ctx context.Context, spaceID, fallbackUserID uuid.UUID, ev events.Event) {
	if s.Events == nil {
		return
	}
	events.PublishToSpace(ctx, s.Queries, s.Events, spaceID, fallbackUserID, ev)
}

func (s *Server) publishUserEvent(userID uuid.UUID, ev events.Event) {
	if s.Events == nil || userID == uuid.Nil {
		return
	}
	s.Events.Publish([]uuid.UUID{userID}, ev)
}
