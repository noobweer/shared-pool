package pool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/ai"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/events"
	"github.com/shared-pool/server/internal/extract"
	"github.com/shared-pool/server/internal/media"
	"github.com/shared-pool/server/internal/shortid"
)

// Service encapsulates core reference ingestion and lifecycle rules shared across
// HTTP API, MCP, and Telegram delivery adapters.
type Service struct {
	Queries   *db.Queries
	Extractor *extract.Extractor
	Media     *media.Store
	AI        *ai.Service
	Events    events.Publisher
}

func NewService(q *db.Queries, ext *extract.Extractor, m *media.Store, aiSvc *ai.Service) *Service {
	return &Service{
		Queries:   q,
		Extractor: ext,
		Media:     m,
		AI:        aiSvc,
	}
}

func (s *Service) SetEvents(pub events.Publisher) {
	s.Events = pub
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

// IngestURL extracts metadata, checks for canonical duplicates (unless Force),
// downloads/transcodes the preview image, persists the item, and wakes AI enrichment.
func (s *Service) IngestURL(ctx context.Context, in IngestURLInput) (*IngestResult, error) {
	extracted, err := s.Extractor.Extract(ctx, in.RawURL)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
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
	var mediaPath, thumbPath string
	var mediaW, mediaH int32
	if extracted.ImageURL != "" {
		if rc, err := s.Extractor.DownloadImage(ctx, extracted.ImageURL, extracted.URL); err == nil {
			if stored, err := s.Media.SaveImage(sid, rc); err == nil {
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
		summary = "" // Product rule: minimal YouTube card without description bloat.
	}

	rawMetaBytes, _ := json.Marshal(extracted.RawMeta)
	urlPtr := &extracted.URL
	canonPtr := &extracted.CanonicalURL

	created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
		ShortID:          sid,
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
	})
	if err != nil {
		s.Media.Delete(mediaPath, thumbPath)
		return nil, fmt.Errorf("create item: %w", err)
	}

	if s.AI != nil {
		s.AI.Wake()
	}
	events.PublishToSpace(ctx, s.Queries, s.Events, created.SpaceID, in.UserID, events.Event{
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

// IngestImage validates and stores an uploaded/forwarded image, creates the item,
// and triggers background AI enrichment.
func (s *Service) IngestImage(ctx context.Context, in IngestImageInput) (*IngestResult, error) {
	sid := shortid.New(6)
	stored, err := s.Media.SaveImage(sid, in.Body)
	if err != nil {
		return nil, fmt.Errorf("invalid image: %w", err)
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

	created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
		ShortID:          sid,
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
	})
	if err != nil {
		s.Media.Delete(stored.MediaPath, stored.ThumbPath)
		return nil, fmt.Errorf("create image item: %w", err)
	}

	if s.AI != nil {
		s.AI.Wake()
	}
	events.PublishToSpace(ctx, s.Queries, s.Events, created.SpaceID, in.UserID, events.Event{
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

// NormalizeTags lowercases, strips leading '#', trims whitespace, and deduplicates tags.
func NormalizeTags(tags []string) []string {
	seen := make(map[string]bool, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		c := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "#"))
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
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
