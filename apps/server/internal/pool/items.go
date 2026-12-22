package pool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/shortid"
)

type ListItemsFilter struct {
	UserID  uuid.UUID
	SpaceID *uuid.UUID
	Kind    string
	Tag     string
	Query   string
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

func (s *Service) ListItems(ctx context.Context, f ListItemsFilter) ([]db.ListItemsRow, error) {
	params := db.ListItemsParams{
		UserID:      f.UserID,
		LimitCount:  f.Limit,
		OffsetCount: f.Offset,
	}
	if f.SpaceID != nil && *f.SpaceID != uuid.Nil {
		params.SpaceID = uuid.NullUUID{UUID: *f.SpaceID, Valid: true}
	}
	if k := strings.TrimSpace(f.Kind); k != "" {
		params.Kind = &k
	}
	if t := sanitizeTag(f.Tag); t != "" {
		params.Tag = &t
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		params.Query = &q
	}
	return s.Queries.ListItems(ctx, params)
}

func (s *Service) GetItemByRef(ctx context.Context, userID uuid.UUID, rawRef string) (*ItemRecord, error) {
	ref := strings.TrimSpace(rawRef)
	cleaned := strings.TrimPrefix(ref, "pool:")

	if uid, err := uuid.Parse(cleaned); err == nil {
		row, err := s.Queries.GetItemByIDForUser(ctx, db.GetItemByIDForUserParams{ID: uid, UserID: userID})
		if err == nil {
			return &ItemRecord{Item: byIDRowToItem(row), SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	if row, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{ShortID: cleaned, UserID: userID}); err == nil {
		return &ItemRecord{Item: byShortIDRowToItem(row), SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}

	if strings.HasPrefix(ref, "http://") || strings.HasPrefix(ref, "https://") {
		if _, canon, _, err := extract.CanonicalizeURL(ref); err == nil {
			if row, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
				UserID:       userID,
				CanonicalUrl: &canon,
			}); err == nil {
				return &ItemRecord{Item: duplicateRowToItem(row), SpaceName: row.SpaceName, SpaceShortID: row.SpaceShortID}, nil
			}
		}
	}
	return nil, ErrNotFound
}

// IngestURL extracts metadata, checks for canonical duplicates (unless Force),
// downloads/transcodes the preview image, persists the item, wakes AI enrichment, and emits SSE.
func (s *Service) IngestURL(ctx context.Context, in IngestURLInput) (*IngestResult, error) {
	extracted, err := s.Extractor.Extract(ctx, in.RawURL)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid url: %v", ErrInvalidInput, err)
	}

	if !in.Force {
		canon := extracted.CanonicalURL
		if existing, err := s.Queries.FindDuplicateByCanonicalURL(ctx, db.FindDuplicateByCanonicalURLParams{
			UserID:       in.UserID,
			CanonicalUrl: &canon,
		}); err == nil {
			return &IngestResult{
				Item:         duplicateRowToItem(existing),
				SpaceName:    existing.SpaceName,
				SpaceShortID: existing.SpaceShortID,
				Duplicate:    true,
			}, nil
		}
	}

	sid := shortid.New(6)
	mediaKey := shortid.New(16)
	var mediaPath, thumbPath string
	var mediaW, mediaH int32
	if extracted.ImageURL != "" {
		if rc, err := s.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
			if stored, err := s.Media.SaveImage(mediaKey, rc); err == nil {
				mediaPath = stored.MediaPath
				thumbPath = stored.ThumbPath
				mediaW = int32(stored.Width)
				mediaH = int32(stored.Height)
			}
			rc.Close()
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

	created, sid, err := createItemWithRetry(ctx, s.Queries, db.CreateItemParams{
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
	_ = sid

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
	sid := shortid.New(6)
	stored, err := s.Media.SaveImage(shortid.New(16), in.Body)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid image: %v", ErrInvalidInput, err)
	}

	var urlPtr, canonPtr *string
	if strings.TrimSpace(in.CaptionURL) != "" {
		if norm, canon, _, uErr := extract.CanonicalizeURL(in.CaptionURL); uErr == nil {
			urlPtr = &norm
			canonPtr = &canon
		}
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
		MediaWidth:       int32(stored.Width),
		MediaHeight:      int32(stored.Height),
		CanvasPlaced:     false,
		CanvasW:          280,
		EnrichmentStatus: "pending",
		RawMeta:          rawMeta,
	}, sid)
	if err != nil {
		if s.Media != nil {
			s.Media.Delete(stored.MediaPath, stored.ThumbPath)
		}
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
	existing, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{ID: in.ItemID, UserID: in.UserID})
	if err != nil {
		return nil, ErrNotFound
	}

	params := db.UpdateItemParams{
		ID:           existing.ID,
		Title:        in.Title,
		UserNote:     in.UserNote,
		CanvasPlaced: in.CanvasPlaced,
		CanvasX:      in.CanvasX,
		CanvasY:      in.CanvasY,
		CanvasW:      in.CanvasW,
	}
	spaceName := existing.SpaceName
	spaceShortID := existing.SpaceShortID
	if in.SpaceID != nil {
		sp, err := s.Queries.GetSpaceWritableByUser(ctx, db.GetSpaceWritableByUserParams{ID: *in.SpaceID, UserID: in.UserID})
		if err != nil {
			return nil, fmt.Errorf("%w: target space not found or read-only", ErrNotFound)
		}
		params.SpaceID = uuid.NullUUID{UUID: sp.ID, Valid: true}
		spaceName = sp.Name
		spaceShortID = sp.ShortID
	}
	if in.Tags != nil {
		params.Tags = NormalizeTags(in.Tags)
	}

	updated, err := s.Queries.UpdateItem(ctx, params)
	if err != nil {
		return nil, err
	}

	s.publishSpaceEvent(ctx, updated.SpaceID, in.UserID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: updated.SpaceID.String(),
		ItemID:  updated.ID.String(),
	})
	if updated.SpaceID != existing.SpaceID {
		s.publishSpaceEvent(ctx, existing.SpaceID, in.UserID, events.Event{
			Topic:   events.TopicItemsChanged,
			SpaceID: existing.SpaceID.String(),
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
	deleted, err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{ID: existing.ID, SpaceID: existing.SpaceID})
	if err != nil {
		return err
	}
	if deleted == 0 {
		return ErrNotFound
	}
	if s.Media != nil {
		s.Media.Delete(existing.MediaPath, existing.ThumbPath)
	}
	s.publishSpaceEvent(ctx, existing.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: existing.SpaceID.String(),
		ItemID:  existing.ID.String(),
	})
	return nil
}

func (s *Service) DeleteItemByShortID(ctx context.Context, userID uuid.UUID, shortID string) (string, error) {
	item, err := s.Queries.GetItemByShortIDForUser(ctx, db.GetItemByShortIDForUserParams{
		ShortID: strings.TrimPrefix(strings.TrimSpace(shortID), "pool:"),
		UserID:  userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrNotFound
		}
		return "", err
	}
	writable, err := s.Queries.GetItemWritableByUser(ctx, db.GetItemWritableByUserParams{
		ID:     item.ID,
		UserID: userID,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrForbidden
		}
		return "", err
	}
	deleted, err := s.Queries.DeleteItemScoped(ctx, db.DeleteItemScopedParams{
		ID:      writable.ID,
		SpaceID: writable.SpaceID,
	})
	if err != nil {
		return "", err
	}
	if deleted == 0 {
		return "", ErrNotFound
	}
	if s.Media != nil {
		s.Media.Delete(writable.MediaPath, writable.ThumbPath)
	}
	s.publishSpaceEvent(ctx, writable.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: writable.SpaceID.String(),
		ItemID:  writable.ID.String(),
	})
	return item.ShortID, nil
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
		return ErrNotFound
	}
	if err := s.Queries.ResetItemEnrichment(ctx, existing.ID); err != nil {
		return err
	}
	if s.AI != nil {
		s.AI.Wake()
	}
	s.publishSpaceEvent(ctx, existing.SpaceID, userID, events.Event{
		Topic:   events.TopicItemsChanged,
		SpaceID: existing.SpaceID.String(),
		ItemID:  existing.ID.String(),
	})
	return nil
}

func duplicateRowToItem(r db.FindDuplicateByCanonicalURLRow) db.Item {
	return db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func byIDRowToItem(r db.GetItemByIDForUserRow) db.Item {
	return db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func byShortIDRowToItem(r db.GetItemByShortIDForUserRow) db.Item {
	return db.Item{
		ID: r.ID, ShortID: r.ShortID, SpaceID: r.SpaceID, SectionID: r.SectionID,
		CreatedBy: r.CreatedBy, Kind: r.Kind, Url: r.Url, CanonicalUrl: r.CanonicalUrl,
		Domain: r.Domain, Title: r.Title, AiSummary: r.AiSummary, UserNote: r.UserNote,
		UserNoteEn: r.UserNoteEn, Tags: r.Tags, MediaPath: r.MediaPath, ThumbPath: r.ThumbPath,
		MediaWidth: r.MediaWidth, MediaHeight: r.MediaHeight, CanvasPlaced: r.CanvasPlaced,
		CanvasX: r.CanvasX, CanvasY: r.CanvasY, CanvasW: r.CanvasW,
		EnrichmentStatus: r.EnrichmentStatus, RawMeta: r.RawMeta,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}
