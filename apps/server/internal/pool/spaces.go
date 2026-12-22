package pool

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/shortid"
)

type CreateSpaceInput struct {
	UserID     uuid.UUID
	Name       string
	Icon       string
	Visibility string
}

type UpdateSpaceInput struct {
	UserID     uuid.UUID
	SpaceID    uuid.UUID
	Name       *string
	Icon       *string
	Visibility *string
	SortOrder  *int32
}

type SpaceRef struct {
	ID      uuid.UUID
	Name    string
	ShortID string
}

func (s *Service) ListSpaces(ctx context.Context, userID uuid.UUID) ([]db.ListSpacesForUserRow, error) {
	return s.Queries.ListSpacesForUser(ctx, userID)
}

func (s *Service) ListWritableSpaces(ctx context.Context, userID uuid.UUID) ([]db.ListWritableSpacesForUserRow, error) {
	return s.Queries.ListWritableSpacesForUser(ctx, userID)
}

func (s *Service) ResolveWritableSpace(ctx context.Context, userID uuid.UUID, spaceID *uuid.UUID) (SpaceRef, error) {
	if spaceID != nil && *spaceID != uuid.Nil {
		sp, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: *spaceID, UserID: userID})
		if err != nil {
			return SpaceRef{}, fmt.Errorf("%w: target space not found or read-only", ErrNotFound)
		}
		return SpaceRef{ID: sp.ID, Name: sp.Name, ShortID: sp.ShortID}, nil
	}
	inbox, err := s.Queries.GetInboxSpace(ctx, userID)
	if err != nil {
		return SpaceRef{}, fmt.Errorf("%w: inbox space not found", ErrNotFound)
	}
	return SpaceRef{ID: inbox.ID, Name: inbox.Name, ShortID: inbox.ShortID}, nil
}

func (s *Service) ResolveSpaceByRef(ctx context.Context, userID uuid.UUID, rawRef string) (db.Space, error) {
	cleaned := strings.TrimSpace(rawRef)
	if uid, err := uuid.Parse(cleaned); err == nil {
		if r, err := s.Queries.GetSpaceForUser(ctx, db.GetSpaceForUserParams{ID: uid, UserID: userID}); err == nil {
			return db.Space{
				ID: r.ID, ShortID: r.ShortID, OwnerID: r.OwnerID, Name: r.Name,
				Icon: r.Icon, IsInbox: r.IsInbox, Visibility: r.Visibility,
				PublicSlug: r.PublicSlug, SortOrder: r.SortOrder,
				CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			}, nil
		}
	}
	r, err := s.Queries.GetSpaceByNameOrShortIDForUser(ctx, db.GetSpaceByNameOrShortIDForUserParams{
		Lower:  cleaned,
		UserID: userID,
	})
	if err != nil {
		return db.Space{}, ErrNotFound
	}
	return r, nil
}

func (s *Service) ResolveWritableSpaceByRef(ctx context.Context, userID uuid.UUID, rawSpace string) (SpaceRef, error) {
	if strings.TrimSpace(rawSpace) == "" {
		return s.ResolveWritableSpace(ctx, userID, nil)
	}
	sp, err := s.ResolveSpaceByRef(ctx, userID, rawSpace)
	if err != nil {
		return SpaceRef{}, fmt.Errorf("%w: space %q not found", ErrNotFound, rawSpace)
	}
	if _, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: sp.ID, UserID: userID}); err != nil {
		return SpaceRef{}, fmt.Errorf("%w: no write access to space %q", ErrForbidden, sp.Name)
	}
	return SpaceRef{ID: sp.ID, Name: sp.Name, ShortID: sp.ShortID}, nil
}

func (s *Service) CreateSpace(ctx context.Context, in CreateSpaceInput) (db.Space, error) {
	icon := strings.TrimSpace(in.Icon)
	if icon == "" {
		icon = "layers"
	}
	vis := in.Visibility
	if vis == "" {
		vis = "private"
	}
	var row db.Space
	var lastErr error
	for range shortIDMaxRetries {
		var err error
		row, err = s.Queries.CreateSpace(ctx, db.CreateSpaceParams{
			ShortID:    shortid.New(6),
			OwnerID:    in.UserID,
			Name:       strings.TrimSpace(in.Name),
			Icon:       icon,
			IsInbox:    false,
			Visibility: vis,
			SortOrder:  10,
		})
		if err == nil {
			lastErr = nil
			break
		}
		if !auth.IsUniqueViolation(err) {
			return db.Space{}, err
		}
		lastErr = err
	}
	if lastErr != nil {
		return db.Space{}, fmt.Errorf("create space short_id collision: %w", lastErr)
	}
	s.publishUserEvent(in.UserID, events.Event{Topic: events.TopicSpacesChanged, SpaceID: row.ID.String()})
	return row, nil
}

func (s *Service) UpdateSpace(ctx context.Context, in UpdateSpaceInput) (db.Space, error) {
	row, err := s.Queries.UpdateSpace(ctx, db.UpdateSpaceParams{
		ID:         in.SpaceID,
		OwnerID:    in.UserID,
		Name:       in.Name,
		Icon:       in.Icon,
		Visibility: in.Visibility,
		SortOrder:  in.SortOrder,
	})
	if err != nil {
		return db.Space{}, ErrNotFound
	}
	s.publishSpaceEvent(ctx, row.ID, in.UserID, events.Event{Topic: events.TopicSpacesChanged, SpaceID: row.ID.String()})
	return row, nil
}

func (s *Service) DeleteSpace(ctx context.Context, userID, spaceID uuid.UUID) error {
	sp, err := s.Queries.GetSpaceForUser(ctx, db.GetSpaceForUserParams{ID: spaceID, UserID: userID})
	if err != nil || sp.OwnerID != userID || sp.IsInbox {
		return ErrNotFound
	}

	audience, audErr := s.Queries.ListSpaceAudience(ctx, spaceID)
	if audErr != nil {
		slog.Warn("list space audience before delete failed", "space_id", spaceID, "err", audErr)
	}
	mediaPaths, mediaErr := s.Queries.ListSpaceMediaPaths(ctx, spaceID)
	if mediaErr != nil {
		slog.Warn("list space media before delete failed", "space_id", spaceID, "err", mediaErr)
	}

	deleted, err := s.Queries.DeleteSpace(ctx, db.DeleteSpaceParams{ID: spaceID, OwnerID: userID})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	if s.Media != nil {
		for _, p := range mediaPaths {
			s.Media.Delete(p.MediaPath, p.ThumbPath)
		}
	}
	if s.Events != nil {
		if len(audience) == 0 {
			audience = []uuid.UUID{userID}
		}
		s.Events.Publish(audience, events.Event{Topic: events.TopicSpacesChanged, SpaceID: spaceID.String()})
	}
	return nil
}
