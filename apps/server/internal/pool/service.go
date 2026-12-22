package pool

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
)

const (
	maxTagRunes       = 32
	maxTagsPerItem    = 20
	shortIDMaxRetries = 5
)

var (
	ErrNotFound     = errors.New("not found")
	ErrInvalidInput = errors.New("invalid input")
	ErrForbidden    = errors.New("forbidden")
	ErrUnavailable  = errors.New("service unavailable")
)

// Service encapsulates all domain workflows for items, spaces, canvas sections,
// and AI actions shared across HTTP API, MCP, and Telegram delivery layers.
type Service struct {
	Pool      *pgxpool.Pool
	Queries   *db.Queries
	Extractor *extract.Extractor
	Media     *media.Store
	AI        *ai.Service
	Events    events.Publisher
}

func NewService(dbPool *pgxpool.Pool, q *db.Queries, ext *extract.Extractor, m *media.Store, aiSvc *ai.Service) *Service {
	return &Service{
		Pool:      dbPool,
		Queries:   q,
		Extractor: ext,
		Media:     m,
		AI:        aiSvc,
	}
}

func (s *Service) SetEvents(pub events.Publisher) {
	s.Events = pub
}

func (s *Service) Ping(ctx context.Context) error {
	if s.Pool == nil {
		return nil
	}
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.Pool.Ping(pingCtx)
}

func (s *Service) publishSpaceEvent(ctx context.Context, spaceID, fallbackUserID uuid.UUID, ev events.Event) {
	if s.Events == nil {
		return
	}
	events.PublishToSpace(ctx, s.Queries, s.Events, spaceID, fallbackUserID, ev)
}

func (s *Service) publishUserEvent(userID uuid.UUID, ev events.Event) {
	if s.Events == nil || userID == uuid.Nil {
		return
	}
	s.Events.Publish([]uuid.UUID{userID}, ev)
}

// NormalizeTags enforces strict lowercase ASCII kebab-case tags (^[a-z0-9][a-z0-9-]{0,31}$),
// deduplicates, and caps total tags per item so untrusted input cannot poison prompts or DB rows.
func NormalizeTags(tags []string) []string {
	seen := make(map[string]bool, min(len(tags), maxTagsPerItem))
	out := make([]string, 0, min(len(tags), maxTagsPerItem))
	for _, t := range tags {
		c := sanitizeTag(t)
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
			if len(out) >= maxTagsPerItem {
				break
			}
		}
	}
	return out
}

func sanitizeTag(raw string) string {
	s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "#"))
	var b strings.Builder
	b.Grow(min(len(s), maxTagRunes))
	prevDash := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r == '-' || r == '_' || r == ' ':
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
		if b.Len() >= maxTagRunes {
			break
		}
	}
	return strings.TrimRight(b.String(), "-")
}
