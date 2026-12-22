package ai

import (
	"bytes"
	"container/list"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"log/slog"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/pgvector/pgvector-go"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/media"
	_ "golang.org/x/image/webp"
	"google.golang.org/genai"
)

const (
	// EmbeddingDim is the Matryoshka output dimensionality stored in items.embedding vector(768).
	EmbeddingDim       = 768
	maxEmbedBatchSize  = 8
	maxEmbedImageBytes = 4 << 20
	queryCacheCapacity = 256
	queryPromptPrefix  = "task: search result | query: "
)

type queryCacheEntry struct {
	key string
	vec []float32
}

type queryVecCache struct {
	mu      sync.Mutex
	maxSize int
	items   map[string]*list.Element
	order   *list.List
}

func newQueryVecCache(maxSize int) *queryVecCache {
	return &queryVecCache{
		maxSize: maxSize,
		items:   make(map[string]*list.Element, maxSize),
		order:   list.New(),
	}
}

func (c *queryVecCache) get(key string) ([]float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		return nil, false
	}
	c.order.MoveToFront(el)
	src := el.Value.(queryCacheEntry).vec
	out := make([]float32, len(src))
	copy(out, src)
	return out, true
}

func (c *queryVecCache) set(key string, vec []float32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cp := make([]float32, len(vec))
	copy(cp, vec)
	if el, ok := c.items[key]; ok {
		el.Value = queryCacheEntry{key: key, vec: cp}
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(queryCacheEntry{key: key, vec: cp})
	c.items[key] = el
	for c.order.Len() > c.maxSize {
		back := c.order.Back()
		if back == nil {
			break
		}
		c.order.Remove(back)
		delete(c.items, back.Value.(queryCacheEntry).key)
	}
}

// EmbeddingModelName returns the configured embedding model identifier.
func (s *Service) EmbeddingModelName() string {
	return s.embeddingModel
}

// WakeEmbeddings signals the background embedding worker to process pending items.
func (s *Service) WakeEmbeddings() {
	if s.embedWakeCh == nil {
		return
	}
	select {
	case s.embedWakeCh <- struct{}{}:
	default:
	}
}

func validateEmbeddingVector(vals []float32) error {
	if len(vals) != EmbeddingDim {
		return fmt.Errorf("unexpected embedding dim: got %d, want %d", len(vals), EmbeddingDim)
	}
	for _, v := range vals {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return fmt.Errorf("embedding contains non-finite value")
		}
	}
	return nil
}

// buildItemEmbeddingText formats enriched item metadata for embedding.
// Per Gemini Embedding 2 documentation, task instructions MUST NOT be added to multimodal inputs.
func buildItemEmbeddingText(it db.Item) string {
	var parts []string
	if t := truncateRunes(it.Title, 200); t != "" {
		parts = append(parts, "Title: "+t)
	}
	if d := strings.TrimSpace(it.Domain); d != "" && d != "upload" {
		parts = append(parts, "Domain: "+d)
	}
	if k := strings.TrimSpace(it.Kind); k != "" {
		parts = append(parts, "Kind: "+k)
	}
	if tags := cleanTagList(it.Tags); len(tags) > 0 {
		parts = append(parts, "Tags: "+strings.Join(tags, ", "))
	}
	if sum := truncateRunes(it.AiSummary, 500); sum != "" {
		parts = append(parts, "Summary: "+sum)
	}
	if noteEN := truncateRunes(it.UserNoteEn, 500); noteEN != "" {
		parts = append(parts, "Note: "+noteEN)
	} else if note := truncateRunes(it.UserNote, 500); note != "" {
		parts = append(parts, "Note: "+note)
	}
	return strings.Join(parts, "\n")
}

