package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/events"
)

const (
	sseWriteTimeout  = 10 * time.Second
	sseHeartbeatTick = 25 * time.Second
	sseMaxStreamTTL  = 30 * time.Minute
)

func (s *Server) registerEventsHandler(mux *http.ServeMux) {
	limiter := auth.NewIPRateLimiter(30, 15)
	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow(r) {
			w.Header().Set("Retry-After", "5")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"detail": "too many event stream requests"})
			return
		}
		s.handleEventsStream(w, r)
	})
}

func (s *Server) handleEventsStream(w http.ResponseWriter, r *http.Request) {
	u, err := auth.RequireUser(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "authentication required"})
		return
	}
	if auth.SourceFromContext(r.Context()) == auth.SourceSession && !s.isAllowedSessionStream(r) {
		writeJSON(w, http.StatusForbidden, map[string]string{"detail": "cross-site event stream blocked"})
		return
	}
	if s.Events == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"detail": "realtime events unavailable"})
		return
	}

	credHash := auth.CredentialHashFromContext(r.Context())
	sub, err := s.Events.Subscribe(u.ID, credHash)
	if err != nil {
		if errors.Is(err, events.ErrTooManyConnections) {
			w.Header().Set("Retry-After", "5")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"detail": "too many open event streams"})
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"detail": "realtime events unavailable"})
		return
	}
	defer sub.Unsubscribe()

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	if !writeSSEFrame(w, rc, ": connected\n\n") {
		return
	}

	heartbeat := time.NewTicker(sseHeartbeatTick)
	defer heartbeat.Stop()

	maxLife := time.NewTimer(sseMaxStreamTTL)
	defer maxLife.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-s.Events.Done():
			return
		case <-sub.Done:
			return
		case <-maxLife.C:
			return
		case ev := <-sub.Events:
			payload, mErr := json.Marshal(ev)
			if mErr != nil {
				continue
			}
			frame := fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Topic, payload)
			if !writeSSEFrame(w, rc, frame) {
				return
			}
		case <-heartbeat.C:
			if !writeSSEFrame(w, rc, ": ping\n\n") {
				return
			}
		}
	}
}

func writeSSEFrame(w http.ResponseWriter, rc *http.ResponseController, frame string) bool {
	_ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout))
	if _, err := fmt.Fprint(w, frame); err != nil {
		return false
	}
	if err := rc.Flush(); err != nil {
		return false
	}
	return true
}

func (s *Server) isAllowedSessionStream(r *http.Request) bool {
	secSite := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")))
	if secSite == "cross-site" {
		return false
	}
	secMode := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Mode")))
	if secMode == "navigate" {
		return false
	}
	origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
	if origin != "" {
		allowed := strings.TrimRight(strings.TrimSpace(s.PublicBaseURL), "/")
		isHTTPSProd := strings.HasPrefix(strings.ToLower(allowed), "https://")
		isLocalDev := !isHTTPSProd && (strings.HasPrefix(origin, "http://localhost:") || strings.HasPrefix(origin, "http://127.0.0.1:"))
		if origin != allowed && !isLocalDev {
			return false
		}
	}
	return true
}
