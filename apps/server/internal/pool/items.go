package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

type ListItemsFilter struct {
	UserID  uuid.UUID
	SpaceID *uuid.UUID
	Kind    string
	Tag     string
	Tags    []string
	Query   string
	Mode    string
	Limit   int32
	Offset  int32
}

type ItemRecord struct {
	Item         db.Item
	SpaceName    string
	SpaceShortID string
}

type IngestURLInput struct {
	UserID       uuid.UUID
	SpaceID      uuid.UUID
	SpaceName    string
	SpaceShortID string
	RawURL       string
	Title        string
	UserNote     string
	Tags         []string
	Force        bool
}

type IngestResult struct {
	Item         db.Item
	SpaceName    string
	SpaceShortID string
	Duplicate    bool
}

type IngestImageInput struct {
	UserID        uuid.UUID
	SpaceID       uuid.UUID
	SpaceName     string
	SpaceShortID  string
	Domain        string
	Title         string
	FallbackTitle string
	UserNote      string
	Tags          []string
	CaptionURL    string
	Force         bool
	RawMeta       []byte
	Body          io.Reader
}

type UpdateItemInput struct {
	UserID       uuid.UUID
	ItemID       uuid.UUID
	SpaceID      *uuid.UUID
	Title        *string
	UserNote     *string
	Tags         []string
	CanvasPlaced *bool
	CanvasX      *float64
	CanvasY      *float64
	CanvasW      *float64
}

func stripPoolPrefix(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) >= 5 && strings.EqualFold(trimmed[:5], "pool:") {
		return trimmed[5:]
	}
	return trimmed
}

func (s *Service) ListItems(ctx context.Context, f ListItemsFilter) ([]db.ListItemsRow, error) {
	limit, offset := clampLimitOffset(f.Limit, f.Offset)
	return s.Queries.ListItems(ctx, s.buildListItemsParams(f, limit, offset))
}

func (s *Service) GetItemByRef(ctx context.Context, userID uuid.UUID, rawRef string) (*ItemRecord, error) {
	ref := strings.TrimSpace(rawRef)
	cleaned := stripPoolPrefix(ref)

	if uid, err := uuid.Parse(cleaned); err == nil {
		row, err := s.Queries.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: userID})
		if err == nil {
			return &ItemRecord{Item: row.Item, SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	if row, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: cleaned, UserID: userID}); err == nil {
		return &ItemRecord{Item: row.Item, SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	lower := strings.ToLower(ref)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		if _, canon, _, err := extract.CanonicalizeURL(ref); err == nil {
			row, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
				UserID:       userID,
				CanonicalUrl: &canon,
			})
			if err == nil {
				return &ItemRecord{Item: row.Item, SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return nil, err
			}
		}
	}
	return nil, ErrNotFound
}

