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

func TestEventsStreamRequiresAuth(t *testing.T) {
	srv := &Server{Events: events.NewBroker()}
	defer srv.Events.Close()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/events", nil)
	rec := httptest.NewRecorder()
	srv.handleEventsStream(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestEventsStreamDeliversEventsAndExitsOnBrokerClose(t *testing.T) {
	broker := events.NewBroker()
	srv := &Server{Events: broker}
	userID := uuid.New()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := auth.WithUser(r.Context(), &db.User{ID: userID}, auth.SourceSession)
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

	reader := bufio.NewReader(resp.Body)
	firstLine, err := reader.ReadString('\n')
	if err != nil || strings.TrimSpace(firstLine) != ": connected" {
		t.Fatalf("first SSE line = %q (err=%v), want ': connected'", firstLine, err)
	}
	_, _ = reader.ReadString('\n') // blank separator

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

	// Closing broker must terminate the open SSE stream promptly.
	broker.Close()
	for {
		if _, err := reader.ReadString('\n'); err != nil {
			break
		}
	}
}
