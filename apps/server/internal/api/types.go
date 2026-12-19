package api

import (
	"time"

	"github.com/google/uuid"
	db "github.com/shared-pool/server/internal/db/sqlc"
)

type UserDTO struct {
	ID             uuid.UUID `json:"id"`
	Email          string    `json:"email"`
	DisplayName    string    `json:"display_name"`
	Role           string    `json:"role"`
	TelegramLinked bool      `json:"telegram_linked"`
	CreatedAt      time.Time `json:"created_at"`
}

func toUserDTO(u db.User) UserDTO {
	return UserDTO{
		ID:             u.ID,
		Email:          u.Email,
		DisplayName:    u.DisplayName,
		Role:           u.Role,
		TelegramLinked: u.TelegramUserID != nil,
		CreatedAt:      u.CreatedAt,
	}
}

type SpaceDTO struct {
	ID            uuid.UUID `json:"id"`
	ShortID       string    `json:"short_id"`
	Name          string    `json:"name"`
	Icon          string    `json:"icon"`
	IsInbox       bool      `json:"is_inbox"`
	Visibility    string    `json:"visibility"`
	SortOrder     int32     `json:"sort_order"`
	ItemCount     int32     `json:"item_count"`
	UnplacedCount int32     `json:"unplaced_count"`
	CreatedAt     time.Time `json:"created_at"`
}

func toSpaceDTO(sp db.Space) SpaceDTO {
	return SpaceDTO{
		ID:         sp.ID,
		ShortID:    sp.ShortID,
		Name:       sp.Name,
		Icon:       sp.Icon,
		IsInbox:    sp.IsInbox,
		Visibility: sp.Visibility,
		SortOrder:  sp.SortOrder,
		CreatedAt:  sp.CreatedAt,
	}
}

type SectionDTO struct {
	ID        uuid.UUID `json:"id"`
	ShortID   string    `json:"short_id"`
	RefTag    string    `json:"ref_tag"`
	SpaceID   uuid.UUID `json:"space_id"`
	Title     string    `json:"title"`
	X         float64   `json:"x"`
	Y         float64   `json:"y"`
	Width     float64   `json:"width"`
	Height    float64   `json:"height"`
	Color     string    `json:"color"`
	ZIndex    int32     `json:"z_index"`
	CreatedAt time.Time `json:"created_at"`
}

func toSectionDTO(sec db.Section) SectionDTO {
	return SectionDTO{
		ID:        sec.ID,
		ShortID:   sec.ShortID,
		RefTag:    "pool:" + sec.ShortID,
		SpaceID:   sec.SpaceID,
		Title:     sec.Title,
		X:         sec.X,
		Y:         sec.Y,
		Width:     sec.Width,
		Height:    sec.Height,
		Color:     sec.Color,
		ZIndex:    sec.ZIndex,
		CreatedAt: sec.CreatedAt,
	}
}

type ItemDTO struct {
	ID               uuid.UUID  `json:"id"`
	ShortID          string     `json:"short_id"`
	RefTag           string     `json:"ref_tag"`
	SpaceID          uuid.UUID  `json:"space_id"`
	SpaceName        string     `json:"space_name,omitempty"`
	SpaceShortID     string     `json:"space_short_id,omitempty"`
	SectionID        *uuid.UUID `json:"section_id,omitempty"`
	Kind             string     `json:"kind"`
	URL              *string    `json:"url,omitempty"`
	Domain           string     `json:"domain"`
	Title            string     `json:"title"`
	AISummary        string     `json:"ai_summary"`
	UserNote         string     `json:"user_note"`
	UserNoteEN       string     `json:"user_note_en"`
	Tags             []string   `json:"tags"`
	MediaURL         string     `json:"media_url"`
	ThumbURL         string     `json:"thumb_url"`
	MediaWidth       int32      `json:"media_width"`
	MediaHeight      int32      `json:"media_height"`
	CanvasPlaced     bool       `json:"canvas_placed"`
	CanvasX          float64    `json:"canvas_x"`
	CanvasY          float64    `json:"canvas_y"`
	CanvasW          float64    `json:"canvas_w"`
	EnrichmentStatus string     `json:"enrichment_status"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func mediaURL(rel string) string {
	if rel == "" {
		return ""
	}
	return "/media/" + rel
}

func toItemDTO(i db.Item, spaceName, spaceShortID string) ItemDTO {
	var secID *uuid.UUID
	if i.SectionID.Valid {
		v := i.SectionID.UUID
		secID = &v
	}
	tags := i.Tags
	if tags == nil {
		tags = []string{}
	}
	return ItemDTO{
		ID:               i.ID,
		ShortID:          i.ShortID,
		RefTag:           "pool:" + i.ShortID,
		SpaceID:          i.SpaceID,
		SpaceName:        spaceName,
		SpaceShortID:     spaceShortID,
		SectionID:        secID,
		Kind:             i.Kind,
		URL:              i.Url,
		Domain:           i.Domain,
		Title:            i.Title,
		AISummary:        i.AiSummary,
		UserNote:         i.UserNote,
		UserNoteEN:       i.UserNoteEn,
		Tags:             tags,
		MediaURL:         mediaURL(i.MediaPath),
		ThumbURL:         mediaURL(i.ThumbPath),
		MediaWidth:       i.MediaWidth,
		MediaHeight:      i.MediaHeight,
		CanvasPlaced:     i.CanvasPlaced,
		CanvasX:          i.CanvasX,
		CanvasY:          i.CanvasY,
		CanvasW:          i.CanvasW,
		EnrichmentStatus: i.EnrichmentStatus,
		CreatedAt:        i.CreatedAt,
		UpdatedAt:        i.UpdatedAt,
	}
}

type TagCountDTO struct {
	Tag   string `json:"tag"`
	Count int32  `json:"count"`
}

type APITokenDTO struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

type InviteDTO struct {
	Code      string     `json:"code"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	ExpiresAt time.Time  `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
}