// IngestURL checks for canonical duplicates (unless Force) before hitting the network,
// extracts metadata, downloads/transcodes the preview image, persists the item, wakes AI enrichment, and emits SSE.
func (s *Service) IngestURL(ctx context.Context, in IngestURLInput) (*IngestResult, error) {
	if s.Extractor == nil {
		return nil, fmt.Errorf("%w: url extractor unavailable", ErrUnavailable)
	}
	var preCanon string
	if _, pc, _, cErr := extract.CanonicalizeURL(in.RawURL); cErr != nil {
		return nil, fmt.Errorf("%w: invalid url: %v", ErrInvalidInput, cErr)
	} else {
		preCanon = pc
		if !in.Force {
			existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
				UserID:       in.UserID,
				CanonicalUrl: &preCanon,
			})
			if err == nil {
				return &IngestResult{
					Item:         existing.Item,
					SpaceName:    existing.SpaceName,
					SpaceShortID: existing.SpaceShortID,
					Duplicate:    true,
				}, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return nil, fmt.Errorf("check duplicate: %w", err)
			}
		}
	}

	extracted, err := s.Extractor.Extract(ctx, in.RawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid url: %v", ErrInvalidInput, err)
	}
	if !in.Force && extracted.CanonicalURL != "" && extracted.CanonicalURL != preCanon {
		postCanon := extracted.CanonicalURL
		existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
			UserID:       in.UserID,
			CanonicalUrl: &postCanon,
		})
		if err == nil {
			return &IngestResult{
				Item:         existing.Item,
				SpaceName:    existing.SpaceName,
				SpaceShortID: existing.SpaceShortID,
				Duplicate:    true,
			}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("check duplicate: %w", err)
		}
	}

	sid := shortid.New(6)
	mediaKey := shortid.New(16)
	var mediaPath, thumbPath, mediaSHA string
	var mediaW, mediaH int32
	if extracted.ImageURL != "" && s.Media != nil {
		rc, dlErr := s.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL)
		if dlErr != nil {
			slog.Warn("download preview image failed", "url", extracted.URL, "err", dlErr)
		} else {
			if stored, saveErr := s.Media.SaveImage(mediaKey, rc); saveErr != nil {
				slog.Warn("save preview image failed", "url", extracted.URL, "err", saveErr)
			} else {
				mediaPath = stored.MediaPath
				thumbPath = stored.ThumbPath
				mediaSHA = stored.SHA256
				mediaW = int32(stored.Width)
				mediaH = int32(stored.Height)
			}
			_ = rc.Close()
		}
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = extracted.Title
	}
	summary := extracted.Summary
	if extracted.Kind == "youtube" {
		summary = ""
	}

	rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
	urlPtr := &extracted.URL
	canonPtr := &extracted.CanonicalURL

	created, _, err := createItemWithRetry(ctx, s.Queries, db.CreateItemParams{
		SpaceID:          in.SpaceID,
		CreatedBy:        in.UserID,
		Kind:             extracted.Kind,
		Url:              urlPtr,
		CanonicalUrl:     canonPtr,
		Domain:           extracted.Domain,
		Title:            title,
		AiSummary:        summary,
		UserNote:         strings.TrimSpace(in.UserNote),
		Tags:             NormalizeTags(in.Tags),
		MediaPath:        mediaPath,
		ThumbPath:        thumbPath,
		MediaSha256:      mediaSHA,
		MediaWidth:       mediaW,
		MediaHeight:      mediaH,
		CanvasPlaced:     false,
		CanvasW:          280,
		EnrichmentStatus: "pending",
		RawMeta:          rawMetaBytes,
	}, sid)
	if err != nil {
		if s.Media != nil {
			s.Media.Delete(mediaPath, thumbPath)
		}
		return nil, fmt.Errorf("create item: %w", err)
	}

	if s.AI != nil {
		s.AI.Wake()
	}
	s.publishSpaceEvent(ctx, created.SpaceID, in.UserID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: created.SpaceID.String(),
		ItemID:  created.ID.String(),
	})

	return &IngestResult{
		Item:         created,
		SpaceName:    in.SpaceName,
		SpaceShortID: in.SpaceShortID,
	}, nil
}

func createItemWithRetry(ctx context.Context, q *db.Queries, params db.CreateItemParams, initialSID string) (db.Item, string, error) {
	var lastErr error
	sid := initialSID
	for attempt := range shortIDMaxRetries {
		if attempt > 0 || sid == "" {
			sid = shortid.New(6)
		}
		params.ShortID = sid
		row, err := q.CreateItem(ctx, params)
		if err == nil {
			return row, sid, nil
		}
		if !auth.IsUniqueViolation(err) {
			return db.Item{}, "", err
		}
		lastErr = err
	}
	return db.Item{}, "", fmt.Errorf("create item short_id collision: %w", lastErr)
}