func (s *Service) buildItemEmbedContent(it db.Item) *genai.Content {
	var parts []*genai.Part
	if txt := buildItemEmbeddingText(it); txt != "" {
		parts = append(parts, genai.NewPartFromText(txt))
	}
	if it.ThumbPath != "" && s.media != nil {
		if abs, err := s.media.SafeAbsPath(it.ThumbPath); err == nil {
			if f, oErr := os.Open(abs); oErr == nil {
				data, rErr := io.ReadAll(io.LimitReader(f, maxEmbedImageBytes+1))
				_ = f.Close()
				if rErr == nil && len(data) > 0 && len(data) <= maxEmbedImageBytes {
					if imgBytes, imgMIME, ok := prepareEmbedImageBytes(data, media.ImageMIMEType(it.ThumbPath)); ok {
						parts = append(parts, genai.NewPartFromBytes(imgBytes, imgMIME))
					}
				}
			}
		}
	}
	if len(parts) == 0 {
		return nil
	}
	return &genai.Content{Role: genai.RoleUser, Parts: parts}
}

// prepareEmbedImageBytes ensures inline images sent to Gemini Developer API's gemini-embedding-2
// use PNG or JPEG (AI Studio docs specify PNG/JPEG only for embedContent, whereas stored UI
// thumbnails are often lossless WebP).
func prepareEmbedImageBytes(data []byte, mime string) ([]byte, string, bool) {
	if mime == "image/jpeg" || mime == "image/png" {
		return data, mime, true
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, "", false
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err == nil && pngBuf.Len() <= maxEmbedImageBytes {
		return pngBuf.Bytes(), "image/png", true
	}
	var jpgBuf bytes.Buffer
	if err := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: 85}); err == nil && jpgBuf.Len() <= maxEmbedImageBytes {
		return jpgBuf.Bytes(), "image/jpeg", true
	}
	return nil, "", false
}

func embedConfig() *genai.EmbedContentConfig {
	dim := int32(EmbeddingDim)
	// gemini-embedding-2 does not support task_type and auto-normalizes truncated MRL dimensions.
	return &genai.EmbedContentConfig{
		OutputDimensionality: &dim,
	}
}

