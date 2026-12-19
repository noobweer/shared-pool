package api

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
)

func TestEventsStreamRequiresAuthAndBlocksCrossSiteSession(t *testing.T) {
	srv := &Server{
		Events:        events.NewBroker(),
		PublicBaseURL: "https://pool.example.com",
	}
	defer srv.Events.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	srv.handleEventsStream(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth status = %d, want 401", rec.Code)
	}

	// Cross-site navigation with session cookie must be rejected.
	authedReq := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	authedReq.Header.Set("Sec-Fetch-Mode", "navigate")
	ctx := auth.WithUser(authedReq.Context(), &db.User{ID: uuid.New()}, auth.SourceSession)
	rec2 := httptest.NewRecorder()
	srv.handleEventsStream(rec2, authedReq.WithContext(ctx))
	if rec2.Code != http.StatusForbidden {
		t.Fatalf("navigate status = %d, want 403", rec2.Code)
	}
}

func TestEventsStreamDeliversEventsAndExitsOnCredentialRevocation(t *testing.T) {
	broker := events.NewBroker()
	defer broker.Close()
	srv := &Server{Events: broker}
	userID := uuid.New()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithCredentialHash(auth.WithUser(r.Context(), &db.User{ID: userID}, auth.SourceSession), "sess-hash-1")
		srv.handleEventsStream(w, r.WithContext(ctx))
	}))
	defer ts.Close()

	reqCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, ts.URL+"/api/v1/events", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	if conn := resp.Header.Get("Connection"); conn != "" {
		t.Fatalf("unexpected Connection header for HTTP/2 compatibility: %q", conn)
	}

	reader := bufio.NewReader(resp.Body)
	firstLine, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(firstLine) != ": connected" {
		t.Fatalf("first SSE line = %q (err=%v), want ': connected'", firstLine, err)
	}
	_, _ = reader.ReadString('\n')

	broker.Publish([]uuid.UUID{userID}, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: "sp-42",
		ItemID:  "it-99",
	})

	eventLine, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(eventLine) != "event: items.changed" {
		t.Fatalf("event line = %q (err=%v)", eventLine, err)
	}
	dataLine, err := reader.ReadString('\n')
	if err != nil || !strings.Contains(dataLine, `"space_id":"sp-42"`) || !strings.Contains(dataLine, `"item_id":"it-99"`) {
		t.Fatalf("data line = %q (err=%v)", dataLine, err)
	}

	// Revoking this session's credential hash must terminate the open stream promptly.
	broker.DisconnectCredential(userID, "sess-hash-1")
	for {
		if _, err := reader.ReadString('\n'); err != nil {
			break
		}
	}
}