// IngestImage validates and stores an uploaded/forwarded image, creates the item,
// triggers background AI enrichment, and emits SSE.
func (s *Service) IngestImage(ctx context.Context, in IngestImageInput) (*IngestResult, error) {
	if s.Media == nil {
		return nil, fmt.Errorf("%w: media store unavailable", ErrUnavailable)
	}

	var urlPtr, canonPtr *string
	if strings.TrimSpace(in.CaptionURL) != "" {
		if norm, canon, _, uErr := extract.CanonicalizeURL(in.CaptionURL); uErr == nil {
			if !in.Force {
				existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
					UserID:       in.UserID,
					CanonicalUrl: &canon,
				})
				if err == nil {
					return &IngestResult{
						Item:         existing.Item,
						SpaceName:    existing.SpaceName,
						SpaceShortID: existing.SpaceShortID,
						Duplicate:    true,
					}, nil
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return nil, fmt.Errorf("check duplicate: %w", err)
				}
			}
			urlPtr = &norm
			canonPtr = &canon
		}
	}

	sid := shortid.New(6)
	if in.Body == nil {
		return nil, fmt.Errorf("%w: empty image body", ErrInvalidInput)
	}
	raw, rErr := io.ReadAll(io.LimitReader(in.Body, media.MaxRawBytes+1))
	if rErr != nil {
		return nil, fmt.Errorf("%w: read image: %v", ErrInvalidInput, rErr)
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("%w: empty image body", ErrInvalidInput)
	}
	if len(raw) > media.MaxRawBytes {
		return nil, fmt.Errorf("%w: %v", ErrInvalidInput, media.ErrImageTooLarge)
	}
	sha := media.HashBytes(raw)
	if !in.Force {
		existing, err := s.Queries.FindDuplicateByMediaSHA256(ctx, db.FindDuplicateByMediaSHA256Params{
			UserID:      in.UserID,
			MediaSha256: sha,
		})
		if err == nil {
			return &IngestResult{
				Item:         existing.Item,
				SpaceName:    existing.SpaceName,
				SpaceShortID: existing.SpaceShortID,
				Duplicate:    true,
			}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, fmt.Errorf("check media sha256 duplicate: %w", err)
		}
	}

	stored, err := s.Media.SaveImageBytes(shortid.New(16), raw, sha)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image: %v", ErrInvalidInput, err)
	}

	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = strings.TrimSpace(in.FallbackTitle)
	}
	if title == "" {
		title = "Image " + sid
	}
	rawMeta := in.RawMeta
	if len(rawMeta) == 0 {
		rawMeta = []byte(`{}`)
	}

	created, _, err := createItemWithRetry(ctx, s.Queries, db.CreateItemParams{
		SpaceID:          in.SpaceID,
		CreatedBy:        in.UserID,
		Kind:             "image",
		Url:              urlPtr,
		CanonicalUrl:     canonPtr,
		Domain:           in.Domain,
		Title:            title,
		UserNote:         strings.TrimSpace(in.UserNote),
		Tags:             NormalizeTags(in.Tags),
		MediaPath:        stored.MediaPath,
		ThumbPath:        stored.ThumbPath,
		MediaSha256:      stored.SHA256,
		MediaWidth:       int32(stored.Width),
		MediaHeight:      int32(stored.Height),
		CanvasPlaced:     false,
		CanvasW:          280,
		EnrichmentStatus: "pending",
		RawMeta:          rawMeta,
	}, sid)
	if err != nil {
		s.Media.Delete(stored.MediaPath, stored.ThumbPath)
		return nil, fmt.Errorf("create image item: %w", err)
	}

	if s.AI != nil {
		s.AI.Wake()
	}
	s.publishSpaceEvent(ctx, created.SpaceID, in.UserID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: created.SpaceID.String(),
		ItemID:  created.ID.String(),
	})

	return &IngestResult{
		Item:         created,
		SpaceName:    in.SpaceName,
		SpaceShortID: in.SpaceShortID,
	}, nil
}

