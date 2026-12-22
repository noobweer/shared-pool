package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	"github.com/shared-pool/server/internal/pool"
)

const MaxUploadBodyBytes = 26 << 20

type uploadItemForm struct {
	File     huma.FormFile `form:"file" contentType:"image/*" required:"true"`
	SpaceID  string        `form:"space_id" required:"false" maxLength:"64"`
	Title    string        `form:"title" required:"false" maxLength:"300"`
	UserNote string        `form:"user_note" required:"false" maxLength:"4000"`
	Tags     string        `form:"tags" required:"false" maxLength:"1000"`
	Force    string        `form:"force" required:"false" maxLength:"8"`
}

type UploadItemInput struct {
	RawBody huma.MultipartFormFiles[uploadItemForm]
}

type UploadItemOutput struct {
	Status int
	Body   struct {
		Item      ItemDTO `json:"item"`
		Duplicate bool    `json:"duplicate,omitempty"`
	}
}

// registerUpload handles multipart image/screenshot uploads (Ctrl+V, drag-and-drop) via Huma/OpenAPI.
func (s *Server) registerUpload(api huma.API, itemsLimiter *auth.IPRateLimiter) {
	huma.Register(api, huma.Operation{
		OperationID:   "upload-item-image",
		Method:        http.MethodPost,
		Path:          "/api/v1/items/upload",
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  MaxUploadBodyBytes,
		Tags:          []string{"Items"},
		Responses: map[string]*huma.Response{
			"200": {Description: "Exact duplicate image returned (SHA-256 match)"},
			"201": {Description: "New image item created"},
		},
	}, func(ctx context.Context, input *UploadItemInput) (*UploadItemOutput, error) {
		if input.RawBody.Form != nil {
			defer func() { _ = input.RawBody.Form.RemoveAll() }()
		}
		data := input.RawBody.Data()
		if data != nil && data.File.File != nil {
			defer data.File.Close()
		}
		u, err := auth.RequireUser(ctx)
		if err != nil {
			return nil, huma.Error401Unauthorized("authentication required")
		}
		if itemsLimiter != nil && !itemsLimiter.AllowKey("item:"+u.ID.String()) {
			return nil, huma.Error429TooManyRequests("too many item requests, try again shortly")
		}
		if data == nil || !data.File.IsSet || data.File.File == nil {
			return nil, huma.Error400BadRequest("missing file field")
		}

		var spacePtr *uuid.UUID
		if sidStr := strings.TrimSpace(data.SpaceID); sidStr != "" {
			parsed, parseErr := uuid.Parse(sidStr)
			if parseErr != nil {
				return nil, huma.Error400BadRequest("invalid space_id")
			}
			spacePtr = &parsed
		}
		sp, err := s.PoolSvc.ResolveWritableSpace(ctx, u.ID, spacePtr)
		if err != nil {
			if errors.Is(err, pool.ErrNotFound) {
				return nil, huma.Error404NotFound("target space not found")
			}
			return nil, internalErr("resolve upload space", err)
		}

		var tags []string
		if rawTags := strings.TrimSpace(data.Tags); rawTags != "" {
			tags = strings.Split(rawTags, ",")
		}
		force := strings.EqualFold(strings.TrimSpace(data.Force), "true") || strings.TrimSpace(data.Force) == "1"

		res, err := s.PoolSvc.IngestImage(ctx, pool.IngestImageInput{
			UserID:        u.ID,
			SpaceID:       sp.ID,
			SpaceName:     sp.Name,
			SpaceShortID:  sp.ShortID,
			Domain:        "upload",
			Title:         data.Title,
			FallbackTitle: data.File.Filename,
			UserNote:      data.UserNote,
			Tags:          tags,
			Force:         force,
			Body:          data.File,
		})
		if err != nil {
			if errors.Is(err, pool.ErrInvalidInput) {
				return nil, huma.Error400BadRequest("unsupported or invalid image")
			}
			if errors.Is(err, pool.ErrUnavailable) {
				return nil, unavailErr("upload media store unavailable", err)
			}
			return nil, internalErr("save uploaded item", err)
		}

		status := http.StatusCreated
		if res.Duplicate {
			status = http.StatusOK
		}
		out := &UploadItemOutput{Status: status}
		out.Body.Duplicate = res.Duplicate
		out.Body.Item = toItemDTO(res.Item, res.SpaceName, res.SpaceShortID)
		return out, nil
	})
}
