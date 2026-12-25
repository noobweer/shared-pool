package pool

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/pgvector/pgvector-go"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

const (
	SearchModeAuto     = "auto"
	SearchModeLexical  = "lexical"
	SearchModeSemantic = "semantic"
	SearchModeHybrid   = "hybrid"

	rrfK                    = 60.0
	defaultHybridCandidates = int32(100)
	maxHybridCandidates     = int32(200)
)

// ListItemsResult holds search results together with the effective search mode used.
type ListItemsResult struct {
	Items      []db.ListItemsRow
	SearchMode string
}

// NormalizeSearchMode returns one of auto, lexical, or semantic (defaulting to auto).
func NormalizeSearchMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case SearchModeLexical:
		return SearchModeLexical
	case SearchModeSemantic:
		return SearchModeSemantic
	default:
		return SearchModeAuto
	}
}

func clampLimitOffset(limit, offset int32) (int32, int32) {
	if limit <= 0 {
		limit = 60
	} else if limit > 200 {
		limit = 200
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

const maxFilterTags = 10

// normalizeFilterTags sanitizes and deduplicates tag filters while keeping the
// legacy single-tag field working alongside multi-tag filtering.
func normalizeFilterTags(f ListItemsFilter) []string {
	seen := make(map[string]struct{}, min(len(f.Tags)+1, maxFilterTags))
	out := make([]string, 0, min(len(f.Tags)+1, maxFilterTags))
	add := func(raw string) {
		if len(out) >= maxFilterTags {
			return
		}
		t := ai.SanitizeTag(raw)
		if t == "" {
			return
		}
		if _, dup := seen[t]; dup {
			return
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	add(f.Tag)
	for _, raw := range f.Tags {
		add(raw)
	}
	return out
}

func (s *Service) buildListItemsParams(f ListItemsFilter, limit, offset int32) db.ListItemsParams {
	params := db.ListItemsParams{
		UserID:      f.UserID,
		LimitCount:  limit,
		OffsetCount: offset,
		Tags:        normalizeFilterTags(f),
	}
	if f.SpaceID != nil && *f.SpaceID != uuid.Nil {
		params.SpaceID = uuid.NullUUID{UUID: *f.SpaceID, Valid: true}
	}
	if k := strings.TrimSpace(f.Kind); k != "" {
		params.Kind = &k
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		params.Query = &q
	}
	return params
}

func (s *Service) canRunSemanticSearch() bool {
	return s.Pool != nil && s.AI != nil && s.AI.Configured() && s.AI.EmbeddingModelName() != ""
}

// searchSemanticTx runs vector search inside a short read-only transaction with
// hnsw.iterative_scan = relaxed_order so filtered queries do not underfill.
func (s *Service) searchSemanticTx(ctx context.Context, f ListItemsFilter, queryVec pgvector.Vector, limit int32) ([]db.ListItemsRow, error) {
	if s.Pool == nil {
		return nil, fmt.Errorf("db pool unavailable")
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

	params := db.SearchItemsSemanticParams{
		UserID:         f.UserID,
		QueryEmbedding: queryVec,
		EmbeddingModel: s.AI.EmbeddingModelName(),
		LimitCount:     limit,
		Tags:           normalizeFilterTags(f),
	}
	if f.SpaceID != nil && *f.SpaceID != uuid.Nil {
		params.SpaceID = uuid.NullUUID{UUID: *f.SpaceID, Valid: true}
	}
	if k := strings.TrimSpace(f.Kind); k != "" {
		params.Kind = &k
	}

	rows, err := s.Queries.WithTx(tx).SearchItemsSemantic(ctx, params)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	out := make([]db.ListItemsRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, db.ListItemsRow{
			Item:         r.Item,
			SpaceName:    r.SpaceName,
			SpaceShortID: r.SpaceShortID,
		})
	}
	return out, nil
}

// SearchItems executes lexical, semantic, or Reciprocal Rank Fusion (RRF) hybrid search.
// It gracefully degrades to lexical search if embeddings are unconfigured, time out, or fail.
func (s *Service) SearchItems(ctx context.Context, f ListItemsFilter) (ListItemsResult, error) {
	limit, offset := clampLimitOffset(f.Limit, f.Offset)
	q := strings.TrimSpace(f.Query)
	mode := NormalizeSearchMode(f.Mode)

	if q == "" || mode == SearchModeLexical || !s.canRunSemanticSearch() || int64(offset)+int64(limit) > int64(maxHybridCandidates) {
		rows, err := s.Queries.ListItems(ctx, s.buildListItemsParams(f, limit, offset))
		if err != nil {
			return ListItemsResult{}, err
		}
		return ListItemsResult{Items: rows, SearchMode: SearchModeLexical}, nil
	}

	candidateLimit := max(defaultHybridCandidates, offset+limit)
	if candidateLimit > maxHybridCandidates {
		candidateLimit = maxHybridCandidates
	}

	if mode == SearchModeSemantic {
		queryVec, err := s.AI.EmbedQuery(ctx, q)
		if err != nil {
			slog.Warn("semantic query embed failed; falling back to lexical", "err", err)
			rows, lErr := s.Queries.ListItems(ctx, s.buildListItemsParams(f, limit, offset))
			if lErr != nil {
				return ListItemsResult{}, lErr
			}
			return ListItemsResult{Items: rows, SearchMode: SearchModeLexical}, nil
		}
		semRows, err := s.searchSemanticTx(ctx, f, queryVec, candidateLimit)
		if err != nil {
			slog.Warn("semantic vector search failed; falling back to lexical", "err", err)
			rows, lErr := s.Queries.ListItems(ctx, s.buildListItemsParams(f, limit, offset))
			if lErr != nil {
				return ListItemsResult{}, lErr
			}
			return ListItemsResult{Items: rows, SearchMode: SearchModeLexical}, nil
		}
		return ListItemsResult{
			Items:      sliceRows(semRows, offset, limit),
			SearchMode: SearchModeSemantic,
		}, nil
	}

	// Auto mode: run lexical and semantic retrieval concurrently and fuse via RRF.
	var (
		lexRows []db.ListItemsRow
		lexErr  error
		semRows []db.ListItemsRow
		semErr  error
		wg      sync.WaitGroup
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		lexRows, lexErr = s.Queries.ListItems(ctx, s.buildListItemsParams(f, candidateLimit, 0))
	}()
	go func() {
		defer wg.Done()
		queryVec, err := s.AI.EmbedQuery(ctx, q)
		if err != nil {
			semErr = err
			return
		}
		semRows, semErr = s.searchSemanticTx(ctx, f, queryVec, candidateLimit)
	}()
	wg.Wait()

	if lexErr != nil {
		return ListItemsResult{}, lexErr
	}
	if semErr != nil {
		slog.Warn("hybrid semantic branch failed; falling back to lexical", "err", semErr)
		return ListItemsResult{
			Items:      sliceRows(lexRows, offset, limit),
			SearchMode: SearchModeLexical,
		}, nil
	}
	if len(semRows) == 0 {
		return ListItemsResult{
			Items:      sliceRows(lexRows, offset, limit),
			SearchMode: SearchModeLexical,
		}, nil
	}

	merged := MergeRRF(lexRows, semRows, rrfK)
	return ListItemsResult{
		Items:      sliceRows(merged, offset, limit),
		SearchMode: SearchModeHybrid,
	}, nil
}

// MergeRRF fuses lexical and semantic ranked lists using Reciprocal Rank Fusion:
// score(d) = sum(1 / (k + rank_i(d))) with 1-based ranks.
func MergeRRF(lexRows, semRows []db.ListItemsRow, k float64) []db.ListItemsRow {
	if k <= 0 {
		k = rrfK
	}
	type entry struct {
		row     db.ListItemsRow
		score   float64
		lexRank int // -1 if absent
	}
	byID := make(map[uuid.UUID]*entry, len(lexRows)+len(semRows))
	seenLex := make(map[uuid.UUID]struct{}, len(lexRows))
	for _, r := range lexRows {
		if _, dup := seenLex[r.Item.ID]; dup {
			continue
		}
		rank := len(seenLex)
		seenLex[r.Item.ID] = struct{}{}
		byID[r.Item.ID] = &entry{
			row:     r,
			score:   1.0 / (k + float64(rank+1)),
			lexRank: rank,
		}
	}
	seenSem := make(map[uuid.UUID]struct{}, len(semRows))
	for _, r := range semRows {
		if _, dup := seenSem[r.Item.ID]; dup {
			continue
		}
		rank := len(seenSem)
		seenSem[r.Item.ID] = struct{}{}
		if e, ok := byID[r.Item.ID]; ok {
			e.score += 1.0 / (k + float64(rank+1))
		} else {
			byID[r.Item.ID] = &entry{
				row:     r,
				score:   1.0 / (k + float64(rank+1)),
				lexRank: -1,
			}
		}
	}
	list := make([]*entry, 0, len(byID))
	for _, e := range byID {
		list = append(list, e)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].score != list[j].score {
			return list[i].score > list[j].score
		}
		if (list[i].lexRank >= 0) != (list[j].lexRank >= 0) {
			return list[i].lexRank >= 0
		}
		if list[i].lexRank >= 0 && list[j].lexRank >= 0 && list[i].lexRank != list[j].lexRank {
			return list[i].lexRank < list[j].lexRank
		}
		ti := list[i].row.Item.CreatedAt
		tj := list[j].row.Item.CreatedAt
		if !ti.Equal(tj) {
			return ti.After(tj)
		}
		return list[i].row.Item.ID.String() < list[j].row.Item.ID.String()
	})
	out := make([]db.ListItemsRow, len(list))
	for i, e := range list {
		out[i] = e.row
	}
	return out
}

func sliceRows(rows []db.ListItemsRow, offset, limit int32) []db.ListItemsRow {
	start := int(offset)
	if start >= len(rows) {
		return []db.ListItemsRow{}
	}
	end := min(len(rows), start+int(limit))
	return rows[start:end]
}