// EmbedQuery generates (or returns cached) 768-dim embedding for a text-only search query.
func (s *Service) EmbedQuery(ctx context.Context, rawQuery string) (pgvector.Vector, error) {
	if !s.Configured() || s.embeddingModel == "" {
		return pgvector.Vector{}, fmt.Errorf("embeddings not configured")
	}
	q := strings.ToLower(strings.Join(strings.Fields(truncateRunes(rawQuery, 200)), " "))
	if q == "" {
		return pgvector.Vector{}, fmt.Errorf("empty query")
	}
	cacheKey := s.embeddingModel + "|" + q
	if s.embedCache != nil {
		if cached, ok := s.embedCache.get(cacheKey); ok {
			return pgvector.NewVector(cached), nil
		}
	}

	client, err := s.getClient(ctx)
	if err != nil {
		return pgvector.Vector{}, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()

	resp, err := client.Models.EmbedContent(callCtx, s.embeddingModel, []*genai.Content{
		genai.NewContentFromText(queryPromptPrefix+q, genai.RoleUser),
	}, embedConfig())
	if err != nil {
		return pgvector.Vector{}, err
	}
	if resp == nil || len(resp.Embeddings) == 0 || resp.Embeddings[0] == nil {
		return pgvector.Vector{}, fmt.Errorf("empty embedding response")
	}
	vals := resp.Embeddings[0].Values
	if err := validateEmbeddingVector(vals); err != nil {
		return pgvector.Vector{}, err
	}
	if s.embedCache != nil {
		s.embedCache.set(cacheKey, vals)
	}
	return pgvector.NewVector(vals), nil
}

// StartEmbeddingWorker processes enriched items into 768-dim multimodal vectors in batches.
func (s *Service) StartEmbeddingWorker(ctx context.Context) {
	if !s.Configured() || s.embeddingModel == "" {
		slog.Info("gemini embedding worker idle (GEMINI_API_KEY or GEMINI_EMBEDDING_MODEL not set)")
		return
	}

	reap := func() {
		if s.queries == nil {
			return
		}
		n, err := s.queries.ReapStuckProcessingEmbeddings(ctx)
		if err != nil {
			slog.Warn("reap stuck processing embeddings failed", "err", err)
		} else if n > 0 {
			slog.Info("reaped stuck processing embeddings", "count", n)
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
		case <-s.embedWakeCh:
			select {
			case <-ctx.Done():
				return
			case <-time.After(3 * time.Second):
			}
			s.processEmbeddingBatch(ctx)
		case <-ticker.C:
			s.processEmbeddingBatch(ctx)
		}
	}
}

func (s *Service) processEmbeddingBatch(ctx context.Context) {
	if !s.Configured() || s.embeddingModel == "" || s.queries == nil {
		return
	}
	items, err := s.queries.ListPendingEmbeddingsForNextUser(ctx, maxEmbedBatchSize)
	if err != nil {
		slog.Warn("list pending embeddings failed", "err", err)
		return
	}
	if len(items) == 0 {
		return
	}

	ids := make([]uuid.UUID, 0, len(items))
	var validItems []db.Item
	var contents []*genai.Content
	for _, it := range items {
		c := s.buildItemEmbedContent(it)
		if c == nil {
			_ = s.queries.MarkItemEmbeddingStatus(ctx, db.MarkItemEmbeddingStatusParams{
				ID:              it.ID,
				EmbeddingStatus: "skipped",
			})
			continue
		}
		ids = append(ids, it.ID)
		validItems = append(validItems, it)
		contents = append(contents, c)
	}
	if len(validItems) == 0 {
		return
	}
	if err := s.queries.MarkEmbeddingsProcessing(ctx, ids); err != nil {
		slog.Warn("mark embeddings processing failed", "err", err)
		return
	}

	resetPending := func(target []db.Item) {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		for _, it := range target {
			if rErr := s.queries.ResetItemEmbeddingPending(cleanupCtx, it.ID); rErr != nil {
				slog.Warn("reset embedding pending failed", "item_id", it.ID, "err", rErr)
			}
		}
	}

	client, err := s.getClient(ctx)
	if err != nil {
		slog.Warn("gemini client init failed for embeddings", "err", err)
		resetPending(validItems)
		return
	}

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	resp, err := client.Models.EmbedContent(callCtx, s.embeddingModel, contents, embedConfig())
	cancel()

	var vectors [][]float32
	if err == nil && resp != nil && len(resp.Embeddings) == len(validItems) {
		vectors = make([][]float32, len(validItems))
		for i, emb := range resp.Embeddings {
			if emb == nil {
				vectors = nil
				break
			}
			if vErr := validateEmbeddingVector(emb.Values); vErr != nil {
				vectors = nil
				err = vErr
				break
			}
			vectors[i] = emb.Values
		}
	} else if err == nil {
		gotLen := 0
		if resp != nil {
			gotLen = len(resp.Embeddings)
		}
		err = fmt.Errorf("embedding batch count mismatch: got %d, want %d", gotLen, len(validItems))
	}

	if vectors == nil {
		if ctx.Err() != nil {
			slog.Info("embedding batch canceled during shutdown; resetting to pending", "count", len(validItems))
			resetPending(validItems)
			return
		}
		if isTransientEmbedError(err) {
			slog.Warn("transient gemini embedding batch failure; resetting to pending with backoff", "count", len(validItems), "err", err)
			resetPending(validItems)
			s.embedFailCount++
			backoff := time.Duration(min(s.embedFailCount*15, 180)) * time.Second
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			return
		}
		slog.Warn("gemini embedding batch failed, falling back to single-item", "count", len(validItems), "err", err)
		s.embedItemsIndividually(ctx, client, validItems, contents)
		return
	}

	s.embedFailCount = 0
	s.persistEmbeddings(ctx, validItems, vectors)
}

func isTransientEmbedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"429", "resource_exhausted", "quota", "rate limit",
		"500", "502", "503", "504", "unavailable", "internal error", "deadline exceeded",
		"401", "403", "unauthenticated", "permission_denied", "api key",
		"timeout", "connection refused", "connection reset", "eof", "temporary",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func (s *Service) resetItemPendingWithFreshCtx(baseCtx context.Context, id uuid.UUID) {
	wCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 5*time.Second)
	defer cancel()
	if err := s.queries.ResetItemEmbeddingPending(wCtx, id); err != nil {
		slog.Warn("reset item embedding pending failed", "item_id", id, "err", err)
	}
}

