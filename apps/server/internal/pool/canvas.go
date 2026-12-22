package pool

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/shortid"
)

type CreateSectionInput struct {
	UserID  uuid.UUID
	SpaceID uuid.UUID
	Title   string
	X       float64
	Y       float64
	Width   float64
	Height  float64
	Color   string
}

type UpdateSectionInput struct {
	UserID    uuid.UUID
	SectionID uuid.UUID
	Title     *string
	X         *float64
	Y         *float64
	Width     *float64
	Height    *float64
	Color     *string
	ZIndex    *int32
}

type CanvasItemMove struct {
	ID           uuid.UUID
	SectionID    *uuid.UUID
	CanvasPlaced bool
	CanvasX      float64
	CanvasY      float64
	CanvasW      float64
}

type CanvasSectionMove struct {
	ID     uuid.UUID
	X      float64
	Y      float64
	Width  float64
	Height float64
}

type BatchCanvasResult struct {
	UpdatedItems    int
	UpdatedSections int
}

func (s *Service) ListSections(ctx context.Context, userID, spaceID uuid.UUID) ([]db.Section, error) {
	if _, err := s.Queries.GetSpaceReadable(ctx, db.GetSpaceReadableParams{ID: spaceID, UserID: userID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return s.Queries.ListSectionsBySpace(ctx, spaceID)
}

func (s *Service) GetSectionByRef(ctx context.Context, userID uuid.UUID, rawRef string) (db.Section, error) {
	cleaned := stripPoolPrefix(rawRef)
	if uid, err := uuid.Parse(cleaned); err == nil {
		sec, err := s.Queries.GetSectionForUser(ctx, db.GetSectionForUserParams{ID: uid, UserID: userID})
		if err == nil {
			return sec, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return db.Section{}, err
		}
	}
	sec, err := s.Queries.GetSectionByShortIDForUser(ctx, db.GetSectionByShortIDForUserParams{ShortID: cleaned, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Section{}, ErrNotFound
		}
		return db.Section{}, err
	}
	return sec, nil
}

func (s *Service) ListItemsBySection(ctx context.Context, userID, sectionID uuid.UUID) ([]db.ListItemsBySectionForUserRow, error) {
	return s.Queries.ListItemsBySectionForUser(ctx, db.ListItemsBySectionForUserParams{
		SectionID: uuid.NullUUID{UUID: sectionID, Valid: true},
		UserID:    userID,
	})
}

func (s *Service) CreateSection(ctx context.Context, in CreateSectionInput) (db.Section, error) {
	if _, err := s.Queries.GetSpaceWritable(ctx, db.GetSpaceWritableParams{ID: in.SpaceID, UserID: in.UserID}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Section{}, ErrNotFound
		}
		return db.Section{}, err
	}
	w := in.Width
	if w < 240 {
		w = 640
	}
	h := in.Height
	if h < 180 {
		h = 420
	}
	color := strings.TrimSpace(in.Color)
	if color == "" {
		color = "neutral"
	}
	row, err := createSectionWithRetry(ctx, s.Queries, db.CreateSectionParams{
		SpaceID: in.SpaceID,
		Title:   strings.TrimSpace(in.Title),
		X:       in.X,
		Y:       in.Y,
		Width:   w,
		Height:  h,
		Color:   color,
		ZIndex:  0,
	})
	if err != nil {
		return db.Section{}, err
	}
	s.publishSpaceEvent(ctx, row.SpaceID, in.UserID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: row.SpaceID.String()})
	return row, nil
}

func createSectionWithRetry(ctx context.Context, q *db.Queries, params db.CreateSectionParams) (db.Section, error) {
	var lastErr error
	for range shortIDMaxRetries {
		params.ShortID = "sec_" + shortid.New(6)
		row, err := q.CreateSection(ctx, params)
		if err == nil {
			return row, nil
		}
		if !auth.IsUniqueViolation(err) {
			return db.Section{}, err
		}
		lastErr = err
	}
	return db.Section{}, fmt.Errorf("create section short_id collision: %w", lastErr)
}

