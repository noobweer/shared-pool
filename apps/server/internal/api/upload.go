package api

import (
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/shared-pool/server/internal/auth"
	db "github.com/shared-pool/server/internal/db/sqlc"
	"github.com/shared-pool/server/internal/shortid"
)

// registerUploadHandler handles multipart image/screenshot uploads (Ctrl+V, drag-and-drop).
func (s *Server) registerUploadHandler(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/items/upload", func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		u, err := auth.RequireUser(ctx)
		if err != nil {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"detail": "authentication required"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 26<<20)
		if err := r.ParseMultipartForm(25 << 20); err != nil {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"detail": "file too large or invalid multipart form"})
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()

		file, header, err := r.FormFile("file")
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "missing file field"})
			return
		}
		defer file.Close()

		var spacePtr *uuid.UUID
		if sidStr := strings.TrimSpace(r.FormValue("space_id")); sidStr != "" {
			if parsed, err := uuid.Parse(sidStr); err == nil {
				spacePtr = &parsed
			}
		}
		spaceID, spaceName, spaceShortID, err := s.resolveWritableSpace(ctx, u.ID, spacePtr)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"detail": "target space not found"})
			return
		}

		sid := shortid.New(6)
		stored, err := s.Media.SaveImage(sid, file)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"detail": "unsupported or invalid image"})
			return
		}

		title := strings.TrimSpace(r.FormValue("title"))
		if title == "" {
			title = strings.TrimSpace(header.Filename)
		}
		if title == "" {
			title = "Image " + sid
		}
		note := strings.TrimSpace(r.FormValue("user_note"))
		tags := []string{}
		if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
			tags = normalizeTags(strings.Split(rawTags, ","))
		}

		created, err := s.Queries.CreateItem(ctx, db.CreateItemParams{
			ShortID:          sid,
			SpaceID:          spaceID,
			CreatedBy:        u.ID,
			Kind:             "image",
			Domain:           "upload",
			Title:            title,
			UserNote:         note,
			Tags:             tags,
			MediaPath:        stored.MediaPath,
			ThumbPath:        stored.ThumbPath,
			MediaWidth:       int32(stored.Width),
			MediaHeight:      int32(stored.Height),
			CanvasPlaced:     false,
			CanvasW:          280,
			EnrichmentStatus: "pending",
			RawMeta:          []byte(`{}`),
		})
		if err != nil {
			s.Media.Delete(stored.MediaPath, stored.ThumbPath)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"detail": "failed to save item"})
			return
		}

		if s.AI != nil {
			s.AI.Wake()
		}

		writeJSON(w, http.StatusCreated, map[string]any{
			"item": toItemDTO(created, spaceName, spaceShortID),
		})
	})
}
