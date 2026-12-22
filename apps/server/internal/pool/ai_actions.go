package pool

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
)

type AIStatusResult struct {
	Configured   bool
	Model        string
	PendingCount int32
}

type TriageMove struct {
	ItemID        uuid.UUID
	TargetSpaceID uuid.UUID
}

type ApplyAutoOrganizeResult struct {
	CreatedSectionIDs []uuid.UUID
	UpdatedItems      int
}

func (s *Service) AIStatus(ctx context.Context, userID uuid.UUID) AIStatusResult {
	pending, err := s.Queries.CountPendingEnrichmentForUser(ctx, userID)
	if err != nil {
		slog.Warn("count pending enrichment failed", "user_id", userID, "err", err)
	}
	res := AIStatusResult{PendingCount: pending}
	if s.AI != nil {
		res.Configured = s.AI.Configured()
		res.Model = s.AI.ModelName()
	}
	return res
}

func (s *Service) PreviewInboxTriage(ctx context.Context, userID uuid.UUID) ([]ai.TriageSuggestion, string, error) {
	if s.AI == nil {
		return nil, "", ErrUnavailable
	}
	inbox, err := s.Queries.GetInboxSpace(ctx, userID)
	if err != nil {
		return nil, "", ErrNotFound
	}
	items, err := s.Queries.ListItemsBySpaceRaw(ctx, inbox.ID)
	if err != nil {
		return nil, "", err
	}
	spaces, err := s.Queries.ListWritableSpacesForUser(ctx, userID)
	if err != nil {
		return nil, "", err
	}
	if len(items) > 30 {
		items = items[:30]
	}
	var centroids []ai.SpaceCentroid
	if model := s.AI.EmbeddingModelName(); model != "" {
		rows, err := s.Queries.ComputeSpaceEmbeddingCentroids(ctx, db.ComputeSpaceEmbeddingCentroidsParams{
			UserID:         userID,
			EmbeddingModel: model,
		})
		if err != nil {
			slog.Warn("compute space centroids failed; continuing without centroids", "err", err)
		} else {
			centroids = make([]ai.SpaceCentroid, 0, len(rows))
			for _, r := range rows {
				if len(r.Centroid.Slice()) != ai.EmbeddingDim {
					continue
				}
				centroids = append(centroids, ai.SpaceCentroid{
					SpaceID:   r.SpaceID,
					SpaceName: r.SpaceName,
					ItemCount: r.ItemCount,
					Centroid:  r.Centroid.Slice(),
				})
			}
		}
	}
	return s.AI.SuggestInboxTriageWithCentroids(ctx, items, spaces, centroids)
}