func (s *Service) markItemEmbedStatusWithFreshCtx(baseCtx context.Context, id uuid.UUID, status string) {
	wCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 5*time.Second)
	defer cancel()
	if err := s.queries.MarkItemEmbeddingStatus(wCtx, db.MarkItemEmbeddingStatusParams{
		ID:              id,
		EmbeddingStatus: status,
	}); err != nil {
		slog.Warn("mark item embedding status failed", "item_id", id, "status", status, "err", err)
	}
}

func (s *Service) embedItemsIndividually(ctx context.Context, client *genai.Client, items []db.Item, contents []*genai.Content) {
	okCount := 0
	anyTransient := false

	for i, it := range items {
		if ctx.Err() != nil {
			for _, rem := range items[i:] {
				s.resetItemPendingWithFreshCtx(ctx, rem.ID)
			}
			return
		}
		callCtx, cCancel := context.WithTimeout(ctx, 15*time.Second)
		resp, err := client.Models.EmbedContent(callCtx, s.embeddingModel, []*genai.Content{contents[i]}, embedConfig())
		cCancel()
		if ctx.Err() != nil {
			for _, rem := range items[i:] {
				s.resetItemPendingWithFreshCtx(ctx, rem.ID)
			}
			return
		}
		if err != nil && isTransientEmbedError(err) {
			slog.Warn("transient single item embedding failure; resetting batch remainder", "item_id", it.ID, "err", err)
			anyTransient = true
			for _, rem := range items[i:] {
				s.resetItemPendingWithFreshCtx(ctx, rem.ID)
			}
			break
		}
		if err != nil || resp == nil || len(resp.Embeddings) == 0 || resp.Embeddings[0] == nil {
			slog.Warn("single item embedding failed", "item_id", it.ID, "err", err)
			anyTransient = true
			if s.consumeEmbedRetryOnce(it.ID) {
				s.resetItemPendingWithFreshCtx(ctx, it.ID)
			} else {
				s.markItemEmbedStatusWithFreshCtx(ctx, it.ID, "failed")
			}
			continue
		}
		vals := resp.Embeddings[0].Values
		if vErr := validateEmbeddingVector(vals); vErr != nil {
			slog.Warn("invalid single item embedding", "item_id", it.ID, "err", vErr)
			s.markItemEmbedStatusWithFreshCtx(ctx, it.ID, "failed")
			continue
		}
		wCtx, wCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		sErr := s.saveSingleEmbedding(wCtx, it.ID, vals)
		wCancel()
		if sErr != nil {
			slog.Warn("persist single embedding failed", "item_id", it.ID, "err", sErr)
			s.resetItemPendingWithFreshCtx(ctx, it.ID)
			continue
		}
		okCount++
	}
	if anyTransient && okCount == 0 {
		s.embedFailCount++
		backoff := time.Duration(min(s.embedFailCount*15, 180)) * time.Second
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
	} else if okCount > 0 {
		s.embedFailCount = 0
	}
}

func (s *Service) persistEmbeddings(ctx context.Context, items []db.Item, vectors [][]float32) {
	saved := 0
	for i, it := range items {
		wCtx, wCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := s.saveSingleEmbedding(wCtx, it.ID, vectors[i])
		wCancel()
		if err != nil {
			slog.Warn("persist embedding failed", "item_id", it.ID, "err", err)
			s.resetItemPendingWithFreshCtx(ctx, it.ID)
			continue
		}
		saved++
	}
	slog.Info("gemini embedded items", "count", saved, "model", s.embeddingModel)
}

func (s *Service) saveSingleEmbedding(ctx context.Context, id uuid.UUID, vals []float32) error {
	if err := s.queries.SetItemEmbedding(ctx, db.SetItemEmbeddingParams{
		ID:             id,
		Embedding:      pgvector.NewVector(vals),
		EmbeddingModel: s.embeddingModel,
	}); err != nil {
		return err
	}
	s.clearEmbedRetryCount(id)
	return nil
}

// RunEmbeddingBackfill marks items missing/mismatched with the configured embedding model as pending
// and logs how many items were queued.
func (s *Service) RunEmbeddingBackfill(ctx context.Context) (int64, error) {
	if s.queries == nil || s.embeddingModel == "" {
		return 0, fmt.Errorf("embedding service not initialized")
	}
	return s.queries.ResetAllEmbeddingsPending(ctx, s.embeddingModel)
}