func (s *Service) UpdateItem(ctx context.Context, in UpdateItemInput) (*ItemRecord, error) {
	titlePtr := in.Title
	if titlePtr != nil {
		trimmed := strings.TrimSpace(*titlePtr)
		if trimmed == "" {
			return nil, fmt.Errorf("%w: title cannot be empty", ErrInvalidInput)
		}
		titlePtr = &trimmed
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := s.Queries.WithTx(tx)

	existing, err := q.GetItemWritableForUpdate(ctx, db.GetItemWritableForUpdateParams{ID: in.ItemID, UserID: in.UserID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	params := db.UpdateItemParams{
		ID:              existing.Item.ID,
		ExpectedSpaceID: existing.Item.SpaceID,
		Title:           titlePtr,
		UserNote:        in.UserNote,
		CanvasPlaced:    in.CanvasPlaced,
		CanvasX:         in.CanvasX,
		CanvasY:         in.CanvasY,
		CanvasW:         in.CanvasW,
	}
	spaceName := existing.SpaceName
	spaceShortID := existing.SpaceShortID
	if in.SpaceID != nil {
		sp, err := q.GetSpaceWritable(ctx, db.GetSpaceWritableParams{ID: *in.SpaceID, UserID: in.UserID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, fmt.Errorf("%w: target space not found or read-only", ErrNotFound)
			}
			return nil, err
		}
		params.SpaceID = uuid.NullUUID{UUID: sp.ID, Valid: true}
		spaceName = sp.Name
		spaceShortID = sp.ShortID
	}
	if in.Tags != nil {
		params.Tags = NormalizeTags(in.Tags)
	}

	updated, err := q.UpdateItem(ctx, params)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if s.AI != nil && updated.EmbeddingStatus == "pending" && existing.Item.EmbeddingStatus != "pending" {
		s.AI.WakeEmbeddings()
	}

	s.publishSpaceEvent(ctx, updated.SpaceID, in.UserID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: updated.SpaceID.String(),
		ItemID:  updated.ID.String(),
	})
	if updated.SpaceID != existing.Item.SpaceID {
		s.publishSpaceEvent(ctx, existing.Item.SpaceID, in.UserID, events.Event{
			Topic:   events.TopicItemsChanged,
			SpaceID: existing.Item.SpaceID.String(),
			ItemID:  updated.ID.String(),
		})
	}

	return &ItemRecord{Item: updated, SpaceName: spaceName, SpaceShortID: spaceShortID}, nil
}

func (s *Service) DeleteItem(ctx context.Context, userID, itemID uuid.UUID) error {
	existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: itemID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	deleted, err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{ID: existing.Item.ID, SpaceID: existing.Item.SpaceID})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	if s.Media != nil {
		s.Media.Delete(existing.Item.MediaPath, existing.Item.ThumbPath)
	}
	s.publishSpaceEvent(ctx, existing.Item.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: existing.Item.SpaceID.String(),
		ItemID:  existing.Item.ID.String(),
	})
	return nil
}

func (s *Service) DeleteItemByShortID(ctx context.Context, userID uuid.UUID, shortID string) (string, error) {
	item, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
		ShortID: stripPoolPrefix(shortID),
		UserID:  userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	writable, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
		ID:     item.Item.ID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrForbidden
		}
		return "", err
	}
	deleted, err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{
		ID:      writable.Item.ID,
		SpaceID: writable.Item.SpaceID,
	})
	if err != nil {
		return "", err
	}
	if deleted == 0 {
		return "", ErrNotFound
	}
	if s.Media != nil {
		s.Media.Delete(writable.Item.MediaPath, writable.Item.ThumbPath)
	}
	s.publishSpaceEvent(ctx, writable.Item.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: writable.Item.SpaceID.String(),
		ItemID:  writable.Item.ID.String(),
	})
	return item.Item.ShortID, nil
}

func (s *Service) ListTags(ctx context.Context, userID uuid.UUID, spaceID *uuid.UUID) ([]db.ListTagsForUserRow, error) {
	params := db.ListTagsForUserParams{UserID: userID}
	if spaceID != nil && *spaceID != uuid.Nil {
		params.SpaceID = uuid.NullUUID{UUID: *spaceID, Valid: true}
	}
	return s.Queries.ListTagsForUser(ctx, params)
}

func (s *Service) ReEnrichItem(ctx context.Context, userID, itemID uuid.UUID) error {
	existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: itemID, UserID: userID})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	if err := s.Queries.ResetItemEnrichment(ctx, existing.Item.ID); err != nil {
		return err
	}
	if s.AI != nil {
		s.AI.Wake()
	}
	s.publishSpaceEvent(ctx, existing.Item.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: existing.Item.SpaceID.String(),
		ItemID:  existing.Item.ID.String(),
	})
	return nil
}