func (s *Service) ApplyInboxTriage(ctx context.Context, userID uuid.UUID, moves []TriageMove) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	moved := 0
	touchedSpaces := make(map[uuid.UUID]struct{})
	for _, mv := range moves {
		movedRow, err := q.MoveItemToSpaceForUser(ctx, db.MoveItemToSpaceForUserParams{
			ID:            mv.ItemID,
			TargetSpaceID: mv.TargetSpaceID,
			UserID:        userID,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return 0, fmt.Errorf("move item %s: %w", mv.ItemID, err)
		}
		moved++
		touchedSpaces[movedRow.OldSpaceID] = struct{}{}
		touchedSpaces[movedRow.NewSpaceID] = struct{}{}
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	for spID := range touchedSpaces {
		s.publishSpaceEvent(ctx, spID, userID, events.Event{Topic: events.TopicItemsChanged, SpaceID: spID.String()})
	}
	return moved, nil
}

func (s *Service) PreviewAutoOrganize(ctx context.Context, userID, spaceID uuid.UUID, onlyUnplaced bool) (*ai.AutoOrganizePlan, error) {
	if s.AI == nil {
		return nil, ErrUnavailable
	}
	if _, err := s.Queries.GetSpaceWritable(ctx, db.GetSpaceWritableParams{ID: spaceID, UserID: userID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	allItems, err := s.Queries.ListItemsBySpaceRaw(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	filtered := make([]db.Item, 0, len(allItems))
	for _, it := range allItems {
		if onlyUnplaced && it.CanvasPlaced {
			continue
		}
		filtered = append(filtered, it)
	}
	sections, err := s.Queries.ListSectionsBySpace(ctx, spaceID)
	if err != nil {
		return nil, err
	}
	return s.AI.BuildAutoOrganizePlan(ctx, filtered, sections, onlyUnplaced)
}

func (s *Service) ApplyAutoOrganize(ctx context.Context, userID, spaceID uuid.UUID, plan ai.AutoOrganizePlan) (*ApplyAutoOrganizeResult, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	if _, err := q.GetSpaceWritable(ctx, db.GetSpaceWritableParams{ID: spaceID, UserID: userID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	res := &ApplyAutoOrganizeResult{CreatedSectionIDs: []uuid.UUID{}}
	sectionByTitle := map[string]uuid.UUID{}
	normalizeTitle := func(t string) string { return strings.ToLower(strings.TrimSpace(t)) }

	for _, ps := range plan.Sections {
		secW := ps.Width
		if secW < 240 {
			secW = 640
		}
		secH := ps.Height
		if secH < 180 {
			secH = 420
		}
		secTitle := strings.TrimSpace(ps.Title)
		if secTitle == "" {
			secTitle = "Section"
		}
		secColor := strings.TrimSpace(ps.Color)
		if secColor == "" {
			secColor = "neutral"
		}
		if ps.ExistingID != nil && *ps.ExistingID != uuid.Nil {
			x, y, w, h := ps.X, ps.Y, secW, secH
			updated, err := q.UpdateSectionScoped(ctx, db.UpdateSectionScopedParams{
				ID:      *ps.ExistingID,
				SpaceID: spaceID,
				X:       &x,
				Y:       &y,
				Width:   &w,
				Height:  &h,
			})
			if err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil, fmt.Errorf("%w: existing section %s not found in space", ErrInvalidInput, *ps.ExistingID)
				}
				return nil, fmt.Errorf("update section %s: %w", *ps.ExistingID, err)
			}
			sectionByTitle[normalizeTitle(ps.Title)] = updated.ID
			continue
		}
		created, err := createSectionWithRetry(ctx, q, db.CreateSectionParams{
			SpaceID: spaceID,
			Title:   secTitle,
			X:       ps.X,
			Y:       ps.Y,
			Width:   secW,
			Height:  secH,
			Color:   secColor,
			ZIndex:  0,
		})
		if err != nil {
			return nil, fmt.Errorf("create section %q: %w", secTitle, err)
		}
		sectionByTitle[normalizeTitle(ps.Title)] = created.ID
		res.CreatedSectionIDs = append(res.CreatedSectionIDs, created.ID)
	}

	for _, pl := range plan.Placements {
		secNull := uuid.NullUUID{}
		if id, ok := sectionByTitle[normalizeTitle(pl.SectionTitle)]; ok {
			secNull = uuid.NullUUID{UUID: id, Valid: true}
		} else if pl.SectionID != nil && *pl.SectionID != uuid.Nil {
			sec, sErr := q.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: *pl.SectionID, UserID: userID})
			if sErr != nil {
				if errors.Is(sErr, pgx.ErrNoRows) {
					return nil, fmt.Errorf("%w: target section %s not found", ErrInvalidInput, *pl.SectionID)
				}
				return nil, fmt.Errorf("lookup section %s: %w", *pl.SectionID, sErr)
			}
			if sec.SpaceID != spaceID {
				return nil, fmt.Errorf("%w: target section belongs to a different space", ErrInvalidInput)
			}
			secNull = uuid.NullUUID{UUID: sec.ID, Valid: true}
		}
		w := pl.Width
		if w < 180 {
			w = 280
		}
		if _, err := q.UpdateItemCanvasPlacementScoped(ctx, db.UpdateItemCanvasPlacementScopedParams{
			ID:           pl.ItemID,
			SpaceID:      spaceID,
			SectionID:    secNull,
			CanvasPlaced: true,
			CanvasX:      pl.X,
			CanvasY:      pl.Y,
			CanvasW:      w,
		}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return nil, fmt.Errorf("place item %s: %w", pl.ItemID, err)
		}
		res.UpdatedItems++
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	s.publishSpaceEvent(ctx, spaceID, userID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: spaceID.String()})
	s.publishSpaceEvent(ctx, spaceID, userID, events.Event{Topic: events.TopicItemsChanged, SpaceID: spaceID.String()})
	return res, nil
}
