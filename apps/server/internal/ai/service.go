package ai

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/media"
	"google.golang.org/genai"
)

type Service struct {
	apiKey         string
	model          string
	embeddingModel string
	media          *media.Store
	queries        *db.Queries
	events         events.Publisher

	wakeCh    chan struct{}
	mu        sync.RWMutex
	client    *genai.Client
	failCount int
}

func NewService(apiKey, model, embeddingModel string, mediaStore *media.Store, queries *db.Queries) *Service {
	if model == "" {
		model = "gemini-flash-lite-latest"
	}
	return &Service{
		apiKey:         strings.TrimSpace(apiKey),
		model:          model,
		embeddingModel: embeddingModel,
		media:          mediaStore,
		queries:        queries,
		wakeCh:         make(chan struct{}, 1),
	}
}

func (s *Service) SetEvents(pub events.Publisher) {
	s.events = pub
}

func (s *Service) Configured() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.apiKey != ""
}

func (s *Service) ModelName() string {
	return s.model
}

func (s *Service) Wake() {
	select {
	case s.wakeCh <- struct{}{}:
	default:
	}
}

func (s *Service) getClient(ctx context.Context) (*genai.Client, error) {
	s.mu.RLock()
	if s.client != nil {
		c := s.client
		s.mu.RUnlock()
		return c, nil
	}
	key := s.apiKey
	s.mu.RUnlock()

	if key == "" {
		return nil, fmt.Errorf("GEMINI_API_KEY not configured")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		return s.client, nil
	}
	c, err := genai.NewClient(ctx, &genai.ClientConfig{
		APIKey:  key,
		Backend: genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{
			APIVersion: "v1beta",
		},
	})
	if err != nil {
		return nil, err
	}
	s.client = c
	return c, nil
}

// StartWorker runs a low-RPM debounced background batcher isolated per user with stuck-job reaping & backoff.
func (s *Service) StartWorker(ctx context.Context) {
	if !s.Configured() {
		slog.Info("gemini ai worker idle (GEMINI_API_KEY not set)")
		return
	}

	if s.queries != nil {
		_ = s.queries.ReapStuckProcessingItems(ctx)
	}

	ticker := time.NewTicker(15 * time.Second)
	reaper := time.NewTicker(2 * time.Minute)
	defer ticker.Stop()
	defer reaper.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-reaper.C:
			if s.queries != nil {
				_ = s.queries.ReapStuckProcessingItems(ctx)
			}
		case <-s.wakeCh:
			select {
			case <-ctx.Done():
				return
			case <-time.After(6 * time.Second):
			}
			s.processBatch(ctx)
		case <-ticker.C:
			s.processBatch(ctx)
		}
	}
}
