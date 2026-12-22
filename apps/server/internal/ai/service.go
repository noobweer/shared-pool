package ai

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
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

	wakeCh           chan struct{}
	embedWakeCh      chan struct{}
	mu               sync.RWMutex
	client           *genai.Client
	failCount        int
	embedFailCount   int
	retryCounts      map[uuid.UUID]int
	embedRetryCounts map[uuid.UUID]int
	embedCache       *queryVecCache
}

func NewService(apiKey, model, embeddingModel string, mediaStore *media.Store, queries *db.Queries) *Service {
	if model == "" {
		model = "gemini-flash-lite-latest"
	}
	return &Service{
		apiKey:           strings.TrimSpace(apiKey),
		model:            model,
		embeddingModel:   strings.TrimSpace(embeddingModel),
		media:            mediaStore,
		queries:          queries,
		wakeCh:           make(chan struct{}, 1),
		embedWakeCh:      make(chan struct{}, 1),
		retryCounts:      make(map[uuid.UUID]int),
		embedRetryCounts: make(map[uuid.UUID]int),
		embedCache:       newQueryVecCache(queryCacheCapacity),
	}
}

func (s *Service) consumeRetryOnce(id uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retryCounts == nil {
		s.retryCounts = make(map[uuid.UUID]int)
	}
	if s.retryCounts[id] < 1 {
		s.retryCounts[id]++
		return true
	}
	delete(s.retryCounts, id)
	return false
}

func (s *Service) clearRetryCount(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.retryCounts, id)
}

func (s *Service) consumeEmbedRetryOnce(id uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.embedRetryCounts == nil {
		s.embedRetryCounts = make(map[uuid.UUID]int)
	}
	if s.embedRetryCounts[id] < 1 {
		s.embedRetryCounts[id]++
		return true
	}
	delete(s.embedRetryCounts, id)
	return false
}

func (s *Service) clearEmbedRetryCount(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.embedRetryCounts, id)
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
	c, err := genai.NewClient(context.Background(), &genai.ClientConfig{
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

	reap := func() {
		if s.queries == nil {
			return
		}
		n, err := s.queries.ReapStuckProcessingItems(ctx)
		if err != nil {
			slog.Warn("reap stuck processing items failed", "err", err)
		} else if n > 0 {
			slog.Info("reaped stuck processing items", "count", n)
		}
	}

	reap()

	var reaperWG sync.WaitGroup
	reaperWG.Add(1)
	go func() {
		defer reaperWG.Done()
		reaper := time.NewTicker(2 * time.Minute)
		defer reaper.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-reaper.C:
				reap()
			}
		}
	}()
	defer reaperWG.Wait()

	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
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