func (s *Service) UpdateSection(ctx context.Context, in UpdateSectionInput) (db.Section, error) {
	titlePtr := in.Title
	if titlePtr != nil {
		trimmed := strings.TrimSpace(*titlePtr)
		if trimmed == "" {
			return db.Section{}, fmt.Errorf("%w: section title cannot be empty", ErrInvalidInput)
		}
		titlePtr = &trimmed
	}
	row, err := s.Queries.UpdateSectionForUser(ctx, db.UpdateSectionForUserParams{
		ID:     in.SectionID,
		UserID: in.UserID,
		Title:  titlePtr,
		X:      in.X,
		Y:      in.Y,
		Width:  in.Width,
		Height: in.Height,
		Color:  in.Color,
		ZIndex: in.ZIndex,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return db.Section{}, ErrNotFound
		}
		return db.Section{}, err
	}
	s.publishSpaceEvent(ctx, row.SpaceID, in.UserID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: row.SpaceID.String()})
	return row, nil
}

func (s *Service) DeleteSection(ctx context.Context, userID, sectionID uuid.UUID) error {
	sec, err := s.Queries.GetSectionWritableByUser(ctx, db.GetSectionWritableByUserParams{ID: sectionID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	deleted, err := s.Queries.DeleteSectionScoped(ctx, db.DeleteSectionScopedParams{ID: sec.ID, SpaceID: sec.SpaceID})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	s.publishSpaceEvent(ctx, sec.SpaceID, userID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: sec.SpaceID.String()})
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func (s *Service) BatchUpdateCanvas(ctx context.Context, userID uuid.UUID, items []CanvasItemMove, sections []CanvasSectionMove) (*BatchCanvasResult, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	res := &BatchCanvasResult{}
	touchedSectionSpaces := make(map[uuid.UUID]struct{})
	touchedItemSpaces := make(map[uuid.UUID]struct{})

	for _, m := range items {
		if !isFinite(m.CanvasX) || !isFinite(m.CanvasY) || !isFinite(m.CanvasW) {
			return nil, fmt.Errorf("%w: canvas coordinates must be finite numbers", ErrInvalidInput)
		}
		secNull := uuid.NullUUID{}
		hasSection := m.SectionID != nil && *m.SectionID != uuid.Nil
		if hasSection {
			secNull = uuid.NullUUID{UUID: *m.SectionID, Valid: true}
		}
		w := m.CanvasW
		if w < 180 {
			w = 280
		}
		updated, err := q.UpdateItemCanvasPlacementForUser(ctx, db.UpdateItemCanvasPlacementForUserParams{
			ID:           m.ID,
			UserID:       userID,
			SectionID:    secNull,
			CanvasPlaced: m.CanvasPlaced,
			CanvasX:      m.CanvasX,
			CanvasY:      m.CanvasY,
			CanvasW:      w,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				if hasSection {
					// Distinguish missing/unwritable item from invalid/cross-space section.
					if _, itemErr := q.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: m.ID, UserID: userID}); itemErr == nil {
						return nil, fmt.Errorf("%w: target section not found or belongs to a different space", ErrInvalidInput)
					} else if !errors.Is(itemErr, pgx.ErrNoRows) {
						return nil, fmt.Errorf("lookup item %s: %w", m.ID, itemErr)
					}
				}
				continue
			}
			return nil, fmt.Errorf("update item placement %s: %w", m.ID, err)
		}
		res.UpdatedItems++
		touchedItemSpaces[updated.SpaceID] = struct{}{}
		touchedSectionSpaces[updated.SpaceID] = struct{}{}
	}

	for _, sm := range sections {
		if !isFinite(sm.X) || !isFinite(sm.Y) || !isFinite(sm.Width) || !isFinite(sm.Height) {
			return nil, fmt.Errorf("%w: section coordinates must be finite numbers", ErrInvalidInput)
		}
		x, y, w, h := sm.X, sm.Y, sm.Width, sm.Height
		updated, err := q.UpdateSectionForUser(ctx, db.UpdateSectionForUserParams{
			ID:     sm.ID,
			UserID: userID,
			X:      &x,
			Y:      &y,
			Width:  &w,
			Height: &h,
		})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return nil, fmt.Errorf("update section %s: %w", sm.ID, err)
		}
		res.UpdatedSections++
		touchedSectionSpaces[updated.SpaceID] = struct{}{}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	for spID := range touchedSectionSpaces {
		s.publishSpaceEvent(ctx, spID, userID, events.Event{Topic: events.TopicSectionsChanged, SpaceID: spID.String()})
	}
	for spID := range touchedItemSpaces {
		s.publishSpaceEvent(ctx, spID, userID, events.Event{Topic: events.TopicItemsChanged, SpaceID: spID.String()})
	}
	return res, nil
}
