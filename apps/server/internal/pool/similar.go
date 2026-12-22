package pool

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

const (
	defaultSimilarLimit = int32(8)
	maxSimilarLimit     = int32(30)
	defaultMinSim       = 0.35
)

// SimilarItem pairs a readable saved item with its cosine similarity score (0..1).
type SimilarItem struct {
	Item            db.Item
	SpaceName       string
	SpaceShortID    string
	Similarity      float64
	SameOwner       bool
	IsNearDuplicate bool
}

// FindSimilarItems returns visually and semantically similar references for the given item,
// scoped to spaces readable by userID and matching the source item's embedding model.
// If the item exists and is readable but not yet embedded, an empty slice is returned.
func (s *Service) FindSimilarItems(ctx context.Context, userID, itemID uuid.UUID, limit int32, minSimilarity float64) ([]SimilarItem, error) {
	return s.findSimilarItemsFiltered(ctx, userID, itemID, nil, limit, minSimilarity)
}

func (s *Service) findSimilarItemsFiltered(ctx context.Context, userID, itemID uuid.UUID, createdBy *uuid.UUID, limit int32, minSimilarity float64) ([]SimilarItem, error) {
	if s.Pool == nil {
		return nil, ErrUnavailable
	}
	if limit <= 0 {
		limit = defaultSimilarLimit
	} else if limit > maxSimilarLimit {
		limit = maxSimilarLimit
	}
	if math.IsNaN(minSimilarity) || minSimilarity < 0 {
		minSimilarity = 0
	} else if minSimilarity > 1 {
		minSimilarity = 1
	}

	target, err := s.Queries.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{
		ID:     itemID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if target.Item.EmbeddingStatus != "done" || target.Item.Embedding == nil {
		return []SimilarItem{}, nil
	}

	embeddingModel := ""
	if s.AI != nil {
		embeddingModel = s.AI.EmbeddingModelName()
	}
	if embeddingModel != "" && target.Item.EmbeddingModel != embeddingModel {
		return []SimilarItem{}, nil
	}
	queryModel := target.Item.EmbeddingModel
	if queryModel == "" {
		return []SimilarItem{}, nil
	}

	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() {
		rbCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = tx.Rollback(rbCtx)
	}()

	if _, err := tx.Exec(ctx, "SET LOCAL hnsw.iterative_scan = relaxed_order"); err != nil {
		return nil, fmt.Errorf("set iterative_scan: %w", err)
	}

	params := db.FindSimilarItemsForUserParams{
		ItemID:          itemID,
		UserID:          userID,
		EmbeddingModel:  queryModel,
		TargetEmbedding: *target.Item.Embedding,
		MinSimilarity:   minSimilarity,
		LimitCount:      limit,
	}
	if createdBy != nil && *createdBy != uuid.Nil {
		params.CreatedBy = uuid.NullUUID{UUID: *createdBy, Valid: true}
	}

	rows, err := s.Queries.WithTx(tx).FindSimilarItemsForUser(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	dupThreshold := NearDuplicateThreshold(target.Item.Kind)
	out := make([]SimilarItem, 0, len(rows))
	for _, r := range rows {
		sameOwner := r.Item.CreatedBy == userID
		out = append(out, SimilarItem{
			Item:            r.Item,
			SpaceName:       r.SpaceName,
			SpaceShortID:    r.SpaceShortID,
			Similarity:      r.Similarity,
			SameOwner:       sameOwner,
			IsNearDuplicate: sameOwner && r.Similarity >= dupThreshold,
		})
	}
	return out, nil
}
