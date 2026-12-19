package pool

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/shortid"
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
	pending, _ := s.Queries.CountPendingEnrichmentForUser(ctx, userID)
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
	return s.AI.SuggestInboxTriage(ctx, items, spaces)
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
		orig, err := q.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: mv.ItemID, UserID: userID})
		if err != nil {
			continue
		}
		if _, err := q.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: mv.TargetSpaceID, UserID: userID}); err != nil {
			continue
		}
		if _, err := q.MoveItemToSpaceAndSection(ctx, db.MoveItemToSpaceAndSectionParams{
			ID:           mv.ItemID,
			SpaceID:      mv.TargetSpaceID,
			SectionID:    uuid.NullUUID{},
			CanvasPlaced: false,
		}); err == nil {
			moved++
			touchedSpaces[orig.SpaceID] = struct{}{}
			touchedSpaces[mv.TargetSpaceID] = struct{}{}
		}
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
	if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: spaceID, UserID: userID}); err != nil {
		return nil, ErrNotFound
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
	return s.AI.BuildAutoOrganizePlan(ctx, filtered, sections)
}

func (s *Service) ApplyAutoOrganize(ctx context.Context, userID, spaceID uuid.UUID, plan ai.AutoOrganizePlan) (*ApplyAutoOrganizeResult, error) {
	if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: spaceID, UserID: userID}); err != nil {
		return nil, ErrNotFound
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	res := &ApplyAutoOrganizeResult{CreatedSectionIDs: []uuid.UUID{}}
	sectionByTitle := map[string]uuid.UUID{}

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
			if updated, err := q.UpdateSectionScoped(ctx, db.UpdateSectionScopedParams{
				ID:      *ps.ExistingID,
				SpaceID: spaceID,
				X:       &x,
				Y:       &y,
				Width:   &w,
				Height:  &h,
			}); err == nil {
				sectionByTitle[ps.Title] = updated.ID
				continue
			}
		}
		created, err := q.CreateSection(ctx, db.CreateSectionParams{
			ShortID: "sec_" + shortid.New(6),
			SpaceID: spaceID,
			Title:   secTitle,
			X:       ps.X,
			Y:       ps.Y,
			Width:   secW,
			Height:  secH,
			Color:   secColor,
			ZIndex:  0,
		})
		if err == nil {
			sectionByTitle[ps.Title] = created.ID
			res.CreatedSectionIDs = append(res.CreatedSectionIDs, created.ID)
		}
	}

	for _, pl := range plan.Placements {
		secNull := uuid.NullUUID{}
		if id, ok := sectionByTitle[pl.SectionTitle]; ok {
			secNull = uuid.NullUUID{UUID: id, Valid: true}
		} else if pl.SectionID != nil && *pl.SectionID != uuid.Nil {
			if sec, sErr := q.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: *pl.SectionID, UserID: userID}); sErr == nil && sec.SpaceID == spaceID {
				secNull = uuid.NullUUID{UUID: sec.ID, Valid: true}
			}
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
		}); err == nil {
			res.UpdatedItems++
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	s.publishSpaceEvent(ctx, spaceID, userID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: spaceID.String()})
	s.publishSpaceEvent(ctx, spaceID, userID, events.Event{Topic: events.TopicItemsChanged, SpaceID: spaceID.String()})
	return res, nil
}
